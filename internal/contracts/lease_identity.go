package contracts

// LeaseIdentity fences one attempt of an immutable task revision.
type LeaseIdentity struct {
	Revision   TaskRevision
	AttemptID  string
	Generation uint64
}
