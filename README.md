# laravel-go-prometheus

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-prometheus/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-prometheus/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-prometheus/blob/main/docs/index.md) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE)
<!-- /kit:badges -->

Prometheus 0.0.4 metrics registry and HTTP duration middleware for Laravel for Go.

**Status:** in development, not released yet.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-prometheus
```

```go
package prometheus_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-prometheus"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(prometheus.Version != "")
	// Output: true
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## Installation and configuration

See the [guide](https://github.com/bowerbird-si/laravel-go-prometheus/blob/main/docs/index.md).

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-prometheus` | none | — | — | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
2 tests (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Built for Laravel for Go.

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
