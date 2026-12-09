package calc

// Compute sums the values.
func Compute(xs []int) int {
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}
