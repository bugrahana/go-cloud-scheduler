package cost

import (
	"context"
	"testing"

	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
)

func TestSummarize(t *testing.T) {
	ctx := context.Background()
	p := provider.NewMockProvider()
	// two t3.micro (0.0104/h) running, one stopped
	a, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "a", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	p.CreateInstance(ctx, provider.CreateSpec{Name: "b", Type: "t3.micro", ImageID: "ami-ubuntu-2204"})
	c, _ := p.CreateInstance(ctx, provider.CreateSpec{Name: "c", Type: "m5.large", ImageID: "ami-ubuntu-2204"})
	_ = a
	_ = p.StopInstance(ctx, c.ID)

	s, err := Summarize(ctx, p)
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	if s.RunningCount != 2 || s.StoppedCount != 1 {
		t.Fatalf("counts: running=%d stopped=%d", s.RunningCount, s.StoppedCount)
	}
	// running cost = 2 * 0.0104 * 730 = 15.184 -> 15.18
	if s.TotalMonthlyUSD < 15.0 || s.TotalMonthlyUSD > 15.5 {
		t.Fatalf("total monthly = %v", s.TotalMonthlyUSD)
	}
	// savings from the stopped m5.large = 0.096 * 730 = 70.08
	if s.PotentialSavingsUSD < 69 || s.PotentialSavingsUSD > 71 {
		t.Fatalf("savings = %v", s.PotentialSavingsUSD)
	}
	if len(s.TopInstances) == 0 {
		t.Fatal("no top instances")
	}
}
