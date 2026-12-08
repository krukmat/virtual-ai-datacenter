package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/plans"
)

var (
	ErrSnapshotNotFound      = errors.New("execution snapshot does not exist")
	ErrDependencyUnavailable = errors.New("dependency output is not current and accepted")
)

// SnapshotArtifact supplies the exact bytes for an authorized artifact reference.
type SnapshotArtifact struct {
	Ref   contracts.ArtifactRef
	Bytes []byte
}

// ResolvedDependency records the exact accepted output selected by the manifest.
type ResolvedDependency struct {
	Task     contracts.TaskRevision
	Output   string
	Contract contracts.ArtifactRef
	Artifact contracts.ArtifactRef
}

// ExecutionSnapshot describes the immutable context authorized for one revision.
type ExecutionSnapshot struct {
	Ref            contracts.ArtifactRef
	Revision       contracts.TaskRevision
	PlanRevision   contracts.Revision
	ManifestDigest contracts.SHA256
	Messages       []horde.Message
	Inputs         []contracts.ArtifactRef
	Dependencies   []ResolvedDependency
}

type snapshotRecord struct {
	Revision       contracts.TaskRevision  `json:"revision"`
	PlanRevision   contracts.Revision      `json:"plan_revision"`
	ManifestDigest contracts.SHA256        `json:"manifest_digest"`
	Messages       contracts.ArtifactRef   `json:"messages"`
	Inputs         []contracts.ArtifactRef `json:"inputs,omitempty"`
	Dependencies   []ResolvedDependency    `json:"dependencies,omitempty"`
}

type acceptedOutput struct {
	Contract contracts.ArtifactRef `json:"contract"`
	Artifact contracts.ArtifactRef `json:"artifact"`
}

type snapshotState struct {
	Records map[contracts.TaskID]map[contracts.Revision]snapshotRecord            `json:"records,omitempty"`
	Outputs map[contracts.TaskID]map[contracts.Revision]map[string]acceptedOutput `json:"outputs,omitempty"`
	Blobs   map[string][]byte                                                     `json:"blobs"`
}

// PinSnapshot fixes the rendered messages and manifest inputs for a current task
// revision. Dependencies are resolved from accepted outputs in the transaction.
func (s *Store) PinSnapshot(revision contracts.TaskRevision, plan contracts.Revision, messages []horde.Message, artifacts []SnapshotArtifact) (ExecutionSnapshot, error) {
	if !validSnapshotMessages(messages) {
		return ExecutionSnapshot{}, ErrInvalidInput
	}
	messageBytes, err := json.Marshal(messages)
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	messageRef := contentReference(messageBytes)

	var result ExecutionSnapshot
	var outcome error
	err = s.updateState(func(state *storeState) bool {
		project := state.Projects[revision.ProjectID]
		record, dependencies, err := project.snapshotSources(revision, plan)
		if err != nil {
			outcome = err
			return false
		}
		inputs := record.Manifest.Context.Inputs
		if len(inputs) != len(artifacts) {
			outcome = ErrInvalidInput
			return false
		}
		for i, artifact := range artifacts {
			if artifact.Ref != inputs[i] || !artifactMatches(artifact.Ref, artifact.Bytes) {
				outcome = ErrInvalidInput
				return false
			}
		}
		candidate := snapshotRecord{
			Revision: revision, PlanRevision: plan, ManifestDigest: record.Digest,
			Messages: messageRef, Inputs: inputs, Dependencies: dependencies,
		}
		result = candidate.snapshot(slices.Clone(messages))
		if existing, ok := project.snapshotRecord(revision); ok {
			if existing.reference() != result.Ref {
				outcome = ErrIdentityConflict
			}
			return false
		}
		snapshots := project.snapshotStorage()
		snapshots.putBlob(messageRef, messageBytes)
		for _, artifact := range artifacts {
			snapshots.putBlob(artifact.Ref, artifact.Bytes)
		}
		if snapshots.Records == nil {
			snapshots.Records = make(map[contracts.TaskID]map[contracts.Revision]snapshotRecord)
		}
		if snapshots.Records[revision.TaskID] == nil {
			snapshots.Records[revision.TaskID] = make(map[contracts.Revision]snapshotRecord)
		}
		snapshots.Records[revision.TaskID][revision.Revision] = candidate
		return true
	})
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	if outcome != nil {
		return ExecutionSnapshot{}, outcome
	}
	return result, nil
}

