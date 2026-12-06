-- +goose Up
ALTER TABLE notification_routes ADD COLUMN liaison_state text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX qq_liaison_app ON notification_routes ((config->>'appId')) WHERE adapter='qq_official' AND enabled AND config->>'liaison'='true';
CREATE TABLE qq_commands (
 company_id text NOT NULL REFERENCES companies(id), id text NOT NULL, binding text NOT NULL, body text NOT NULL,
 response text NOT NULL DEFAULT '', target text NOT NULL DEFAULT '', case_id text, instruction_id text,
 replied boolean NOT NULL DEFAULT false, finished boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(), next_try timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(company_id,id)
);
-- +goose Down
DROP TABLE qq_commands;
DROP INDEX qq_liaison_app;
ALTER TABLE notification_routes DROP COLUMN liaison_state;
