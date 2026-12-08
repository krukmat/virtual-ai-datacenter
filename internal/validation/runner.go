package validation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/artifacts"
	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

const (
	candidateSource = "main.go"
	maxSourceBytes  = 1 << 20
	maxOutputBytes  = 16 << 10
	stepTimeout     = 45 * time.Second
)

var (
	errRejectedPatch        = errors.New("patch fails independent scope verification")
	errExecutionInterrupted = errors.New("sandbox process did not finish in time")
)

// SyntheticChecks returns the fixed, externally observed checks for the fixture.
func SyntheticChecks() []contracts.AcceptanceCheck {
	return []contracts.AcceptanceCheck{
		{ID: "build", ExpectedResult: "success"},
		{ID: "functional", ExpectedResult: "answer\n"},
		{ID: "negative", ExpectedResult: "2"},
		{ID: "regression", ExpectedResult: "baseline\n"},
	}
}

// Execute checks the staged bytes without candidate execution on the host.
// A trusted CI job, outside Docker, records observations and handles signing.
func Execute(ctx context.Context, repository string, request Request, proposal contracts.PatchProposal) (report Report) {
	report = newReport(request, time.Now())
	defer func() {
		report.FinishedAt = time.Now().UTC()
		if !report.FinishedAt.Before(request.Deadline) {
			report.Verdict, report.Reason = Inconclusive, "validation deadline reached"
		}
	}()
	if !report.StartedAt.Before(request.Deadline) {
		return report
	}
	ctx, cancel := context.WithDeadline(ctx, request.Deadline)
	defer cancel()

	goRecipe := request.Base.Repository == GoRepository
	checks := SyntheticChecks()
	if goRecipe {
		checks = GoChecks()
		if err := CheckGoRequest(request); err != nil || !matchesGoRecipeBlob(ctx, repository, request) {
			report.Verdict, report.Reason = FailInfra, "unrecognized Go recipe or execution identity"
			return report
		}
	} else if request.Acceptance.Environment != SyntheticEnvironment() || !slices.Equal(request.Acceptance.Checks, checks) ||
		request.Acceptance.Recipe.Location != recipeLocation(request.Run) ||
		request.Acceptance.Recipe.Digest == (contracts.SHA256{}) || request.Acceptance.Recipe.SizeBytes == 0 {
		report.Verdict, report.Reason = FailInfra, "unrecognized recipe or environment"
		return report
	}
	metadata, err := artifacts.ValidateProposal(proposal, request.Base, request.Scope)
	if err != nil || len(proposal.Patch) > maxSourceBytes || metadata.Digest != request.Patch.Digest ||
		metadata.SizeBytes != request.Patch.SizeBytes {
		report.Verdict, report.Reason = FailCandidate, "patch metadata mismatch"
		return report
	}
	scratch, err := os.MkdirTemp("", "candidate-validation-")
	if err != nil {
		report.Verdict, report.Reason = FailInfra, "scratch unavailable"
		return report
	}
	defer os.RemoveAll(scratch)

	prepare := prepareSource
	probeScript := isolationProbe + "\ntest -r /candidate/main.go"
	checkRunner := runCheck
	if goRecipe {
		prepare = prepareGoSource
		probeScript = isolationProbe + "\ntest -r /candidate/go.mod"
		checkRunner = runGoCheck
	}
	source, err := prepare(ctx, scratch, repository, request, proposal)
	if err != nil {
		report.Verdict, report.Reason = FailInfra, "checkout unavailable"
		if errors.Is(err, errRejectedPatch) {
			report.Verdict, report.Reason = FailCandidate, "base or effective patch rejected"
		}
		return report
	}
	name := filepath.Base(scratch)
	probe, err := runContainer(ctx, name, source, "/bin/sh", "-ec", probeScript)
	if err != nil || probe.exitCode != 0 || probe.overflow {
		report.Verdict, report.Reason = FailInfra, "sandbox preflight failed"
		return report
	}
	for _, check := range checks {
		passed, err := checkRunner(ctx, name, source, check)
		if err != nil {
			report.Verdict, report.Reason = FailInfra, "sandbox execution unavailable"
			if errors.Is(err, errExecutionInterrupted) {
				report.Verdict, report.Reason = Inconclusive, "sandbox execution timed out"
			}
			return report
		}
		if !passed {
			report.Checks = append(report.Checks, CheckResult{ID: check.ID, Result: "fail"})
			report.Verdict, report.Reason = FailCandidate, "required check failed"
			return report
		}
		report.Checks = append(report.Checks, CheckResult{ID: check.ID, Result: check.ExpectedResult})
	}
	report.Verdict = Pass
	return report
}

