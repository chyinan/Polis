package workbench

import (
	"net/http"

	"polis/internal/control"
	"polis/internal/core"
)

func serveMaintenance(service control.CommandService, path parsedPath, response http.ResponseWriter, request *http.Request) {
	maintenance, ok := service.(control.MaintenanceService)
	if !ok {
		writeError(response, http.StatusNotImplemented, "maintenance service is unavailable")
		return
	}
	ctx := request.Context()
	var result any
	var err error
	status := http.StatusOK
	switch {
	case path.endpoint == "maintenance" && request.Method == http.MethodGet:
		result, err = maintenance.ListMaintenance(ctx, path.companyID)
	case path.endpoint == "maintenance.case" && request.Method == http.MethodGet:
		result, err = maintenance.GetMaintenance(ctx, path.companyID, path.resourceID)
	case (path.endpoint == "maintenance.auto-dispatch" || path.endpoint == "maintenance.evolution") && request.Method == http.MethodPost:
		var input struct {
			Enabled   *bool  `json:"enabled"`
			RequestID string `json:"requestId"`
		}
		if err = decodeJSON(response, request, &input); err != nil {
			status = http.StatusBadRequest
		} else if input.Enabled == nil {
			err = core.Malformed
		} else if path.endpoint == "maintenance.evolution" {
			result, err = maintenance.SetEvolution(ctx, path.companyID, *input.Enabled, input.RequestID)
		} else {
			result, err = maintenance.SetMaintenanceAutoDispatch(ctx, path.companyID, *input.Enabled, input.RequestID)
		}
	case path.endpoint == "maintenance" && request.Method == http.MethodPost:
		var input struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			RequestID   string `json:"requestId"`
		}
		if err = decodeJSON(response, request, &input); err == nil {
			result, err = maintenance.CreateMaintenance(ctx, path.companyID, input.Title, input.Description, input.RequestID)
			status = http.StatusCreated
		} else {
			status = http.StatusBadRequest
		}
	case path.endpoint == "maintenance.start" && request.Method == http.MethodPost:
		var input struct {
			RequestID string `json:"requestId"`
		}
		if err = decodeJSON(response, request, &input); err == nil {
			result, err = maintenance.StartMaintenance(ctx, path.companyID, path.resourceID, input.RequestID)
		} else {
			status = http.StatusBadRequest
		}
	case (path.endpoint == "maintenance.approve" || path.endpoint == "maintenance.reject") && request.Method == http.MethodPost:
		var input struct {
			CandidateCommit string `json:"candidateCommit"`
			RequestID       string `json:"requestId"`
		}
		if err = decodeJSON(response, request, &input); err == nil {
			decide := maintenance.ApproveMaintenance
			if path.endpoint == "maintenance.reject" {
				decide = maintenance.RejectMaintenance
			}
			result, err = decide(ctx, path.companyID, path.resourceID, input.CandidateCommit, input.RequestID)
		} else {
			status = http.StatusBadRequest
		}
	default:
		writeError(response, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if err != nil {
		if status != http.StatusBadRequest {
			status = commandStatus(err)
		}
		writeCommandErrorForTarget(response, status, path.companyID, path.resourceID, "maintenance", err)
		return
	}
	writeJSON(response, status, result)
}
