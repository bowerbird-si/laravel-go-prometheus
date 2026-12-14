package laravelprometheus_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/bowerbird-si/laravel-go-prometheus"
	"github.com/bowerbird-si/laravel-go-prometheus/laravelprometheus"
)

func testConfig() *config.Config {
	cfg := config.Default()
	cfg.App.Env = config.Testing
	cfg.App.Key = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	return cfg
}

func send(app *laravel.App, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, nil)
	app.ServeHTTP(rec, req)
	return rec
}

func findSample(text, prefix string) (string, bool) {
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, prefix+" ") {
			return strings.TrimPrefix(line, prefix+" "), true
		}
	}
	return "", false
}

func TestAPIGroupRecordsMatchedPatternsStatusAndDefaultBuckets(t *testing.T) {
	registry := prometheus.NewRegistry()
	mw, err := laravelprometheus.New(registry)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	untouched := registry.RenderText()
	if !strings.Contains(untouched, "# HELP http_requests_total Completed HTTP requests.\n") {
		t.Fatalf("missing counter help:\n%s", untouched)
	}
	if !strings.Contains(untouched, "# HELP http_request_duration_seconds HTTP request duration in seconds.\n") {
		t.Fatalf("missing histogram help:\n%s", untouched)
	}

	app, err := laravel.New(laravel.Options{
		Config: testConfig(),
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.API.Prepend(mw)
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Get("/items/{id}", func(*web.Request) *web.Response {
					time.Sleep(10 * time.Millisecond)
					return web.NoContent().WithStatus(http.StatusOK)
				})
				route.Post("/items/{id}", func(*web.Request) *web.Response {
					return web.NoContent().WithStatus(http.StatusCreated)
				})
				route.Get("/unavailable", func(*web.Request) *web.Response {
					return web.Abort(http.StatusServiceUnavailable)
				})
			},
		},
	})
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	defer app.Close()

	if rec := send(app, http.MethodGet, "/api/items/123?query=private"); rec.Code != 200 {
		t.Fatalf("GET 123 status = %d", rec.Code)
	}
	if rec := send(app, http.MethodGet, "/api/items/456"); rec.Code != 200 {
		t.Fatalf("GET 456 status = %d", rec.Code)
	}
	if rec := send(app, http.MethodPost, "/api/items/789"); rec.Code != 201 {
		t.Fatalf("POST 789 status = %d", rec.Code)
	}
	if rec := send(app, http.MethodGet, "/api/unavailable"); rec.Code != 503 {
		t.Fatalf("GET unavailable status = %d", rec.Code)
	}

	text := registry.RenderText()
	if strings.Contains(text, "/api/items/123") || strings.Contains(text, "query=private") {
		t.Fatalf("raw path or query leaked into metrics:\n%s", text)
	}

	for _, tc := range []struct {
		method, route, status, count string
	}{
		{"GET", "/api/items/{id}", "200", "2"},
		{"POST", "/api/items/{id}", "201", "1"},
		{"GET", "/api/unavailable", "503", "1"},
	} {
		lbl := fmt.Sprintf(`{method=%q,route=%q,status=%q}`, tc.method, tc.route, tc.status)
		if got, ok := findSample(text, "http_requests_total"+lbl); !ok || got != tc.count {
			t.Fatalf("counter %s = (%q, %v), want %s\n%s", lbl, got, ok, tc.count, text)
		}
		if got, ok := findSample(text, "http_request_duration_seconds_count"+lbl); !ok || got != tc.count {
			t.Fatalf("hist count %s = (%q, %v), want %s", lbl, got, ok, tc.count)
		}
		for _, bound := range prometheus.DefaultHTTPDurationBuckets() {
			bStr := strconv.FormatFloat(bound, 'g', -1, 64)
			bLbl := fmt.Sprintf(`{method=%q,route=%q,status=%q,le=%q}`, tc.method, tc.route, tc.status, bStr)
			if _, ok := findSample(text, "http_request_duration_seconds_bucket"+bLbl); !ok {
				t.Fatalf("missing bucket %s", bLbl)
			}
		}
	}

	sumStr, ok := findSample(text, `http_request_duration_seconds_sum{method="GET",route="/api/items/{id}",status="200"}`)
	if !ok {
		t.Fatal("missing GET duration sum")
	}
	sumVal, err := strconv.ParseFloat(sumStr, 64)
	if err != nil || sumVal < 0.015 {
		t.Fatalf("GET duration sum = %q (err=%v), want >= 0.015", sumStr, err)
	}
}

