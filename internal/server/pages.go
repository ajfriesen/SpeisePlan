package server

import (
	"log"
	"net/http"

	"speiseplan/internal/view"
)

// settings shows this instance's id and version, which is what the Home
// Assistant integration asks for when you set it up, and carries the backup and
// restore controls.
func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	instanceID, err := s.st.InstanceID(r.Context())
	if err != nil {
		log.Printf("settings: instance id: %v", err)
		http.Error(w, "failed to load settings", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Settings(instanceID, s.version).Render(r.Context(), w)
}
