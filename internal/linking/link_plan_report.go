package linking

import (
	"context"
	"io"
	"regexp"
	"sort"
	"strings"
)

// planIdentity is everything that can affect the image. Paths of temporary
// and host files are left out; the content they name is not.
// Rules: rules/compiler/linking.md — § 62.
type planIdentity struct {
	Plan, Variant   string
	Environment     LinkEnvironment
	DriverVersion   string
	LinkerVersion   string
	Capabilities    []string
	Inputs          []inputIdentity
	Imports         []string
	Required        []RequiredSymbol
	Strip           bool
	LTO, Debug      string
	Reproducibility LinkReproducibilityStrategy
}

type inputIdentity struct{ Kind, Name, Digest string }

// identity collects the plan's cache identity.
// Rules: rules/compiler/linking.md — § 62.
func (plan LinkPlan) identity() planIdentity {
	identity := planIdentity{Plan: plan.request.PlanID, Variant: plan.request.Variant, Environment: plan.request.Environment,
		DriverVersion: plan.request.Toolchain.DriverVersion, LinkerVersion: plan.request.Toolchain.LinkerVersion, Capabilities: plan.request.Toolchain.Capabilities,
		Imports: plan.Imports, Required: plan.Required, Strip: plan.request.Strip, LTO: "none", Debug: "none", Reproducibility: GNUContentBuildID}
	for _, input := range plan.Inputs {
		identity.Inputs = append(identity.Inputs, inputIdentity{input.Kind, input.Name, input.Digest})
	}
	return identity
}

// Fingerprint identifies the plan for reuse and comparison.
// Rules: rules/compiler/linking.md — §§ 61–62.
func (plan LinkPlan) Fingerprint() string { return plan.fingerprint }

// Arguments returns the driver's arguments without its output path.
// Rules: rules/compiler/linking.md — §§ 59, 65.
func (plan LinkPlan) Arguments() []string { return append([]string(nil), plan.arguments...) }

// LinkPlanReport is the inspectable form of a plan.
// Rules: rules/compiler/linking.md — § 65.
type LinkPlanReport struct {
	Schema          int                    `json:"schema"`
	Fingerprint     string                 `json:"fingerprint"`
	CompilationPlan string                 `json:"compilation_plan"`
	Variant         string                 `json:"variant,omitempty"`
	Environment     string                 `json:"environment"`
	Target          string                 `json:"target"`
	OutputKind      OutputArtifactKind     `json:"output_kind"`
	Output          string                 `json:"output"`
	Entry           string                 `json:"entry"`
	DynamicLoader   string                 `json:"dynamic_loader"`
	Driver          LinkToolReport         `json:"driver"`
	Linker          LinkToolReport         `json:"linker"`
	SearchPaths     []LinkSearchPathReport `json:"search_paths"`
	Inputs          []LinkInputReport      `json:"inputs"`
	Libraries       []LinkLibraryReport    `json:"libraries"`
	Roots           []LinkRootReport       `json:"roots"`
	Required        []LinkRequiredReport   `json:"required"`
	Strip           bool                   `json:"strip"`
	LTO             string                 `json:"lto"`
	RawOptions      []string               `json:"raw_options"`
	Arguments       []string               `json:"arguments"`
}

type LinkToolReport struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Origin  string `json:"origin,omitempty"`
}

type LinkSearchPathReport struct {
	Path   string `json:"path"`
	Origin string `json:"origin"`
}

type LinkInputReport struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Digest string `json:"sha256"`
	Origin string `json:"origin"`
}

type LinkLibraryReport struct {
	Name    string   `json:"name"`
	Loader  string   `json:"loader_name"`
	Path    string   `json:"path"`
	Symbols []string `json:"symbols"`
}

type LinkRequiredReport struct {
	Symbol      string `json:"symbol"`
	Description string `json:"description"`
}

type LinkRootReport struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Symbol string `json:"symbol"`
	Reason string `json:"reason"`
}

