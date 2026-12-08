package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

func verify(ctx context.Context, dir string, specimens []specimen) error {
	requests := make(map[string]validation.Request, len(specimens))
	reports := make(map[string]validation.Report, len(specimens))
	for _, specimen := range specimens {
		requests[specimen.name] = specimen.request
		report, err := validation.Verify(ctx, specimen.request, filepath.Join(dir, specimen.name+".json"))
		if err != nil {
			return fmt.Errorf("%s: %w", specimen.name, err)
		}
		if report.Verdict != specimen.verdict {
			return fmt.Errorf("%s: got %s, expected %s", specimen.name, report.Verdict, specimen.verdict)
		}
		reports[specimen.name] = report
	}

	progress := 0
	mark := func(label string) {
		progress++
		fmt.Printf("%s%s %d/8 %s\n", strings.Repeat("█", progress), strings.Repeat("░", 8-progress), progress, label)
	}

	valid, request := reports["valid"], requests["valid"]
	path := filepath.Join(dir, "valid.json")
	mark("valid patch, complete checks, authenticated report")

	if len(reports["wrong-digest"].Checks) != 0 || len(reports["wrong-base"].Checks) != 0 {
		return errors.New("digest and base must be rejected before checks")
	}
	wrongRecipe := request
	wrongRecipe.Acceptance.Recipe.Digest[0] ^= 1
	if err := validation.CheckReport(wrongRecipe, valid); !errors.Is(err, validation.ErrInvalidReport) {
		return fmt.Errorf("unauthorized recipe was not rejected: %v", err)
	}
	wrongRun := request
	wrongRun.Run.ID = "1"
	if _, err := validation.Verify(ctx, wrongRun, path); !errors.Is(err, validation.ErrUnauthenticated) {
		return fmt.Errorf("wrong authenticated run identity was not rejected: %v", err)
	}
	if err := rejectTamperedBytes(ctx, request, path); err != nil {
		return err
	}
	mark("altered digest, wrong base, unauthorized recipe and run identity rejected")

	for _, name := range []string{"traversal", "symlink", "protected"} {
		if len(reports[name].Checks) != 0 {
			return fmt.Errorf("%s reached build or checks", name)
		}
	}
	mark("traversal, symlink and protected change rejected before execution")

	if !failedCheck(reports["negative"], "negative") {
		return errors.New("negative acceptance test did not fail as expected")
	}
	if _, err := validation.Verify(ctx, request, filepath.Join(dir, "omitted-check.json")); !errors.Is(err, validation.ErrInvalidReport) {
		return fmt.Errorf("signed report with omitted check was not rejected: %v", err)
	}
	inconclusive, err := validation.Verify(ctx, request, filepath.Join(dir, "inconclusive.json"))
	if err != nil || inconclusive.Verdict != validation.Inconclusive {
		return fmt.Errorf("inconclusive report did not remain inconclusive: %v", err)
	}
	mark("omitted check, negative failure and inconclusive result prevented PASS")

	first, retry := reports["infra"], reports["retry"]
	if len(first.Checks) != 0 || first.Candidate != retry.Candidate || first.Patch != retry.Patch || first.RequestID == retry.RequestID {
		return errors.New("infrastructure retry must preserve the candidate and digest in a distinct request")
	}
	mark("one bounded retry after infrastructure failure used the same digest")

	duplicate, err := validation.Verify(ctx, request, path)
	if err != nil || duplicate.FinishedAt != valid.FinishedAt || duplicate.Verdict != valid.Verdict {
		return fmt.Errorf("replaying the identical report changed the verification result: %v", err)
	}
	conflict := reports["conflicting-report"]
	if conflict.Candidate != valid.Candidate || conflict.Patch != valid.Patch || conflict.RequestID != valid.RequestID || conflict.Verdict == valid.Verdict {
		return errors.New("contradictory evidence for the same request was not demonstrated")
	}
	mark("identical evidence verified twice and contradictory verdicts identified")

	expired := valid
	expired.FinishedAt = request.Deadline
	if err := validation.CheckReport(request, expired); !errors.Is(err, validation.ErrInvalidReport) {
		return fmt.Errorf("late PASS was not rejected: %v", err)
	}
	stale := request
	stale.Candidate.Generation++
	if err := validation.CheckReport(stale, valid); !errors.Is(err, validation.ErrInvalidReport) {
		return fmt.Errorf("stale candidate generation was not rejected: %v", err)
	}
	mark("late report and obsolete generation rejected")

	if !failedCheck(reports["composition"], "functional") {
		return errors.New("the composed patches did not fail the functional check")
	}
	mark("two individually passing patches failed the composed check")
	return nil
}

func failedCheck(report validation.Report, id string) bool {
	for _, check := range report.Checks {
		if check.ID == id {
			return check.Result == "fail"
		}
	}
	return false
}

func rejectTamperedBytes(ctx context.Context, request validation.Request, path string) error {
	contents, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	root, err := os.MkdirTemp("", "validation-tamper-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	tampered := filepath.Join(root, "report.json")
	if err := os.WriteFile(tampered, append(contents, '\n'), 0600); err != nil {
		return err
	}
	if _, err := validation.Verify(ctx, request, tampered); !errors.Is(err, validation.ErrUnauthenticated) {
		return fmt.Errorf("altered report bytes were not rejected cryptographically: %v", err)
	}
	return nil
}
