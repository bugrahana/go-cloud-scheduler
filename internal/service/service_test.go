package service

import (
	"context"
	"testing"
	"time"

	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
)

func setup(t *testing.T) (*Service, *provider.MockProvider, *data.Store) {
	t.Helper()
	store, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	p := provider.NewMockProvider()
	return New(store, p), p, store
}

func TestCronValidationAndNextRun(t *testing.T) {
	if err := ValidateCron("0 9 * * *"); err != nil {
		t.Fatalf("valid cron rejected: %v", err)
	}
	if err := ValidateCron("not a cron"); err == nil {
		t.Fatal("invalid cron accepted")
	}
	from := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	next, err := NextRun("0 9 * * *", from)
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if next.Hour() != 9 || next.Day() != 1 {
		t.Fatalf("want 09:00 same day, got %v", next)
	}
}

func TestRunAction_Group(t *testing.T) {
	svc, p, store := setup(t)
	ctx := context.Background()

	// two running instances in a group
	a, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "a", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	b, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "b", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	g := &data.Group{Name: "prod"}
	store.CreateGroup(g)
	store.SetGroupMembers(g.ID, []string{a.ID, b.ID})

	job, err := svc.RunAction(ctx, data.ActionStop, data.TargetGroup, "1", nil, "tester")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if job.Status != data.JobSuccess || job.AffectedCount != 2 {
		t.Fatalf("job = %+v", job)
	}
	for _, id := range []string{a.ID, b.ID} {
		in, _ := p.GetInstance(ctx, id)
		if in.State != provider.StateStopped {
			t.Fatalf("%s not stopped: %s", id, in.State)
		}
	}
}

func TestRunAction_RecordsFailures(t *testing.T) {
	svc, p, _ := setup(t)
	ctx := context.Background()
	good, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "g", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	// stop the good one so a "start" works, plus a missing instance to force a failure
	_ = p.StopInstance(ctx, good.ID)

	// target an instance group with one valid + one invalid id
	store := svc.Store()
	g := &data.Group{Name: "mixed"}
	store.CreateGroup(g)
	store.SetGroupMembers(g.ID, []string{good.ID, "i-missing"})

	job, _ := svc.RunAction(ctx, data.ActionStart, data.TargetGroup, "1", nil, "tester")
	if job.Status != data.JobFailed || job.AffectedCount != 1 {
		t.Fatalf("want 1 ok / failed status, got %+v", job)
	}
}

func TestCreateSchedule_ValidatesTarget(t *testing.T) {
	svc, p, store := setup(t)
	ctx := context.Background()

	// group target that does not exist -> rejected
	err := svc.CreateSchedule(ctx, &data.Schedule{
		Name: "x", TargetType: data.TargetGroup, TargetID: "99",
		Action: data.ActionStop, CronExpr: "0 9 * * *", Enabled: true,
	})
	if err == nil {
		t.Fatal("expected error for missing group target")
	}

	// instance target that does not exist -> rejected
	if err := svc.CreateSchedule(ctx, &data.Schedule{
		Name: "y", TargetType: data.TargetInstance, TargetID: "i-nope",
		Action: data.ActionStop, CronExpr: "0 9 * * *", Enabled: true,
	}); err == nil {
		t.Fatal("expected error for missing instance target")
	}

	// valid: create a group and an instance
	g := &data.Group{Name: "prod"}
	store.CreateGroup(g)
	in, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "a", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	_ = in
	if err := svc.CreateSchedule(ctx, &data.Schedule{
		Name: "ok", TargetType: data.TargetGroup, TargetID: "1",
		Action: data.ActionStop, CronExpr: "0 9 * * *", Enabled: true,
	}); err != nil {
		t.Fatalf("valid schedule rejected: %v", err)
	}
}

func TestSetScheduleEnabledAndRunNow(t *testing.T) {
	svc, p, store := setup(t)
	ctx := context.Background()
	in, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "a", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	sc := &data.Schedule{Name: "s", TargetType: data.TargetInstance, TargetID: in.ID, Action: data.ActionStop, CronExpr: "0 9 * * *", Enabled: true}
	if err := svc.CreateSchedule(ctx, sc); err != nil {
		t.Fatalf("create: %v", err)
	}

	// disable
	updated, err := svc.SetScheduleEnabled(sc.ID, false)
	if err != nil || updated.Enabled {
		t.Fatalf("disable: %v %+v", err, updated)
	}
	// disabled schedules are never due
	due, _ := store.DueSchedules(time.Now().Add(time.Hour))
	if len(due) != 0 {
		t.Fatalf("disabled schedule is due: %d", len(due))
	}

	// run now executes regardless of enabled/next-run
	job, err := svc.RunScheduleNow(ctx, sc.ID, "tester")
	if err != nil || job.Status != data.JobSuccess {
		t.Fatalf("run now: %v %+v", err, job)
	}
	got, _ := p.GetInstance(ctx, in.ID)
	if got.State != provider.StateStopped {
		t.Fatalf("instance not stopped after run-now: %s", got.State)
	}
}

func TestRunDueSchedules_AdvancesNextRun(t *testing.T) {
	svc, p, store := setup(t)
	ctx := context.Background()
	in, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "x", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})

	past := time.Now().Add(-time.Minute)
	sc := &data.Schedule{
		Name: "nightly-stop", TargetType: data.TargetInstance, TargetID: in.ID,
		Action: data.ActionStop, CronExpr: "*/5 * * * *", Enabled: true, NextRunAt: &past,
	}
	store.CreateSchedule(sc)

	jobs, err := svc.RunDueSchedules(ctx)
	if err != nil {
		t.Fatalf("run due: %v", err)
	}
	if len(jobs) != 1 || jobs[0].Status != data.JobSuccess {
		t.Fatalf("jobs = %+v", jobs)
	}
	got, _ := p.GetInstance(ctx, in.ID)
	if got.State != provider.StateStopped {
		t.Fatalf("instance not stopped: %s", got.State)
	}
	// next run advanced into the future
	updated, _ := store.GetSchedule(sc.ID)
	if updated.NextRunAt == nil || !updated.NextRunAt.After(time.Now()) {
		t.Fatalf("next run not advanced: %v", updated.NextRunAt)
	}
	// no longer due
	due, _ := store.DueSchedules(time.Now())
	if len(due) != 0 {
		t.Fatalf("still due: %d", len(due))
	}
}
