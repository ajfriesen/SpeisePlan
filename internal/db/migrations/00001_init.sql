-- +goose Up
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
