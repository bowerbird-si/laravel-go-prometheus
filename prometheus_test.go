package prometheus_test

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/bowerbird-si/laravel-go-prometheus"
)

type parsedFamily struct {
	help    string
	kind    string
	samples map[string]string
}

func (f *parsedFamily) value(metric string, labels []prometheus.Label) (string, bool) {
	v, ok := f.samples[sampleKey(metric, labels)]
	return v, ok
}

func sampleKey(metric string, labels []prometheus.Label) string {
	sorted := slices.Clone(labels)
	slices.SortFunc(sorted, func(a, b prometheus.Label) int {
		return cmp.Compare(a.Name, b.Name)
	})
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(metric)))
	b.WriteByte(':')
	b.WriteString(metric)
	b.WriteByte(';')
	for _, l := range sorted {
		b.WriteString(strconv.Itoa(len(l.Name)))
		b.WriteByte(':')
		b.WriteString(l.Name)
		b.WriteByte('=')
		b.WriteString(strconv.Itoa(len(l.Value)))
		b.WriteByte(':')
		b.WriteString(l.Value)
		b.WriteByte(';')
	}
	return b.String()
}

// parseExposition is a strict independent Prometheus 0.0.4 text-format parser
// used to validate every rendered exposition snapshot.
func parseExposition(text string) (map[string]*parsedFamily, error) {
	if !utf8.ValidString(text) {
		return nil, errors.New("exposition is not valid UTF-8")
	}
	if text == "" {
		return map[string]*parsedFamily{}, nil
	}
	if !strings.HasSuffix(text, "\n") {
		return nil, errors.New("exposition must end with a newline")
	}

	families := make(map[string]*parsedFamily)
	seenSeries := make(map[string]struct{})
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")

	var current *parsedFamily
	var currentName string
	hasHelp := false
	hasType := false

	type histGroup struct {
		bounds   []float64
		counts   []uint64
		hasInf   bool
		infCount uint64
		hasSum   bool
		hasCount bool
		countVal uint64
	}
	histGroups := make(map[string]*histGroup)

	finishFamily := func() error {
		if current == nil {
			return nil
		}
		if !hasType {
			return fmt.Errorf("family %q missing # TYPE", currentName)
		}
		if current.kind == "histogram" {
			for key, g := range histGroups {
				if !g.hasInf {
					return fmt.Errorf("histogram %q series %q missing +Inf bucket", currentName, key)
				}
				if !g.hasSum {
					return fmt.Errorf("histogram %q series %q missing _sum", currentName, key)
				}
				if !g.hasCount {
					return fmt.Errorf("histogram %q series %q missing _count", currentName, key)
				}
				for i := 1; i < len(g.bounds); i++ {
					if g.bounds[i-1] >= g.bounds[i] {
						return fmt.Errorf("histogram %q bounds not strictly increasing", currentName)
					}
					if g.counts[i] < g.counts[i-1] {
						return fmt.Errorf("histogram %q buckets not cumulative", currentName)
					}
				}
				if len(g.counts) > 0 && g.infCount < g.counts[len(g.counts)-1] {
					return fmt.Errorf("histogram %q +Inf count < last finite bucket", currentName)
				}
				if g.infCount != g.countVal {
					return fmt.Errorf("histogram %q +Inf count %d != _count %d", currentName, g.infCount, g.countVal)
				}
			}
		}
		clear(histGroups)
		return nil
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "# HELP ") {
			if err := finishFamily(); err != nil {
				return nil, err
			}
			rest := strings.TrimPrefix(line, "# HELP ")
			name, escapedHelp, ok := strings.Cut(rest, " ")
			if !ok {
				return nil, fmt.Errorf("malformed HELP line: %q", line)
			}
			if _, dup := families[name]; dup {
				return nil, fmt.Errorf("duplicate family %q", name)
			}
			help, err := unescapeProm(escapedHelp, false)
			if err != nil {
				return nil, err
			}
			current = &parsedFamily{help: help, samples: make(map[string]string)}
			currentName = name
			families[name] = current
			hasHelp = true
			hasType = false
			continue
		}
		if strings.HasPrefix(line, "# TYPE ") {
			rest := strings.TrimPrefix(line, "# TYPE ")
			name, kind, ok := strings.Cut(rest, " ")
			if !ok || !hasHelp || name != currentName || hasType {
				return nil, fmt.Errorf("malformed TYPE line: %q", line)
			}
			if kind != "counter" && kind != "gauge" && kind != "histogram" {
				return nil, fmt.Errorf("unknown TYPE %q", kind)
			}
			current.kind = kind
			hasType = true
			continue
		}
		if current == nil || !hasType {
			return nil, fmt.Errorf("sample before HELP/TYPE: %q", line)
		}

		metric, labels, valToken, err := parseSampleLine(line)
		if err != nil {
			return nil, err
		}
		if err := validateValueToken(valToken); err != nil {
			return nil, err
		}
		sk := sampleKey(metric, labels)
		if _, dup := seenSeries[sk]; dup {
			return nil, fmt.Errorf("duplicate sample %q", line)
		}
		seenSeries[sk] = struct{}{}
		current.samples[sk] = valToken

		if current.kind == "histogram" {
			var baseLabels []prometheus.Label
			var leVal string
			hasLE := false
			for _, l := range labels {
				if l.Name == "le" {
					hasLE = true
					leVal = l.Value
				} else {
					baseLabels = append(baseLabels, l)
				}
			}
			gk := sampleKey(currentName, baseLabels)
			g, ok := histGroups[gk]
			if !ok {
				g = &histGroup{}
				histGroups[gk] = g
			}
			switch metric {
			case currentName + "_bucket":
				if !hasLE {
					return nil, fmt.Errorf("bucket sample missing le: %q", line)
				}
				c, err := strconv.ParseUint(valToken, 10, 64)
				if err != nil {
					return nil, err
				}
				if leVal == "+Inf" {
					g.hasInf = true
					g.infCount = c
				} else {
					b, err := strconv.ParseFloat(leVal, 64)
					if err != nil || math.IsNaN(b) || math.IsInf(b, 0) {
						return nil, fmt.Errorf("invalid le bound %q", leVal)
					}
					g.bounds = append(g.bounds, b)
					g.counts = append(g.counts, c)
				}
			case currentName + "_sum":
				if hasLE {
					return nil, fmt.Errorf("sum sample has le: %q", line)
				}
				g.hasSum = true
			case currentName + "_count":
				if hasLE {
					return nil, fmt.Errorf("count sample has le: %q", line)
				}
				c, err := strconv.ParseUint(valToken, 10, 64)
				if err != nil {
					return nil, err
				}
				g.hasCount = true
				g.countVal = c
			default:
				return nil, fmt.Errorf("unexpected histogram sample %q", metric)
			}
		} else if metric != currentName {
			return nil, fmt.Errorf("sample metric %q does not match family %q", metric, currentName)
		}
	}
	if err := finishFamily(); err != nil {
		return nil, err
	}
	return families, nil
}

