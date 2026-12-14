package prometheus

import (
	"cmp"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// TextContentType is the HTTP Content-Type header value for UTF-8 Prometheus
// 0.0.4 text exposition.
const TextContentType = "text/plain; version=0.0.4; charset=utf-8"

var defaultHTTPDurationBuckets = [...]float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0,
}

// DefaultHTTPDurationBuckets returns a fresh copy of the default finite bucket
// boundaries, in seconds, used for HTTP request duration histograms.
func DefaultHTTPDurationBuckets() []float64 {
	return slices.Clone(defaultHTTPDurationBuckets[:])
}

// MetricType identifies the kind of samples stored in a metric family.
type MetricType uint8

const (
	// MetricTypeCounter is an unsigned, monotonically increasing count.
	MetricTypeCounter MetricType = iota + 1
	// MetricTypeGauge is a floating-point value that may increase or decrease.
	MetricTypeGauge
	// MetricTypeHistogram is a distribution of observations across cumulative buckets.
	MetricTypeHistogram
)

// String returns the Prometheus 0.0.4 type token for t.
func (t MetricType) String() string {
	switch t {
	case MetricTypeCounter:
		return "counter"
	case MetricTypeGauge:
		return "gauge"
	case MetricTypeHistogram:
		return "histogram"
	default:
		return "unknown"
	}
}

// Label is a Prometheus metric label name-value pair.
type Label struct {
	Name  string
	Value string
}

// Registry is an in-memory, goroutine-safe Prometheus 0.0.4 metrics registry.
//
// Create one with [NewRegistry] or use a zero-value Registry directly. Passing
// the same *Registry pointer across handlers and middleware shares the same
// metrics store.
type Registry struct {
	mu       sync.RWMutex
	families map[string]*family
}

// NewRegistry returns an empty [Registry] with no pre-registered metrics.
func NewRegistry() *Registry {
	return &Registry{
		families: make(map[string]*family),
	}
}

type family struct {
	help       string
	kind       MetricType
	counters   map[string]*counterSeries
	gauges     map[string]*gaugeSeries
	buckets    []float64
	histograms map[string]*histogramSeries
}

type counterSeries struct {
	labels []Label
	value  uint64
}

type gaugeSeries struct {
	labels []Label
	value  float64
}

type histogramSeries struct {
	labels []Label
	// Non-cumulative bucket counts; the final slot counts values > buckets[len-1].
	counts []uint64
	sum    float64
}

type normalizedLabels struct {
	key    string
	labels []Label
}

