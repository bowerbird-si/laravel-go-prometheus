package prometheus

import (
	"errors"
	"fmt"
)

var (
	// ErrNilRegistry reports an operation invoked on a nil *Registry.
	ErrNilRegistry = errors.New("prometheus: registry is nil")
	// ErrInvalidMetricName reports a metric name outside [a-zA-Z_:][a-zA-Z0-9_:]*.
	ErrInvalidMetricName = errors.New("prometheus: invalid metric name")
	// ErrInvalidLabelName reports a label name outside [a-zA-Z_][a-zA-Z0-9_]* or starting with "__".
	ErrInvalidLabelName = errors.New("prometheus: invalid or reserved label name")
	// ErrDuplicateLabelName reports a label name supplied more than once in one call.
	ErrDuplicateLabelName = errors.New("prometheus: duplicate label name")
	// ErrReservedHistogramLabel reports that the reserved "le" label was supplied to a histogram.
	ErrReservedHistogramLabel = errors.New(`prometheus: label "le" is reserved for histogram bucket bounds`)
	// ErrTypeConflict reports a metric already registered under a different MetricType.
	ErrTypeConflict = errors.New("prometheus: metric type conflict")
	// ErrHistogramNameConflict reports a metric name colliding with a histogram's _bucket, _sum, or _count series.
	ErrHistogramNameConflict = errors.New("prometheus: metric name conflicts with histogram suffix")
	// ErrInvalidHistogramBuckets reports empty, non-finite, or non-strictly-increasing histogram bounds.
	ErrInvalidHistogramBuckets = errors.New("prometheus: histogram buckets must be nonempty, finite, and strictly increasing")
	// ErrHistogramBucketsConflict reports re-registering a histogram with different bucket bounds.
	ErrHistogramBucketsConflict = errors.New("prometheus: histogram is registered with different buckets")
	// ErrUnregisteredHistogram reports an observation recorded for an unregistered histogram.
	ErrUnregisteredHistogram = errors.New("prometheus: histogram is not registered")
	// ErrNonFiniteObservation reports a NaN or infinite histogram observation.
	ErrNonFiniteObservation = errors.New("prometheus: histogram observations must be finite")
)

// TypeConflictError describes a conflict between a metric's registered
// [MetricType] and the type requested by a caller. It matches
// [ErrTypeConflict] with [errors.Is].
type TypeConflictError struct {
	Name      string
	Existing  MetricType
	Requested MetricType
}

// Error formats the conflict message.
func (e *TypeConflictError) Error() string {
	return fmt.Sprintf("prometheus: metric %q is registered as %s, requested %s", e.Name, e.Existing, e.Requested)
}

// Unwrap returns [ErrTypeConflict].
func (e *TypeConflictError) Unwrap() error {
	return ErrTypeConflict
}

// HistogramNameConflictError describes a collision between a metric name and a
// histogram's derived _bucket, _sum, or _count series name. It matches
// [ErrHistogramNameConflict] with [errors.Is].
type HistogramNameConflictError struct {
	Name        string
	Conflicting string
}

// Error formats the conflict message.
func (e *HistogramNameConflictError) Error() string {
	return fmt.Sprintf("prometheus: metric %q conflicts with %q through a histogram suffix", e.Name, e.Conflicting)
}

// Unwrap returns [ErrHistogramNameConflict].
func (e *HistogramNameConflictError) Unwrap() error {
	return ErrHistogramNameConflict
}
