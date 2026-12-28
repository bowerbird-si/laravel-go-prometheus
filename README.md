# laravel-go-prometheus

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-prometheus/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-prometheus/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-prometheus) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-prometheus/) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Prometheus 0.0.4 metrics registry and HTTP duration middleware for Laravel for Go. Record counters, gauges, and histograms in memory, render valid text exposition, and track Laravel route requests and latencies with bounded label cardinality.

## Quick start

```shellscript
go get github.com/bowerbird-si/laravel-go-prometheus
```

```go
package prometheus_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-prometheus"
)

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
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles and runs it. See [`laravelprometheus/example_test.go`](laravelprometheus/example_test.go) for Laravel for Go middleware and `/metrics` route setup.

## Installation and configuration

Import `github.com/bowerbird-si/laravel-go-prometheus` for the framework-free registry and `net/http` scrape handler (Go standard library only). Import `github.com/bowerbird-si/laravel-go-prometheus/laravelprometheus` for Laravel for Go v0.7.0 HTTP duration middleware (`RecordHTTPMetrics`, `Builder`) and `MetricsResponse`.

Read [Getting started](docs/getting-started.md) for Laravel middleware registration, custom prefixes, histogram buckets, and `/metrics` endpoint setup.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-prometheus` | `go.laravel.com` v0.7.0 | v0.7.0 | v0.7.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
24 tests (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-prometheus`](https://github.com/bowerbird-si/laravel-rust-prometheus): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Implements the [Prometheus text-based exposition format (0.0.4)](https://prometheus.io/docs/instrumenting/exposition_formats/) for Laravel for Go.

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
