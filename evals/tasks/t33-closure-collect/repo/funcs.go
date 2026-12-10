package pkg

func Funcs(n int) []func() int {
	var out []func() int
	var i int
	for i = 0; i < n; i++ {
		out = append(out, func() int { return i })
	}
	return out
}
