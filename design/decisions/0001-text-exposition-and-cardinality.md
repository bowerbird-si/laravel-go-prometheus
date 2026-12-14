# 0001. Prometheus 0.0.4 text exposition and bounded label cardinality

Date 2026-12-14

## Decision

- Start `NewRegistry()` empty with no pre-registered default metrics, and keep the root `prometheus` package free of framework dependencies (Go stdlib only).
- Require explicit registration for histograms so bucket boundaries are chosen deliberately before observations are recorded, while allowing counters and gauges to auto-register on first write.
- Omit empty label values from series keys and exposition output after validating label names, duplicates, and reserved labels, matching the Prometheus data model and `bowerbird-si/laravel-rust-prometheus` v0.1.0.
- In `laravelprometheus.RecordHTTPMetrics`, label routes by Laravel's matched route URI pattern (`r.Route().URI`) read after `next(r)` returns (falling back to `"unmatched"`), and collapse unknown HTTP extension methods to `"OTHER"`.

## Consequences

- Applications never leak unrelated or hardcoded metric names into their scrape output.
- Histogram bucket boundaries are validated once at registration and cannot silently drift across observations.
- Raw request paths with user IDs, query parameters, or random 404 paths never explode Prometheus series cardinality. Because Laravel for Go shares request route state across middleware, `RecordHTTPMetrics` records matched route patterns whether attached to `Routes.API`, `Routes.Web`, individual routes, or global middleware, while unmatched 404 and 405 requests record `"unmatched"`.
