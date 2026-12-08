// Package validation describes independent CI evidence for staged candidates.
package validation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func SyntheticEnvironment() contracts.ArtifactRef {
	_, encoded, _ := strings.Cut(Image, "@sha256:")
	var digest contracts.SHA256
	_, _ = hex.Decode(digest[:], []byte(encoded)) // Image pins a 32-byte OCI manifest digest.
	return contracts.ArtifactRef{Location: Image, Digest: digest, SizeBytes: 2322}
}

const (
	Repository = "krukmat/virtual-ai-datacenter"
	Workflow   = ".github/workflows/isolated-validation.yml"
	Image      = "docker.io/library/golang@sha256:0d327c83532d3cdeeeebab56ce85962bf09cb89545355b10207c7771b0c3713f"
)

type Verdict string

const (
	Pass          Verdict = "PASS"
	FailCandidate Verdict = "FAIL_CANDIDATE"
	FailInfra     Verdict = "FAIL_INFRA"
	Inconclusive  Verdict = "INCONCLUSIVE"
)

type RunIdentity struct {
	Repository string             `json:"repository"`
	Workflow   string             `json:"workflow"`
	Commit     contracts.CommitID `json:"commit"`
	ID         string             `json:"id"`
	Attempt    string             `json:"attempt"`
}

type Request struct {
	ID          string
	Candidate   contracts.LeaseIdentity
	Profile     profiles.Ref
	Snapshot    contracts.ArtifactRef
	Base        contracts.GitBase
	Patch       contracts.ArtifactRef
	Scope       contracts.ChangeScope
	Acceptance  contracts.AcceptanceCriteria
	Deadline    time.Time
	Run         RunIdentity
	Composition *Composition `json:",omitempty"`
}

type CheckResult struct {
	ID     string `json:"id"`
	Result string `json:"result"`
}

type Report struct {
	RequestID   string                  `json:"request_id"`
	RequestHash contracts.SHA256        `json:"request_sha256"`
	Candidate   contracts.LeaseIdentity `json:"candidate"`
	Profile     profiles.Ref            `json:"profile"`
	Snapshot    contracts.ArtifactRef   `json:"snapshot"`
	Base        contracts.GitBase       `json:"base"`
	Patch       contracts.ArtifactRef   `json:"patch"`
	Recipe      contracts.ArtifactRef   `json:"recipe"`
	Environment contracts.ArtifactRef   `json:"environment"`
	Run         RunIdentity             `json:"run"`
	StartedAt   time.Time               `json:"started_at"`
	FinishedAt  time.Time               `json:"finished_at"`
	Verdict     Verdict                 `json:"verdict"`
	Checks      []CheckResult           `json:"checks"`
	Reason      string                  `json:"reason"`
}

func (request Request) clone() Request {
	request.Scope.Allowed = slices.Clone(request.Scope.Allowed)
	for i := range request.Scope.Allowed {
		request.Scope.Allowed[i].Operations = slices.Clone(request.Scope.Allowed[i].Operations)
	}
	request.Scope.ProtectedPaths = slices.Clone(request.Scope.ProtectedPaths)
	request.Acceptance.Checks = slices.Clone(request.Acceptance.Checks)
	if request.Composition != nil {
		composition := *request.Composition
		composition.Members = slices.Clone(composition.Members)
		request.Composition = &composition
	}
	return request
}

func newReport(request Request, started time.Time) Report {
	return Report{
		RequestID: request.ID, RequestHash: requestHash(request), Candidate: request.Candidate, Profile: request.Profile,
		Snapshot: request.Snapshot, Base: request.Base, Patch: request.Patch,
		Recipe: request.Acceptance.Recipe, Environment: request.Acceptance.Environment,
		Run: request.Run, StartedAt: started.UTC(),
	}
}

func requestHash(request Request) contracts.SHA256 {
	request.Deadline = request.Deadline.UTC()
	encoded, err := json.Marshal(request)
	if err != nil {
		return contracts.SHA256{}
	}
	return sha256.Sum256(encoded)
}
