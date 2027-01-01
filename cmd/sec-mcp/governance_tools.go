package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"sec/internal/governance"
	"sec/internal/platform/cbindings"
)

type governanceSelectionArguments struct {
	File           string `json:"file,omitempty" jsonschema:"Registered fragment filename, for example types.yaml; never an arbitrary path."`
	Integration    string `json:"integration,omitempty" jsonschema:"Optional exact integration ID."`
	TargetVersion  string `json:"target_version,omitempty" jsonschema:"Exact target version; mutually exclusive with through_version. Omit both to include all versions."`
	ThroughVersion string `json:"through_version,omitempty" jsonschema:"Include targets through this version using canonical SemVer precedence."`
	Scope          string `json:"scope,omitempty" jsonschema:"compiler (default), library, or all."`
	Sequential     bool   `json:"sequential,omitempty" jsonschema:"Use canonical deterministic order instead of random selection (the default)."`
}

// governanceDirectory binds the optional tool to an explicitly selected ledger
// before protocol input is accepted. No parent/cwd search or CLI subprocess.
// Contract: internal/governance/ADAPTER_BOUNDARY.md — structured operations.
func governanceDirectory(selected string) (string, error) {
	if selected == "" {
		return "", nil
	}
	dir, err := filepath.Abs(selected)
	if err != nil {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("--governance directory: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("--governance requires an existing ledger directory")
	}
	return dir, nil
}

// governanceSelectionRequest translates only query options; validation,
// readiness, claims, dependency checks and selection stay in the shared engine.
// Contract: governance/governance-schema-v2.md — §§6.2–6.4,8–10.
func governanceSelectionRequest(in governanceSelectionArguments) (governance.SelectionRequest, error) {
	request := governance.SelectionRequest{
		File: in.File, IntegrationID: in.Integration,
		Scope: governance.StatisticsScope(in.Scope), Sequential: in.Sequential,
	}
	if in.TargetVersion != "" && in.ThroughVersion != "" {
		return request, fmt.Errorf("target_version and through_version are mutually exclusive")
	}
	version, mode := in.TargetVersion, governance.ExactVersion
	if in.ThroughVersion != "" {
		version, mode = in.ThroughVersion, governance.CumulativeVersions
	}
	if version != "" {
		parsed, err := governance.ParseVersion(version)
		if err != nil {
			return request, err
		}
		request.Filter = governance.VersionFilter{Mode: mode, Version: &parsed}
	}
	return request, nil
}

// registerGovernanceTools exposes ready work without creating reservations or
// changing point state. Return the engine's transport model without CLI parsing
// or a second interpretation of readiness, scope, priority or empty results.
// Contract: internal/governance/ADAPTER_BOUNDARY.md; governance/governance-schema-v2.md — §§6.3–6.4,8–10.
func registerGovernanceTools(server *mcp.Server, ledger string) {
	tool := descriptor(cbindings.WorkspaceTool{Name: "governance.select", ReadOnly: true},
		"Select implementation work", "Select a ready Remaining or Partial governance point through yamlstatus's shared engine. Supports file, integration, version and compiler/library scope filters. Defaults to random compiler work across ALL target versions; pass target_version for current-release work. Blocked, completed and actively reserved points are excluded. Empty is a successful result, never permission to select blocked work. This read-only query creates no reservation; inspect the referenced rulebooks before implementing.")
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in governanceSelectionArguments) (*mcp.CallToolResult, governance.WorkSelection, error) {
		if err := ctx.Err(); err != nil {
			return nil, governance.WorkSelection{}, err
		}
		request, err := governanceSelectionRequest(in)
		if err != nil {
			return nil, governance.WorkSelection{}, err
		}
		out, err := governance.SelectWorkspaceWork(ctx, ledger, request)
		return nil, out, err
	})
}