// RegisterCounter registers a counter metric family or updates the help text
// of an existing counter while preserving recorded samples.
func (r *Registry) RegisterCounter(name, help string) error {
	if r == nil {
		return ErrNilRegistry
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registerLocked(name, help, MetricTypeCounter, nil)
}

// RegisterGauge registers a gauge metric family or updates the help text of an
// existing gauge while preserving recorded samples.
func (r *Registry) RegisterGauge(name, help string) error {
	if r == nil {
		return ErrNilRegistry
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registerLocked(name, help, MetricTypeGauge, nil)
}

// RegisterHistogram registers a histogram metric family with finite, strictly
// increasing bucket bounds.
//
// Re-registering an existing histogram with identical bounds updates its help
// text and preserves recorded samples. Re-registering with different bounds
// returns [ErrHistogramBucketsConflict].
func (r *Registry) RegisterHistogram(name, help string, buckets []float64) error {
	if r == nil {
		return ErrNilRegistry
	}
	validated, err := validateBuckets(buckets)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.registerLocked(name, help, MetricTypeHistogram, validated)
}

// IncCounter adds delta to a counter series, saturating at math.MaxUint64.
// If the counter family is not registered yet, it is auto-registered with empty
// help text.
func (r *Registry) IncCounter(name string, labels []Label, delta uint64) error {
	if r == nil {
		return ErrNilRegistry
	}
	norm, err := normalizeLabels(labels, MetricTypeCounter)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fam, err := r.getOrInsertLocked(name, MetricTypeCounter)
	if err != nil {
		return err
	}
	s, ok := fam.counters[norm.key]
	if !ok {
		s = &counterSeries{labels: norm.labels}
		fam.counters[norm.key] = s
	}
	s.value = saturatingAdd(s.value, delta)
	return nil
}

// SetGauge sets a gauge series to value, accepting finite values as well as
// NaN, +Inf, and -Inf. If the gauge family is not registered yet, it is
// auto-registered with empty help text.
func (r *Registry) SetGauge(name string, labels []Label, value float64) error {
	if r == nil {
		return ErrNilRegistry
	}
	norm, err := normalizeLabels(labels, MetricTypeGauge)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	fam, err := r.getOrInsertLocked(name, MetricTypeGauge)
	if err != nil {
		return err
	}
	s, ok := fam.gauges[norm.key]
	if !ok {
		s = &gaugeSeries{labels: norm.labels}
		fam.gauges[norm.key] = s
	}
	s.value = value
	return nil
}

// ObserveHistogram records a finite observation in a previously registered
// histogram family.
func (r *Registry) ObserveHistogram(name string, labels []Label, value float64) error {
	if r == nil {
		return ErrNilRegistry
	}
	norm, err := normalizeLabels(labels, MetricTypeHistogram)
	if err != nil {
		return err
	}
	if !isFinite(value) {
		return ErrNonFiniteObservation
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.checkNameLocked(name, MetricTypeHistogram); err != nil {
		return err
	}
	fam, ok := r.families[name]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnregisteredHistogram, name)
	}
	observeHistogramSeries(fam, norm, value)
	return nil
}

// RegisterHTTPMetrics atomically validates prefix and buckets and registers
// <prefix>_requests_total (counter) and <prefix>_request_duration_seconds
// (histogram) under a single write lock. Existing compatible families retain
// their help text and recorded samples. On any validation or conflict error,
// the registry is left unchanged.
func (r *Registry) RegisterHTTPMetrics(prefix string, buckets []float64) (counterName, histogramName string, err error) {
	if r == nil {
		return "", "", ErrNilRegistry
	}
	if !validName(prefix, true) {
		return "", "", fmt.Errorf("%w: %q", ErrInvalidMetricName, prefix)
	}
	validated, err := validateBuckets(buckets)
	if err != nil {
		return "", "", err
	}

	counterName = prefix + "_requests_total"
	histogramName = prefix + "_request_duration_seconds"

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.checkRegistrationLocked(counterName, MetricTypeCounter, nil); err != nil {
		return "", "", err
	}
	if err := r.checkRegistrationLocked(histogramName, MetricTypeHistogram, validated); err != nil {
		return "", "", err
	}

	if r.families == nil {
		r.families = make(map[string]*family)
	}
	if _, exists := r.families[counterName]; !exists {
		r.families[counterName] = &family{
			help:     "Completed HTTP requests.",
			kind:     MetricTypeCounter,
			counters: make(map[string]*counterSeries),
		}
	}
	if _, exists := r.families[histogramName]; !exists {
		r.families[histogramName] = &family{
			help:       "HTTP request duration in seconds.",
			kind:       MetricTypeHistogram,
			buckets:    validated,
			histograms: make(map[string]*histogramSeries),
		}
	}
	return counterName, histogramName, nil
}

// RecordHTTPRequest atomically increments counterName by 1 and observes
// durationSecs in histogramName under a single write lock so concurrent
// scrapes always see both updates together. Both families must already be
// registered with their expected types; otherwise an error is returned and
// neither family is modified.
func (r *Registry) RecordHTTPRequest(counterName, histogramName string, labels []Label, durationSecs float64) error {
	if r == nil {
		return ErrNilRegistry
	}
	norm, err := normalizeLabels(labels, MetricTypeHistogram)
	if err != nil {
		return err
	}
	if !isFinite(durationSecs) {
		return ErrNonFiniteObservation
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.checkNameLocked(counterName, MetricTypeCounter); err != nil {
		return err
	}
	counterFam, ok := r.families[counterName]
	if !ok {
		return fmt.Errorf("prometheus: counter %q is not registered", counterName)
	}
	if err := r.checkNameLocked(histogramName, MetricTypeHistogram); err != nil {
		return err
	}
	histFam, ok := r.families[histogramName]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnregisteredHistogram, histogramName)
	}

	s, exists := counterFam.counters[norm.key]
	if !exists {
		s = &counterSeries{labels: norm.labels}
		counterFam.counters[norm.key] = s
	}
	s.value = saturatingAdd(s.value, 1)
	observeHistogramSeries(histFam, norm, durationSecs)
	return nil
}

