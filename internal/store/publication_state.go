package store

import (
	"encoding/json"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

type publicationTrace struct {
	stagedAt  time.Time
	reserved  bool
	reports   int
	decisions uint64
	last      validation.Report
	published bool
	confirmed bool
	inactive  bool
}

func (r validationRecord) report() (validation.Report, bool) {
	var report validation.Report
	err := json.Unmarshal(r.Bytes, &report)
	return report, err == nil
}

// validPublicationHistory reconciles every durable report and publication with
// the ordered audit log and the patch output that consumers can resolve.
func validPublicationHistory(project *projectState) bool {
	traces := make(map[contracts.TaskRevision]*publicationTrace)
	validationIDs := make(map[string]bool)
	reservations := make(map[string]contracts.TaskRevision)
	invalidated := make(map[contracts.TaskRevision]bool)
	for index, entry := range project.History {
		key := contracts.TaskRevision{ProjectID: entry.ProjectID, TaskID: entry.TaskID, Revision: entry.Revision}
		switch entry.Cause {
		case CandidateStaged:
			if invalidated[key] {
				return false
			}
			traces[key] = &publicationTrace{stagedAt: entry.At}
		case CandidateCanceled, RevisionObsoleted:
			invalidated[key] = true
			if trace := traces[key]; trace != nil {
				if entry.Cause == CandidateCanceled && trace.published {
					return false
				}
				trace.inactive = true
			}
		case ValidationReserved, ValidationObserved, CandidatePublished:
			task := project.Tasks[entry.TaskID]
			if task == nil {
				return false
			}
			record := task.Revisions[entry.Revision]
			trace := traces[record.Manifest.Task]
			if trace == nil || entry.At.Before(trace.stagedAt) || entry.EventID != record.Manifest.EventID {
				return false
			}
			if entry.Cause == ValidationReserved {
				reserved := record.Validation
				if reserved == nil || trace.inactive || trace.reserved || trace.reports != 0 ||
					validationIDs[reserved.Request.ID] || reservations[reserved.Request.ID] != (contracts.TaskRevision{}) ||
					!reserved.At.Equal(entry.At) || reserved.digest() != entry.Digest ||
					!validValidationReservation(record, *reserved, trace.stagedAt) {
					return false
				}
				trace.reserved = true
				reservations[reserved.Request.ID] = key
			} else if entry.Cause == CandidatePublished {
				observed := entry
				observed.Cause = ValidationObserved
				if index == 0 || project.History[index-1] != observed || !validPublicationEntry(project, record, trace, entry) {
					return false
				}
			} else if !trace.observeValidation(record, entry, validationIDs, reservations) {
				return false
			}
		}
	}
	for _, task := range project.Tasks {
		for _, record := range task.Revisions {
			trace := traces[record.Manifest.Task]
			if trace == nil {
				if record.Publication != nil || record.Validation != nil || len(record.ValidationReports) != 0 {
					return false
				}
				continue
			}
			if trace.reserved != (record.Validation != nil) || trace.reports != len(record.ValidationReports) || trace.published != trace.confirmed ||
				trace.confirmed != (record.Publication != nil) || (record.State == contracts.Accepted && !trace.confirmed) {
				return false
			}
		}
	}
	return true
}

func (t *publicationTrace) observeValidation(record RevisionRecord, entry HistoryEntry, validationIDs map[string]bool, reservations map[string]contracts.TaskRevision) bool {
	if (t.published && !t.confirmed) || t.reports >= len(record.ValidationReports) {
		return false
	}
	observed := record.ValidationReports[t.reports]
	report, ok := observed.report()
	owner, reserved := reservations[observed.Request.ID]
	if !ok || record.Staged == nil || observed.Request.Composition != nil || observed.Request.Candidate.Revision != record.Manifest.Task ||
		(reserved && owner != record.Manifest.Task) || (record.Validation != nil && !t.reserved) ||
		!record.matchesValidationReservation(observed.Request, report) ||
		validation.CheckReport(observed.Request, report) != nil || !observed.At.Equal(entry.At) ||
		contentReference(observed.Bytes).Digest != entry.Digest ||
		((observed.Contract == contracts.ArtifactRef{}) == (report.Verdict == validation.Pass)) {
		return false
	}
	seen := validationIDs[observed.Request.ID]
	conflict := t.published || seen
	matches := matchesValidationContract(record, observed.Request, report, t.stagedAt)
	withinWindow := entry.At.Before(observed.Request.Deadline) && !report.FinishedAt.After(entry.At)
	budget := t.decisions < record.Manifest.Budget.MaxValidations &&
		(t.decisions == 0 || (t.last.Verdict == validation.FailInfra && !report.StartedAt.Before(t.last.FinishedAt)))
	switch observed.Decision {
	case validationPublished, validationNegative:
		if conflict || !matches || !withinWindow || !budget || t.inactive ||
			((observed.Decision == validationPublished) != (report.Verdict == validation.Pass)) {
			return false
		}
		t.last = report
		t.decisions++
		t.published = observed.Decision == validationPublished
	case validationConflict:
		if !conflict {
			return false
		}
	case validationMismatch:
		if conflict || (matches && !report.FinishedAt.After(entry.At)) {
			return false
		}
	case validationInactive:
		if conflict || !matches {
			return false
		}
	case validationExhausted:
		if conflict || !matches || !withinWindow || budget || t.inactive {
			return false
		}
	default:
		return false
	}
	t.reports++
	validationIDs[observed.Request.ID] = true
	return true
}

func validPublicationEntry(project *projectState, record RevisionRecord, trace *publicationTrace, entry HistoryEntry) bool {
	published := record.Publication
	if published == nil || !trace.published || trace.confirmed ||
		(record.State != contracts.Accepted && record.State != contracts.Obsolete) {
		return false
	}
	staged := record.Staged
	observation := record.ValidationReports[trace.reports-1]
	report := contentReference(observation.Bytes)
	output, ok := project.acceptedOutput(record.Manifest.Task, publishedPatchOutput)
	if !ok || output.Artifact != staged.PatchRef || output.Contract != observation.Contract ||
		!entry.At.Equal(observation.At) || entry.Digest != report.Digest ||
		*published != (Publication{
			Candidate: staged.Identity, Patch: staged.PatchRef, Report: report,
			Contract: observation.Contract, Snapshot: staged.Snapshot,
			PlanRevision: record.Manifest.PlanRevision, PublishedAt: observation.At,
		}) {
		return false
	}
	trace.confirmed = true
	return true
}
