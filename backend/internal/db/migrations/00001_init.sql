-- +goose Up
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
-- keys: concurrency(8) ssh_timeout_s(10) job_timeout_s(600) exec_timeout_s(60)
-- idle_lock_min(60) status_interval_s(15) collect_root(~/rc59-collected) output_cap_kb(64)

CREATE TABLE accounts (
  id INTEGER PRIMARY KEY,
  label TEXT NOT NULL UNIQUE,
  username TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('manage','target')),
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);

CREATE TABLE classrooms (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  grid_rows INTEGER NOT NULL DEFAULT 6 CHECK (grid_rows BETWEEN 1 AND 30),
  grid_cols INTEGER NOT NULL DEFAULT 6 CHECK (grid_cols BETWEEN 1 AND 30),
  manage_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
  target_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
  default_dest TEXT NOT NULL DEFAULT '{home}/Desktop',
  updated_at TEXT NOT NULL
);

CREATE TABLE hosts (
  id INTEGER PRIMARY KEY,
  classroom_id INTEGER NOT NULL REFERENCES classrooms(id) ON DELETE CASCADE,
  hostname TEXT NOT NULL,
  address TEXT,
  port INTEGER NOT NULL DEFAULT 22,
  label TEXT,
  grid_row INTEGER,
  grid_col INTEGER,
  enabled INTEGER NOT NULL DEFAULT 1,
  UNIQUE (classroom_id, hostname),
  UNIQUE (classroom_id, grid_row, grid_col)
);

CREATE TABLE layout_marks (
  classroom_id INTEGER NOT NULL REFERENCES classrooms(id) ON DELETE CASCADE,
  grid_row INTEGER NOT NULL, grid_col INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('teacher','aisle','door','label')),
  text TEXT,
  PRIMARY KEY (classroom_id, grid_row, grid_col)
);

CREATE TABLE known_hosts (
  endpoint TEXT PRIMARY KEY,
  key_type TEXT NOT NULL,
  key_b64 TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  first_seen TEXT NOT NULL, last_seen TEXT NOT NULL
);

CREATE TABLE jobs (
  id INTEGER PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('push','collect','exec','clean','verify')),
  classroom_id INTEGER REFERENCES classrooms(id) ON DELETE SET NULL,
  params_json TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('running','done','failed','cancelled')),
  created_at TEXT NOT NULL, finished_at TEXT
);

CREATE TABLE job_hosts (
  job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  host_id INTEGER REFERENCES hosts(id) ON DELETE SET NULL,
  hostname TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending','running','ok','failed','skipped','cancelled')),
  exit_code INTEGER, error TEXT,
  stdout TEXT, stderr TEXT,
  bytes INTEGER,
  started_at TEXT, finished_at TEXT,
  PRIMARY KEY (job_id, hostname)
);

CREATE INDEX jobs_created ON jobs(created_at DESC);

-- +goose Down
DROP INDEX jobs_created;
DROP TABLE job_hosts;
DROP TABLE jobs;
DROP TABLE known_hosts;
DROP TABLE layout_marks;
DROP TABLE hosts;
DROP TABLE classrooms;
DROP TABLE accounts;
DROP TABLE settings;
