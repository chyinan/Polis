// pattern: Imperative Shell
package workbench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// These tests read the overview through the HTTP handler and use only fields
// that exist in the baseline, so they compile there and fail on behavior until
// the periodic summary is served.

func getOverviewBody(t *testing.T, overview CompanyOverviewView) (map[string]any, string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/workbench/companies/company-1/overview", nil)
	NewHandler(fakeReadModel{overview: overview}).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	raw := recorder.Body.String()
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	return decoded, raw
}

func summaryGroup(t *testing.T, summary map[string]any, key string) []any {
	t.Helper()
	group, ok := summary[key].([]any)
	if !ok {
		t.Fatalf("summary.%s = %#v, want an array", key, summary[key])
	}
	return group
}

func TestOverviewServesPeriodicSummaryGroupsProgress(t *testing.T) {
	overview := CompanyOverviewView{
		Mission:     MissionSummary{Milestones: []Milestone{{ID: "m1", Label: "后端接口", State: "verified"}, {ID: "m2", Label: "前端页面", State: "upcoming"}}},
		Tasks:       []TaskSummary{{TaskID: "task-1", Title: "实现重启", State: "working", OwnerEmployeeID: "emp-backend", Acceptance: "not_started"}},
		Artifacts:   []ArtifactSummary{{ArtifactID: "artifact-ok", TaskID: "task-0", AuthorEmployeeID: "emp-backend", State: "ready", Verdict: "passed"}, {ArtifactID: "artifact-bad", TaskID: "task-2", AuthorEmployeeID: "emp-frontend", State: "ready", Verdict: "failed"}},
		Obligations: []ObligationSummary{{ObligationID: "obligation-1", OwnerEmployeeID: "emp-frontend", State: "pending", Note: "应用契约"}},
		Attention:   []AttentionItem{{ID: "a1", Title: "运行时需要重启", Description: "设置已变更"}},
	}
	body, _ := getOverviewBody(t, overview)
	summary, ok := body["summary"].(map[string]any)
	if !ok {
		t.Fatalf("overview.summary = %#v, want an object", body["summary"])
	}
	if got := len(summaryGroup(t, summary, "completed")); got != 2 {
		t.Fatalf("completed = %d, want passed artifact and verified milestone", got)
	}
	if got := len(summaryGroup(t, summary, "inProgress")); got != 1 {
		t.Fatalf("inProgress = %d, want 1", got)
	}
	if got := len(summaryGroup(t, summary, "collaboration")); got != 1 {
		t.Fatalf("collaboration = %d, want 1", got)
	}
	if got := len(summaryGroup(t, summary, "attention")); got != 2 {
		t.Fatalf("attention = %d, want attention item and failed artifact", got)
	}
	headline, _ := summary["headline"].(string)
	if !strings.Contains(headline, "已完成 2 项") || !strings.Contains(headline, "进行中 1 项") {
		t.Fatalf("headline = %q", headline)
	}
	if start, _ := summary["windowStart"].(string); start == "" {
		t.Fatal("summary.windowStart is empty")
	}
	if end, _ := summary["windowEnd"].(string); end == "" {
		t.Fatal("summary.windowEnd is empty")
	}
}

func TestOverviewSummaryForEmptyOverviewUsesEmptyArrays(t *testing.T) {
	body, raw := getOverviewBody(t, CompanyOverviewView{})
	summary, ok := body["summary"].(map[string]any)
	if !ok {
		t.Fatalf("overview.summary = %#v, want an object", body["summary"])
	}
	for _, key := range []string{"completed", "inProgress", "collaboration", "attention"} {
		if got := len(summaryGroup(t, summary, key)); got != 0 {
			t.Fatalf("summary.%s = %d items, want 0", key, got)
		}
		if !strings.Contains(raw, "\""+key+"\":[]") {
			t.Fatalf("summary.%s must serialize as [] not null: %s", key, raw)
		}
	}
	if headline, _ := summary["headline"].(string); headline == "" {
		t.Fatal("headline must not be empty")
	}
}

func TestOverviewSummaryCapsEachCategoryButCountsAll(t *testing.T) {
	var tasks []TaskSummary
	for index := 0; index < 9; index++ {
		tasks = append(tasks, TaskSummary{TaskID: "task", Title: "工作", State: "working"})
	}
	body, _ := getOverviewBody(t, CompanyOverviewView{Tasks: tasks})
	summary, ok := body["summary"].(map[string]any)
	if !ok {
		t.Fatalf("overview.summary = %#v, want an object", body["summary"])
	}
	if got := len(summaryGroup(t, summary, "inProgress")); got != 5 {
		t.Fatalf("inProgress = %d, want the 5-item cap", got)
	}
	if headline, _ := summary["headline"].(string); !strings.Contains(headline, "进行中 9 项") {
		t.Fatalf("headline must count all items: %q", headline)
	}
}