// Report describes the resolved plan for build diagnostics.
// Rules: rules/compiler/linking.md — § 65.
func (plan LinkPlan) Report() LinkPlanReport {
	request := plan.request
	report := LinkPlanReport{Schema: 1, Fingerprint: plan.fingerprint, CompilationPlan: request.PlanID, Variant: request.Variant, Environment: request.Environment.Identity,
		Target: request.Environment.Triple, OutputKind: request.Environment.Output, Output: request.Output, Entry: request.Environment.Entry.Physical, DynamicLoader: request.Environment.DynamicLoader,
		Driver: LinkToolReport{Path: request.Toolchain.Driver, Version: request.Toolchain.DriverVersion, Origin: request.Toolchain.DriverOrigin},
		Linker: LinkToolReport{Path: request.Toolchain.Linker, Version: request.Toolchain.LinkerVersion}, Strip: request.Strip, LTO: "none", RawOptions: []string{}, Arguments: plan.Arguments()}
	for _, path := range request.Toolchain.SearchPaths {
		report.SearchPaths = append(report.SearchPaths, LinkSearchPathReport{Path: path.Path, Origin: path.Origin})
	}
	for _, input := range plan.Inputs {
		report.Inputs = append(report.Inputs, LinkInputReport(input))
	}
	for _, dependency := range plan.Dependencies {
		library := LinkLibraryReport{Name: string(dependency.Selection.Dependency), Loader: dependency.Realization.LoaderIdentity, Path: dependency.Realization.Path}
		for _, resolved := range dependency.Resolution.Resolved {
			library.Symbols = append(library.Symbols, resolved.Symbol.ForeignName)
		}
		sort.Strings(library.Symbols)
		report.Libraries = append(report.Libraries, library)
	}
	for _, required := range plan.Required {
		report.Required = append(report.Required, LinkRequiredReport{Symbol: required.Name, Description: required.Description})
	}
	described := map[BinarySymbolIdentity]string{}
	for _, object := range request.Objects {
		for _, symbol := range object.Symbols {
			described[symbol.Symbol] = symbol.Description
		}
	}
	for _, root := range plan.Reachability.Roots {
		symbol := root.Symbol.ForeignName
		if root.Symbol.Native.Valid() {
			symbol = described[root.Symbol.Native]
		}
		report.Roots = append(report.Roots, LinkRootReport{ID: string(root.ID), Kind: string(root.Kind), Symbol: symbol, Reason: root.Reason})
	}
	return report
}

var symbolWord = regexp.MustCompile(`[A-Za-z_$.][A-Za-z0-9_$.]*`)

// translate appends the declarations behind the symbol names in a linker
// message. The raw text stays as secondary detail.
// Rules: rules/compiler/linking.md — § 63.
func (plan LinkPlan) translate(text string) string {
	names := map[string]string{}
	for _, word := range symbolWord.FindAllString(text, -1) {
		if description := plan.names[word]; description != "" {
			names[word] = description
		}
	}
	text = strings.TrimSpace(text)
	for _, name := range sortedNames(names) {
		text += "\n" + name + " is " + names[name]
	}
	return text
}

// Link runs the plan's invocation, verifies the image and publishes it. The
// working directory and environment are the toolchain's controlled ones.
// Rules: rules/compiler/linking.md — §§ 50–51, 58–61, 63–64.
func (plan LinkPlan) Link(ctx context.Context, stdout, stderr io.Writer) error {
	toolchain, environment := plan.request.Toolchain, plan.request.Environment
	policy, err := NewLinkReproducibilityPolicy(LinkReproducibilityFacts{Environment: environment.Identity, Target: environment.Triple,
		Toolchain: toolchain.DriverVersion + "; " + toolchain.LinkerVersion, Tool: toolchain.Driver, Capability: LinkReproducibilitySupported, Strategy: GNUContentBuildID})
	if err != nil {
		return err
	}
	// Short command lines go directly to the driver.
	transport := ResponseFileStyle("")
	if len(plan.arguments) > 256 {
		transport = GNUResponseFile
	}
	err = RunDriver(ctx, DriverRequest{Tool: toolchain.Driver, Target: environment.Triple, Output: plan.request.Output, Arguments: plan.Arguments(), Stdout: stdout, Stderr: stderr,
		ResponseFile: transport, WorkingDirectory: toolchain.WorkingDirectory, Environment: toolchain.ProcessEnvironment,
		LinkEnvironment: environment.Identity, Reproducibility: &policy, Verify: plan.VerifyArtifact})
	if failure, ok := err.(*Failure); ok && failure.Class == LinkResolutionFailure {
		failure.Detail = plan.translate(failure.Detail)
	}
	return err
}
