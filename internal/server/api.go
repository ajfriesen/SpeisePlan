package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	db "speiseplan/internal/db/gen"
)

// Read-only JSON API for machine clients (the Home Assistant integration).
// Unauthenticated, like the rest of the app. The paths it hands back stay
// root-anchored on purpose: its callers reach the app directly rather than
// through a Home Assistant ingress prefix.

const (
	apiDefaultDays = 7
	apiMaxDays     = 14

	// maxPhotoBytes caps what we will pull from an external photo host.
	maxPhotoBytes = 5 << 20 // 5 MiB

	// Pixel sizes for the stand-in QR code. The default suits a phone camera
	// pointed at an e-paper panel; ?size= trims it for smaller screens.
	qrDefaultSize = 512
	qrMinSize     = 64
	qrMaxSize     = 2048
)

// photoClient fetches externally hosted recipe photos. Kept separate from
// http.DefaultClient so the timeout is explicit and local to this use.
var photoClient = &http.Client{Timeout: 10 * time.Second}

type apiMeal struct {
	ID       int64  `json:"id"`        // staged_meals.id
	RecipeID int64  `json:"recipe_id"` // recipes.id
	Name     string `json:"name"`
	Minutes  int64  `json:"minutes"`
	Tag      string `json:"tag"`
	Day      string `json:"day"` // "" when staged but unassigned
	URL      string `json:"url"` // recipes.source_url, "" when unknown

	// Image is the raw stored photo_path: either an app-relative path or an
	// external URL. Clients should fetch PhotoURL instead — one endpoint that
	// hides that distinction.
	Image         string `json:"image"`
	ImageExternal bool   `json:"image_external"`
	HasPhoto      bool   `json:"has_photo"`

	// PhotoURL is always set: with no photo it answers with a QR code linking
	// to the recipe, so a display never has to choose between two URLs. Check
	// HasPhoto to tell the two apart.
	PhotoURL string `json:"photo_url"`

	UpdatedAt string `json:"updated_at"` // RFC3339 UTC; drives client-side cache busting
}

type apiDay struct {
	Offset  int       `json:"offset"` // 0 = today
	Date    string    `json:"date"`   // YYYY-MM-DD
	Weekday string    `json:"weekday"`
	Meals   []apiMeal `json:"meals"`
}

type apiPlan struct {
	GeneratedAt string    `json:"generated_at"`
	Timezone    string    `json:"timezone"`
	Today       string    `json:"today"`
	Days        []apiDay  `json:"days"`       // always exactly len == requested days
	Unassigned  []apiMeal `json:"unassigned"` // staged with no day yet
	Meals       []apiMeal `json:"meals"`      // flat, ordered, assigned only
}

type apiInfo struct {
	App              string `json:"app"`
	Version          string `json:"version"`
	InstanceID       string `json:"instance_id"`
	Timezone         string `json:"timezone"`
	UTCOffsetSeconds int    `json:"utc_offset_seconds"`
	Today            string `json:"today"`
	Days             int    `json:"days"`
}

// apiInfoHandler reports identity and clock so clients never have to guess.
// The instance id is what the Home Assistant integration keys its device on.
func (s *Server) apiInfoHandler(w http.ResponseWriter, r *http.Request) {
	instanceID, err := s.st.InstanceID(r.Context())
	if err != nil {
		log.Printf("api info: instance id: %v", err)
		writeAPIErr(w, http.StatusInternalServerError, "could not read this instance's id")
		return
	}
	now := time.Now()
	_, offset := now.Zone()
	writeAPIJSON(w, http.StatusOK, apiInfo{
		App:              "speiseplan",
		Version:          s.version,
		InstanceID:       instanceID,
		Timezone:         localTimezone(),
		UTCOffsetSeconds: offset,
		Today:            now.Format(time.DateOnly),
		Days:             apiDefaultDays,
	})
}

