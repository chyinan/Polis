// pattern: Imperative Shell
package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"polis/internal/control"
	"polis/internal/core"
)

type restartCommandService struct {
	fakeOrganizationCommandService
	calls []string
	err   error
}

func (s *restartCommandService) RestartRuntime(_ context.Context, companyID, requestID string) (control.CommandReceipt, error) {
	s.calls = append(s.calls, companyID+"/"+requestID)
	if s.err != nil {
		return control.CommandReceipt{}, s.err
	}
	return control.CommandReceipt{CommandID: requestID, CommandType: "runtime.restart", TargetType: "company", TargetID: companyID, RequestID: requestID, Accepted: true, ResultingState: "ready"}, nil
}

func postRestart(handler http.Handler, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader([]byte(body)))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestRuntimeRestartRoute(t *testing.T) {
	service := &restartCommandService{}
	handler := NewHandler(fakeReadModel{}, service)

	recorder := postRestart(handler, "/api/workbench/companies/company-1/runtime/restart", `{"requestId":"restart-1"}`)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusAccepted, recorder.Body.String())
	}
	var receipt control.CommandReceipt
	if err := json.NewDecoder(recorder.Body).Decode(&receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.CommandType != "runtime.restart" || receipt.ResultingState != "ready" || receipt.TargetID != "company-1" {
		t.Fatalf("receipt = %+v", receipt)
	}
	if len(service.calls) != 1 || service.calls[0] != "company-1/restart-1" {
		t.Fatalf("calls = %v", service.calls)
	}

	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/workbench/companies/company-1/runtime/restart", nil))
	if get.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want %d", get.Code, http.StatusMethodNotAllowed)
	}

	bad := postRestart(handler, "/api/workbench/companies/bad%20id/runtime/restart", `{"requestId":"restart-2"}`)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("invalid company status = %d, want %d", bad.Code, http.StatusBadRequest)
	}
	if len(service.calls) != 1 {
		t.Fatalf("invalid company reached the service: %v", service.calls)
	}

	unsupported := postRestart(NewHandler(fakeReadModel{}, fakeCommandService{}), "/api/workbench/companies/company-1/runtime/restart", `{"requestId":"restart-3"}`)
	if unsupported.Code != http.StatusNotImplemented {
		t.Fatalf("unsupported status = %d, want %d", unsupported.Code, http.StatusNotImplemented)
	}
}

func TestRuntimeRestartRouteMapsErrors(t *testing.T) {
	denied := NewHandler(fakeReadModel{}, &restartCommandService{err: core.Denied})
	if got := postRestart(denied, "/api/workbench/companies/company-1/runtime/restart", `{"requestId":"restart-4"}`).Code; got != http.StatusConflict {
		t.Fatalf("denied status = %d, want %d", got, http.StatusConflict)
	}
	malformed := NewHandler(fakeReadModel{}, &restartCommandService{err: core.Malformed})
	if got := postRestart(malformed, "/api/workbench/companies/company-1/runtime/restart", `{"requestId":""}`).Code; got != http.StatusBadRequest {
		t.Fatalf("malformed status = %d, want %d", got, http.StatusBadRequest)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/workbench/companies/company-1/runtime/restart", bytes.NewReader([]byte(`requestId=1`)))
	request.Header.Set("Content-Type", "text/plain")
	NewHandler(fakeReadModel{}, &restartCommandService{}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("non-JSON status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}
