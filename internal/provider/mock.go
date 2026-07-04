package provider

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// MockProvider is an in-memory, concurrency-safe Provider that emulates an
// AWS-EC2-style compute service. State transitions are applied immediately so
// the rest of the system (scheduler, API) behaves deterministically in tests.
type MockProvider struct {
	mu        sync.RWMutex
	instances map[string]*Instance
	types     []InstanceType
	images    []Image
	now       func() time.Time
}

// NewMockProvider returns a provider pre-loaded with instance types and images.
func NewMockProvider() *MockProvider {
	return &MockProvider{
		instances: make(map[string]*Instance),
		now:       time.Now,
		types: []InstanceType{
			{Name: "t3.micro", VCPU: 2, MemoryGB: 1, HourlyUSD: 0.0104},
			{Name: "t3.small", VCPU: 2, MemoryGB: 2, HourlyUSD: 0.0208},
			{Name: "t3.medium", VCPU: 2, MemoryGB: 4, HourlyUSD: 0.0416},
			{Name: "m5.large", VCPU: 2, MemoryGB: 8, HourlyUSD: 0.096},
			{Name: "c5.xlarge", VCPU: 4, MemoryGB: 8, HourlyUSD: 0.17},
		},
		images: []Image{
			{ID: "ami-ubuntu-2204", Name: "Ubuntu 22.04 LTS", OS: "linux"},
			{ID: "ami-debian-12", Name: "Debian 12", OS: "linux"},
			{ID: "ami-amazon-linux-2023", Name: "Amazon Linux 2023", OS: "linux"},
		},
	}
}

// Seed creates n demo instances (running) for local/dev use.
func (m *MockProvider) Seed(n int) {
	azs := []string{"eu-central-1a", "eu-central-1b", "eu-central-1c"}
	for i := 0; i < n; i++ {
		t := m.types[i%len(m.types)]
		img := m.images[i%len(m.images)]
		_, _ = m.CreateInstance(context.Background(), CreateSpec{
			Name:    fmt.Sprintf("demo-%02d", i+1),
			Type:    t.Name,
			ImageID: img.ID,
			AZ:      azs[i%len(azs)],
		})
	}
}

func (m *MockProvider) typeExists(name string) bool {
	for _, t := range m.types {
		if t.Name == name {
			return true
		}
	}
	return false
}

func (m *MockProvider) imageExists(id string) bool {
	for _, im := range m.images {
		if im.ID == id {
			return true
		}
	}
	return false
}

// ListInstances returns all non-terminated instances, sorted by name.
func (m *MockProvider) ListInstances(_ context.Context) ([]Instance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Instance, 0, len(m.instances))
	for _, in := range m.instances {
		out = append(out, *in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// GetInstance returns a single instance or ErrNotFound.
func (m *MockProvider) GetInstance(_ context.Context, id string) (Instance, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	in, ok := m.instances[id]
	if !ok {
		return Instance{}, ErrNotFound
	}
	return *in, nil
}

// CreateInstance provisions a new running instance.
func (m *MockProvider) CreateInstance(_ context.Context, spec CreateSpec) (Instance, error) {
	if spec.Name == "" || !m.typeExists(spec.Type) || !m.imageExists(spec.ImageID) {
		return Instance{}, fmt.Errorf("%w: name=%q type=%q image=%q", ErrInvalidSpec, spec.Name, spec.Type, spec.ImageID)
	}
	az := spec.AZ
	if az == "" {
		az = "eu-central-1a"
	}
	in := &Instance{
		ID:        "i-" + uuid.NewString()[:12],
		Name:      spec.Name,
		Type:      spec.Type,
		ImageID:   spec.ImageID,
		State:     StateRunning,
		AZ:        az,
		PrivateIP: fmt.Sprintf("10.0.%d.%d", rand.Intn(256), rand.Intn(254)+1),
		CreatedAt: m.now().UTC(),
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instances[in.ID] = in
	return *in, nil
}

// StartInstance moves a stopped instance to running. Starting a running
// instance is a no-op (idempotent), matching EC2 semantics.
func (m *MockProvider) StartInstance(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.instances[id]
	if !ok {
		return ErrNotFound
	}
	if in.State == StateRunning {
		return nil
	}
	if in.State != StateStopped {
		return fmt.Errorf("%w: cannot start from %s", ErrInvalidState, in.State)
	}
	in.State = StateRunning
	return nil
}

// StopInstance moves a running instance to stopped. Stopping a stopped
// instance is a no-op (idempotent).
func (m *MockProvider) StopInstance(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.instances[id]
	if !ok {
		return ErrNotFound
	}
	if in.State == StateStopped {
		return nil
	}
	if in.State != StateRunning {
		return fmt.Errorf("%w: cannot stop from %s", ErrInvalidState, in.State)
	}
	in.State = StateStopped
	return nil
}

// RebootInstance requires a running instance.
func (m *MockProvider) RebootInstance(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.instances[id]
	if !ok {
		return ErrNotFound
	}
	if in.State != StateRunning {
		return fmt.Errorf("%w: cannot reboot from %s", ErrInvalidState, in.State)
	}
	return nil
}

// DeleteInstance removes an instance.
func (m *MockProvider) DeleteInstance(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[id]; !ok {
		return ErrNotFound
	}
	delete(m.instances, id)
	return nil
}

// ListImages returns available images.
func (m *MockProvider) ListImages(_ context.Context) ([]Image, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]Image(nil), m.images...), nil
}

// ListInstanceTypes returns available instance types with pricing.
func (m *MockProvider) ListInstanceTypes(_ context.Context) ([]InstanceType, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]InstanceType(nil), m.types...), nil
}
