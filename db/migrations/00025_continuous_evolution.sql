-- +goose Up
ALTER TABLE companies
    ADD COLUMN evolution_enabled boolean NOT NULL DEFAULT false,
    ADD COLUMN evolution_base_commit text NOT NULL DEFAULT '',
    ADD COLUMN evolution_base_case_id text,
    ADD COLUMN evolution_next_attempt_at timestamptz,
    ADD COLUMN evolution_failures integer NOT NULL DEFAULT 0,
    ADD COLUMN evolution_latest_reason text NOT NULL DEFAULT '',
    ADD FOREIGN KEY (id,evolution_base_case_id) REFERENCES maintenance_cases(company_id,id),
    ADD CHECK (NOT evolution_enabled OR (self_evolution AND NOT maintenance_automation_enabled AND evolution_base_commit <> ''));
ALTER TABLE maintenance_cases
    DROP CONSTRAINT maintenance_cases_status_check,
    ADD CONSTRAINT maintenance_cases_status_check CHECK(status IN ('queued','verification_failed','candidate','approved','rejected','no_change','failed')),
    ADD COLUMN is_evolution boolean NOT NULL DEFAULT false,
    ADD COLUMN reviewed_commit text NOT NULL DEFAULT '',
    ADD COLUMN trial_status text NOT NULL DEFAULT '' CHECK(trial_status IN ('','testing','promoted','failed')),
    ADD COLUMN trial_reason text NOT NULL DEFAULT '',
    ADD COLUMN inspection_summary text NOT NULL DEFAULT '',
    ADD COLUMN trial_lease_id text NOT NULL DEFAULT '',
    ADD COLUMN trial_incarnation text NOT NULL DEFAULT '',
    ADD COLUMN trial_lease_until timestamptz,
    ADD CHECK (NOT is_evolution OR status <> 'approved' OR (reviewed_commit=candidate_commit AND passed));
CREATE UNIQUE INDEX evolution_trial_slot ON maintenance_cases(company_id) WHERE trial_status='testing';
DROP INDEX maintenance_open_incident;
CREATE UNIQUE INDEX maintenance_open_incident ON maintenance_cases(company_id,category)
    WHERE category NOT IN ('request','evolution') AND status NOT IN ('approved','rejected','failed','no_change');

-- +goose Down
DROP INDEX evolution_trial_slot;
DROP INDEX maintenance_open_incident;
ALTER TABLE companies DROP COLUMN evolution_enabled,DROP COLUMN evolution_base_commit,DROP COLUMN evolution_base_case_id,
    DROP COLUMN evolution_next_attempt_at,DROP COLUMN evolution_failures,DROP COLUMN evolution_latest_reason;
ALTER TABLE maintenance_cases DROP COLUMN is_evolution,DROP COLUMN reviewed_commit,DROP COLUMN trial_status,
    DROP COLUMN trial_reason,DROP COLUMN inspection_summary,DROP COLUMN trial_lease_id,DROP COLUMN trial_incarnation,DROP COLUMN trial_lease_until,
    DROP CONSTRAINT maintenance_cases_status_check,
    ADD CONSTRAINT maintenance_cases_status_check CHECK(status IN ('queued','verification_failed','candidate','approved','rejected'));
CREATE UNIQUE INDEX maintenance_open_incident ON maintenance_cases(company_id,category)
    WHERE category <> 'request' AND status NOT IN ('approved','rejected');
