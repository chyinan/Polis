package kernel

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

type MaintenanceAutomationPolicy struct {
	Enabled         bool       `json:"enabled"`
	LatestCaseID    string     `json:"latestCaseId,omitempty"`
	LatestState     string     `json:"latestState,omitempty"`
	LatestMessage   string     `json:"latestMessage,omitempty"`
	LatestAttemptAt *time.Time `json:"latestAttemptAt,omitempty"`
}

type MaintenanceAutomationClaim struct {
	Evolution      bool
	CaseID         string
	RequestID      string
	LeaseID        string
	HasPriorWorker bool
}

func (k *Kernel) GetMaintenanceAutomation(ctx context.Context, companyID string) (MaintenanceAutomationPolicy, error) {
	var policy MaintenanceAutomationPolicy
	err := k.pool.QueryRow(ctx, `SELECT co.maintenance_automation_enabled,COALESCE(a.id,''),COALESCE(a.auto_attempt_status,''),
COALESCE(a.auto_attempt_reason,''),a.auto_attempt_at FROM companies co LEFT JOIN LATERAL
(SELECT id,auto_attempt_status,auto_attempt_reason,auto_attempt_at FROM maintenance_cases
 WHERE company_id=co.id AND auto_attempt_at IS NOT NULL ORDER BY auto_attempt_at DESC,id LIMIT 1) a ON true WHERE co.id=$1 AND co.self_evolution AND co.state='active'`, companyID).
		Scan(&policy.Enabled, &policy.LatestCaseID, &policy.LatestState, &policy.LatestMessage, &policy.LatestAttemptAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MaintenanceAutomationPolicy{}, core.OutOfScope
	}
	return policy, err
}

func (k *Kernel) SetMaintenanceAutomation(ctx context.Context, companyID string, enabled bool, requestID string) (MaintenanceAutomationPolicy, error) {
	_, err := k.TXWrite(ctx, Scope{companyID}, nil, requestID, "maintenance.automation.update", enabled, func(tx pgx.Tx) (Receipt, error) {
		tag, err := tx.Exec(ctx, "UPDATE companies SET maintenance_automation_enabled=$2 WHERE id=$1 AND state='active' AND (NOT $2 OR NOT evolution_enabled)", companyID, enabled)
		if err != nil {
			return Receipt{}, err
		}
		if tag.RowsAffected() != 1 {
			return Receipt{}, core.Conflict
		}
		status := "disabled"
		if enabled {
			status = "enabled"
		}
		return Receipt{ID: companyID, Status: status}, nil
	})
	if err != nil {
		return MaintenanceAutomationPolicy{}, err
	}
	return k.GetMaintenanceAutomation(ctx, companyID)
}

