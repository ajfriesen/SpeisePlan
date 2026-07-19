# mise — build plan

A fast, mobile-only weekly meal planner for a two-person household. We're replacing Mealie, which has too much friction. The whole point is **speed**: plan the week in one pass, minimal taps.

Hand this file to Claude Code **together with `mise-meal-planner.jsx`**. That mockup is the source of truth for layout, spacing, colors, and interaction feel — reproduce it faithfully in server-rendered HTML. This document is the source of truth for architecture and data.

Work **milestone by milestone** (see the bottom). Don't scaffold everything at once. Get each milestone running before moving on.

---

## Product decisions (already made — don't re-litigate)

- **Users:** two people, same household. They do **not** edit at the same time. So v1 needs **no real-time multi-user sync** — each user just needs the current state when they open the app. Cross-device live push is a documented *future* step, not v1.
- **Platform:** mobile web only. Phone-width layout, max ~440px, centered. No desktop layout.
- **The workflow:**
  - A flat, Workflowy-style list of recipes (the **library**).
  - A **staging area** pinned to the top third: the plan for the **next 7 days** (today .. today+6).
  - **Tap a library recipe → stages it** (adds it to the staging area). A quick green flash confirms.
  - **Scrolling must never stage.** A gesture only counts as a tap if the pointer moved < 8px in *any* direction. Vertical movement = scroll, always.
  - **The recipe detail opens only via the book button** on each row — never on tap.
  - Each staged meal can be **assigned a weekday** (a real date in the 7-day window). Tapping a staged row, or its day chip, opens a compact day picker.
  - **Multiple meals per day** are allowed (just multiple staged rows for the same date).
  - **Swipe** is secondary/optional: swipe-right on a library row also stages; swipe-left on a staged row removes. Keep them, but tap + buttons are the primary path.
- **Recipe metadata:** photo, a source URL (link to where the full instructions live), a **loose ingredient list** (free-text lines, no forced amount/unit structure), and a **free-form method** (plain multiline text).

---

## Tech stack

- **Go** (stdlib `net/http` + `chi` router or stdlib `http.ServeMux` — your call, keep it light).
- **SQLite** — use `modernc.org/sqlite` (pure-Go, no cgo) unless there's a reason to use `mattn/go-sqlite3`. Enable **WAL mode**.
- **goose** for migrations.
- **sqlc** for type-safe queries.
- **templ** (`a-h/templ`) for HTML templating and fragments — it pairs cleanly with Datastar's fragment patching and matches the codegen theme (goose + sqlc + templ). If you'd rather avoid a third codegen tool, stdlib `html/template` is an acceptable fallback, but prefer templ.
- **Datastar** (v1) for frontend reactivity via `data-*` attributes and SSE fragment patching. Use the **official Datastar Go SDK** on the server.
- **Minimal extra JS:** one small vanilla `gestures.js` for tap/swipe detection. No React, no build step, no npm framework. Live filtering is done with Datastar signals — no JS needed for it.

> **Important:** Datastar moves fast and my knowledge may be stale. Before writing any Datastar code, check the current docs at https://data-star.dev and the official Go SDK README for the exact API (attribute names like `data-on`, `data-bind`, `data-show`, and the SSE generator methods such as `PatchElements` / `PatchSignals`). The examples below are illustrative, not authoritative — verify signatures.

---

## Directory layout

```
mise/
  cmd/mise/main.go
  internal/
    db/
      migrations/        # goose migrations (also the sqlc schema source)
      query/             # *.sql for sqlc
      gen/               # sqlc output (generated)
    server/              # handlers, routing, Datastar SSE responses
    view/                # templ components (.templ -> *_templ.go)
  web/
    static/
      styles.css
      gestures.js
      datastar.js        # vendored Datastar client (don't rely on CDN in prod)
    photos/              # uploaded recipe photos (gitignored)
  data/
    mise.db              # sqlite file (gitignored)
  sqlc.yaml
  Makefile
  go.mod
  README.md
```

Embed `web/static` and the templ output into the binary (`embed.FS`) so the whole app ships as one executable. Serve `web/photos` and the sqlite file from a writable `data/` dir at runtime (not embedded).

---

## Data model

One goose migration to start. SQLite dates stored as ISO `YYYY-MM-DD` text.

