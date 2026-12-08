package store

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

type profileRegistryState struct {
	Profiles    []profiles.Profile    `json:"profiles"`
	Revocations []profiles.Revocation `json:"revocations,omitempty"`
}

func (p *projectState) profileRegistry() (*profiles.Registry, error) {
	if p == nil || p.ProfileRegistry == nil {
		return profiles.NewRegistry(nil, nil)
	}
	return profiles.NewRegistry(p.ProfileRegistry.Profiles, p.ProfileRegistry.Revocations)
}

func (p *projectState) validProfileRegistry(projectID contracts.ProjectID) bool {
	if p.ProfileRegistry == nil {
		return true
	}
	if len(p.ProfileRegistry.Profiles) == 0 {
		return false
	}
	for _, profile := range p.ProfileRegistry.Profiles {
		if profile.Approval.ProjectID != projectID || !validProfileRef(profile.Ref) {
			return false
		}
	}
	_, err := p.profileRegistry()
	return err == nil
}

// RecordProfile persists the exact project approval issued by the trusted caller.
// Replaying the same approval returns the stored profile.
func (s *Store) RecordProfile(profile profiles.Profile) (profiles.Profile, error) {
	projectID := profile.Approval.ProjectID
	if !validID(string(projectID)) || !validProfileRef(profile.Ref) {
		return profiles.Profile{}, ErrInvalidInput
	}
	input, err := profiles.NewRegistry([]profiles.Profile{profile}, nil)
	if err != nil {
		return profiles.Profile{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	profile, _ = input.Lookup(profile.Ref)
	encoded, err := json.Marshal(profile)
	if err != nil {
		return profiles.Profile{}, fmt.Errorf("%w: encode profile: %v", ErrInvalidInput, err)
	}
	var decoded profiles.Profile
	// JSON replaces invalid UTF-8. Refuse any approval whose content would change.
	if err := json.Unmarshal(encoded, &decoded); err != nil || !reflect.DeepEqual(profile, decoded) {
		return profiles.Profile{}, fmt.Errorf("%w: profile must round-trip without changes", ErrInvalidInput)
	}

	var result profiles.Profile
	var outcome error
	err = s.updateState(func(state *storeState) bool {
		project := state.Projects[projectID]
		registry, err := project.profileRegistry()
		if err != nil {
			outcome = err
			return false
		}
		if existing, ok := registry.Lookup(profile.Ref); ok {
			if !reflect.DeepEqual(existing, profile) {
				outcome = ErrIdentityConflict
				return false
			}
			result = existing
			return false
		}
		if project == nil {
			project = &projectState{
				Events: make(map[contracts.EventID]EventRecord),
				Tasks:  make(map[contracts.TaskID]*taskState),
			}
			state.Projects[projectID] = project
		}
		if project.ProfileRegistry == nil {
			project.ProfileRegistry = &profileRegistryState{}
		}
		project.ProfileRegistry.Profiles = append(project.ProfileRegistry.Profiles, profile)
		result = profile
		return true
	})
	if err != nil {
		return profiles.Profile{}, err
	}
	return result, outcome
}

// RevokeProfile records an effective revocation of the exact approved revision.
func (s *Store) RevokeProfile(projectID contracts.ProjectID, revocation profiles.Revocation) error {
	if !validID(string(projectID)) || !validProfileRef(revocation.Ref) || revocation.At.IsZero() {
		return ErrInvalidInput
	}
	revocation.At = revocation.At.UTC()
	var outcome error
	err := s.updateState(func(state *storeState) bool {
		project := state.Projects[projectID]
		registry, err := project.profileRegistry()
		if err != nil {
			outcome = err
			return false
		}
		if _, ok := registry.Lookup(revocation.Ref); !ok {
			outcome = profiles.ErrProfileNotFound
			return false
		}
		for _, existing := range project.ProfileRegistry.Revocations {
			if existing.Ref == revocation.Ref {
				if !existing.At.Equal(revocation.At) {
					outcome = ErrIdentityConflict
				}
				return false
			}
		}
		project.ProfileRegistry.Revocations = append(project.ProfileRegistry.Revocations, revocation)
		return true
	})
	if err != nil {
		return err
	}
	return outcome
}

// LookupProfile retrieves the exact project approval, including after revocation.
func (s *Store) LookupProfile(projectID contracts.ProjectID, ref profiles.Ref) (profiles.Profile, error) {
	state, err := s.readState()
	if err != nil {
		return profiles.Profile{}, err
	}
	registry, err := state.Projects[projectID].profileRegistry()
	if err != nil {
		return profiles.Profile{}, err
	}
	profile, ok := registry.Lookup(ref)
	if !ok {
		return profiles.Profile{}, profiles.ErrProfileNotFound
	}
	return profile, nil
}

// ActiveProfile evaluates one project approval at the supplied instant.
func (s *Store) ActiveProfile(projectID contracts.ProjectID, ref profiles.Ref, at time.Time) (profiles.Profile, error) {
	state, err := s.readState()
	if err != nil {
		return profiles.Profile{}, err
	}
	return state.Projects[projectID].activeProfile(projectID, ref, at)
}

// activeProfile also serves callers holding the store's mutation lock.
func (p *projectState) activeProfile(projectID contracts.ProjectID, ref profiles.Ref, at time.Time) (profiles.Profile, error) {
	registry, err := p.profileRegistry()
	if err != nil {
		return profiles.Profile{}, err
	}
	profile, err := registry.Active(ref, at)
	if err != nil {
		return profiles.Profile{}, err
	}
	if profile.Approval.ProjectID != projectID {
		return profiles.Profile{}, profiles.ErrProfileNotFound
	}
	return profile, nil
}