func (k *Kernel) ListMaintenanceAutomationCompanies(ctx context.Context) ([]string, error) {
	rows, err := k.pool.Query(ctx, "SELECT id FROM companies WHERE state='active' AND self_evolution AND (maintenance_automation_enabled OR evolution_enabled) ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Daily dispatch and continuous evolution share one dispatch lease. Only daily
// dispatch consumes a UTC-day slot.
func (k *Kernel) ClaimAutomaticMaintenance(ctx context.Context, companyID string) (*MaintenanceAutomationClaim, error) {
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	scope := Scope{companyID}
	if err = k.guard(ctx, tx, scope, nil); err != nil {
		return nil, err
	}
	state, err := scanEvolution(tx.QueryRow(ctx, evolutionStateSQL, companyID))
	if errors.Is(err, core.OutOfScope) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if state.Enabled {
		ready, err := prepareEvolutionDispatch(ctx, tx, scope, state)
		if err != nil {
			return nil, err
		}
		if !ready {
			return nil, tx.Commit(ctx)
		}
	}
	var claim MaintenanceAutomationClaim
	err = tx.QueryRow(ctx, `SELECT c.id,COALESCE(NULLIF(c.auto_request_id,''),'auto-'||c.id),
CASE WHEN c.auto_attempt_status='claimed' THEN c.is_evolution ELSE co.evolution_enabled END,
EXISTS(SELECT 1 FROM tasks t JOIN worker_sessions s ON s.company_id=t.company_id AND s.task_id=t.id
 WHERE t.company_id=c.company_id AND t.mission_id=c.mission_id AND t.kind='compat')
FROM maintenance_cases c JOIN companies co ON co.id=c.company_id
LEFT JOIN missions m ON m.company_id=c.company_id AND m.id=c.mission_id
WHERE c.company_id=$1 AND co.state='active' AND co.self_evolution AND (co.maintenance_automation_enabled OR co.evolution_enabled)
AND (co.evolution_enabled OR NOT c.is_evolution) AND (
 (c.auto_attempt_status='claimed' AND (c.auto_incarnation<>$2 OR c.auto_lease_until<=now()))
 OR ((c.auto_attempt_status IN ('','deferred') OR (co.evolution_enabled AND c.auto_attempt_status='failed')) AND c.status='queued'
     AND (c.category='request' OR c.occurrences>=2 OR (co.evolution_enabled AND c.category='evolution'))
     AND (c.mission_id IS NULL OR (m.state='draft' AND (NOT co.evolution_enabled OR c.base_commit=co.evolution_base_commit)))
     AND NOT EXISTS(SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))
     AND NOT EXISTS(SELECT 1 FROM maintenance_cases WHERE company_id=$1
                    AND (auto_attempt_status='claimed' OR (NOT co.evolution_enabled AND auto_quota_day=(now() AT TIME ZONE 'UTC')::date)))))
ORDER BY (c.auto_attempt_status='claimed') DESC,(co.evolution_enabled AND c.category='request') DESC,
(c.category='evolution'),c.created_at,c.id LIMIT 1`, companyID, k.incarnation).
		Scan(&claim.CaseID, &claim.RequestID, &claim.Evolution, &claim.HasPriorWorker)
	if errors.Is(err, pgx.ErrNoRows) {
		if !state.Enabled || (state.NextAttemptAt != nil && time.Now().Before(*state.NextAttemptAt)) {
			return nil, nil
		}
		claim.CaseID, err = createEvolutionInspection(ctx, tx, scope)
		if err == nil && claim.CaseID == "" {
			return nil, nil
		}
		claim.RequestID = "auto-" + claim.CaseID
		claim.Evolution = true
	}
	if err != nil {
		return nil, err
	}
	claim.LeaseID = newID()
	_, err = tx.Exec(ctx, `UPDATE maintenance_cases SET auto_attempt_status='claimed',auto_attempt_reason='',auto_attempt_at=now(),
auto_quota_day=CASE WHEN $6 THEN NULL ELSE (now() AT TIME ZONE 'UTC')::date END,is_evolution=$6,auto_request_id=$3,auto_lease_id=$4,auto_incarnation=$5,
auto_lease_until=now()+interval '5 minutes',updated_at=now() WHERE company_id=$1 AND id=$2`,
		companyID, claim.CaseID, claim.RequestID, claim.LeaseID, k.incarnation, claim.Evolution)
	if err != nil {
		return nil, err
	}
	if err = appendEvent(ctx, tx, scope, "maintenance.automation.claim", Receipt{ID: claim.CaseID, Status: "claimed"}); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &claim, nil
}

// Finishing never forwards provider or process diagnostics into the queue. Dispatch
// records only known operational reasons while the original receipts retain their detail.
func (k *Kernel) FinishAutomaticMaintenance(ctx context.Context, companyID string, claim MaintenanceAutomationClaim, outcome, reason string) error {
	if !core.ValidID(claim.CaseID) || !core.ValidID(claim.RequestID) || !core.ValidID(claim.LeaseID) {
		return core.Malformed
	}
	switch outcome {
	case "started", "failed", "deferred":
	default:
		return core.Malformed
	}
	switch reason {
	case "started", "worker_already_started", "occupied", "provider_unavailable", "verifier_unavailable", "repository_unavailable", "employee_unavailable", "dispatch_timeout", "dispatch_failed", "manager_unavailable", "paused", "trial_setup_unavailable":
	default:
		reason = outcome
	}
	_, err := k.TXWrite(ctx, Scope{companyID}, nil, "auto-finish-"+claim.LeaseID, "maintenance.automation.finish",
		[]string{claim.CaseID, claim.RequestID, outcome, reason}, func(tx pgx.Tx) (Receipt, error) {
			tag, err := tx.Exec(ctx, `UPDATE maintenance_cases SET auto_attempt_status=$6,auto_attempt_reason=$7,auto_attempt_at=now(),
auto_quota_day=CASE WHEN is_evolution OR $6='deferred' THEN NULL ELSE (now() AT TIME ZONE 'UTC')::date END,
auto_lease_until=NULL,updated_at=now() WHERE company_id=$1 AND id=$2 AND auto_request_id=$3
AND auto_lease_id=$4 AND auto_incarnation=$5 AND auto_attempt_status='claimed' AND is_evolution=$8`,
				companyID, claim.CaseID, claim.RequestID, claim.LeaseID, k.incarnation, outcome, reason, claim.Evolution)
			if err != nil {
				return Receipt{}, err
			}
			if tag.RowsAffected() != 1 {
				return Receipt{}, core.Conflict
			}
			if claim.Evolution && outcome == "failed" {
				if err = evolutionCooldown(ctx, tx, companyID, reason); err != nil {
					return Receipt{}, err
				}
			}
			return Receipt{ID: claim.CaseID, Status: outcome}, nil
		})
	return err
}
