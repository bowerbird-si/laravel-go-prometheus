package laravelprometheus

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-prometheus"
)

// MetricsResponse returns a 200 OK [*web.Response] carrying registry's
// Prometheus 0.0.4 text exposition with [prometheus.TextContentType] and
// Cache-Control: no-store.
func MetricsResponse(registry *prometheus.Registry) *web.Response {
	return &web.Response{
		Status: http.StatusOK,
		Header: http.Header{
			"Content-Type":  {prometheus.TextContentType},
			"Cache-Control": {"no-store"},
		},
		Body: []byte(registry.RenderText()),
	}
}

// RecordHTTPMetrics is Laravel for Go [web.Middleware] that records HTTP
// request counts (<prefix>_requests_total) and elapsed durations
// (<prefix>_request_duration_seconds) with bounded method, route, and status
// labels.
//
// Route labels use Laravel's matched route URI pattern (r.Route().URI) read
// after dispatch, falling back to "unmatched" when no route matched (such as
// 404 or 405 responses). The nine standard HTTP methods retain their names;
// extension methods are collapsed to "OTHER". The status label records the
// [*web.Response] status returned through the middleware pipeline (0 defaults
// to 200 and nil to 204); streaming or file responses written later by
// Laravel's Kernel (such as 206 Partial Content from [web.File] range requests
// or standard [http.Handler] routes) may transmit a different final HTTP status
// on the wire. Both metric families are updated atomically under a single
// registry lock.
type RecordHTTPMetrics struct {
	registry      *prometheus.Registry
	counter       string
	histogram     string
	excludedPaths map[string]struct{}
}

// New registers the default http_requests_total and
// http_request_duration_seconds families on registry and returns a
// [RecordHTTPMetrics] middleware.
func New(registry *prometheus.Registry) (*RecordHTTPMetrics, error) {
	return NewBuilder(registry).Build()
}

// Builder configures [RecordHTTPMetrics] before atomically registering its two
// metric families on a [prometheus.Registry].
type Builder struct {
	registry      *prometheus.Registry
	prefix        string
	buckets       []float64
	excludedPaths map[string]struct{}
}

// NewBuilder returns a [Builder] targeting registry with prefix "http",
// [prometheus.DefaultHTTPDurationBuckets], and no excluded paths.
func NewBuilder(registry *prometheus.Registry) *Builder {
	return &Builder{
		registry:      registry,
		prefix:        "http",
		buckets:       prometheus.DefaultHTTPDurationBuckets(),
		excludedPaths: make(map[string]struct{}),
	}
}

// WithPrefix sets the metric name prefix for both families (default "http").
// Validation runs during [Builder.Build].
func (b *Builder) WithPrefix(prefix string) *Builder {
	if b == nil {
		return nil
	}
	b.prefix = prefix
	return b
}

// WithBuckets sets the finite, strictly increasing histogram bucket bounds in
// seconds. Validation runs during [Builder.Build].
func (b *Builder) WithBuckets(buckets []float64) *Builder {
	if b == nil {
		return nil
	}
	b.buckets = slices.Clone(buckets)
	return b
}

// ExcludePath omits requests whose exact URL path equals path, regardless of
// HTTP method or query string.
func (b *Builder) ExcludePath(path string) *Builder {
	if b == nil {
		return nil
	}
	if b.excludedPaths == nil {
		b.excludedPaths = make(map[string]struct{})
	}
	b.excludedPaths[path] = struct{}{}
	return b
}

// ExcludePaths omits requests matching any of the given exact URL paths,
// regardless of HTTP method or query string.
func (b *Builder) ExcludePaths(paths ...string) *Builder {
	if b == nil {
		return nil
	}
	for _, p := range paths {
		b.ExcludePath(p)
	}
	return b
}

// Build validates prefix and buckets, atomically registers both metric
// families on the registry, and returns the configured [RecordHTTPMetrics].
func (b *Builder) Build() (*RecordHTTPMetrics, error) {
	if b == nil || b.registry == nil {
		return nil, prometheus.ErrNilRegistry
	}
	counter, histogram, err := b.registry.RegisterHTTPMetrics(b.prefix, b.buckets)
	if err != nil {
		return nil, err
	}
	return &RecordHTTPMetrics{
		registry:      b.registry,
		counter:       counter,
		histogram:     histogram,
		excludedPaths: maps.Clone(b.excludedPaths),
	}, nil
}

// Handle implements [web.Middleware].
func (m *RecordHTTPMetrics) Handle(r *web.Request, next web.Next) *web.Response {
	if m == nil || m.registry == nil || r == nil || r.Request == nil {
		return next(r)
	}
	if r.URL != nil {
		if _, excluded := m.excludedPaths[r.URL.Path]; excluded {
			return next(r)
		}
	}

	method := normalizeMethod(r.Method)
	start := time.Now()
	res := next(r)
	duration := max(time.Since(start).Seconds(), 0)

	route := r.Route().URI
	if route == "" {
		route = "unmatched"
	}

	status := http.StatusNoContent
	if res != nil {
		if res.Status != 0 {
			status = res.Status
		} else {
			status = http.StatusOK
		}
	}

	_ = m.registry.RecordHTTPRequest(m.counter, m.histogram, []prometheus.Label{
		{Name: "method", Value: method},
		{Name: "route", Value: route},
		{Name: "status", Value: strconv.Itoa(status)},
	}, duration)

	return res
}

func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet,
		http.MethodHead,
		http.MethodPost,
		http.MethodPut,
		http.MethodDelete,
		http.MethodConnect,
		http.MethodOptions,
		http.MethodTrace,
		http.MethodPatch:
		return method
	default:
		return "OTHER"
	}
}
