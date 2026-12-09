package app

import "net/http"

// ListHandler is the existing handler for /list.
func ListHandler(s *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, it := range s.items {
			w.Write([]byte(it + "\n"))
		}
	}
}
