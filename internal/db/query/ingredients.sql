-- name: ListIngredients :many
SELECT * FROM ingredients WHERE recipe_id=? ORDER BY position;

-- name: DeleteIngredients :exec
DELETE FROM ingredients WHERE recipe_id=?;

-- name: InsertIngredient :exec
INSERT INTO ingredients (recipe_id, position, text) VALUES (?, ?, ?);
