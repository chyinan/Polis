package kernel

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
)

type EvolutionState struct {
	Enabled       bool       `json:"enabled"`
	BaseCommit    string     `json:"baseCommit"`
	BaseCaseID    string     `json:"baseCaseId"`
	PendingCaseID string     `json:"pendingCaseId"`
	NextAttemptAt *time.Time `json:"nextAttemptAt"`
	Failures      int        `json:"failures"`
	LatestReason  string     `json:"latestReason"`
}

type EvolutionTrial struct {
	CaseID          string `json:"caseId"`
	BaseCommit      string `json:"baseCommit"`
	CandidateCommit string `json:"candidateCommit"`
	LeaseID         string `json:"leaseId"`
	Revision        int64  `json:"revision"`
}

const evolutionStateSQL = `SELECT co.evolution_enabled, co.evolution_base_commit, COALESCE(co.evolution_base_case_id,''),
COALESCE((SELECT id FROM maintenance_cases WHERE company_id=co.id AND is_evolution AND status='approved'
AND trial_status IN ('','testing') ORDER BY (trial_status='testing') DESC,created_at,id LIMIT 1),''),
co.evolution_next_attempt_at,co.evolution_failures,co.evolution_latest_reason
FROM companies co WHERE co.id=$1 AND co.state='active' AND co.self_evolution`

func scanEvolution(row pgx.Row) (EvolutionState, error) {
	var s EvolutionState
	err := row.Scan(&s.Enabled, &s.BaseCommit, &s.BaseCaseID, &s.PendingCaseID, &s.NextAttemptAt, &s.Failures, &s.LatestReason)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, core.OutOfScope
	}
	return s, err
}

func (k *Kernel) GetEvolution(ctx context.Context, companyID string) (EvolutionState, error) {
	return scanEvolution(k.pool.QueryRow(ctx, evolutionStateSQL, companyID))
}

func hasEvolutionTeam(ctx context.Context, tx pgx.Tx, companyID, employeeID string) (bool, error) {
	var ready bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM employees e JOIN employees boss
ON boss.company_id=e.company_id AND boss.id=e.manager_id AND boss.enabled AND boss.id<>e.id
WHERE e.company_id=$1 AND e.enabled AND NOT e.standby AND ($2='' OR e.id=$2))`, companyID, employeeID).Scan(&ready)
	return ready, err
}

// Only the first opt-in selects a registered source baseline. Later generations
// advance through a successful trial, never from a historical approval alone.
func (k *Kernel) SetEvolution(ctx context.Context, companyID string, enabled bool, baseCommit, requestID string) (EvolutionState, error) {
	_, err := k.TXWrite(ctx, Scope{companyID}, nil, requestID, "maintenance.evolution.update", enabled, func(tx pgx.Tx) (Receipt, error) {
		status := "paused"
		if enabled {
			state, err := scanEvolution(tx.QueryRow(ctx, evolutionStateSQL, companyID))
			if err != nil {
				return Receipt{}, err
			}
			if state.BaseCommit != "" {
				baseCommit = state.BaseCommit
			}
			if !maintenanceCommitID.MatchString(baseCommit) {
				return Receipt{}, core.Malformed
			}
			ready, err := hasEvolutionTeam(ctx, tx, companyID, "")
			if err != nil {
				return Receipt{}, err
			}
			if !ready {
				return Receipt{}, core.ConflictError{CurrentState: "manager_unavailable", Reason: "为参与执行的员工指定直属负责人后可开启持续进化。"}
			}
			status = "enabled"
			_, err = tx.Exec(ctx, `UPDATE companies SET evolution_enabled=true,maintenance_automation_enabled=false,
evolution_base_commit=$2,evolution_next_attempt_at=NULL,evolution_latest_reason='' WHERE id=$1`, companyID, baseCommit)
			if err != nil {
				return Receipt{}, err
			}
		} else {
			_, err := tx.Exec(ctx, `UPDATE companies SET evolution_enabled=false,evolution_latest_reason='paused' WHERE id=$1`, companyID)
			if err != nil {
				return Receipt{}, err
			}
			// Invalidate an in-flight trial even if the operator resumes before the old callback arrives.
			_, err = tx.Exec(ctx, `UPDATE maintenance_cases SET trial_status='',trial_lease_id='',trial_lease_until=NULL,
trial_reason='paused',updated_at=now() WHERE company_id=$1 AND trial_status='testing'`, companyID)
			if err != nil {
				return Receipt{}, err
			}
		}
		return Receipt{ID: companyID, Status: status}, nil
	})
	if err != nil {
		return EvolutionState{}, err
	}
	return k.GetEvolution(ctx, companyID)
}

// The cooldown applies to all work after errors, and just idle exploration
// after a successful promotion or a search that found no justified change.
func evolutionCooldown(ctx context.Context, tx pgx.Tx, companyID, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE companies SET evolution_latest_reason=$2,
evolution_failures=CASE WHEN $2 IN ('promoted','no_change') THEN 0 ELSE least(evolution_failures+1,1000) END,
evolution_next_attempt_at=now()+CASE WHEN $2='promoted' THEN interval '5 minutes'
 WHEN $2='no_change' THEN interval '30 minutes'
 ELSE interval '1 minute' * least(30, 1 << least(evolution_failures,5)) END WHERE id=$1`, companyID, reason)
	return err
}

