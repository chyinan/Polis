// pattern: Imperative Shell
package restartcheck_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"polis/internal/control"
	"polis/internal/core"
	"polis/internal/workbench"
)

// These tests use only API that already exists in the baseline, so they compile
// and execute there and fail on behavior until the one-click runtime restart
// is implemented.

type emptyReadModel struct{}

func (emptyReadModel) GetCompanyOverview(context.Context, string) (workbench.CompanyOverviewView, error) {
	return workbench.CompanyOverviewView{}, nil
}

func (emptyReadModel) ListActivity(context.Context, workbench.ActivityQuery) (workbench.ActivityView, error) {
	return workbench.ActivityView{}, nil
}

type restartingCommands struct {
	calls []string
}

func (c *restartingCommands) CreateMission(context.Context, string, control.CreateMissionRequest) (control.CommandReceipt, error) {
	return control.CommandReceipt{}, nil
}

func (c *restartingCommands) StartMission(context.Context, string, control.MissionCommandRequest) (control.CommandReceipt, error) {
	return control.CommandReceipt{}, nil
}

func (c *restartingCommands) CancelMission(context.Context, string, control.MissionCommandRequest) (control.CommandReceipt, error) {
	return control.CommandReceipt{}, nil
}

// RestartRuntime is matched structurally by the HTTP layer.
func (c *restartingCommands) RestartRuntime(_ context.Context, companyID, requestID string) (control.CommandReceipt, error) {
	c.calls = append(c.calls, companyID+"/"+requestID)
	return control.CommandReceipt{CommandID: requestID, CommandType: "runtime.restart", TargetType: "company", TargetID: companyID, RequestID: requestID, Accepted: true, ResultingState: "ready"}, nil
}

func TestHTTPRuntimeRestartRouteAcceptsPost(t *testing.T) {
	commands := &restartingCommands{}
	handler := workbench.NewHandler(emptyReadModel{}, commands)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/workbench/companies/company-1/runtime/restart", bytes.NewReader([]byte(`{"requestId":"restart-1"}`)))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("POST runtime/restart status = %d, want %d: %s", recorder.Code, http.StatusAccepted, recorder.Body.String())
	}
	if len(commands.calls) != 1 || commands.calls[0] != "company-1/restart-1" {
		t.Fatalf("restart calls = %v, want [company-1/restart-1]", commands.calls)
	}
}

func TestHTTPRuntimeRestartRouteRejectsGet(t *testing.T) {
	handler := workbench.NewHandler(emptyReadModel{}, &restartingCommands{})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/workbench/companies/company-1/runtime/restart", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET runtime/restart status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}

func TestServiceExposesRestartRuntimeAndRejectsBlankRequestID(t *testing.T) {
	method, ok := reflect.TypeOf(&control.Service{}).MethodByName("RestartRuntime")
	if !ok {
		t.Fatal("control.Service must expose RestartRuntime")
	}
	service := control.NewService(nil, nil)
	results := method.Func.Call([]reflect.Value{reflect.ValueOf(service), reflect.ValueOf(context.Background()), reflect.ValueOf("company-1"), reflect.ValueOf("")})
	if len(results) != 2 {
		t.Fatalf("RestartRuntime returns %d values, want 2", len(results))
	}
	err, _ := results[1].Interface().(error)
	if !errors.Is(err, core.Malformed) {
		t.Fatalf("blank request id: err = %v, want Malformed", err)
	}
}
