# Troubleshooting

Resolve common Prometheus metric registration errors, label validation failures, and `route="unmatched"` labels in Go and Laravel for Go.

| Symptom | Cause | Fix |
| --- | --- | --- |
| `route="unmatched"` appears for 404 or 405 requests | Unmatched requests have no registered route pattern, so the middleware collapses them to `"unmatched"` to bound label cardinality. | This is expected; raw unmatched paths are never used as labels. Attach `RecordHTTPMetrics` to `m.API` or `m.Web` if you only want to measure matched route groups. |
| `prometheus.ErrUnregisteredHistogram` | `ObserveHistogram` was called before `RegisterHistogram`. | Call `registry.RegisterHistogram(name, help, buckets)` at startup before recording observations. |
| `prometheus.ErrReservedHistogramLabel` | A label named `le` was passed to `ObserveHistogram`. | Rename the label; Prometheus reserves `le` for cumulative histogram bucket bounds. |
| `prometheus.ErrInvalidMetricName` or `ErrInvalidLabelName` | Metric names must match `[a-zA-Z_:][a-zA-Z0-9_:]*`; label names must match `[a-zA-Z_][a-zA-Z0-9_]*` and cannot start with `__`. | Use ASCII letters, digits, and underscores (plus colons in metric names), avoiding the reserved `__` label prefix. |
| `prometheus.ErrTypeConflict` or `ErrHistogramNameConflict` | Two metrics share a name with different types, or a metric collides with a histogram's `_bucket`, `_sum`, or `_count` series. | Give each metric family a distinct base name that does not collide with derived histogram suffixes. |
| `prometheus.ErrInvalidHistogramBuckets` or `ErrHistogramBucketsConflict` | Buckets were empty, contained `NaN`/`±Inf`, were not strictly increasing, or differed from an earlier registration of the same histogram. | Pass finite, strictly increasing bucket bounds; `+Inf` is added automatically. |
| `prometheus.ErrNonFiniteObservation` | `NaN`, `+Inf`, or `-Inf` was passed to `ObserveHistogram`. | Guard observations with `!math.IsNaN(v) && !math.IsInf(v, 0)` before recording. Gauges accept `NaN` and infinities. |
| `prometheus.ErrNilRegistry` | A method or `laravelprometheus.New` received a nil `*prometheus.Registry`. | Construct a registry with `prometheus.NewRegistry()` or pass a non-nil `&prometheus.Registry{}`. |
