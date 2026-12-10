package pkg

func Batches(xs []string, size int) [][]string {
	var out [][]string
	for i := 0; i+size <= len(xs); i += size {
		out = append(out, xs[i:i+size])
	}
	return out
}
