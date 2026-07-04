package api

import (
	"context"

	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/service"
	"github.com/prometheus/client_golang/prometheus"
)

// metricsCollector exposes live scheduler state to Prometheus. Values are
// computed on scrape from the provider and the store.
type metricsCollector struct {
	svc              *service.Service
	instancesByState *prometheus.Desc
	schedulesEnabled *prometheus.Desc
	schedulesTotal   *prometheus.Desc
	jobsByStatus     *prometheus.Desc
}

func newMetricsCollector(svc *service.Service) *metricsCollector {
	return &metricsCollector{
		svc:              svc,
		instancesByState: prometheus.NewDesc("scheduler_instances", "Instances by state.", []string{"state"}, nil),
		schedulesEnabled: prometheus.NewDesc("scheduler_schedules_enabled", "Number of enabled schedules.", nil, nil),
		schedulesTotal:   prometheus.NewDesc("scheduler_schedules_total", "Total number of schedules.", nil, nil),
		jobsByStatus:     prometheus.NewDesc("scheduler_jobs", "Jobs by status.", []string{"status"}, nil),
	}
}

func (c *metricsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.instancesByState
	ch <- c.schedulesEnabled
	ch <- c.schedulesTotal
	ch <- c.jobsByStatus
}

func (c *metricsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx := context.Background()

	if ins, err := c.svc.Provider().ListInstances(ctx); err == nil {
		byState := map[string]int{}
		for _, i := range ins {
			byState[string(i.State)]++
		}
		for st, n := range byState {
			ch <- prometheus.MustNewConstMetric(c.instancesByState, prometheus.GaugeValue, float64(n), st)
		}
	}

	if scs, err := c.svc.Store().ListSchedules(); err == nil {
		enabled := 0
		for _, s := range scs {
			if s.Enabled {
				enabled++
			}
		}
		ch <- prometheus.MustNewConstMetric(c.schedulesEnabled, prometheus.GaugeValue, float64(enabled))
		ch <- prometheus.MustNewConstMetric(c.schedulesTotal, prometheus.GaugeValue, float64(len(scs)))
	}

	if jobs, err := c.svc.Store().ListJobs(0); err == nil {
		byStatus := map[string]int{
			data.JobSuccess: 0, data.JobFailed: 0, data.JobRunning: 0, data.JobPending: 0,
		}
		for _, j := range jobs {
			byStatus[j.Status]++
		}
		for st, n := range byStatus {
			ch <- prometheus.MustNewConstMetric(c.jobsByStatus, prometheus.GaugeValue, float64(n), st)
		}
	}
}
