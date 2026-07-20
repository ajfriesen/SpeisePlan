// Package mealie parses Mealie's snake_case recipe export JSON and maps it onto
// SpeisePlan's loose model (minutes, single tag, free-form method, line-per-row
// ingredients). All mapping functions are pure and best-effort.
package mealie

import (
	"regexp"
	"strconv"
	"strings"
)

// Named is a category/tag/unit/food reference; only the name is used.
type Named struct {
	Name string `json:"name"`
}

// Ingredient is one entry of recipe_ingredient. Most exported recipes are
// unstructured (unit/food null, the text living in note); structured ones carry
// unit/food and a rendered display string.
type Ingredient struct {
	Quantity     float64 `json:"quantity"`
	Unit         *Named  `json:"unit"`
	Food         *Named  `json:"food"`
	Note         string  `json:"note"`
	Display      string  `json:"display"`
	OriginalText string  `json:"original_text"`
	Title        string  `json:"title"`
}

// Instruction is one step of recipe_instructions.
type Instruction struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Recipe is the subset of the Mealie export we map into SpeisePlan.
type Recipe struct {
	Name              string        `json:"name"`
	Slug              string        `json:"slug"`
	Description       string        `json:"description"`
	OrgURL            string        `json:"org_url"`
	TotalTime         string        `json:"total_time"`
	PrepTime          string        `json:"prep_time"`
	CookTime          string        `json:"cook_time"`
	PerformTime       string        `json:"perform_time"`
	RecipeCategory    []Named       `json:"recipe_category"`
	Tags              []Named       `json:"tags"`
	RecipeIngredient  []Ingredient  `json:"recipe_ingredient"`
	RecipeInstruction []Instruction `json:"recipe_instructions"`
}

// Minutes best-effort parses a cook time from the available time fields.
func (r Recipe) Minutes() int64 {
	if m := parseMinutes(r.TotalTime); m > 0 {
		return m
	}
	if m := parseMinutes(r.PerformTime); m > 0 {
		return m
	}
	if m := parseMinutes(r.PrepTime) + parseMinutes(r.CookTime); m > 0 {
		return m
	}
	return 0
}

// Tag maps to SpeisePlan's single tag: first category, else first tag, lowercased.
func (r Recipe) Tag() string {
	if len(r.RecipeCategory) > 0 && strings.TrimSpace(r.RecipeCategory[0].Name) != "" {
		return strings.ToLower(strings.TrimSpace(r.RecipeCategory[0].Name))
	}
	if len(r.Tags) > 0 && strings.TrimSpace(r.Tags[0].Name) != "" {
		return strings.ToLower(strings.TrimSpace(r.Tags[0].Name))
	}
	return ""
}

// Method joins the description and instruction steps into free-form text.
func (r Recipe) Method() string {
	var parts []string
	if d := strings.TrimSpace(r.Description); d != "" {
		parts = append(parts, d)
	}
	for _, ins := range r.RecipeInstruction {
		block := strings.TrimSpace(ins.Text)
		if t := strings.TrimSpace(ins.Title); t != "" {
			if block != "" {
				block = t + "\n" + block
			} else {
				block = t
			}
		}
		if block != "" {
			parts = append(parts, block)
		}
	}
	return strings.Join(parts, "\n\n")
}

// IngredientLines renders each ingredient as one loose text line, emitting any
// section title as its own header line when it changes.
func (r Recipe) IngredientLines() []string {
	var out []string
	var lastTitle string
	for _, ing := range r.RecipeIngredient {
		if t := strings.TrimSpace(ing.Title); t != "" && t != lastTitle {
			out = append(out, t)
			lastTitle = t
		}
		if line := ing.line(); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func (ing Ingredient) line() string {
	if s := strings.TrimSpace(ing.OriginalText); s != "" {
		return s
	}
	// Unstructured entries keep the real text in note; display prepends a
	// redundant quantity ("1 250 g Mehl"), so prefer note there.
	if ing.Unit == nil && ing.Food == nil {
		if s := strings.TrimSpace(ing.Note); s != "" {
			return s
		}
	}
	if s := strings.TrimSpace(ing.Display); s != "" {
		return s
	}
	return strings.TrimSpace(ing.Note)
}

var (
	isoRe  = regexp.MustCompile(`(?i)^PT(?:(\d+)H)?(?:(\d+)M)?`)
	hourRe = regexp.MustCompile(`(?i)(\d+)\s*(?:stunden|stunde|std|hours|hour|hrs|hr|h)`)
	minRe  = regexp.MustCompile(`(?i)(\d+)\s*(?:minuten|minute|minutes|mins|min)`)
	bareRe = regexp.MustCompile(`^\s*(\d+)\s*$`)
)

// parseMinutes handles ISO-8601 (PT1H30M), German (Stunde/Minuten), English
// (hour/min), and a bare number; returns 0 when nothing matches.
func parseMinutes(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if m := isoRe.FindStringSubmatch(s); m != nil && (m[1] != "" || m[2] != "") {
		return atoi64(m[1])*60 + atoi64(m[2])
	}
	var total int64
	if m := hourRe.FindStringSubmatch(s); m != nil {
		total += atoi64(m[1]) * 60
	}
	if m := minRe.FindStringSubmatch(s); m != nil {
		total += atoi64(m[1])
	}
	if total == 0 {
		if m := bareRe.FindStringSubmatch(s); m != nil {
			total = atoi64(m[1])
		}
	}
	return total
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
