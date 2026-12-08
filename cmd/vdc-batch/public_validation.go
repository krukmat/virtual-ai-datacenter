package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
	"github.com/krukmat/virtual-ai-datacenter/internal/validation"
)

const publicValidationLimit = 8 << 20

type publicValidationInput struct {
	Request  validation.Request
	Proposal contracts.PatchProposal
}

func validatePublicCandidate(ctx context.Context, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("validate-public", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	inputPath := flags.String("input", "", "operator-authorized public validation input")
	repository := flags.String("repository", ".", "pinned public checkout")
	report := flags.String("report", "", "new report file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *inputPath == "" || *report == "" {
		return errors.New("validate-public requires --input and --report")
	}
	file, err := os.Open(*inputPath)
	if err != nil {
		return err
	}
	defer file.Close()
	payload, err := io.ReadAll(io.LimitReader(file, publicValidationLimit+1))
	if err != nil {
		return err
	}
	var input publicValidationInput
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if len(payload) > publicValidationLimit || decoder.Decode(&input) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return errors.New("invalid public validation input")
	}
	if err := validation.CheckGoRequest(input.Request); err != nil {
		return err
	}
	if input.Request.Base.Commit != input.Request.Run.Commit {
		return errors.New("public validation requires the base and workflow to share a commit")
	}
	return executeValidation(ctx, input.Request, input.Proposal, *repository, *report, json.NewEncoder(output))
}
