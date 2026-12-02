-- +goose Up
ALTER TABLE jobs ADD COLUMN manage_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL;
ALTER TABLE jobs ADD COLUMN target_account_id INTEGER REFERENCES accounts(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE jobs DROP COLUMN target_account_id;
ALTER TABLE jobs DROP COLUMN manage_account_id;
