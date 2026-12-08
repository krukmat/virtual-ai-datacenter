package store

import (
	"errors"

	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

var ErrCompositionStale = errors.New("composition references differ from the current published revisions")

// CheckComposition checks the project's approved joint run against one current
// store state. The project still owns the merge and must use these exact inputs.
func (s *Store) CheckComposition(evidence validation.VerifiedReport, expected validation.Request) error {
	if err := validation.CheckComposition(evidence, expected); err != nil {
		return err
	}
	request, report, _, _ := evidence.Evidence()
	composition := request.Composition
	var outcome error
	if err := s.updateState(func(state *storeState) bool {
		for _, member := range composition.Members {
			revision := member.Candidate.Revision
			project, task := state.findTask(revision)
			if task == nil || task.Current != revision.Revision {
				outcome = ErrCompositionStale
				return false
			}
			record := task.Revisions[task.Current]
			publication, err := currentPublication(project, record)
			if err != nil || publication.Candidate != member.Candidate ||
				publication.Patch != member.Patch || publication.Report != member.Report ||
				publication.Contract != member.Contract || publication.PlanRevision != composition.PlanRevision ||
				report.StartedAt.Before(publication.PublishedAt) {
				outcome = ErrCompositionStale
				return false
			}
			manifest := record.Manifest
			if manifest.Base != request.Base || manifest.Acceptance.IntegrationGate != request.Acceptance.Recipe {
				outcome = ErrCompositionStale
				return false
			}
		}
		now := s.leaseTime()
		if !now.Before(request.Deadline) {
			outcome = ErrLeaseExpired
		} else if now.Before(report.FinishedAt) {
			outcome = validation.ErrInvalidReport
		}
		return false
	}); err != nil {
		return err
	}
	return outcome
}
