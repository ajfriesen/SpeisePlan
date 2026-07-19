package server

import (
	"io/fs"
	"log"
	"net/http"
	"strings"

	db "mise/internal/db/gen"
	"mise/internal/store"
	"mise/internal/view"
	"mise/web"
)

// Server wires routing and holds shared dependencies.
type Server struct {
	mux *http.ServeMux
	st  *store.Store
}

func New(st *store.Store) *Server {
	s := &Server{mux: http.NewServeMux(), st: st}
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
	ctx := r.Context()

	// Self-clean: drop staged meals whose day is already in the past.
	if err := s.st.Q.PrunePastStaged(ctx); err != nil {
		log.Printf("prune past staged: %v", err)
	}

	recipeRows, err := s.st.Q.ListRecipes(ctx)
	if err != nil {
		http.Error(w, "failed to load recipes", http.StatusInternalServerError)
		log.Printf("list recipes: %v", err)
		return
	}
	stagedRows, err := s.st.Q.ListStaged(ctx)
	if err != nil {
		http.Error(w, "failed to load staged meals", http.StatusInternalServerError)
		log.Printf("list staged: %v", err)
		return
	}

	week := view.Week()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Page(recipeViews(recipeRows), stagedViews(stagedRows), week).Render(ctx, w)
}

// recipeViews maps sqlc rows into the presentation type.
func recipeViews(rows []db.ListRecipesRow) []view.Recipe {
	out := make([]view.Recipe, len(rows))
	for i, r := range rows {
		out[i] = view.Recipe{
			ID:          int(r.ID),
			Name:        r.Name,
			Minutes:     int(r.Minutes),
			Tag:         r.Tag,
			PhotoPath:   r.PhotoPath,
			SourceURL:   r.SourceUrl,
			StagedCount: int(r.StagedCount),
			Searchable:  strings.ToLower(r.Name + " " + r.Tag),
		}
	}
	return out
}

func stagedViews(rows []db.ListStagedRow) []view.StagedMeal {
	out := make([]view.StagedMeal, len(rows))
	for i, sm := range rows {
		day := ""
		if sm.Day != nil {
			day = *sm.Day
		}
		out[i] = view.StagedMeal{
			ID: int(sm.ID),
			Recipe: view.Recipe{
				ID:        int(sm.RecipeID),
				Name:      sm.Name,
				Minutes:   int(sm.Minutes),
				PhotoPath: sm.PhotoPath,
			},
			Day: day,
		}
	}
	return out
}
