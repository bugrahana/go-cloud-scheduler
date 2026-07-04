// Package ticker runs due schedules in the background on a fixed interval.
package ticker

import (
	"context"
	"log/slog"
	"time"

	"github.com/bugrahana/go-cloud-scheduler/internal/service"
)

// Ticker periodically executes due schedules.
type Ticker struct {
	svc      *service.Service
	interval time.Duration
	log      *slog.Logger
}

// New creates a Ticker.
func New(svc *service.Service, interval time.Duration, log *slog.Logger) *Ticker {
	return &Ticker{svc: svc, interval: interval, log: log}
}

// Run blocks until ctx is cancelled, firing due schedules each interval.
func (t *Ticker) Run(ctx context.Context) {
	t.log.Info("ticker started", "interval", t.interval.String())
	tk := time.NewTicker(t.interval)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			t.log.Info("ticker stopped")
			return
		case <-tk.C:
			jobs, err := t.svc.RunDueSchedules(ctx)
			if err != nil {
				t.log.Error("run due schedules", "error", err)
				continue
			}
			for _, j := range jobs {
				t.log.Info("schedule fired",
					"job_id", j.ID, "action", j.Action,
					"target", j.TargetType+":"+j.TargetID,
					"status", j.Status, "affected", j.AffectedCount)
			}
		}
	}
}
