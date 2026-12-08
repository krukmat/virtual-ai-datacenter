package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/profiles"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

const candidateSource = `package main

import (
	"fmt"
	"os"
)

const left = false

func answer() string {
	if left && right {
		return "composition failed"
	}
	return "answer"
}

const right = false

func main() {
	switch os.Args[1] {
	case "good":
		fmt.Println(answer())
	case "baseline":
		fmt.Println("baseline")
	default:
		os.Exit(2)
	}
}
`

const traversalPatch = `diff --git a/../outside.txt b/../outside.txt
new file mode 100644
--- /dev/null
+++ b/../outside.txt
@@ -0,0 +1 @@
+synthetic
`

const protectedPatch = `diff --git a/checks.txt b/checks.txt
--- a/checks.txt
+++ b/checks.txt
@@ -1 +1 @@
-trusted fixture
+changed fixture
`

type specimen struct {
	name       string
	repository string
	request    validation.Request
	proposal   contracts.PatchProposal
	verdict    validation.Verdict
}

func fixtures(root string, run validation.RunIdentity, start time.Time) ([]specimen, error) {
	recipe, err := git(".", "ls-tree", "-r", "--full-tree", string(run.Commit), "--", validation.Workflow, "internal/validation", "cmd/certify-validation")
	if err != nil {
		return nil, err
	}
	if recipe == "" {
		return nil, fmt.Errorf("validation recipe is missing from commit %s", run.Commit)
	}
	base, err := initFixture(root)
	if err != nil {
		return nil, err
	}
	left, err := sourcePatch(root, "const left = false", "const left = true")
	if err != nil {
		return nil, err
	}
	right, err := sourcePatch(root, "const right = false", "const right = true")
	if err != nil {
		return nil, err
	}
	negative, err := sourcePatch(root, "os.Exit(2)", "os.Exit(0)")
	if err != nil {
		return nil, err
	}
	composition, err := compose(root, left, right)
	if err != nil {
		return nil, err
	}
	// Let Git generate the replacement mode and text for a synthetic symlink.
	if err := os.Remove(filepath.Join(root, "main.go")); err != nil {
		return nil, err
	}
	if err := os.Symlink("checks.txt", filepath.Join(root, "main.go")); err != nil {
		return nil, err
	}
	link, err := git(root, "diff", "--no-ext-diff", "--", "main.go")
	if err != nil {
		return nil, err
	}
	if _, err := git(root, "checkout-index", "--force", "main.go"); err != nil {
		return nil, err
	}

	makeSpecimen := func(name string, patch string, verdict validation.Verdict) specimen {
		return specimen{
			name: name, repository: root, verdict: verdict,
			proposal: contracts.PatchProposal{Patch: patch, Files: []string{"main.go"}},
			request: validation.Request{
				ID: name,
				Candidate: store.LeaseIdentity{
					Revision:  contracts.TaskRevision{ProjectID: "synthetic", TaskID: contracts.TaskID(name), Revision: 1},
					AttemptID: "fixture", Generation: 1,
				},
				Profile:  profiles.Ref{ID: "synthetic", Revision: 1},
				Snapshot: reference("synthetic:base", base),
				Base:     contracts.GitBase{Repository: "synthetic", Commit: contracts.CommitID(base)},
				Patch:    reference(fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(patch))), patch),
				Scope: contracts.ChangeScope{
					Allowed:        []contracts.AllowedChange{{Path: "main.go", Operations: []contracts.ChangeOperation{contracts.ModifyFile}}},
					ProtectedPaths: []string{"checks.txt", ".github"}, MaxFiles: 1, MaxBytes: 16 << 10,
				},
				Acceptance: contracts.AcceptanceCriteria{
					Recipe:      reference(run.Repository+"/"+run.Workflow+"@"+string(run.Commit), recipe),
					Environment: validation.SyntheticEnvironment(), Checks: validation.SyntheticChecks(),
				},
				Deadline: start.Add(30 * time.Minute), Run: run,
			},
		}
	}

	valid := makeSpecimen("valid", left, validation.Pass)
	wrongDigest := makeSpecimen("wrong-digest", left, validation.FailCandidate)
	wrongDigest.proposal.Patch = right
	wrongBase := makeSpecimen("wrong-base", left, validation.FailCandidate)
	wrongBase.request.Base.Commit = contracts.CommitID(strings.Repeat("1", 40))
	infra := makeSpecimen("infra", left, validation.FailInfra)
	infra.repository = filepath.Join(root, "missing-fixture")
	retry := infra
	retry.name, retry.request.ID, retry.repository, retry.verdict = "retry", "retry", root, validation.Pass
	conflict := valid
	conflict.name, conflict.repository, conflict.verdict = "conflicting-report", infra.repository, validation.FailInfra
	return []specimen{
		valid, wrongDigest, wrongBase,
		makeSpecimen("traversal", left+traversalPatch, validation.FailCandidate),
		makeSpecimen("symlink", link, validation.FailCandidate),
		makeSpecimen("protected", left+protectedPatch, validation.FailCandidate),
		makeSpecimen("negative", negative, validation.FailCandidate),
		infra, retry, conflict,
		makeSpecimen("second-patch", right, validation.Pass),
		makeSpecimen("composition", composition, validation.FailCandidate),
	}, nil
}

func reference(location, content string) contracts.ArtifactRef {
	return contracts.ArtifactRef{Location: location, Digest: sha256.Sum256([]byte(content)), SizeBytes: uint64(len(content))}
}

func initFixture(root string) (string, error) {
	if _, err := git(root, "init", "--quiet", "--template=", "--object-format=sha1"); err != nil {
		return "", err
	}
	for name, contents := range map[string]string{"main.go": candidateSource, "checks.txt": "trusted fixture\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0644); err != nil {
			return "", err
		}
	}
	if _, err := git(root, "add", "--", "main.go", "checks.txt"); err != nil {
		return "", err
	}
	if _, err := git(root, "commit", "--quiet", "--no-gpg-sign", "-m", "Synthetic validation base"); err != nil {
		return "", err
	}
	commit, err := git(root, "rev-parse", "HEAD")
	return strings.TrimSpace(commit), err
}

func sourcePatch(root, from, to string) (string, error) {
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte(strings.Replace(candidateSource, from, to, 1)), 0644); err != nil {
		return "", err
	}
	patch, err := git(root, "diff", "--no-ext-diff", "--", "main.go")
	if err != nil {
		return "", err
	}
	return patch, os.WriteFile(path, []byte(candidateSource), 0644)
}

func compose(root string, patches ...string) (string, error) {
	for _, patch := range patches {
		cmd := fixtureGit(root, "apply", "--cached", "-")
		cmd.Stdin = strings.NewReader(patch)
		if output, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("compose synthetic patches: %w: %s", err, output)
		}
	}
	effective, err := git(root, "diff", "--cached", "--no-ext-diff", "--", "main.go")
	if err != nil {
		return "", err
	}
	_, err = git(root, "reset", "--quiet", "HEAD", "--", "main.go")
	return effective, err
}

func git(path string, args ...string) (string, error) {
	cmd := fixtureGit(path, args...)
	output, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, exit.Stderr)
	}
	return string(output), err
}

func fixtureGit(path string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-c", "core.autocrlf=false", "-c", "core.symlinks=true", "-C", path}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Validation Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid", "GIT_AUTHOR_DATE=2020-01-01T00:00:00Z",
		"GIT_COMMITTER_NAME=Validation Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid", "GIT_COMMITTER_DATE=2020-01-01T00:00:00Z",
	)
	return cmd
}
