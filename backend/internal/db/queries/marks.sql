-- name: ListMarks :many
SELECT * FROM layout_marks WHERE classroom_id = ? ORDER BY grid_row, grid_col;

-- name: DeleteMarks :exec
DELETE FROM layout_marks WHERE classroom_id = ?;

-- name: InsertMark :exec
INSERT INTO layout_marks (classroom_id, grid_row, grid_col, kind, text) VALUES (?, ?, ?, ?, ?);
