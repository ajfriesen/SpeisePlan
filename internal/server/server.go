package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/starfederation/datastar-go/datastar"

	"speiseplan/internal/auth"
	db "speiseplan/internal/db/gen"
	"speiseplan/internal/store"
	"speiseplan/internal/view"
	"speiseplan/web"
)

// Config holds runtime options for the server.
type Config struct {
	PhotoDir string // writable dir for uploaded photos
	Password string // shared secret: basic-auth fallback, or passkey bootstrap/recovery

	// Passkeys are enabled when RPID is set (HTTPS terminated by a reverse proxy).
	RPID            string
	RPOrigins       []string
	RPName          string
	InsecureCookies bool

	// Machine-client access (the Home Assistant integration). APIToken
	// authenticates read-only GETs under /api/ and /photos/; InstanceID is the
	// stable identity clients key on. Version is reported by /api/v1/info.
	APIToken   string
	InstanceID string
	Version    string
}

// Server wires routing and holds shared dependencies.
type Server struct {
	mux        *http.ServeMux
	st         *store.Store
	photoDir   string
	password   string
	apiToken   string
	instanceID string
	version    string
	auth       *auth.Auth   // nil when passkeys are disabled
	handler    http.Handler // mux, optionally wrapped by the auth middleware
}

func New(st *store.Store, cfg Config) (*Server, error) {
	s := &Server{
		mux:        http.NewServeMux(),
		st:         st,
		photoDir:   cfg.PhotoDir,
		password:   cfg.Password,
		apiToken:   cfg.APIToken,
		instanceID: cfg.InstanceID,
		version:    cfg.Version,
	}
	if cfg.RPID != "" {
		a, err := auth.New(st, auth.Config{
			RPID:          cfg.RPID,
			RPOrigins:     cfg.RPOrigins,
			RPName:        cfg.RPName,
			Password:      cfg.Password,
			SecureCookies: !cfg.InsecureCookies,
		})
		if err != nil {
			return nil, err
		}
		s.auth = a
	}
	s.routes()
	if s.auth != nil {
		s.handler = s.auth.Middleware(s.mux)
	} else {
		s.handler = s.mux
	}
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A valid API token satisfies auth on its own, in either mode. bearerOK
	// already restricts method and path, so going straight to the mux (past both
	// the basic-auth fallback and the passkey middleware) widens nothing.
	if s.bearerOK(r) {
		s.mux.ServeHTTP(w, r)
		return
	}
	// Legacy basic-auth only applies when passkeys are disabled.
	if s.auth == nil && s.password != "" && !s.authOK(r) {
		w.Header().Set("WWW-Authenticate", `Basic realm="SpeisePlan"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	s.handler.ServeHTTP(w, r)
}

// authOK accepts any username with the configured shared password.
func (s *Server) authOK(r *http.Request) bool {
	_, pass, ok := r.BasicAuth()
	return ok && subtle.ConstantTimeCompare([]byte(pass), []byte(s.password)) == 1
}

// bearerOK reports whether the request carries the API token and targets a
// read-only endpoint the token is allowed to reach.
func (s *Server) bearerOK(r *http.Request) bool {
	// An unset token must never authenticate: comparing "" to "" succeeds, so
	// without this guard a blank `Authorization: Bearer ` would let anyone read
	// the plan on an otherwise password-protected instance.
	if s.apiToken == "" {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	// Check the normalised path, so "/api/../stage/1" can't slip through a
	// prefix test that ServeMux later resolves somewhere else entirely.
	p := path.Clean(r.URL.Path)
	if !strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, "/photos/") {
		return false
	}
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	// Compare digests so the comparison can't leak the token's length.
	want, got := sha256.Sum256([]byte(s.apiToken)), sha256.Sum256([]byte(tok))
	return subtle.ConstantTimeCompare(want[:], got[:]) == 1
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

	// Recipe detail sheet.
	s.mux.HandleFunc("GET /recipe/{id}", s.openRecipe)
	s.mux.HandleFunc("POST /recipe/{id}", s.saveRecipe)
	s.mux.HandleFunc("POST /recipe/{id}/photo", s.setPhoto)
	s.mux.HandleFunc("POST /recipe", s.createRecipe)

	// View fragments (plan/week toggle).
	s.mux.HandleFunc("GET /fragments/plan", s.fragPlan)
	s.mux.HandleFunc("GET /fragments/week", s.fragWeek)

	// Uploaded photos, served from the writable dir on disk. noDirListing keeps
	// http.FileServer from enumerating the directory, which the API token would
	// otherwise reach.
	s.mux.Handle("GET /photos/", noDirListing(http.StripPrefix("/photos/", http.FileServer(http.Dir(s.photoDir)))))

	// Read-only JSON API for machine clients (see api.go).
	s.mux.HandleFunc("GET /api/v1/info", s.apiInfoHandler)
	s.mux.HandleFunc("GET /api/v1/plan", s.apiPlanHandler)
	s.mux.HandleFunc("GET /api/v1/recipes/{id}/photo", s.apiPhotoHandler)

	// Settings: always available, so the API token is reachable in both auth
	// modes (unlike /account, which only exists with passkeys on).
	s.mux.HandleFunc("GET /settings", s.settings)

	// Auth: API endpoints + login/setup/account pages.
	if s.auth != nil {
		s.auth.Routes(s.mux)
		s.mux.HandleFunc("GET /login", s.login)
		s.mux.HandleFunc("GET /setup", s.setup)
		s.mux.HandleFunc("GET /account", s.account)
	}
}

// noDirListing turns a request for a directory into a 404 rather than letting
// http.FileServer render an index of every uploaded photo.
func noDirListing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// fragPlan swaps #main back to the plan view (fresh from the DB).
func (s *Server) fragPlan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = s.st.Q.PrunePastStaged(ctx)
	recipeRows, err := s.st.Q.ListRecipes(ctx)
	if err != nil {
		http.Error(w, "failed", http.StatusInternalServerError)
		return
	}
	stagedRows, _ := s.st.Q.ListStaged(ctx)
	sse := datastar.NewSSE(w, r)
	if html, err := renderString(ctx, view.MainPlan(recipeViews(recipeRows), stagedViews(stagedRows), view.Week())); err == nil {
		_ = sse.PatchElements(html)
	}
}

// fragWeek swaps #main to the week view (meals grouped by day).
func (s *Server) fragWeek(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_ = s.st.Q.PrunePastStaged(ctx)
	stagedRows, err := s.st.Q.ListStaged(ctx)
	if err != nil {
		http.Error(w, "failed", http.StatusInternalServerError)
		return
	}
	sse := datastar.NewSSE(w, r)
	if html, err := renderString(ctx, view.MainWeek(stagedViews(stagedRows), view.Week())); err == nil {
		_ = sse.PatchElements(html)
	}
}

// setPhoto sets a recipe's photo from either a pasted URL (rphoto signal) or an
// uploaded file (multipart), then patches the hero, library row and staging.
func (s *Server) setPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad recipe id", http.StatusBadRequest)
		return
	}

	var photoPath string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		file, hdr, err := r.FormFile("photo")
		if err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		defer file.Close()
		ext := strings.ToLower(filepath.Ext(hdr.Filename))
		if ext == "" {
			ext = ".jpg"
		}
		if err := os.MkdirAll(s.photoDir, 0o755); err != nil {
			http.Error(w, "save failed", http.StatusInternalServerError)
			return
		}
		name := fmt.Sprintf("%d%s", id, ext)
		out, err := os.Create(filepath.Join(s.photoDir, name))
		if err != nil {
			http.Error(w, "save failed", http.StatusInternalServerError)
			return
		}
		if _, err := io.Copy(out, file); err != nil {
			out.Close()
			http.Error(w, "save failed", http.StatusInternalServerError)
			return
		}
		out.Close()
		photoPath = fmt.Sprintf("/photos/%s?v=%d", name, time.Now().Unix()) // cache-bust on replace
	} else {
		var form struct {
			Photo string `json:"rphoto"`
		}
		_ = datastar.ReadSignals(r, &form)
		photoPath = strings.TrimSpace(form.Photo)
	}

	if err := s.st.Q.SetPhoto(ctx, db.SetPhotoParams{PhotoPath: photoPath, ID: id}); err != nil {
		http.Error(w, "save failed", http.StatusInternalServerError)
		return
	}

	rec, err := s.st.Q.GetRecipe(ctx, id)
	if err != nil {
		http.Error(w, "recipe not found", http.StatusNotFound)
		return
	}
	sse := datastar.NewSSE(w, r)
	if html, err := renderString(ctx, view.Hero(recipeViewFromRecipe(rec))); err == nil {
		_ = sse.PatchElements(html)
	}
	_ = sse.MarshalAndPatchSignals(map[string]any{"photoEdit": false, "rphoto": ""})
	s.patchStaging(ctx, sse)
	if rows, err := s.st.Q.ListRecipes(ctx); err == nil {
		if rv, ok := findRecipe(rows, id); ok {
			if html, err := renderString(ctx, view.RecipeRow(rv)); err == nil {
				_ = sse.PatchElements(html)
			}
		}
	}
}

// recipeForm mirrors the detail sheet's Datastar signals.
type recipeForm struct {
	Name        string `json:"rname"`
	Minutes     string `json:"rmin"`
	Tag         string `json:"rtag"`
	Source      string `json:"rsource"`
	Method      string `json:"rmethod"`
	Ingredients string `json:"ringredients"`
}

// openRecipe patches the #sheet container with the recipe detail sheet.
func (s *Server) openRecipe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad recipe id", http.StatusBadRequest)
		return
	}
	rec, err := s.st.Q.GetRecipe(ctx, id)
	if err != nil {
		http.Error(w, "recipe not found", http.StatusNotFound)
		return
	}
	ings, _ := s.st.Q.ListIngredients(ctx, id)
	texts := make([]string, len(ings))
	for i, in := range ings {
		texts[i] = in.Text
	}
	sse := datastar.NewSSE(w, r)
	if html, err := renderString(ctx, view.Detail(recipeViewFromRecipe(rec), texts)); err == nil {
		_ = sse.PatchElements(html)
	}
}

// saveRecipe persists the edited fields (ingredients via the replace pattern in
// a transaction), then patches staging + the library row and closes the sheet.
func (s *Server) saveRecipe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad recipe id", http.StatusBadRequest)
		return
	}
	var form recipeForm
	if err := datastar.ReadSignals(r, &form); err != nil {
		http.Error(w, "bad signals", http.StatusBadRequest)
		return
	}
	minutes, _ := strconv.Atoi(strings.TrimSpace(form.Minutes))

	rec, err := s.st.Q.GetRecipe(ctx, id) // preserve existing photo_path
	if err != nil {
		http.Error(w, "recipe not found", http.StatusNotFound)
		return
	}

	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "save failed", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()
	q := s.st.Q.WithTx(tx)
	if err := q.UpdateRecipe(ctx, db.UpdateRecipeParams{
		Name: form.Name, Minutes: int64(minutes), Tag: form.Tag,
		SourceUrl: form.Source, Method: form.Method, PhotoPath: rec.PhotoPath, ID: id,
	}); err != nil {
		http.Error(w, "save failed", http.StatusInternalServerError)
		log.Printf("update recipe %d: %v", id, err)
		return
	}
	if err := q.DeleteIngredients(ctx, id); err != nil {
		http.Error(w, "save failed", http.StatusInternalServerError)
		return
	}
	for i, line := range splitLines(form.Ingredients) {
		if err := q.InsertIngredient(ctx, db.InsertIngredientParams{RecipeID: id, Position: int64(i), Text: line}); err != nil {
			http.Error(w, "save failed", http.StatusInternalServerError)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		http.Error(w, "save failed", http.StatusInternalServerError)
		return
	}

	sse := datastar.NewSSE(w, r)
	s.patchStaging(ctx, sse)
	if rows, err := s.st.Q.ListRecipes(ctx); err == nil {
		if rv, ok := findRecipe(rows, id); ok {
			if html, err := renderString(ctx, view.RecipeRow(rv)); err == nil {
				_ = sse.PatchElements(html)
			}
		}
	}
	_ = sse.PatchElements(`<div id="sheet"></div>`)
}

// createRecipe creates a recipe named after the current filter, re-renders the
// library, clears the filter, and opens the new recipe's sheet.
func (s *Server) createRecipe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var form struct {
		Filter string `json:"filter"`
	}
	_ = datastar.ReadSignals(r, &form)
	name := strings.TrimSpace(form.Filter)
	if name == "" {
		name = "New recipe"
	}
	rec, err := s.st.Q.CreateRecipe(ctx, db.CreateRecipeParams{Name: name, Minutes: 30, Tag: "new"})
	if err != nil {
		http.Error(w, "create failed", http.StatusInternalServerError)
		return
	}
	sse := datastar.NewSSE(w, r)
	if rows, err := s.st.Q.ListRecipes(ctx); err == nil {
		if html, err := renderString(ctx, view.Library(recipeViews(rows))); err == nil {
			_ = sse.PatchElements(html)
		}
	}
	_ = sse.MarshalAndPatchSignals(map[string]any{"filter": ""})
	if html, err := renderString(ctx, view.Detail(recipeViewFromRecipe(rec), nil)); err == nil {
		_ = sse.PatchElements(html)
	}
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
	_ = view.Page(recipeViews(recipeRows), stagedViews(stagedRows), view.Week(), s.auth != nil).Render(ctx, w)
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
		HasDetail:   r.HasDetail != 0,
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

func recipeViewFromRecipe(r db.Recipe) view.Recipe {
	return view.Recipe{
		ID:        int(r.ID),
		Name:      r.Name,
		Minutes:   int(r.Minutes),
		Tag:       r.Tag,
		PhotoPath: r.PhotoPath,
		SourceURL: r.SourceUrl,
		Method:    r.Method,
	}
}

func splitLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			out = append(out, ln)
		}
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
				HasDetail: sm.HasDetail != 0,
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
