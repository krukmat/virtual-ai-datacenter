package validation

import (
	"errors"
	"fmt"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// Composition describes the approved inputs and resulting commit to be checked
// together. Member order is preserved in the authenticated request hash.
type Composition struct {
	Commit       contracts.CommitID
	PlanRevision contracts.Revision
	Members      []CompositionMember
}

// CompositionMember references an exact accepted publication and its interface.
type CompositionMember struct {
	Candidate contracts.LeaseIdentity
	Patch     contracts.ArtifactRef
	Report    contracts.ArtifactRef
	Contract  contracts.ArtifactRef
}

// CheckComposition requires authenticated PASS evidence for the entire approved
// composition request. The caller must separately check live publication state
// and retain authority over any subsequent integration.
func CheckComposition(evidence VerifiedReport, expected Request) error {
	if evidence.contents == nil || expected.Composition == nil {
		return fmt.Errorf("%w: authenticated composition evidence is required", ErrInvalidReport)
	}
	if err := CheckReport(expected, evidence.report); err != nil {
		return err
	}
	if evidence.report.Verdict != Pass {
		return fmt.Errorf("%w: composition checks did not pass", ErrInvalidReport)
	}
	return nil
}

func validateComposition(request Request) error {
	composition := request.Composition
	if composition == nil {
		return nil
	}
	if !contracts.ValidCommitID(composition.Commit) || composition.Commit == request.Base.Commit ||
		composition.PlanRevision == 0 || len(composition.Members) == 0 {
		return errors.New("incomplete composition identity")
	}
	seen := make(map[contracts.TaskID]bool, len(composition.Members))
	for _, member := range composition.Members {
		identity := member.Candidate
		if !completeCandidate(identity) || identity.Revision.ProjectID != request.Candidate.Revision.ProjectID ||
			seen[identity.Revision.TaskID] || !completeReference(member.Patch) ||
			!completeReference(member.Report) || !completeReference(member.Contract) {
			return errors.New("invalid composition member")
		}
		seen[identity.Revision.TaskID] = true
	}
	return nil
}