func (k *Kernel) ClaimEvolutionTrial(ctx context.Context, companyID string) (*EvolutionTrial, error) {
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
	if err != nil || !state.Enabled || state.PendingCaseID == "" {
		return nil, err
	}
	if state.Failures > 0 && state.NextAttemptAt != nil && time.Now().Before(*state.NextAttemptAt) {
		return nil, nil
	}
	trial := EvolutionTrial{CaseID: state.PendingCaseID, LeaseID: newID()}
	err = tx.QueryRow(ctx, `UPDATE maintenance_cases SET trial_status='testing',trial_lease_id=$3,
trial_incarnation=$4,trial_lease_until=now()+interval '30 minutes',trial_reason='',updated_at=now()
WHERE company_id=$1 AND id=$2 AND status='approved' AND is_evolution AND passed AND reviewed_commit=candidate_commit
AND (trial_status='' OR (trial_status='testing' AND (trial_incarnation<>$4 OR trial_lease_until<=now())))
RETURNING base_commit,candidate_commit,revision`, companyID, trial.CaseID, trial.LeaseID, k.incarnation).
		Scan(&trial.BaseCommit, &trial.CandidateCommit, &trial.Revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if trial.BaseCommit != state.BaseCommit {
		if _, err = tx.Exec(ctx, "UPDATE maintenance_cases SET trial_status='failed',trial_reason='stale_base' WHERE company_id=$1 AND id=$2", companyID, trial.CaseID); err != nil {
			return nil, err
		}
		if err = evolutionCooldown(ctx, tx, companyID, "stale_base"); err != nil {
			return nil, err
		}
		if err = appendEvent(ctx, tx, scope, "maintenance.trial.failed", Receipt{ID: trial.CaseID, Status: "stale_base"}); err != nil {
			return nil, err
		}
		return nil, tx.Commit(ctx)
	}
	if err = appendEvent(ctx, tx, scope, "maintenance.trial.start", Receipt{ID: trial.CaseID, Status: "testing", Revision: trial.Revision}); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &trial, nil
}

func (k *Kernel) FinishEvolutionTrial(ctx context.Context, companyID, caseID, candidateCommit, leaseID string, passed bool, reason string) (EvolutionState, error) {
	if !core.ValidID(caseID) || !core.ValidID(leaseID) || !maintenanceCommitID.MatchString(candidateCommit) {
		return EvolutionState{}, core.Malformed
	}
	status := "failed"
	// reason may be "code: detail"; classification and cooldown use the code,
	// trial_reason keeps the full text so the operator sees the cause.
	code, _, _ := strings.Cut(reason, ":")
	if passed {
		status, reason, code = "promoted", "promoted", "promoted"
	} else {
		switch code {
		case "trial_setup_unavailable", "verifier_unavailable", "repository_unavailable", "trial_database_failed", "trial_cleanup_failed", "trial_timeout", "trial_proxy_failed", "trial_source_failed", "paused":
			// Infrastructure outages leave this same approved SHA at the head of
			// the queue. The persisted cooldown also applies after a restart.
			status = "retry"
		case "trial_failed", "trial_build_failed", "trial_migration_failed", "trial_health_failed",
			"ineligible_change", "insufficient_regression_evidence", "insufficient_verification_coverage", "evidence_mismatch",
			"trial_workload_failed", "trial_approval_failed", "trial_scope_failed", "stale_base":
		default:
			reason, code = "trial_failed", "trial_failed"
		}
	}
	_, err := k.TXWrite(ctx, Scope{companyID}, nil, "trial-"+leaseID, "maintenance.trial."+status, []string{caseID, candidateCommit, reason}, func(tx pgx.Tx) (Receipt, error) {
		tag, err := tx.Exec(ctx, `UPDATE maintenance_cases c SET trial_status=CASE WHEN $6='retry' THEN '' ELSE $6 END,trial_reason=$7,trial_lease_until=NULL,updated_at=now()
FROM companies co WHERE co.id=$1 AND co.evolution_enabled AND c.company_id=co.id AND c.id=$2 AND c.candidate_commit=$3
AND c.status='approved' AND c.is_evolution AND c.passed AND c.reviewed_commit=c.candidate_commit
AND co.evolution_base_commit=c.base_commit AND c.trial_lease_id=$4 AND c.trial_incarnation=$5 AND c.trial_status='testing'`,
			companyID, caseID, candidateCommit, leaseID, k.incarnation, status, reason)
		if err != nil {
			return Receipt{}, err
		}
		if tag.RowsAffected() != 1 {
			return Receipt{}, core.Conflict
		}
		if passed {
			if _, err = tx.Exec(ctx, "UPDATE companies SET evolution_base_commit=$2,evolution_base_case_id=$3 WHERE id=$1", companyID, candidateCommit, caseID); err != nil {
				return Receipt{}, err
			}
			if err = applyEvolutionGuidance(ctx, tx, companyID, caseID); err != nil {
				return Receipt{}, err
			}
		}
		// Infrastructure retries say nothing about the employee's work.
		if status != "retry" {
			rememberEvolutionOutcome(ctx, tx, companyID, caseID, "trial_"+status, reason+" "+candidateCommit)
		}
		if err = evolutionCooldown(ctx, tx, companyID, code); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: caseID, Status: status}, nil
	})
	if err != nil {
		return EvolutionState{}, err
	}
	return k.GetEvolution(ctx, companyID)
}
