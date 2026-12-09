package calc

import "fmt"

// Report renders the sum; it calls Compute.
func Report(xs []int) string { return fmt.Sprintf("total=%d", Compute(xs)) }
