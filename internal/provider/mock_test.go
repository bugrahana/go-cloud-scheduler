package provider

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func newRunning(t *testing.T) (*MockProvider, Instance) {
	t.Helper()
	m := NewMockProvider()
	in, err := m.CreateInstance(context.Background(), CreateSpec{
		Name: "web-1", Type: "t3.micro", ImageID: "ami-ubuntu-2204",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if in.State != StateRunning {
		t.Fatalf("want running, got %s", in.State)
	}
	return m, in
}

func TestCreateInstance_Validation(t *testing.T) {
	m := NewMockProvider()
	cases := []CreateSpec{
		{Name: "", Type: "t3.micro", ImageID: "ami-ubuntu-2204"},
		{Name: "x", Type: "bogus", ImageID: "ami-ubuntu-2204"},
		{Name: "x", Type: "t3.micro", ImageID: "bogus"},
	}
	for _, c := range cases {
		if _, err := m.CreateInstance(context.Background(), c); !errors.Is(err, ErrInvalidSpec) {
			t.Fatalf("spec %+v: want ErrInvalidSpec, got %v", c, err)
		}
	}
}

func TestLifecycle_StartStopReboot(t *testing.T) {
	m, in := newRunning(t)
	ctx := context.Background()

	if err := m.StopInstance(ctx, in.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	got, _ := m.GetInstance(ctx, in.ID)
	if got.State != StateStopped {
		t.Fatalf("want stopped, got %s", got.State)
	}

	// reboot a stopped instance is invalid
	if err := m.RebootInstance(ctx, in.ID); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("reboot stopped: want ErrInvalidState, got %v", err)
	}

	if err := m.StartInstance(ctx, in.ID); err != nil {
		t.Fatalf("start: %v", err)
	}
	got, _ = m.GetInstance(ctx, in.ID)
	if got.State != StateRunning {
		t.Fatalf("want running, got %s", got.State)
	}

	if err := m.RebootInstance(ctx, in.ID); err != nil {
		t.Fatalf("reboot running: %v", err)
	}
}

func TestStartStop_Idempotent(t *testing.T) {
	m, in := newRunning(t)
	ctx := context.Background()
	if err := m.StartInstance(ctx, in.ID); err != nil {
		t.Fatalf("start running (idempotent): %v", err)
	}
	_ = m.StopInstance(ctx, in.ID)
	if err := m.StopInstance(ctx, in.ID); err != nil {
		t.Fatalf("stop stopped (idempotent): %v", err)
	}
}

func TestNotFound(t *testing.T) {
	m := NewMockProvider()
	ctx := context.Background()
	if _, err := m.GetInstance(ctx, "i-missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	for _, err := range []error{
		m.StartInstance(ctx, "i-missing"),
		m.StopInstance(ctx, "i-missing"),
		m.RebootInstance(ctx, "i-missing"),
		m.DeleteInstance(ctx, "i-missing"),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("want ErrNotFound, got %v", err)
		}
	}
}

func TestDelete(t *testing.T) {
	m, in := newRunning(t)
	ctx := context.Background()
	if err := m.DeleteInstance(ctx, in.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := m.GetInstance(ctx, in.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound after delete, got %v", err)
	}
}

func TestSeedAndList(t *testing.T) {
	m := NewMockProvider()
	m.Seed(5)
	list, _ := m.ListInstances(context.Background())
	if len(list) != 5 {
		t.Fatalf("want 5 seeded, got %d", len(list))
	}
	// sorted by name
	for i := 1; i < len(list); i++ {
		if list[i-1].Name > list[i].Name {
			t.Fatalf("not sorted: %s > %s", list[i-1].Name, list[i].Name)
		}
	}
}

// TestConcurrentOps exercises the mutex under -race.
func TestConcurrentOps(t *testing.T) {
	m := NewMockProvider()
	m.Seed(10)
	list, _ := m.ListInstances(context.Background())
	ctx := context.Background()

	var wg sync.WaitGroup
	for _, in := range list {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_ = m.StopInstance(ctx, id)
				_ = m.StartInstance(ctx, id)
				_, _ = m.GetInstance(ctx, id)
				_, _ = m.ListInstances(ctx)
			}
		}(in.ID)
	}
	wg.Wait()
}
