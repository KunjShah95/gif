package cart

// Total sums item prices (cents) and applies the discount percentage.
func Total(prices []int, discountPct int) int {
	sum := 0
	for _, p := range prices {
		sum += p
	}
	return ApplyDiscount(sum, discountPct)
}
