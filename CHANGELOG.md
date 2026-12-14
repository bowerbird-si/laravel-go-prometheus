# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.1.0] - 2026-12-14

### Added

- Standard-library-only `prometheus` core package implementing an in-memory, goroutine-safe Prometheus 0.0.4 text-exposition registry (`Registry`, `Label`, `MetricType`, `DefaultHTTPDurationBuckets`, `TextContentType`, `Handler`, sentinel and typed conflict errors) supporting saturating `uint64` counters, `float64` gauges (including `NaN`, `+Inf`, and `-Inf`), cumulative histograms with automatic `+Inf`/`_sum`/`_count`, strict name/label/bucket validation, empty-label merging, deterministic escaping, and valid UTF-8 output.
- `laravelprometheus` Laravel for Go v0.3 HTTP duration middleware (`RecordHTTPMetrics`, `Builder`, `New`, `NewBuilder`, `MetricsResponse`) registering and updating `<prefix>_requests_total` and `<prefix>_request_duration_seconds` atomically with bounded `method`, `route`, and `status` labels, custom prefixes, histogram buckets, and exact-path exclusions.
- Independent Prometheus 0.0.4 parser conformance tests, Rust-twin golden checks, Laravel router integration tests, and user documentation for `oss.bowerbird.si`.