```sql
-- +goose Up
PRAGMA foreign_keys = ON;

CREATE TABLE recipes (
  id         INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  minutes    INTEGER NOT NULL DEFAULT 0,
  tag        TEXT    NOT NULL DEFAULT '',
  photo_path TEXT    NOT NULL DEFAULT '',   -- local path under web/photos OR an external URL
  source_url TEXT    NOT NULL DEFAULT '',
  method     TEXT    NOT NULL DEFAULT '',   -- free-form multiline
  created_at TEXT    NOT NULL DEFAULT (datetime('now')),
  updated_at TEXT    NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE ingredients (
  id        INTEGER PRIMARY KEY,
  recipe_id INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  position  INTEGER NOT NULL DEFAULT 0,
  text      TEXT    NOT NULL
);
CREATE INDEX idx_ingredients_recipe ON ingredients(recipe_id, position);

CREATE TABLE staged_meals (
  id         INTEGER PRIMARY KEY,
  recipe_id  INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
  day        TEXT,                         -- 'YYYY-MM-DD' or NULL = unassigned
  position   INTEGER NOT NULL DEFAULT 0,
  created_at TEXT    NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_staged_day ON staged_meals(day);

-- +goose Down
DROP TABLE staged_meals;
DROP TABLE ingredients;
DROP TABLE recipes;
```

Notes:
- The **7-day window is a query filter**, not a schema concept. Staging shows rows where `day IS NULL` (unassigned) or `day` is within today..today+6.
- **Prune** past staged meals (`day < today`) on startup and/or at the top of the list handler, so the plan self-cleans as days pass.
- A recipe staged N times = N rows in `staged_meals`. That's how "multiple meals per day" and repeats work.

---

## sqlc setup

`sqlc.yaml`:

```yaml
version: "2"
sql:
  - engine: sqlite
    schema: internal/db/migrations   # sqlc understands goose Up/Down annotations
    queries: internal/db/query
    gen:
      go:
        package: db
        out: internal/db/gen
        emit_json_tags: true
        emit_pointers_for_null_types: true
```

Representative queries (`internal/db/query/*.sql`) — implement at least these:

```sql
-- name: ListRecipes :many
SELECT r.*,
  (SELECT COUNT(*) FROM staged_meals sm
     WHERE sm.recipe_id = r.id
       AND (sm.day IS NULL OR sm.day >= date('now','localtime'))) AS staged_count
FROM recipes r
ORDER BY r.name COLLATE NOCASE;

-- name: GetRecipe :one
SELECT * FROM recipes WHERE id = ?;

-- name: CreateRecipe :one
INSERT INTO recipes (name, minutes, tag) VALUES (?, ?, ?) RETURNING *;

-- name: UpdateRecipe :exec
UPDATE recipes
SET name=?, minutes=?, tag=?, source_url=?, method=?, photo_path=?, updated_at=datetime('now')
WHERE id=?;

-- name: DeleteRecipe :exec
DELETE FROM recipes WHERE id=?;

-- name: ListIngredients :many
SELECT * FROM ingredients WHERE recipe_id=? ORDER BY position;

-- name: DeleteIngredients :exec
DELETE FROM ingredients WHERE recipe_id=?;

-- name: InsertIngredient :exec
INSERT INTO ingredients (recipe_id, position, text) VALUES (?, ?, ?);

-- name: ListStaged :many
SELECT sm.*, r.name, r.minutes, r.photo_path
FROM staged_meals sm
JOIN recipes r ON r.id = sm.recipe_id
WHERE sm.day IS NULL
   OR sm.day BETWEEN date('now','localtime') AND date('now','localtime','+6 day')
ORDER BY (sm.day IS NULL), sm.day, sm.position, sm.created_at;

-- name: StageMeal :one
INSERT INTO staged_meals (recipe_id) VALUES (?) RETURNING *;

-- name: AssignDay :exec
UPDATE staged_meals SET day=? WHERE id=?;

-- name: RemoveStaged :exec
DELETE FROM staged_meals WHERE id=?;

-- name: PrunePastStaged :exec
DELETE FROM staged_meals WHERE day IS NOT NULL AND day < date('now','localtime');
```

Editing ingredients uses the **replace pattern**: in one transaction, `DeleteIngredients(recipe_id)` then `InsertIngredient` for each non-empty line in order.

---

## Routes

Datastar-driven. Action endpoints respond with `text/event-stream` and patch only the fragments that changed. Regular page loads return full HTML.

