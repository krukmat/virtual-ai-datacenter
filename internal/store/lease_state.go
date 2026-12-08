package store

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
)

type operationIdentity struct {
	Destination horde.Destination
	Key         string
}

type nativeIdentity struct {
	Instance string
	UUID     string
}

type leaseIndex struct {
	attempts   map[string]*Lease
	operations map[operationIdentity]struct{}
	receipts   map[nativeIdentity]struct{}
}

func (i *leaseIndex) add(lease *Lease) bool {
	identity := lease.Identity
	operation := operationIdentity{lease.Request.Destination, lease.Request.OperationKey}
	if i.attempts[identity.AttemptID] != nil {
		return false
	}
	if _, used := i.operations[operation]; used {
		return false
	}
	if lease.Receipt != nil {
		ref := *lease.Receipt
		expected, valid := lease.Request.RequestReference(ref.RequestID)
		native := nativeIdentity{ref.Destination.Instance, ref.RequestID}
		if _, used := i.receipts[native]; used || !valid || ref != expected {
			return false
		}
		i.receipts[native] = struct{}{}
	}
	i.attempts[identity.AttemptID] = lease
	i.operations[operation] = struct{}{}
	return true
}

func (i *leaseIndex) validRevisionLeases(record RevisionRecord) bool {
	if record.Admission != nil && !record.Admission.valid() {
		return false
	}
	switch record.State {
	case contracts.Received, contracts.Blocked, contracts.Rejected:
		return record.Admission == nil && len(record.Attempts) == 0
	case contracts.Replan, contracts.Exhausted:
		if record.Admission == nil {
			return len(record.Attempts) == 0
		}
	case contracts.Ready, contracts.InProgress, contracts.Validating, contracts.Accepted, contracts.Canceled:
		if record.Admission == nil {
			return false
		}
	case contracts.Obsolete:
	default:
		return false
	}

	var previous *Lease
	budget := record.Manifest.Budget
	for n := range record.Attempts {
		lease := &record.Attempts[n]
		expected, err := nextLeaseGeneration(previous)
		if record.Admission == nil || !boundedLeaseID(lease.Identity.AttemptID) ||
			lease.Identity.Revision != record.Manifest.Task || err != nil || lease.Identity.Generation != expected ||
			lease.Snapshot != record.Admission.Snapshot || !validProfileRef(lease.Profile) ||
			!boundedLeaseID(lease.Request.Destination.Instance) || !boundedLeaseID(lease.Request.Destination.Account) ||
			lease.ExpiresAt.IsZero() || lease.ExpiresAt.Location() != time.UTC ||
			lease.ExpiresAt.After(record.Manifest.Budget.Deadline) ||
			(!lease.ReplayUntil.IsZero() && (lease.ReplayUntil.Location() != time.UTC || lease.ReplayUntil.After(lease.ExpiresAt))) ||
			!lease.Request.MatchesBody(lease.Body) || !debitLease(&budget, lease.Request) || !i.add(lease) ||
			(lease.EndedBy == "" && n != len(record.Attempts)-1) ||
			(lease.EndedBy != "" && !closeCause(lease.EndedBy)) ||
			(lease.EndedBy == RevisionObsoleted && (record.State != contracts.Obsolete || n != len(record.Attempts)-1)) ||
			(lease.EndedBy == LeaseCompleted && lease.Receipt == nil) {
			return false
		}
		previous = lease
	}
	active := previous != nil && previous.EndedBy == ""
	if active != (record.State == contracts.InProgress) {
		return false
	}
	if active {
		return record.Admission.Profile == previous.Profile && record.Admission.matches(previous.Request)
	}
	switch record.State {
	case contracts.Accepted:
		return previous != nil && previous.EndedBy == LeaseCompleted
	case contracts.Validating, contracts.Canceled, contracts.Replan, contracts.Exhausted:
		return previous != nil
	default:
		return true
	}
}

type leaseHistory struct {
	reserved bool
	bound    bool
	closed   bool
}

