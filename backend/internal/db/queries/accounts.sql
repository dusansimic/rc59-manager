-- name: ListAccounts :many
SELECT * FROM accounts ORDER BY label;

-- name: GetAccount :one
SELECT * FROM accounts WHERE id = ?;

-- name: CreateAccount :one
INSERT INTO accounts (label, username, role) VALUES (?, ?, ?) RETURNING *;

-- name: UpdateAccount :one
UPDATE accounts SET label = ?, username = ?, role = ? WHERE id = ? RETURNING *;

-- name: DeleteAccount :execrows
DELETE FROM accounts WHERE id = ?;