// currentSnapshot verifies that the pinned context and outputs are still usable.
// Callers which authorize an effect must call it within their transaction.
func (p *projectState) currentSnapshot(revision contracts.TaskRevision, plan contracts.Revision) (ExecutionSnapshot, error) {
	_, dependencies, err := p.snapshotSources(revision, plan)
	if err != nil {
		return ExecutionSnapshot{}, err
	}
	pinned, ok := p.snapshotRecord(revision)
	if !ok {
		return ExecutionSnapshot{}, ErrSnapshotNotFound
	}
	if !slices.Equal(dependencies, pinned.Dependencies) {
		return ExecutionSnapshot{}, ErrDependencyUnavailable
	}
	messages, ok := p.Snapshots.messages(pinned.Messages)
	if !ok {
		return ExecutionSnapshot{}, ErrInvalidState
	}
	return pinned.snapshot(messages), nil
}

func (p *projectState) snapshotSources(revision contracts.TaskRevision, plan contracts.Revision) (RevisionRecord, []ResolvedDependency, error) {
	if p == nil || p.Tasks[revision.TaskID] == nil {
		return RevisionRecord{}, nil, ErrRevisionNotFound
	}
	task := p.Tasks[revision.TaskID]
	record := task.Revisions[task.Current]
	if record.Manifest.Task != revision || record.Manifest.PlanRevision != plan || record.State == contracts.Obsolete {
		return RevisionRecord{}, nil, ErrStaleRevision
	}
	if _, err := plans.NewGraph(p.planDependencies(plan)); err != nil {
		return RevisionRecord{}, nil, fmt.Errorf("%w: invalid plan dependencies: %v", ErrInvalidInput, err)
	}
	dependencies := make([]ResolvedDependency, 0, len(record.Manifest.Dependencies))
	for _, dependency := range record.Manifest.Dependencies {
		upstream := p.Tasks[dependency.Task.TaskID]
		if upstream == nil || upstream.Current != dependency.Task.Revision {
			return RevisionRecord{}, nil, ErrDependencyUnavailable
		}
		accepted := upstream.Revisions[upstream.Current]
		output, ok := p.acceptedOutput(dependency.Task, dependency.Output)
		if accepted.State != contracts.Accepted || accepted.Manifest.Task != dependency.Task ||
			accepted.Manifest.PlanRevision != plan || !ok || !output.matches(dependency) {
			return RevisionRecord{}, nil, ErrDependencyUnavailable
		}
		dependencies = append(dependencies, ResolvedDependency{
			Task: dependency.Task, Output: dependency.Output, Contract: output.Contract, Artifact: output.Artifact,
		})
	}
	return record, dependencies, nil
}

func (p *projectState) planDependencies(plan contracts.Revision) map[contracts.TaskRevision][]contracts.TaskRevision {
	dependencies := make(map[contracts.TaskRevision][]contracts.TaskRevision)
	for _, task := range p.Tasks {
		manifest := task.Revisions[task.Current].Manifest
		if manifest.PlanRevision != plan {
			continue
		}
		parents := make([]contracts.TaskRevision, 0, len(manifest.Dependencies))
		for _, reference := range manifest.Dependencies {
			parents = append(parents, reference.Task)
			// An unresolved forward or historical reference still names a node.
			if _, known := dependencies[reference.Task]; !known {
				dependencies[reference.Task] = nil
			}
		}
		dependencies[manifest.Task] = parents
	}
	return dependencies
}

func (p *projectState) invalidateDependents(previous RevisionRecord, now time.Time, actor string) error {
	root := previous.Manifest.Task
	dependencies := p.planDependencies(previous.Manifest.PlanRevision)
	graph, err := plans.NewGraph(dependencies)
	var affected []contracts.TaskRevision
	if err == nil {
		affected, err = graph.Dependents(root)
		if err != nil {
			return err
		}
	} else {
		// Older stores may already contain malformed plans. A replacement must
		// still retire known dependents and allow an operator to repair the plan.
		affected = knownDependents(dependencies, root)
	}
	for _, revision := range affected {
		task := p.Tasks[revision.TaskID]
		record := task.Revisions[revision.Revision]
		if err := p.obsoleteRevision(&record, now, actor); err != nil {
			return err
		}
		task.Revisions[revision.Revision] = record
	}
	return nil
}

