// pattern: Functional Core
package codex

import (
	"sort"

	"polis/internal/core"
)

func Tools() []any {
	definitions := []struct {
		name, description string
		properties        map[string]any
	}{
		{"work_current", "Read your authoritative task, responsibility and neutral handover context.", map[string]any{}},
		{"context_read", "Read approved context, facts and decisions.", map[string]any{}},
		{"workspace_read", "Read the sole allowed file formatter.go and its current digest.", map[string]any{}},
		{"workspace_replace", "Replace formatter.go with complete content using its expected digest. Only pure formatting functions and unaliased math/strconv imports are allowed; no init, globals or test-lifecycle hooks. No other file path is accepted.", map[string]any{"expected_digest": map[string]any{"type": "string"}, "content": map[string]any{"type": "string", "maxLength": core.MaxContent}}},
		{"workspace_check", "Compile and run the frozen task checks against the current file; returns an evidence receipt.", map[string]any{}},
		{"work_checkpoint", "Persist a progress or qualified checkpoint. Progress checkpoints may record incomplete work with failed check evidence; qualified checkpoints require passed check evidence and are eligible for final artifact submission.", checkpointProperties()},
		{"artifact_submit", "Submit the current fixed file as a candidate. Independent acceptance is performed by the controller, not you.", map[string]any{}},
	}
	var tools []any
	for _, d := range definitions {
		required := []string{}
		for _, key := range []string{"expected_digest", "content", "summary", "facts", "decisions", "rejected", "evidence_refs"} {
			if _, ok := d.properties[key]; ok {
				required = append(required, key)
			}
		}
		tools = append(tools, map[string]any{"type": "function", "name": "polis_" + d.name, "description": d.description, "inputSchema": map[string]any{"type": "object", "properties": d.properties, "required": required, "additionalProperties": false}})
	}
	return tools
}

// ProductEmployeeTools is the current Polis product-worker contract. Tools()
// remains unchanged for historical probes; peer collaboration has its own
// isolated registries below.
func ProductEmployeeTools() []any {
	return productTools([]peerToolDefinition{
		{"instruction_reply", "Acknowledge an operator instruction and describe in Chinese how you will address it.", map[string]any{"id": map[string]any{"type": "string"}, "reply": map[string]any{"type": "string"}}},
		{"team_list", "Read current company employees, roles, standby status and manager IDs.", nil},
		{"skills_list", "List approved skills available to this employee. Pass an empty cursor for the first page.", map[string]any{"cursor": map[string]any{"type": "string"}}},
		{"skill_load", "Load a listed skill by its revision ID and read its instructions. The result lists the skill's reference files, if any.", map[string]any{"skill_id": map[string]any{"type": "string"}}},
		{"skill_reference", "Read one reference file (for example references/guide.md) listed by skill_load for a skill already loaded in this Task.", map[string]any{"skill_id": map[string]any{"type": "string"}, "reference": map[string]any{"type": "string"}}},
		{"mcp_list", "List this employee's available MCP tool handles. Pass an empty cursor for the first page.", map[string]any{"cursor": map[string]any{"type": "string"}}},
		{"mcp_describe", "Read the input schema for a listed MCP tool.", map[string]any{"handle": map[string]any{"type": "string"}}},
		{"mcp_call", "Invoke a listed MCP tool with its JSON arguments and return its execution receipt and result.", map[string]any{"handle": map[string]any{"type": "string"}, "arguments": map[string]any{"type": "object"}}},
		{"peer_send", "Send a teammate a message. Set recipient to a teammate's employee ID, or to \"*\" to broadcast to every other active teammate in the mission. Set changes_requirements only for a change affecting their deliverable. Returns a persisted message ID.", map[string]any{"changes_requirements": map[string]any{"type": "boolean"}, "recipient": map[string]any{"type": "string"}, "body": map[string]any{"type": "string"}}},
		{"peer_receive", "Tool results can already include peer_message. Use this tool when explicitly waiting for another unread message (up to 12 seconds). Returns sender, text, acknowledgement ID and remaining (unread count). If remaining>0 call again immediately; if remaining=0 or status is empty do not retry in a loop.", nil},
		{"work_current", "Read the currently authorized Task, its public validation binding, current workspace metadata, handover context and tool budget.", nil},
		{"context_read", "Read approved context and persisted facts and decisions available to the current worker session.", nil},
		{"workspace_read", "Read the full content, digest and revision of the current authorized Task workspace.", nil},
		{"workspace_replace", "Replace the full content of the current authorized Task workspace using its expected digest and revision. The current worker session is the only writer; stale digest or revision returns a conflict and success returns the persisted receipt and new revision.", map[string]any{
			"expected_digest":   map[string]any{"type": "string", "minLength": 64, "maxLength": 64},
			"expected_revision": map[string]any{"type": "integer", "minimum": 1},
			"content":           map[string]any{"type": "string", "minLength": 1, "maxLength": core.MaxContent},
		}},
		{"workspace_check", "Validate the current authorized Task workspace against the public acceptance contract bound to this Task. A PASS receipt proves only that the current workspace meets the public criteria; use task_submit to explicitly deliver it. Returns structured PASS, FAIL, VALIDATION_NOT_CONFIGURED, VALIDATOR_UNAVAILABLE or INFRASTRUCTURE_ERROR feedback.", nil},
		{"work_checkpoint", "Persist progress or qualified state for the current Task. For a qualified checkpoint, use rejected: [] when no evidence was rejected and set evidence_refs to one or more typed {receipt_id, proves} objects for current workspace_check PASS receipts. task_submit deterministically creates the final qualified checkpoint; progress checkpoints require next_action.", productCheckpointProperties()},
		{"task_submit", "Explicitly submit the current authorized workspace after validation PASS. The control plane deterministically creates the qualified checkpoint, publishes the validated Artifact, and moves the Task to candidate; do not assemble checkpoint or Artifact fields yourself.", nil},
	})
}

