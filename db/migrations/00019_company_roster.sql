-- +goose Up
ALTER TABLE employees DROP CONSTRAINT employees_id_check;
ALTER TABLE employees ADD CHECK(id ~ '^[a-zA-Z0-9_-]{1,80}$');
ALTER TABLE employees ADD COLUMN manager_id text, ADD COLUMN standby boolean NOT NULL DEFAULT false;
ALTER TABLE employees ADD FOREIGN KEY(company_id,manager_id) REFERENCES employees(company_id,id) DEFERRABLE INITIALLY DEFERRED;
UPDATE employees SET standby=true WHERE id IN ('emp-planning','emp-review');

-- +goose Down
ALTER TABLE employees DROP COLUMN manager_id, DROP COLUMN standby;
ALTER TABLE employees DROP CONSTRAINT employees_id_check;
ALTER TABLE employees ADD CHECK(id IN ('emp-planning','emp-backend','emp-frontend','emp-review'));
