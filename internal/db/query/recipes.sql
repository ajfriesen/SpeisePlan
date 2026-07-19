-- name: ListRecipes :many
SELECT r.*,
  (SELECT COUNT(*) FROM staged_meals sm
     WHERE sm.recipe_id = r.id
       AND (sm.day IS NULL OR sm.day >= date('now','localtime'))) AS staged_count,
  CAST(r.source_url <> '' OR r.method <> '' OR r.photo_path <> ''
     OR EXISTS (SELECT 1 FROM ingredients i WHERE i.recipe_id = r.id) AS INTEGER) AS has_detail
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

-- name: SetPhoto :exec
UPDATE recipes SET photo_path=?, updated_at=datetime('now') WHERE id=?;

-- name: DeleteRecipe :exec
DELETE FROM recipes WHERE id=?;