// ProductDelegateTool is the task_delegate definition. It is kept out of
// ProductEmployeeTools() (the 17-tool base, which maintenance surfaces derive
// from) and is added by ProductEmployeeToolsWithDelegation().
func ProductDelegateTool() []any {
	return productTools([]peerToolDefinition{
		{"task_delegate", "Delegate one sub-goal of your current task to an active, non-standby teammate in this mission. The teammate receives a new assigned task and a peer notification. You can delegate in parallel to several different teammates, up to 4 open delegations per task generation and at most one per teammate. Returns the new task ID. Read work_current afterwards: its delegations list shows each child's state and, once it is candidate or completed, its deliverable.", map[string]any{"goal": map[string]any{"type": "string"}, "recipient": map[string]any{"type": "string"}}},
	})
}

// ProductEmployeeToolsWithDelegation is the product-worker surface delivered
// to runtimes through provider.ProductToolSurfaceWithDelegation(): the base
// contract (provider.ProductToolSurface() stays the 17-tool baseline) plus
// task_delegate right after peer_receive.
func ProductEmployeeToolsWithDelegation() []any {
	var tools []any
	for _, raw := range ProductEmployeeTools() {
		tools = append(tools, raw)
		if raw.(map[string]any)["name"] == "polis_peer_receive" {
			tools = append(tools, ProductDelegateTool()...)
		}
	}
	return tools
}

func ReviewerTools() []any {
	definitions := []struct {
		name, description string
		properties        map[string]any
	}{
		{"work_current", "Read the frozen review task and candidate metadata.", map[string]any{}},
		{"context_read", "Read the allowlisted frozen contract and provenance only.", map[string]any{}},
		{"workspace_read", "Read the final candidate file and its digest.", map[string]any{}},
		{"review_submit", "Submit an explicit independent verdict with findings, frozen evidence references, confidence and limitations; this cannot alter the candidate.", map[string]any{"verdict": map[string]any{"type": "string", "enum": []string{"passed", "failed", "inconclusive"}}, "findings": stringArray(), "evidence": stringArray(), "confidence": map[string]any{"type": "string", "enum": []string{"low", "medium", "high"}}, "limitations": stringArray()}},
	}
	var tools []any
	for _, d := range definitions {
		required := []string{}
		for _, key := range []string{"verdict", "findings", "evidence", "confidence", "limitations"} {
			if _, ok := d.properties[key]; ok {
				required = append(required, key)
			}
		}
		tools = append(tools, map[string]any{"type": "function", "name": "polis_" + d.name, "description": d.description, "inputSchema": map[string]any{"type": "object", "properties": d.properties, "required": required, "additionalProperties": false}})
	}
	return tools
}

