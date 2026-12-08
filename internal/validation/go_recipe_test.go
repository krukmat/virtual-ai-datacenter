package validation

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
)

func TestGoRecipeValidatesEffectAndUsesProtectedBaseTests(t *testing.T) {
	ctx := t.Context()
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		data, err := gitOutput(ctx, nil, maxOutputBytes, append([]string{"-C", repo}, args...)...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(data)
	}
	write := func(name, contents string) {
		t.Helper()
		file := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const (
		source   = "internal/contracts/value.go"
		test     = "internal/contracts/value_test.go"
		before   = "package contracts\n\nfunc Value() int { return 1 }\n"
		after    = "package contracts\n\nfunc Value() int { return 2 }\n"
		trusted  = "package contracts\n"
		workflow = "approved workflow\n"
	)
	git("init", "--template=")
	write("go.mod", "module github.com/"+Repository+"\n\ngo 1.26.0\n")
	write(source, before)
	write(test, trusted)
	write(Workflow, workflow)
	git("add", "--", ".")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "Recipe base")
	commit := contracts.CommitID(strings.TrimSpace(git("rev-parse", "HEAD")))
	run := RunIdentity{Repository: Repository, Workflow: Workflow, Commit: commit, ID: "123", Attempt: "1"}
	ref := func(location, contents string) contracts.ArtifactRef {
		return contracts.ArtifactRef{Location: location, SizeBytes: uint64(len(contents)), Digest: sha256.Sum256([]byte(contents))}
	}
	allow := func(name string) contracts.AllowedChange {
		return contracts.AllowedChange{Path: name, Operations: []contracts.ChangeOperation{contracts.ModifyFile}}
	}
	write(source, after)
	write(test, "package contracts\n// Untrusted working-tree change.\n")
	proposal := contracts.PatchProposal{Patch: git("diff", "--", source), Files: []string{source}}
	request := Request{
		ID: "validation", Run: run, Deadline: time.Now().Add(time.Minute),
		Candidate: contracts.LeaseIdentity{
			Revision:  contracts.TaskRevision{ProjectID: "proj", TaskID: "task", Revision: 1},
			AttemptID: "generation", Generation: 1,
		},
		Profile: profiles.Ref{ID: "go", Revision: 1}, Snapshot: ref("snapshot", "input"),
		Base: contracts.GitBase{Repository: GoRepository, Commit: commit}, Patch: ref("patch", proposal.Patch),
		Acceptance: contracts.AcceptanceCriteria{
			Recipe: ref(recipeLocation(run), workflow), Environment: GoEnvironment(), Checks: GoChecks(),
		},
		Scope: contracts.ChangeScope{Allowed: []contracts.AllowedChange{allow(source)}, MaxFiles: 2, MaxBytes: 4096},
	}
	prepared, err := prepareGoSource(ctx, t.TempDir(), repo, request, proposal)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{source: after, test: trusted} {
		got, err := os.ReadFile(filepath.Join(prepared, file))
		if err != nil || string(got) != want {
			t.Fatalf("recipe source %s = %q, %v", file, got, err)
		}
	}
	t.Run("protected tests cannot be changed by declared scope", func(t *testing.T) {
		proposal := contracts.PatchProposal{Patch: git("diff", "--", test), Files: []string{test}}
		request.Scope.Allowed = []contracts.AllowedChange{allow(test)}
		if _, err := prepareGoSource(ctx, t.TempDir(), repo, request, proposal); !errors.Is(err, errRejectedPatch) {
			t.Fatalf("protected edit = %v", err)
		}
	})
	for _, tc := range []struct {
		name  string
		alter func(*Request)
		want  Verdict
	}{
		{"wrong patch digest", func(r *Request) { r.Patch.Digest[0] ^= 1 }, FailCandidate},
		{"wrong recipe digest", func(r *Request) { r.Acceptance.Recipe.Digest[0] ^= 1 }, FailInfra},
		{"wrong head", func(r *Request) { r.Base.Commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }, FailCandidate},
		{"wrong run attempt", func(r *Request) { r.Run.Attempt = "2" }, FailInfra},
		{"wrong allowed operation", func(r *Request) {
			r.Scope.Allowed = []contracts.AllowedChange{{Path: source, Operations: []contracts.ChangeOperation{contracts.CreateFile}}}
		}, FailCandidate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := request.clone()
			tc.alter(&input)
			if report := Execute(t.Context(), repo, input, proposal); report.Verdict != tc.want {
				t.Fatalf("verdict = %s (%s), want %s", report.Verdict, report.Reason, tc.want)
			}
		})
	}
}
