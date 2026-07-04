-- Reference schema. At runtime the app uses GORM AutoMigrate, so this file is
-- documentation / a starting point for managed migrations.

CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    username      TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL,            -- admin | operator | viewer
    token         TEXT UNIQUE NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS groups (
    id          SERIAL PRIMARY KEY,
    name        TEXT UNIQUE NOT NULL,
    description TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS group_members (
    id          SERIAL PRIMARY KEY,
    group_id    INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    instance_id TEXT NOT NULL,
    UNIQUE (group_id, instance_id)
);

CREATE TABLE IF NOT EXISTS schedules (
    id          SERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    target_type TEXT NOT NULL,              -- group | instance
    target_id   TEXT NOT NULL,
    action      TEXT NOT NULL,              -- start | stop
    cron_expr   TEXT NOT NULL,
    enabled     BOOLEAN NOT NULL DEFAULT true,
    next_run_at TIMESTAMPTZ,
    last_run_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS jobs (
    id             TEXT PRIMARY KEY,
    schedule_id    INTEGER,
    action         TEXT NOT NULL,
    target_type    TEXT NOT NULL,
    target_id      TEXT NOT NULL,
    status         TEXT NOT NULL,           -- pending | running | success | failed
    message        TEXT,
    affected_count INTEGER NOT NULL DEFAULT 0,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at    TIMESTAMPTZ
);
