# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-prometheus v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-prometheus@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-prometheus v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-prometheus v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-prometheus@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-prometheus v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-14

### Added

- Standard-library-only `prometheus` core package implementing an in-memory, goroutine-safe Prometheus 0.0.4 text-exposition registry (`Registry`, `Label`, `MetricType`, `DefaultHTTPDurationBuckets`, `TextContentType`, `Handler`, sentinel and typed conflict errors) supporting saturating `uint64` counters, `float64` gauges (including `NaN`, `+Inf`, and `-Inf`), cumulative histograms with automatic `+Inf`/`_sum`/`_count`, strict name/label/bucket validation, empty-label merging, deterministic escaping, and valid UTF-8 output.
- `laravelprometheus` Laravel for Go v0.3 HTTP duration middleware (`RecordHTTPMetrics`, `Builder`, `New`, `NewBuilder`, `MetricsResponse`) registering and updating `<prefix>_requests_total` and `<prefix>_request_duration_seconds` atomically with bounded `method`, `route`, and `status` labels, custom prefixes, histogram buckets, and exact-path exclusions.
- Independent Prometheus 0.0.4 parser conformance tests, Rust-twin golden checks, Laravel router integration tests, and user documentation for `oss.bowerbird.si`.
