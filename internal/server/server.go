package server

import (
	"context"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/starfederation/datastar-go/datastar"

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

	// Staging actions (Datastar SSE responses).
	s.mux.HandleFunc("POST /stage/{recipeID}", s.stage)
	s.mux.HandleFunc("POST /staged/{id}/day/{day}", s.assignDay)
	s.mux.HandleFunc("DELETE /staged/{id}", s.removeStaged)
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

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = view.Page(recipeViews(recipeRows), stagedViews(stagedRows), view.Week()).Render(ctx, w)
}

// stage inserts a new staged meal for the recipe, then patches the staging area
// and that recipe's library row (filled bullet + ×N badge).
func (s *Server) stage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	recipeID, err := strconv.ParseInt(r.PathValue("recipeID"), 10, 64)
	if err != nil {
		http.Error(w, "bad recipe id", http.StatusBadRequest)
		return
	}
	if _, err := s.st.Q.StageMeal(ctx, recipeID); err != nil {
		http.Error(w, "stage failed", http.StatusInternalServerError)
		log.Printf("stage %d: %v", recipeID, err)
		return
	}
	s.patchStagingAndRow(ctx, w, r, recipeID)
}

// removeStaged deletes a staged meal and patches the staging area plus the
// affected recipe's library row.
func (s *Server) removeStaged(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad staged id", http.StatusBadRequest)
		return
	}
	recipeID, err := s.st.Q.RemoveStaged(ctx, id)
	if err != nil {
		http.Error(w, "remove failed", http.StatusInternalServerError)
		log.Printf("remove staged %d: %v", id, err)
		return
	}
	s.patchStagingAndRow(ctx, w, r, recipeID)
}

// assignDay sets a staged meal's day, re-renders the staging area, and closes
// the day picker.
func (s *Server) assignDay(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad staged id", http.StatusBadRequest)
		return
	}
	day := r.PathValue("day")
	if err := s.st.Q.AssignDay(ctx, db.AssignDayParams{Day: &day, ID: id}); err != nil {
		http.Error(w, "assign failed", http.StatusInternalServerError)
		log.Printf("assign day %d=%s: %v", id, day, err)
		return
	}
	sse := datastar.NewSSE(w, r)
	s.patchStaging(ctx, sse)
	_ = sse.MarshalAndPatchSignals(map[string]any{"openPicker": 0})
}

// --- patch helpers ---

func (s *Server) patchStagingAndRow(ctx context.Context, w http.ResponseWriter, r *http.Request, recipeID int64) {
	sse := datastar.NewSSE(w, r)
	s.patchStaging(ctx, sse)

	recipeRows, err := s.st.Q.ListRecipes(ctx)
	if err != nil {
		log.Printf("list recipes for patch: %v", err)
		return
	}
	if rv, ok := findRecipe(recipeRows, recipeID); ok {
		if html, err := renderString(ctx, view.RecipeRow(rv)); err == nil {
			_ = sse.PatchElements(html)
		}
	}
}

func (s *Server) patchStaging(ctx context.Context, sse *datastar.ServerSentEventGenerator) {
	rows, err := s.st.Q.ListStaged(ctx)
	if err != nil {
		log.Printf("list staged for patch: %v", err)
		return
	}
	html, err := renderString(ctx, view.Staging(stagedViews(rows), view.Week()))
	if err != nil {
		log.Printf("render staging: %v", err)
		return
	}
	_ = sse.PatchElements(html)
}

// --- mapping ---

func recipeView(r db.ListRecipesRow) view.Recipe {
	return view.Recipe{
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

func recipeViews(rows []db.ListRecipesRow) []view.Recipe {
	out := make([]view.Recipe, len(rows))
	for i, r := range rows {
		out[i] = recipeView(r)
	}
	return out
}

func findRecipe(rows []db.ListRecipesRow, id int64) (view.Recipe, bool) {
	for _, r := range rows {
		if r.ID == id {
			return recipeView(r), true
		}
	}
	return view.Recipe{}, false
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

func renderString(ctx context.Context, c templ.Component) (string, error) {
	var b strings.Builder
	if err := c.Render(ctx, &b); err != nil {
		return "", err
	}
	return b.String(), nil
}
