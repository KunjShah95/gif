package pkg

func Transpose(m [][]int) [][]int {
	out := make([][]int, len(m))
	for i := range out {
		out[i] = make([]int, len(m))
		for j := range m {
			out[i][j] = m[j][i]
		}
	}
	return out
}