// RenderText returns a consistent, deterministic snapshot of the registry in
// Prometheus 0.0.4 text exposition format.
//
// Families with no samples emit # HELP and # TYPE lines only. Calling
// RenderText on a nil *Registry returns an empty string.
func (r *Registry) RenderText() string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	if len(r.families) == 0 {
		return ""
	}

	names := make([]string, 0, len(r.families))
	for name := range r.families {
		names = append(names, name)
	}
	slices.Sort(names)

	var out strings.Builder
	for _, name := range names {
		fam := r.families[name]
		out.WriteString("# HELP ")
		out.WriteString(name)
		out.WriteByte(' ')
		writeEscaped(&out, fam.help, false)
		out.WriteString("\n# TYPE ")
		out.WriteString(name)
		out.WriteByte(' ')
		out.WriteString(fam.kind.String())
		out.WriteByte('\n')

		switch fam.kind {
		case MetricTypeCounter:
			series := make([]*counterSeries, 0, len(fam.counters))
			for _, s := range fam.counters {
				series = append(series, s)
			}
			slices.SortFunc(series, func(a, b *counterSeries) int {
				return compareLabels(a.labels, b.labels)
			})
			for _, s := range series {
				out.WriteString(name)
				renderLabels(&out, s.labels, "")
				out.WriteByte(' ')
				out.WriteString(strconv.FormatUint(s.value, 10))
				out.WriteByte('\n')
			}

		case MetricTypeGauge:
			series := make([]*gaugeSeries, 0, len(fam.gauges))
			for _, s := range fam.gauges {
				series = append(series, s)
			}
			slices.SortFunc(series, func(a, b *gaugeSeries) int {
				return compareLabels(a.labels, b.labels)
			})
			for _, s := range series {
				out.WriteString(name)
				renderLabels(&out, s.labels, "")
				out.WriteByte(' ')
				out.WriteString(formatFloat(s.value))
				out.WriteByte('\n')
			}

		case MetricTypeHistogram:
			series := make([]*histogramSeries, 0, len(fam.histograms))
			for _, s := range fam.histograms {
				series = append(series, s)
			}
			slices.SortFunc(series, func(a, b *histogramSeries) int {
				return compareLabels(a.labels, b.labels)
			})
			for _, s := range series {
				var cumulative uint64
				for i, bound := range fam.buckets {
					cumulative = saturatingAdd(cumulative, s.counts[i])
					renderBucketLine(&out, name, s.labels, formatFloat(bound), cumulative)
				}
				cumulative = saturatingAdd(cumulative, s.counts[len(fam.buckets)])
				renderBucketLine(&out, name, s.labels, "+Inf", cumulative)

				out.WriteString(name)
				out.WriteString("_sum")
				renderLabels(&out, s.labels, "")
				out.WriteByte(' ')
				out.WriteString(formatFloat(s.sum))
				out.WriteByte('\n')

				out.WriteString(name)
				out.WriteString("_count")
				renderLabels(&out, s.labels, "")
				out.WriteByte(' ')
				out.WriteString(strconv.FormatUint(cumulative, 10))
				out.WriteByte('\n')
			}
		}
	}

	return out.String()
}

// Handler returns a standard [http.Handler] serving a 200 OK Prometheus 0.0.4
// scrape response with [TextContentType] and Cache-Control: no-store.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", TextContentType)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(r.RenderText()))
	})
}

