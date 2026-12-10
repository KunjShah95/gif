package pkg

type Cache struct {
	cap   int
	keys  []string
	value map[string]int
}

func New(cap int) *Cache { return &Cache{cap: cap, value: map[string]int{}} }

func (c *Cache) Get(k string) (int, bool) {
	v, ok := c.value[k]
	return v, ok
}

func (c *Cache) Put(k string, v int) {
	if _, ok := c.value[k]; !ok {
		if len(c.keys) == c.cap {
			delete(c.value, c.keys[0])
			c.keys = c.keys[1:]
		}
		c.keys = append(c.keys, k)
	}
	c.value[k] = v
}