| Method | Path                      | Purpose                                                        |
|--------|---------------------------|----------------------------------------------------------------|
| GET    | `/`                       | Full page, plan view (staging + filter + library).             |
| GET    | `/fragments/week`         | Week view fragment (7 days, meals grouped by date).            |
| GET    | `/fragments/plan`         | Plan view fragment (for toggling back).                        |
| POST   | `/stage/{recipeID}`       | Insert staged meal → patch staging area + that library row's badge; trigger flash. |
| POST   | `/staged/{id}/day`        | Body `day=YYYY-MM-DD` → assign day → patch that staged row + day chip. |
| DELETE | `/staged/{id}`            | Remove staged meal → patch staging area + library badge.       |
| GET    | `/recipe/{id}`            | Recipe detail sheet fragment (opens the sheet).                |
| POST   | `/recipe`                 | Create recipe (from "add from filter") → open its detail sheet.|
| POST   | `/recipe/{id}`            | Save name/minutes/tag/source/method + ingredient lines → patch.|
| POST   | `/recipe/{id}/photo`      | Set photo: accept either a pasted URL field or a multipart file upload. |

Keep the plan/week toggle as a server fragment swap (`data-on-click="@get('/fragments/week')"`), or do it client-side with a Datastar signal — either is fine; server fragment is simpler to reason about.

**Datastar handler sketch** (verify exact SDK calls against current docs):

```go
// POST /stage/{recipeID}
func (s *Server) Stage(w http.ResponseWriter, r *http.Request) {
    id := mustAtoi(chi.URLParam(r, "recipeID"))
    if _, err := s.q.StageMeal(r.Context(), id); err != nil { httpErr(w, err); return }

    sse := datastar.NewSSE(w, r)               // per Datastar Go SDK
    staged, _ := s.q.ListStaged(r.Context())
    sse.PatchElements(view.Render(view.Staging(staged, s.week())))     // replace #staging
    sse.PatchElements(view.Render(view.LibraryBadge(id, count)))       // update ×N badge
    // flash is handled client-side by gestures.js after a successful tap
}
```

---

## Frontend

### Templates (templ components) — mirror the mockup sections

- `Layout` — `<head>` with fonts + `styles.css` + vendored `datastar.js` + `gestures.js`; the centered phone frame (`max-width:440px`).
- `Header` — `mise` wordmark, live week range (`SAT 19 — FRI 25`), plan/week toggle.
- `Staging` (`id="staging"`) — "STAGED · NEXT 7 DAYS" label, meal count, list, empty state.
- `StagedRow` — bullet, optional thumbnail, name, day chip, book button, remove ×.
- `DayPicker` — a row of 7 mono chips (DOW + date) for the 7-day window; the current date marked (gold dot / "TODAY").
- `Filter` — search input bound to a Datastar signal (client-side live filter, see below).
- `Library` + `RecipeRow` — bullet (filled if staged), optional thumb, name, link glyph if `source_url`, `×N` badge, minutes, book button.
- `Week` — 7 day sections, meals grouped, empty-day prompts, "today" marker, "N still need a day" nudge.
- `Detail` — hero photo (or dashed "Add a photo"), editable title, minutes/tag, source link chip (or paste field), ingredient line editor (add/edit/delete), free-form method textarea, a STAGE button.

### Live filter with Datastar (no JS)

Bind the search box to a signal and show/hide rows client-side for instant filtering:

```html
<input data-bind-filter placeholder="Filter recipes…">
...
<!-- each recipe row: -->
<div data-show="$filter == '' || '{{ .Searchable }}'.includes($filter.toLowerCase())"> ... </div>
```

Put lowercase `name + " " + tag` into the row (`.Searchable`). Verify current Datastar signal/`data-show` syntax. If the library ever gets large enough that client-side filtering feels slow, add a server `SearchRecipes` query behind `@get('/fragments/library?q=...')` — but not for v1.

### gestures.js (the only custom JS — keep it ~60 lines)

