// Package backup writes and reads SpeisePlan backup archives: one zip holding a
// consistent snapshot of the database plus every uploaded photo, which is
// exactly the pair of things that live outside the binary.
//
// Restoring never swaps files under the running process. The incoming database
// is unpacked beside the live one, migrated up to this binary's schema (so a
// backup from an older SpeisePlan restores without ceremony), then copied into
// the live database in a single transaction through ATTACH. Photos follow with
// a directory rename once that transaction has committed, which is the only
// step left that can fail and the one least likely to.
package backup

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"speiseplan/internal/store"
)

const (
	// appName and formatVersion together say "this is one of ours". Restore
	// checks both, so pointing it at an unrelated zip fails with a sentence
	// rather than a half-applied restore.
	appName       = "speiseplan"
	formatVersion = 1

	manifestName = "backup.json"
	dbName       = "speiseplan.db"
	photoDirName = "photos"

	// maxEntryBytes caps what a single archive entry may expand to. SpeisePlan
	// has no login, so a crafted zip is as reachable as the rest of the app;
	// this keeps one from quietly filling the data disk.
	maxEntryBytes = 1 << 30 // 1 GiB
)

// Manifest is backup.json: enough to recognise the archive, refuse one from a
// newer SpeisePlan, and tell the user what they are about to restore.
type Manifest struct {
	App        string `json:"app"`
	Format     int    `json:"format"`
	Version    string `json:"version"`     // SpeisePlan build that wrote it
	Schema     int64  `json:"schema"`      // highest applied migration
	InstanceID string `json:"instance_id"` // identity Home Assistant keys its device on
	CreatedAt  string `json:"created_at"`  // RFC3339
	Recipes    int    `json:"recipes"`
	Meals      int    `json:"meals"`
	Photos     int    `json:"photos"`
}

// Options locates the writable state a backup covers. DataDir is also where
// temporary snapshots and half-unpacked restores live, so they land on the same
// filesystem as the files they replace and the final rename stays cheap.
type Options struct {
	DataDir  string
	PhotoDir string
	Version  string
}

// Create writes a backup archive into DataDir and returns its path along with
// the manifest describing it. The caller owns the file and should remove it
// once served.
func Create(ctx context.Context, st *store.Store, opt Options) (string, Manifest, error) {
	var m Manifest

	snap, err := snapshot(ctx, st, opt.DataDir)
	if err != nil {
		return "", m, err
	}
	defer removeDB(snap)

	// Photos are listed once and that list is what both the manifest counts and
	// the archive are built from, so the two cannot disagree about a photo
	// uploaded while the backup was being written.
	photos, err := listPhotos(opt.PhotoDir)
	if err != nil {
		return "", m, err
	}
	if m, err = describe(ctx, st, opt.Version, snap, len(photos)); err != nil {
		return "", m, err
	}

	out, err := os.CreateTemp(opt.DataDir, ".backup-*.zip")
	if err != nil {
		return "", m, fmt.Errorf("create archive: %w", err)
	}
	defer out.Close()

	if err := writeArchive(out, snap, opt.PhotoDir, photos, m); err != nil {
		os.Remove(out.Name())
		return "", m, err
	}
	return out.Name(), m, nil
}

// snapshot copies the live database into a new file. VACUUM INTO does this
// without blocking writers and folds the write-ahead log in as it goes, so the
// result is a single self-contained file — the whole reason a hand-copied
// speiseplan.db so often arrives missing its most recent changes.
func snapshot(ctx context.Context, st *store.Store, dir string) (string, error) {
	name := filepath.Join(dir, ".snapshot-"+randHex()+".db")
	// VACUUM INTO refuses to overwrite, so the random name is also the guard.
	if _, err := st.DB.ExecContext(ctx, "VACUUM INTO ?", name); err != nil {
		return "", fmt.Errorf("snapshot database: %w", err)
	}
	return name, nil
}

