-- +goose Up
ALTER TABLE companies ADD COLUMN maintenance_automation_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE maintenance_cases
    DROP CONSTRAINT maintenance_cases_status_check,
    ADD CONSTRAINT maintenance_cases_status_check CHECK(status IN ('queued','verification_failed','candidate','approved','rejected')),
    ADD COLUMN auto_attempt_status text NOT NULL DEFAULT '' CHECK(auto_attempt_status IN ('','claimed','started','failed','deferred')),
    ADD COLUMN auto_attempt_reason text NOT NULL DEFAULT '',
    ADD COLUMN auto_attempt_at timestamptz,
    ADD COLUMN auto_quota_day date,
    ADD COLUMN auto_request_id text NOT NULL DEFAULT '',
    ADD COLUMN auto_lease_id text NOT NULL DEFAULT '',
    ADD COLUMN auto_incarnation text NOT NULL DEFAULT '',
    ADD COLUMN auto_lease_until timestamptz;
DROP INDEX maintenance_open_incident;
CREATE UNIQUE INDEX maintenance_open_incident ON maintenance_cases(company_id,category)
    WHERE category <> 'request' AND status NOT IN ('approved','rejected');
CREATE UNIQUE INDEX maintenance_daily_dispatch ON maintenance_cases(company_id,auto_quota_day)
    WHERE auto_quota_day IS NOT NULL;
CREATE UNIQUE INDEX maintenance_company_dispatch_lease ON maintenance_cases(company_id)
    WHERE auto_attempt_status='claimed';

-- +goose Down
DROP INDEX maintenance_company_dispatch_lease;
DROP INDEX maintenance_daily_dispatch;
DROP INDEX maintenance_open_incident;
ALTER TABLE maintenance_cases
    DROP CONSTRAINT maintenance_cases_status_check,
    ADD CONSTRAINT maintenance_cases_status_check CHECK(status IN ('queued','verification_failed','candidate','approved')),
    DROP COLUMN auto_attempt_status,DROP COLUMN auto_attempt_reason,DROP COLUMN auto_attempt_at,
    DROP COLUMN auto_quota_day,DROP COLUMN auto_request_id,DROP COLUMN auto_lease_id,
    DROP COLUMN auto_incarnation,DROP COLUMN auto_lease_until;
CREATE UNIQUE INDEX maintenance_open_incident ON maintenance_cases(company_id,category)
    WHERE category <> 'request' AND status <> 'approved';
ALTER TABLE companies DROP COLUMN maintenance_automation_enabled;
