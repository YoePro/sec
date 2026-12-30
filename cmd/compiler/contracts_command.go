package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/diagnostics"
	"sec/internal/platform/analysiscontracts"
	"sec/internal/platform/cbindingplan"
	"sec/internal/project"
	"sec/internal/sema"
)

const contractsUsage = `usage: sec contracts generate <file.sec|TargetName> --library NAME [--library-versions RANGE] [--provenance TEXT] [--id ID --version VERSION] [--module NAME] [--variant NAME] [--target <os-arch>] [--json]
       sec contracts validate <file.sec|TargetName> [--file FILE] [--variant NAME] [--target <os-arch>] [--json]`

const contractsDetails = `A Sec declaration such as @stackBound or @noReentry on an extern function is a claim about foreign code. The file analysis-contracts.toml at the root of a C-binding package says who vouches for the claim, for which library versions and platform.

generate prints that file for every extern function in the selected plan that states such a guarantee; --module limits it to one Sec module. The compiler fills in identities and fingerprints. You supply the native library, the versions the evidence covers and a reference to the evidence. Without --library-versions or --provenance the field is left empty and the file is a draft, which is never used as evidence. --id and --version name the contract package; without them the C-binding package that the plan selected is used. Nothing is written to the project, and no trust is granted.

validate checks the selected package's file, or the one given with --file, against the same program: the schema, whether each record still belongs to its declaration, whether it applies to the platform, and whether the project trusts the package. It never runs foreign code and never writes. It exits 2 when the file or the project's trust configuration is not valid.

Example:
  sec contracts generate main.sec --library libcrypto --library-versions ">=3.0, <4.0" --provenance "vendor report 7" > analysis-contracts.toml`

// cliContractInspection is set while `sec contracts` analyzes a program. The
// command reports the trust configuration itself, and must be able to generate
// the package that the project already authorizes.
var cliContractInspection bool

type contractsOptions struct {
	input, file, module, variant string
	target                       CompilerTarget
	targetSet, asJSON            bool
	scope                        analysiscontracts.DraftScope
}

// contractsReport is the `sec.contracts` JSON document.
type contractsReport struct {
	Format      string                `json:"format"`
	Version     int                   `json:"version"`
	Operation   string                `json:"operation"`
	Status      string                `json:"status"`
	Target      string                `json:"target"`
	Variant     string                `json:"variant,omitempty"`
	File        string                `json:"file,omitempty"`
	Package     *contractsPackageJSON `json:"package,omitempty"`
	Trust       string                `json:"trust,omitempty"`
	Records     []contractsRecordJSON `json:"records"`
	Missing     []string              `json:"missing,omitempty"`
	Content     string                `json:"content,omitempty"`
	Diagnostics []contractsDiagnostic `json:"diagnostics"`
}

type contractsPackageJSON struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

type contractsRecordJSON struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Library     string `json:"library"`
	Status      string `json:"status"`
	Declaration string `json:"declaration,omitempty"`
}

type contractsDiagnostic struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// contractsPlan is the analyzed program of one selected plan.
type contractsPlan struct {
	analyzer                    *sema.Analyzer
	bindings                    *cbindingplan.Plan
	root, manifest, variant     string
	projectTarget               string
	os, arch, abi, targetString string
}

// runContractsCommand implements `sec contracts`. It returns 0 on success, 1
// for a usage or input error and 2 for metadata that is not valid; a program
// that does not compile ends in the shared analysis pipeline.
// Rules: rules/tooling/cli.md — § 11(1)-(3).
func runContractsCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "generate" && args[0] != "validate" {
		fmt.Fprintln(stderr, contractsUsage)
		return 1
	}
	operation := args[0]
	fail := func(err error) int {
		fmt.Fprintf(stderr, "sec contracts %s: %v\n", operation, err)
		return 1
	}
	options, err := parseContractsOptions(operation, args[1:])
	if err != nil {
		fail(err)
		fmt.Fprintln(stderr, contractsUsage)
		return 1
	}
	plan, err := analyzeContractsPlan(options)
	if err != nil {
		return fail(err)
	}
	report := contractsReport{Format: "sec.contracts", Version: 1, Operation: operation, Status: "complete", Target: plan.targetString, Variant: plan.variant,
		Records: []contractsRecordJSON{}, Diagnostics: []contractsDiagnostic{}}
	if operation == "generate" {
		err = generateContracts(options, plan, &report)
	} else {
		report.Status = "valid"
		err = validateContracts(options, plan, &report)
	}
	if err != nil {
		return fail(err)
	}
	if options.asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(report); err != nil {
			return fail(err)
		}
	} else {
		report.write(stdout, stderr)
	}
	if report.Status == "invalid" {
		return 2
	}
	return 0
}