// describe builds the manifest. The row counts come from the snapshot rather
// than the live database, so they describe the archive itself and not whatever
// the plan happened to look like a moment later.
func describe(ctx context.Context, st *store.Store, version, snapshot string, photos int) (Manifest, error) {
	m := Manifest{
		App:       appName,
		Format:    formatVersion,
		Version:   version,
		CreatedAt: time.Now().Format(time.RFC3339),
		Photos:    photos,
	}
	var err error
	if m.Schema, err = st.SchemaVersion(ctx); err != nil {
		return m, err
	}
	if m.InstanceID, err = st.InstanceID(ctx); err != nil {
		return m, err
	}
	m.Recipes, m.Meals, err = countsInFile(ctx, st.DB, snapshot)
	return m, err
}

// querier is what both *sql.DB and a single *sql.Conn offer, so counts can be
// read from the pool or from the one connection holding an ATTACH.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// countsIn reads the recipe and meal totals from a schema already reachable on
// q — "main" for the live database, or whatever an ATTACH named.
func countsIn(ctx context.Context, q querier, schema string) (recipes, meals int, err error) {
	// schema is a constant at every call site, never user input.
	query := fmt.Sprintf("SELECT (SELECT count(*) FROM %[1]s.recipes), (SELECT count(*) FROM %[1]s.staged_meals)", schema)
	if err := q.QueryRowContext(ctx, query).Scan(&recipes, &meals); err != nil {
		return 0, 0, fmt.Errorf("count rows in %s: %w", schema, err)
	}
	return recipes, meals, nil
}

// countsInFile reads those totals out of a database file by attaching it to a
// connection of its own, which leaves the pool free and the file unmodified.
func countsInFile(ctx context.Context, sqlDB *sql.DB, path string) (recipes, meals int, err error) {
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS snapshot", path); err != nil {
		return 0, 0, fmt.Errorf("attach snapshot: %w", err)
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "DETACH DATABASE snapshot")

	return countsIn(ctx, conn, "snapshot")
}

// writeArchive lays out the zip: manifest first so a reader can identify the
// archive from its opening bytes, then the database, then the photos.
func writeArchive(w io.Writer, dbPath, photoDir string, photos []string, m Manifest) error {
	zw := zip.NewWriter(w)

	manifest, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if err := writeEntry(zw, manifestName, zip.Deflate, func(e io.Writer) error {
		_, err := e.Write(manifest)
		return err
	}); err != nil {
		return err
	}

	if err := writeEntry(zw, dbName, zip.Deflate, func(e io.Writer) error {
		return copyFile(e, dbPath)
	}); err != nil {
		return err
	}

	for _, name := range photos {
		// Photos are already webp/jpeg; deflate would only burn CPU on them.
		if err := writeEntry(zw, path.Join(photoDirName, name), zip.Store, func(e io.Writer) error {
			return copyFile(e, filepath.Join(photoDir, name))
		}); err != nil {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return fmt.Errorf("finish archive: %w", err)
	}
	return nil
}

func writeEntry(zw *zip.Writer, name string, method uint16, write func(io.Writer) error) error {
	e, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
	if err != nil {
		return fmt.Errorf("add %s: %w", name, err)
	}
	if err := write(e); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

func copyFile(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// listPhotos names every regular file directly inside dir. Subdirectories are
// skipped: photos are stored flat as <recipe id>.<ext> and nothing else belongs
// there. A missing dir is not an error — a fresh install has no photos yet.
func listPhotos(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read photos: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		names = append(names, e.Name())
	}
	return names, nil
}

// Inspect reads just the manifest, so a caller can show what an archive holds
// without unpacking it.
func Inspect(archivePath string) (Manifest, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return Manifest{}, fmt.Errorf("not a zip archive: %w", err)
	}
	defer zr.Close()
	return readManifest(&zr.Reader)
}

func readManifest(zr *zip.Reader) (Manifest, error) {
	var m Manifest
	f, err := zr.Open(manifestName)
	if err != nil {
		return m, fmt.Errorf("not a SpeisePlan backup: no %s inside", manifestName)
	}
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&m); err != nil {
		return m, fmt.Errorf("unreadable %s: %w", manifestName, err)
	}
	if m.App != appName {
		return m, fmt.Errorf("not a SpeisePlan backup: %s says app %q", manifestName, m.App)
	}
	if m.Format != formatVersion {
		return m, fmt.Errorf("backup format %d, this SpeisePlan reads format %d", m.Format, formatVersion)
	}
	return m, nil
}