func prepareSource(ctx context.Context, scratch, repository string, request Request, proposal contracts.PatchProposal) (string, error) {
	gitDir, raw, err := patchIndex(ctx, scratch, repository, request, proposal)
	if err != nil {
		return "", err
	}
	if !allowedEffect(raw, proposal.Files, request.Scope) {
		return "", errRejectedPatch
	}
	if request.Composition != nil {
		if err := checkComposedTree(ctx, repository, gitDir, request.Composition.Commit); err != nil {
			return "", err
		}
	}
	// Read the resulting blob from the index. Git filters never run.
	content, err := gitOutput(ctx, nil, maxSourceBytes, gitDir, "show", ":"+candidateSource)
	if err != nil || !utf8.Valid(content) || bytes.ContainsRune(content, 0) {
		return "", errRejectedPatch
	}
	source := filepath.Join(scratch, "source")
	if err := os.Mkdir(source, 0o755); err != nil {
		return "", err
	}
	return source, os.WriteFile(filepath.Join(source, candidateSource), content, 0o444)
}

func patchIndex(ctx context.Context, scratch, repository string, request Request, proposal contracts.PatchProposal) (string, []byte, error) {
	repository, err := filepath.Abs(repository)
	if err != nil {
		return "", nil, err
	}
	head, err := gitOutput(ctx, nil, maxOutputBytes, "-C", repository, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", nil, err
	}
	commit := string(request.Base.Commit)
	if string(head) != commit+"\n" {
		return "", nil, errRejectedPatch
	}
	index := filepath.Join(scratch, "index.git")
	if _, err := gitOutput(ctx, nil, maxOutputBytes, "init", "--bare", "--template=", index); err != nil {
		return "", nil, err
	}
	gitDir := "--git-dir=" + index
	if _, err := gitOutput(ctx, nil, maxOutputBytes, gitDir, "fetch", "--no-tags", "--depth=1", "--no-recurse-submodules", repository, commit); err != nil {
		return "", nil, err
	}
	if _, err := gitOutput(ctx, nil, maxOutputBytes, gitDir, "read-tree", commit); err != nil {
		return "", nil, err
	}
	stats, err := gitOutput(ctx, strings.NewReader(proposal.Patch), maxOutputBytes, gitDir, "apply", "--numstat", "-z", "-")
	if err != nil || !textPatchStats(stats, proposal.Files) {
		return "", nil, errRejectedPatch
	}
	if _, err := gitOutput(ctx, strings.NewReader(proposal.Patch), maxOutputBytes, gitDir, "apply", "--cached", "--whitespace=nowarn", "-"); err != nil {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		return "", nil, errRejectedPatch
	}
	diff, err := gitOutput(ctx, nil, maxOutputBytes, gitDir, "diff", "--cached", "--raw", "-z", "--no-renames", "--no-ext-diff", commit, "--")
	if err != nil {
		return "", nil, err
	}
	return gitDir, diff, nil
}

func checkComposedTree(ctx context.Context, repository, gitDir string, commit contracts.CommitID) error {
	if !contracts.ValidCommitID(commit) {
		return errRejectedPatch
	}
	resolved, err := gitOutput(ctx, nil, maxOutputBytes, "-C", repository, "show", "--no-patch", "--no-notes",
		"--no-show-signature", "--format=%H%n%T", "--end-of-options", string(commit))
	if err != nil {
		return err
	}
	tree, err := gitOutput(ctx, nil, maxOutputBytes, gitDir, "write-tree")
	if err != nil {
		return err
	}
	if string(resolved) != string(commit)+"\n"+string(tree) {
		return errRejectedPatch
	}
	return nil
}

