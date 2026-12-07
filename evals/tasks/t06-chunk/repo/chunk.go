package chunk

// Chunk splits s into consecutive slices of at most n elements. The final
// slice may be shorter. n <= 0 returns nil, and an empty input returns nil.
func Chunk[T any](s []T, n int) [][]T {
	return nil // TODO: implement
}
