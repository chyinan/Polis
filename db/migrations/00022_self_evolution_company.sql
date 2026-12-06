-- +goose Up
ALTER TABLE companies
    ADD COLUMN self_evolution boolean NOT NULL DEFAULT false,
    ADD COLUMN mandate text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX active_self_evolution_company ON companies(self_evolution)
    WHERE self_evolution AND state='active';
-- +goose Down
DROP INDEX active_self_evolution_company;
ALTER TABLE companies DROP COLUMN self_evolution, DROP COLUMN mandate;
