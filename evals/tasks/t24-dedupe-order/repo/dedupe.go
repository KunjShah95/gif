package pkg

func Dedupe(xs []string) []string {
	seen := map[string]bool{}
	for _, x := range xs {
		seen[x] = true
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	return out
}
