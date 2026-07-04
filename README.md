# go-cloud-scheduler

A cloud resource scheduler written in Go: inventory your compute instances,
group them, and schedule start/stop by group or individually on a cron
expression. It ships with RBAC, a cost summary, a background scheduler, a REST
API, and a small web dashboard.

The compute backend is an **AWS-EC2-shaped mock provider** (in-memory,
self-contained), so the whole system runs and is fully tested without any cloud
account. The provider is behind a narrow interface, so a real `aws-sdk-go-v2`
implementation can be dropped in later.

> This is a clean-room project. It re-implements the design of an internal
> scheduling/orchestration service from scratch against a mock AWS API.

## Features

- **Instances**: list, launch, start, stop, reboot, delete (EC2-like states:
  pending / running / stopping / stopped).
- **Groups**: put instances into named groups and operate on the whole group at
  once (start all / stop all).
- **Schedules**: cron-based start/stop against a group or a single instance. A
  background ticker runs due schedules and advances their next run. Schedules
  can be paused/resumed and run on demand, and their target is validated on
  create (no orphan schedules; deleting a group removes its schedules).
- **Observability**: a Prometheus `/metrics` endpoint (instances by state, jobs
  by status, schedule counts) and a `/health` endpoint that pings the database.
- **Jobs**: every manual or scheduled action is recorded as an auditable job
  (actor, status, affected count, message). Manual actions record the user;
  scheduled runs record `system`. Failed jobs can be **retried** as a new job
  (the original stays in the audit trail; group targets are re-resolved).
- **API docs**: an OpenAPI 3 spec at `/openapi.yaml` and interactive Swagger UI
  at `/docs`.
- **Cost summary**: monthly cost of running instances, savings from stopped
  ones, breakdown by type, top instances. Full per-instance report exportable
  as **CSV**.
- **RBAC**: Casbin-based, three roles. Token login.
- **User management**: admins can create/delete accounts; every user can change
  their own password (which also rotates their bearer token).
- **Web dashboard**: a small vanilla-JS UI served by the API (no build step).

## Architecture

```
cmd/api            main + graceful shutdown
internal/provider  Provider interface + in-memory AWS-EC2-shaped mock
internal/data      GORM models + Store (Postgres in prod, SQLite for tests)
internal/service   business logic: target resolution, action execution, cron
internal/rbac      Casbin enforcer + bcrypt login + seeded users
internal/ticker    background loop that runs due schedules
internal/cost      cost summary from instances + type pricing
internal/api       Gin HTTP layer (auth + authz middleware, handlers)
internal/config    env-based configuration
web/               dashboard (index.html, app.js, style.css)
deployments/       Dockerfile + docker-compose + .env.example
migrations/        reference SQL (runtime uses GORM AutoMigrate)
```

**Flow:** request -> auth middleware (Bearer token -> user/role) -> Casbin authz
-> handler -> service -> provider, with jobs persisted for every action. The
ticker calls the same service path so scheduled and manual runs behave
identically.

## Quick start (Docker)

```bash
cd deployments
cp .env.example .env          # set POSTGRES_PASSWORD
docker compose --env-file .env up --build
```

The dashboard is then at **http://localhost:8080**. On first boot the server
seeds three accounts and logs their tokens:

| user     | role     | password (default) | can do                         |
|----------|----------|--------------------|--------------------------------|
| admin    | admin    | `admin123`         | everything                     |
| operator | operator | `operator123`      | manage instances/groups/schedules |
| viewer   | viewer   | `viewer123`        | read-only                      |

Override passwords with `ADMIN_PASSWORD` / `OPERATOR_PASSWORD` / `VIEWER_PASSWORD`.

## Quick start (local, no Docker)

No Postgres needed locally: if `DATABASE_URL` is unset the app uses a pure-Go
SQLite file.

```bash
go run ./cmd/api
# open http://localhost:8080  (login: admin / admin123)
```

## Frontend

The dashboard is intentionally dependency-free: plain HTML + CSS + vanilla
JavaScript in `web/`, served directly by the Go server (`/` and `/static/*`).
There is no Node build step, which keeps the Docker image small and the app
easy to run.

- `web/index.html`  layout (login view + tabbed dashboard)
- `web/app.js`      all logic: `fetch` calls to the API with the Bearer token,
  rendering of instances / groups / schedules / jobs / cost
- `web/style.css`   styling

It talks to the same REST API documented below. Tabs: **Instances** (launch and
control), **Groups** (membership + bulk start/stop), **Schedules** (create cron
rules), **Jobs** (audit log), **Cost** (summary cards + top instances).

## API

All `/v1/*` routes require `Authorization: Bearer <token>`.