// parseContractsOptions reads the arguments after the subcommand. An option
// that the subcommand does not have is an error, never ignored.
// Rules: rules/tooling/cli.md — §§ 2, 4(4), 11(1).
func parseContractsOptions(operation string, args []string) (contractsOptions, error) {
	options := contractsOptions{target: hostCompilerTarget()}
	values := map[string]*string{"--variant": &options.variant}
	if operation == "generate" {
		for name, to := range map[string]*string{"--library": &options.scope.Library, "--library-versions": &options.scope.LibraryVersions, "--provenance": &options.scope.Provenance,
			"--id": &options.scope.PackageID, "--version": &options.scope.PackageVersion, "--module": &options.module} {
			values[name] = to
		}
	} else {
		values["--file"] = &options.file
	}
	var target string
	values["--target"] = &target
	seen := map[string]bool{}
	for index := 0; index < len(args); index++ {
		name, value, inline := strings.Cut(args[index], "=")
		if !strings.HasPrefix(name, "-") {
			if options.input != "" {
				return options, fmt.Errorf("more than one input: %s and %s", options.input, args[index])
			}
			options.input = args[index]
			continue
		}
		if seen[name] {
			return options, fmt.Errorf("%s given more than once", name)
		}
		seen[name] = true
		if args[index] == "--json" {
			options.asJSON = true
			continue
		}
		to, known := values[name]
		if !known {
			names := []string{"--json"}
			for name := range values {
				names = append(names, name)
			}
			sort.Strings(names)
			return options, fmt.Errorf("unknown option %s%s", name, nearestSuggestion(name, names))
		}
		if !inline {
			if index+1 == len(args) {
				return options, fmt.Errorf("%s requires a value", name)
			}
			index++
			value = args[index]
		}
		if strings.TrimSpace(value) == "" {
			return options, fmt.Errorf("%s requires a value", name)
		}
		*to = value
	}
	if options.input == "" {
		return options, fmt.Errorf("a source file or a declared Target name is required")
	}
	if target != "" {
		parsed, ok := parseCompilerTarget(target)
		if !ok {
			return options, fmt.Errorf("invalid target %q", target)
		}
		options.target, options.targetSet = parsed, true
	}
	if operation == "generate" {
		if options.scope.Library == "" {
			return options, fmt.Errorf("--library names the native library that contains the functions")
		}
		if (options.scope.PackageID == "") != (options.scope.PackageVersion == "") {
			return options, fmt.Errorf("--id and --version belong together")
		}
	}
	return options, nil
}

// analyzeContractsPlan selects one plan as `sec build` does and runs the shared
// analysis on it. A named Target with several Variants needs --variant.
// Rules: rules/tooling/cli.md — § 11(2)-(3); rules/projects/projects.md — §§ 17, 19, 21.
func analyzeContractsPlan(options contractsOptions) (contractsPlan, error) {
	build := buildCommandOptions{InputFile: options.input, Target: options.target, TargetSet: options.targetSet}
	info, statErr := os.Stat(options.input)
	named := statErr != nil || info.IsDir()
	if named {
		// No output is made, so the output layout needs no real profile.
		build.Profile = "contracts"
	}
	selection, err := selectBuildJobs(build)
	if err != nil {
		return contractsPlan{}, err
	}
	if path, found := findNearestProjectManifest(filepath.Dir(options.input)); found && !named {
		// Without the project's Targets, their trust would be left out silently.
		if _, err := project.LoadManifest(path); err != nil {
			return contractsPlan{}, err
		}
	}
	var jobs []buildVariant
	for _, job := range selection.jobs {
		if !named || options.variant == "" || job.name == options.variant {
			jobs = append(jobs, job)
		}
	}
	if len(jobs) == 0 {
		return contractsPlan{}, fmt.Errorf("Target %s has no Variant %q for the requested platform", selection.target, options.variant)
	}
	if len(jobs) > 1 {
		return contractsPlan{}, fmt.Errorf("Target %s has several Variants; choose one with --variant", selection.target)
	}
	job := jobs[0]
	oldVariant, oldTarget, oldInspection, oldDefer := cliCBindingVariant, cliPlanTarget, cliContractInspection, deferSemaWarnings
	defer func() {
		cliCBindingVariant, cliPlanTarget, cliContractInspection, deferSemaWarnings = oldVariant, oldTarget, oldInspection, oldDefer
	}()
	cliCBindingVariant, cliPlanTarget, cliContractInspection, deferSemaWarnings = options.variant, selection.target, true, true
	if named {
		cliCBindingVariant = job.name
	}
	target := job.options.Target
	inputs := []string{job.options.InputFile}
	sources := collectSourceRootsFromInputs(inputs)
	definition, ok := findTargetDefinition(target)
	if !ok {
		return contractsPlan{}, fmt.Errorf("unsupported target %s", target)
	}
	plan := contractsPlan{os: definition.OS, arch: definition.Arch, abi: definition.ABI, targetString: target.String(), projectTarget: selection.target}
	if request := cliPlanRequest(sources, target); request.ManifestPath != "" {
		plan.root, plan.manifest, plan.variant = request.Root(), request.Manifest, request.SelectedVariant()
		if options.variant != "" {
			if platform, found := contractsVariantPlatform(plan.manifest, options.variant); !found || platform != target {
				return contractsPlan{}, fmt.Errorf("the project has no Variant %q for %s", options.variant, target)
			}
		}
		// Problems are reported by the shared pipeline below.
		plan.bindings, _ = cbindingplan.Resolve(plan.root, cliCBindingVariant, target)
	} else if options.variant != "" {
		return contractsPlan{}, fmt.Errorf("--variant needs a project manifest")
	}
	program, summary := parseSourceInputs(inputs, target, true)
	plan.analyzer = analyzeProgramWithSourcesRetained(program, target, sources, summary, false)
	return plan, nil
}