func knownDependents(dependencies map[contracts.TaskRevision][]contracts.TaskRevision, root contracts.TaskRevision) []contracts.TaskRevision {
	children := make(map[contracts.TaskRevision][]contracts.TaskRevision)
	for task, parents := range dependencies {
		for _, parent := range parents {
			children[parent] = append(children[parent], task)
		}
	}
	seen := map[contracts.TaskRevision]bool{root: true}
	pending := []contracts.TaskRevision{root}
	for i := 0; i < len(pending); i++ {
		for _, child := range children[pending[i]] {
			if !seen[child] {
				seen[child] = true
				pending = append(pending, child)
			}
		}
	}
	affected := pending[1:]
	slices.SortFunc(affected, func(a, b contracts.TaskRevision) int {
		return strings.Compare(string(a.TaskID), string(b.TaskID))
	})
	return affected
}

// recordAcceptedOutput retains the bytes selected by the publication transaction.
// Only internal callers that have independently accepted the revision may call it.
func (p *projectState) recordAcceptedOutput(revision contracts.TaskRevision, name string, contract, artifact SnapshotArtifact) error {
	task := p.Tasks[revision.TaskID]
	if task == nil || task.Current != revision.Revision {
		return ErrStaleRevision
	}
	record := task.Revisions[revision.Revision]
	if record.Manifest.Task != revision || record.State != contracts.Accepted {
		return ErrDependencyUnavailable
	}
	if !validID(name) || !artifactMatches(contract.Ref, contract.Bytes) || !artifactMatches(artifact.Ref, artifact.Bytes) {
		return ErrInvalidInput
	}
	output := acceptedOutput{Contract: contract.Ref, Artifact: artifact.Ref}
	if existing, ok := p.acceptedOutput(revision, name); ok {
		if existing != output {
			return ErrIdentityConflict
		}
		return nil
	}
	snapshots := p.snapshotStorage()
	snapshots.putBlob(contract.Ref, contract.Bytes)
	snapshots.putBlob(artifact.Ref, artifact.Bytes)
	if snapshots.Outputs == nil {
		snapshots.Outputs = make(map[contracts.TaskID]map[contracts.Revision]map[string]acceptedOutput)
	}
	if snapshots.Outputs[revision.TaskID] == nil {
		snapshots.Outputs[revision.TaskID] = make(map[contracts.Revision]map[string]acceptedOutput)
	}
	if snapshots.Outputs[revision.TaskID][revision.Revision] == nil {
		snapshots.Outputs[revision.TaskID][revision.Revision] = make(map[string]acceptedOutput)
	}
	snapshots.Outputs[revision.TaskID][revision.Revision][name] = output
	return nil
}

func (p *projectState) snapshotStorage() *snapshotState {
	if p.Snapshots == nil {
		p.Snapshots = &snapshotState{Blobs: make(map[string][]byte)}
	}
	return p.Snapshots
}

func (p *projectState) snapshotRecord(revision contracts.TaskRevision) (snapshotRecord, bool) {
	if p.Snapshots == nil {
		return snapshotRecord{}, false
	}
	record, ok := p.Snapshots.Records[revision.TaskID][revision.Revision]
	return record, ok
}

func (p *projectState) acceptedOutput(revision contracts.TaskRevision, name string) (acceptedOutput, bool) {
	if p.Snapshots == nil {
		return acceptedOutput{}, false
	}
	output, ok := p.Snapshots.Outputs[revision.TaskID][revision.Revision][name]
	return output, ok
}

func (output acceptedOutput) matches(dependency contracts.Dependency) bool {
	return output.Contract == dependency.Contract &&
		(dependency.ExpectedDigest == nil || output.Artifact.Digest == *dependency.ExpectedDigest)
}

func (s *snapshotState) putBlob(ref contracts.ArtifactRef, data []byte) {
	key := digestKey(ref.Digest)
	if _, stored := s.Blobs[key]; !stored {
		s.Blobs[key] = slices.Clone(data)
	}
}

func (s *snapshotState) contains(ref contracts.ArtifactRef) bool {
	data, ok := s.Blobs[digestKey(ref.Digest)]
	return ok && validID(ref.Location) && uint64(len(data)) == ref.SizeBytes
}

func (s *snapshotState) messages(ref contracts.ArtifactRef) ([]horde.Message, bool) {
	data := s.Blobs[digestKey(ref.Digest)]
	var messages []horde.Message
	err := json.Unmarshal(data, &messages)
	return messages, err == nil && validSnapshotMessages(messages)
}