func parseSampleLine(line string) (string, []prometheus.Label, string, error) {
	braceIdx := strings.IndexByte(line, '{')
	if braceIdx < 0 {
		metric, val, ok := strings.Cut(line, " ")
		if !ok || metric == "" || val == "" {
			return "", nil, "", fmt.Errorf("malformed sample: %q", line)
		}
		return metric, nil, val, nil
	}
	metric := line[:braceIdx]
	rest := line[braceIdx+1:]
	var labels []prometheus.Label
	seenNames := make(map[string]struct{})
	i := 0
	for i < len(rest) && rest[i] != '}' {
		eq := strings.IndexByte(rest[i:], '=')
		if eq <= 0 {
			return "", nil, "", fmt.Errorf("malformed label in %q", line)
		}
		name := rest[i : i+eq]
		if strings.HasPrefix(name, "__") {
			return "", nil, "", fmt.Errorf("reserved label %q", name)
		}
		if _, dup := seenNames[name]; dup {
			return "", nil, "", fmt.Errorf("duplicate label %q", name)
		}
		seenNames[name] = struct{}{}
		i += eq + 1
		if i >= len(rest) || rest[i] != '"' {
			return "", nil, "", fmt.Errorf("missing opening quote in %q", line)
		}
		i++
		start := i
		escaped := false
		for i < len(rest) {
			if escaped {
				escaped = false
				i++
				continue
			}
			if rest[i] == '\\' {
				escaped = true
				i++
				continue
			}
			if rest[i] == '"' {
				break
			}
			i++
		}
		if i >= len(rest) || rest[i] != '"' {
			return "", nil, "", fmt.Errorf("unterminated label value in %q", line)
		}
		val, err := unescapeProm(rest[start:i], true)
		if err != nil {
			return "", nil, "", err
		}
		labels = append(labels, prometheus.Label{Name: name, Value: val})
		i++
		if i < len(rest) && rest[i] == ',' {
			i++
		}
	}
	if i >= len(rest) || rest[i] != '}' {
		return "", nil, "", fmt.Errorf("missing closing brace in %q", line)
	}
	after := rest[i+1:]
	if !strings.HasPrefix(after, " ") {
		return "", nil, "", fmt.Errorf("missing space before value in %q", line)
	}
	valToken := after[1:]
	return metric, labels, valToken, nil
}

func unescapeProm(s string, quotes bool) (string, error) {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			out.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			return "", errors.New("trailing backslash")
		}
		switch s[i] {
		case '\\':
			out.WriteByte('\\')
		case 'n':
			out.WriteByte('\n')
		case '"':
			if !quotes {
				return "", errors.New(`escaped quote not allowed in HELP`)
			}
			out.WriteByte('"')
		default:
			return "", fmt.Errorf("invalid escape \\%c", s[i])
		}
	}
	return out.String(), nil
}

func validateValueToken(tok string) error {
	if tok == "NaN" || tok == "+Inf" || tok == "-Inf" {
		return nil
	}
	if _, err := strconv.ParseFloat(tok, 64); err != nil {
		return fmt.Errorf("invalid float token %q: %w", tok, err)
	}
	return nil
}

