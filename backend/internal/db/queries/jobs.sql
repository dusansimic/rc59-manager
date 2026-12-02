-- name: InsertJob :one
INSERT INTO jobs (kind, classroom_id, manage_account_id, target_account_id, params_json, status, created_at)
VALUES (?, ?, ?, ?, ?, 'running', strftime('%Y-%m-%dT%H:%M:%fZ','now'))
RETURNING *;

-- name: FinishJob :exec
UPDATE jobs SET status = ?, finished_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?;

-- name: GetJob :one
SELECT * FROM jobs WHERE id = ?;

-- name: CountRunningJobs :one
SELECT COUNT(*) FROM jobs WHERE status = 'running';

-- name: MarkRunningJobsFailed :exec
UPDATE jobs SET status = 'failed', finished_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE status = 'running';

-- name: ListJobs :many
SELECT j.id, j.kind, j.classroom_id, j.manage_account_id, j.target_account_id, j.params_json, j.status, j.created_at, j.finished_at,
       (SELECT COUNT(*) FROM job_hosts h WHERE h.job_id = j.id) AS hosts_total,
       (SELECT COUNT(*) FROM job_hosts h WHERE h.job_id = j.id AND h.status = 'ok') AS hosts_ok,
       (SELECT COUNT(*) FROM job_hosts h WHERE h.job_id = j.id AND h.status = 'failed') AS hosts_failed
FROM jobs j
WHERE (CAST(sqlc.arg(before_id) AS INTEGER) = 0 OR j.id < CAST(sqlc.arg(before_id) AS INTEGER))
  AND (CAST(sqlc.narg(classroom_id) AS INTEGER) IS NULL OR j.classroom_id = CAST(sqlc.narg(classroom_id) AS INTEGER))
ORDER BY j.id DESC
LIMIT sqlc.arg(page_limit);

-- name: PruneJobs :execrows
DELETE FROM jobs WHERE id NOT IN (SELECT id FROM jobs ORDER BY id DESC LIMIT ?);

-- name: UpsertJobHost :exec
INSERT INTO job_hosts (job_id, host_id, hostname, status, exit_code, error, stdout, stderr, bytes, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (job_id, hostname) DO UPDATE SET
  host_id = excluded.host_id,
  status = excluded.status,
  exit_code = excluded.exit_code,
  error = excluded.error,
  stdout = excluded.stdout,
  stderr = excluded.stderr,
  bytes = excluded.bytes,
  started_at = excluded.started_at,
  finished_at = excluded.finished_at;

-- name: ListJobHosts :many
SELECT * FROM job_hosts WHERE job_id = ? ORDER BY hostname;
