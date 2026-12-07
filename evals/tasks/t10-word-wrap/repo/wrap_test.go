package wrap

import (
	"reflect"
	"testing"
)

func TestWrap(t *testing.T) {
	cases := []struct {
		in   string
		w    int
		want []string
	}{
		{"the quick brown fox", 10, []string{"the quick", "brown fox"}},
		{"a bb ccc dddd", 4, []string{"a bb", "ccc", "dddd"}},
		{"supercalifragilistic is long", 6, []string{"supercalifragilistic", "is", "long"}},
		{"", 5, nil},
		{"   ", 5, nil},
		{"words", 0, nil},
	}
	for _, c := range cases {
		if got := Wrap(c.in, c.w); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Wrap(%q, %d) = %v want %v", c.in, c.w, got, c.want)
		}
	}
}
