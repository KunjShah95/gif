package app

// Store holds items.
type Store struct{ items []string }

// Add appends an item.
func (s *Store) Add(v string) { s.items = append(s.items, v) }