Responsibilities:
- On each row with `data-swipe`, track pointer down/move/up.
- **Tap** = total movement < 8px in any direction, and the gesture wasn't cancelled (a scroll fires `pointercancel`). On a valid tap of a **library** row, trigger the stage action and play the green flash. On a valid tap of a **staged** row, open its day picker.
- **Swipe right** past ~90px on a library row → stage. **Swipe left** past ~90px on a staged row → remove. Show the colored reveal (green STAGE / red REMOVE) as it drags.
- Use `touch-action: pan-y` on rows so vertical scrolling stays native and cancels the gesture.
- Trigger server actions the Datastar-idiomatic way (dispatch the element's Datastar action / call the runtime). **Do not** hand-roll a `fetch` that bypasses Datastar's SSE patching — check the docs for how to invoke an action from JS, or attach the tap to an element carrying a `data-on` action and click it programmatically.

Match the mockup's exact thresholds and the flash timing (~320ms).

### Styling

One `styles.css`, no Tailwind. Use these tokens as CSS variables (lifted from the mockup):

```css
:root{
  --paper:#F3F1EA; --panel:#FBFAF6; --ink:#1C1B17; --soft:#6B6A61;
  --faint:#9C9A8E; --line:#E2DED3; --hair:#D8D4C7;
  --green:#1F7A46; --green-deep:#155C34; --green-tint:#E5EFE6;
  --gold:#DFA328; --red:#B23B2E; --red-tint:#F4E3DF;
}
```

Fonts: **Space Grotesk** (400–700) for UI/body, **JetBrains Mono** (400–600) for tags, counts, day chips, section labels. Self-host or load from Google Fonts. Replicate the mockup's spacing, the filled/hollow bullet motif, the tinted `×N` and day chips, and the slide-up detail sheet.

---

## Photos

- **v1:** accept a **pasted URL** (store the URL directly in `photo_path`, render `<img src>`). This matches the mockup and needs no upload plumbing.
- **v2:** accept a **file upload** at `POST /recipe/{id}/photo` (multipart). Save under `web/photos/{recipeID}{ext}`, store the relative path in `photo_path`, serve statically. Distinguish URL vs local path by checking for an `http` prefix when rendering.

Keep it minimal: no resizing/thumbnails pipeline for v1.

---

## Hosting (so both phones can reach it)

Since the two of you aren't editing simultaneously, v1 doesn't need live push — it just needs to be **reachable from both phones**. Simplest: run the single binary on a home server / always-on machine and expose it over **Tailscale** (or the LAN). Add it to the phone home screen as a PWA-ish bookmark. Optional: a single shared password via HTTP basic auth middleware. No public internet exposure required.

---

## Milestones (build in this order)

1. **Scaffold + look.** `go mod`, dirs, Makefile, embedded static. Serve `/` rendering the plan view from **hard-coded data**, styled to match the mockup (get the visual right first — fonts, colors, bullets, staging/filter/library layout).
2. **DB layer.** goose migration (schema above), `sqlc.yaml` + queries, generate. A tiny seed command inserting ~15 sample recipes (some with source/ingredients/method, some empty) so the empty states are visible.
3. **Read from DB.** Library list + staging area render from SQLite. Prune past staged on load. Live filter via Datastar signal.
4. **Staging actions.** `/stage`, `/staged/{id}/day`, delete `/staged/{id}`, with Datastar SSE patches to `#staging` and the affected library badges. Day picker + 7-day window correct.
5. **Gestures.** `gestures.js`: tap-to-stage (scroll-safe, <8px), green flash, swipe-right stage, swipe-left remove, tap-staged-row-opens-day-picker. This is the make-or-break "fast" feel — match the mockup precisely.
6. **Recipe detail.** `GET /recipe/{id}` opens the sheet; `POST /recipe/{id}` saves name/minutes/tag/source/method + ingredient lines (replace pattern). Book button on every row opens it. "Add from filter" creates a recipe and opens its sheet.
7. **Photos.** URL paste first, then file upload.
8. **Week view.** Toggle to the 7-day grouped view; book button opens recipes there too; "N still need a day" nudge.
9. **Polish + deploy.** Empty states, reduced-motion, WAL + pragmatic error handling, embed everything, build the single binary, document running it behind Tailscale in the README.

---

## Non-goals for v1 (documented future work)

- **Live cross-device sync** (both phones seeing each other's edits in real time). Add later with a broadcast hub + a long-lived `/updates` SSE stream that fans out patches to all connected clients. Not needed while you don't edit simultaneously.
- **Shopping list** that rolls up all ingredients from the week's staged meals. The `ingredients` table is already line-per-row to make this trivial later.
- Recipe categories / tags-at-scale / full-text search.
- Accounts, multi-household, desktop layout.

## Acceptance checks

- Scrolling the library fast never stages anything.
- One tap on a library recipe stages it, with a visible green flash, and the `×N` badge updates.
- A recipe can only be opened via the book button.
- A staged meal can be given any of the next 7 days; multiple meals can share a day.
- Photo, source link, loose ingredient lines, and free-form method all persist across reload.
- Everything is server state in SQLite; the binary runs standalone and is reachable from a phone.