// contractsVariantPlatform is the platform of one Variant of the manifest.
// Rules: rules/projects/projects.md — § 19.
func contractsVariantPlatform(manifest, name string) (CompilerTarget, bool) {
	doc, err := project.ParseManifestDocument(manifest)
	if err != nil {
		return CompilerTarget{}, false
	}
	variant, err := doc.Table("variant", name)
	if err != nil || variant == nil {
		return CompilerTarget{}, false
	}
	osName, _ := variant["os"].(string)
	arch, _ := variant["arch"].(string)
	return parseCompilerTarget(osName + "-" + arch)
}

// subjects lists the foreign declarations of the program, with the identities
// they have when library contains them, in an order that depends only on the
// program.
// Rules: rules/platform/ffi.md — §§ 57.1, 57.6.
func (plan contractsPlan) subjects(library, module string) []analysiscontracts.Subject {
	found := map[string]analysiscontracts.Subject{}
	for _, functions := range plan.analyzer.Functions() {
		for _, function := range functions {
			if module != "" && function.Module != module {
				continue
			}
			subject, ok := sema.ForeignContractSubject(function, library)
			if !ok {
				continue
			}
			if function.Module != "" && !strings.HasPrefix(subject.Name, function.Module+".") {
				subject.Name = function.Module + "." + subject.Name
			}
			id, _ := subject.Identity("")
			found[id] = subject
		}
	}
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if left, right := found[ids[i]].Name, found[ids[j]].Name; left != right {
			return left < right
		}
		return ids[i] < ids[j]
	})
	subjects := make([]analysiscontracts.Subject, len(ids))
	for index, id := range ids {
		subjects[index] = found[id]
	}
	return subjects
}

// generateContracts fills the report with a contract file for the declarations
// that state a guarantee.
// Rules: rules/tooling/cli.md — § 11(2).
func generateContracts(options contractsOptions, plan contractsPlan, report *contractsReport) error {
	scope := options.scope
	scope.OS, scope.Arch, scope.ABI = plan.os, plan.arch, plan.abi
	if scope.PackageID == "" {
		if plan.bindings == nil || !plan.bindings.FromProject() {
			return fmt.Errorf("the plan selects no C-binding package of the project; name the contract package with --id and --version")
		}
		scope.PackageID, scope.PackageVersion = plan.bindings.Resolution.PackageID, plan.bindings.Resolution.PackageVersion
	}
	var subjects []analysiscontracts.Subject
	for _, subject := range plan.subjects(scope.Library, options.module) {
		if subject.Declared.Empty() {
			continue
		}
		subjects = append(subjects, subject)
		id, _ := subject.Identity(scope.PackageID)
		report.Records = append(report.Records, contractsRecordJSON{Kind: string(subject.Kind), ID: id, Library: scope.Library, Status: "generated", Declaration: subject.Name})
	}
	content, missing, problems := analysiscontracts.Generate(scope, subjects)
	if len(problems) != 0 {
		messages := make([]string, len(problems))
		for index, problem := range problems {
			messages[index] = problem.Message
		}
		return fmt.Errorf("%s", strings.Join(messages, "; "))
	}
	report.Package = &contractsPackageJSON{ID: scope.PackageID, Version: scope.PackageVersion}
	report.Content, report.Missing = content, missing
	if len(missing) != 0 {
		report.Status = "draft"
	}
	return nil
}

