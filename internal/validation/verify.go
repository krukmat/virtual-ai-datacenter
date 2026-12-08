package validation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

const (
	githubURL          = "https://github.com/"
	githubRepositoryID = "1487673654"
	mainRef            = "refs/heads/main"
	githubIssuer       = "https://token.actions.githubusercontent.com"
	provenanceType     = "https://slsa.dev/provenance/v1"
	maxReportBytes     = 64 * 1024
)

var (
	ErrUnauthenticated = errors.New("validation report authentication failed")
	ErrInvalidReport   = errors.New("invalid validation report")
)

// Verify authenticates the exact report bytes against an independently trusted
// request. A successfully verified negative verdict is evidence of that verdict.
// Publication must separately check live state and the current deadline.
func Verify(ctx context.Context, request Request, reportPath string) (Report, error) {
	verified, err := VerifyEvidence(ctx, request, reportPath)
	return verified.report, err
}

// VerifiedReport retains the exact report bytes bound to the trusted request.
// A zero value carries no authenticated evidence.
type VerifiedReport struct {
	request  Request
	report   Report
	contents []byte
}

// Evidence returns independent copies of the request, report, and authenticated bytes.
func (verified VerifiedReport) Evidence() (Request, Report, []byte, bool) {
	if verified.contents == nil {
		return Request{}, Report{}, nil, false
	}
	report := verified.report
	report.Checks = slices.Clone(report.Checks)
	return verified.request.clone(), report, slices.Clone(verified.contents), true
}

// VerifyEvidence authenticates the report and retains its exact bytes for
// consumers that must bind subsequent decisions to immutable evidence.
func VerifyEvidence(ctx context.Context, request Request, reportPath string) (VerifiedReport, error) {
	request = request.clone()
	if err := validateReportRequest(request); err != nil {
		return VerifiedReport{}, fmt.Errorf("%w: %w", ErrInvalidReport, err)
	}
	contents, err := readReport(reportPath)
	if err != nil {
		return VerifiedReport{}, err
	}
	timestamps, err := authenticateReport(ctx, request, contents)
	if err != nil {
		return VerifiedReport{}, fmt.Errorf("%w: %w", ErrUnauthenticated, err)
	}

	// Parse and verify a single copy even if the original file is replaced.
	var report Report
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&report); err != nil {
		return VerifiedReport{}, fmt.Errorf("%w: malformed JSON", ErrInvalidReport)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return VerifiedReport{}, fmt.Errorf("%w: unexpected trailing data", ErrInvalidReport)
	}
	if err := checkReport(request, report); err != nil {
		return VerifiedReport{}, fmt.Errorf("%w: %w", ErrInvalidReport, err)
	}
	if err := checkWitnesses(request, report, timestamps); err != nil {
		return VerifiedReport{}, err
	}
	return VerifiedReport{request: request, report: report, contents: contents}, nil
}

func checkWitnesses(request Request, report Report, timestamps []time.Time) error {
	// Some witness clocks have second precision, while Go records nanoseconds.
	finished := report.FinishedAt.Truncate(time.Second)
	for _, witnessed := range timestamps {
		if !witnessed.Before(finished) && (report.Verdict != Pass || witnessed.Before(request.Deadline)) {
			return nil
		}
	}
	return fmt.Errorf("%w: attestation was witnessed outside the validation window", ErrInvalidReport)
}

func readReport(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("locate validation report: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxReportBytes {
		return nil, errors.New("validation report must be a regular file within the size limit")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open validation report: %w", err)
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, maxReportBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read validation report: %w", err)
	}
	if len(contents) > maxReportBytes {
		return nil, errors.New("validation report exceeds size limit")
	}
	return contents, nil
}

func validateReportRequest(request Request) error {
	run := request.Run
	if run.Repository != Repository || run.Workflow != Workflow || len(run.Commit) != 40 ||
		!contracts.ValidCommitID(run.Commit) || !positiveDecimal(run.ID) || !positiveDecimal(run.Attempt) {
		return errors.New("unauthorized validation workflow identity")
	}
	candidate := request.Candidate
	if request.ID == "" || !completeCandidate(candidate) ||
		request.Profile.ID == "" || request.Profile.Revision == 0 || request.Base.Repository == "" ||
		!contracts.ValidCommitID(request.Base.Commit) || request.Deadline.IsZero() || requestHash(request) == (contracts.SHA256{}) {
		return errors.New("incomplete validation request identity")
	}
	for _, ref := range []contracts.ArtifactRef{request.Patch, request.Snapshot, request.Acceptance.Recipe, request.Acceptance.Environment} {
		if !completeReference(ref) {
			return errors.New("incomplete validation request artifact reference")
		}
	}
	if len(request.Acceptance.Checks) == 0 {
		return errors.New("validation request requires acceptance checks")
	}
	seen := make(map[string]bool, len(request.Acceptance.Checks))
	for _, check := range request.Acceptance.Checks {
		if check.ID == "" || !contracts.ValidExpectedResult(check.ExpectedResult) || seen[check.ID] {
			return errors.New("invalid validation request acceptance checks")
		}
		seen[check.ID] = true
	}
	if request.Base.Repository == GoRepository {
		return checkGoRecipe(request)
	}
	return validateComposition(request)
}

func completeCandidate(candidate contracts.LeaseIdentity) bool {
	return candidate.Revision.ProjectID != "" && candidate.Revision.TaskID != "" &&
		candidate.Revision.Revision != 0 && candidate.AttemptID != "" && candidate.Generation != 0
}

