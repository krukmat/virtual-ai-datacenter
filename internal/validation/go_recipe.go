package validation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

const (
	GoRepository     = "https://github.com/" + Repository
	contractsPackage = "internal/contracts"
	plansPackage     = "internal/plans"
)

// GoEnvironment is the pinned isolation image for the public Go recipe.
func GoEnvironment() contracts.ArtifactRef { return SyntheticEnvironment() }

// GoChecks lists the externally observed checks for the public Go recipe.
func GoChecks() []contracts.AcceptanceCheck {
	return []contracts.AcceptanceCheck{{ID: "go-test", ExpectedResult: "success"}}
}

func recipeLocation(run RunIdentity) string {
	return run.Repository + "/" + run.Workflow + "@" + string(run.Commit)
}

// CheckGoRequest checks the Go recipe and independently selected CI identity
// before the coordinator consumes its only validation reservation.
func CheckGoRequest(request Request) error {
	if request.Base.Repository != GoRepository {
		return errors.New("unapproved Go repository")
	}
	return validateReportRequest(request)
}

func checkGoRecipe(request Request) error {
	if request.Composition != nil || request.Run.Attempt != "1" ||
		!matchesGoAcceptance(request.Acceptance, request.Run) {
		return errors.New("unapproved Go recipe or execution identity")
	}
	return nil
}

func matchesGoAcceptance(criteria contracts.AcceptanceCriteria, run RunIdentity) bool {
	return criteria.Environment == GoEnvironment() && slices.Equal(criteria.Checks, GoChecks()) &&
		criteria.Recipe.Location == recipeLocation(run)
}

// AllowsGoMaintenance checks the manifest perimeter of the public Go workflow.
// The isolated runner still verifies the actual patch and protected base tests.
func AllowsGoMaintenance(manifest contracts.TaskManifest) bool {
	run := RunIdentity{Repository: Repository, Workflow: Workflow, Commit: manifest.Base.Commit}
	scope := manifest.ChangeScope
	return manifest.Base.Repository == GoRepository && matchesGoAcceptance(manifest.Acceptance, run) &&
		!scope.AllowDependencyChanges && len(scope.Allowed) > 0 &&
		!slices.ContainsFunc(scope.Allowed, func(change contracts.AllowedChange) bool {
			return !goMaintenanceFile(change.Path) || len(change.Operations) != 1 || change.Operations[0] != contracts.ModifyFile
		})
}

func matchesGoRecipeBlob(ctx context.Context, repository string, request Request) bool {
	data, err := gitOutput(ctx, nil, maxSourceBytes, "-C", repository, "show", string(request.Run.Commit)+":"+Workflow)
	return err == nil && uint64(len(data)) == request.Acceptance.Recipe.SizeBytes &&
		sha256.Sum256(data) == request.Acceptance.Recipe.Digest
}

func goPackageFile(name string) bool {
	return contracts.ValidProposalPath(name) && strings.HasSuffix(name, ".go") &&
		(path.Dir(name) == contractsPackage || path.Dir(name) == plansPackage) &&
		!strings.HasPrefix(path.Base(name), ".") && !strings.HasPrefix(path.Base(name), "_")
}

func goMaintenanceFile(name string) bool {
	return goPackageFile(name) && !strings.HasSuffix(name, "_test.go")
}

func approvedGoEffect(diff []byte, declared []string, scope contracts.ChangeScope) bool {
	entries := strings.Split(string(diff), "\x00")
	if len(entries) != 2*len(declared)+1 || entries[len(entries)-1] != "" {
		return false
	}
	seen := make(map[string]bool, len(declared))
	for i := 0; i < len(entries)-1; i += 2 {
		fields := strings.Fields(entries[i])
		name := entries[i+1]
		if len(fields) != 5 || fields[0] != ":100644" || fields[1] != "100644" || fields[4] != "M" ||
			!goMaintenanceFile(name) || !slices.Contains(declared, name) || seen[name] ||
			!slices.ContainsFunc(scope.Allowed, func(change contracts.AllowedChange) bool {
				return change.Path == name && slices.Contains(change.Operations, contracts.ModifyFile)
			}) {
			return false
		}
		for _, protected := range scope.ProtectedPaths {
			if name == protected || strings.HasPrefix(name, protected+"/") {
				return false
			}
		}
		seen[name] = true
	}
	return true
}

func prepareGoSource(ctx context.Context, scratch, repository string, request Request, proposal contracts.PatchProposal) (string, error) {
	gitDir, raw, err := patchIndex(ctx, scratch, repository, request, proposal)
	if err != nil {
		return "", err
	}
	if !approvedGoEffect(raw, proposal.Files, request.Scope) {
		return "", errRejectedPatch
	}
	source := filepath.Join(scratch, "source")
	for _, directory := range []string{contractsPackage, plansPackage} {
		if err := os.MkdirAll(filepath.Join(source, directory), 0o755); err != nil {
			return "", err
		}
	}
	files, err := gitOutput(ctx, nil, maxOutputBytes, gitDir,
		"ls-files", "--stage", "-z", "--", "go.mod", contractsPackage, plansPackage)
	if err != nil {
		return "", err
	}
	budget := maxSourceBytes
	for entry := range strings.SplitSeq(strings.TrimSuffix(string(files), "\x00"), "\x00") {
		metadata, name, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(metadata)
		if !ok || len(fields) != 3 || fields[0] != "100644" || fields[2] != "0" ||
			(name != "go.mod" && !goPackageFile(name)) || budget == 0 {
			return "", errRejectedPatch
		}
		content, err := gitOutput(ctx, nil, budget, gitDir, "show", ":"+name)
		if err != nil || !utf8.Valid(content) || bytes.ContainsRune(content, 0) {
			return "", errRejectedPatch
		}
		budget -= len(content)
		if err := os.WriteFile(filepath.Join(source, name), content, 0o444); err != nil {
			return "", err
		}
	}
	return source, nil
}

func runGoCheck(ctx context.Context, name, source string, _ contracts.AcceptanceCheck) (bool, error) {
	result, err := runContainer(ctx, name, source, "/usr/bin/env",
		"GO111MODULE=on", "GOWORK=off", "GOSUMDB=off", "GOPATH=/tmp/go", "GOMAXPROCS=2",
		"/usr/local/go/bin/go", "test", "-mod=readonly", "-p", "2", "-count=1", "-vet=off",
		"./"+contractsPackage, "./"+plansPackage)
	if err != nil || result.exitCode != 0 || result.overflow {
		return false, err
	}
	for _, directory := range []string{contractsPackage, plansPackage} {
		if !strings.Contains(result.output, "ok  \tgithub.com/"+Repository+"/"+directory+"\t") {
			return false, nil
		}
	}
	return true, nil
}
