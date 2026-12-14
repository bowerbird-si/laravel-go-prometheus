# Differences from the Rust package

Compare the Go API, error handling, and Laravel for Go middleware behavior with the companion Rust package [`laravel-rust-prometheus`](https://oss.bowerbird.si/prometheus/).

Both packages implement the same Prometheus 0.0.4 text exposition format, identical validation rules (metric names, label names, `__` prefixes, reserved `le`, duplicate labels, empty label merging, strictly increasing finite buckets, type and histogram-suffix conflicts), and bounded HTTP metrics (`method`, `route`, `status`). The deliberate differences below follow Go and Laravel for Go idioms.

| Area | `laravel-rust-prometheus` (Rust) | `laravel-go-prometheus` (Go) |
| --- | --- | --- |
| Package split | Single crate with optional default `laravel` Cargo feature | Framework-free root package `prometheus` (Go stdlib only) plus `laravelprometheus` subpackage for Laravel for Go |
| Registry & sharing | `PrometheusRegistry` (`Clone` wrapping `Arc<RwLock<...>>`) | `*prometheus.Registry` (pointer shared across goroutines; zero value is also usable) |
| Default buckets | `DEFAULT_HTTP_DURATION_BUCKETS: &[f64]` slice constant | `DefaultHTTPDurationBuckets() []float64` returning a fresh slice copy so callers cannot mutate defaults |
| Error representation | Non-exhaustive `PrometheusError` enum | Sentinel errors (`ErrInvalidMetricName`, `ErrTypeConflict`, etc.) matched with `errors.Is`, plus `*TypeConflictError` and `*HistogramNameConflictError` for `errors.As` |
| Lock poisoning | `PrometheusError::RegistryPoisoned` when a write-lock holder panics | Go's `sync.RWMutex` does not poison on panic; `ErrNilRegistry` guards nil `*Registry` calls instead |
| Invalid UTF-8 in labels/help | Prevented at compile time by Rust `&str` | Normalized to U+FFFD before series keying (and in `# HELP` rendering) so `RenderText()` always emits valid UTF-8 without duplicate series |
| Global middleware route labels | Global middleware runs before routing and cannot read `Request` afterward, recording `route="unmatched"` for all requests | `RecordHTTPMetrics` reads `r.Route().URI` after `next(r)` returns, recording matched URI patterns even when registered in `m.Global` while keeping unmatched 404/405 paths as `route="unmatched"` |
| HTTP `status` label | Reads the Axum `Response::status()` returned by `next.run(request)` | Records the `*web.Response` status returned through the middleware pipeline (`0` defaults to `200`, `nil` to `204`); responses written later by Laravel's Kernel (such as `206 Partial Content` on `web.File` range requests or standard `http.Handler` routes) may transmit a different final wire status |
| Exact-path exclusions | Matches the raw request URI path as written | Matches Go's decoded `r.URL.Path` (so excluding `/metrics` also matches `/%6detrics`) |
| Standard `net/http` scrape handler | Framework scrape helper only (`into_metrics_response`) | Root package also provides `(*Registry).Handler() http.Handler` alongside `laravelprometheus.MetricsResponse(registry)` |
