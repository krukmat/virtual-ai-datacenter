package contracts

import (
	"io/fs"
	"strings"
)

// PatchProposal is the shape of the model's JSON output. The diff and file
// list are untrusted until the coordinator checks them against the contract.
type PatchProposal struct {
	Patch string   `json:"patch"`
	Files []string `json:"files"`
}

// ValidProposalPath reports whether name is a lexical repository-relative
// path in a proposal. Repository and filesystem checks happen during validation.
func ValidProposalPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00\r\n")
}

// ValidCommitID reports whether the commit is a full lowercase Git object ID.
func ValidCommitID(commit CommitID) bool {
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
