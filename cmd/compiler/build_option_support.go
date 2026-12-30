package main

import (
	"fmt"
	"os"
	"path/filepath"

	"sec/internal/diagnostics"
	"sec/internal/project"
)

// cliBuildProfile is the --profile of the running build; empty selects the
// project's [build].profile.
var cliBuildProfile string

// resolveCLIBuildOptions resolves the compiler options of the selected plan
// and rejects every value the selected target or toolchain cannot provide.
// An unsupported request is never replaced by a weaker one.
// Rules: rules/projects/projects.md — §§ 22(6)–(13), 25(2), 25(5a).
func resolveCLIBuildOptions(sourceFiles []string, target CompilerTarget) (project.BuildOptions, []error) {
	request := cliPlanRequest(sourceFiles, target)
	options, problems := project.ResolveBuildOptions(request.Manifest, request.Target, request.SelectedVariant(), request.BuildProfile)
	if len(problems) == 0 {
		problems = unsupportedBuildOptions(options, target)
	}
	errs := make([]error, len(problems))
	for index, problem := range problems {
		errs[index] = problem
	}
	return options, errs
}

// unsupportedBuildOptions compares the options with what the native track can
// do today: it adds no optimization goal, emits no debug payload and links
// without LTO. A placement without a payload selects nothing.
// Rules: rules/projects/projects.md — §§ 22(8)–(10); rules/compiler/linking.md — §§ 47–48;
// rules/compiler/debug_information.md.
func unsupportedBuildOptions(options project.BuildOptions, target CompilerTarget) []project.ConfigurationDiagnostic {
	var problems []project.ConfigurationDiagnostic
	reject := func(key project.BuildOptionKey, value, reason, alternative string) {
		scope := options.Source[key]
		problems = append(problems, project.ConfigurationDiagnostic{ID: diagnostics.ConfigurationBuildOptionUnsupported, Scope: scope,
			Message: fmt.Sprintf("[%s].%s = %s is not supported for %s: %s; use %s", scope, key, value, target.String(), reason, alternative)})
	}
	if options.Optimization != "none" {
		reject(project.OptionOptimization, fmt.Sprintf("%q", options.Optimization), "the compiler has no optimization pipeline yet", `"none"`)
	}
	if options.Debug != "none" {
		reject(project.OptionDebug, fmt.Sprintf("%q", options.Debug), "the compiler emits no debug information yet", `"none"`)
	}
	if options.LTO != "none" {
		reject(project.OptionLTO, fmt.Sprintf("%q", options.LTO), "link-time optimization is not available yet", `"none"`)
	}
	if options.Strip && !canStrip(target) {
		reject(project.OptionStrip, "true", "stripping is implemented for ELF targets only", "false")
	}
	return problems
}

// canStrip reports the targets whose link plan can leave symbols and debug
// sections out of the image. The dynamic symbol table and unwind data stay.
// Rules: rules/projects/projects.md — § 22(9); rules/compiler/linking.md — § 48.
func canStrip(target CompilerTarget) bool {
	switch target.OS {
	case "linux", "freebsd", "netbsd":
		return true
	}
	return false
}

// checkBuildDestinations verifies the artifact path of every job, and the
// intermediate files kept next to it, before the build writes anything.
// Rules: rules/projects/projects.md — § 26(8), (10).
func checkBuildDestinations(jobs []buildVariant) error {
	for _, job := range jobs {
		if job.options.ProjectRoot == "" {
			continue
		}
		for _, file := range []string{job.options.OutputFile, job.options.LLVMOutputFile, job.options.MLIROutputFile, job.options.LinkPlanFile} {
			if file == "" {
				continue
			}
			relative, err := filepath.Rel(job.options.ProjectRoot, file)
			if err == nil {
				err = project.CheckOutputDestination(job.options.ProjectRoot, relative)
			}
			if err != nil {
				return fmt.Errorf("Variant %s: %w", job.name, err)
			}
		}
	}
	return nil
}

// stagedArtifact is where the linker writes the artifact. A Target's artifact
// is linked in a private directory under its own relative path and published
// through the Project root; an explicit -o path is written directly.
// Rules: rules/projects/projects.md — § 26(8).
func stagedArtifact(options buildCommandOptions) (path string, publish func() error, remove func(), err error) {
	if options.ProjectRoot == "" {
		return options.OutputFile, func() error { return nil }, func() {}, nil
	}
	relative, err := filepath.Rel(options.ProjectRoot, options.OutputFile)
	if err != nil {
		return "", nil, nil, err
	}
	directory, err := os.MkdirTemp("", "sec-artifact-*")
	if err != nil {
		return "", nil, nil, err
	}
	remove = func() { _ = os.RemoveAll(directory) }
	path = filepath.Join(directory, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		remove()
		return "", nil, nil, err
	}
	publish = func() error { return project.PublishArtifact(options.ProjectRoot, relative, path) }
	return path, publish, remove, nil
}
