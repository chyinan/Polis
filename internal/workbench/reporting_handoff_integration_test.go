package workbench_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

func exerciseSupervisorTools(prompt string) error {
	var config struct {
		MCP struct {
			Servers struct{ Polis struct{ URL string } }
		}
	}
	raw, err := os.ReadFile("opencode.json")
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, &config); err != nil {
		return err
	}
	seq := 0
	call := func(name string, args any) (json.RawMessage, error) {
		seq++
		data, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": seq, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest("POST", config.MCP.Servers.Polis.URL, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+os.Getenv("POLIS_OPENCODE_SESSION"))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		var reply struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if err = json.NewDecoder(res.Body).Decode(&reply); err != nil {
			return nil, err
		}
		if reply.Result.IsError || len(reply.Result.Content) == 0 {
			return nil, fmt.Errorf("%s failed: %+v", name, reply)
		}
		var body struct{ Data json.RawMessage }
		err = json.Unmarshal([]byte(reply.Result.Content[0].Text), &body)
		return body.Data, err
	}
	data, err := call("workspace_read", map[string]any{})
	if err != nil {
		return err
	}
	var workspace struct {
		Digest   string
		Revision int
	}
	if err = json.Unmarshal(data, &workspace); err != nil {
		return err
	}
	renamed := strings.Contains(prompt, "const ArithmeticContract =")
	decision := "plan"
	if strings.Contains(prompt, "Review emp-backend's deliverable") {
		decision = "approve"
		if !renamed && !strings.Contains(prompt, "return e.Reason") {
			return fmt.Errorf("manager did not receive source evidence")
		}
		raw, err := call("repository_evidence", map[string]any{"section": "diff", "offset": 0})
		if err != nil {
			return err
		}
		var page struct{ CandidateCommit, Text string }
		if err = json.Unmarshal(raw, &page); err != nil {
			return err
		}
		if page.CandidateCommit == "" || !strings.Contains(page.Text, "internal/core/validation.go") {
			return fmt.Errorf("manager could not read the submitted revision")
		}
	} else {
		results, err := call("repository_search", map[string]string{"path": "internal/core", "query": "ConflictError"})
		if err != nil {
			return err
		}
		if !strings.Contains(string(results), "internal/core/validation.go") {
			return fmt.Errorf("manager could not locate the source before assignment")
		}
	}
	directions := "Fix the conflict reason and validate it."
	if renamed || strings.Contains(prompt, "Rename the arithmetic contract") {
		directions = "Rename the arithmetic contract and validate the core package."
	} else if decision == "approve" && !strings.Contains(prompt, "repair_note.go") {
		decision = "revise"
		directions = "Add the requested repair note and rerun verification."
	}
	if strings.Contains(prompt, "Act as the independent specialist.") {
		peer := "emp-frontend"
		if strings.Contains(prompt, "Assess user-visible behavior") {
			peer = "emp-review"
		}
		if _, err := call("peer_send", map[string]any{"recipient": peer, "body": directions, "changes_requirements": false}); err != nil {
			return err
		}
		if _, err := call("peer_receive", map[string]any{}); err != nil {
			return err
		}
	}
	content, _ := json.Marshal(map[string]string{"decision": decision, "instructions": directions})
	_, err = call("workspace_replace", map[string]any{"expected_digest": workspace.Digest, "expected_revision": workspace.Revision, "content": string(content)})
	if err != nil {
		return err
	}
	_, err = call("workspace_check", map[string]any{})
	if err != nil {
		return err
	}
	_, err = call("task_submit", map[string]any{})
	return err
}
