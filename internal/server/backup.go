package server

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"speiseplan/internal/backup"
	"speiseplan/internal/view"
)

// Backup download and restore, driven by the two controls on /settings.
//
// Like everything else here they are unauthenticated: anyone who can reach
// SpeisePlan can already read and rewrite the whole plan, so behind Home
// Assistant ingress this is Home Assistant's call, and on a published port it
// belongs to whatever is in front. What restore adds is reach — one upload
// replaces the lot — so the form asks for the word RESTORE to be typed out.

const (
	// maxUploadBytes bounds a restore upload. A household's photo library is a
	// few hundred megabytes at the outside.
	maxUploadBytes = 1 << 30 // 1 GiB

	// confirmWord must be typed into the restore form. Restore is the one
	// action in SpeisePlan that cannot be undone by tapping again.
	confirmWord = "RESTORE"
)

func (s *Server) backupOptions() backup.Options {
	return backup.Options{DataDir: s.dataDir, PhotoDir: s.photoDir, Version: s.version}
}

// downloadBackup builds the archive on disk first and only then starts the
// response, so a failure mid-way is a 500 the browser can show rather than a
// truncated download that looks like a backup.
func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	path, m, err := backup.Create(r.Context(), s.st, s.backupOptions())
	if err != nil {
		log.Printf("backup: %v", err)
		http.Error(w, "backup failed", http.StatusInternalServerError)
		return
	}
	defer os.Remove(path)

	f, err := os.Open(path)
	if err != nil {
		log.Printf("backup: open archive: %v", err)
		http.Error(w, "backup failed", http.StatusInternalServerError)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		log.Printf("backup: stat archive: %v", err)
		http.Error(w, "backup failed", http.StatusInternalServerError)
		return
	}

	log.Printf("backup: %d recipes, %d meals, %d photos (%d bytes)", m.Recipes, m.Meals, m.Photos, info.Size())
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", backup.Filename(time.Now())))
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// restoreBackup replaces everything with an uploaded archive and renders the
// outcome. It answers with a page rather than a redirect because a Location
// header would have to be rewritten to survive a Home Assistant ingress prefix,
// while the page's relative links resolve against <base href> on their own.
func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		s.renderRestore(w, r, view.RestoreOutcome{
			Message: "That upload could not be read — it may be larger than 1 GiB, or the connection dropped part way.",
		})
		return
	}
	defer r.MultipartForm.RemoveAll()

	if strings.TrimSpace(r.FormValue("confirm")) != confirmWord {
		s.renderRestore(w, r, view.RestoreOutcome{
			Message: "Nothing was changed: type " + confirmWord + " into the confirmation box to go ahead.",
		})
		return
	}

	file, _, err := r.FormFile("archive")
	if err != nil {
		s.renderRestore(w, r, view.RestoreOutcome{Message: "Nothing was changed: no backup file was chosen."})
		return
	}
	defer file.Close()

	// zip needs to seek, and the archive has to outlive the request body, so it
	// lands in the data dir next to what it is about to replace.
	tmp, err := os.CreateTemp(s.dataDir, ".upload-*.zip")
	if err != nil {
		log.Printf("restore: create temp: %v", err)
		s.renderRestore(w, r, view.RestoreOutcome{Message: "Nothing was changed: the upload could not be saved."})
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	if _, err := io.Copy(tmp, file); err != nil {
		log.Printf("restore: save upload: %v", err)
		s.renderRestore(w, r, view.RestoreOutcome{Message: "Nothing was changed: the upload did not arrive in one piece."})
		return
	}
	if err := tmp.Close(); err != nil {
		log.Printf("restore: save upload: %v", err)
		s.renderRestore(w, r, view.RestoreOutcome{Message: "Nothing was changed: the upload could not be saved."})
		return
	}

	// One restore at a time. Two overlapping ones would each stage a photo
	// directory and race to rename it into place, and the loser's database
	// transaction would land against the winner's photos.
	s.restoring.Lock()
	m, err := backup.Restore(r.Context(), s.st, s.backupOptions(), tmp.Name())
	s.restoring.Unlock()
	if err != nil {
		log.Printf("restore: %v", err)
		s.renderRestore(w, r, view.RestoreOutcome{Message: capitalise(err.Error()) + "."})
		return
	}

	log.Printf("restore: applied backup from %s (%d recipes, %d meals, %d photos)", m.CreatedAt, m.Recipes, m.Meals, m.Photos)
	s.renderRestore(w, r, view.RestoreOutcome{
		OK:      true,
		Message: "Restored. SpeisePlan now holds exactly what this backup held.",
		Details: []string{
			plural(m.Recipes, "recipe", "recipes"),
			plural(m.Meals, "planned meal", "planned meals"),
			plural(m.Photos, "photo", "photos"),
			"backed up " + humanDate(m.CreatedAt) + " from SpeisePlan " + m.Version,
		},
	})
}

func (s *Server) renderRestore(w http.ResponseWriter, r *http.Request, out view.RestoreOutcome) {
	status := http.StatusOK
	if !out.OK {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = view.RestoreResult(out).Render(r.Context(), w)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// humanDate turns the manifest's RFC3339 timestamp into a plain date, falling
// back to the raw string if it is not what we expect.
func humanDate(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return ts
	}
	return t.Local().Format("2 January 2006")
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
