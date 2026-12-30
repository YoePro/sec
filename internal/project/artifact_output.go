package project

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"sec/internal/diagnostics"
)

// Artifact names one product of a Target for a Variant and a build profile.
// Output is the Target's fixed output path, or empty.
// Rules: rules/projects/projects.md — §§ 3.7, 26(1), 26(4), 26(7).
type Artifact struct {
	Target, Variant, Profile string
	OS                       string
	Name                     string
	Output                   string
}

// Path is the artifact's slash-separated path relative to the Project root,
// with the file-name extension of its platform.
// Rules: rules/projects/projects.md — §§ 26(1), 26(3), 26(7), 26(9).
func (artifact Artifact) Path() string {
	result := path.Join("bin", artifact.Target, artifact.Variant, artifact.Profile, artifact.Name)
	if artifact.Output != "" {
		result = path.Clean(artifact.Output)
	}
	if artifact.OS == "windows" && !strings.HasSuffix(strings.ToLower(result), ".exe") {
		result += ".exe"
	}
	return result
}

// outputPathProblem explains why a written output path is no artifact path
// inside the Project, or returns "".
// Rules: rules/projects/projects.md — §§ 26(7)–(8), 15.4.
func outputPathProblem(value any) string {
	text, ok := value.(string)
	switch {
	case !ok || strings.TrimSpace(text) == "":
		return "must be a non-empty path relative to the Project root"
	case strings.Contains(text, `\`):
		return "must separate directories with /"
	case strings.HasPrefix(text, "/") || len(text) >= 2 && text[1] == ':':
		return "must be relative to the Project root"
	case strings.ContainsRune(text, 0):
		return "must not contain a NUL character"
	}
	parts := strings.Split(text, "/")
	if slices.Contains(parts, "..") {
		return "must not contain .."
	}
	if last := parts[len(parts)-1]; last == "" || last == "." {
		return "must name a file, not a directory"
	}
	if cleaned := path.Clean(text); strings.EqualFold(strings.Split(cleaned, "/")[0], ".sec") || strings.EqualFold(path.Ext(cleaned), ".sec") {
		return "must not name Project configuration or Sec source"
	}
	return ""
}

// manifestArtifacts lists the products of every declared Target, Variant and
// profile, including extraProfile. A Target without a usable output, name or
// Variant list is left to its own diagnostics.
// Rules: rules/projects/projects.md — §§ 17(8)–(9), 22, 26(1), 26(4).
func manifestArtifacts(doc *ManifestDocument, extraProfile string) []Artifact {
	variants, _ := doc.Values["variant"].(map[string]any)
	targets, _ := doc.Values["target"].(map[string]any)
	declared, _ := doc.Values["profile"].(map[string]any)
	profiles := sortedKeys(declared)
	build, _ := doc.Values["build"].(map[string]any)
	selected, _ := build["profile"].(string)
	for _, name := range []string{selected, extraProfile} {
		if name != "" && !slices.Contains(profiles, name) {
			profiles = append(profiles, name)
		}
	}
	if len(profiles) == 0 {
		profiles = []string{""}
	}
	var artifacts []Artifact
	for _, target := range sortedKeys(targets) {
		table, _ := targets[target].(map[string]any)
		output, found := table["output"]
		if found && outputPathProblem(output) != "" {
			continue
		}
		fixed, _ := output.(string)
		name, named := table["artifact"].(string)
		if !named || name == "" {
			name = target
		}
		names, _ := table["variants"].([]any)
		for _, entry := range names {
			variant, _ := entry.(string)
			platform, ok := variants[variant].(map[string]any)
			if !ok {
				continue
			}
			system, _ := platform["os"].(string)
			for _, profile := range profiles {
				artifacts = append(artifacts, Artifact{Target: target, Variant: variant, Profile: profile, OS: system, Name: name, Output: fixed})
			}
		}
	}
	return artifacts
}

// ValidateOutputPaths checks every [target.<name>].output: a relative path
// inside the Project, at which no other artifact of the Project belongs.
// Paths that differ only in letter case count as one, because they are one
// file on some build machines. extraProfile is a --profile the manifest does
// not declare.
// Rules: rules/projects/projects.md — §§ 17(13), 26(7)–(10), 48(1)–(2).
func ValidateOutputPaths(text, extraProfile string) []ConfigurationDiagnostic {
	doc, err := ParseManifestDocument(text)
	if err != nil {
		return nil
	}
	var problems []ConfigurationDiagnostic
	report := func(id, target, format string, args ...any) {
		scope := []string{"target", target}
		line := manifestKeyLine(text, append(slices.Clone(scope), "output"))
		if line == 0 {
			line = manifestKeyLine(text, scope)
		}
		problems = append(problems, ConfigurationDiagnostic{ID: id, Scope: joinScope(scope), Line: line, Message: fmt.Sprintf(format, args...)})
	}
	targets, _ := doc.Values["target"].(map[string]any)
	for _, name := range sortedKeys(targets) {
		table, _ := targets[name].(map[string]any)
		if value, found := table["output"]; found {
			if problem := outputPathProblem(value); problem != "" {
				report(diagnostics.ConfigurationOutputPathInvalid, name, "target.%s.output %s %s", name, quoteValue(value), problem)
			}
		}
	}
	artifacts := manifestArtifacts(doc, extraProfile)
	reported := map[string]bool{}
	for index, artifact := range artifacts {
		if artifact.Output == "" || reported[artifact.Target] {
			continue
		}
		own := strings.ToLower(artifact.Path())
		for position, other := range artifacts {
			if position == index || other.Output != "" && position < index && other.Target != artifact.Target {
				continue
			}
			found := strings.ToLower(other.Path())
			if found != own && !strings.HasPrefix(found, own+"/") && !strings.HasPrefix(own, found+"/") {
				continue
			}
			reported[artifact.Target] = true
			switch {
			case found != own:
				report(diagnostics.ConfigurationOutputPathCollision, artifact.Target, "target.%s.output %q and %s of %s cannot both exist: one path is a directory of the other", artifact.Target, artifact.Output, other.Path(), other.describe())
			case other.Target == artifact.Target:
				report(diagnostics.ConfigurationOutputPathCollision, artifact.Target, "target.%s.output %q would hold both %s and %s; remove output to use bin/<target>/<variant>/<profile>/<artifact>", artifact.Target, artifact.Output, artifact.describe(), other.describe())
			default:
				report(diagnostics.ConfigurationOutputPathCollision, artifact.Target, "target.%s.output %q is also the output of %s", artifact.Target, artifact.Output, other.describe())
			}
			break
		}
	}
	return problems
}

// describe names the plan an artifact belongs to.
// Rules: rules/projects/projects.md — § 26(10).
func (artifact Artifact) describe() string {
	text := "Target " + artifact.Target + ", Variant " + artifact.Variant
	if artifact.Profile != "" {
		text += ", profile " + artifact.Profile
	}
	return text
}

// CheckOutputDestination verifies, before anything is created, that the
// artifact at relative can be written inside root: every existing path
// component is inspected, a symbolic link must lead to a place inside the
// Project, and the destination itself must be a regular file or absent.
// Rules: rules/projects/projects.md — § 26(8), (10).
func CheckOutputDestination(root, relative string) error {
	project, err := os.OpenRoot(root)
	if err != nil {
		return fmt.Errorf("output %s: %w", relative, err)
	}
	defer project.Close()
	parts := strings.Split(filepath.ToSlash(relative), "/")
	for index := range parts {
		prefix := filepath.FromSlash(strings.Join(parts[:index+1], "/"))
		info, err := project.Stat(prefix)
		if os.IsNotExist(err) {
			// A link whose target is missing is not an absent path.
			if _, linkErr := project.Lstat(prefix); linkErr == nil {
				return fmt.Errorf("output %s: %s is a symbolic link to a missing file", relative, filepath.ToSlash(prefix))
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("output %s cannot be verified to stay inside the Project: %w", relative, err)
		}
		last := index == len(parts)-1
		if last && !info.Mode().IsRegular() {
			return fmt.Errorf("output %s exists and is not a regular file", relative)
		}
		if !last && !info.IsDir() {
			return fmt.Errorf("output %s: %s is not a directory", relative, filepath.ToSlash(prefix))
		}
	}
	return nil
}

// PublishArtifact copies the finished file staged to the artifact path
// relative inside root. Every step goes through the opened Project root, so a
// path component replaced by a link meanwhile cannot lead the write outside,
// and an existing artifact is replaced only by a complete one.
// Rules: rules/projects/projects.md — § 26(8), (10).
func PublishArtifact(root, relative, staged string) (err error) {
	if err := CheckOutputDestination(root, relative); err != nil {
		return err
	}
	project, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer project.Close()
	destination := filepath.FromSlash(relative)
	if err := project.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	source, err := os.Open(staged)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	partial := fmt.Sprintf("%s.sec-partial-%d", destination, os.Getpid())
	file, err := project.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()|fs.FileMode(0o600))
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = project.Remove(partial)
		}
	}()
	_, err = io.Copy(file, source)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return project.Rename(partial, destination)
}
