package server

import (
	"net/http"

	"speiseplan/internal/view"
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	// Already signed in? go to the app.
	if _, ok := s.auth.SessionUser(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Login().Render(r.Context(), w)
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Setup().Render(r.Context(), w)
}

func (s *Server) account(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.auth.SessionUser(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	rows, _ := s.st.Q.ListCredentialsByUser(r.Context(), sess.UserID)
	passkeys := make([]view.Passkey, len(rows))
	for i, c := range rows {
		passkeys[i] = view.Passkey{ID: int(c.ID), Label: c.Label, Created: c.CreatedAt}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Account(sess.Username, passkeys).Render(r.Context(), w)
}
