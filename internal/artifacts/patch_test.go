package artifacts_test

import (
	"crypto/sha256"
	"slices"
	"strings"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/artifacts"
	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

const (
	patch = "--- a/src/main.go\r\n+++ b/src/main.go\r\n@@ -1 +1 @@\r\n-hi\r\n+holá\r\n"
	file  = "src/main.go"
)

func proposalFixture() (contracts.PatchProposal, contracts.GitBase, contracts.ChangeScope) {
	proposal := contracts.PatchProposal{Patch: patch, Files: []string{file}}
	base := contracts.GitBase{Repository: "project", Commit: "0123456789abcdef0123456789abcdef01234567"}
	scope := contracts.ChangeScope{
		Allowed:  []contracts.AllowedChange{{Path: file, Operations: []contracts.ChangeOperation{contracts.ModifyFile}}},
		MaxBytes: uint64(len(patch)),
		MaxFiles: 1,
	}
	return proposal, base, scope
}

func TestValidateProposalRecordsExactArtifact(t *testing.T) {
	proposal, base, scope := proposalFixture()
	// This protection covers only a complete path segment.
	scope.ProtectedPaths = []string{"src/main"}
	metadata, err := artifacts.ValidateProposal(proposal, base, scope)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Base != base || metadata.SizeBytes != uint64(len(patch)) {
		t.Fatalf("unexpected metadata: %+v", metadata)
	}
	if want := sha256.Sum256([]byte(patch)); metadata.Digest != want {
		t.Errorf("digest = %x, want %x", metadata.Digest, want)
	}
	proposal.Files[0] = "src/other.go"
	if !slices.Equal(metadata.DeclaredFiles, []string{file}) {
		t.Errorf("declared files changed with proposal: %v", metadata.DeclaredFiles)
	}

	proposal, base, scope = proposalFixture()
	base.Commit = contracts.CommitID(strings.Repeat("a", 64))
	if _, err := artifacts.ValidateProposal(proposal, base, scope); err != nil {
		t.Errorf("full SHA-256 commit ID rejected: %v", err)
	}
}

func TestValidateProposalRejectsInvalidBase(t *testing.T) {
	proposal, base, scope := proposalFixture()
	for _, invalid := range []contracts.GitBase{
		{Commit: base.Commit},
		{Repository: base.Repository},
		{Repository: base.Repository, Commit: "refs/heads/main"},
		{Repository: base.Repository, Commit: base.Commit[:39]},
		{Repository: base.Repository, Commit: "A" + base.Commit[1:]},
		{Repository: base.Repository, Commit: "g" + base.Commit[1:]},
	} {
		if _, err := artifacts.ValidateProposal(proposal, invalid, scope); err == nil {
			t.Errorf("invalid base accepted: %+v", invalid)
		}
	}
}

func TestValidateProposalRejectsInvalidPatchAndLimits(t *testing.T) {
	for name, change := range map[string]func(*contracts.PatchProposal, *contracts.ChangeScope){
		"zero byte limit": func(_ *contracts.PatchProposal, scope *contracts.ChangeScope) { scope.MaxBytes = 0 },
		"zero file limit": func(_ *contracts.PatchProposal, scope *contracts.ChangeScope) { scope.MaxFiles = 0 },
		"byte limit":      func(_ *contracts.PatchProposal, scope *contracts.ChangeScope) { scope.MaxBytes-- },
		"file limit": func(proposal *contracts.PatchProposal, scope *contracts.ChangeScope) {
			const secondFile = "src/other.go"
			proposal.Files = append(proposal.Files, secondFile)
			scope.Allowed = append(scope.Allowed, contracts.AllowedChange{Path: secondFile})
		},
		"empty patch":       func(proposal *contracts.PatchProposal, _ *contracts.ChangeScope) { proposal.Patch = "" },
		"invalid UTF-8":     func(proposal *contracts.PatchProposal, _ *contracts.ChangeScope) { proposal.Patch = "\xff" },
		"NUL":               func(proposal *contracts.PatchProposal, _ *contracts.ChangeScope) { proposal.Patch = "a\x00b" },
		"no declared files": func(proposal *contracts.PatchProposal, _ *contracts.ChangeScope) { proposal.Files = nil },
	} {
		t.Run(name, func(t *testing.T) {
			proposal, base, scope := proposalFixture()
			change(&proposal, &scope)
			if _, err := artifacts.ValidateProposal(proposal, base, scope); err == nil {
				t.Fatal("invalid proposal or scope was accepted")
			}
		})
	}
}

func TestValidateProposalRejectsInvalidDeclaredPaths(t *testing.T) {
	for _, name := range []string{".", "/src/main.go", "src//main.go", "src/../main.go", "src\\main.go", "src:main.go", "src/\x00main.go"} {
		proposal, base, scope := proposalFixture()
		proposal.Files[0] = name
		if _, err := artifacts.ValidateProposal(proposal, base, scope); err == nil || !strings.Contains(err.Error(), "invalid declared path") {
			t.Errorf("expected a syntax error for declared path %q, got %v", name, err)
		}
	}

	proposal, base, scope := proposalFixture()
	proposal.Files = append(proposal.Files, file)
	scope.MaxFiles = 2
	if _, err := artifacts.ValidateProposal(proposal, base, scope); err == nil {
		t.Fatal("duplicate declared path accepted")
	}
}

func TestValidateProposalEnforcesDeclaredPathScope(t *testing.T) {
	for _, test := range []struct {
		name      string
		allowed   []string
		protected []string
	}{
		{name: "different path", allowed: []string{"src/other.go"}},
		{name: "allow requires exact path", allowed: []string{"src"}},
		{name: "allow is case-sensitive", allowed: []string{"src/MAIN.go"}},
		{name: "protected path overrides allow", allowed: []string{file}, protected: []string{file}},
		{name: "protected subtree overrides allow", allowed: []string{file}, protected: []string{"src"}},
		{name: "noncanonical allowed path", allowed: []string{file, "./" + file}},
		{name: "noncanonical protected path", allowed: []string{file}, protected: []string{"./" + file}},
	} {
		t.Run(test.name, func(t *testing.T) {
			proposal, base, scope := proposalFixture()
			scope.Allowed = nil
			for _, name := range test.allowed {
				scope.Allowed = append(scope.Allowed, contracts.AllowedChange{Path: name})
			}
			scope.ProtectedPaths = test.protected
			if _, err := artifacts.ValidateProposal(proposal, base, scope); err == nil {
				t.Fatal("invalid path scope was accepted")
			}
		})
	}
}
