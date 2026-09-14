package backup

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"speiseplan/internal/store"
)

// instance sets up a data dir the way main.go lays one out: speiseplan.db next
// to a photos/ dir.
type instance struct {
	st  *store.Store
	opt Options
}

func newInstance(t *testing.T) *instance {
	t.Helper()
	dir := t.TempDir()
	photoDir := filepath.Join(dir, "photos")
	if err := os.MkdirAll(photoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "speiseplan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &instance{st: st, opt: Options{DataDir: dir, PhotoDir: photoDir, Version: "test"}}
}

// seed gives the instance one recipe with an ingredient, a photo and a staged
// meal — one row in every table a restore moves.
func (in *instance) seed(t *testing.T, name, photo string) {
	t.Helper()
	in.exec(t, `INSERT INTO recipes (id, name, photo_path) VALUES (1, ?, ?)`, name, "/photos/"+photo)
	in.exec(t, `INSERT INTO ingredients (recipe_id, position, text) VALUES (1, 0, ?)`, name+" ingredient")
	in.exec(t, `INSERT INTO staged_meals (recipe_id, day) VALUES (1, '2026-09-14')`)
	if err := os.WriteFile(filepath.Join(in.opt.PhotoDir, photo), []byte(name+" bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (in *instance) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := in.st.DB.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func (in *instance) scalar(t *testing.T, query string) string {
	t.Helper()
	var v string
	if err := in.st.DB.QueryRow(query).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

func (in *instance) photos(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(in.opt.PhotoDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestRoundTrip(t *testing.T) {
	src := newInstance(t)
	src.seed(t, "Lasagne", "1.webp")
	srcID, err := src.st.InstanceID(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	archive, m, err := Create(context.Background(), src.st, src.opt)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if m.Recipes != 1 || m.Meals != 1 || m.Photos != 1 {
		t.Errorf("manifest counts = %d recipes, %d meals, %d photos; want 1 of each", m.Recipes, m.Meals, m.Photos)
	}
	if m.InstanceID != srcID {
		t.Errorf("manifest instance id = %q, want %q", m.InstanceID, srcID)
	}

	// Restore into a different instance holding different data: everything that
	// was there must be gone, and everything from the backup present.
	dst := newInstance(t)
	dst.seed(t, "Nachobowl", "9.webp")
	dstID, err := dst.st.InstanceID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if dstID == srcID {
		t.Fatal("two fresh instances minted the same id")
	}

	if _, err := Restore(context.Background(), dst.st, dst.opt, archive); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	if got := dst.scalar(t, `SELECT name FROM recipes`); got != "Lasagne" {
		t.Errorf("recipe after restore = %q, want Lasagne", got)
	}
	if got := dst.scalar(t, `SELECT text FROM ingredients`); got != "Lasagne ingredient" {
		t.Errorf("ingredient after restore = %q", got)
	}
	if got := dst.scalar(t, `SELECT count(*) FROM staged_meals`); got != "1" {
		t.Errorf("staged meals after restore = %s, want 1", got)
	}

	// The backup's identity travels with it, so Home Assistant keeps talking to
	// the same device after a restore onto a fresh install.
	gotID, err := dst.st.InstanceID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotID != srcID {
		t.Errorf("instance id after restore = %q, want the backup's %q", gotID, srcID)
	}

	// The old photo is gone and the backup's is in place, byte for byte.
	if got := dst.photos(t); len(got) != 1 || got[0] != "1.webp" {
		t.Fatalf("photos after restore = %v, want [1.webp]", got)
	}
	bytes, err := os.ReadFile(filepath.Join(dst.opt.PhotoDir, "1.webp"))
	if err != nil {
		t.Fatal(err)
	}
	if string(bytes) != "Lasagne bytes" {
		t.Errorf("photo contents = %q", bytes)
	}
}

// A backup taken while writes are in flight must still be complete: VACUUM INTO
// folds the write-ahead log in, which a plain file copy of speiseplan.db does
// not.
func TestCreateCapturesUncheckpointedWrites(t *testing.T) {
	src := newInstance(t)
	src.seed(t, "Lasagne", "1.webp")
	// Written after the seed and never checkpointed: in WAL mode this row lives
	// in speiseplan.db-wal, not in speiseplan.db.
	src.exec(t, `INSERT INTO recipes (id, name) VALUES (2, 'Sommerrollen')`)

	archive, _, err := Create(context.Background(), src.st, src.opt)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	dst := newInstance(t)
	if _, err := Restore(context.Background(), dst.st, dst.opt, archive); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := dst.scalar(t, `SELECT count(*) FROM recipes`); got != "2" {
		t.Errorf("recipes after restore = %s, want 2", got)
	}
}

func TestRestoreRejectsForeignArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "holiday-photos.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	e, err := zw.Create("beach.jpg")
	if err != nil {
		t.Fatal(err)
	}
	e.Write([]byte("not a meal plan"))
	zw.Close()
	f.Close()

	dst := newInstance(t)
	dst.seed(t, "Nachobowl", "9.webp")
	if _, err := Restore(context.Background(), dst.st, dst.opt, path); err == nil {
		t.Fatal("restored an archive that is not a SpeisePlan backup")
	}
	if got := dst.scalar(t, `SELECT name FROM recipes`); got != "Nachobowl" {
		t.Errorf("a rejected restore changed the data: recipe = %q", got)
	}
}

func TestRestoreRejectsNewerSchema(t *testing.T) {
	src := newInstance(t)
	src.seed(t, "Lasagne", "1.webp")
	archive, m, err := Create(context.Background(), src.st, src.opt)
	if err != nil {
		t.Fatal(err)
	}
	m.Schema += 100
	fromTheFuture := rewriteManifest(t, archive, m)

	dst := newInstance(t)
	dst.seed(t, "Nachobowl", "9.webp")
	_, err = Restore(context.Background(), dst.st, dst.opt, fromTheFuture)
	if err == nil {
		t.Fatal("restored a backup written by a newer SpeisePlan")
	}
	if got := dst.scalar(t, `SELECT name FROM recipes`); got != "Nachobowl" {
		t.Errorf("a rejected restore changed the data: recipe = %q", got)
	}
}

// A backup from SpeisePlan 1.x predates app_meta and still carries the accounts
// tables. Restoring one must migrate it on the way in rather than refuse it or
// trip over a table that no longer exists.
func TestRestoreFromPreV2Backup(t *testing.T) {
	old := writeV2Database(t)
	archive := packArchive(t, old, map[string][]byte{"7.webp": []byte("old photo")}, Manifest{
		App: appName, Format: formatVersion, Version: "1.4.0", Schema: 2,
		CreatedAt: "2026-09-14T17:25:00Z", Recipes: 1, Meals: 1, Photos: 1,
	})

	dst := newInstance(t)
	dst.seed(t, "Nachobowl", "9.webp")
	if _, err := Restore(context.Background(), dst.st, dst.opt, archive); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	if got := dst.scalar(t, `SELECT name FROM recipes`); got != "Kürbis mit Gnocci" {
		t.Errorf("recipe after restore = %q", got)
	}
	if got := dst.scalar(t, `SELECT count(*) FROM staged_meals`); got != "1" {
		t.Errorf("staged meals after restore = %s, want 1", got)
	}
	if got := dst.photos(t); len(got) != 1 || got[0] != "7.webp" {
		t.Errorf("photos after restore = %v, want [7.webp]", got)
	}

	// A 1.x backup has no instance id to carry, so the restored instance mints
	// one rather than coming up without an identity.
	id, err := dst.st.InstanceID(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Error("no instance id after restoring a backup that had none")
	}
}

// writeV2Database builds a database in the shape SpeisePlan 1.x left behind:
// schema version 2, with the accounts tables migration 4 later dropped.
func writeV2Database(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "speiseplan.db")
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	stmts := []string{
		`CREATE TABLE recipes (id INTEGER PRIMARY KEY, name TEXT NOT NULL, minutes INTEGER NOT NULL DEFAULT 0,
			tag TEXT NOT NULL DEFAULT '', photo_path TEXT NOT NULL DEFAULT '', source_url TEXT NOT NULL DEFAULT '',
			method TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT (datetime('now')),
			updated_at TEXT NOT NULL DEFAULT (datetime('now')))`,
		`CREATE TABLE ingredients (id INTEGER PRIMARY KEY, recipe_id INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
			position INTEGER NOT NULL DEFAULT 0, text TEXT NOT NULL)`,
		`CREATE TABLE staged_meals (id INTEGER PRIMARY KEY, recipe_id INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
			day TEXT, position INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL DEFAULT (datetime('now')))`,
		`CREATE TABLE users (id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL DEFAULT '',
			handle BLOB NOT NULL UNIQUE, created_at TEXT NOT NULL DEFAULT (datetime('now')))`,
		`CREATE TABLE sessions (token TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TEXT NOT NULL DEFAULT (datetime('now')), expires_at TEXT NOT NULL)`,
		`CREATE TABLE goose_db_version (id INTEGER PRIMARY KEY AUTOINCREMENT, version_id INTEGER NOT NULL,
			is_applied INTEGER NOT NULL, tstamp TIMESTAMP DEFAULT (datetime('now')))`,
		`INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, 1), (1, 1), (2, 1)`,
		`INSERT INTO recipes (id, name, photo_path) VALUES (7, 'Kürbis mit Gnocci', '/photos/7.webp')`,
		`INSERT INTO ingredients (recipe_id, position, text) VALUES (7, 0, 'Kürbis')`,
		`INSERT INTO staged_meals (recipe_id, day) VALUES (7, '2026-09-14')`,
		`INSERT INTO users (id, username, handle) VALUES (1, 'andrej', x'00')`,
	}
	for _, q := range stmts {
		if _, err := sqlDB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return path
}

// packArchive assembles a backup archive from parts, for shapes Create would
// never produce.
func packArchive(t *testing.T, dbPath string, photos map[string][]byte, m Manifest) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "backup.zip")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(writeEntry(zw, manifestName, zip.Deflate, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(m)
	}))
	must(writeEntry(zw, dbName, zip.Deflate, func(w io.Writer) error {
		return copyFile(w, dbPath)
	}))
	for name, bytes := range photos {
		must(writeEntry(zw, photoDirName+"/"+name, zip.Store, func(w io.Writer) error {
			_, err := w.Write(bytes)
			return err
		}))
	}
	must(zw.Close())
	return out
}

func TestInspect(t *testing.T) {
	src := newInstance(t)
	src.seed(t, "Lasagne", "1.webp")
	archive, _, err := Create(context.Background(), src.st, src.opt)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Inspect(archive)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if m.App != appName || m.Recipes != 1 {
		t.Errorf("Inspect = %+v", m)
	}
}

// Entry names in an uploaded zip are attacker-controlled: SpeisePlan has no
// login, so anything that can reach it can post one.
func TestPhotoEntryName(t *testing.T) {
	ok := []struct{ entry, want string }{
		{"photos/1.webp", "1.webp"},
		{"photos/12 copy.jpg", "12 copy.jpg"},
		{"photos/..hidden.webp", "..hidden.webp"},
	}
	for _, c := range ok {
		got, valid := photoEntryName(c.entry)
		if !valid || got != c.want {
			t.Errorf("photoEntryName(%q) = %q, %v; want %q, true", c.entry, got, valid, c.want)
		}
	}

	rejected := []string{
		"photos/../../etc/passwd",
		"photos/../speiseplan.db",
		`photos/..\..\evil`,
		"photos/nested/1.webp",
		"photos/",
		"photos",
		"/etc/passwd",
		"speiseplan.db",
		"../escape",
	}
	for _, entry := range rejected {
		if got, valid := photoEntryName(entry); valid {
			t.Errorf("photoEntryName(%q) = %q, true; want rejected", entry, got)
		}
	}
}

// rewriteManifest copies an archive with a different manifest, standing in for
// a backup written by another version of SpeisePlan.
func rewriteManifest(t *testing.T, archive string, m Manifest) string {
	t.Helper()
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	out := filepath.Join(t.TempDir(), "rewritten.zip")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	if err := writeEntry(zw, manifestName, zip.Deflate, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(m)
	}); err != nil {
		t.Fatal(err)
	}
	for _, e := range zr.File {
		if e.Name == manifestName {
			continue
		}
		rc, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		err = writeEntry(zw, e.Name, zip.Deflate, func(w io.Writer) error {
			_, err := io.Copy(w, rc)
			return err
		})
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out
}