// validateContracts checks one contract file against the plan and the project's
// trust configuration.
// Rules: rules/tooling/cli.md — § 11(3); rules/projects/projects.md — § 54(3)-(5).
func validateContracts(options contractsOptions, plan contractsPlan, report *contractsReport) error {
	var pkg *analysiscontracts.Package
	var problems []analysiscontracts.Diagnostic
	// A file named on the command line is always external.
	compiler := options.file == "" && plan.bindings != nil && !plan.bindings.FromProject()
	origin := "project"
	if options.file != "" {
		text, err := os.ReadFile(options.file)
		if err != nil {
			return err
		}
		report.File, origin = options.file, options.file
		pkg, problems = analysiscontracts.Parse(string(text))
	} else if plan.bindings != nil {
		report.File = analysiscontracts.DefaultFile
		handle, err := os.OpenRoot(plan.root)
		if err != nil {
			return err
		}
		defer handle.Close()
		pkg, problems = cbindingplan.ContractPackage(handle, plan.bindings)
	}
	if pkg == nil && len(problems) == 0 {
		return fmt.Errorf("the plan has no %s: it belongs at the root of the selected C-binding package; name another file with --file", analysiscontracts.DefaultFile)
	}
	add := func(id, message string) {
		report.Status = "invalid"
		report.Diagnostics = append(report.Diagnostics, contractsDiagnostic{ID: id, Message: message})
	}
	if pkg != nil {
		report.Package = &contractsPackageJSON{ID: pkg.ID, Version: pkg.Version.String(), Fingerprint: pkg.Fingerprint()}
		var results []analysiscontracts.RecordResult
		results, problems = analysiscontracts.Validate(pkg, plan.os, plan.arch, plan.abi, func(library string) []analysiscontracts.Subject { return plan.subjects(library, "") })
		for _, result := range results {
			report.Records = append(report.Records, contractsRecordJSON{Kind: string(result.Record.Kind), ID: result.Record.ID, Library: result.Record.Library,
				Status: string(result.Status), Declaration: result.Declaration})
		}
	}
	for _, problem := range problems {
		add(diagnostics.ConfigurationAnalysisContractsInvalidMetadata, problem.Message)
	}
	if pkg == nil {
		return nil
	}
	authorization, trust := project.ResolveTrust(plan.manifest, "", plan.projectTarget, plan.variant,
		[]project.TrustPackage{{ID: pkg.ID, Version: pkg.Version.String(), Fingerprint: pkg.Fingerprint(), Origin: origin}})
	for _, problem := range trust {
		add(problem.ID, problem.Message)
	}
	switch {
	case compiler:
		report.Trust = "compiler"
	case authorization.Authorizes(pkg.ID):
		report.Trust = "authorized"
	default:
		report.Trust = "not authorized"
	}
	return nil
}

// write presents the report for people. The generated file is the only text on
// stdout, so it can be redirected; what is missing from it goes to stderr.
// Rules: rules/tooling/cli.md — § 11(1)-(3).
func (report contractsReport) write(stdout, stderr io.Writer) {
	if report.Operation == "generate" {
		fmt.Fprint(stdout, report.Content)
		if len(report.Records) == 0 {
			fmt.Fprintln(stderr, "no extern function in the plan states a stack bound or @noReentry, so the package has no records")
		}
		if len(report.Missing) != 0 {
			fmt.Fprintf(stderr, "draft: fill in %s before the file can be used\n", strings.Join(report.Missing, " and "))
		}
		return
	}
	for _, diagnostic := range report.Diagnostics {
		fmt.Fprintf(stderr, "%s: %s\n", diagnostic.ID, diagnostic.Message)
	}
	if report.Package != nil {
		fmt.Fprintf(stdout, "%s %s (%s) for %s: %s, trust: %s\n", report.Package.ID, report.Package.Version, report.File, report.Target, report.Status, report.Trust)
	}
	for index, record := range report.Records {
		name := record.Declaration
		if name == "" {
			name = record.ID
		}
		fmt.Fprintf(stdout, "  contracts[%d] %s in %s: %s\n", index, name, record.Library, record.Status)
	}
}
