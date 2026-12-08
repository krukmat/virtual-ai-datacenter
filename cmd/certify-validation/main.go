// Certify-validation exercises the independent CI with built-in synthetic patches.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 || (args[0] != "run" && args[0] != "verify") {
		return errors.New("usage: certify-validation run|verify REPORT_DIRECTORY")
	}
	run := validation.RunIdentity{
		Repository: validation.Repository, Workflow: validation.Workflow,
		Commit: contracts.CommitID(os.Getenv("GITHUB_SHA")), ID: os.Getenv("GITHUB_RUN_ID"), Attempt: os.Getenv("GITHUB_RUN_ATTEMPT"),
	}
	if !contracts.ValidCommitID(run.Commit) {
		return errors.New("GITHUB_SHA must pin the source commit")
	}
	for _, id := range []string{run.ID, run.Attempt} {
		n, err := strconv.ParseUint(id, 10, 64)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) != id {
			return errors.New("GITHUB_RUN_ID and GITHUB_RUN_ATTEMPT must identify the exact run")
		}
	}
	start, err := time.Parse(time.RFC3339, os.Getenv("VALIDATION_STARTED_AT"))
	if err != nil {
		return fmt.Errorf("parse trusted attempt start: %w", err)
	}
	root, err := os.MkdirTemp("", "validation-fixture-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	specimens, err := fixtures(root, run, start)
	if err != nil {
		return err
	}
	if args[0] == "verify" {
		return verify(context.Background(), args[1], specimens)
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" ||
		os.Getenv("GITHUB_REPOSITORY") != validation.Repository || os.Getenv("GITHUB_REF") != "refs/heads/main" ||
		os.Getenv("GITHUB_EVENT_NAME") != "workflow_dispatch" || os.Getenv("GITHUB_WORKFLOW_SHA") != string(run.Commit) {
		return errors.New("synthetic execution requires an exact main GitHub-hosted dispatch")
	}
	return execute(context.Background(), args[1], specimens)
}

func execute(ctx context.Context, dir string, specimens []specimen) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	for _, specimen := range specimens {
		report := validation.Execute(ctx, specimen.repository, specimen.request, specimen.proposal)
		fmt.Printf("%s %s (%d checks) %s\n", specimen.name, report.Verdict, len(report.Checks), report.Reason)
		if report.Verdict != specimen.verdict {
			return fmt.Errorf("%s expected %s", specimen.name, specimen.verdict)
		}
		if err := validation.CheckReport(specimen.request, report); err != nil {
			return fmt.Errorf("%s: %w", specimen.name, err)
		}
		if err := saveReport(dir, specimen.name, report); err != nil {
			return err
		}
		if specimen.name == "valid" {
			// These signed synthetic inputs exercise policy independently of signature validity.
			if len(report.Checks) != len(specimen.request.Acceptance.Checks) || len(report.Checks) == 0 {
				return errors.New("passing report omitted required checks")
			}
			report.Checks = report.Checks[:len(report.Checks)-1]
			if err := saveReport(dir, "omitted-check", report); err != nil {
				return err
			}
			report.Verdict, report.Reason = validation.Inconclusive, "synthetic check interrupted"
			if err := saveReport(dir, "inconclusive", report); err != nil {
				return err
			}
		}
	}
	return nil
}

func saveReport(dir, name string, report validation.Report) error {
	data, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name+".json"), data, 0600)
}
