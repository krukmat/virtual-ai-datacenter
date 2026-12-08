// Package artifacts checks patch proposals before staging.
package artifacts

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

// PatchMetadata records the supplied base, the exact patch bytes' digest and
// size, and a copy of the paths declared by the producer.
type PatchMetadata struct {
	Base          contracts.GitBase
	Digest        contracts.SHA256
	SizeBytes     uint64
	DeclaredFiles []string
}

// ValidateProposal checks the syntax of the supplied base and checks decoded
// patch text and declared paths against the scope. It hashes the original bytes
// and matches paths lexically, with exact allows and protected subtrees. The
// diff format, checkout, effective paths, operations, and permissions require
// independent validation before running the proposed code.
func ValidateProposal(proposal contracts.PatchProposal, base contracts.GitBase, scope contracts.ChangeScope) (PatchMetadata, error) {
	if base.Repository == "" || !validCommitID(base.Commit) {
		return PatchMetadata{}, errors.New("patch base requires a repository and a full lowercase hexadecimal commit ID")
	}
	if scope.MaxBytes == 0 || scope.MaxFiles == 0 {
		return PatchMetadata{}, errors.New("patch scope requires positive byte and file limits")
	}
	size := uint64(len(proposal.Patch))
	if size == 0 || size > scope.MaxBytes || !utf8.ValidString(proposal.Patch) || strings.ContainsRune(proposal.Patch, 0) {
		return PatchMetadata{}, errors.New("patch must be nonempty UTF-8 text without NUL within the byte limit")
	}
	if len(proposal.Files) == 0 || uint64(len(proposal.Files)) > scope.MaxFiles {
		return PatchMetadata{}, errors.New("patch must declare at least one path within the file limit")
	}
	if err := validateDeclaredPaths(proposal.Files, scope); err != nil {
		return PatchMetadata{}, err
	}
	return PatchMetadata{
		Base:          base,
		Digest:        sha256.Sum256([]byte(proposal.Patch)),
		SizeBytes:     size,
		DeclaredFiles: append([]string(nil), proposal.Files...),
	}, nil
}

func validCommitID(commit contracts.CommitID) bool {
	if len(commit) != 40 && len(commit) != 64 {
		return false
	}
	for _, char := range commit {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

func validateDeclaredPaths(files []string, scope contracts.ChangeScope) error {
	allowed := make(map[string]struct{}, len(scope.Allowed))
	for index, change := range scope.Allowed {
		if !contracts.ValidProposalPath(change.Path) {
			return fmt.Errorf("invalid allowed path at index %d", index)
		}
		allowed[change.Path] = struct{}{}
	}
	for index, name := range scope.ProtectedPaths {
		if !contracts.ValidProposalPath(name) {
			return fmt.Errorf("invalid protected path at index %d", index)
		}
	}

	seen := make(map[string]struct{}, len(files))
	for index, name := range files {
		if !contracts.ValidProposalPath(name) {
			return fmt.Errorf("invalid declared path at index %d", index)
		}
		if _, exists := seen[name]; exists {
			return fmt.Errorf("duplicate declared path at index %d", index)
		}
		for _, protected := range scope.ProtectedPaths {
			if name == protected || strings.HasPrefix(name, protected+"/") {
				return fmt.Errorf("protected declared path at index %d", index)
			}
		}
		if _, exists := allowed[name]; !exists {
			return fmt.Errorf("declared path at index %d is outside the allowed scope", index)
		}
		seen[name] = struct{}{}
	}
	return nil
}
