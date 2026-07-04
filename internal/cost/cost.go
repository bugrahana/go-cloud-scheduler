// Package cost produces a simple cost summary from the provider's instances
// and instance-type pricing. Running instances incur compute cost; stopped
// instances incur none, which is what makes the scheduler valuable.
package cost

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"sort"

	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
)

// HoursPerMonth is the conventional billing month length used by AWS.
const HoursPerMonth = 730.0

// InstanceCost is the monthly cost line for one instance.
type InstanceCost struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	State      string  `json:"state"`
	HourlyUSD  float64 `json:"hourly_usd"`
	MonthlyUSD float64 `json:"monthly_usd"`
}

// TypeCost aggregates cost by instance type.
type TypeCost struct {
	Type       string  `json:"type"`
	Count      int     `json:"count"`
	MonthlyUSD float64 `json:"monthly_usd"`
}

// Summary is the overall cost picture.
type Summary struct {
	TotalMonthlyUSD     float64        `json:"total_monthly_usd"`     // currently-running cost
	FullMonthlyUSD      float64        `json:"full_monthly_usd"`      // if everything ran 24/7
	PotentialSavingsUSD float64        `json:"potential_savings_usd"` // saved by currently-stopped instances
	RunningCount        int            `json:"running_count"`
	StoppedCount        int            `json:"stopped_count"`
	ByType              []TypeCost     `json:"by_type"`
	TopInstances        []InstanceCost `json:"top_instances"`
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }

// Summarize computes the cost summary across all instances.
func Summarize(ctx context.Context, p provider.Provider) (Summary, error) {
	instances, err := p.ListInstances(ctx)
	if err != nil {
		return Summary{}, err
	}
	types, err := p.ListInstanceTypes(ctx)
	if err != nil {
		return Summary{}, err
	}
	rate := make(map[string]float64, len(types))
	for _, t := range types {
		rate[t.Name] = t.HourlyUSD
	}

	var sum Summary
	byType := map[string]*TypeCost{}
	lines := make([]InstanceCost, 0, len(instances))

	for _, in := range instances {
		hourly := rate[in.Type]
		fullMonthly := hourly * HoursPerMonth
		running := in.State == provider.StateRunning
		monthly := 0.0
		if running {
			monthly = fullMonthly
			sum.RunningCount++
		} else {
			sum.StoppedCount++
			sum.PotentialSavingsUSD += fullMonthly
		}
		sum.TotalMonthlyUSD += monthly
		sum.FullMonthlyUSD += fullMonthly

		tc, ok := byType[in.Type]
		if !ok {
			tc = &TypeCost{Type: in.Type}
			byType[in.Type] = tc
		}
		tc.Count++
		tc.MonthlyUSD += monthly

		lines = append(lines, InstanceCost{
			ID: in.ID, Name: in.Name, Type: in.Type, State: string(in.State),
			HourlyUSD: hourly, MonthlyUSD: round2(monthly),
		})
	}

	for _, tc := range byType {
		tc.MonthlyUSD = round2(tc.MonthlyUSD)
		sum.ByType = append(sum.ByType, *tc)
	}
	sort.Slice(sum.ByType, func(i, j int) bool { return sum.ByType[i].MonthlyUSD > sum.ByType[j].MonthlyUSD })

	sort.Slice(lines, func(i, j int) bool { return lines[i].MonthlyUSD > lines[j].MonthlyUSD })
	if len(lines) > 5 {
		lines = lines[:5]
	}
	sum.TopInstances = lines

	sum.TotalMonthlyUSD = round2(sum.TotalMonthlyUSD)
	sum.FullMonthlyUSD = round2(sum.FullMonthlyUSD)
	sum.PotentialSavingsUSD = round2(sum.PotentialSavingsUSD)
	return sum, nil
}

// Lines returns the per-instance cost lines for every instance, sorted by
// monthly cost descending. Unlike Summary.TopInstances it is not truncated.
func Lines(ctx context.Context, p provider.Provider) ([]InstanceCost, error) {
	instances, err := p.ListInstances(ctx)
	if err != nil {
		return nil, err
	}
	types, err := p.ListInstanceTypes(ctx)
	if err != nil {
		return nil, err
	}
	rate := make(map[string]float64, len(types))
	for _, t := range types {
		rate[t.Name] = t.HourlyUSD
	}
	lines := make([]InstanceCost, 0, len(instances))
	for _, in := range instances {
		hourly := rate[in.Type]
		monthly := 0.0
		if in.State == provider.StateRunning {
			monthly = hourly * HoursPerMonth
		}
		lines = append(lines, InstanceCost{
			ID: in.ID, Name: in.Name, Type: in.Type, State: string(in.State),
			HourlyUSD: hourly, MonthlyUSD: round2(monthly),
		})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].MonthlyUSD > lines[j].MonthlyUSD })
	return lines, nil
}

// WriteCSV writes the cost lines as CSV: header row then one row per instance.
func WriteCSV(w io.Writer, lines []InstanceCost) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"id", "name", "type", "state", "hourly_usd", "monthly_usd"}); err != nil {
		return err
	}
	for _, l := range lines {
		rec := []string{l.ID, l.Name, l.Type, l.State,
			fmt.Sprintf("%.4f", l.HourlyUSD), fmt.Sprintf("%.2f", l.MonthlyUSD)}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}
