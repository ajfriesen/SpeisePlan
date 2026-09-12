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

-- ListPlan is the read model for the JSON API. Unlike ListStaged it carries
-- source_url + tag (the API exposes the recipe link) and takes the window as
-- parameters so the dates are computed in Go, consistent with view.Week().
-- name: ListPlan :many
SELECT sm.id, sm.recipe_id, sm.day, sm.position, sm.created_at,
       r.name, r.minutes, r.tag, r.photo_path, r.source_url, r.updated_at
FROM staged_meals sm
JOIN recipes r ON r.id = sm.recipe_id
WHERE sm.day IS NULL OR (sm.day >= sqlc.arg(start) AND sm.day <= sqlc.arg(end))
ORDER BY (sm.day IS NULL), sm.day, sm.position, sm.created_at, sm.id;
