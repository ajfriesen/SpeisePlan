package view

import (
	"fmt"
	"html"
	"time"
)

// Recipe is the Milestone-1 stand-in for a row from the recipes table. Its shape
// mirrors the mockup's SEED so the templ component signatures survive unchanged
// when Milestone 3 swaps in the sqlc-generated types.
type Recipe struct {
	ID          int
	Name        string
	Minutes     int
	Tag         string
	Grad        string // CSS gradient used as a placeholder thumbnail in the mockup
	PhotoPath   string // local path under web/photos OR an external URL
	SourceURL   string
	StagedCount int // how many times this recipe is currently staged
}

// StagedMeal is a recipe placed into the next-7-days plan. Day == "" means unassigned.
type StagedMeal struct {
	ID     int
	Recipe Recipe
	Day    string // "YYYY-MM-DD" or "" (unassigned)
}

// Day is one cell of the 7-day staging window.
type Day struct {
	Key     string // "YYYY-MM-DD"
	DOW     string // "SUN".."SAT"
	Date    int    // day-of-month
	IsToday bool
}

var dowNames = [...]string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

// Week returns today..today+6 as the staging window.
func Week() []Day {
	base := time.Now()
	days := make([]Day, 7)
	for i := 0; i < 7; i++ {
		d := base.AddDate(0, 0, i)
		days[i] = Day{
			Key:     d.Format("2006-01-02"),
			DOW:     dowNames[int(d.Weekday())],
			Date:    d.Day(),
			IsToday: i == 0,
		}
	}
	return days
}

// SampleData returns hard-coded recipes and a few staged meals so every visual
// state (filled/hollow bullet, ×N badge, link glyph, day chip, gradient thumb,
// count header) is exercised in Milestone 1.
func SampleData() ([]Recipe, []StagedMeal) {
	recipes := []Recipe{
		{ID: 1, Name: "Shakshuka", Minutes: 25, Tag: "veg", Grad: "linear-gradient(140deg,#E8552F,#C0361B 55%,#7A1F12)", SourceURL: "https://cooking.example.com/shakshuka"},
		{ID: 2, Name: "Miso Ramen", Minutes: 30, Tag: "soup", Grad: "linear-gradient(140deg,#C98A3B,#7A4A1E 70%,#3A2410)", SourceURL: "https://cooking.example.com/miso-ramen"},
		{ID: 3, Name: "Carbonara", Minutes: 20, Tag: "fast", Grad: "linear-gradient(140deg,#EFE6CE,#CDBB94 60%,#8A7A52)"},
		{ID: 4, Name: "Chicken Katsu Curry", Minutes: 45, Tag: "prep"},
		{ID: 5, Name: "Beef Chili", Minutes: 60, Tag: "one-pot"},
		{ID: 6, Name: "Margherita Pizza", Minutes: 40, Tag: "bake"},
		{ID: 7, Name: "Pad Thai", Minutes: 25, Tag: "wok"},
		{ID: 8, Name: "Roast Chicken", Minutes: 90, Tag: "sunday"},
		{ID: 9, Name: "Lentil Dahl", Minutes: 35, Tag: "veg"},
		{ID: 10, Name: "Fish Tacos", Minutes: 30, Tag: "fast"},
		{ID: 11, Name: "Greek Salad", Minutes: 15, Tag: "veg"},
		{ID: 12, Name: "Bibimbap", Minutes: 40, Tag: "bowl"},
		{ID: 13, Name: "Butter Chicken", Minutes: 50, Tag: "prep"},
		{ID: 14, Name: "Pesto Gnocchi", Minutes: 18, Tag: "fast"},
		{ID: 15, Name: "Shepherd's Pie", Minutes: 70, Tag: "bake"},
		{ID: 16, Name: "Tom Yum Soup", Minutes: 35, Tag: "soup"},
	}

	week := Week()
	byID := map[int]*Recipe{}
	for i := range recipes {
		byID[recipes[i].ID] = &recipes[i]
	}

	staged := []StagedMeal{
		{ID: 1, Recipe: recipes[0], Day: week[0].Key}, // Shakshuka, assigned to today
		{ID: 2, Recipe: recipes[2], Day: ""},          // Carbonara, unassigned
		{ID: 3, Recipe: recipes[6], Day: ""},          // Pad Thai, unassigned
	}
	for _, s := range staged {
		if r, ok := byID[s.Recipe.ID]; ok {
			r.StagedCount++
		}
	}
	return recipes, staged
}

// --- small helpers used by the templ views ---

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func unassignedCount(staged []StagedMeal) int {
	c := 0
	for _, s := range staged {
		if s.Day == "" {
			c++
		}
	}
	return c
}

// FindDay resolves a staged meal's day key to its Day cell, or nil if unassigned
// or outside the current window.
func FindDay(week []Day, key string) *Day {
	if key == "" {
		return nil
	}
	for i := range week {
		if week[i].Key == key {
			return &week[i]
		}
	}
	return nil
}

// iconPaths holds the inner SVG markup (lucide) for each icon we inline, keyed by name.
var iconPaths = map[string]string{
	"book":     `<path d="M12 7v14"/><path d="M3 18a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h5a4 4 0 0 1 4 4 4 4 0 0 1 4-4h5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1h-6a3 3 0 0 0-3 3 3 3 0 0 0-3-3z"/>`,
	"search":   `<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`,
	"x":        `<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`,
	"link":     `<path d="M9 17H7A5 5 0 0 1 7 7h2"/><path d="M15 7h2a5 5 0 1 1 0 10h-2"/><line x1="8" x2="16" y1="12" y2="12"/>`,
	"list":     `<path d="M8 6h13"/><path d="M8 12h13"/><path d="M8 18h13"/><path d="M3 6h.01"/><path d="M3 12h.01"/><path d="M3 18h.01"/>`,
	"calendar": `<path d="M8 2v4"/><path d="M16 2v4"/><rect width="18" height="18" x="3" y="4" rx="2"/><path d="M3 10h18"/><path d="M8 14h.01"/><path d="M12 14h.01"/><path d="M16 14h.01"/><path d="M8 18h.01"/><path d="M12 18h.01"/><path d="M16 18h.01"/>`,
	"plus":     `<path d="M5 12h14"/><path d="M12 5v14"/>`,
	"arrow":    `<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>`,
}

// IconSVG renders an inline SVG icon at the given pixel size, inheriting color
// from currentColor. Returned markup is rendered via templ.Raw.
func IconSVG(name string, size int) string {
	return fmt.Sprintf(
		`<svg width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="icon">%s</svg>`,
		size, size, iconPaths[name],
	)
}

// ThumbHTML renders a recipe thumbnail: a real <img> when a photo is set, else
// the gradient placeholder from the mockup. Rendered via templ.Raw so the
// gradient string passes through untouched.
func ThumbHTML(r Recipe, size int) string {
	if r.PhotoPath != "" {
		return fmt.Sprintf(`<img class="thumb" src="%s" alt="" style="width:%dpx;height:%dpx">`,
			html.EscapeString(r.PhotoPath), size, size)
	}
	return fmt.Sprintf(`<span class="thumb" style="width:%dpx;height:%dpx;background:%s"></span>`,
		size, size, r.Grad)
}