func TestMetricsEndpointAndExcludedPathsThroughGlobalMiddleware(t *testing.T) {
	registry := prometheus.NewRegistry()
	mw, err := laravelprometheus.NewBuilder(registry).
		WithPrefix("service").
		WithBuckets([]float64{0.0, 0.01, 1.0}).
		ExcludePath("/metrics").
		ExcludePaths("/quiet", "/ignore").
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	app, err := laravel.New(laravel.Options{
		Config: testConfig(),
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Global.Prepend(mw)
		},
		Routes: laravel.Routes{
			Bare: func(route *routing.Router, _ *config.Config) {
				route.Get("/metrics", func(*web.Request) *web.Response {
					return laravelprometheus.MetricsResponse(registry)
				})
				route.Get("/quiet", func(*web.Request) *web.Response {
					return web.NoContent().WithStatus(http.StatusOK)
				})
				route.Get("/ignore", func(*web.Request) *web.Response {
					return web.NoContent().WithStatus(http.StatusOK)
				})
				route.Get("/quiet/child", func(*web.Request) *web.Response {
					return web.NoContent().WithStatus(http.StatusAccepted)
				})
				route.Get("/slow", func(*web.Request) *web.Response {
					time.Sleep(20 * time.Millisecond)
					return web.NoContent().WithStatus(http.StatusCreated)
				})
			},
		},
	})
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	defer app.Close()

	if rec := send(app, http.MethodGet, "/quiet?a=1"); rec.Code != 200 {
		t.Fatalf("/quiet status = %d", rec.Code)
	}
	if rec := send(app, http.MethodGet, "/ignore"); rec.Code != 200 {
		t.Fatalf("/ignore status = %d", rec.Code)
	}
	if rec := send(app, http.MethodGet, "/quiet/child"); rec.Code != 202 {
		t.Fatalf("/quiet/child status = %d", rec.Code)
	}
	if rec := send(app, http.MethodGet, "/slow"); rec.Code != 201 {
		t.Fatalf("/slow status = %d", rec.Code)
	}

	metricsRec := send(app, http.MethodGet, "/metrics?fresh=1")
	if metricsRec.Code != 200 {
		t.Fatalf("/metrics status = %d", metricsRec.Code)
	}
	if got := metricsRec.Header().Get("Content-Type"); got != prometheus.TextContentType {
		t.Fatalf("Content-Type = %q, want %q", got, prometheus.TextContentType)
	}
	if got := metricsRec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	text := metricsRec.Body.String()
	if text != registry.RenderText() {
		t.Fatal("/metrics response body did not match RenderText()")
	}

	// Excluded paths (/quiet, /ignore, /metrics) must not be recorded.
	if strings.Contains(text, `status="200"`) {
		t.Fatalf("excluded 200 paths were recorded:\n%s", text)
	}
	// In Laravel for Go, matched route patterns are visible after next(r) even in global middleware.
	if got, ok := findSample(text, `service_requests_total{method="GET",route="/quiet/child",status="202"}`); !ok || got != "1" {
		t.Fatalf("/quiet/child counter = (%q, %v), want 1\n%s", got, ok, text)
	}
	if got, ok := findSample(text, `service_requests_total{method="GET",route="/slow",status="201"}`); !ok || got != "1" {
		t.Fatalf("/slow counter = (%q, %v), want 1\n%s", got, ok, text)
	}
	for _, tc := range []struct {
		bound, want string
	}{
		{"0", "0"},
		{"0.01", "0"},
		{"+Inf", "1"},
	} {
		prefix := fmt.Sprintf(`service_request_duration_seconds_bucket{method="GET",route="/slow",status="201",le=%q}`, tc.bound)
		if got, ok := findSample(text, prefix); !ok || got != tc.want {
			t.Fatalf("bucket %s = (%q, %v), want %s\n%s", tc.bound, got, ok, tc.want, text)
		}
	}
}

