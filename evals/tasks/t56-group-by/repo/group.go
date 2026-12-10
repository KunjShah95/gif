package pkg

func GroupBy(xs []string, key func(string) string) map[string][]string {
	m := map[string][]string{}
	for _, x := range xs {
		m[key(x)] = []string{x}
	}
	return m
}
