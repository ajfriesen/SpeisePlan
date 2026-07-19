package mealie

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestParseMinutes(t *testing.T) {
	cases := map[string]int64{
		"":                    0,
		"15 Minuten":          15,
		"25 Min.":             25,
		"1 Stunde 20 Minuten": 80,
		"2 Stunden":           120,
		"PT30M":               30,
		"PT1H30M":             90,
		"45 minutes":          45,
		"1 hour":              60,
		"30":                  30,
		"nach Belieben":       0,
	}
	for in, want := range cases {
		if got := parseMinutes(in); got != want {
			t.Errorf("parseMinutes(%q) = %d, want %d", in, got, want)
		}
	}
}

// The real export's Khachapuri recipe: unstructured ingredient (note is clean,
// display is "1 250 g Mehl"), a single instruction block, no time/category.
const sampleJSON = `{
  "name": "Adjaruli Khachapuri",
  "slug": "adjaruli-khachapuri",
  "description": "",
  "org_url": "https://www.youtube.com/watch?v=YE6tFWOHbV0",
  "total_time": null,
  "recipe_category": [],
  "tags": [],
  "recipe_ingredient": [
    {"quantity":1.0,"unit":null,"food":null,"note":"250 g Mehl","display":"1 250 g Mehl","title":null,"original_text":null}
  ],
  "recipe_instructions": [
    {"title":"","text":"Mix the dough. Bake the boats for 16-18 min at 180°C."}
  ]
}`

func TestMappingUnstructured(t *testing.T) {
	var r Recipe
	if err := json.Unmarshal([]byte(sampleJSON), &r); err != nil {
		t.Fatal(err)
	}
	if got := r.Minutes(); got != 0 {
		t.Errorf("Minutes = %d, want 0", got)
	}
	if got := r.Tag(); got != "" {
		t.Errorf("Tag = %q, want empty", got)
	}
	wantIngs := []string{"250 g Mehl"} // note, not "1 250 g Mehl"
	if got := r.IngredientLines(); !reflect.DeepEqual(got, wantIngs) {
		t.Errorf("IngredientLines = %#v, want %#v", got, wantIngs)
	}
	if got := r.Method(); got != "Mix the dough. Bake the boats for 16-18 min at 180°C." {
		t.Errorf("Method = %q", got)
	}
}

func TestMappingStructuredAndSections(t *testing.T) {
	r := Recipe{
		RecipeCategory: []Named{{Name: "Gemüse"}},
		RecipeIngredient: []Ingredient{
			{Title: "Teig", Unit: &Named{Name: "g"}, Food: &Named{Name: "Mehl"}, Display: "250 g Mehl", Note: "Mehl"},
			{Title: "Teig", Note: "1 Ei"},
			{Title: "Belag", Note: "Käse"},
		},
		RecipeInstruction: []Instruction{
			{Title: "Schritt 1", Text: "Teig kneten."},
			{Text: "Backen."},
		},
	}
	if got := r.Tag(); got != "gemüse" {
		t.Errorf("Tag = %q, want gemüse", got)
	}
	wantIngs := []string{"Teig", "250 g Mehl", "1 Ei", "Belag", "Käse"}
	if got := r.IngredientLines(); !reflect.DeepEqual(got, wantIngs) {
		t.Errorf("IngredientLines = %#v, want %#v", got, wantIngs)
	}
	wantMethod := "Schritt 1\nTeig kneten.\n\nBacken."
	if got := r.Method(); got != wantMethod {
		t.Errorf("Method = %q, want %q", got, wantMethod)
	}
}
