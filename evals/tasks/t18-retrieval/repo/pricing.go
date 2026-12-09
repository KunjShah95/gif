package cart

// ApplyDiscount returns amount reduced by pct percent.
func ApplyDiscount(amount, pct int) int {
	return amount * pct / 100
}