func (h *leaseHistory) observe(entry HistoryEntry, record RevisionRecord, lease *Lease) bool {
	if lease == nil || entry.Generation != lease.Identity.Generation ||
		record.Manifest.Task != lease.Identity.Revision || entry.Digest != lease.Request.BodySHA256 ||
		!validLeaseActor(entry.Actor) {
		return false
	}
	switch entry.Cause {
	case LeaseReserved:
		if h.reserved || !entry.At.Before(lease.ExpiresAt) || entry.NativeID != "" ||
			(!lease.ReplayUntil.IsZero() && !entry.At.Before(lease.ReplayUntil)) ||
			lease.ExpiresAt.Sub(entry.At) > record.Manifest.Budget.GenerationWindow {
			return false
		}
		h.reserved = true
	case LeaseReceiptBound:
		if !h.reserved || h.closed || h.bound || lease.Receipt == nil ||
			entry.NativeID != lease.Receipt.RequestID || !entry.At.Before(lease.ExpiresAt) {
			return false
		}
		h.bound = true
	case LeaseReceiptConflict:
		ref, valid := lease.Request.RequestReference(entry.NativeID)
		return h.reserved && !h.closed && valid && ref.RequestID == entry.NativeID && entry.At.Before(lease.ExpiresAt)
	default:
		if !closeCause(entry.Cause) || !h.reserved || h.closed || lease.EndedBy != entry.Cause || entry.NativeID != "" {
			return false
		}
		if (entry.Cause == LeaseExpired && entry.At.Before(lease.ExpiresAt)) ||
			((entry.Cause == LeaseCompleted || entry.Cause == LeaseFailed || entry.Cause == LeaseUncertain) && !entry.At.Before(lease.ExpiresAt)) ||
			(entry.Cause == LeaseCompleted && !h.bound) {
			return false
		}
		closedState := closedRevisionState(entry.Cause, record.Manifest.Budget.Deadline, entry.At)
		if entry.Cause == LeaseCompleted &&
			(record.State == contracts.Accepted || (record.State == contracts.Canceled && record.Staged != nil)) {
			closedState = record.State
		}
		if record.latestLease().Identity == lease.Identity && record.State != contracts.Obsolete &&
			record.State != contracts.Ready && record.State != closedState {
			return false
		}
		h.closed = true
	}
	return true
}

// remainingLeaseMargin bounds the JSON growth from one binding and one closure.
// Sampling uses the actual immutable fields plus the longest allowed actor and
// UTC timestamp. A history append adds at most one comma. Existing map keys
// do not change upon binding or retirement.
func remainingLeaseMargin(record RevisionRecord, lease *Lease) (int, error) {
	at := time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)
	// Every byte of a valid actor can expand to at most six JSON bytes.
	actor := strings.Repeat("\x00", maxLeaseActorBytes)
	const uuid = "00000000-0000-0000-0000-000000000000"

	empty, err := json.Marshal(Lease{})
	if err != nil {
		return 0, err
	}
	margin := 0
	if lease.Receipt == nil {
		ref, _ := lease.Request.RequestReference(uuid)
		bound, err := json.Marshal(Lease{Receipt: &ref})
		if err != nil {
			return 0, err
		}
		entry, err := json.Marshal(leaseEntry(record, lease, LeaseReceiptBound, at, actor, uuid))
		if err != nil {
			return 0, err
		}
		margin += len(bound) - len(empty) + len(entry) + 1
	}

	// Bound closure independently so fewer bytes used by binding stay reusable.
	longest := 0
	for _, cause := range []HistoryCause{LeaseCompleted, LeaseFailed, LeaseCanceled, LeaseExpired, RevisionObsoleted} {
		entry, err := json.Marshal(leaseEntry(record, lease, cause, at, actor, ""))
		if err != nil {
			return 0, err
		}
		closed, err := json.Marshal(Lease{EndedBy: cause})
		if err != nil {
			return 0, err
		}
		state := closedRevisionState(cause, record.Manifest.Budget.Deadline, time.Time{})
		stateDelta := max(0, len(state)-len(contracts.InProgress), len(contracts.Exhausted)-len(contracts.InProgress))
		longest = max(longest, len(closed)-len(empty)+len(entry)+1+stateDelta)
	}
	return margin + longest, nil
}

func (s *storeState) checkLeaseCapacity(payloadBytes int) error {
	remaining := maxStateSize - headerSize - payloadBytes
	for _, project := range s.Projects {
		for _, task := range project.Tasks {
			record := task.Revisions[task.Current]
			if record.State != contracts.InProgress {
				continue
			}
			margin, err := remainingLeaseMargin(record, record.latestLease())
			if err != nil {
				return err
			}
			remaining -= margin
			if remaining < 0 {
				return errDiskStoreTooLarge
			}
		}
	}
	if remaining < 0 {
		return errDiskStoreTooLarge
	}
	return nil
}
