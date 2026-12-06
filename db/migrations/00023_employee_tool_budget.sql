-- +goose Up
ALTER TABLE companies ADD COLUMN unlimited_tools boolean NOT NULL DEFAULT false;
ALTER TABLE worker_sessions ADD COLUMN recent_tools text[] NOT NULL DEFAULT '{}';
-- +goose Down
ALTER TABLE worker_sessions DROP COLUMN recent_tools;
ALTER TABLE companies DROP COLUMN unlimited_tools;
