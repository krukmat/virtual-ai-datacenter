// Vdc-batch advances or reads a batch in the existing coordinator store.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"

	"github.com/krukmat/virtual-ai-datacenter/internal/horde"
	"github.com/krukmat/virtual-ai-datacenter/internal/store"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout, nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output io.Writer, transport http.RoundTripper) error {
	if len(args) == 0 {
		return errors.New("usage: vdc-batch run|resume|status|export|reserve-validation|export-validation|validate|validate-public|publish")
	}
	command := args[0]
	switch command {
	case "reserve-validation", "export-validation", "validate", "validate-public", "publish":
		return validationCommand(ctx, args, output)
	case "run", "resume", "status", "export":
	default:
		return errors.New("unknown vdc-batch command")
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	directory := flags.String("store", "", "private coordinator store directory")
	batchPath := flags.String("batch", "", "batch JSON file")
	var policyPath *string
	advance := command == "run" || command == "resume"
	if advance {
		policyPath = flags.String("policy", "", "trusted operator policy JSON file")
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *directory == "" || *batchPath == "" ||
		(advance && *policyPath == "") {
		return fmt.Errorf("%s requires --store and --batch, plus --policy when advancing", command)
	}

	var input batchInput
	if err := readBatchJSON(*batchPath, &input); err != nil {
		return fmt.Errorf("read batch: %w", err)
	}
	if err := input.validate(); err != nil {
		return err
	}

	if !advance {
		coordinator, err := store.Open(*directory)
		if err != nil {
			return err
		}
		return json.NewEncoder(output).Encode(readResults(coordinator, input, command == "export"))
	}

	var policy batchPolicy
	if err := readBatchJSON(*policyPath, &policy); err != nil {
		return fmt.Errorf("read operator policy: %w", err)
	}
	authorizations, err := policy.authorizations()
	if err != nil {
		return err
	}
	client, err := horde.NewClient(policy.Origin, policy.Account, os.Getenv("VDC_HORDE_API_KEY"), &http.Client{Transport: transport})
	if err != nil {
		return err
	}
	coordinator, err := openBatchStore(*directory, command == "run")
	if err != nil {
		return err
	}
	for _, profile := range policy.Profiles {
		if _, err := coordinator.RecordProfile(profile); err != nil {
			return errors.New("operator profile approval could not be recorded")
		}
	}
	results := advanceBatch(ctx, coordinator, client, input, authorizations, policy.Actor, command == "run")
	return json.NewEncoder(output).Encode(results)
}

func openBatchStore(directory string, initialize bool) (*store.Store, error) {
	coordinator, err := store.Open(directory)
	if !initialize || !errors.Is(err, os.ErrNotExist) {
		return coordinator, err
	}
	if err := os.Mkdir(directory, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	return store.Initialize(directory)
}

func readBatchJSON(path string, value any) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return errors.New("invalid JSON or unexpected field")
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}
