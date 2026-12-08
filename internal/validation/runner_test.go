package validation

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

func TestPrepareSyntheticSource(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := gitOutput(ctx, nil, maxOutputBytes, append([]string{"-C", repo}, args...)...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return string(out)
	}
	git("init", "--template=")
	for _, file := range []string{"main.go", "checks.txt"} {
		if err := os.WriteFile(filepath.Join(repo, file), []byte("base\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "--", "main.go", "checks.txt")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-m", "Synthetic base")
	base := contracts.CommitID(strings.TrimSpace(git("rev-parse", "HEAD")))
	req := Request{
		Base: contracts.GitBase{Commit: base},
		Scope: contracts.ChangeScope{
			Allowed:        []contracts.AllowedChange{{Path: "main.go", Operations: []contracts.ChangeOperation{contracts.ModifyFile}}},
			ProtectedPaths: []string{"checks.txt"},
		},
	}
	patch := "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-base\n+fixture\n"
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "--", "main.go")
	tree := strings.TrimSpace(git("write-tree"))
	composedCommit := git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"commit-tree", tree, "-p", string(base), "-m", "Compose synthetic changes")
	git("read-tree", string(base))
	composition := req
	composition.Composition = &Composition{Commit: contracts.CommitID(strings.TrimSpace(composedCommit))}
	wrongComposition := req
	wrongComposition.Composition = &Composition{Commit: base}
	wrongOperation := req
	wrongOperation.Scope.Allowed = []contracts.AllowedChange{{Path: "main.go", Operations: []contracts.ChangeOperation{contracts.CreateFile}}}
	wrongBase := req
	wrongBase.Base.Commit = contracts.CommitID(strings.Repeat("1", 40))

	if err := os.Remove(filepath.Join(repo, "main.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("checks.txt", filepath.Join(repo, "main.go")); err != nil {
		t.Fatal(err)
	}
	symlink := git("diff", "--", "main.go")
	if err := os.Remove(filepath.Join(repo, "main.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("\x00fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := git("diff", "--binary", "--", "main.go")

	cases := []struct {
		name     string
		request  Request
		patch    string
		accepted bool
	}{
		{"approved text change", req, patch, true},
		{"matching composition tree", composition, patch, true},
		{"different composition tree", wrongComposition, patch, false},
		{"wrong checkout", wrongBase, patch, false},
		{"undeclared protected file", req, patch + strings.ReplaceAll(patch, "main.go", "checks.txt"), false},
		{"traversal prefix", req, strings.ReplaceAll(patch, "main.go", "../main.go"), false},
		{"symlink replacement", req, symlink, false},
		{"executable mode", req, "diff --git a/main.go b/main.go\nold mode 100644\nnew mode 100755\n", false},
		{"binary patch", req, binary, false},
		{"operation outside scope", wrongOperation, patch, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.request.Patch = contracts.ArtifactRef{Digest: sha256.Sum256([]byte(tc.patch)), SizeBytes: uint64(len(tc.patch))}
			source, err := prepareSource(ctx, t.TempDir(), repo, tc.request, contracts.PatchProposal{Patch: tc.patch, Files: []string{"main.go"}})
			if !tc.accepted {
				if !errors.Is(err, errRejectedPatch) {
					t.Fatalf("expected candidate rejection, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			copied, err := os.ReadFile(filepath.Join(source, "main.go"))
			if err != nil || string(copied) != "fixture\n" {
				t.Fatalf("isolated source = %q, err = %v", copied, err)
			}
		})
	}
	if git("diff", "--binary", "--", "main.go") != binary {
		t.Fatal("original worktree changed")
	}
}

func TestBoundedSandboxOutput(t *testing.T) {
	out := &limitedOutput{limit: 4}
	n, err := io.Copy(out, strings.NewReader("fixture\n"))
	if err != nil || n != 8 || out.buffer.String() != "fixt" || !out.overflow {
		t.Fatalf("copy = %d, %v, output = %q, overflow = %t", n, err, out.buffer.String(), out.overflow)
	}
}
