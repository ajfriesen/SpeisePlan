package view

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
)

// Recipe is the presentation view of a recipe row. The server maps the
// sqlc-generated rows into this shape before rendering.
type Recipe struct {
	ID          int
	Name        string
	Minutes     int
	Tag         string
	Grad        string // optional CSS gradient placeholder thumbnail (unused once photos land)
	PhotoPath   string // local path under web/photos OR an external URL
	SourceURL   string
	Method      string // free-form, only populated for the detail sheet
	StagedCount int    // how many times this recipe is currently staged
	HasDetail   bool   // has any source/method/photo/ingredients
	Searchable  string // lowercase "name tag", used by the live filter
}

// DetailSignals builds the JSON object for the detail sheet's data-signals,
// seeding the editable fields (rname/rmin/rtag/rsource/rmethod/ringredients).
func DetailSignals(r Recipe, ingredients []string) string {
	b, _ := json.Marshal(map[string]any{
		"rname":        r.Name,
		"rmin":         strconv.Itoa(r.Minutes),
		"rtag":         r.Tag,
		"rsource":      r.SourceURL,
		"rmethod":      r.Method,
		"ringredients": strings.Join(ingredients, "\n"),
		"rphoto":       "",    // URL paste field starts empty
		"photoEdit":    false, // whether the photo controls are shown
	})
	return string(b)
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

// pickToggle builds the Datastar expression that toggles the day picker for a
// staged meal: a single global signal `openPicker` holds the id of the currently
// open picker (0 = none).
func pickToggle(id int) string {
	return fmt.Sprintf("$openPicker = ($openPicker == %d ? 0 : %d)", id, id)
}

// pickToggleStop is pickToggle for inner buttons: it also stops the click from
// bubbling to the row-inner (which would toggle the picker a second time).
func pickToggleStop(id int) string {
	return "evt.stopPropagation(); " + pickToggle(id)
}

// FilterShow builds the Datastar data-show expression for a library row: the row
// is visible when the filter is empty or the (lowercase) searchable text contains
// the (lowercased) filter input. searchable must already be lowercased. The
// searchable text is embedded as a quoted JS string literal so apostrophes (e.g.
// "Shepherd's Pie") don't break the expression.
func FilterShow(searchable string) string {
	return "$filter == '' || " + strconv.Quote(searchable) + ".includes($filter.toLowerCase())"
}

// --- small helpers used by the templ views ---

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// mealsForDay returns the staged meals assigned to a given day key.
func mealsForDay(staged []StagedMeal, key string) []StagedMeal {
	var out []StagedMeal
	for _, s := range staged {
		if s.Day == key {
			out = append(out, s)
		}
	}
	return out
}

// dayCount is the right-aligned count in a week-day header ("—" when empty).
func dayCount(n int) string {
	if n == 0 {
		return "—"
	}
	return strconv.Itoa(n)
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
	"plus":         `<path d="M5 12h14"/><path d="M12 5v14"/>`,
	"arrow":        `<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>`,
	"chevron-left": `<path d="m15 18-6-6 6-6"/>`,
	"image":        `<rect width="18" height="18" x="3" y="3" rx="2" ry="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"/>`,
	"external":     `<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h6"/>`,
	"book-plus":    `<path d="M4 19.5v-15A2.5 2.5 0 0 1 6.5 2H19a1 1 0 0 1 1 1v18a1 1 0 0 1-1 1H6.5a1 1 0 0 1 0-5H20"/><path d="M9 10h6"/><path d="M12 7v6"/>`,
	"user":         `<path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2"/><circle cx="12" cy="7" r="4"/>`,
	"settings":     `<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`,
}

// Passkey is a registered credential shown on the account page.
type Passkey struct {
	ID      int
	Label   string
	Created string
}

func passkeyLabel(label string) string {
	if label == "" {
		return "Passkey"
	}
	return label
}

// BookIcon returns the open-recipe glyph: a filled-in book when the recipe has
// content, or a "book +" hint when it's still empty.
func BookIcon(hasDetail bool, size int) string {
	if hasDetail {
		return IconSVG("book", size)
	}
	return IconSVG("book-plus", size)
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
