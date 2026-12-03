// pattern: Functional Core
package provider

import (
	"encoding/hex"
	"errors"
	"fmt"
	"polis/internal/core"
)

var (
	errBusinessReservationRequired    = errors.New("business provider Start requires a prior one-use reservation")
	errBusinessReservationAlreadyUsed = errors.New("business provider reservation or Start attempt is already consumed")
)

type ExecutionAuthorization struct {
	CompanyID                string
	MissionID                string
	TaskID                   string
	TaskKind                 core.TaskKind
	TaskOwnerID              string
	EmployeeID               string
	EmployeeRole             string
	SessionID                string
	Epoch                    int64
	Incarnation              string
	Model                    string
	Profile                  string
	Effort                   string
	ProviderMode             string
	Purpose                  string
	ToolSurfaceDigest        string
	ToolSurfaceQualification string
	ToolCount                int
	AggregateSchemaBytes     int
	AggregateSchemaDigest    string

	TaskValidationBindingDigest string
	WorkspaceDigest             string
	WorkspaceRevision           int64
	ExecutionEnvelope           string
	TransportPolicyRevision     string
	ToolCallLimit               int
}

func ValidateExecutionAuthorization(authorization ExecutionAuthorization) error {
	for name, value := range map[string]string{
		"company":                      authorization.CompanyID,
		"mission":                      authorization.MissionID,
		"task":                         authorization.TaskID,
		"task kind":                    string(authorization.TaskKind),
		"task owner":                   authorization.TaskOwnerID,
		"employee":                     authorization.EmployeeID,
		"employee role":                authorization.EmployeeRole,
		"session":                      authorization.SessionID,
		"incarnation":                  authorization.Incarnation,
		"model":                        authorization.Model,
		"profile":                      authorization.Profile,
		"effort":                       authorization.Effort,
		"provider mode":                authorization.ProviderMode,
		"purpose":                      authorization.Purpose,
		"tool surface":                 authorization.ToolSurfaceDigest,
		"tool surface qualification":   authorization.ToolSurfaceQualification,
		"aggregate schema digest":      authorization.AggregateSchemaDigest,
		"TaskValidationBinding digest": authorization.TaskValidationBindingDigest,
		"workspace digest":             authorization.WorkspaceDigest,
		"execution envelope":           authorization.ExecutionEnvelope,
		"transport policy":             authorization.TransportPolicyRevision,
	} {
		if value == "" {
			return fmt.Errorf("execution authorization missing %s", name)
		}
	}
	if authorization.Epoch <= 0 || authorization.ToolCallLimit < 0 || authorization.WorkspaceRevision <= 0 {
		return fmt.Errorf("execution authorization has invalid epoch, workspace revision, or tool budget")
	}
	if !validAuthorizationDigest(authorization.TaskValidationBindingDigest) || !validAuthorizationDigest(authorization.WorkspaceDigest) {
		return fmt.Errorf("execution authorization has an invalid TaskValidationBinding or workspace digest")
	}
	if !core.IsProductProviderExecutableTask(authorization.TaskKind, authorization.TaskOwnerID) || authorization.EmployeeID != authorization.TaskOwnerID {
		return fmt.Errorf("execution authorization is not bound to a provider-executable product Task")
	}
	return nil
}

func validAuthorizationDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func ValidateExecutionAuthorizationMatch(bound, expected ExecutionAuthorization) error {
	if err := ValidateExecutionAuthorization(bound); err != nil {
		return err
	}
	if err := ValidateExecutionAuthorization(expected); err != nil {
		return err
	}
	if bound != expected {
		return fmt.Errorf("execution authorization does not match authoritative product context")
	}
	return nil
}
