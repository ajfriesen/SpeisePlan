// Command seed wipes the recipes table and inserts a small sample library so the
// app's populated and empty states are both visible during development.
package main

import (
	"context"
	"log"
	"os"
	"path/filepath"

	db "speiseplan/internal/db/gen"
	"speiseplan/internal/store"
)

type seedRecipe struct {
	Name        string
	Minutes     int64
	Tag         string
	Source      string
	Method      string
	Ingredients []string
}

// Mirrors the mockup's SEED: a few fully-populated recipes, most left bare so
// empty states (no source, no ingredients, no method) render.
var seed = []seedRecipe{
	{
		Name: "Shakshuka", Minutes: 25, Tag: "veg",
		Source: "https://cooking.example.com/shakshuka",
		Ingredients: []string{
			"2 tbsp olive oil", "1 onion, sliced", "1 red pepper", "2 garlic cloves",
			"400g chopped tomatoes", "1 tsp cumin", "4 eggs", "Feta + parsley to finish",
		},
		Method: "Soften onion & pepper in oil, 8 min.\nAdd garlic + cumin, stir 1 min.\n" +
			"Pour in tomatoes, simmer 10 min till thick.\nMake wells, crack in eggs, cover, cook 5–6 min.\n" +
			"Scatter feta and parsley.",
	},
	{
		Name: "Miso Ramen", Minutes: 30, Tag: "soup",
		Source: "https://cooking.example.com/miso-ramen",
		Ingredients: []string{
			"3 tbsp white miso", "1L chicken stock", "2 nests ramen noodles",
			"2 soft-boiled eggs", "Corn, spring onion, nori",
		},
		Method: "Whisk miso into hot stock, don't boil.\nCook noodles separately.\n" +
			"Assemble bowls, top with egg, corn, nori.",
	},
	{
		Name: "Carbonara", Minutes: 20, Tag: "fast",
		Ingredients: []string{
			"200g spaghetti", "100g guanciale", "2 eggs + 1 yolk", "50g pecorino", "Lots of black pepper",
		},
	},
	{Name: "Chicken Katsu Curry", Minutes: 45, Tag: "prep"},
	{Name: "Beef Chili", Minutes: 60, Tag: "one-pot"},
	{Name: "Margherita Pizza", Minutes: 40, Tag: "bake"},
	{Name: "Pad Thai", Minutes: 25, Tag: "wok"},
	{Name: "Roast Chicken", Minutes: 90, Tag: "sunday"},
	{Name: "Lentil Dahl", Minutes: 35, Tag: "veg"},
	{Name: "Fish Tacos", Minutes: 30, Tag: "fast"},
	{Name: "Greek Salad", Minutes: 15, Tag: "veg"},
	{Name: "Bibimbap", Minutes: 40, Tag: "bowl"},
	{Name: "Butter Chicken", Minutes: 50, Tag: "prep"},
	{Name: "Pesto Gnocchi", Minutes: 18, Tag: "fast"},
	{Name: "Shepherd's Pie", Minutes: 70, Tag: "bake"},
	{Name: "Tom Yum Soup", Minutes: 35, Tag: "soup"},
}

func main() {
	dataDir := os.Getenv("SPEISEPLAN_DATA")
	if dataDir == "" {
		dataDir = "data"
	}
	st, err := store.Open(filepath.Join(dataDir, "speiseplan.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	ctx := context.Background()

	// Fresh start: cascades to ingredients and staged_meals.
	if _, err := st.DB.ExecContext(ctx, "DELETE FROM recipes"); err != nil {
		log.Fatalf("clear recipes: %v", err)
	}

	for _, sr := range seed {
		r, err := st.Q.CreateRecipe(ctx, db.CreateRecipeParams{
			Name:    sr.Name,
			Minutes: sr.Minutes,
			Tag:     sr.Tag,
		})
		if err != nil {
			log.Fatalf("create %q: %v", sr.Name, err)
		}

		if sr.Source != "" || sr.Method != "" {
			if err := st.Q.UpdateRecipe(ctx, db.UpdateRecipeParams{
				Name:      r.Name,
				Minutes:   r.Minutes,
				Tag:       r.Tag,
				SourceUrl: sr.Source,
				Method:    sr.Method,
				PhotoPath: "",
				ID:        r.ID,
			}); err != nil {
				log.Fatalf("update %q: %v", sr.Name, err)
			}
		}

		for i, ing := range sr.Ingredients {
			if err := st.Q.InsertIngredient(ctx, db.InsertIngredientParams{
				RecipeID: r.ID,
				Position: int64(i),
				Text:     ing,
			}); err != nil {
				log.Fatalf("ingredient for %q: %v", sr.Name, err)
			}
		}
	}

	log.Printf("seeded %d recipes into %s", len(seed), filepath.Join(dataDir, "speiseplan.db"))
}