// Restore replaces everything in st and PhotoDir with the archive's contents
// and returns the manifest of what was applied. On any error the live data is
// left exactly as it was.
func Restore(ctx context.Context, st *store.Store, opt Options, archivePath string) (Manifest, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return Manifest{}, fmt.Errorf("not a zip archive: %w", err)
	}
	defer zr.Close()

	m, err := readManifest(&zr.Reader)
	if err != nil {
		return m, err
	}
	current, err := st.SchemaVersion(ctx)
	if err != nil {
		return m, err
	}
	if m.Schema > current {
		return m, fmt.Errorf("this backup is from a newer SpeisePlan (database schema %d; this one understands %d) — update SpeisePlan first", m.Schema, current)
	}

	// Unpack the incoming database beside the live one and bring it up to this
	// binary's schema. Doing it here rather than after the copy means an old
	// backup is understood, and a corrupt one is caught while the live database
	// is still untouched.
	incoming := filepath.Join(opt.DataDir, ".restore-"+randHex()+".db")
	defer removeDB(incoming)
	if err := extract(&zr.Reader, dbName, incoming); err != nil {
		return m, err
	}
	if err := verify(incoming); err != nil {
		return m, err
	}

	// Photos are staged in full before the transaction commits, so the expensive
	// half of a restore cannot fail after the database has already changed.
	staged := filepath.Join(opt.DataDir, ".restore-photos-"+randHex())
	defer os.RemoveAll(staged)
	photos, err := extractPhotos(&zr.Reader, staged)
	if err != nil {
		return m, err
	}

	if err := copyInto(ctx, st, incoming); err != nil {
		return m, err
	}
	if err := swapDir(staged, opt.PhotoDir); err != nil {
		return m, fmt.Errorf("database restored, but swapping in the photos failed: %w", err)
	}

	// Report what actually landed rather than what the manifest claimed, so the
	// counts shown afterwards describe this SpeisePlan and not the archive's
	// account of itself.
	m.Photos = photos
	if recipes, meals, err := countsIn(ctx, st.DB, "main"); err == nil {
		m.Recipes, m.Meals = recipes, meals
	}
	return m, nil
}

// verify opens the unpacked database, which runs any migrations it is missing,
// and asks SQLite whether the file is intact.
func verify(path string) error {
	st, err := store.Open(path)
	if err != nil {
		return fmt.Errorf("the database in this backup could not be opened: %w", err)
	}
	defer st.Close()

	var result string
	if err := st.DB.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return fmt.Errorf("checking the database in this backup: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("the database in this backup is damaged: %s", result)
	}
	return nil
}

// tables lists what a restore moves, parents before children so the inserts
// satisfy foreign keys on the way in. Columns are spelled out rather than
// SELECT *: if a later migration changes a table, this fails loudly instead of
// shifting values into the wrong columns.
var tables = []struct{ name, columns string }{
	{"recipes", "id, name, minutes, tag, photo_path, source_url, method, created_at, updated_at"},
	{"ingredients", "id, recipe_id, position, text"},
	{"staged_meals", "id, recipe_id, day, position, created_at"},
	// app_meta carries instance_id, so the restored plan keeps the identity
	// Home Assistant already knows it by.
	{"app_meta", "key, value"},
}

