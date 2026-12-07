package contracts_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

func TestPatchProposalJSONFields(t *testing.T) {
	proposal := contracts.PatchProposal{
		Patch: "--- a/note.txt\n+++ b/note.txt\n@@ -1 +1 @@\n-old\n+new\n",
		Files: []string{"note.txt"},
	}
	encoded, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"patch": proposal.Patch, "files": []any{"note.txt"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("patch proposal JSON = %s, want only patch and files", encoded)
	}

	var decoded contracts.PatchProposal
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, proposal) {
		t.Fatalf("decoded proposal = %+v, want %+v", decoded, proposal)
	}
}

func TestRevisionStateValues(t *testing.T) {
	states := [][2]contracts.RevisionState{
		{contracts.Received, "RECIBIDA"},
		{contracts.Rejected, "RECHAZADA"},
		{contracts.Blocked, "BLOQUEADA"},
		{contracts.Ready, "LISTA"},
		{contracts.InProgress, "EN_CURSO"},
		{contracts.Validating, "VALIDANDO"},
		{contracts.Replan, "REPLANIFICAR"},
		{contracts.Accepted, "ACEPTADA"},
		{contracts.Exhausted, "AGOTADA"},
		{contracts.Canceled, "CANCELADA"},
		{contracts.Obsolete, "OBSOLETA"},
	}
	for _, state := range states {
		if state[0] != state[1] {
			t.Errorf("revision state = %q, want %q", state[0], state[1])
		}
	}
}
