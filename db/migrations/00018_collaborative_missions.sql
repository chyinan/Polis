-- +goose Up
ALTER TABLE missions ADD COLUMN collaborative boolean NOT NULL DEFAULT false;
ALTER TABLE tasks DROP CONSTRAINT tasks_company_id_mission_id_kind_key;
CREATE UNIQUE INDEX mission_task_kind ON tasks(company_id,mission_id,kind) WHERE kind <> 'compat';
CREATE UNIQUE INDEX mission_employee_product_task ON tasks(company_id,mission_id,owner) WHERE kind = 'compat';
ALTER TABLE tasks DROP CONSTRAINT tasks_state_check;
ALTER TABLE tasks ADD CHECK(state IN ('ready','working','candidate','completed','cancelled','blocked'));
UPDATE tasks t SET state='blocked'
WHERE t.kind='compat' AND t.state='working'
AND EXISTS (SELECT 1 FROM task_validation_bindings v WHERE v.company_id=t.company_id AND v.task_id=t.id)
AND EXISTS (SELECT 1 FROM worker_sessions s WHERE s.company_id=t.company_id AND s.task_id=t.id AND s.state='stopped')
AND NOT EXISTS (SELECT 1 FROM worker_sessions s WHERE s.company_id=t.company_id AND s.task_id=t.id AND s.state<>'stopped');

-- +goose Down
DROP INDEX mission_employee_product_task;
DROP INDEX mission_task_kind;
ALTER TABLE tasks ADD UNIQUE(company_id,mission_id,kind);
UPDATE tasks SET state='ready' WHERE state='blocked';
ALTER TABLE tasks DROP CONSTRAINT tasks_state_check;
ALTER TABLE tasks ADD CHECK(state IN ('ready','working','candidate','completed','cancelled'));
ALTER TABLE missions DROP COLUMN collaborative;
