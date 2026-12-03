-- +goose Up
ALTER TABLE tasks ADD COLUMN flow_phase text NOT NULL DEFAULT 'work',
 ADD COLUMN flow_parent text, ADD COLUMN flow_generation bigint,
 ADD COLUMN flow_note text NOT NULL DEFAULT '',
 ADD FOREIGN KEY(company_id,flow_parent) REFERENCES tasks(company_id,id);
DROP INDEX mission_employee_product_task;
CREATE UNIQUE INDEX mission_employee_product_task ON tasks(company_id,mission_id,owner)
 WHERE kind='compat' AND flow_parent IS NULL;
CREATE UNIQUE INDEX employee_handoff_once ON tasks(company_id,flow_parent,flow_generation,flow_phase) WHERE flow_parent IS NOT NULL;
-- +goose Down
DROP INDEX employee_handoff_once;
DROP INDEX mission_employee_product_task;
ALTER TABLE tasks DROP COLUMN flow_phase,DROP COLUMN flow_parent,DROP COLUMN flow_generation,DROP COLUMN flow_note;
CREATE UNIQUE INDEX mission_employee_product_task ON tasks(company_id,mission_id,owner) WHERE kind='compat';
