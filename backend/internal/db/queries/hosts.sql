-- name: ListHostsByClassroom :many
SELECT * FROM hosts WHERE classroom_id = ? ORDER BY hostname;

-- name: GetHost :one
SELECT * FROM hosts WHERE id = ?;

-- name: CreateHost :one
INSERT INTO hosts (classroom_id, hostname, address, port, label, grid_row, grid_col, enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: UpdateHost :one
UPDATE hosts SET hostname = ?, address = ?, port = ?, label = ?, enabled = ?
WHERE id = ?
RETURNING *;

-- name: DeleteHostsByIDs :execrows
DELETE FROM hosts WHERE classroom_id = sqlc.arg(classroom_id) AND id IN (sqlc.slice('ids'));

-- name: ListHostsByIDs :many
SELECT * FROM hosts WHERE classroom_id = sqlc.arg(classroom_id) AND id IN (sqlc.slice('ids')) ORDER BY hostname;

-- name: ClearHostPositions :exec
UPDATE hosts SET grid_row = NULL, grid_col = NULL WHERE classroom_id = ?;

-- name: SetHostPosition :execrows
UPDATE hosts SET grid_row = ?, grid_col = ? WHERE id = ? AND classroom_id = ?;
