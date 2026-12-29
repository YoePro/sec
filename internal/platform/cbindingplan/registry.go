package cbindingplan

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/platform/cbindings"
	"sec/internal/project"
)

// DistributedDirectory holds the C binding packages that ship with the
// compiler, below the compiler's own source root next to sec/core. Each
// package is one directory, ID/VERSION, with its metadata in PackageFile and
// its modules below it. Nothing else on the host is searched.
const DistributedDirectory = "sec/platform/c-bindings"

// PackageFile is the metadata of one distributed package.
const PackageFile = "c-bindings.toml"

// located is one candidate with the directory its sources are read from.
type located struct {
	candidate cbindings.Candidate
	handle    *os.Root
	root      string
}

// Select chooses the binding environment of request among the given project
// package, which may be nil, and the packages the compiler ships, and binds
// the declarations of the selected modules into its fingerprint. Diagnostics
// explain a selection that failed; problems name selected sources that
// cannot be read.
// Rules: MD-021 correction §§ 8.2(1)-(4), 8.5, 8.6(1)-(2), 8.8(2)-(3), 8.9(2).
func Select(handle *os.Root, root string, request cbindings.Request, pkg *cbindings.Package, origin string) (*cbindings.Resolution, []ModuleFile, []cbindings.Diagnostic, []string) {
	packages, diagnostics := distributedPackages(compilerSourceRoot(), request.Selector)
	defer func() {
		for _, shipped := range packages {
			shipped.handle.Close()
		}
	}()
	if len(diagnostics) != 0 {
		return nil, nil, diagnostics, nil
	}
	// Of two equal packages the first stands, and that is the compiler's.
	sources := append([]located(nil), packages...)
	if pkg != nil {
		sources = append(sources, located{cbindings.Candidate{Package: pkg, Origin: origin}, handle, root})
	}
	candidates := make([]cbindings.Candidate, len(sources))
	for index := range sources {
		sources[index].candidate.Content = sharedIdentityContent(sources, index)
		candidates[index] = sources[index].candidate
	}
	resolution, diagnostics := cbindings.Resolve(request, candidates)
	if len(diagnostics) != 0 || resolution == nil {
		return nil, nil, diagnostics, nil
	}
	for _, source := range sources {
		chosen := source.candidate
		if chosen.Origin != resolution.Origin || chosen.Package.ID != resolution.PackageID || chosen.Package.Version != resolution.PackageVersion {
			continue
		}
		files, problems := moduleFilesInRoot(source.handle, source.root, chosen.Package, resolution)
		if len(problems) != 0 {
			return nil, nil, nil, problems
		}
		bindSources(resolution, files)
		return resolution, files, nil, nil
	}
	return nil, nil, nil, nil
}

// compilerSourceRoot finds the directory that holds the compiler's sec tree:
// the one the running compiler belongs to, or the working directory's when the
// executable stands alone, as under go test. The project is never a start, so
// a project directory named sec/platform cannot pose as the compiler's.
// Rules: rules/projects/projects.md — § 16; MD-021 correction § 8.2(1)-(3).
var compilerSourceRoot = func() string {
	var starts []string
	if executable, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(executable))
	}
	if working, err := os.Getwd(); err == nil {
		starts = append(starts, working)
	}
	return project.DiscoverCompilerSourceRoot(starts)
}

// distributedPackages reads the packages below the compiler's source root.
// The two directory names are the package's identity, so a file that states
// another one is malformed. A malformed package is an error only when the
// Variant asks for it.
// Rules: MD-021 correction § 8.2(1)-(2).
func distributedPackages(root string, selector *cbindings.Selector) ([]located, []cbindings.Diagnostic) {
	files, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(DistributedDirectory), "*", "*", PackageFile))
	sort.Strings(files)
	var packages []located
	var diagnostics []cbindings.Diagnostic
	for _, file := range files {
		directory := filepath.Dir(file)
		id, version := filepath.Base(filepath.Dir(directory)), filepath.Base(directory)
		handle, err := os.OpenRoot(directory)
		var data []byte
		if err == nil {
			data, err = handle.ReadFile(PackageFile)
		}
		problem := ""
		var pkg *cbindings.Package
		if err != nil {
			problem = err.Error()
		} else {
			parsed, found := cbindings.Parse(string(data))
			switch {
			case len(found) != 0:
				problem = found[0].Message
			case parsed.ID != id || parsed.Version != version:
				problem = fmt.Sprintf("it states the identity %s@%s", parsed.ID, parsed.Version)
			}
			pkg = parsed
		}
		if problem != "" {
			if handle != nil {
				handle.Close()
			}
			if selector != nil && selector.ID == id {
				diagnostics = append(diagnostics, cbindings.Diagnostic{ID: "c-bindings.malformed-package", Message: fmt.Sprintf("the binding package %s@%s of the compiler is invalid: %s", id, version, problem)})
			}
			continue
		}
		packages = append(packages, located{cbindings.Candidate{Package: pkg, Origin: "compiler"}, handle, directory})
	}
	return packages, diagnostics
}

// sharedIdentityContent hashes the sources of a package whose identity
// another candidate has too, and returns "" when the identity is its own.
// Rules: MD-021 correction § 8.2(3).
func sharedIdentityContent(sources []located, index int) string {
	own, shared := sources[index].candidate.Package, false
	for other := range sources {
		candidate := sources[other].candidate.Package
		shared = shared || other != index && candidate.ID == own.ID && candidate.Version == own.Version
	}
	if !shared {
		return ""
	}
	modules := map[string]bool{}
	for _, module := range own.CommonModules {
		modules[module] = true
	}
	for _, environment := range own.Environments {
		for _, module := range environment.Modules {
			modules[module] = true
		}
	}
	var facts []string
	for module := range modules {
		directory := filepath.ToSlash(filepath.Join(own.SourceRoot, module))
		entries, _ := fs.ReadDir(sources[index].handle.FS(), directory)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sec") || strings.HasSuffix(entry.Name(), "_test.sec") {
				continue
			}
			text, err := sources[index].handle.ReadFile(directory + "/" + entry.Name())
			if err != nil {
				facts = append(facts, module+" unreadable "+entry.Name())
				continue
			}
			facts = append(facts, module+" "+sourceMeaning(string(text)))
		}
	}
	sort.Strings(facts)
	sum := sha256.Sum256([]byte(strings.Join(facts, "\n")))
	return hex.EncodeToString(sum[:])
}
