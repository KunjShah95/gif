package calc

// ShippingFee charges 5 per kg plus a 10 flat handling fee.
func ShippingFee(kg int) int {
	return kg*5 + 10
}

// Discount applies 15% off totals above 100.
func Discount(total int) int {
	if total > 100 {
		return total - total*15/100
	}
	return total
}
