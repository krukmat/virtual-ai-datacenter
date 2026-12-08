package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func validationCommand(ctx context.Context, args []string, output io.Writer) error {
	if args[0] == "validate-public" {
		return validatePublicCandidate(ctx, args[1:], output)
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	directory := flags.String("store", "", "private store directory")
	project := flags.String("project", "", "project ID")
	task := flags.String("task", "", "task ID")
	revision := flags.Uint64("revision", 0, "task revision")
	attempt := flags.String("attempt", "", "staged candidate attempt ID")
	actor := flags.String("actor", "operator", "trusted operator ID")
	var requestID, commit, runID, runAttempt, repository, reportPath, contractPath *string
	var public *bool
	switch args[0] {
	case "reserve-validation":
		requestID = flags.String("request", "", "validation request ID")
		commit = flags.String("ci-commit", "", "trusted source commit on main")
		runID = flags.String("ci-run", "", "trusted Actions run ID")
		runAttempt = flags.String("ci-attempt", "1", "trusted Actions run attempt")
	case "validate":
		repository = flags.String("repository", ".", "checkout pinned to the authorized Git base")
		reportPath = flags.String("report", "", "new report file")
	case "export-validation":
		public = flags.Bool("public", false, "authorize transfer of this exact request and patch to public CI")
	case "publish":
		reportPath = flags.String("report", "", "attested report file")
		contractPath = flags.String("contract", "", "trusted output contract file")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || *directory == "" || *project == "" || *task == "" || *revision == 0 || *attempt == "" {
		return errors.New("validation commands require --store, --project, --task, --revision and --attempt")
	}
	s, err := store.Open(*directory)
	if err != nil {
		return err
	}
	identity, err := s.LookupLease(contracts.TaskRevision{
		ProjectID: contracts.ProjectID(*project), TaskID: contracts.TaskID(*task), Revision: contracts.Revision(*revision),
	}, *attempt)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	if args[0] == "reserve-validation" {
		request, err := s.ReserveCandidateValidation(identity.Identity, *requestID, validation.RunIdentity{
			Repository: validation.Repository, Workflow: validation.Workflow, Commit: contracts.CommitID(*commit),
			ID: *runID, Attempt: *runAttempt,
		}, *actor)
		if err != nil {
			return err
		}
		return encoder.Encode(request)
	}
	request, err := s.LookupCandidateValidation(identity.Identity)
	if err != nil {
		return err
	}
	if args[0] == "validate" {
		return validateReservedCandidate(ctx, s, request, *repository, *reportPath, encoder)
	}
	if args[0] == "export-validation" {
		if !*public || request.Base.Commit != request.Run.Commit {
			return errors.New("export-validation requires --public and a reservation against the selected workflow commit")
		}
		candidate, err := s.LookupStagedCandidate(request.Candidate)
		if err != nil {
			return err
		}
		return encoder.Encode(publicValidationInput{Request: request, Proposal: candidate.Proposal})
	}
	if *reportPath == "" || *contractPath == "" {
		return errors.New("publish requires --report and --contract")
	}
	contract, err := readOutputContract(*contractPath)
	if err != nil {
		return err
	}
	evidence, err := validation.VerifyEvidence(ctx, request, *reportPath)
	if err != nil {
		return err
	}
	publication, err := s.PublishCandidate(evidence, contract, *actor)
	if err != nil {
		return err
	}
	return encoder.Encode(publication)
}

func validateReservedCandidate(ctx context.Context, s *store.Store, request validation.Request, repository, path string, output *json.Encoder) error {
	candidate, err := s.LookupStagedCandidate(request.Candidate)
	if err != nil {
		return err
	}
	return executeValidation(ctx, request, candidate.Proposal, repository, path, output)
}

func executeValidation(ctx context.Context, request validation.Request, proposal contracts.PatchProposal, repository, path string, output *json.Encoder) error {
	if !trustedValidationRun(request.Run) || path == "" {
		return errors.New("validation requires the reserved GitHub-hosted run, exact main commit and a new --report file")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	report := validation.Execute(ctx, repository, request, proposal)
	writeErr := json.NewEncoder(file).Encode(report)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return output.Encode(report)
}

func trustedValidationRun(run validation.RunIdentity) bool {
	return run.Repository == validation.Repository && run.Workflow == validation.Workflow && run.Attempt == "1" &&
		os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") == "github-hosted" &&
		os.Getenv("GITHUB_REPOSITORY") == run.Repository && os.Getenv("GITHUB_REF") == "refs/heads/main" &&
		os.Getenv("GITHUB_EVENT_NAME") == "workflow_dispatch" && os.Getenv("GITHUB_SHA") == string(run.Commit) &&
		os.Getenv("GITHUB_WORKFLOW_REF") == run.Repository+"/"+run.Workflow+"@refs/heads/main" &&
		os.Getenv("GITHUB_WORKFLOW_SHA") == string(run.Commit) && os.Getenv("GITHUB_RUN_ID") == run.ID &&
		os.Getenv("GITHUB_RUN_ATTEMPT") == run.Attempt
}

func readOutputContract(path string) (store.SnapshotArtifact, error) {
	file, err := os.Open(path)
	if err != nil {
		return store.SnapshotArtifact{}, err
	}
	defer file.Close()
	const limit = 64 << 10
	contents, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return store.SnapshotArtifact{}, err
	}
	if len(contents) == 0 || len(contents) > limit {
		return store.SnapshotArtifact{}, errors.New("output contract must be 1–65536 bytes")
	}
	digest := sha256.Sum256(contents)
	return store.SnapshotArtifact{Ref: contracts.ArtifactRef{
		Location: fmt.Sprintf("contract:sha256:%x", digest), Digest: digest, SizeBytes: uint64(len(contents)),
	}, Bytes: contents}, nil
}