func TestGlobalMiddlewareBoundsUnmatchedRoutesAndExtensionMethods(t *testing.T) {
	registry := prometheus.NewRegistry()
	mw, err := laravelprometheus.New(registry)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app, err := laravel.New(laravel.Options{
		Config: testConfig(),
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Global.Prepend(mw)
		},
		Routes: laravel.Routes{
			Bare: func(route *routing.Router, _ *config.Config) {
				route.Get("/known", func(*web.Request) *web.Response {
					return web.NoContent().WithStatus(http.StatusOK)
				})
			},
		},
	})
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	defer app.Close()

	for _, path := range []string{"/missing-1", "/missing-2"} {
		if rec := send(app, http.MethodGet, path); rec.Code != 404 {
			t.Fatalf("GET %s status = %d", path, rec.Code)
		}
	}
	if rec := send(app, http.MethodPost, "/known"); rec.Code != 405 {
		t.Fatalf("POST /known status = %d", rec.Code)
	}
	if rec := send(app, "CUSTOM-A", "/known"); rec.Code != 405 {
		t.Fatalf("CUSTOM-A /known status = %d", rec.Code)
	}
	if rec := send(app, "CUSTOM-B", "/known"); rec.Code != 405 {
		t.Fatalf("CUSTOM-B /known status = %d", rec.Code)
	}

	text := registry.RenderText()
	if strings.Contains(text, "missing-") || strings.Contains(text, "CUSTOM-") {
		t.Fatalf("unbounded path or custom method leaked into metrics:\n%s", text)
	}

	for _, tc := range []struct {
		method, status, count string
	}{
		{"GET", "404", "2"},
		{"POST", "405", "1"},
		{"OTHER", "405", "2"},
	} {
		lbl := fmt.Sprintf(`{method=%q,route="unmatched",status=%q}`, tc.method, tc.status)
		if got, ok := findSample(text, "http_requests_total"+lbl); !ok || got != tc.count {
			t.Fatalf("counter %s = (%q, %v), want %s\n%s", lbl, got, ok, tc.count, text)
		}
		if got, ok := findSample(text, "http_request_duration_seconds_count"+lbl); !ok || got != tc.count {
			t.Fatalf("hist count %s = (%q, %v), want %s", lbl, got, ok, tc.count)
		}
	}
}

