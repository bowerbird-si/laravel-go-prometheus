package prometheus_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-prometheus"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	registry := prometheus.NewRegistry()
	if err := registry.RegisterCounter("jobs_total", "Jobs processed."); err != nil {
		panic(err)
	}
	if err := registry.IncCounter("jobs_total", []prometheus.Label{{Name: "outcome", Value: "ok"}}, 1); err != nil {
		panic(err)
	}
	if err := registry.RegisterGauge("queue_depth", "Queued jobs."); err != nil {
		panic(err)
	}
	if err := registry.SetGauge("queue_depth", nil, 3.0); err != nil {
		panic(err)
	}
	if err := registry.RegisterHistogram("job_duration_seconds", "Job duration in seconds.", []float64{0.1, 0.5, 1.0}); err != nil {
		panic(err)
	}
	if err := registry.ObserveHistogram("job_duration_seconds", nil, 0.25); err != nil {
		panic(err)
	}

	fmt.Print(registry.RenderText())
	// Output:
	// # HELP job_duration_seconds Job duration in seconds.
	// # TYPE job_duration_seconds histogram
	// job_duration_seconds_bucket{le="0.1"} 0
	// job_duration_seconds_bucket{le="0.5"} 1
	// job_duration_seconds_bucket{le="1"} 1
	// job_duration_seconds_bucket{le="+Inf"} 1
	// job_duration_seconds_sum 0.25
	// job_duration_seconds_count 1
	// # HELP jobs_total Jobs processed.
	// # TYPE jobs_total counter
	// jobs_total{outcome="ok"} 1
	// # HELP queue_depth Queued jobs.
	// # TYPE queue_depth gauge
	// queue_depth 3
}