func (r snapshotRecord) snapshot(messages []horde.Message) ExecutionSnapshot {
	return ExecutionSnapshot{
		Ref: r.reference(), Revision: r.Revision, PlanRevision: r.PlanRevision, ManifestDigest: r.ManifestDigest,
		Messages: messages, Inputs: r.Inputs, Dependencies: r.Dependencies,
	}
}

func (r snapshotRecord) reference() contracts.ArtifactRef {
	// The record contains only JSON-serializable identifiers and hashes.
	payload, _ := json.Marshal(r)
	return contentReference(payload)
}

func contentReference(data []byte) contracts.ArtifactRef {
	digest := sha256.Sum256(data)
	return contracts.ArtifactRef{Location: "sha256:" + digestKey(digest), Digest: digest, SizeBytes: uint64(len(data))}
}

func digestKey(digest contracts.SHA256) string {
	return hex.EncodeToString(digest[:])
}

func artifactMatches(ref contracts.ArtifactRef, data []byte) bool {
	return validID(ref.Location) && ref.SizeBytes == uint64(len(data)) && ref.Digest == sha256.Sum256(data)
}

func validSnapshotMessages(messages []horde.Message) bool {
	if len(messages) == 0 {
		return false
	}
	for _, message := range messages {
		if !utf8.ValidString(message.Role) || !utf8.ValidString(message.Content) {
			return false
		}
	}
	return true
}

func (p *projectState) validSnapshots(projectID contracts.ProjectID) bool {
	s := p.Snapshots
	if s == nil {
		return true
	}
	if len(s.Blobs) == 0 || (len(s.Records) == 0 && len(s.Outputs) == 0) {
		return false
	}
	for key, data := range s.Blobs {
		if key != digestKey(sha256.Sum256(data)) {
			return false
		}
	}
	for taskID, revisions := range s.Outputs {
		task := p.Tasks[taskID]
		if task == nil || len(revisions) == 0 {
			return false
		}
		for ordinal, outputs := range revisions {
			record := task.Revisions[ordinal]
			if (record.State != contracts.Accepted && record.State != contracts.Obsolete) ||
				len(outputs) == 0 || record.latestLease() == nil || record.latestLease().EndedBy != LeaseCompleted {
				return false
			}
			for name, output := range outputs {
				if !validID(name) || !s.contains(output.Contract) || !s.contains(output.Artifact) {
					return false
				}
			}
		}
	}
	for taskID, revisions := range s.Records {
		task := p.Tasks[taskID]
		if task == nil || len(revisions) == 0 {
			return false
		}
		for ordinal, pinned := range revisions {
			if pinned.Revision != (contracts.TaskRevision{ProjectID: projectID, TaskID: taskID, Revision: ordinal}) ||
				!p.validSnapshotRecord(pinned, task.Revisions[ordinal]) {
				return false
			}
		}
	}
	return true
}

func (p *projectState) validSnapshotRecord(pinned snapshotRecord, record RevisionRecord) bool {
	manifest := record.Manifest
	if pinned.Revision != manifest.Task || pinned.PlanRevision != manifest.PlanRevision || pinned.ManifestDigest != record.Digest ||
		!slices.Equal(pinned.Inputs, manifest.Context.Inputs) || len(pinned.Dependencies) != len(manifest.Dependencies) ||
		!p.Snapshots.contains(pinned.Messages) || pinned.Messages.Location != "sha256:"+digestKey(pinned.Messages.Digest) {
		return false
	}
	if _, ok := p.Snapshots.messages(pinned.Messages); !ok {
		return false
	}
	for _, input := range pinned.Inputs {
		if !p.Snapshots.contains(input) {
			return false
		}
	}
	for i, resolved := range pinned.Dependencies {
		dependency := manifest.Dependencies[i]
		output, ok := p.acceptedOutput(dependency.Task, dependency.Output)
		if !ok || resolved.Task != dependency.Task || resolved.Task.ProjectID != pinned.Revision.ProjectID ||
			resolved.Output != dependency.Output || resolved.Contract != output.Contract ||
			resolved.Artifact != output.Artifact || !output.matches(dependency) {
			return false
		}
		upstream := p.Tasks[resolved.Task.TaskID].Revisions[resolved.Task.Revision]
		if upstream.Manifest.PlanRevision != pinned.PlanRevision {
			return false
		}
	}
	return true
}
