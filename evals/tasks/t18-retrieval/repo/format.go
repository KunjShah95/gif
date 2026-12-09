package cart

import "fmt"

// Money renders cents as dollars.
func Money(c int) string { return fmt.Sprintf("$%d.%02d", c/100, c%100) }