func PeerBackendTools() []any {
	return peerTools([]peerToolDefinition{
		{"work_current", "Read your backend task, v1 starting contract, assigned peer task, and observable tool-call budget.", nil},
		{"context_read", "Read the approved v1 task context and observable tool-call budget only.", nil},
		{"workspace_read", "Read the backend workspace and current digest.", nil},
		{"workspace_replace", "Replace your own backend workspace using its expected digest.", map[string]any{"expected_digest": map[string]any{"type": "string"}, "content": map[string]any{"type": "string", "maxLength": core.MaxContent}}},
		{"contract_propose", "Propose the next contract revision for the peer task.", map[string]any{"endpoint": map[string]any{"type": "string", "maxLength": 512}, "schema": map[string]any{"type": "string", "maxLength": 2048}}},
		{"contract_accept", "Accept a contract revision you proposed.", map[string]any{"revision_id": map[string]any{"type": "string"}}},
		{"contract_read", "Read an exact contract revision by its persisted id.", map[string]any{"revision_id": map[string]any{"type": "string"}}},
		{"collab_send", "Send a direct actionable collaboration message to the peer employee's current peer task. Use the explicit employee ID and task ID returned by work_current; to_task is not accepted.", map[string]any{"to_employee_id": map[string]any{"type": "string"}, "to_task_id": map[string]any{"type": "string"}, "contract_revision_id": map[string]any{"type": "string"}, "body": map[string]any{"type": "string", "maxLength": core.MaxContent}, "actionable": map[string]any{"type": "boolean"}}},
		{"workspace_check", "Run the mediated peer candidate check and receive an evidence receipt.", nil},
		{"work_checkpoint", "Persist a progress or qualified peer checkpoint. Progress checkpoints preserve incomplete work; qualified checkpoints require passed check evidence and are eligible for final artifact submission.", checkpointProperties()},
		{"artifact_submit", "Submit your checked backend candidate.", nil},
	})
}

func PeerFrontendTools() []any {
	return peerTools([]peerToolDefinition{
		{"work_current", "Read your frontend task, v1 starting contract, neutral handover state, and observable tool-call budget.", nil},
		{"context_read", "Read the approved v1 task context and observable tool-call budget only.", nil},
		{"workspace_read", "Read your own frontend workspace and current digest.", nil},
		{"collab_inbox", "Receive the persisted peer message and exact contract revision sent to this task.", nil},
		{"contract_read", "Read an exact contract revision by its persisted id.", map[string]any{"revision_id": map[string]any{"type": "string"}}},
		{"collab_ack", "Acknowledge an observed peer message without resolving its obligation.", map[string]any{"message_id": map[string]any{"type": "string"}}},
		{"collab_apply", "Record that an already-persisted workspace change applied the current peer obligation. Use obligation_id, contract_revision_id and the current workspace_revision. evidence_refs[] accepts receipt IDs only from workspace.replace, workspace.check or a successful collab.apply; do not pass progress-checkpoint receipts, object IDs, message/contract/workspace IDs or prose. Each reference must belong to this worker/session and the current workspace; include a workspace.replace receipt proving the change. This tool does not write the workspace or accept source content.", map[string]any{"obligation_id": map[string]any{"type": "string"}, "contract_revision_id": map[string]any{"type": "string"}, "workspace_revision": map[string]any{"type": "integer", "minimum": 1}, "evidence_refs": stringArray()}},
		{"workspace_replace", "Replace your own frontend workspace using its expected digest.", map[string]any{"expected_digest": map[string]any{"type": "string"}, "content": map[string]any{"type": "string", "maxLength": core.MaxContent}}},
		{"workspace_check", "Run the mediated peer candidate check and receive an evidence receipt.", nil},
		{"work_checkpoint", "Persist a progress or qualified peer checkpoint. Progress checkpoints preserve incomplete work; qualified checkpoints require passed check evidence and are eligible for final artifact submission.", checkpointProperties()},
		{"artifact_submit", "Submit your checked frontend candidate.", nil},
		{"obligation_resolve", "Resolve the peer obligation with your submitted candidate artifact.", map[string]any{"obligation_id": map[string]any{"type": "string"}, "artifact_id": map[string]any{"type": "string"}}},
	})
}

