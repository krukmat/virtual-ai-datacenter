// Package plans models dependencies between immutable task revisions.
package plans

import (
	"cmp"
	"container/heap"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// Graph is an immutable dependency graph for one project.
type Graph struct {
	order      []contracts.TaskRevision
	dependents map[contracts.TaskRevision][]contracts.TaskRevision
}

// NewGraph builds a graph from a complete map of revisions to their direct
// dependencies. A revision with no dependencies is still a map key. Multiple
// references to the same dependency of a revision form a single edge.
func NewGraph(dependencies map[contracts.TaskRevision][]contracts.TaskRevision) (*Graph, error) {
	revisions := slices.Collect(maps.Keys(dependencies))
	slices.SortFunc(revisions, compareRevisions)
	dependents := make(map[contracts.TaskRevision][]contracts.TaskRevision, len(revisions))
	for _, revision := range revisions {
		projectID, taskID := string(revision.ProjectID), string(revision.TaskID)
		if projectID == "" || strings.TrimSpace(projectID) != projectID ||
			taskID == "" || strings.TrimSpace(taskID) != taskID || revision.Revision == 0 {
			return nil, fmt.Errorf("invalid task revision %v", revision)
		}
		if revision.ProjectID != revisions[0].ProjectID {
			return nil, errors.New("task dependency graph requires a single project")
		}
		dependents[revision] = nil
	}

	indegree := make(map[contracts.TaskRevision]int, len(revisions))
	for _, revision := range revisions {
		parents := dependencies[revision]
		seen := make(map[contracts.TaskRevision]struct{}, len(parents))
		for _, parent := range parents {
			if parent == revision {
				return nil, fmt.Errorf("task revision %v depends on itself", revision)
			}
			if _, exists := dependents[parent]; !exists {
				return nil, fmt.Errorf("task revision %v depends on unknown revision %v", revision, parent)
			}
			if _, duplicate := seen[parent]; duplicate {
				continue
			}
			seen[parent] = struct{}{}
			dependents[parent] = append(dependents[parent], revision)
		}
		indegree[revision] = len(seen)
	}

	order := topologicalOrder(indegree, dependents)
	if len(order) != len(revisions) {
		return nil, errors.New("task dependency graph contains a cycle")
	}
	return &Graph{order: order, dependents: dependents}, nil
}

// Order returns a copy of the complete dependency-first order. Among available
// revisions, the lower task ID comes first, followed by the lower revision.
func (g *Graph) Order() []contracts.TaskRevision {
	return slices.Clone(g.order)
}

// Dependents returns transitive dependents of the supplied roots in graph
// order, omitting all roots. An unknown root makes the whole query fail.
func (g *Graph) Dependents(roots ...contracts.TaskRevision) ([]contracts.TaskRevision, error) {
	rootSet := make(map[contracts.TaskRevision]bool, len(roots))
	reachable := make(map[contracts.TaskRevision]bool, len(roots))
	for _, root := range roots {
		if _, exists := g.dependents[root]; !exists {
			return nil, fmt.Errorf("unknown root revision %v", root)
		}
		rootSet[root] = true
		reachable[root] = true
	}

	var result []contracts.TaskRevision
	for _, revision := range g.order {
		if !reachable[revision] {
			continue
		}
		if !rootSet[revision] {
			result = append(result, revision)
		}
		for _, dependent := range g.dependents[revision] {
			reachable[dependent] = true
		}
	}
	return result, nil
}

func topologicalOrder(indegree map[contracts.TaskRevision]int, dependents map[contracts.TaskRevision][]contracts.TaskRevision) []contracts.TaskRevision {
	var ready revisionQueue
	for revision, count := range indegree {
		if count == 0 {
			ready = append(ready, revision)
		}
	}
	heap.Init(&ready)
	order := make([]contracts.TaskRevision, 0, len(indegree))
	for ready.Len() > 0 {
		revision := heap.Pop(&ready).(contracts.TaskRevision)
		order = append(order, revision)
		for _, dependent := range dependents[revision] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				heap.Push(&ready, dependent)
			}
		}
	}
	return order
}

func compareRevisions(left, right contracts.TaskRevision) int {
	return cmp.Or(cmp.Compare(left.TaskID, right.TaskID), cmp.Compare(left.Revision, right.Revision),
		cmp.Compare(left.ProjectID, right.ProjectID))
}

type revisionQueue []contracts.TaskRevision

func (q revisionQueue) Len() int { return len(q) }
func (q revisionQueue) Less(i, j int) bool {
	return compareRevisions(q[i], q[j]) < 0
}
func (q revisionQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }

func (q *revisionQueue) Push(value any) {
	*q = append(*q, value.(contracts.TaskRevision))
}

func (q *revisionQueue) Pop() any {
	last := len(*q) - 1
	revision := (*q)[last]
	(*q)[last] = contracts.TaskRevision{}
	*q = (*q)[:last]
	return revision
}
