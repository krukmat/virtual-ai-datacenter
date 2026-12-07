package contracts

// PatchProposal is the shape of the model's JSON output. The diff and file
// list are untrusted until the coordinator checks them against the contract.
type PatchProposal struct {
	Patch string   `json:"patch"`
	Files []string `json:"files"`
}
