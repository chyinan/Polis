package kernel

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/organization"
)

const SelfEvolutionMandate = "维护并改进 Polis 自身的 Harness、运行时和工作台。根据需求和运行证据修复问题，在隔离环境中验证改动，并提交候选版本供审查。"

func (k *Kernel) GetSelfEvolutionCompanyID(ctx context.Context) (string, error) {
	var id string
	err := k.pool.QueryRow(ctx, "SELECT id FROM companies WHERE self_evolution AND state='active'").Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (k *Kernel) RequireSelfEvolutionCompany(ctx context.Context, companyID string) error {
	return requireSelfEvolutionCompany(ctx, k.pool, companyID)
}

func requireSelfEvolutionCompany(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, companyID string) error {
	var owner bool
	err := q.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM companies WHERE id=$1 AND self_evolution AND state='active')", companyID).Scan(&owner)
	if err == nil && !owner {
		return core.OutOfScope
	}
	return err
}

// Provision creates a new company and its roster in one transaction. The ordinary
// organization command does not accept a company role or change the group mandate.
func (k *Kernel) ProvisionSelfEvolutionCompany(ctx context.Context, draft organization.CompanyDraft, requestID string) (Scope, error) {
	if !core.ValidID(requestID) {
		return Scope{}, core.Malformed
	}
	return k.createCompanyWithOrganization(ctx, draft, requestID)
}

func selfEvolutionProvisionFingerprint(draft organization.CompanyDraft) string {
	return fingerprint(struct {
		Operation string
		Draft     organization.CompanyDraft
	}{"company.self_evolution.provision", draft})
}

func checkSelfEvolutionProvision(ctx context.Context, tx pgx.Tx, draft organization.CompanyDraft, key string) (bool, error) {
	// Provisioning is rare. Serialize this name check against concurrent ordinary
	// company creation and renames without changing their normal transactions.
	if _, err := tx.Exec(ctx, "LOCK TABLE companies IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return false, err
	}
	var id, previous string
	err := tx.QueryRow(ctx, `SELECT co.id,COALESCE(r.fingerprint,'') FROM companies co LEFT JOIN receipts r ON
r.company_id=co.id AND r.actor='local-owner' AND r.key=$1 WHERE co.self_evolution AND co.state='active'`, key).Scan(&id, &previous)
	if err == nil {
		if id == draft.ID && previous == selfEvolutionProvisionFingerprint(draft) {
			return true, nil
		}
		return false, core.ConflictError{CurrentState: "owner_exists", Reason: "The group already has an active self-evolution company."}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var taken bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM companies WHERE id=$1 OR (lower(btrim(name))=lower($2) AND (state='active' OR NOT self_evolution)))`, draft.ID, strings.TrimSpace(draft.Name)).Scan(&taken)
	if err != nil {
		return false, err
	}
	if taken {
		return false, core.ConflictError{CurrentState: "company_exists", Reason: "A company with that name or ID already exists. Choose a new company name and ID."}
	}
	return false, nil
}
