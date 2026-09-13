package server

import (
	"net/http"

	"speiseplan/internal/view"
)

// settings shows this instance's id and version, which is what the Home
// Assistant integration asks for when you set it up.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Settings(s.instanceID, s.version).Render(r.Context(), w)
}
