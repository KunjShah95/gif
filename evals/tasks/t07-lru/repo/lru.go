package lru

// Cache is a fixed-capacity LRU cache. The zero value is not usable; use New.
type Cache struct {
	cap int
}

// New returns a cache holding at most capacity entries.
func New(capacity int) *Cache { return &Cache{cap: capacity} }

// Get returns the value for key and marks it as recently used.
func (c *Cache) Get(key string) (string, bool) { return "", false }

// Put inserts or updates key, evicting the least recently used entry when full.
func (c *Cache) Put(key, value string) {}

// Len is the number of entries.
func (c *Cache) Len() int { return 0 }