// apiPlanHandler returns the whole planning window: one entry per day (even
// empty ones, so clients can index by offset), plus the unassigned staging
// area and a flat list of everything assigned.
func (s *Server) apiPlanHandler(w http.ResponseWriter, r *http.Request) {
	days := apiDefaultDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > apiMaxDays {
			writeAPIErr(w, http.StatusBadRequest, "days must be an integer between 1 and "+strconv.Itoa(apiMaxDays))
			return
		}
		days = n
	}

	// Compute the window in Go rather than with SQLite's date('now','localtime'),
	// so it always matches view.Week() and the handler stays testable.
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := today.Format(time.DateOnly)
	end := today.AddDate(0, 0, days-1).Format(time.DateOnly)

	rows, err := s.st.Q.ListPlan(r.Context(), db.ListPlanParams{Start: &start, End: &end})
	if err != nil {
		log.Printf("api: list plan: %v", err)
		writeAPIErr(w, http.StatusInternalServerError, "failed to read the plan")
		return
	}

	plan := apiPlan{
		GeneratedAt: now.Format(time.RFC3339),
		Timezone:    localTimezone(),
		Today:       start,
		Days:        make([]apiDay, days),
		Unassigned:  []apiMeal{},
		Meals:       []apiMeal{},
	}
	byDate := make(map[string]int, days)
	for i := range days {
		d := today.AddDate(0, 0, i)
		key := d.Format(time.DateOnly)
		plan.Days[i] = apiDay{Offset: i, Date: key, Weekday: d.Weekday().String(), Meals: []apiMeal{}}
		byDate[key] = i
	}

	for _, row := range rows {
		m := apiMealFromRow(row)
		if m.Day == "" {
			plan.Unassigned = append(plan.Unassigned, m)
			continue
		}
		plan.Meals = append(plan.Meals, m)
		if i, ok := byDate[m.Day]; ok {
			plan.Days[i].Meals = append(plan.Days[i].Meals, m)
		}
	}

	w.Header().Set("Cache-Control", "no-store")
	writeAPIJSON(w, http.StatusOK, plan)
}

// apiPhotoHandler serves a recipe photo from one URL, whether it lives on disk
// or on an external host. Doing the external fetch here keeps clients out of URL
// classification — a renderer can point at this and not care which kind it is.
func (s *Server) apiPhotoHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeAPIErr(w, http.StatusBadRequest, "bad recipe id")
		return
	}
	rec, err := s.st.Q.GetRecipe(r.Context(), id)
	if err != nil {
		writeAPIErr(w, http.StatusNotFound, "no such recipe")
		return
	}
	raw := strings.TrimSpace(rec.PhotoPath)
	if raw == "" {
		s.servePhotoQR(w, r, rec.ID)
		return
	}
	if isExternalPhoto(raw) {
		s.proxyExternalPhoto(w, r, raw)
		return
	}
	s.serveLocalPhoto(w, r, raw)
}

// servePhotoQR answers with a QR code linking to the recipe, so a display
// showing a meal with no photo shows something actionable: scan it and the
// recipe opens on your phone with the photo picker already unfolded.
//
// It lives behind the photo URL rather than an endpoint of its own so that a
// renderer needs no conditional — the URL always returns an image.
func (s *Server) servePhotoQR(w http.ResponseWriter, r *http.Request, recipeID int64) {
	if s.publicURL == "" {
		// Nothing useful to encode: a QR holding a relative path, or an address
		// only reachable from inside Docker, would just waste the scan.
		writeAPIErr(w, http.StatusNotFound, "recipe has no photo (set SPEISEPLAN_PUBLIC_URL to get a QR code instead)")
		return
	}

	size := qrDefaultSize
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < qrMinSize || n > qrMaxSize {
			writeAPIErr(w, http.StatusBadRequest, "size must be an integer between "+strconv.Itoa(qrMinSize)+" and "+strconv.Itoa(qrMaxSize))
			return
		}
		size = n
	}

	link := fmt.Sprintf("%s/?recipe=%d&photo=1", s.publicURL, recipeID)
	png, err := qrcode.Encode(link, qrcode.Medium, size)
	if err != nil {
		log.Printf("api: qr encode %q: %v", link, err)
		writeAPIErr(w, http.StatusInternalServerError, "could not render the QR code")
		return
	}

	w.Header().Set("Content-Type", "image/png")
	// Only changes when the address does, but keep it short so a corrected
	// SPEISEPLAN_PUBLIC_URL takes effect without hunting down caches.
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Header().Set("Content-Length", strconv.Itoa(len(png)))
	if _, err := w.Write(png); err != nil {
		log.Printf("api: write qr: %v", err)
	}
}