func (r *Registry) registerLocked(name, help string, kind MetricType, buckets []float64) error {
	if err := r.checkRegistrationLocked(name, kind, buckets); err != nil {
		return err
	}
	if r.families == nil {
		r.families = make(map[string]*family)
	}
	if existing, ok := r.families[name]; ok {
		existing.help = help
		return nil
	}
	fam := &family{
		help: help,
		kind: kind,
	}
	switch kind {
	case MetricTypeCounter:
		fam.counters = make(map[string]*counterSeries)
	case MetricTypeGauge:
		fam.gauges = make(map[string]*gaugeSeries)
	case MetricTypeHistogram:
		fam.buckets = buckets
		fam.histograms = make(map[string]*histogramSeries)
	}
	r.families[name] = fam
	return nil
}

func (r *Registry) getOrInsertLocked(name string, kind MetricType) (*family, error) {
	if err := r.checkNameLocked(name, kind); err != nil {
		return nil, err
	}
	if r.families == nil {
		r.families = make(map[string]*family)
	}
	if fam, ok := r.families[name]; ok {
		return fam, nil
	}
	fam := &family{kind: kind}
	switch kind {
	case MetricTypeCounter:
		fam.counters = make(map[string]*counterSeries)
	case MetricTypeGauge:
		fam.gauges = make(map[string]*gaugeSeries)
	}
	r.families[name] = fam
	return fam, nil
}

func (r *Registry) checkRegistrationLocked(name string, kind MetricType, buckets []float64) error {
	if err := r.checkNameLocked(name, kind); err != nil {
		return err
	}
	if kind == MetricTypeHistogram {
		if existing, ok := r.families[name]; ok && !slices.Equal(existing.buckets, buckets) {
			return fmt.Errorf("%w: %q", ErrHistogramBucketsConflict, name)
		}
	}
	return nil
}

var histogramSuffixes = [...]string{"_bucket", "_sum", "_count"}

func (r *Registry) checkNameLocked(name string, requested MetricType) error {
	if !validName(name, true) {
		return fmt.Errorf("%w: %q", ErrInvalidMetricName, name)
	}
	if fam, ok := r.families[name]; ok {
		if fam.kind == requested {
			return nil
		}
		return &TypeConflictError{
			Name:      name,
			Existing:  fam.kind,
			Requested: requested,
		}
	}
	for _, suffix := range histogramSuffixes {
		if base, ok := strings.CutSuffix(name, suffix); ok {
			if fam, exists := r.families[base]; exists && fam.kind == MetricTypeHistogram {
				return &HistogramNameConflictError{
					Name:        name,
					Conflicting: base,
				}
			}
		}
		if requested == MetricTypeHistogram {
			derived := name + suffix
			if _, exists := r.families[derived]; exists {
				return &HistogramNameConflictError{
					Name:        name,
					Conflicting: derived,
				}
			}
		}
	}
	return nil
}

func observeHistogramSeries(fam *family, norm normalizedLabels, value float64) {
	s, ok := fam.histograms[norm.key]
	if !ok {
		s = &histogramSeries{
			labels: norm.labels,
			counts: make([]uint64, len(fam.buckets)+1),
		}
		fam.histograms[norm.key] = s
	}
	idx := sort.Search(len(fam.buckets), func(i int) bool {
		return fam.buckets[i] >= value
	})
	s.counts[idx] = saturatingAdd(s.counts[idx], 1)
	s.sum += value
}