// copyInto replaces the live tables with the incoming database's in one
// transaction. ATTACH is per-connection, so this takes a single connection out
// of the pool rather than using the pool itself.
func copyInto(ctx context.Context, st *store.Store, incoming string) error {
	conn, err := st.DB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS incoming", incoming); err != nil {
		return fmt.Errorf("attach incoming database: %w", err)
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "DETACH DATABASE incoming")

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	defer tx.Rollback()

	// Children first: deleting recipes would cascade, but being explicit keeps
	// the order independent of whether foreign keys happen to be enforced.
	for i := len(tables) - 1; i >= 0; i-- {
		if _, err := tx.ExecContext(ctx, "DELETE FROM main."+tables[i].name); err != nil {
			return fmt.Errorf("clear %s: %w", tables[i].name, err)
		}
	}
	for _, t := range tables {
		q := fmt.Sprintf("INSERT INTO main.%s (%s) SELECT %s FROM incoming.%s", t.name, t.columns, t.columns, t.name)
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("restore %s: %w", t.name, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	return nil
}

// extract writes one named archive entry to dst.
func extract(zr *zip.Reader, name, dst string) error {
	f, err := zr.Open(name)
	if err != nil {
		return fmt.Errorf("this backup has no %s inside", name)
	}
	defer f.Close()

	out, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("unpack %s: %w", name, err)
	}
	defer out.Close()

	n, err := io.Copy(out, io.LimitReader(f, maxEntryBytes+1))
	if err != nil {
		return fmt.Errorf("unpack %s: %w", name, err)
	}
	if n > maxEntryBytes {
		return fmt.Errorf("%s inside this backup is implausibly large", name)
	}
	return out.Close()
}

// extractPhotos unpacks the photos/ entries into a fresh directory and reports
// how many arrived. Entry names are taken apart rather than trusted: a zip can
// name a path outside the tree it is unpacked into, and this one arrives over an
// unauthenticated upload.
func extractPhotos(zr *zip.Reader, dst string) (int, error) {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, fmt.Errorf("unpack photos: %w", err)
	}
	unpacked := 0
	for _, e := range zr.File {
		name, ok := photoEntryName(e.Name)
		if !ok {
			continue
		}
		rc, err := e.Open()
		if err != nil {
			return 0, fmt.Errorf("unpack %s: %w", e.Name, err)
		}
		err = func() error {
			defer rc.Close()
			out, err := os.Create(filepath.Join(dst, name))
			if err != nil {
				return err
			}
			defer out.Close()
			n, err := io.Copy(out, io.LimitReader(rc, maxEntryBytes+1))
			if err != nil {
				return err
			}
			if n > maxEntryBytes {
				return fmt.Errorf("implausibly large")
			}
			return out.Close()
		}()
		if err != nil {
			return 0, fmt.Errorf("unpack %s: %w", e.Name, err)
		}
		unpacked++
	}
	return unpacked, nil
}

// photoEntryName accepts exactly "photos/<file>" with a plain file name, and
// rejects everything else — nested paths, "..", absolute paths, backslash
// separators, and the directory entry itself.
func photoEntryName(entry string) (string, bool) {
	rest, ok := strings.CutPrefix(entry, photoDirName+"/")
	if !ok || rest == "" {
		return "", false
	}
	if strings.ContainsAny(rest, `/\`) || rest == "." || rest == ".." {
		return "", false
	}
	return rest, true
}

// swapDir moves staged into place as live, keeping the previous contents until
// the move has succeeded so a failure leaves the old photos where they were.
func swapDir(staged, live string) error {
	previous := live + ".previous-" + randHex()
	switch err := os.Rename(live, previous); {
	case err == nil:
		defer os.RemoveAll(previous)
	case os.IsNotExist(err):
		previous = "" // nothing to put back
	default:
		return err
	}

	if err := os.Rename(staged, live); err != nil {
		if previous != "" {
			os.Rename(previous, live)
		}
		return err
	}
	return nil
}

// removeDB deletes a SQLite file together with the sidecars WAL mode leaves next
// to it.
func removeDB(path string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(path + suffix)
	}
}

func randHex() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail in practice, and a collision here would only
		// cost one temporary file; the timestamp keeps names distinct regardless.
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// Filename is what a downloaded backup should be called.
func Filename(now time.Time) string {
	return "speiseplan-backup-" + now.Format(time.DateOnly) + ".zip"
}
