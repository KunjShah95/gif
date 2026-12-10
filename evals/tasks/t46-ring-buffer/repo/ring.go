package pkg

type Ring struct {
	cap  int
	data []int
}

func NewRing(n int) *Ring { return &Ring{cap: n} }

func (r *Ring) Add(v int) { r.data = append(r.data, v) }

func (r *Ring) Values() []int { return r.data }
