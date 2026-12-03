package kernel

import (
	"context"

	"github.com/jackc/pgx/v5"
	"polis/internal/core"
	"polis/internal/taskvalidation"
)

// PrepareMaintenanceMission publishes the new draft and its repository/employee
// binding together. A concurrent ordinary start must observe both or neither.
func (k *Kernel) PrepareMaintenanceMission(ctx context.Context, companyID, caseID, employeeID, baseCommit, requestID string) (MaintenanceCase, error) {
	if !core.ValidID(companyID) || !core.ValidID(caseID) || !core.ValidID(employeeID) || !maintenanceCommitID.MatchString(baseCommit) {
		return MaintenanceCase{}, core.Malformed
	}
	scope := k.LocalScope(companyID)
	_, err := k.TXWrite(ctx, scope, nil, requestID, "maintenance.mission.prepare", []string{caseID, employeeID, baseCommit}, func(tx pgx.Tx) (Receipt, error) {
		repair, err := scanMaintenanceCase(tx.QueryRow(ctx, maintenanceSelect+" WHERE c.company_id=$1 AND c.id=$2", companyID, caseID))
		if err != nil {
			return Receipt{}, err
		}
		if repair.MissionID != "" {
			if repair.EmployeeID != employeeID || repair.Evidence.BaseCommit != baseCommit {
				return Receipt{}, core.Conflict
			}
			return Receipt{ID: caseID, Status: repair.Status}, nil
		}
		goal := "Repair maintenance case " + caseID + ": " + repair.Title
		// The envelope enables the existing product worker. Only repository
		// verification can persist a reviewable repair candidate.
		contract := taskvalidation.AcceptanceContract{Revision: taskvalidation.AcceptanceContractRevision, RequiredText: []string{"Maintenance check recorded"}}
		draft, err := insertMissionGoal(ctx, tx, scope, repair.Title, goal, &contract)
		if err != nil {
			return Receipt{}, err
		}
		return bindMaintenanceMissionTx(ctx, tx, companyID, caseID, draft.ID, employeeID, baseCommit)
	})
	if err != nil {
		return MaintenanceCase{}, err
	}
	return k.GetMaintenanceCase(ctx, companyID, caseID)
}
