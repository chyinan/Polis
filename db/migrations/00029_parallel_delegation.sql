-- +goose Up
-- 同一代任务可以并行委派给多名不同队友：'assigned' 子任务的唯一性从
-- (父任务, 代数) 放宽为 (父任务, 代数, 受托人)。其他阶段（plan、review、
-- impact、acceptance 等）仍然保持每代一行，依赖单行结果的查询不受影响。
DROP INDEX employee_handoff_once;
CREATE UNIQUE INDEX employee_handoff_once ON tasks(company_id,flow_parent,flow_generation,flow_phase) WHERE flow_parent IS NOT NULL AND flow_phase<>'assigned';
CREATE UNIQUE INDEX employee_delegation_once ON tasks(company_id,flow_parent,flow_generation,owner) WHERE flow_parent IS NOT NULL AND flow_phase='assigned';
-- +goose Down
-- 回滚会恢复“每代只有一个 assigned 子任务”的旧约束；如果已经存在并行委派
-- 的数据，重建旧索引会失败，需先人工处理多余的子任务。
DROP INDEX employee_delegation_once;
DROP INDEX employee_handoff_once;
CREATE UNIQUE INDEX employee_handoff_once ON tasks(company_id,flow_parent,flow_generation,flow_phase) WHERE flow_parent IS NOT NULL;
