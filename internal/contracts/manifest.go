// Package contracts defines the coordinator's task records and patch proposal.
package contracts

import (
	"crypto/sha256"
	"time"
	"unicode/utf8"
)

const ManifestVersion = 1

type ProjectID string
type EventID string
type TaskID string
type Revision uint64
type CommitID string
type SHA256 [sha256.Size]byte

// TaskRevision identifies an immutable revision of a logical task in a project.
type TaskRevision struct {
	ProjectID ProjectID
	TaskID    TaskID
	Revision  Revision
}

// GitBase identifies the repository and full commit against which a patch is made.
type GitBase struct {
	Repository string
	Commit     CommitID
}

type ArtifactRef struct {
	Location  string
	Digest    SHA256
	SizeBytes uint64
}

type TaskContext struct {
	Objective string
	Inputs    []ArtifactRef
}

type Dependency struct {
	Task     TaskRevision
	Output   string
	Contract ArtifactRef
	// ExpectedDigest is optional until resolution. The snapshot pins the resolved digest.
	ExpectedDigest *SHA256
}

type TaskRequirements struct {
	Class              string
	Impact             string
	Languages          []string
	Tools              []string
	Difficulty         string
	MaxContextTokens   uint64
	MaxOutputTokens    uint64
	ResultFormat       string
	RequiredProvenance string
	DataPolicy         DataPolicy
}

type DataPolicy struct {
	Destinations []InferenceDestination
	MaxRetention time.Duration
}

// InferenceDestination scopes opaque worker identifiers to an authorized service.
type InferenceDestination struct {
	ServiceID string
	WorkerIDs []string
}

type ChangeOperation string

const (
	CreateFile ChangeOperation = "create"
	ModifyFile ChangeOperation = "modify"
	DeleteFile ChangeOperation = "delete"
)

type AllowedChange struct {
	Path       string
	Operations []ChangeOperation
}

type ChangeScope struct {
	Allowed                []AllowedChange
	ProtectedPaths         []string
	MaxFiles               uint64
	MaxBytes               uint64
	AllowDependencyChanges bool
}

type AcceptanceCheck struct {
	ID             string
	ExpectedResult string
}

// ValidExpectedResult accepts exact UTF-8 output and reserves "fail" for failed checks.
func ValidExpectedResult(result string) bool {
	return result != "" && result != "fail" && utf8.ValidString(result)
}

type AcceptanceCriteria struct {
	Recipe          ArtifactRef
	Environment     ArtifactRef
	Checks          []AcceptanceCheck
	IntegrationGate ArtifactRef
}

// CreditLimit expresses a limit in integral units whose scale is fixed by policy.
type CreditLimit struct {
	Amount uint64
	Unit   string
}

type TaskBudget struct {
	Deadline           time.Time
	GenerationWindow   time.Duration
	ValidationWindow   time.Duration
	MaxAttempts        uint64
	MaxReplans         uint64
	MaxInferenceTokens uint64
	MaxCredit          CreditLimit
	MaxValidations     uint64
}

// TaskManifest is an in-memory representation of the VDC task contract.
// Admission must validate and retain a snapshot independent of the caller's data.
type TaskManifest struct {
	SchemaVersion uint16
	Task          TaskRevision
	EventID       EventID
	PlanRevision  Revision
	Base          GitBase
	Context       TaskContext
	Dependencies  []Dependency
	Requirements  TaskRequirements
	ChangeScope   ChangeScope
	Acceptance    AcceptanceCriteria
	Budget        TaskBudget
}