func completeReference(ref contracts.ArtifactRef) bool {
	return ref.Location != "" && ref.Digest != (contracts.SHA256{}) && ref.SizeBytes != 0
}

func positiveDecimal(value string) bool {
	number, err := strconv.ParseUint(value, 10, 64)
	return err == nil && number > 0 && strconv.FormatUint(number, 10) == value
}

// CheckReport checks semantic agreement with the request. Verify also requires
// an authenticated CI signature over the exact report bytes.
func CheckReport(request Request, report Report) error {
	if err := validateReportRequest(request); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidReport, err)
	}
	if err := checkReport(request, report); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidReport, err)
	}
	return nil
}

func checkReport(request Request, report Report) error {
	if report.RequestID != request.ID || report.RequestHash != requestHash(request) || report.Candidate != request.Candidate || report.Profile != request.Profile ||
		report.Snapshot != request.Snapshot || report.Base != request.Base || report.Patch != request.Patch ||
		report.Recipe != request.Acceptance.Recipe || report.Environment != request.Acceptance.Environment || report.Run != request.Run {
		return errors.New("validation report identity differs from authorized request")
	}
	if report.StartedAt.IsZero() || report.FinishedAt.IsZero() || report.FinishedAt.Before(report.StartedAt) {
		return errors.New("invalid validation report times")
	}
	checks := request.Acceptance.Checks
	if len(report.Checks) > len(checks) {
		return errors.New("validation report has unexpected checks")
	}
	failed := false
	for index, executed := range report.Checks {
		if executed.ID != checks[index].ID || failed {
			return errors.New("validation report checks differ from authorized recipe order")
		}
		failed = executed.Result == "fail"
		if executed.Result != checks[index].ExpectedResult && !failed {
			return errors.New("validation report has an unknown check result")
		}
	}
	switch report.Verdict {
	case Pass:
		if len(report.Checks) != len(checks) || failed || report.Reason != "" {
			return errors.New("PASS requires every acceptance check to succeed")
		}
		if !report.FinishedAt.Before(request.Deadline) {
			return errors.New("PASS finished at or after the validation deadline")
		}
	case FailCandidate:
		if len(report.Checks) > 0 && !failed {
			return errors.New("candidate failure requires a preflight rejection or a failed check")
		}
		fallthrough
	case FailInfra, Inconclusive:
		if report.Reason == "" {
			return errors.New("non-PASS validation report is missing a reason")
		}
	default:
		return errors.New("unknown validation verdict")
	}
	return nil
}

// gh exports verified certificates and witness times independently of the
// workflow-supplied SLSA predicate. Compare those authenticated fields directly.
type verifiedAttestation struct {
	Certificate struct {
		RunInvocationURI   string `json:"runInvocationURI"`
		BuildTrigger       string `json:"buildTrigger"`
		RunnerEnvironment  string `json:"runnerEnvironment"`
		SourceRepositoryID string `json:"sourceRepositoryIdentifier"`
	} `json:"certificate"`
	Timestamps []struct {
		Timestamp time.Time `json:"timestamp"`
	} `json:"timestamps"`
}

func authenticateReport(ctx context.Context, request Request, contents []byte) ([]time.Time, error) {
	directory, err := os.MkdirTemp("", "validation-report-")
	if err != nil {
		return nil, fmt.Errorf("create private verification directory: %w", err)
	}
	defer os.RemoveAll(directory)
	immutableCopy := filepath.Join(directory, "report.json")
	if err := os.WriteFile(immutableCopy, contents, 0o400); err != nil {
		return nil, fmt.Errorf("copy validation report for verification: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	signer := githubURL + Repository + "/" + Workflow + "@" + mainRef
	commit := string(request.Run.Commit)
	command := exec.CommandContext(ctx, "gh", "attestation", "verify", immutableCopy,
		"--hostname", "github.com", "--repo", Repository, "--cert-identity", signer,
		"--signer-digest", commit, "--source-digest", commit, "--source-ref", mainRef,
		"--cert-oidc-issuer", githubIssuer, "--deny-self-hosted-runners", "--predicate-type", provenanceType,
		"--format", "json", "--jq", "map(.verificationResult | {certificate: .signature.certificate, timestamps: .verifiedTimestamps})")
	command.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("GitHub attestation verification failed: %w", err)
	}
	return attestedRunTimestamps(request, output)
}

func attestedRunTimestamps(request Request, output []byte) ([]time.Time, error) {
	var attestations []verifiedAttestation
	if err := json.Unmarshal(output, &attestations); err != nil {
		return nil, errors.New("invalid GitHub attestation verification response")
	}
	runURI := githubURL + Repository + "/actions/runs/" + request.Run.ID + "/attempts/" + request.Run.Attempt
	var timestamps []time.Time
	for _, attestation := range attestations {
		cert := attestation.Certificate
		if cert.RunInvocationURI != runURI || cert.BuildTrigger != "workflow_dispatch" ||
			cert.RunnerEnvironment != "github-hosted" || cert.SourceRepositoryID != githubRepositoryID {
			continue
		}
		for _, witness := range attestation.Timestamps {
			if !witness.Timestamp.IsZero() {
				timestamps = append(timestamps, witness.Timestamp)
			}
		}
	}
	if len(timestamps) == 0 {
		return nil, errors.New("no attestation matches the expected GitHub run and attempt")
	}
	return timestamps, nil
}
