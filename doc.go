// Package prometheus provides an in-memory Prometheus 0.0.4 text-exposition
// registry for counters, gauges, and cumulative histograms.
//
// Create a [Registry] with [NewRegistry], record metrics with
// [Registry.IncCounter], [Registry.SetGauge], and [Registry.ObserveHistogram],
// and render deterministic Prometheus 0.0.4 text output with
// [Registry.RenderText] or [Registry.Handler].
//
// For Laravel for Go v0.7.0 HTTP duration middleware and /metrics scrape
// responses, import subpackage
// [github.com/bowerbird-si/laravel-go-prometheus/laravelprometheus].
package prometheus
