# Prometheus 0.0.4 metrics registry and HTTP middleware

This package provides an in-memory Prometheus 0.0.4 text-exposition registry and Laravel for Go v0.3 HTTP duration middleware.

## Package layout

- Root package `prometheus` (`github.com/bowerbird-si/laravel-go-prometheus`): framework-free standard-library-only registry (`Registry`, `Label`, `MetricType`, `DefaultHTTPDurationBuckets`, `TextContentType`, `Handler`, sentinel errors).
- Subpackage `laravelprometheus` (`github.com/bowerbird-si/laravel-go-prometheus/laravelprometheus`): Laravel for Go v0.3 HTTP duration middleware (`RecordHTTPMetrics`, `Builder`, `New`, `NewBuilder`, `MetricsResponse`).

## Registry contract

- `NewRegistry()` creates an empty, goroutine-safe registry with no pre-registered application metrics. A zero-value `Registry` is also safe to use.
- Supports counters (`uint64`, saturating at `math.MaxUint64`), gauges (`float64`, including `NaN`, `+Inf`, and `-Inf`), and histograms (cumulative buckets with automatic `+Inf`, `_sum`, and `_count`).
- Validates metric names (`[a-zA-Z_:][a-zA-Z0-9_:]*`), label names (`[a-zA-Z_][a-zA-Z0-9_]*`, rejecting `__*` and `le` on histograms), duplicate labels, strictly increasing finite histogram buckets, and metric type or derived-name (`_bucket`, `_sum`, `_count`) conflicts.
- Empty label values merge with omitted labels in series keys and rendered output while preserving full validation of label names, duplicates, and reserved labels. Invalid UTF-8 bytes in label values are normalized to U+FFFD before series keying so identical rendered series never emit duplicates.
- `RenderText()` formats deterministic, valid UTF-8 Prometheus 0.0.4 text exposition with properly escaped `# HELP` lines (`\\`, `\n`), `# TYPE` lines, and label values (`\\`, `\n`, `\"`).
- `RecordHTTPRequest` validates that both the counter and histogram families are registered with their expected types under one write lock before modifying either family.
- `Handler()` serves a `200 OK` HTTP scrape response with `Content-Type: text/plain; version=0.0.4; charset=utf-8` and `Cache-Control: no-store`.

## Laravel integration

- `laravelprometheus.MetricsResponse(registry)` returns a `200 OK` `*web.Response` with `Content-Type: text/plain; version=0.0.4; charset=utf-8` and `Cache-Control: no-store`.
- `RecordHTTPMetrics` implements `web.Middleware`, atomically registering `<prefix>_requests_total` (counter) and `<prefix>_request_duration_seconds` (histogram, defaulting to `DefaultHTTPDurationBuckets()`) with `method`, `route`, and `status` labels, and recording both updates under one registry lock.
- `Builder` configures the prefix (default `"http"`), histogram buckets, and exact-path exclusions (matched against decoded `r.URL.Path`).
- Route labels use Laravel's matched route URI pattern (`r.Route().URI`) after dispatch, falling back to `"unmatched"` when no route matched (404/405); non-standard HTTP extension methods are grouped as `"OTHER"` to keep label cardinality bounded. The `status` label records the `*web.Response` status returned through the middleware pipeline (0 defaults to 200, nil to 204); streaming or file responses written later by Laravel's Kernel (such as `206 Partial Content` from `web.File` range requests or standard `http.Handler` routes) may write a different final wire status.

## Scope

The package implements in-memory Prometheus 0.0.4 text exposition and HTTP request/duration collection. Process scrapers, push gateways, OpenMetrics exemplars, and authentication on `/metrics` belong in the application or deployment layer.
