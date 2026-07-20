// Command import performs a one-time migration of a Mealie recipe export
// (unpacked to <dir>/<slug>/<slug>.json, with optional <slug>/images/) into
// SpeisePlan's SQLite. Dedupes by recipe name; pass -wipe to start from a clean slate.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	db "speiseplan/internal/db/gen"
	"speiseplan/internal/mealie"
	"speiseplan/internal/store"
)

func main() {
	dir := flag.String("dir", "recipes", "unpacked Mealie export dir (<slug>/<slug>.json)")
	wipe := flag.Bool("wipe", false, "delete all existing recipes before importing")
	flag.Parse()

	dataDir := env("SPEISEPLAN_DATA", "data")
	photoDir := filepath.Join(dataDir, "photos")
	if err := os.MkdirAll(photoDir, 0o755); err != nil {
		log.Fatalf("create photo dir: %v", err)
	}

	st, err := store.Open(filepath.Join(dataDir, "speiseplan.db"))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()
	ctx := context.Background()

	if *wipe {
		if _, err := st.DB.ExecContext(ctx, "DELETE FROM recipes"); err != nil {
			log.Fatalf("wipe: %v", err)
		}
	}

	// Existing names → skip-existing dedupe (SpeisePlan has no external-id column).
	existing := map[string]bool{}
	rows, err := st.Q.ListRecipes(ctx)
	if err != nil {
		log.Fatalf("list recipes: %v", err)
	}
	for _, r := range rows {
		existing[strings.ToLower(r.Name)] = true
	}

	files, _ := filepath.Glob(filepath.Join(*dir, "*", "*.json"))
	if len(files) == 0 {
		log.Fatalf("no recipe JSON found under %s/*/*.json", *dir)
	}

	var imported, skipped, photos, failed int
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			log.Printf("read %s: %v", f, err)
			failed++
			continue
		}
		var mr mealie.Recipe
		if err := json.Unmarshal(data, &mr); err != nil {
			log.Printf("parse %s: %v", f, err)
			failed++
			continue
		}
		name := strings.TrimSpace(mr.Name)
		if name == "" {
			failed++
			continue
		}
		if existing[strings.ToLower(name)] {
			skipped++
			continue
		}

		rec, err := st.Q.CreateRecipe(ctx, db.CreateRecipeParams{
			Name: name, Minutes: mr.Minutes(), Tag: mr.Tag(),
		})
		if err != nil {
			log.Printf("create %q: %v", name, err)
			failed++
			continue
		}
		existing[strings.ToLower(name)] = true

		// Copy the recipe photo, if present, into the writable photo dir.
		photoPath := ""
		src := filepath.Join(filepath.Dir(f), "images", "original.webp")
		if _, err := os.Stat(src); err == nil {
			dst := filepath.Join(photoDir, fmt.Sprintf("%d.webp", rec.ID))
			if err := copyFile(src, dst); err == nil {
				photoPath = fmt.Sprintf("/photos/%d.webp", rec.ID)
				photos++
			} else {
				log.Printf("copy image for %q: %v", name, err)
			}
		}

		if err := st.Q.UpdateRecipe(ctx, db.UpdateRecipeParams{
			Name:      name,
			Minutes:   mr.Minutes(),
			Tag:       mr.Tag(),
			SourceUrl: strings.TrimSpace(mr.OrgURL),
			Method:    mr.Method(),
			PhotoPath: photoPath,
			ID:        rec.ID,
		}); err != nil {
			log.Printf("update %q: %v", name, err)
			failed++
			continue
		}

		for i, line := range mr.IngredientLines() {
			if err := st.Q.InsertIngredient(ctx, db.InsertIngredientParams{
				RecipeID: rec.ID, Position: int64(i), Text: line,
			}); err != nil {
				log.Printf("ingredient for %q: %v", name, err)
				break
			}
		}
		imported++
	}

	log.Printf("import complete: %d imported, %d skipped (duplicate), %d photos, %d failed",
		imported, skipped, photos, failed)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
