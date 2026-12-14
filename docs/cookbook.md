# Cookbook

Configure custom metric prefixes and histogram buckets, exclude scrape or health-check endpoints from HTTP metrics, and serve metrics from standard `net/http` handlers.

## Customize prefixes, buckets, and excluded paths

Use `laravelprometheus.NewBuilder(registry)` when your service needs a custom metric prefix, tailored latency buckets, or exact paths omitted from HTTP metrics (such as `/metrics` or `/health`).

```go
metrics, err := laravelprometheus.NewBuilder(registry).
	WithPrefix("api_http").
	WithBuckets([]float64{0.01, 0.05, 0.25, 1.0, 5.0}).
	ExcludePaths("/metrics", "/health").
	Build()
```

- `Build()` validates the prefix and bucket boundaries and registers `<prefix>_requests_total` and `<prefix>_request_duration_seconds` atomically under one lock.
- Path exclusions match decoded `r.URL.Path` exactly regardless of HTTP method or query string (excluding `/metrics` omits `GET /metrics?fresh=1` and percent-encoded `/%6detrics` while keeping `/metrics/child`).
- Non-standard HTTP extension methods are collapsed to `method="OTHER"` and unmatched 404/405 paths use `route="unmatched"` so label cardinality stays bounded.

## Share one registry across handlers and middleware

Pass the same `*prometheus.Registry` pointer to `laravelprometheus.New` and to your application handlers or background workers so custom domain metrics and HTTP metrics appear in the same scrape response.

```go
func recordOrder(registry *prometheus.Registry, region string) error {
	return registry.IncCounter(
		"orders_created_total",
		[]prometheus.Label{{Name: "region", Value: region}},
		1,
	)
}
```

## Use without Laravel for Go

Import only `github.com/bowerbird-si/laravel-go-prometheus` in CLI tools, queue workers, or standard `net/http` services. Call `registry.RenderText()` to format the exposition string or mount `registry.Handler()` on any `http.ServeMux`:

```go
mux := http.NewServeMux()
mux.Handle("GET /metrics", registry.Handler())
```
