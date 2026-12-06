// pattern: Imperative Shell
package kernel

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"polis/internal/core"
	"polis/internal/organization"
)

// CompanyDetails is the authorized organization projection used by product
// settings and the company switcher. It contains no provider credentials.
type CompanyDetails struct {
	UnlimitedTools    bool
	SelfEvolution     bool
	Mandate           string
	RuntimeConfigured bool
	ID                string
	Name              string
	WorkspaceRoot     string
	State             string
	Provider          string
	Model             string
	Effort            string
	Profile           string
	Roster            []organization.EmployeeDraft
}

// TXCreateCompanyWithOrganization creates the initial company roster in
// one transaction. It does not start a Mission or provider session.
func (k *Kernel) TXCreateCompanyWithOrganization(ctx context.Context, draft organization.CompanyDraft) (Scope, error) {
	return k.createCompanyWithOrganization(ctx, draft, "")
}

func (k *Kernel) createCompanyWithOrganization(ctx context.Context, draft organization.CompanyDraft, evolutionRequestID string) (Scope, error) {
	if err := organization.ValidateCompanyDraft(draft); err != nil {
		return Scope{}, core.Malformed
	}
	scope := Scope{company: draft.ID}
	tx, err := k.pool.Begin(ctx)
	if err != nil {
		return Scope{}, err
	}
	defer tx.Rollback(ctx)
	mandate := ""
	selfEvolution := evolutionRequestID != ""
	if selfEvolution {
		replay, err := checkSelfEvolutionProvision(ctx, tx, draft, evolutionRequestID)
		if err != nil {
			return Scope{}, err
		}
		if replay {
			return scope, nil
		}
		mandate = SelfEvolutionMandate
	}
	if _, err = tx.Exec(ctx, `INSERT INTO companies(id,name,workspace_root,state,self_evolution,mandate) VALUES($1,$2,$3,'active',$4,$5)`, draft.ID, strings.TrimSpace(draft.Name), strings.TrimSpace(draft.WorkspaceRoot), selfEvolution, mandate); err != nil {
		if isUniqueViolation(err) {
			return Scope{}, core.Conflict
		}
		return Scope{}, err
	}
	if err = k.guard(ctx, tx, scope, nil); err != nil {
		return Scope{}, err
	}
	if err = saveRoster(ctx, tx, draft); err != nil {
		return Scope{}, err
	}
	if selfEvolution {
		if _, err = tx.Exec(ctx, `INSERT INTO receipts(company_id,actor,key,fingerprint,result) VALUES($1,'local-owner',$2,$3,jsonb_build_object('id',$1::text,'status','created'))`, draft.ID, evolutionRequestID, selfEvolutionProvisionFingerprint(draft)); err != nil {
			return Scope{}, err
		}
	}
	if err = appendEvent(ctx, tx, scope, "company.created", struct {
		Name          string `json:"name"`
		WorkspaceRoot string `json:"workspace_root"`
	}{Name: strings.TrimSpace(draft.Name), WorkspaceRoot: strings.TrimSpace(draft.WorkspaceRoot)}); err != nil {
		return Scope{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Scope{}, err
	}
	return scope, nil
}

// CompanyDetails reads one company and its current roster without taking
// controller ownership or changing runtime state.
func (k *Kernel) CompanyDetails(ctx context.Context, companyID string) (CompanyDetails, error) {
	if !core.ValidID(companyID) {
		return CompanyDetails{}, core.Malformed
	}
	tx, err := k.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return CompanyDetails{}, err
	}
	defer tx.Rollback(ctx)
	details := CompanyDetails{}
	if err = tx.QueryRow(ctx, `SELECT id,name,workspace_root,state,provider,model,effort,profile,self_evolution,mandate,unlimited_tools,EXISTS(SELECT 1 FROM events WHERE company_id=$1 AND kind='runtime.settings.update') FROM companies WHERE id=$1`, companyID).Scan(&details.ID, &details.Name, &details.WorkspaceRoot, &details.State, &details.Provider, &details.Model, &details.Effort, &details.Profile, &details.SelfEvolution, &details.Mandate, &details.UnlimitedTools, &details.RuntimeConfigured); errors.Is(err, pgx.ErrNoRows) {
		return CompanyDetails{}, core.OutOfScope
	} else if err != nil {
		return CompanyDetails{}, err
	}
	rows, err := tx.Query(ctx, `SELECT id,display_name,role_name,model_profile,COALESCE(manager_id,''),standby FROM employees WHERE company_id=$1 AND enabled ORDER BY (id='emp-backend') DESC,id`, companyID)
	if err != nil {
		return CompanyDetails{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var employee organization.EmployeeDraft
		if err = rows.Scan(&employee.ID, &employee.DisplayName, &employee.Role, &employee.ModelProfile, &employee.ManagerID, &employee.Standby); err != nil {
			return CompanyDetails{}, err
		}
		details.Roster = append(details.Roster, employee)
	}
	if err = rows.Err(); err != nil {
		return CompanyDetails{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return CompanyDetails{}, err
	}
	return details, nil
}

// ListCompanyDetails returns companies in stable ID order for the group
// switcher. Archived companies remain visible so users can recover context.
func (k *Kernel) ListCompanyDetails(ctx context.Context) ([]CompanyDetails, error) {
	tx, err := k.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,name,workspace_root,state,provider,model,effort,profile,self_evolution,mandate,unlimited_tools FROM companies ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	companies := make([]CompanyDetails, 0)
	for rows.Next() {
		var company CompanyDetails
		if err = rows.Scan(&company.ID, &company.Name, &company.WorkspaceRoot, &company.State, &company.Provider, &company.Model, &company.Effort, &company.Profile, &company.SelfEvolution, &company.Mandate, &company.UnlimitedTools); err != nil {
			return nil, err
		}
		companies = append(companies, company)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	byID := make(map[string]*CompanyDetails, len(companies))
	for i := range companies {
		byID[companies[i].ID] = &companies[i]
	}
	staff, err := tx.Query(ctx, `SELECT company_id,id,display_name,role_name,model_profile,COALESCE(manager_id,''),standby FROM employees WHERE enabled ORDER BY company_id,(id='emp-backend') DESC,id`)
	if err != nil {
		return nil, err
	}
	defer staff.Close()
	for staff.Next() {
		var companyID string
		var member organization.EmployeeDraft
		if err := staff.Scan(&companyID, &member.ID, &member.DisplayName, &member.Role, &member.ModelProfile, &member.ManagerID, &member.Standby); err != nil {
			return nil, err
		}
		company := byID[companyID]
		company.Roster = append(company.Roster, member)
	}
	if err := staff.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return companies, nil
}

// TXUpdateCompanyWithOrganization saves the organization settings
// and active membership in one scoped transaction.
func (k *Kernel) TXUpdateCompanyWithOrganization(ctx context.Context, draft organization.CompanyDraft, key string) (Receipt, error) {
	if err := organization.ValidateCompanyDraft(draft); err != nil {
		return Receipt{}, core.Malformed
	}
	return k.TXWrite(ctx, Scope{company: draft.ID}, nil, key, "company.update", draft, func(tx pgx.Tx) (Receipt, error) {
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM companies WHERE id=$1", draft.ID).Scan(&state); errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, core.OutOfScope
		} else if err != nil {
			return Receipt{}, err
		} else if state == "archived" {
			return Receipt{}, core.Denied
		}
		if _, err := tx.Exec(ctx, "UPDATE companies SET name=$2,workspace_root=$3 WHERE id=$1", draft.ID, strings.TrimSpace(draft.Name), strings.TrimSpace(draft.WorkspaceRoot)); err != nil {
			return Receipt{}, err
		}
		if err := saveRoster(ctx, tx, draft); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: draft.ID, Status: "active"}, nil
	})
}

// TXArchiveCompany archives an idle company without deleting its history or
// artifacts. Active work must be stopped through the normal command path first.
func (k *Kernel) TXArchiveCompany(ctx context.Context, companyID, key string) (Receipt, error) {
	if !core.ValidID(companyID) {
		return Receipt{}, core.Malformed
	}
	return k.TXWrite(ctx, Scope{company: companyID}, nil, key, "company.archive", companyID, func(tx pgx.Tx) (Receipt, error) {
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM companies WHERE id=$1", companyID).Scan(&state); errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, core.OutOfScope
		} else if err != nil {
			return Receipt{}, err
		}
		if state == "archived" {
			return Receipt{ID: companyID, Status: "archived"}, nil
		}
		var activeMission bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM missions WHERE company_id=$1 AND state IN ('active','paused'))", companyID).Scan(&activeMission); err != nil {
			return Receipt{}, err
		}
		if activeMission {
			return Receipt{}, core.ConflictError{Reason: "company has an active mission", CurrentState: "active"}
		}
		var activeTrial bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM maintenance_cases WHERE company_id=$1 AND trial_status='testing' AND trial_lease_until>now())", companyID).Scan(&activeTrial); err != nil {
			return Receipt{}, err
		}
		if activeTrial {
			return Receipt{}, core.ConflictError{Reason: "候选版本正在试运行。", CurrentState: "testing"}
		}
		if _, err := tx.Exec(ctx, "UPDATE companies SET state='archived' WHERE id=$1", companyID); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: companyID, Status: "archived"}, nil
	})
}

