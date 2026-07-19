-- name: ListStaged :many
SELECT sm.*, r.name, r.minutes, r.photo_path,
  CAST(r.source_url <> '' OR r.method <> '' OR r.photo_path <> ''
     OR EXISTS (SELECT 1 FROM ingredients i WHERE i.recipe_id = r.id) AS INTEGER) AS has_detail
FROM staged_meals sm
JOIN recipes r ON r.id = sm.recipe_id
WHERE sm.day IS NULL
   OR sm.day BETWEEN date('now','localtime') AND date('now','localtime','+6 day')
ORDER BY (sm.day IS NULL), sm.day, sm.position, sm.created_at;

-- name: StageMeal :one
INSERT INTO staged_meals (recipe_id) VALUES (?) RETURNING *;

-- name: AssignDay :exec
UPDATE staged_meals SET day=? WHERE id=?;

-- name: RemoveStaged :one
DELETE FROM staged_meals WHERE id=? RETURNING recipe_id;

-- name: PrunePastStaged :exec
DELETE FROM staged_meals WHERE day IS NOT NULL AND day < date('now','localtime');
