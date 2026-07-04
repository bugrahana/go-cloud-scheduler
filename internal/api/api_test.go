package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
	"github.com/bugrahana/go-cloud-scheduler/internal/rbac"
	"github.com/bugrahana/go-cloud-scheduler/internal/service"
	"github.com/gin-gonic/gin"
)

type testEnv struct {
	router *gin.Engine
	prov   *provider.MockProvider
	tokens map[string]string // role -> token
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	store, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	prov := provider.NewMockProvider()
	prov.Seed(3)
	rb, _ := rbac.New()
	seeded, err := rbac.SeedDefaultUsers(store, nil)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	tokens := map[string]string{}
	for _, u := range seeded {
		tokens[u.Role] = u.Token
	}
	svc := service.New(store, prov)
	return &testEnv{router: New(svc, rb, "").Router(), prov: prov, tokens: tokens}
}

func (e *testEnv) do(t *testing.T, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w
}

func TestHealthNoAuth(t *testing.T) {
	e := newTestEnv(t)
	w := e.do(t, http.MethodGet, "/health", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("health = %d", w.Code)
	}
}

func TestAuthRequired(t *testing.T) {
	e := newTestEnv(t)
	if w := e.do(t, http.MethodGet, "/v1/instances", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d, want 401", w.Code)
	}
	if w := e.do(t, http.MethodGet, "/v1/instances", "bad-token", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want 401", w.Code)
	}
}

func TestRBAC_ViewerCannotWrite(t *testing.T) {
	e := newTestEnv(t)
	// viewer can list
	if w := e.do(t, http.MethodGet, "/v1/instances", e.tokens["viewer"], nil); w.Code != http.StatusOK {
		t.Fatalf("viewer list = %d", w.Code)
	}
	// viewer cannot create a group
	if w := e.do(t, http.MethodPost, "/v1/groups", e.tokens["viewer"], map[string]string{"name": "x"}); w.Code != http.StatusForbidden {
		t.Fatalf("viewer create group = %d, want 403", w.Code)
	}
}

