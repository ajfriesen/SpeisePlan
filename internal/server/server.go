package server

import (
	"io/fs"
	"net/http"

	"mise/internal/view"
	"mise/web"
)

// Server wires routing and holds shared dependencies. In Milestone 1 it only
// serves the static plan view from hard-coded sample data; the DB and Datastar
// action endpoints arrive in later milestones.
type Server struct {
	mux *http.ServeMux
}

func New() *Server {
	s := &Server{mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	staticFS, err := fs.Sub(web.Static, "static")
	if err != nil {
		panic(err)
	}
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticFS))))
	s.mux.HandleFunc("GET /{$}", s.index)
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	recipes, staged := view.SampleData()
	week := view.Week()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Page(recipes, staged, week).Render(r.Context(), w)
}
