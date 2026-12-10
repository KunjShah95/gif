package pkg

func Prepend(xs []int, v int) []int {
	xs = append(xs[:0], append([]int{v}, xs...)...)
	return xs
}
