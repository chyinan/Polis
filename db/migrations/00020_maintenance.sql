-- +goose Up
CREATE TABLE maintenance_cases (
    company_id text NOT NULL REFERENCES companies(id),
    id text NOT NULL,
    title text NOT NULL,
    description text NOT NULL,
    category text NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','verification_failed','candidate','approved')),
    occurrences bigint NOT NULL DEFAULT 1 CHECK (occurrences > 0),
    last_observation_id text,
    mission_id text,
    employee_id text,
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    base_commit text NOT NULL DEFAULT '',
    candidate_commit text NOT NULL DEFAULT '',
    diff text NOT NULL DEFAULT '',
    test_evidence text NOT NULL DEFAULT '',
    passed boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id,id),
    UNIQUE (company_id,mission_id),
    FOREIGN KEY (company_id,mission_id) REFERENCES missions(company_id,id),
    FOREIGN KEY (company_id,employee_id) REFERENCES employees(company_id,id),
    FOREIGN KEY (company_id,last_observation_id) REFERENCES worker_observations(company_id,id),
    CHECK ((mission_id IS NULL) = (employee_id IS NULL)),
    CHECK (status NOT IN ('candidate','approved') OR
           (passed AND mission_id IS NOT NULL AND candidate_commit <> '' AND base_commit <> candidate_commit AND test_evidence <> ''))
);
CREATE UNIQUE INDEX maintenance_open_incident ON maintenance_cases(company_id,category)
    WHERE category <> 'request' AND status <> 'approved';

-- +goose Down
DROP TABLE maintenance_cases;
