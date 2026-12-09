package app

import "net/http"

// Routes wires the handlers.
func Routes(s *Store) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/list", ListHandler(s))
	return mux
}