func TestBuilderValidatesConfigurationAndRegistersAtomically(t *testing.T) {
	if _, err := laravelprometheus.New(nil); !errors.Is(err, prometheus.ErrNilRegistry) {
		t.Fatalf("New(nil) = %v, want ErrNilRegistry", err)
	}

	registry := prometheus.NewRegistry()
	for _, prefix := range []string{"", "invalid prefix", "9"} {
		if _, err := laravelprometheus.NewBuilder(registry).WithPrefix(prefix).Build(); !errors.Is(err, prometheus.ErrInvalidMetricName) {
			t.Fatalf("prefix %q = %v, want ErrInvalidMetricName", prefix, err)
		}
	}
	if _, err := laravelprometheus.NewBuilder(registry).WithBuckets([]float64{2.0, 1.0}).Build(); !errors.Is(err, prometheus.ErrInvalidHistogramBuckets) {
		t.Fatalf("unsorted buckets = %v, want ErrInvalidHistogramBuckets", err)
	}
	if registry.RenderText() != "" {
		t.Fatalf("expected empty registry after invalid builds, got:\n%s", registry.RenderText())
	}

	// Conflicting histogram must leave counter unregistered.
	if err := registry.SetGauge("http_request_duration_seconds", nil, 1.0); err != nil {
		t.Fatalf("SetGauge: %v", err)
	}
	if _, err := laravelprometheus.New(registry); !errors.Is(err, prometheus.ErrTypeConflict) {
		t.Fatalf("New with conflicting gauge = %v, want ErrTypeConflict", err)
	}
	if strings.Contains(registry.RenderText(), "http_requests_total") {
		t.Fatal("counter was registered despite histogram conflict")
	}

	// Compatible pre-existing histogram preserves custom help text; conflicting buckets fail atomically.
	if err := registry.RegisterHistogram("api_request_duration_seconds", "Custom help.", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	if _, err := laravelprometheus.NewBuilder(registry).WithPrefix("api").WithBuckets([]float64{0.5}).Build(); !errors.Is(err, prometheus.ErrHistogramBucketsConflict) {
		t.Fatalf("bucket conflict = %v, want ErrHistogramBucketsConflict", err)
	}
	if strings.Contains(registry.RenderText(), "api_requests_total") {
		t.Fatal("api counter registered despite bucket conflict")
	}
	if _, err := laravelprometheus.NewBuilder(registry).WithPrefix("api").WithBuckets([]float64{1.0}).Build(); err != nil {
		t.Fatalf("compatible Build: %v", err)
	}
	if !strings.Contains(registry.RenderText(), "# HELP api_request_duration_seconds Custom help.\n") {
		t.Fatalf("custom help was overwritten:\n%s", registry.RenderText())
	}
}

func TestAPIFallbackHEADAndConcurrentPairedUpdates(t *testing.T) {
	registry := prometheus.NewRegistry()
	mw, err := laravelprometheus.New(registry)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app, err := laravel.New(laravel.Options{
		Config: testConfig(),
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.API.Prepend(mw)
		},
		Routes: laravel.Routes{
			API: func(route *routing.Router, _ *config.Config) {
				route.Get("/items/{id}", func(*web.Request) *web.Response {
					return web.Text("ok")
				})
			},
		},
	})
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	defer app.Close()

	// Distinct missing API GET paths collapse into the single /api/{fallback...} pattern.
	if rec := send(app, http.MethodGet, "/api/missing-a"); rec.Code != 404 {
		t.Fatalf("GET missing-a status = %d", rec.Code)
	}
	if rec := send(app, http.MethodGet, "/api/missing-b"); rec.Code != 404 {
		t.Fatalf("GET missing-b status = %d", rec.Code)
	}
	// HEAD matches the same bounded route pattern as GET.
	if rec := send(app, http.MethodHead, "/api/items/42"); rec.Code != 200 {
		t.Fatalf("HEAD items/42 status = %d", rec.Code)
	}

	text := registry.RenderText()
	if strings.Contains(text, "missing-a") || strings.Contains(text, "missing-b") || strings.Contains(text, "/items/42") {
		t.Fatalf("raw path leaked into metrics:\n%s", text)
	}
	if got, ok := findSample(text, `http_requests_total{method="GET",route="/api/{fallback...}",status="404"}`); !ok || got != "2" {
		t.Fatalf("fallback counter = (%q, %v), want 2\n%s", got, ok, text)
	}
	if got, ok := findSample(text, `http_requests_total{method="HEAD",route="/api/items/{id}",status="200"}`); !ok || got != "1" {
		t.Fatalf("HEAD counter = (%q, %v), want 1\n%s", got, ok, text)
	}

	// Concurrent requests and scrapes must keep counter and histogram count equal on every scrape.
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for range 100 {
				if rec := send(app, http.MethodGet, "/api/items/99"); rec.Code != 200 {
					t.Errorf("concurrent GET status = %d", rec.Code)
					return
				}
			}
		}()
	}
	close(start)
	for range 25 {
		snap := registry.RenderText()
		cVal, cOK := findSample(snap, `http_requests_total{method="GET",route="/api/items/{id}",status="200"}`)
		hVal, hOK := findSample(snap, `http_request_duration_seconds_count{method="GET",route="/api/items/{id}",status="200"}`)
		if cOK != hOK || cVal != hVal {
			t.Fatalf("torn scrape: counter=(%q,%v) hist_count=(%q,%v)", cVal, cOK, hVal, hOK)
		}
	}
	wg.Wait()

	final := registry.RenderText()
	if got, ok := findSample(final, `http_requests_total{method="GET",route="/api/items/{id}",status="200"}`); !ok || got != "400" {
		t.Fatalf("final GET counter = (%q, %v), want 400", got, ok)
	}
	if got, ok := findSample(final, `http_request_duration_seconds_count{method="GET",route="/api/items/{id}",status="200"}`); !ok || got != "400" {
		t.Fatalf("final GET hist count = (%q, %v), want 400", got, ok)
	}
}
