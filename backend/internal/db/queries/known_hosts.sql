-- name: ListKnownHosts :many
SELECT * FROM known_hosts ORDER BY endpoint;

-- name: GetKnownHost :one
SELECT * FROM known_hosts WHERE endpoint = ?;

-- name: InsertKnownHost :exec
INSERT INTO known_hosts (endpoint, key_type, key_b64, fingerprint, first_seen, last_seen)
VALUES (?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'), strftime('%Y-%m-%dT%H:%M:%fZ','now'))
ON CONFLICT (endpoint) DO UPDATE SET
  key_type = excluded.key_type,
  key_b64 = excluded.key_b64,
  fingerprint = excluded.fingerprint,
  last_seen = excluded.last_seen;

-- name: TouchKnownHost :exec
UPDATE known_hosts SET last_seen = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE endpoint = ?;

-- name: DeleteKnownHost :execrows
DELETE FROM known_hosts WHERE endpoint = ?;
