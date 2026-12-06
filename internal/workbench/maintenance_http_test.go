package workbench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"polis/internal/control"
	"polis/internal/core"
	"polis/internal/desktop"
	"polis/internal/kernel"
)

type maintenanceApprovalStub struct {
	fakeCommandService
	control.MaintenanceService
	companyID, caseID, commit, requestID string
}

func (s *maintenanceApprovalStub) ApproveMaintenance(_ context.Context, companyID, caseID, candidateCommit, requestID string) (kernel.MaintenanceCase, error) {
	s.companyID, s.caseID, s.commit, s.requestID = companyID, caseID, candidateCommit, requestID
	return kernel.MaintenanceCase{}, core.Conflict
}

func (s *maintenanceApprovalStub) SetEvolution(_ context.Context, companyID string, enabled bool, requestID string) (kernel.EvolutionState, error) {
	s.companyID, s.requestID = companyID, requestID
	return kernel.EvolutionState{Enabled: enabled}, nil
}

func TestEvolutionToggleRequiresSessionAndExplicitState(t *testing.T) {
	service := new(maintenanceApprovalStub)
	handler := desktop.Middleware("operator", NewHandler(fakeReadModel{}, service))
	for _, tt := range []struct {
		token, body string
		code        int
	}{
		{"", `{"requestId":"start","enabled":true}`, 401},
		{"operator", `{"requestId":"start"}`, 400},
		{"operator", `{"requestId":"start","enabled":true,"baseCommit":"override"}`, 400},
		{"operator", `{"requestId":"start","enabled":true}`, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/workbench/companies/team/maintenance/evolution", strings.NewReader(tt.body))
		r.Header.Set("X-Polis-Desktop-Token", tt.token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tt.code {
			t.Fatalf("%s: HTTP %d, %s", tt.body, w.Code, w.Body)
		}
		if tt.code != 200 && service.requestID != "" {
			t.Fatal("unauthorized or malformed request changed evolution policy")
		}
	}
	if service.companyID != "team" || service.requestID != "start" {
		t.Fatalf("incorrect scope: %+v", service)
	}
}

func TestMaintenanceApprovalHTTPBindsPathAndCommit(t *testing.T) {
	service := new(maintenanceApprovalStub)
	handler := NewHandler(fakeReadModel{}, service)
	url := "/api/workbench/companies/acme/maintenance/repair-1/approve"
	for _, test := range []struct {
		method, body string
		status       int
	}{
		{http.MethodGet, "", http.StatusMethodNotAllowed},
		{http.MethodPost, `{"candidateCommit":"abc","requestId":"req-1","passed":true}`, http.StatusBadRequest},
		{http.MethodPost, `{"candidateCommit":"abc","requestId":"req-1"}`, http.StatusConflict},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(test.method, url, strings.NewReader(test.body))
		r.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatalf("%s %s got %d: %s", test.method, test.body, w.Code, w.Body.String())
		}
		if test.status != http.StatusConflict && service.commit != "" {
			t.Fatal("invalid request reached approval")
		}
	}
	if service.companyID != "acme" || service.caseID != "repair-1" || service.commit != "abc" || service.requestID != "req-1" {
		t.Fatalf("wrong approval: %+v", service)
	}
}
