// Package service holds the business logic: resolving schedule/job targets,
// executing start/stop actions against the provider, and recording jobs.
package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// Service coordinates the store and the cloud provider.
type Service struct {
	store *data.Store
	prov  provider.Provider
	now   func() time.Time
}

// New builds a Service.
func New(store *data.Store, prov provider.Provider) *Service {
	return &Service{store: store, prov: prov, now: time.Now}
}

// Store exposes the underlying store (handlers reuse it for reads).
func (s *Service) Store() *data.Store { return s.store }

// Provider exposes the underlying provider.
func (s *Service) Provider() provider.Provider { return s.prov }

// ValidateCron parses a 5-field cron expression.
func ValidateCron(expr string) error {
	_, err := cronParser.Parse(expr)
	return err
}

// NextRun returns the next fire time for a cron expression after `from`.
func NextRun(expr string, from time.Time) (time.Time, error) {
	sched, err := cronParser.Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	return sched.Next(from), nil
}

// resolveTargets turns a target (group or instance) into instance ids.
func (s *Service) resolveTargets(targetType, targetID string) ([]string, error) {
	switch targetType {
	case data.TargetInstance:
		return []string{targetID}, nil
	case data.TargetGroup:
		gid, err := strconv.ParseUint(targetID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid group id %q: %w", targetID, err)
		}
		return s.store.GroupMemberIDs(uint(gid))
	default:
		return nil, fmt.Errorf("unknown target type %q", targetType)
	}
}

// RunAction executes start/stop against the resolved targets and records a Job.
// scheduleID is nil for manual runs. The returned Job is always persisted, even
// when some instances fail, so the outcome is auditable.
func (s *Service) RunAction(ctx context.Context, action, targetType, targetID string, scheduleID *uint, actor string) (*data.Job, error) {
	if action != data.ActionStart && action != data.ActionStop {
		return nil, fmt.Errorf("unknown action %q", action)
	}
	ids, err := s.resolveTargets(targetType, targetID)
	if err != nil {
		return nil, err
	}

	job := &data.Job{
		ID:         uuid.NewString(),
		ScheduleID: scheduleID,
		Actor:      actor,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Status:     data.JobRunning,
		CreatedAt:  s.now().UTC(),
	}
	if err := s.store.CreateJob(job); err != nil {
		return nil, err
	}

	var failed int
	var firstErr error
	for _, id := range ids {
		var e error
		if action == data.ActionStart {
			e = s.prov.StartInstance(ctx, id)
		} else {
			e = s.prov.StopInstance(ctx, id)
		}
		if e != nil {
			failed++
			if firstErr == nil {
				firstErr = e
			}
		}
	}

	finished := s.now().UTC()
	job.FinishedAt = &finished
	job.AffectedCount = len(ids) - failed
	if firstErr != nil {
		job.Status = data.JobFailed
		job.Message = fmt.Sprintf("%d/%d failed: %v", failed, len(ids), firstErr)
	} else {
		job.Status = data.JobSuccess
		job.Message = fmt.Sprintf("%s on %d instance(s)", action, len(ids))
	}
	if err := s.store.SaveJob(job); err != nil {
		return job, err
	}
	return job, nil
}

// validateTarget ensures the schedule/action target actually exists.
func (s *Service) validateTarget(ctx context.Context, targetType, targetID string) error {
	switch targetType {
	case data.TargetInstance:
		if _, err := s.prov.GetInstance(ctx, targetID); err != nil {
			return fmt.Errorf("instance %q not found", targetID)
		}
	case data.TargetGroup:
		gid, err := strconv.ParseUint(targetID, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid group id %q", targetID)
		}
		if _, err := s.store.GetGroup(uint(gid)); err != nil {
			return fmt.Errorf("group %q not found", targetID)
		}
	default:
		return fmt.Errorf("unknown target type %q", targetType)
	}
	return nil
}

// CreateSchedule validates cron + target, computes the first run and persists.
func (s *Service) CreateSchedule(ctx context.Context, sc *data.Schedule) error {
	if err := ValidateCron(sc.CronExpr); err != nil {
		return fmt.Errorf("invalid cron %q: %w", sc.CronExpr, err)
	}
	if sc.Action != data.ActionStart && sc.Action != data.ActionStop {
		return fmt.Errorf("unknown action %q", sc.Action)
	}
	if err := s.validateTarget(ctx, sc.TargetType, sc.TargetID); err != nil {
		return err
	}
	next, err := NextRun(sc.CronExpr, s.now())
	if err != nil {
		return err
	}
	sc.NextRunAt = &next
	return s.store.CreateSchedule(sc)
}

// SetScheduleEnabled pauses or resumes a schedule. Resuming recomputes the
// next run so a long-paused schedule does not fire for every missed slot.
func (s *Service) SetScheduleEnabled(id uint, enabled bool) (*data.Schedule, error) {
	sc, err := s.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	sc.Enabled = enabled
	if enabled {
		next, err := NextRun(sc.CronExpr, s.now())
		if err != nil {
			return nil, err
		}
		sc.NextRunAt = &next
	}
	if err := s.store.SaveSchedule(sc); err != nil {
		return nil, err
	}
	return sc, nil
}

// RunScheduleNow executes a schedule's action immediately without touching its
// next scheduled run.
func (s *Service) RunScheduleNow(ctx context.Context, id uint, actor string) (*data.Job, error) {
	sc, err := s.store.GetSchedule(id)
	if err != nil {
		return nil, err
	}
	return s.RunAction(ctx, sc.Action, sc.TargetType, sc.TargetID, &sc.ID, actor)
}

// RetryJob re-runs a failed job's action as a new job. Only failed jobs can
// be retried; the original job is left untouched for the audit trail.
func (s *Service) RetryJob(ctx context.Context, jobID, actor string) (*data.Job, error) {
	j, err := s.store.GetJob(jobID)
	if err != nil {
		return nil, err
	}
	if j.Status != data.JobFailed {
		return nil, fmt.Errorf("only failed jobs can be retried (job is %s)", j.Status)
	}
	return s.RunAction(ctx, j.Action, j.TargetType, j.TargetID, j.ScheduleID, actor)
}

// RunDueSchedules executes every schedule that is due, advancing its next run.
// It returns the jobs it created. Used by the background ticker.
func (s *Service) RunDueSchedules(ctx context.Context) ([]*data.Job, error) {
	due, err := s.store.DueSchedules(s.now())
	if err != nil {
		return nil, err
	}
	var jobs []*data.Job
	for i := range due {
		sc := due[i]
		job, err := s.RunAction(ctx, sc.Action, sc.TargetType, sc.TargetID, &sc.ID, "system")
		if err != nil {
			return jobs, err
		}
		jobs = append(jobs, job)

		last := s.now().UTC()
		sc.LastRunAt = &last
		next, err := NextRun(sc.CronExpr, last)
		if err != nil {
			return jobs, err
		}
		sc.NextRunAt = &next
		if err := s.store.SaveSchedule(&sc); err != nil {
			return jobs, err
		}
	}
	return jobs, nil
}