// serveLocalPhoto serves a photo stored under photoDir. photo_path is a URL
// path with an optional ?v= cache-buster; path.Base collapses any traversal.
func (s *Server) serveLocalPhoto(w http.ResponseWriter, r *http.Request, raw string) {
	rel, _, _ := strings.Cut(raw, "?")
	name := path.Base(path.Clean("/" + strings.TrimPrefix(rel, "/photos/")))
	if name == "." || name == "/" {
		writeAPIErr(w, http.StatusNotFound, "recipe has no photo")
		return
	}
	f, err := os.Open(filepath.Join(s.photoDir, name))
	if err != nil {
		writeAPIErr(w, http.StatusNotFound, "photo file missing")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeAPIErr(w, http.StatusNotFound, "photo file missing")
		return
	}

	// Always answer with an image/* type: Home Assistant rejects anything else
	// and turns it into a 500 in its image proxy.
	ct := imageContentType(name)
	if ct == "" {
		head := make([]byte, 512)
		n, _ := io.ReadFull(f, head)
		ct = http.DetectContentType(head[:n])
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			writeAPIErr(w, http.StatusInternalServerError, "photo read failed")
			return
		}
	}
	if !strings.HasPrefix(ct, "image/") {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	http.ServeContent(w, r, name, info.ModTime(), f)
}

// proxyExternalPhoto re-serves a photo hosted elsewhere, with a scheme
// allowlist, a timeout, an image/* check and a size cap.
func (s *Server) proxyExternalPhoto(w http.ResponseWriter, r *http.Request, raw string) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		writeAPIErr(w, http.StatusBadGateway, "unsupported photo url")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		writeAPIErr(w, http.StatusBadGateway, "unsupported photo url")
		return
	}
	resp, err := photoClient.Do(req)
	if err != nil {
		writeAPIErr(w, http.StatusBadGateway, "photo host unreachable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeAPIErr(w, http.StatusBadGateway, "photo host returned "+strconv.Itoa(resp.StatusCode))
		return
	}
	ct, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	ct = strings.TrimSpace(ct)
	if !strings.HasPrefix(ct, "image/") {
		writeAPIErr(w, http.StatusBadGateway, "photo host did not return an image")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if _, err := io.Copy(w, io.LimitReader(resp.Body, maxPhotoBytes)); err != nil {
		log.Printf("api: proxy photo: %v", err)
	}
}

// --- helpers ---

func apiMealFromRow(row db.ListPlanRow) apiMeal {
	m := apiMeal{
		ID:        row.ID,
		RecipeID:  row.RecipeID,
		Name:      row.Name,
		Minutes:   row.Minutes,
		Tag:       row.Tag,
		URL:       strings.TrimSpace(row.SourceUrl),
		Image:     strings.TrimSpace(row.PhotoPath),
		UpdatedAt: sqliteTime(row.UpdatedAt),
	}
	if row.Day != nil {
		m.Day = *row.Day
	}
	m.HasPhoto = m.Image != ""
	m.ImageExternal = m.HasPhoto && isExternalPhoto(m.Image)
	m.PhotoURL = "/api/v1/recipes/" + strconv.FormatInt(row.RecipeID, 10) + "/photo"
	return m
}

func isExternalPhoto(p string) bool {
	return strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://")
}

// imageContentType maps a filename extension to an image/* type, or "" when the
// extension is unknown or not an image.
func imageContentType(name string) string {
	ct, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))), ";")
	ct = strings.TrimSpace(ct)
	if strings.HasPrefix(ct, "image/") {
		return ct
	}
	// Go's built-in table is small; cover what the app actually writes.
	switch strings.ToLower(filepath.Ext(name)) {
	case ".webp":
		return "image/webp"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".avif":
		return "image/avif"
	}
	return ""
}

// sqliteTime turns SQLite's naive datetime('now') output ("2026-09-12 08:30:00",
// UTC, space separated) into RFC3339. A naive timestamp reaching a client is
// read as local time, so this conversion is not cosmetic.
func sqliteTime(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

// localTimezone reports the server's zone, preferring the TZ env var because
// time.Local.String() is "Local" when TZ is set to a bare name on some systems.
func localTimezone() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" {
		return tz
	}
	if name := time.Local.String(); name != "" && name != "Local" {
		return name
	}
	name, _ := time.Now().Zone()
	return name
}

func writeAPIJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIErr(w http.ResponseWriter, code int, msg string) {
	writeAPIJSON(w, code, map[string]string{"error": msg})
}
