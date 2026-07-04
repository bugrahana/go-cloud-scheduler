// Package provider abstracts a cloud compute backend behind a narrow,
// AWS-EC2-shaped interface. A self-contained in-memory mock (MockProvider)
// implements it so the whole system runs and is fully testable without any
// external cloud; a real aws-sdk-go-v2 implementation could be dropped in
// later.
package provider

import (
	"context"
	"errors"
	"time"
)

// State mirrors the lifecycle states of an EC2 instance.
type State string

const (
	StatePending    State = "pending"
	StateRunning    State = "running"
	StateStopping   State = "stopping"
	StateStopped    State = "stopped"
	StateTerminated State = "terminated"
)

// Instance is a compute instance, shaped after an EC2 instance.
type Instance struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	ImageID   string    `json:"image_id"`
	State     State     `json:"state"`
	AZ        string    `json:"az"`
	PrivateIP string    `json:"private_ip"`
	CreatedAt time.Time `json:"created_at"`
}

// InstanceType is an EC2-like instance type with pricing.
type InstanceType struct {
	Name      string  `json:"name"`
	VCPU      int     `json:"vcpu"`
	MemoryGB  float64 `json:"memory_gb"`
	HourlyUSD float64 `json:"hourly_usd"`
}

// Image is a machine image (AMI-like).
type Image struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	OS   string `json:"os"`
}

// CreateSpec describes a new instance.
type CreateSpec struct {
	Name    string
	Type    string
	ImageID string
	AZ      string
}

// Provider is a cloud compute backend.
type Provider interface {
	ListInstances(ctx context.Context) ([]Instance, error)
	GetInstance(ctx context.Context, id string) (Instance, error)
	CreateInstance(ctx context.Context, spec CreateSpec) (Instance, error)
	StartInstance(ctx context.Context, id string) error
	StopInstance(ctx context.Context, id string) error
	RebootInstance(ctx context.Context, id string) error
	DeleteInstance(ctx context.Context, id string) error
	ListImages(ctx context.Context) ([]Image, error)
	ListInstanceTypes(ctx context.Context) ([]InstanceType, error)
}

var (
	// ErrNotFound is returned when an instance id does not exist.
	ErrNotFound = errors.New("instance not found")
	// ErrInvalidSpec is returned for an unknown instance type or image.
	ErrInvalidSpec = errors.New("invalid instance spec")
	// ErrInvalidState is returned when an operation is not allowed in the
	// instance's current state (e.g. rebooting a stopped instance).
	ErrInvalidState = errors.New("operation not allowed in current state")
)
