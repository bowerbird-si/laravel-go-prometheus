// Package laravelprometheus provides Laravel for Go v0.7.0 HTTP duration
// middleware and a /metrics scrape response helper backed by a
// [github.com/bowerbird-si/laravel-go-prometheus.Registry].
//
// Attach [RecordHTTPMetrics] to your API, Web, or Global middleware stack to
// record <prefix>_requests_total and <prefix>_request_duration_seconds with
// bounded method, route, and status labels, and serve the registry with
// [MetricsResponse].
package laravelprometheus