func textPatchStats(stats []byte, declared []string) bool {
	entries := strings.Split(string(stats), "\x00")
	if len(entries) != len(declared)+1 || entries[len(declared)] != "" {
		return false
	}
	seen := make(map[string]bool, len(declared))
	for _, entry := range entries[:len(declared)] {
		added, rest, okAdded := strings.Cut(entry, "\t")
		deleted, path, okDeleted := strings.Cut(rest, "\t")
		_, addedErr := strconv.ParseUint(added, 10, 64)
		_, deletedErr := strconv.ParseUint(deleted, 10, 64)
		if !okAdded || !okDeleted || addedErr != nil || deletedErr != nil || !slices.Contains(declared, path) || seen[path] {
			return false
		}
		seen[path] = true
	}
	return true
}

func allowedEffect(diff []byte, declared []string, scope contracts.ChangeScope) bool {
	// --raw -z with rename detection disabled yields metadata/path pairs.
	fields := strings.Split(string(diff), "\x00")
	if len(fields) != 3 || fields[2] != "" || len(declared) != 1 || declared[0] != candidateSource || fields[1] != candidateSource {
		return false
	}
	metadata := strings.Fields(fields[0])
	if len(metadata) != 5 {
		return false
	}
	var operation contracts.ChangeOperation
	switch {
	case metadata[0] == ":000000" && metadata[1] == "100644" && metadata[4] == "A":
		operation = contracts.CreateFile
	case metadata[0] == ":100644" && metadata[1] == "100644" && metadata[4] == "M":
		operation = contracts.ModifyFile
	default:
		return false
	}
	for _, protected := range scope.ProtectedPaths {
		if protected == candidateSource {
			return false
		}
	}
	return slices.ContainsFunc(scope.Allowed, func(change contracts.AllowedChange) bool {
		return change.Path == candidateSource && slices.Contains(change.Operations, operation)
	})
}

const isolationProbe = `
[ "$(id -u)" = 65532 ]
[ "$(id -g)" = 65532 ]
grep -Eq '^NoNewPrivs:[[:space:]]+1$' /proc/self/status
grep -Eq '^CapEff:[[:space:]]+0+$' /proc/self/status
grep -Eq '^Seccomp:[[:space:]]+2$' /proc/self/status
[ "$(cat /sys/fs/cgroup/memory.max)" = 805306368 ]
[ "$(cat /sys/fs/cgroup/memory.swap.max)" = 0 ]
[ "$(cat /sys/fs/cgroup/pids.max)" = 128 ]
[ "$(cat /sys/fs/cgroup/cpu.max)" = '100000 100000' ]
awk '$2=="/" && $4 ~ /^ro(,|$)/ {root=1} $2=="/candidate" && $4 ~ /^ro(,|$)/ {source=1} END {exit !(root && source)}' /proc/mounts
[ "$(ls /sys/class/net)" = lo ]
[ ! -S /var/run/docker.sock ]
[ -z "${ACTIONS_ID_TOKEN_REQUEST_TOKEN:-}${GITHUB_TOKEN:-}${GH_TOKEN:-}" ]
touch /tmp/probe
`

const buildCandidate = `/usr/local/go/bin/go build -p 2 -trimpath -buildvcs=false -o /tmp/candidate /candidate/main.go`

func runCheck(ctx context.Context, name, source string, check contracts.AcceptanceCheck) (bool, error) {
	command := buildCandidate
	var args []string
	switch check.ID {
	case "functional":
		args = []string{"good"}
	case "negative":
		args = []string{"unknown"}
	case "regression":
		args = []string{"baseline"}
	}
	if len(args) > 0 {
		// Use a distinct status for a compiler error so it cannot produce a
		// successful negative check. The shell's script is part of the recipe.
		command += ` || exit 99; exec /tmp/candidate "$1"`
	}
	result, err := runContainer(ctx, name, source, "/bin/sh", append([]string{"-euc", command, "check"}, args...)...)
	if err != nil || result.overflow {
		return false, err
	}
	switch check.ID {
	case "build":
		return result.exitCode == 0 && result.output == "", nil
	case "negative":
		return result.exitCode == 2 && result.output == "", nil
	default:
		return result.exitCode == 0 && result.output == check.ExpectedResult, nil
	}
}

