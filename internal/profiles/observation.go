package profiles

import (
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// CapabilityObservation records what one source reported at a given instant.
// Source identifies the catalog, report or publisher. An empty WorkerID denotes
// a service-wide observation, which cannot establish the capabilities of a worker.
type CapabilityObservation struct {
	Source               string
	ObservedAt           time.Time
	ServiceID            string
	WorkerID             string
	Model                string
	MaxContextTokens     uint64
	MaxOutputTokens      uint64
	SupportsChat         bool
	SupportsStrictSchema bool
	Available            bool
}

// ProvenanceObservation records a claim about a worker's variant with any
// associated references. The source and time belong to this claim.
type ProvenanceObservation struct {
	Source     string
	ObservedAt time.Time
	ServiceID  string
	WorkerID   string
	Variant    Variant
	Artifacts  []contracts.ArtifactRef
}