func normalizeLabels(labels []Label, kind MetricType) (normalizedLabels, error) {
	if len(labels) == 0 {
		return normalizedLabels{}, nil
	}
	sorted := slices.Clone(labels)
	slices.SortFunc(sorted, func(a, b Label) int {
		return cmp.Compare(a.Name, b.Name)
	})

	var prev string
	hasPrev := false
	for _, l := range sorted {
		if !validName(l.Name, false) || strings.HasPrefix(l.Name, "__") {
			return normalizedLabels{}, fmt.Errorf("%w: %q", ErrInvalidLabelName, l.Name)
		}
		if kind == MetricTypeHistogram && l.Name == "le" {
			return normalizedLabels{}, ErrReservedHistogramLabel
		}
		if hasPrev && l.Name == prev {
			return normalizedLabels{}, fmt.Errorf("%w: %q", ErrDuplicateLabelName, l.Name)
		}
		prev = l.Name
		hasPrev = true
	}

	filtered := sorted[:0]
	for _, l := range sorted {
		if l.Value != "" {
			if !utf8.ValidString(l.Value) {
				l.Value = sanitizeUTF8(l.Value)
			}
			filtered = append(filtered, l)
		}
	}
	if len(filtered) == 0 {
		return normalizedLabels{}, nil
	}

	var key strings.Builder
	for _, l := range filtered {
		key.WriteString(strconv.Itoa(len(l.Name)))
		key.WriteByte(':')
		key.WriteString(l.Name)
		key.WriteByte('=')
		key.WriteString(strconv.Itoa(len(l.Value)))
		key.WriteByte(':')
		key.WriteString(l.Value)
		key.WriteByte(';')
	}

	return normalizedLabels{
		key:    key.String(),
		labels: slices.Clone(filtered),
	}, nil
}

func validateBuckets(bounds []float64) ([]float64, error) {
	if len(bounds) == 0 {
		return nil, ErrInvalidHistogramBuckets
	}
	for i, b := range bounds {
		if !isFinite(b) {
			return nil, ErrInvalidHistogramBuckets
		}
		if i > 0 && bounds[i-1] >= b {
			return nil, ErrInvalidHistogramBuckets
		}
	}
	return slices.Clone(bounds), nil
}

func validName(name string, allowColon bool) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		isStart := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || (allowColon && b == ':')
		if i == 0 {
			if !isStart {
				return false
			}
			continue
		}
		if !isStart && (b < '0' || b > '9') {
			return false
		}
	}
	return true
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func saturatingAdd(a, b uint64) uint64 {
	if math.MaxUint64-a < b {
		return math.MaxUint64
	}
	return a + b
}

func compareLabels(a, b []Label) int {
	n := min(len(a), len(b))
	for i := range n {
		if c := cmp.Compare(a[i].Name, b[i].Name); c != 0 {
			return c
		}
		if c := cmp.Compare(a[i].Value, b[i].Value); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

func renderLabels(out *strings.Builder, labels []Label, bound string) {
	if len(labels) == 0 && bound == "" {
		return
	}
	out.WriteByte('{')
	for i, l := range labels {
		if i != 0 {
			out.WriteByte(',')
		}
		out.WriteString(l.Name)
		out.WriteString(`="`)
		writeEscaped(out, l.Value, true)
		out.WriteByte('"')
	}
	if bound != "" {
		if len(labels) > 0 {
			out.WriteByte(',')
		}
		out.WriteString(`le="`)
		out.WriteString(bound)
		out.WriteByte('"')
	}
	out.WriteByte('}')
}

func renderBucketLine(out *strings.Builder, name string, labels []Label, bound string, count uint64) {
	out.WriteString(name)
	out.WriteString("_bucket")
	renderLabels(out, labels, bound)
	out.WriteByte(' ')
	out.WriteString(strconv.FormatUint(count, 10))
	out.WriteByte('\n')
}

func writeEscaped(out *strings.Builder, value string, quotes bool) {
	// Range over runes so invalid UTF-8 byte sequences are replaced with U+FFFD,
	// preserving valid UTF-8 Prometheus 0.0.4 text exposition.
	for _, r := range value {
		switch r {
		case '\\':
			out.WriteString(`\\`)
		case '\n':
			out.WriteString(`\n`)
		case '"':
			if quotes {
				out.WriteString(`\"`)
			} else {
				out.WriteByte('"')
			}
		default:
			out.WriteRune(r)
		}
	}
}

func sanitizeUTF8(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		out.WriteRune(r)
	}
	return out.String()
}

func formatFloat(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	default:
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
}
