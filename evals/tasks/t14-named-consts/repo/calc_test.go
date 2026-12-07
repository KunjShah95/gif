package calc

import "testing"

func TestShippingFee(t *testing.T) {
	if got := ShippingFee(3); got != 25 {
		t.Fatalf("ShippingFee(3) = %d", got)
	}
}

func TestDiscount(t *testing.T) {
	if got := Discount(200); got != 170 {
		t.Fatalf("Discount(200) = %d", got)
	}
	if got := Discount(100); got != 100 {
		t.Fatalf("Discount(100) = %d", got)
	}
}
