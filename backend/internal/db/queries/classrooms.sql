-- name: ListClassrooms :many
SELECT c.id, c.name, c.grid_rows, c.grid_cols, c.manage_account_id, c.target_account_id,
       c.default_dest, c.updated_at,
       (SELECT COUNT(*) FROM hosts h WHERE h.classroom_id = c.id) AS host_count
FROM classrooms c
ORDER BY c.name;

-- name: GetClassroom :one
SELECT * FROM classrooms WHERE id = ?;

-- name: CreateClassroom :one
INSERT INTO classrooms (name, grid_rows, grid_cols, manage_account_id, target_account_id, default_dest, updated_at)
VALUES (?, ?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
RETURNING *;

-- name: UpdateClassroom :one
UPDATE classrooms
SET name = ?, manage_account_id = ?, target_account_id = ?, default_dest = ?,
    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
WHERE id = ?
RETURNING *;

-- name: UpdateClassroomGrid :execrows
UPDATE classrooms
SET grid_rows = ?, grid_cols = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')
WHERE id = ?;

-- name: TouchClassroom :exec
UPDATE classrooms SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: DeleteClassroom :execrows
DELETE FROM classrooms WHERE id = ?;