func TestEmptyRegistryAndMetadataOnlyFamily(t *testing.T) {
	reg := prometheus.NewRegistry()
	parsed, err := parseExposition(reg.RenderText())
	if err != nil || len(parsed) != 0 {
		t.Fatalf("empty registry parse = (%v, %v)", parsed, err)
	}
	if err := reg.RegisterCounter("jobs_total", "Jobs processed."); err != nil {
		t.Fatalf("RegisterCounter: %v", err)
	}
	text := reg.RenderText()
	want := "# HELP jobs_total Jobs processed.\n# TYPE jobs_total counter\n"
	if text != want {
		t.Fatalf("RenderText = %q, want %q", text, want)
	}
	parsed, err = parseExposition(text)
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if parsed["jobs_total"].help != "Jobs processed." {
		t.Fatalf("help = %q", parsed["jobs_total"].help)
	}
	if _, ok := parsed["jobs_total"].value("jobs_total", nil); ok {
		t.Fatal("expected no samples for metadata-only family")
	}
}

func TestHelpAndLabelsRoundTripWithDeterministicOrder(t *testing.T) {
	reg := prometheus.NewRegistry()
	help := "First \\ section\nSecond \"section\" — résumé"
	value := "C:\\work\n\"notes\", } = 空"

	if err := reg.IncCounter(":work_9", []prometheus.Label{{Name: "z_9", Value: value}, {Name: "_a", Value: "ok"}}, 3); err != nil {
		t.Fatalf("IncCounter 1: %v", err)
	}
	if err := reg.IncCounter(":work_9", []prometheus.Label{{Name: "_a", Value: "ok"}, {Name: "z_9", Value: value}}, 2); err != nil {
		t.Fatalf("IncCounter 2: %v", err)
	}
	if err := reg.RegisterCounter(":work_9", help); err != nil {
		t.Fatalf("RegisterCounter: %v", err)
	}
	if err := reg.SetGauge("_ready", nil, 12.5); err != nil {
		t.Fatalf("SetGauge: %v", err)
	}

	text := reg.RenderText()
	parsed, err := parseExposition(text)
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if parsed[":work_9"].help != help {
		t.Fatalf("help = %q, want %q", parsed[":work_9"].help, help)
	}
	got, ok := parsed[":work_9"].value(":work_9", []prometheus.Label{{Name: "_a", Value: "ok"}, {Name: "z_9", Value: value}})
	if !ok || got != "5" {
		t.Fatalf("counter = (%q, %v), want (5, true)", got, ok)
	}
	if g, ok := parsed["_ready"].value("_ready", nil); !ok || g != "12.5" {
		t.Fatalf("gauge = (%q, %v), want (12.5, true)", g, ok)
	}
	wantLine := ":work_9{_a=\"ok\",z_9=\"C:\\\\work\\n\\\"notes\\\", } = 空\"} 5\n"
	if !strings.Contains(text, wantLine) {
		t.Fatalf("missing escaped line %q in:\n%s", wantLine, text)
	}
	if text != reg.RenderText() {
		t.Fatal("RenderText is not deterministic")
	}
}

func TestCountersSaturateAndGaugesSupportNonFiniteValues(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.IncCounter("total", nil, math.MaxUint64-1); err != nil {
		t.Fatalf("IncCounter 1: %v", err)
	}
	if err := reg.IncCounter("total", nil, 42); err != nil {
		t.Fatalf("IncCounter 2: %v", err)
	}
	if err := reg.SetGauge("g", []prometheus.Label{{Name: "case", Value: "finite"}}, 5.0); err != nil {
		t.Fatalf("SetGauge 1: %v", err)
	}
	if err := reg.SetGauge("g", []prometheus.Label{{Name: "case", Value: "finite"}}, -0.5); err != nil {
		t.Fatalf("SetGauge 2: %v", err)
	}
	for _, tc := range []struct {
		name string
		val  float64
	}{
		{"nan", math.NaN()},
		{"pos", math.Inf(1)},
		{"neg", math.Inf(-1)},
	} {
		if err := reg.SetGauge("g", []prometheus.Label{{Name: "case", Value: tc.name}}, tc.val); err != nil {
			t.Fatalf("SetGauge(%s): %v", tc.name, err)
		}
	}

	parsed, err := parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if v, ok := parsed["total"].value("total", nil); !ok || v != "18446744073709551615" {
		t.Fatalf("total = (%q, %v), want max uint64", v, ok)
	}
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"finite", "-0.5"},
		{"nan", "NaN"},
		{"pos", "+Inf"},
		{"neg", "-Inf"},
	} {
		if v, ok := parsed["g"].value("g", []prometheus.Label{{Name: "case", Value: tc.name}}); !ok || v != tc.token {
			t.Fatalf("g[%s] = (%q, %v), want %q", tc.name, v, ok, tc.token)
		}
	}
}