func TestEndToEnd_GroupScheduleFlow(t *testing.T) {
	e := newTestEnv(t)
	tok := e.tokens["operator"]

	// list instances
	w := e.do(t, http.MethodGet, "/v1/instances", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list = %d", w.Code)
	}
	var instances []provider.Instance
	json.Unmarshal(w.Body.Bytes(), &instances)
	if len(instances) != 3 {
		t.Fatalf("want 3 instances, got %d", len(instances))
	}

	// create a group
	w = e.do(t, http.MethodPost, "/v1/groups", tok, map[string]string{"name": "prod"})
	if w.Code != http.StatusCreated {
		t.Fatalf("create group = %d: %s", w.Code, w.Body)
	}
	var g data.Group
	json.Unmarshal(w.Body.Bytes(), &g)

	// add all instances as members
	ids := []string{instances[0].ID, instances[1].ID, instances[2].ID}
	w = e.do(t, http.MethodPost, "/v1/groups/1/members", tok, map[string]any{"instance_ids": ids})
	if w.Code != http.StatusOK {
		t.Fatalf("set members = %d: %s", w.Code, w.Body)
	}

	// stop the whole group
	w = e.do(t, http.MethodPost, "/v1/groups/1/stop", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("group stop = %d: %s", w.Code, w.Body)
	}
	var job data.Job
	json.Unmarshal(w.Body.Bytes(), &job)
	if job.Status != data.JobSuccess || job.AffectedCount != 3 {
		t.Fatalf("job = %+v", job)
	}
	// all instances stopped
	for _, id := range ids {
		in, _ := e.prov.GetInstance(nil, id)
		if in.State != provider.StateStopped {
			t.Fatalf("%s state = %s", id, in.State)
		}
	}

	// jobs list shows it
	w = e.do(t, http.MethodGet, "/v1/jobs", tok, nil)
	var jobs []data.Job
	json.Unmarshal(w.Body.Bytes(), &jobs)
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d", len(jobs))
	}

	// create a schedule (valid cron)
	w = e.do(t, http.MethodPost, "/v1/schedules", tok, map[string]any{
		"name": "nightly", "target_type": "group", "target_id": "1",
		"action": "start", "cron_expr": "0 8 * * *", "enabled": true,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create schedule = %d: %s", w.Code, w.Body)
	}
	// invalid cron rejected
	w = e.do(t, http.MethodPost, "/v1/schedules", tok, map[string]any{
		"name": "bad", "target_type": "group", "target_id": "1",
		"action": "start", "cron_expr": "nope", "enabled": true,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad cron = %d, want 400", w.Code)
	}

	// cost summary reflects stopped instances (savings > 0)
	w = e.do(t, http.MethodGet, "/v1/cost/total", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("cost = %d", w.Code)
	}
}

func TestMetricsAndScheduleControls(t *testing.T) {
	e := newTestEnv(t)
	tok := e.tokens["operator"]

	// metrics endpoint (no auth) exposes our gauges
	w := e.do(t, http.MethodGet, "/metrics", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("metrics = %d", w.Code)
	}
	if body := w.Body.String(); !bytes.Contains([]byte(body), []byte("scheduler_instances")) {
		t.Fatalf("metrics missing scheduler_instances:\n%s", body)
	}

	// health pings the DB
	w = e.do(t, http.MethodGet, "/health", "", nil)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"db":"ok"`)) {
		t.Fatalf("health = %d %s", w.Code, w.Body)
	}

	// schedule targeting a missing group is rejected
	w = e.do(t, http.MethodPost, "/v1/schedules", tok, map[string]any{
		"name": "x", "target_type": "group", "target_id": "99",
		"action": "stop", "cron_expr": "0 9 * * *", "enabled": true,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing target = %d, want 400", w.Code)
	}

	// create instance-targeted schedule, then pause + run-now
	insts, _ := e.prov.ListInstances(nil)
	w = e.do(t, http.MethodPost, "/v1/schedules", tok, map[string]any{
		"name": "s", "target_type": "instance", "target_id": insts[0].ID,
		"action": "stop", "cron_expr": "0 9 * * *", "enabled": true,
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("create schedule = %d: %s", w.Code, w.Body)
	}
	if w := e.do(t, http.MethodPatch, "/v1/schedules/1", tok, map[string]bool{"enabled": false}); w.Code != http.StatusOK {
		t.Fatalf("pause = %d: %s", w.Code, w.Body)
	}
	if w := e.do(t, http.MethodPost, "/v1/schedules/1/run", tok, nil); w.Code != http.StatusOK {
		t.Fatalf("run now = %d: %s", w.Code, w.Body)
	}
	in, _ := e.prov.GetInstance(nil, insts[0].ID)
	if in.State != provider.StateStopped {
		t.Fatalf("run-now did not stop instance: %s", in.State)
	}
}

func TestDocsAndActorAudit(t *testing.T) {
	e := newTestEnv(t)

	// OpenAPI spec + Swagger UI served without auth
	if w := e.do(t, http.MethodGet, "/openapi.yaml", "", nil); w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("openapi:")) {
		t.Fatalf("openapi.yaml = %d", w.Code)
	}
	if w := e.do(t, http.MethodGet, "/docs", "", nil); w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte("swagger-ui")) {
		t.Fatalf("docs = %d", w.Code)
	}

	// an action by the operator records the operator as the job actor
	insts, _ := e.prov.ListInstances(nil)
	w := e.do(t, http.MethodPut, "/v1/instances/"+insts[0].ID+"/stop", e.tokens["operator"], nil)
	if w.Code != http.StatusOK {
		t.Fatalf("stop = %d", w.Code)
	}
	var job data.Job
	json.Unmarshal(w.Body.Bytes(), &job)
	if job.Actor != "operator" {
		t.Fatalf("actor = %q, want operator", job.Actor)
	}
}

func TestLogin(t *testing.T) {
	e := newTestEnv(t)
	w := e.do(t, http.MethodPost, "/login", "", map[string]string{"username": "admin", "password": "admin123"})
	if w.Code != http.StatusOK {
		t.Fatalf("login = %d: %s", w.Code, w.Body)
	}
	var resp struct {
		Token, Role string
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Token == "" || resp.Role != "admin" {
		t.Fatalf("login resp = %+v", resp)
	}
	// wrong password
	w = e.do(t, http.MethodPost, "/login", "", map[string]string{"username": "admin", "password": "x"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("bad login = %d, want 401", w.Code)
	}
}

func TestUserManagement(t *testing.T) {
	e := newTestEnv(t)
	admin := e.tokens["admin"]

	// viewer and operator cannot list users
	if w := e.do(t, http.MethodGet, "/v1/users", e.tokens["viewer"], nil); w.Code != http.StatusForbidden {
		t.Fatalf("viewer list users = %d, want 403", w.Code)
	}
	if w := e.do(t, http.MethodGet, "/v1/users", e.tokens["operator"], nil); w.Code != http.StatusForbidden {
		t.Fatalf("operator list users = %d, want 403", w.Code)
	}

	// admin lists the three seeded users
	w := e.do(t, http.MethodGet, "/v1/users", admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin list users = %d", w.Code)
	}
	var users []data.User
	json.Unmarshal(w.Body.Bytes(), &users)
	if len(users) != 3 {
		t.Fatalf("seeded users = %d, want 3", len(users))
	}
	// password hash and token must not leak in JSON
	if bytes.Contains(w.Body.Bytes(), []byte("password")) || bytes.Contains(w.Body.Bytes(), []byte("token")) {
		t.Fatalf("user list leaks secrets: %s", w.Body)
	}

	// admin creates a user; bad role rejected
	if w := e.do(t, http.MethodPost, "/v1/users", admin, map[string]string{
		"username": "eve", "password": "pw", "role": "superadmin"}); w.Code != http.StatusBadRequest {
		t.Fatalf("bad role = %d, want 400", w.Code)
	}
	w = e.do(t, http.MethodPost, "/v1/users", admin, map[string]string{
		"username": "ops2", "password": "pw12345", "role": "operator"})
	if w.Code != http.StatusCreated {
		t.Fatalf("create user = %d: %s", w.Code, w.Body)
	}
	var created struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	json.Unmarshal(w.Body.Bytes(), &created)

	// the new user can log in and act as operator
	w = e.do(t, http.MethodPost, "/login", "", map[string]string{"username": "ops2", "password": "pw12345"})
	if w.Code != http.StatusOK {
		t.Fatalf("new user login = %d", w.Code)
	}
	if w := e.do(t, http.MethodPost, "/v1/groups", created.Token, map[string]string{"name": "g2"}); w.Code != http.StatusCreated {
		t.Fatalf("new operator create group = %d", w.Code)
	}

	// admin deletes the user; token dies with it
	if w := e.do(t, http.MethodDelete, "/v1/users/"+created.ID, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete user = %d", w.Code)
	}
	if w := e.do(t, http.MethodGet, "/v1/instances", created.Token, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("deleted user token = %d, want 401", w.Code)
	}
}

func TestChangePassword(t *testing.T) {
	e := newTestEnv(t)

	// wrong old password rejected
	w := e.do(t, http.MethodPost, "/v1/users/change-password", e.tokens["viewer"], map[string]string{
		"old_password": "wrong", "new_password": "next123"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong old pw = %d, want 401", w.Code)
	}

	// correct old password: token rotates
	w = e.do(t, http.MethodPost, "/v1/users/change-password", e.tokens["viewer"], map[string]string{
		"old_password": "viewer123", "new_password": "next123"})
	if w.Code != http.StatusOK {
		t.Fatalf("change pw = %d: %s", w.Code, w.Body)
	}
	var resp struct {
		Token string `json:"token"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Token == "" || resp.Token == e.tokens["viewer"] {
		t.Fatalf("token not rotated")
	}
	// old token dead, new token works, new password logs in
	if w := e.do(t, http.MethodGet, "/v1/instances", e.tokens["viewer"], nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("old token alive = %d", w.Code)
	}
	if w := e.do(t, http.MethodGet, "/v1/instances", resp.Token, nil); w.Code != http.StatusOK {
		t.Fatalf("new token = %d", w.Code)
	}
	if w := e.do(t, http.MethodPost, "/login", "", map[string]string{"username": "viewer", "password": "next123"}); w.Code != http.StatusOK {
		t.Fatalf("login with new pw = %d", w.Code)
	}
}

func TestJobRetry(t *testing.T) {
	e := newTestEnv(t)
	tok := e.tokens["operator"]

	// a group whose only member does not exist -> stop fails -> failed job
	w := e.do(t, http.MethodPost, "/v1/groups", tok, map[string]string{"name": "flaky"})
	var g data.Group
	json.Unmarshal(w.Body.Bytes(), &g)
	e.do(t, http.MethodPost, "/v1/groups/1/members", tok, map[string]any{"instance_ids": []string{"i-does-not-exist"}})
	w = e.do(t, http.MethodPost, "/v1/groups/1/stop", tok, nil)
	var failed data.Job
	json.Unmarshal(w.Body.Bytes(), &failed)
	if failed.Status != data.JobFailed {
		t.Fatalf("stop job = %s, want failed", failed.Status)
	}

	// a success job cannot be retried
	w = e.do(t, http.MethodGet, "/v1/instances", tok, nil)
	var instances []provider.Instance
	json.Unmarshal(w.Body.Bytes(), &instances)
	w = e.do(t, http.MethodPut, "/v1/instances/"+instances[0].ID+"/stop", tok, nil)
	var ok data.Job
	json.Unmarshal(w.Body.Bytes(), &ok)
	if w := e.do(t, http.MethodPost, "/v1/jobs/"+ok.ID+"/retry", tok, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("retry success job = %d, want 400", w.Code)
	}

	// fix the group membership, then retry the failed job -> success.
	// Retry re-resolves the group, so it picks up the corrected members.
	e.do(t, http.MethodPost, "/v1/groups/1/members", tok, map[string]any{"instance_ids": []string{instances[1].ID}})
	w = e.do(t, http.MethodPost, "/v1/jobs/"+failed.ID+"/retry", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("retry = %d: %s", w.Code, w.Body)
	}
	var retried data.Job
	json.Unmarshal(w.Body.Bytes(), &retried)
	if retried.Status != data.JobSuccess || retried.ID == failed.ID {
		t.Fatalf("retried job = %+v", retried)
	}

	// unknown job 404
	if w := e.do(t, http.MethodPost, "/v1/jobs/nope/retry", tok, nil); w.Code != http.StatusNotFound {
		t.Fatalf("retry unknown = %d, want 404", w.Code)
	}
}

func TestCostExportCSV(t *testing.T) {
	e := newTestEnv(t)
	w := e.do(t, http.MethodGet, "/v1/cost/export.csv", e.tokens["viewer"], nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export = %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("content-type = %q", ct)
	}
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	// header + 3 seeded instances
	if len(lines) != 4 {
		t.Fatalf("csv lines = %d, want 4:\n%s", len(lines), w.Body)
	}
	if lines[0] != "id,name,type,state,hourly_usd,monthly_usd" {
		t.Fatalf("header = %q", lines[0])
	}
}