type containerObservation struct {
	output   string
	exitCode int
	overflow bool
}

func runContainer(ctx context.Context, name, source, entrypoint string, arguments ...string) (result containerObservation, err error) {
	ctx, cancel := context.WithTimeout(ctx, stepTimeout)
	defer cancel()
	args := []string{
		"create", "--name=" + name, "--pull=never", "--platform=linux/amd64",
		"--network=none", "--ipc=none", "--cgroupns=private", "--read-only",
		"--user=65532:65532", "--cap-drop=ALL", "--security-opt=no-new-privileges=true",
		"--memory=768m", "--memory-swap=768m", "--cpu-period=100000", "--cpu-quota=100000",
		"--pids-limit=128", "--ulimit=nofile=256:256", "--ulimit=core=0", "--log-driver=none",
		"--tmpfs=/tmp:rw,exec,nosuid,nodev,size=192m,mode=1777", "--workdir=/candidate",
		"--mount=type=bind,source=" + source + ",target=/candidate,readonly,bind-propagation=rprivate",
		"--env=HOME=/tmp", "--env=CGO_ENABLED=0", "--env=GOENV=off", "--env=GO111MODULE=off",
		"--env=GOPROXY=off", "--env=GOTOOLCHAIN=local", "--env=GOTELEMETRY=off", "--env=GOCACHE=/tmp/cache",
		"--entrypoint=" + entrypoint, Image,
	}
	if _, err := dockerOutput(ctx, append(args, arguments...)...); err != nil {
		// Attempt cleanup even if the Docker client lost the create response.
		_ = removeContainer(name)
		return result, err
	}
	defer func() { err = errors.Join(err, removeContainer(name)) }()

	output, startErr := dockerOutput(ctx, "start", "--attach", name)
	if ctx.Err() != nil {
		return result, errExecutionInterrupted
	}
	inspect, err := dockerOutput(ctx, "inspect", "--format", "{{json .State}}", name)
	if err != nil {
		return result, err
	}
	var state struct {
		Status   string
		Error    string
		ExitCode int
	}
	if err := json.Unmarshal(inspect.buffer.Bytes(), &state); err != nil || state.Status != "exited" || state.Error != "" {
		return result, errors.New("docker did not observe a completed sandbox process")
	}
	if startErr != nil {
		var exit *exec.ExitError
		if !errors.As(startErr, &exit) || exit.ExitCode() != state.ExitCode {
			return result, startErr
		}
	}
	return containerObservation{output: output.buffer.String(), exitCode: state.ExitCode, overflow: output.overflow}, nil
}

func removeContainer(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := dockerOutput(ctx, "rm", "--force", name)
	return err
}

func dockerOutput(ctx context.Context, args ...string) (*limitedOutput, error) {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"--host=unix:///var/run/docker.sock"}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	out := &limitedOutput{limit: maxOutputBytes}
	cmd.Stdout, cmd.Stderr = out, out
	return out, cmd.Run()
}

func gitOutput(ctx context.Context, input *strings.Reader, limit int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "maintenance.auto=false"}, args...)...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=file", "GIT_NO_REPLACE_OBJECTS=1"}
	cmd.WaitDelay = time.Second
	if input != nil {
		cmd.Stdin = input
	}
	out := &limitedOutput{limit: limit}
	cmd.Stdout = out
	err := cmd.Run()
	if out.overflow {
		return nil, errors.New("git output exceeds the validation limit")
	}
	return out.buffer.Bytes(), err
}

// limitedOutput drains candidate output without retaining unbounded data or
// forwarding untrusted text to the GitHub Actions command interpreter.
type limitedOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (o *limitedOutput) Write(p []byte) (int, error) {
	keep := min(len(p), o.limit-o.buffer.Len())
	_, _ = o.buffer.Write(p[:keep])
	o.overflow = o.overflow || keep < len(p)
	return len(p), nil
}
