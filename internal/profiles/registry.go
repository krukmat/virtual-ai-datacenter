package profiles

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	ErrProfileNotFound    = errors.New("profile revision not found")
	ErrProfileNotYetValid = errors.New("profile approval has not started")
	ErrProfileExpired     = errors.New("profile approval expired")
	ErrProfileRevoked     = errors.New("profile revision revoked")
	ErrInvalidLookupTime  = errors.New("profile lookup requires an evaluation instant")
)

// Revocation takes effect at At for the specified profile revision.
type Revocation struct {
	Ref Ref
	At  time.Time
}

type record struct {
	profile   Profile
	revokedAt time.Time
}

// Registry is an immutable view of one supplied profile and revocation snapshot.
// It supports concurrent lookups.
type Registry struct {
	records map[Ref]record
}

// NewRegistry validates and independently retains records from the project's trusted snapshot.
// It takes the project's approval decisions as inputs.
func NewRegistry(snapshot []Profile, revocations []Revocation) (*Registry, error) {
	records := make(map[Ref]record, len(snapshot))
	for i, profile := range snapshot {
		profile.Approval.ApprovedAt = profile.Approval.ApprovedAt.UTC()
		profile.Approval.ExpiresAt = profile.Approval.ExpiresAt.UTC()
		profile.Evidence.At = profile.Evidence.At.UTC()
		if err := profile.validate(); err != nil {
			return nil, fmt.Errorf("profile %d: %w", i, err)
		}
		if _, exists := records[profile.Ref]; exists {
			return nil, fmt.Errorf("profile %d: duplicate profile revision", i)
		}
		records[profile.Ref] = record{profile: cloneProfile(profile)}
	}
	for i, revocation := range revocations {
		entry, exists := records[revocation.Ref]
		if !exists {
			return nil, fmt.Errorf("revocation %d: %w", i, ErrProfileNotFound)
		}
		if revocation.At.IsZero() || !entry.revokedAt.IsZero() {
			return nil, fmt.Errorf("revocation %d: missing date or duplicate profile revocation", i)
		}
		entry.revokedAt = revocation.At.UTC()
		records[revocation.Ref] = entry
	}
	return &Registry{records: records}, nil
}

// Lookup returns an independent copy of the exact revision, including historical records.
func (r *Registry) Lookup(ref Ref) (Profile, bool) {
	entry, exists := r.records[ref]
	if !exists {
		return Profile{}, false
	}
	return cloneProfile(entry.profile), true
}

// Active returns an independent copy if the exact revision is within its approval
// window and revocation has not taken effect. The caller supplies the evaluation time.
func (r *Registry) Active(ref Ref, at time.Time) (Profile, error) {
	if at.IsZero() {
		return Profile{}, ErrInvalidLookupTime
	}
	entry, exists := r.records[ref]
	if !exists {
		return Profile{}, ErrProfileNotFound
	}
	if at.Before(entry.profile.Approval.ApprovedAt) {
		return Profile{}, ErrProfileNotYetValid
	}
	if !entry.revokedAt.IsZero() && !at.Before(entry.revokedAt) {
		return Profile{}, ErrProfileRevoked
	}
	if !at.Before(entry.profile.Approval.ExpiresAt) {
		return Profile{}, ErrProfileExpired
	}
	return cloneProfile(entry.profile), nil
}

func cloneProfile(profile Profile) Profile {
	profile.Scope.Languages = slices.Clone(profile.Scope.Languages)
	profile.Scope.Tools = slices.Clone(profile.Scope.Tools)
	profile.DataPolicy.Destinations = slices.Clone(profile.DataPolicy.Destinations)
	for i := range profile.DataPolicy.Destinations {
		destination := &profile.DataPolicy.Destinations[i]
		destination.WorkerIDs = slices.Clone(destination.WorkerIDs)
	}
	profile.Evidence.Artifacts = slices.Clone(profile.Evidence.Artifacts)
	profile.Evidence.Exclusions = slices.Clone(profile.Evidence.Exclusions)
	if profile.Compatibility != nil {
		compatibility := *profile.Compatibility
		compatibility.Observations = slices.Clone(compatibility.Observations)
		for i := range compatibility.Observations {
			compatibility.Observations[i].ObservedAt = compatibility.Observations[i].ObservedAt.UTC()
		}
		profile.Compatibility = &compatibility
	}
	return profile
}
