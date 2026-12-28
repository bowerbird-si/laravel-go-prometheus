# Getting started

Install the module, record counters, gauges, and histograms in a `prometheus.Registry`, and attach `laravelprometheus.RecordHTTPMetrics` to a Laravel for Go application.

## Install

Use Go 1.27 or later. The root `prometheus` package uses only the Go standard library; the `laravelprometheus` subpackage targets Laravel for Go v0.7.0.

```shellscript
go get github.com/bowerbird-si/laravel-go-prometheus
```

## Record custom metrics

The [quick-start example](../example_test.go) creates an empty `prometheus.Registry`, registers a counter, gauge, and histogram, records samples, and renders Prometheus 0.0.4 text with `RenderText()`.

```go
registry := prometheus.NewRegistry()
_ = registry.RegisterCounter("jobs_total", "Jobs processed.")
_ = registry.IncCounter("jobs_total", []prometheus.Label{{Name: "outcome", Value: "ok"}}, 1)
_ = registry.RegisterGauge("queue_depth", "Queued jobs.")
_ = registry.SetGauge("queue_depth", nil, 3.0)
_ = registry.RegisterHistogram("job_duration_seconds", "Job duration in seconds.", []float64{0.1, 0.5, 1.0})
_ = registry.ObserveHistogram("job_duration_seconds", nil, 0.25)

text := registry.RenderText()
```

- Counters and gauges can be registered up front with `RegisterCounter` and `RegisterGauge` to set `# HELP` text, or auto-registered on first `IncCounter` or `SetGauge` call.
- Histograms require explicit registration with `RegisterHistogram` so bucket boundaries are validated before any `ObserveHistogram` call.
- Empty label values merge with omitted labels after validating label names, duplicates, and reserved labels.
- Share one `*prometheus.Registry` pointer across goroutines, handlers, and middleware; all reads and writes are synchronized.

## Track Laravel for Go HTTP requests and serve `/metrics`

See [`laravelprometheus/example_test.go`](../laravelprometheus/example_test.go) for a complete setup. Prepend `laravelprometheus.New(registry)` to `m.API`, `m.Web`, or `m.Global`, and expose `laravelprometheus.MetricsResponse(registry)` on `GET /metrics`.

```go
registry := prometheus.NewRegistry()
metrics, err := laravelprometheus.New(registry)
if err != nil {
	return err
}

opts := laravel.Options{
	Middleware: func(m *laravel.Middleware, _ *config.Config) {
		m.API.Prepend(metrics)
	},
	Routes: laravel.Routes{
		API: func(route *routing.Router, _ *config.Config) {
			route.Get("/items/{item}", func(*web.Request) *web.Response {
				return web.Text("Item")
			})
		},
		Bare: func(route *routing.Router, _ *config.Config) {
			route.Get("/metrics", func(*web.Request) *web.Response {
				return laravelprometheus.MetricsResponse(registry)
			})
		},
	},
}
```

| Default setting | Value |
| --- | --- |
| Request counter | `http_requests_total` |
| Duration histogram | `http_request_duration_seconds` |
| Duration buckets (seconds) | `0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0` |
| Labels | `method`, `route`, `status` (`*web.Response` status returned through middleware) |
| Scrape response headers | `Content-Type: text/plain; version=0.0.4; charset=utf-8`, `Cache-Control: no-store` |

Note that `status` reflects the `*web.Response` status returned through the middleware chain (defaulting `0` to `200` and `nil` to `204`). Responses written directly by Laravel's Kernel after middleware returns — such as `web.File` range requests (`206 Partial Content`) or standard `http.Handler` routes — may transmit a different final HTTP status on the wire.

Protect your `/metrics` endpoint at the network or route layer so internal operational metrics are not exposed publicly.

Read the [cookbook](cookbook.md) for custom prefixes, histogram buckets, path exclusions, and standalone `net/http` usage, or see [Differences from the Rust package](differences-from-rust.md).
