// Package data holds the persistence models and a GORM-backed store.
package data

import "time"

// Role enumerates RBAC roles.
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
)

// Target types for schedules/jobs.
const (
	TargetGroup    = "group"
	TargetInstance = "instance"
)

// Actions a schedule/job can perform.
const (
	ActionStart = "start"
	ActionStop  = "stop"
)

// Job statuses.
const (
	JobPending = "pending"
	JobRunning = "running"
	JobSuccess = "success"
	JobFailed  = "failed"
)

// User is a local account used for login + RBAC.
type User struct {
	ID           string    `gorm:"primaryKey" json:"id"`
	Username     string    `gorm:"uniqueIndex" json:"username"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	Token        string    `gorm:"uniqueIndex" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

// Group is a named set of instances, used to operate on many at once.
type Group struct {
	ID          uint          `gorm:"primaryKey" json:"id"`
	Name        string        `gorm:"uniqueIndex" json:"name"`
	Description string        `json:"description"`
	CreatedAt   time.Time     `json:"created_at"`
	Members     []GroupMember `gorm:"constraint:OnDelete:CASCADE;" json:"-"`
}

// GroupMember links a group to a provider instance id.
type GroupMember struct {
	ID         uint   `gorm:"primaryKey" json:"id"`
	GroupID    uint   `gorm:"index:idx_group_instance,unique" json:"group_id"`
	InstanceID string `gorm:"index:idx_group_instance,unique" json:"instance_id"`
}

// Schedule runs an action against a target on a cron expression.
type Schedule struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	Name       string     `json:"name"`
	TargetType string     `json:"target_type"` // group | instance
	TargetID   string     `json:"target_id"`   // group id (as string) or instance id
	Action     string     `json:"action"`      // start | stop
	CronExpr   string     `json:"cron_expr"`
	Enabled    bool       `json:"enabled"`
	NextRunAt  *time.Time `json:"next_run_at"`
	LastRunAt  *time.Time `json:"last_run_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Job records one execution (manual or scheduled).
type Job struct {
	ID            string     `gorm:"primaryKey" json:"id"`
	ScheduleID    *uint      `json:"schedule_id"`
	Actor         string     `json:"actor"` // username, or "system" for scheduled runs
	Action        string     `json:"action"`
	TargetType    string     `json:"target_type"`
	TargetID      string     `json:"target_id"`
	Status        string     `json:"status"`
	Message       string     `json:"message"`
	AffectedCount int        `json:"affected_count"`
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at"`
}