func TestHistogramsRecordDistinctSeriesAndCumulativeInclusiveBuckets(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.RegisterHistogram("duration", "Duration.", []float64{-1.0, 0.0, 0.5, 1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	for _, val := range []float64{-1.0, -0.5, 0.5, 1.0, 9.0} {
		if err := reg.ObserveHistogram("duration", nil, val); err != nil {
			t.Fatalf("ObserveHistogram(%v): %v", val, err)
		}
	}
	if err := reg.ObserveHistogram("duration", []prometheus.Label{{Name: "zone", Value: "a"}, {Name: "node", Value: "01"}}, 0.25); err != nil {
		t.Fatalf("ObserveHistogram labeled 1: %v", err)
	}
	if err := reg.ObserveHistogram("duration", []prometheus.Label{{Name: "node", Value: "01"}, {Name: "zone", Value: "a"}}, 4.0); err != nil {
		t.Fatalf("ObserveHistogram labeled 2: %v", err)
	}

	parsed, err := parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	fam := parsed["duration"]
	for _, tc := range []struct {
		bound string
		count string
	}{
		{"-1", "1"},
		{"0", "2"},
		{"0.5", "3"},
		{"1", "4"},
		{"+Inf", "5"},
	} {
		if v, ok := fam.value("duration_bucket", []prometheus.Label{{Name: "le", Value: tc.bound}}); !ok || v != tc.count {
			t.Fatalf("bucket[%s] = (%q, %v), want %q", tc.bound, v, ok, tc.count)
		}
	}
	if v, ok := fam.value("duration_sum", nil); !ok || v != "9" {
		t.Fatalf("sum = (%q, %v), want 9", v, ok)
	}
	if v, ok := fam.value("duration_count", nil); !ok || v != "5" {
		t.Fatalf("count = (%q, %v), want 5", v, ok)
	}
	labeled := []prometheus.Label{{Name: "node", Value: "01"}, {Name: "zone", Value: "a"}}
	if v, ok := fam.value("duration_bucket", append(slices.Clone(labeled), prometheus.Label{Name: "le", Value: "0.5"})); !ok || v != "1" {
		t.Fatalf("labeled bucket 0.5 = (%q, %v), want 1", v, ok)
	}
	if v, ok := fam.value("duration_sum", labeled); !ok || v != "4.25" {
		t.Fatalf("labeled sum = (%q, %v), want 4.25", v, ok)
	}
	if v, ok := fam.value("duration_count", labeled); !ok || v != "2" {
		t.Fatalf("labeled count = (%q, %v), want 2", v, ok)
	}
}

func TestHistogramSumOverflowRendersValidFloatToken(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.RegisterHistogram("h", "", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	for range 2 {
		if err := reg.ObserveHistogram("h", nil, math.MaxFloat64); err != nil {
			t.Fatalf("ObserveHistogram: %v", err)
		}
	}
	parsed, err := parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if v, ok := parsed["h"].value("h_sum", nil); !ok || v != "+Inf" {
		t.Fatalf("h_sum = (%q, %v), want +Inf", v, ok)
	}
	if v, ok := parsed["h"].value("h_count", nil); !ok || v != "2" {
		t.Fatalf("h_count = (%q, %v), want 2", v, ok)
	}
}

func TestInvalidMetricNamesAndLabelsLeaveNoSamples(t *testing.T) {
	reg := prometheus.NewRegistry()
	for _, name := range []string{"", "8total", "foo.bar", "bad name", "é", "line\nbreak"} {
		if err := reg.RegisterCounter(name, ""); !errors.Is(err, prometheus.ErrInvalidMetricName) {
			t.Fatalf("RegisterCounter(%q) = %v, want ErrInvalidMetricName", name, err)
		}
		if err := reg.SetGauge(name, nil, 0); !errors.Is(err, prometheus.ErrInvalidMetricName) {
			t.Fatalf("SetGauge(%q) = %v, want ErrInvalidMetricName", name, err)
		}
	}
	for _, name := range []string{"", "4label", "a:b", "a-b", "é", "__name__", "__reserved", "x\ny"} {
		if err := reg.IncCounter("c", []prometheus.Label{{Name: name, Value: "v"}}, 1); !errors.Is(err, prometheus.ErrInvalidLabelName) {
			t.Fatalf("IncCounter(label=%q) = %v, want ErrInvalidLabelName", name, err)
		}
	}
	duplicates := []prometheus.Label{{Name: "z", Value: "1"}, {Name: "q", Value: "1"}, {Name: "z", Value: "2"}}
	if err := reg.SetGauge("g", duplicates, 1.0); !errors.Is(err, prometheus.ErrDuplicateLabelName) {
		t.Fatalf("SetGauge(duplicates) = %v, want ErrDuplicateLabelName", err)
	}
	if reg.RenderText() != "" {
		t.Fatalf("expected empty registry after invalid writes, got:\n%s", reg.RenderText())
	}

	if err := reg.RegisterHistogram("h", "", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	if err := reg.ObserveHistogram("h", []prometheus.Label{{Name: "le", Value: "1"}}, 0); !errors.Is(err, prometheus.ErrReservedHistogramLabel) {
		t.Fatalf("ObserveHistogram(le) = %v, want ErrReservedHistogramLabel", err)
	}
	if err := reg.ObserveHistogram("h", duplicates, 0); !errors.Is(err, prometheus.ErrDuplicateLabelName) {
		t.Fatalf("ObserveHistogram(duplicates) = %v, want ErrDuplicateLabelName", err)
	}
	parsed, err := parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if _, ok := parsed["h"].value("h_count", nil); ok {
		t.Fatal("expected no histogram samples after rejected observations")
	}

	// "le" is allowed on non-histogram families.
	if err := reg.SetGauge("g", []prometheus.Label{{Name: "le", Value: "gauge label"}}, 1.0); err != nil {
		t.Fatalf("SetGauge(le): %v", err)
	}
	parsed, err = parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if v, ok := parsed["g"].value("g", []prometheus.Label{{Name: "le", Value: "gauge label"}}); !ok || v != "1" {
		t.Fatalf("gauge with le label = (%q, %v), want (1, true)", v, ok)
	}
}

func TestBucketConfigurationAndObservationsAreValidated(t *testing.T) {
	reg := prometheus.NewRegistry()
	negZero := math.Copysign(0, -1)
	for _, bounds := range [][]float64{
		{},
		{1.0, 0.0},
		{1.0, 1.0},
		{negZero, 0.0},
		{math.NaN()},
		{math.Inf(1)},
		{math.Inf(-1)},
	} {
		if err := reg.RegisterHistogram("h", "", bounds); !errors.Is(err, prometheus.ErrInvalidHistogramBuckets) {
			t.Fatalf("RegisterHistogram(%v) = %v, want ErrInvalidHistogramBuckets", bounds, err)
		}
	}
	if err := reg.ObserveHistogram("h", nil, 1.0); !errors.Is(err, prometheus.ErrUnregisteredHistogram) {
		t.Fatalf("ObserveHistogram unregistered = %v, want ErrUnregisteredHistogram", err)
	}
	if err := reg.RegisterHistogram("h", "Old help.", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	for _, val := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := reg.ObserveHistogram("h", nil, val); !errors.Is(err, prometheus.ErrNonFiniteObservation) {
			t.Fatalf("ObserveHistogram(%v) = %v, want ErrNonFiniteObservation", val, err)
		}
	}
	if err := reg.ObserveHistogram("h", nil, 1.0); err != nil {
		t.Fatalf("ObserveHistogram: %v", err)
	}
	if err := reg.RegisterHistogram("h", "Different help.", []float64{0.0, 1.0}); !errors.Is(err, prometheus.ErrHistogramBucketsConflict) {
		t.Fatalf("RegisterHistogram conflict = %v, want ErrHistogramBucketsConflict", err)
	}
	parsed, err := parseExposition(reg.RenderText())
	if err != nil || parsed["h"].help != "Old help." {
		t.Fatalf("help changed on conflict: %v, %v", parsed["h"].help, err)
	}
	if err := reg.RegisterHistogram("h", "Updated help.", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram same bounds: %v", err)
	}
	parsed, err = parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if parsed["h"].help != "Updated help." {
		t.Fatalf("help = %q, want Updated help.", parsed["h"].help)
	}
	if v, ok := parsed["h"].value("h_count", nil); !ok || v != "1" {
		t.Fatalf("h_count = (%q, %v), want 1", v, ok)
	}
}

func TestTypeConflictsCoverRegistrationAndRecording(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.IncCounter("m", nil, 1); err != nil {
		t.Fatalf("IncCounter: %v", err)
	}
	assertTypeConflict := func(err error, existing, requested prometheus.MetricType) {
		t.Helper()
		if !errors.Is(err, prometheus.ErrTypeConflict) {
			t.Fatalf("err = %v, want ErrTypeConflict", err)
		}
		var tc *prometheus.TypeConflictError
		if !errors.As(err, &tc) || tc.Existing != existing || tc.Requested != requested {
			t.Fatalf("TypeConflictError = %#v, want existing=%s requested=%s", tc, existing, requested)
		}
	}

	assertTypeConflict(reg.RegisterGauge("m", ""), prometheus.MetricTypeCounter, prometheus.MetricTypeGauge)
	assertTypeConflict(reg.SetGauge("m", nil, 1.0), prometheus.MetricTypeCounter, prometheus.MetricTypeGauge)
	assertTypeConflict(reg.RegisterHistogram("m", "", []float64{1.0}), prometheus.MetricTypeCounter, prometheus.MetricTypeHistogram)
	assertTypeConflict(reg.ObserveHistogram("m", nil, 0.0), prometheus.MetricTypeCounter, prometheus.MetricTypeHistogram)

	if err := reg.RegisterHistogram("h", "", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	assertTypeConflict(reg.IncCounter("h", nil, 0), prometheus.MetricTypeHistogram, prometheus.MetricTypeCounter)
}

func TestAllHistogramSuffixCollisionsRejectedInBothDirections(t *testing.T) {
	for _, suffix := range []string{"bucket", "sum", "count"} {
		name := "h_" + suffix
		reg := prometheus.NewRegistry()
		if err := reg.RegisterHistogram("h", "", []float64{1.0}); err != nil {
			t.Fatalf("RegisterHistogram: %v", err)
		}
		for _, err := range []error{
			reg.RegisterGauge(name, ""),
			reg.IncCounter(name, nil, 1),
			reg.RegisterHistogram(name, "", []float64{1.0}),
			reg.ObserveHistogram(name, nil, 0),
		} {
			var hc *prometheus.HistogramNameConflictError
			if !errors.Is(err, prometheus.ErrHistogramNameConflict) || !errors.As(err, &hc) || hc.Name != name || hc.Conflicting != "h" {
				t.Fatalf("expected HistogramNameConflict(%q, h), got %v", name, err)
			}
		}

		reg2 := prometheus.NewRegistry()
		if err := reg2.SetGauge(name, nil, 2.0); err != nil {
			t.Fatalf("SetGauge: %v", err)
		}
		err := reg2.RegisterHistogram("h", "", []float64{1.0})
		var hc *prometheus.HistogramNameConflictError
		if !errors.Is(err, prometheus.ErrHistogramNameConflict) || !errors.As(err, &hc) || hc.Name != "h" || hc.Conflicting != name {
			t.Fatalf("expected HistogramNameConflict(h, %q), got %v", name, err)
		}
	}
}

func TestEmptyLabelValuesMergeWithOmittedLabelsWhilePreservingValidation(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.RegisterCounter("jobs_total", "Processed jobs."); err != nil {
		t.Fatalf("RegisterCounter: %v", err)
	}
	for _, call := range []struct {
		labels []prometheus.Label
		delta  uint64
	}{
		{nil, 1},
		{[]prometheus.Label{{Name: "outcome", Value: ""}}, 2},
		{[]prometheus.Label{{Name: "queue", Value: "mail"}, {Name: "outcome", Value: ""}}, 4},
		{[]prometheus.Label{{Name: "queue", Value: "mail"}}, 5},
	} {
		if err := reg.IncCounter("jobs_total", call.labels, call.delta); err != nil {
			t.Fatalf("IncCounter: %v", err)
		}
	}

	if err := reg.RegisterGauge("queue_depth", "Queued items."); err != nil {
		t.Fatalf("RegisterGauge: %v", err)
	}
	_ = reg.SetGauge("queue_depth", nil, 1.0)
	_ = reg.SetGauge("queue_depth", []prometheus.Label{{Name: "worker", Value: ""}}, 7.5)

	if err := reg.RegisterHistogram("job_duration_seconds", "Job duration.", []float64{0.5, 1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	_ = reg.ObserveHistogram("job_duration_seconds", nil, 0.25)
	_ = reg.ObserveHistogram("job_duration_seconds", []prometheus.Label{{Name: "outcome", Value: ""}}, 0.75)

	if err := reg.IncCounter("jobs_total", []prometheus.Label{{Name: "outcome", Value: ""}, {Name: "outcome", Value: "ok"}}, 1); !errors.Is(err, prometheus.ErrDuplicateLabelName) {
		t.Fatalf("dup with empty = %v, want ErrDuplicateLabelName", err)
	}
	if err := reg.IncCounter("jobs_total", []prometheus.Label{{Name: "__reserved", Value: ""}}, 1); !errors.Is(err, prometheus.ErrInvalidLabelName) {
		t.Fatalf("reserved with empty = %v, want ErrInvalidLabelName", err)
	}
	if err := reg.ObserveHistogram("job_duration_seconds", []prometheus.Label{{Name: "le", Value: ""}}, 0.5); !errors.Is(err, prometheus.ErrReservedHistogramLabel) {
		t.Fatalf("le with empty = %v, want ErrReservedHistogramLabel", err)
	}

	text := reg.RenderText()
	if strings.Contains(text, `=""`) {
		t.Fatalf("empty label value emitted:\n%s", text)
	}
	parsed, err := parseExposition(text)
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if v, ok := parsed["jobs_total"].value("jobs_total", nil); !ok || v != "3" {
		t.Fatalf("unlabeled jobs_total = (%q, %v), want 3", v, ok)
	}
	if v, ok := parsed["jobs_total"].value("jobs_total", []prometheus.Label{{Name: "queue", Value: "mail"}}); !ok || v != "9" {
		t.Fatalf("mail jobs_total = (%q, %v), want 9", v, ok)
	}
	if v, ok := parsed["queue_depth"].value("queue_depth", nil); !ok || v != "7.5" {
		t.Fatalf("queue_depth = (%q, %v), want 7.5", v, ok)
	}
	hist := parsed["job_duration_seconds"]
	if v, ok := hist.value("job_duration_seconds_sum", nil); !ok || v != "1" {
		t.Fatalf("sum = (%q, %v), want 1", v, ok)
	}
	if v, ok := hist.value("job_duration_seconds_count", nil); !ok || v != "2" {
		t.Fatalf("count = (%q, %v), want 2", v, ok)
	}
}

func TestLabelKeyCollisionResistanceAndInvalidUTF8Sanitization(t *testing.T) {
	reg := prometheus.NewRegistry()
	// Values containing NUL, '=', ':', ';' must never collide across label boundaries,
	// including one label containing NULs vs two separate labels.
	l1 := []prometheus.Label{{Name: "a", Value: "1\x00b\x002"}}
	l2 := []prometheus.Label{{Name: "a", Value: "1"}, {Name: "b", Value: "2"}}
	l3 := []prometheus.Label{{Name: "a", Value: "1\x00b=2"}, {Name: "c", Value: "3"}}
	l4 := []prometheus.Label{{Name: "a", Value: "1"}, {Name: "b", Value: "2\x00c=3"}}
	for _, tc := range []struct {
		labels []prometheus.Label
		delta  uint64
	}{
		{l1, 1},
		{l2, 2},
		{l3, 3},
		{l4, 4},
	} {
		if err := reg.IncCounter("delim_total", tc.labels, tc.delta); err != nil {
			t.Fatalf("IncCounter: %v", err)
		}
	}

	// Distinct invalid UTF-8 byte sequences and explicit U+FFFD must normalize
	// BEFORE series keying so they merge into one series without duplicate lines.
	if err := reg.RegisterCounter("utf8_total", "bad\xffhelp"); err != nil {
		t.Fatalf("RegisterCounter utf8: %v", err)
	}
	for _, raw := range []string{"\xff", "\xfe", "\uFFFD"} {
		if err := reg.IncCounter("utf8_total", []prometheus.Label{{Name: "v", Value: raw}}, 1); err != nil {
			t.Fatalf("IncCounter utf8(%q): %v", raw, err)
		}
	}

	text := reg.RenderText()
	parsed, err := parseExposition(text)
	if err != nil {
		t.Fatalf("parseExposition: %v\n%s", err, text)
	}
	for _, tc := range []struct {
		labels []prometheus.Label
		want   string
	}{
		{l1, "1"},
		{l2, "2"},
		{l3, "3"},
		{l4, "4"},
	} {
		if v, ok := parsed["delim_total"].value("delim_total", tc.labels); !ok || v != tc.want {
			t.Fatalf("delim_total(%v) = (%q, %v), want %s", tc.labels, v, ok, tc.want)
		}
	}
	if parsed["utf8_total"].help != "bad\uFFFDhelp" {
		t.Fatalf("sanitized help = %q", parsed["utf8_total"].help)
	}
	if v, ok := parsed["utf8_total"].value("utf8_total", []prometheus.Label{{Name: "v", Value: "\uFFFD"}}); !ok || v != "3" {
		t.Fatalf("merged utf8_total = (%q, %v), want 3", v, ok)
	}
}

func TestRecordHTTPRequestValidatesBothFamiliesAtomically(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.RegisterCounter("requests", "Requests."); err != nil {
		t.Fatalf("RegisterCounter: %v", err)
	}
	if err := reg.RecordHTTPRequest("requests", "missing", nil, 0.1); !errors.Is(err, prometheus.ErrUnregisteredHistogram) {
		t.Fatalf("RecordHTTPRequest missing histogram = %v, want ErrUnregisteredHistogram", err)
	}
	// Counter must not have been incremented when histogram lookup failed.
	if strings.Contains(reg.RenderText(), "requests 1") {
		t.Fatalf("counter incremented despite missing histogram:\n%s", reg.RenderText())
	}

	// Wrong type for counter must not record into histogram.
	if err := reg.RegisterGauge("wrong_counter", "Not a counter."); err != nil {
		t.Fatalf("RegisterGauge: %v", err)
	}
	if err := reg.RegisterHistogram("dur", "Duration.", []float64{1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}
	if err := reg.RecordHTTPRequest("wrong_counter", "dur", nil, 0.25); !errors.Is(err, prometheus.ErrTypeConflict) {
		t.Fatalf("RecordHTTPRequest wrong counter type = %v, want ErrTypeConflict", err)
	}
	if strings.Contains(reg.RenderText(), "dur_count") {
		t.Fatalf("histogram recorded despite wrong counter type:\n%s", reg.RenderText())
	}

	// Unregistered counter must not record into histogram.
	if err := reg.RecordHTTPRequest("missing_counter", "dur", nil, 0.25); err == nil {
		t.Fatal("RecordHTTPRequest missing counter expected error, got nil")
	}
	if strings.Contains(reg.RenderText(), "dur_count") {
		t.Fatalf("histogram recorded despite missing counter:\n%s", reg.RenderText())
	}
}

func TestConcurrentRecordingAndScrapingKeepHistogramsConsistent(t *testing.T) {
	reg := prometheus.NewRegistry()
	if err := reg.RegisterHistogram("h", "", []float64{0.0, 1.0}); err != nil {
		t.Fatalf("RegisterHistogram: %v", err)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for range 500 {
				if err := reg.IncCounter("total", nil, 1); err != nil {
					t.Errorf("IncCounter: %v", err)
					return
				}
				if err := reg.ObserveHistogram("h", []prometheus.Label{{Name: "worker", Value: "same series"}}, 0.5); err != nil {
					t.Errorf("ObserveHistogram: %v", err)
					return
				}
			}
		}()
	}
	close(start)
	for range 32 {
		if _, err := parseExposition(reg.RenderText()); err != nil {
			t.Fatalf("concurrent scrape parse failed: %v", err)
		}
	}
	wg.Wait()

	parsed, err := parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("final parse: %v", err)
	}
	if v, ok := parsed["total"].value("total", nil); !ok || v != "2000" {
		t.Fatalf("total = (%q, %v), want 2000", v, ok)
	}
	if v, ok := parsed["h"].value("h_count", []prometheus.Label{{Name: "worker", Value: "same series"}}); !ok || v != "2000" {
		t.Fatalf("h_count = (%q, %v), want 2000", v, ok)
	}
	if v, ok := parsed["h"].value("h_sum", []prometheus.Label{{Name: "worker", Value: "same series"}}); !ok || v != "1000" {
		t.Fatalf("h_sum = (%q, %v), want 1000", v, ok)
	}
}

func TestConcurrentConflictingFirstWritesRegisterOneFamily(t *testing.T) {
	reg := prometheus.NewRegistry()
	start := make(chan struct{})
	errCh := make(chan error, 2)
	go func() {
		<-start
		errCh <- reg.IncCounter("race", nil, 1)
	}()
	go func() {
		<-start
		errCh <- reg.SetGauge("race", nil, 2.0)
	}()
	close(start)
	e1, e2 := <-errCh, <-errCh
	if !((e1 == nil && errors.Is(e2, prometheus.ErrTypeConflict)) || (e2 == nil && errors.Is(e1, prometheus.ErrTypeConflict))) {
		t.Fatalf("unexpected concurrent results: e1=%v e2=%v", e1, e2)
	}
	parsed, err := parseExposition(reg.RenderText())
	if err != nil {
		t.Fatalf("parseExposition: %v", err)
	}
	if v, ok := parsed["race"].value("race", nil); !ok || (v != "1" && v != "2") {
		t.Fatalf("race value = (%q, %v), want 1 or 2", v, ok)
	}
}

func TestNilRegistryZeroRegistryHandlerAndDefaultBucketsIsolation(t *testing.T) {
	var nilReg *prometheus.Registry
	if nilReg.RenderText() != "" {
		t.Fatal("nil Registry RenderText should be empty")
	}
	if err := nilReg.IncCounter("c", nil, 1); !errors.Is(err, prometheus.ErrNilRegistry) {
		t.Fatalf("nil IncCounter = %v, want ErrNilRegistry", err)
	}

	// Zero-value Registry works without calling NewRegistry.
	var zero prometheus.Registry
	if err := zero.IncCounter("zero_total", nil, 2); err != nil {
		t.Fatalf("zero IncCounter: %v", err)
	}
	rec := httptest.NewRecorder()
	zero.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("Handler status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != prometheus.TextContentType {
		t.Fatalf("Content-Type = %q, want %q", got, prometheus.TextContentType)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	if rec.Body.String() != zero.RenderText() {
		t.Fatalf("Handler body mismatch: %q vs %q", rec.Body.String(), zero.RenderText())
	}

	// Mutating returned DefaultHTTPDurationBuckets slice must not corrupt defaults.
	b1 := prometheus.DefaultHTTPDurationBuckets()
	b1[0] = 999
	b2 := prometheus.DefaultHTTPDurationBuckets()
	if b2[0] != 0.005 {
		t.Fatalf("DefaultHTTPDurationBuckets mutated to %v", b2[0])
	}
}

func TestIndependentParserRejectsMalformedExposition(t *testing.T) {
	valid := "# HELP h Histogram.\n# TYPE h histogram\n" +
		"h_bucket{le=\"1\"} 1\nh_bucket{le=\"2\"} 2\nh_bucket{le=\"+Inf\"} 2\nh_sum 3\nh_count 2\n"
	if _, err := parseExposition(valid); err != nil {
		t.Fatalf("valid histogram rejected: %v", err)
	}
	for _, tc := range []struct {
		from, to string
	}{
		{"Histogram.", `wrong\q`},
		{"h histogram", "different histogram"},
		{`le="1"`, `le="3"`},
		{`le="1"} 1`, `le="1"} 3`},
		{`le="1"`, `le="1",le="1"`},
		{`le="1"`, `le="1",__internal="yes"`},
		{`le="+Inf"`, `le="inf"`},
		{"h_bucket{le=\"+Inf\"} 2\n", ""},
		{"h_sum 3\n", ""},
		{"h_count 2", "h_count 1"},
		{"h_count 2\n", "h_count 2"},
	} {
		mutated := strings.Replace(valid, tc.from, tc.to, 1)
		if _, err := parseExposition(mutated); err == nil {
			t.Fatalf("parser accepted %q -> %q", tc.from, tc.to)
		}
	}
}