```bash
# login -> token
curl -s localhost:8080/login -d '{"username":"admin","password":"admin123"}'

TOKEN=...   # from the response

# instances
curl -s localhost:8080/v1/instances -H "Authorization: Bearer $TOKEN"
curl -s -X POST localhost:8080/v1/instances -H "Authorization: Bearer $TOKEN" \
  -d '{"name":"web-1","type":"t3.micro","image_id":"ami-ubuntu-2204"}'
curl -s -X PUT localhost:8080/v1/instances/<id>/stop -H "Authorization: Bearer $TOKEN"

# groups
curl -s -X POST localhost:8080/v1/groups -H "Authorization: Bearer $TOKEN" -d '{"name":"prod"}'
curl -s -X POST localhost:8080/v1/groups/1/members -H "Authorization: Bearer $TOKEN" \
  -d '{"instance_ids":["i-abc","i-def"]}'
curl -s -X POST localhost:8080/v1/groups/1/stop -H "Authorization: Bearer $TOKEN"

# schedule: stop the "prod" group every weekday at 19:00
curl -s -X POST localhost:8080/v1/schedules -H "Authorization: Bearer $TOKEN" \
  -d '{"name":"nightly-stop","target_type":"group","target_id":"1","action":"stop","cron_expr":"0 19 * * 1-5","enabled":true}'

# pause / resume / run a schedule now
curl -s -X PATCH localhost:8080/v1/schedules/1 -H "Authorization: Bearer $TOKEN" -d '{"enabled":false}'
curl -s -X POST  localhost:8080/v1/schedules/1/run -H "Authorization: Bearer $TOKEN"

# jobs + cost
curl -s localhost:8080/v1/jobs -H "Authorization: Bearer $TOKEN"
curl -s -X POST localhost:8080/v1/jobs/<id>/retry -H "Authorization: Bearer $TOKEN"
curl -s localhost:8080/v1/cost/total -H "Authorization: Bearer $TOKEN"
curl -s localhost:8080/v1/cost/export.csv -H "Authorization: Bearer $TOKEN" -o cost-report.csv

# users (admin)
curl -s localhost:8080/v1/users -H "Authorization: Bearer $TOKEN"
curl -s -X POST localhost:8080/v1/users -H "Authorization: Bearer $TOKEN" \
  -d '{"username":"ops2","password":"s3cret","role":"operator"}'
curl -s -X DELETE localhost:8080/v1/users/<id> -H "Authorization: Bearer $TOKEN"

# change own password (any role; rotates the bearer token too)
curl -s -X POST localhost:8080/v1/users/change-password -H "Authorization: Bearer $TOKEN" \
  -d '{"old_password":"admin123","new_password":"n3w-pass"}'

# observability (no auth)
curl -s localhost:8080/metrics
curl -s localhost:8080/health
```

Cron is standard 5-field (`min hour dom mon dow`).

## Configuration

| Variable | Default | Description |
|---|---|---|
| `PORT` | `8080` | HTTP port |
| `DATABASE_URL` | _(empty)_ | Postgres DSN; if empty, SQLite is used |
| `SQLITE_PATH` | `scheduler.db` | SQLite file path |
| `TICKER_INTERVAL_SEC` | `15` | how often due schedules are checked |
| `SEED_INSTANCES` | `6` | demo instances created on boot |
| `WEB_DIR` | `web` | static dashboard directory |
| `ADMIN_PASSWORD` / `OPERATOR_PASSWORD` / `VIEWER_PASSWORD` | `<user>123` | seeded account passwords |

## Testing

```bash
go test ./...          # all tests
go test ./... -race    # with the race detector
```

Tests cover the provider lifecycle (incl. a concurrent race test), the store,
service logic (cron next-run, action execution, due-schedule advancement),
cost summarization, Casbin enforcement, and the HTTP layer end to end (auth,
RBAC, group/schedule flow, user management, password/token rotation, job
retry, CSV export).

## Scope & design decisions

A few things are deliberately simple:

- **One target per schedule** (a group or a single instance). Multi-target
  schedules add a join table and UI complexity for little gain — creating two
  schedules expresses the same thing.
- **Actions are start/stop only.** Reboot exists as a direct instance op but is
  not schedulable; scheduling reboots is rarely what you want without
  orchestration-level health checks.
- **No NICs / security groups / volume management.** Those belong to the cloud
  provider's own console; this service is about *when* instances run, not
  *how* they are wired.
- **Cost model is list-price only** (hourly rate x 730h for running
  instances). Real billing data would come from the provider's billing API.

## Tech

Go, Gin, GORM (Postgres / pure-Go SQLite), Casbin (RBAC), robfig/cron, bcrypt,
Docker. No CGO.