// TXUpdateRuntimeSettings persists desired non-secret runtime configuration.
// The active WorkerAdapter is not restarted implicitly; callers observe the
// resulting restart_required state through the settings projection.
func (k *Kernel) TXUpdateRuntimeSettings(ctx context.Context, companyID, providerName, model, effort, profile, key string) (Receipt, error) {
	if !core.ValidID(companyID) || strings.TrimSpace(providerName) == "" || strings.TrimSpace(model) == "" || strings.TrimSpace(effort) == "" || strings.TrimSpace(profile) == "" {
		return Receipt{}, core.Malformed
	}
	return k.TXWrite(ctx, Scope{company: companyID}, nil, key, "runtime.settings.update", struct {
		Provider string
		Model    string
		Effort   string
		Profile  string
	}{providerName, model, effort, profile}, func(tx pgx.Tx) (Receipt, error) {
		var state string
		if err := tx.QueryRow(ctx, "SELECT state FROM companies WHERE id=$1", companyID).Scan(&state); errors.Is(err, pgx.ErrNoRows) {
			return Receipt{}, core.OutOfScope
		} else if err != nil {
			return Receipt{}, err
		} else if state == "archived" {
			return Receipt{}, core.Denied
		}
		if _, err := tx.Exec(ctx, `UPDATE companies SET provider=$2,model=$3,effort=$4,profile=$5 WHERE id=$1`, companyID, strings.TrimSpace(providerName), strings.TrimSpace(model), strings.TrimSpace(effort), strings.TrimSpace(profile)); err != nil {
			return Receipt{}, err
		}
		return Receipt{ID: companyID, Status: "restart_required"}, nil
	})
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func saveRoster(ctx context.Context, tx pgx.Tx, draft organization.CompanyDraft) error {
	if draft.UnlimitedTools != nil {
		if _, err := tx.Exec(ctx, "UPDATE companies SET unlimited_tools=$2 WHERE id=$1", draft.ID, *draft.UnlimitedTools); err != nil {
			return err
		}
	}
	ids := make([]string, 0, len(draft.Roster))
	for _, employee := range draft.Roster {
		ids = append(ids, employee.ID)
		if !employee.Standby {
			_, err := tx.Exec(ctx, `UPDATE tasks t SET state='ready' FROM missions m, employees e WHERE t.company_id=$1 AND t.owner=$2 AND t.kind='compat' AND t.state='blocked' AND m.company_id=t.company_id AND m.id=t.mission_id AND m.state='active' AND e.company_id=t.company_id AND e.id=t.owner AND (NOT e.enabled OR e.standby)`, draft.ID, employee.ID)
			if err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO employees(company_id,id,display_name,role_name,model_profile,manager_id,standby,enabled)
VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,true)
ON CONFLICT(company_id,id) DO UPDATE SET display_name=excluded.display_name,role_name=excluded.role_name,model_profile=excluded.model_profile,manager_id=excluded.manager_id,standby=excluded.standby,enabled=true`,
			draft.ID, employee.ID, strings.TrimSpace(employee.DisplayName), strings.TrimSpace(employee.Role), strings.TrimSpace(employee.ModelProfile), employee.ManagerID, employee.Standby)
		if err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, "UPDATE employees SET enabled=false,manager_id=NULL WHERE company_id=$1 AND enabled AND NOT(id=ANY($2::text[]))", draft.ID, ids)
	return err
}

func (k *Kernel) ActiveMissionID(ctx context.Context, company string) (string, error) {
	var id string
	err := k.pool.QueryRow(ctx, "SELECT id FROM missions WHERE company_id=$1 AND state='active'", company).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}
