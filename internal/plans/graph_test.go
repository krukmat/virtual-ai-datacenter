package plans_test

import (
	"slices"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/plans"
)

func task(id contracts.TaskID, revision contracts.Revision) contracts.TaskRevision {
	return contracts.TaskRevision{ProjectID: "project", TaskID: id, Revision: revision}
}

func TestGraphOrdersAndFindsDependents(t *testing.T) {
	libFirst, libSecond := task("lib", 1), task("lib", 2)
	compile, lint, pack := task("compile", 1), task("lint", 1), task("package", 1)
	docs := task("z-docs", 1)
	dependencies := map[contracts.TaskRevision][]contracts.TaskRevision{
		pack:      {compile, lint},
		libSecond: nil,
		compile:   {libSecond, libSecond},
		docs:      nil,
		lint:      {libFirst},
		libFirst:  nil,
	}
	graph, err := plans.NewGraph(dependencies)
	if err != nil {
		t.Fatal(err)
	}
	order := []contracts.TaskRevision{libFirst, libSecond, compile, lint, pack, docs}
	if got := graph.Order(); !slices.Equal(got, order) {
		t.Errorf("order = %v, want %v", got, order)
	}

	for _, test := range []struct {
		name  string
		roots []contracts.TaskRevision
		want  []contracts.TaskRevision
	}{
		{name: "shared transitive dependent", roots: []contracts.TaskRevision{libSecond, libFirst}, want: []contracts.TaskRevision{compile, lint, pack}},
		{name: "duplicate and overlapping roots", roots: []contracts.TaskRevision{libFirst, lint, libFirst}, want: []contracts.TaskRevision{pack}},
		{name: "separate vertex", roots: []contracts.TaskRevision{docs}},
		{name: "no roots"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := graph.Dependents(test.roots...)
			if err != nil || !slices.Equal(got, test.want) {
				t.Errorf("dependents = %v, %v; want %v", got, err, test.want)
			}
		})
	}
	if got, err := graph.Dependents(libFirst, task("unknown", 1)); err == nil || len(got) != 0 {
		t.Errorf("unknown root returned %v, %v", got, err)
	}
}

func TestGraphKeepsIndependentRevisions(t *testing.T) {
	first, second := task("first", 1), task("second", 1)
	dependencies := map[contracts.TaskRevision][]contracts.TaskRevision{first: nil, second: {first}}
	graph, err := plans.NewGraph(dependencies)
	if err != nil {
		t.Fatal(err)
	}
	dependencies[second][0] = second
	delete(dependencies, first)
	graph.Order()[0] = second
	if want := []contracts.TaskRevision{first, second}; !slices.Equal(graph.Order(), want) {
		t.Fatalf("graph order changed: %v", graph.Order())
	}
	for range 2 {
		got, err := graph.Dependents(first)
		if err != nil || !slices.Equal(got, []contracts.TaskRevision{second}) {
			t.Fatalf("graph dependents changed: %v, %v", got, err)
		}
		got[0] = first
	}
}

func TestNewGraphRejectsInvalidDependencies(t *testing.T) {
	first, second, unrelated := task("first", 1), task("second", 1), task("unrelated", 1)
	otherProject := first
	otherProject.ProjectID = "other"
	missingProject := first
	missingProject.ProjectID = ""
	for _, test := range []struct {
		name         string
		dependencies map[contracts.TaskRevision][]contracts.TaskRevision
	}{
		{name: "empty project ID", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{missingProject: nil}},
		{name: "blank task ID", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{task(" ", 1): nil}},
		{name: "zero revision", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{task("first", 0): nil}},
		{name: "mixed projects", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{first: nil, otherProject: nil}},
		{name: "missing dependency", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{first: {second}}},
		{name: "self-reference", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{first: {first}}},
		{name: "cycle with unrelated vertex", dependencies: map[contracts.TaskRevision][]contracts.TaskRevision{first: {second}, second: {first}, unrelated: nil}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if graph, err := plans.NewGraph(test.dependencies); err == nil || graph != nil {
				t.Errorf("invalid graph returned %v, %v", graph, err)
			}
		})
	}
}