func PeerReviewerTools() []any {
	return peerTools([]peerToolDefinition{
		{"work_current", "Read the frozen peer-collaboration review scope.", nil},
		{"context_read", "Read the frozen initial specification and allowlisted provenance.", nil},
		{"workspace_read", "Read the frozen backend and frontend candidates and their integrated references.", nil},
		{"review_submit", "Submit one independent verdict with allowlisted evidence, findings, confidence and limitations; this cannot modify candidates.", map[string]any{"verdict": map[string]any{"type": "string", "enum": []string{"passed", "failed", "inconclusive"}}, "findings": stringArray(), "evidence": stringArray(), "confidence": map[string]any{"type": "string", "enum": []string{"low", "medium", "high"}}, "limitations": stringArray()}},
	})
}

type peerToolDefinition struct {
	name, description string
	properties        map[string]any
}

func peerTools(definitions []peerToolDefinition) []any {
	return buildTools(definitions, false)
}

func productTools(definitions []peerToolDefinition) []any {
	return buildTools(definitions, true)
}

func buildTools(definitions []peerToolDefinition, product bool) []any {
	var tools []any
	for _, d := range definitions {
		properties := d.properties
		if properties == nil {
			properties = map[string]any{}
		}
		required := []string{}
		if product && d.name == "peer_send" {
			required = []string{"recipient", "body"}
		} else if product && d.name == "work_checkpoint" {
			required = []string{"kind", "summary", "facts", "decisions", "rejected", "evidence_refs"}
		} else if d.name == "repository_read" {
			required = []string{"path"}
		} else if d.name == "repository_exec" {
			required = []string{"command"}
		} else if d.name == "repository_diff" {
			required = []string{}
		} else {
			for key := range properties {
				required = append(required, key)
			}
		}
		// Keep schema order deterministic for the native capability digest.
		sort.Strings(required)
		tools = append(tools, map[string]any{"type": "function", "name": "polis_" + d.name, "description": d.description, "inputSchema": map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}})
	}
	return tools
}

func stringArray() map[string]any {
	return map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "items": map[string]any{"type": "string", "maxLength": 512}}
}

func checkpointProperties() map[string]any {
	return map[string]any{
		"kind":          map[string]any{"type": "string", "enum": []string{"progress", "qualified"}},
		"summary":       map[string]any{"type": "string", "maxLength": 512},
		"facts":         stringArray(),
		"decisions":     stringArray(),
		"rejected":      stringArray(),
		"evidence_refs": stringArray(),
		"next_action":   map[string]any{"type": "string", "maxLength": 512},
		"failed_checks": map[string]any{"type": "array", "maxItems": 8, "items": map[string]any{"type": "string", "maxLength": 512}},
	}
}

func productCheckpointProperties() map[string]any {
	return map[string]any{
		"kind":      map[string]any{"type": "string", "enum": []string{"progress", "qualified"}, "description": "qualified publishes after validation; progress preserves incomplete work"},
		"summary":   map[string]any{"type": "string", "minLength": 1, "maxLength": 512},
		"facts":     map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 512}},
		"decisions": map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 512}},
		"rejected":  map[string]any{"type": "array", "maxItems": 8, "description": "Use [] when no evidence was rejected.", "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 512}},
		"evidence_refs": map[string]any{"type": "array", "maxItems": 8, "description": "Use [] for progress without evidence. Qualified checkpoints require at least one reference. Each reference must be a current workspace_check PASS receipt for this Task/session/workspace.", "items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"receipt_id", "proves"},
			"properties": map[string]any{
				"receipt_id": map[string]any{"type": "string", "minLength": 1, "maxLength": 80, "pattern": "^[a-zA-Z0-9_-]+$", "description": "Receipt ID returned by workspace_check in the current worker session."},
				"proves":     map[string]any{"type": "string", "enum": []string{"workspace_check_pass"}, "description": "This receipt proves the current workspace passed the public Task validation."},
			},
		}},
		"next_action":   map[string]any{"type": "string", "maxLength": 512, "description": "Required and non-empty for progress checkpoints."},
		"failed_checks": map[string]any{"type": "array", "maxItems": 8, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 512}},
	}
}
