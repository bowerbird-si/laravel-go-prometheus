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
