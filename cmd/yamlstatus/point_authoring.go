package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"time"
	"unicode/utf8"

	"sec/internal/governance"
)

func runPointAuthoring(operation string, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus point "+operation, flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, pointChangeUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	asJSON := flags.Bool("json", false, "Structured preview/result")
	write := new(bool)
	if operation != "show" {
		flags.BoolVar(write, "write", false, "Commit the revalidated mutation")
	}
	legacy := flags.Bool("legacy", false, "Explicit legacy-ID lookup")
	var integration, unset bool
	var field, value, author, text, kind string
	switch operation {
	case "edit":
		flags.StringVar(&field, "field", "", "One authorable point field")
		flags.StringVar(&value, "value", "", "Exact scalar text or YAML sequence for a list field")
		flags.BoolVar(&unset, "unset", false, "Omit an optional field instead of assigning null")
	case "comment":
		flags.StringVar(&author, "author", "", "Actual caller identity")
		flags.StringVar(&text, "text", "", "Exact annotation text")
		flags.BoolVar(&integration, "integration", false, "Integration-scope annotation")
	case "note":
		flags.StringVar(&kind, "kind", "", "general, status or verification")
		flags.StringVar(&text, "text", "", "Exact note text")
		flags.BoolVar(&integration, "integration", false, "Integration-scope annotation")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("point %s requires one target ID", operation)
	}
	request := governance.PointChangeRequest{Operation: operation, Target: flags.Arg(0), Legacy: *legacy, Integration: integration, Now: time.Now().UTC()}
	switch operation {
	case "edit":
		if field == "" || unset == flagWasSet(flags, "value") {
			return fmt.Errorf("edit requires -field and exactly one of -value or -unset")
		}
		request.Edit = &governance.PointFieldEdit{Field: field, Unset: unset}
		if !unset {
			if !utf8.ValidString(value) {
				return fmt.Errorf("field value must be valid UTF-8; no replacement text is invented")
			}
			request.Edit.Value = []byte(value)
			if field == "description" || field == "priority" || field == "expectation" {
				request.Edit.Value, _ = json.Marshal(value)
			}
		}
	case "comment":
		request.Comment = &governance.AuthoredCommentInput{Author: author, Text: text}
	case "note":
		request.Note = &governance.Note{Kind: kind, Text: text}
	}
	ctx := context.Background()
	preview, err := governance.PreviewWorkspacePointChange(ctx, *dir, request)
	if err != nil {
		return err
	}
	if operation == "show" {
		if *asJSON {
			return json.NewEncoder(out).Encode(struct {
				SchemaVersion int `json:"schema_version"`
				governance.PointChangePreview
			}{1, preview})
		}
		if _, err := fmt.Fprintf(out, "%s in %s (%s), target %s\n", preview.Target, preview.File, preview.From, preview.EffectiveTarget); err != nil {
			return err
		}
		var readable any
		if err := json.Unmarshal(preview.Record, &readable); err != nil {
			return err
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(readable)
	}
	if *write {
		name, err := pointFragmentPath(*dir, preview.File)
		if err != nil {
			return err
		}
		lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "point-"+operation, []string{name})
		if err != nil {
			return err
		}
		request.Now = time.Now().UTC()
		stage, actual, err := lease.StagePointChange(ctx, request)
		if err != nil {
			return errors.Join(err, lease.Close())
		}
		preview = actual
		if stage != nil {
			published, publishErr := stage.Publish(ctx, governance.PublishOptions{})
			if publishErr != nil {
				if !published.Committed && !published.RolledBack && !published.RecoveryRequired {
					publishErr = errors.Join(publishErr, stage.Abort())
				}
				return errors.Join(publishErr, lease.Close())
			}
		}
		if err := lease.Close(); err != nil {
			return err
		}
	}
	return printPointChange(out, preview, *write, *asJSON)
}
func runPointNew(args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("yamlstatus point new", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprintln(errOut, pointChangeUsage) }
	dir := flags.String("dir", "governance", "Registered v2 governance directory")
	asJSON := flags.Bool("json", false, "Structured preview/result")
	write := flags.Bool("write", false, "Allocate and create atomically")
	file := flags.String("file", "", "Registered origin fragment")
	integration := flags.String("integration", "", "Owning integration ID")
	description := flags.String("description", "", "Exact obligation text")
	priority := flags.String("priority", "", "Optional critical, high, normal or low")
	expectation := flags.String("expectation", "", "Explicit acceptance expectation")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("point new allocates the identity; no positional ID is accepted")
	}
	request := governance.PointAllocationRequest{Fragment: *file, IntegrationID: *integration, Description: *description}
	if flagWasSet(flags, "priority") {
		p := governance.Priority(*priority)
		request.Priority = &p
	}
	if flagWasSet(flags, "expectation") {
		request.Expectation = expectation
	}
	ctx := context.Background()
	preview, err := governance.PreviewWorkspacePointAllocation(ctx, *dir, request)
	if err != nil {
		return err
	}
	if *write {
		absolute, err := filepath.Abs(*dir)
		if err != nil {
			return err
		}
		name := filepath.Base(absolute)
		lease, err := governance.AcquireWorkspaceWrite(ctx, *dir, "point-new", []string{path.Join(name, "index.yaml"), path.Join(name, *file)})
		if err != nil {
			return err
		}
		stage, actual, err := lease.StagePointAllocation(ctx, request)
		if err != nil {
			return errors.Join(err, lease.Close())
		}
		preview = actual
		published, publishErr := stage.Publish(ctx, governance.PublishOptions{})
		if publishErr != nil {
			if !published.Committed && !published.RolledBack && !published.RecoveryRequired {
				publishErr = errors.Join(publishErr, stage.Abort())
			}
			return errors.Join(publishErr, lease.Close())
		}
		if err := lease.Close(); err != nil {
			return err
		}
	}
	diffs := decisionDiffs(preview.Originals, preview.Changes)
	if *asJSON {
		return json.NewEncoder(out).Encode(struct {
			SchemaVersion   int                   `json:"schema_version"`
			Preview         bool                  `json:"preview"`
			ID              string                `json:"id"`
			Created         string                `json:"created"`
			PreviousCounter string                `json:"previous_counter"`
			NextCounter     string                `json:"next_counter"`
			Diffs           []decisionClosureDiff `json:"diffs"`
		}{1, !*write, preview.ID.String(), preview.Created.String(), preview.PreviousCounter.String(), preview.NextCounter.String(), diffs})
	}
	for _, diff := range diffs {
		if _, err := io.WriteString(out, diff.Diff); err != nil {
			return err
		}
	}
	mode := "Preview"
	if *write {
		mode = "Committed"
	}
	_, err = fmt.Fprintf(out, "%s new %s; created %s, next counter %s.\n", mode, preview.ID.String(), preview.Created.String(), preview.NextCounter.String())
	return err
}
