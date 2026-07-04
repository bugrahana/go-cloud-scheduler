package data

import (
	"errors"
	"testing"
	"time"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return s
}

func TestUserRoundTrip(t *testing.T) {
	s := testStore(t)
	u := &User{ID: "u1", Username: "alice", PasswordHash: "x", Role: RoleAdmin, Token: "tok1"}
	if err := s.CreateUser(u); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := s.GetUserByToken("tok1")
	if err != nil || got.Username != "alice" {
		t.Fatalf("by token: %v %+v", err, got)
	}
	if _, err := s.GetUserByUsername("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestGroupMembers(t *testing.T) {
	s := testStore(t)
	g := &Group{Name: "prod"}
	if err := s.CreateGroup(g); err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := s.SetGroupMembers(g.ID, []string{"i-a", "i-b"}); err != nil {
		t.Fatalf("set members: %v", err)
	}
	// resetting replaces, not appends
	if err := s.SetGroupMembers(g.ID, []string{"i-b", "i-c"}); err != nil {
		t.Fatalf("reset members: %v", err)
	}
	ids, _ := s.GroupMemberIDs(g.ID)
	if len(ids) != 2 || ids[0] != "i-b" || ids[1] != "i-c" {
		t.Fatalf("members = %v", ids)
	}
	// delete cascades members
	if err := s.DeleteGroup(g.ID); err != nil {
		t.Fatalf("delete group: %v", err)
	}
	ids, _ = s.GroupMemberIDs(g.ID)
	if len(ids) != 0 {
		t.Fatalf("members after delete = %v", ids)
	}
}

func TestDeleteGroupCascadesSchedules(t *testing.T) {
	s := testStore(t)
	g := &Group{Name: "prod"}
	s.CreateGroup(g) // id 1
	other := &Group{Name: "staging"}
	s.CreateGroup(other) // id 2

	now := time.Now()
	// two schedules target group 1, one targets group 2, one targets an instance
	s.CreateSchedule(&Schedule{Name: "g1-a", TargetType: TargetGroup, TargetID: "1", Action: ActionStop, CronExpr: "* * * * *", Enabled: true, NextRunAt: &now})
	s.CreateSchedule(&Schedule{Name: "g1-b", TargetType: TargetGroup, TargetID: "1", Action: ActionStart, CronExpr: "* * * * *", Enabled: true, NextRunAt: &now})
	s.CreateSchedule(&Schedule{Name: "g2", TargetType: TargetGroup, TargetID: "2", Action: ActionStop, CronExpr: "* * * * *", Enabled: true, NextRunAt: &now})
	s.CreateSchedule(&Schedule{Name: "inst", TargetType: TargetInstance, TargetID: "i-x", Action: ActionStop, CronExpr: "* * * * *", Enabled: true, NextRunAt: &now})

	if err := s.DeleteGroup(g.ID); err != nil {
		t.Fatalf("delete group: %v", err)
	}
	left, _ := s.ListSchedules()
	if len(left) != 2 {
		t.Fatalf("want 2 schedules left, got %d: %+v", len(left), left)
	}
	for _, sc := range left {
		if sc.TargetType == TargetGroup && sc.TargetID == "1" {
			t.Fatalf("schedule for deleted group survived: %+v", sc)
		}
	}
}

func TestDueSchedules(t *testing.T) {
	s := testStore(t)
	past := time.Now().Add(-time.Minute)
	future := time.Now().Add(time.Hour)
	s.CreateSchedule(&Schedule{Name: "a", Enabled: true, NextRunAt: &past, Action: ActionStop, TargetType: TargetInstance, TargetID: "i-a", CronExpr: "* * * * *"})
	s.CreateSchedule(&Schedule{Name: "b", Enabled: true, NextRunAt: &future, Action: ActionStart, TargetType: TargetInstance, TargetID: "i-b", CronExpr: "* * * * *"})
	s.CreateSchedule(&Schedule{Name: "c", Enabled: false, NextRunAt: &past, Action: ActionStop, TargetType: TargetInstance, TargetID: "i-c", CronExpr: "* * * * *"})

	due, err := s.DueSchedules(time.Now())
	if err != nil {
		t.Fatalf("due: %v", err)
	}
	if len(due) != 1 || due[0].Name != "a" {
		t.Fatalf("due = %+v", due)
	}
}

func TestJobs(t *testing.T) {
	s := testStore(t)
	j := &Job{ID: "j1", Action: ActionStart, TargetType: TargetGroup, TargetID: "1", Status: JobPending, CreatedAt: time.Now()}
	if err := s.CreateJob(j); err != nil {
		t.Fatalf("create job: %v", err)
	}
	j.Status = JobSuccess
	j.AffectedCount = 3
	if err := s.SaveJob(j); err != nil {
		t.Fatalf("save job: %v", err)
	}
	got, _ := s.GetJob("j1")
	if got.Status != JobSuccess || got.AffectedCount != 3 {
		t.Fatalf("job = %+v", got)
	}
	list, _ := s.ListJobs(10)
	if len(list) != 1 {
		t.Fatalf("list = %d", len(list))
	}
}
