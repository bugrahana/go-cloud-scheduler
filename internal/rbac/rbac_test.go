package rbac

import (
	"testing"

	"github.com/bugrahana/go-cloud-scheduler/internal/data"
)

func TestEnforce(t *testing.T) {
	rb, err := New()
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	cases := []struct {
		role, path, method string
		want               bool
	}{
		{"viewer", "/v1/instances", "GET", true},
		{"viewer", "/v1/instances", "POST", false},
		{"viewer", "/v1/cost/total", "GET", true},
		{"operator", "/v1/instances/i-1/stop", "PUT", true},
		{"operator", "/v1/instances", "GET", true}, // inherits viewer
		{"operator", "/v1/instances", "DELETE", true},
		{"admin", "/v1/anything", "DELETE", true},
		{"viewer", "/v1/groups", "POST", false},
		{"operator", "/v1/groups/create", "POST", true},
	}
	for _, c := range cases {
		got, err := rb.Allowed(c.role, c.path, c.method)
		if err != nil {
			t.Fatalf("enforce %v: %v", c, err)
		}
		if got != c.want {
			t.Errorf("%s %s %s = %v, want %v", c.role, c.method, c.path, got, c.want)
		}
	}
}

func TestPasswordHashing(t *testing.T) {
	h, err := HashPassword("s3cret")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !CheckPassword(h, "s3cret") {
		t.Fatal("correct password rejected")
	}
	if CheckPassword(h, "wrong") {
		t.Fatal("wrong password accepted")
	}
}

func TestSeedAndLogin(t *testing.T) {
	store, _ := data.OpenSQLite(":memory:")
	seeded, err := SeedDefaultUsers(store, map[string]string{"admin": "topsecret"})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if len(seeded) != 3 {
		t.Fatalf("want 3 seeded, got %d", len(seeded))
	}
	// idempotent
	again, _ := SeedDefaultUsers(store, nil)
	if again != nil {
		t.Fatalf("re-seed should be no-op, got %v", again)
	}

	u, err := Login(store, "admin", "topsecret")
	if err != nil || u.Role != data.RoleAdmin {
		t.Fatalf("login admin: %v %+v", err, u)
	}
	if _, err := Login(store, "admin", "nope"); err != ErrInvalidCredentials {
		t.Fatalf("bad pw: want ErrInvalidCredentials, got %v", err)
	}
	if _, err := Login(store, "ghost", "x"); err != ErrInvalidCredentials {
		t.Fatalf("missing user: want ErrInvalidCredentials, got %v", err)
	}
}
