package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"sec/internal/governance"
)

// dispatchV2LegacyEdit keeps v1 handlers intact while v2 adapters delegate all
// validation/publication to the shared engine. Invalid registries never fall
// through to the legacy direct writer.
// Contract: governance/governance-schema-v2.md §§9–10.
func dispatchV2LegacyEdit(flags editFlags, request governance.LegacyEditRequest, out io.Writer) (bool, error) {
	ctx := context.Background()
	version, err := governance.ProbeWorkspaceSchema(ctx, *flags.dir)
	if err != nil {
		return true, err
	}
	if version != 2 {
		return false, nil
	}
	request.Now = time.Now().UTC()
	if request.Operation == "new" {
		request.Fragment, err = legacyFragmentSelection(*flags.dir, request.Fragment)
		if err != nil {
			return true, err
		}
	}
	for i, file := range request.Files {
		request.Files[i], err = legacyFragmentSelection(*flags.dir, file)
		if err != nil {
			return true, err
		}
	}
	preview, err := governance.PreviewWorkspaceLegacyEdit(ctx, *flags.dir, request)
	if err != nil {
		return true, err
	}
	if *flags.write {
		lease, err := governance.AcquireWorkspaceWrite(ctx, *flags.dir, "legacy-"+request.Operation, preview.AffectedFiles)
		if err != nil {
			return true, err
		}
		request.Now = time.Now().UTC()
		stage, actual, err := lease.StageLegacyEdit(ctx, request)
		if err != nil {
			return true, errors.Join(err, lease.Close())
		}
		preview = actual
		if stage != nil {
			published, publishErr := stage.Publish(ctx, governance.PublishOptions{})
			if publishErr != nil {
				if !published.Committed && !published.RolledBack && !published.RecoveryRequired {
					publishErr = errors.Join(publishErr, stage.Abort())
				}
				return true, errors.Join(publishErr, lease.Close())
			}
		}
		if err := lease.Close(); err != nil {
			return true, err
		}
	}
	showDiff := true
	if request.Operation == "fmt" {
		showDiff = flags.set.Lookup("diff").Value.String() == "true"
	}
	if showDiff {
		for _, diff := range decisionDiffs(preview.Originals, preview.Changes) {
			if _, err := io.WriteString(out, diff.Diff); err != nil {
				return true, err
			}
		}
	}
	mode := "Preview"
	if *flags.write {
		mode = "Committed"
	}
	if _, err := fmt.Fprintf(out, "%s v2 %s: %d changed file(s).\n", mode, request.Operation, len(preview.Changes)); err != nil {
		return true, err
	}
	if !*flags.write && request.Operation == "fmt" && flagWasSet(flags.set, "check") && flags.set.Lookup("check").Value.String() == "true" && len(preview.Changes) > 0 {
		return true, fmt.Errorf("v2 files are not canonical; run yamlstatus fmt -write")
	}
	return true, nil
}

// legacyFragmentSelection accepts existing fragment spellings while refusing
// selections outside the ledger; registration is checked under the engine lock.
func legacyFragmentSelection(dir, file string) (string, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	candidate := file
	if !filepath.IsAbs(candidate) {
		absolute, err := filepath.Abs(candidate)
		if err != nil {
			return "", err
		}
		relative, err := filepath.Rel(root, absolute)
		if err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			candidate = absolute
		} else {
			candidate = filepath.Join(root, file)
		}
	}
	relative, err := filepath.Rel(root, candidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("select a registered file inside the governance directory")
	}
	return filepath.ToSlash(relative), nil
}
