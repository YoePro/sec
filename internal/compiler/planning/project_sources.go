package planning

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/modules"
	platformtarget "sec/internal/platform/target"
	"sec/internal/project"
	"sec/internal/project/selection"
	"sec/internal/sema"
	"sec/internal/sourceimports"
)

// ProjectSourceRegistry produces the disk-backed project module catalog for
// explicit CLI scope selection. Module ownership comes from the same resolver
// as imports; short declarations and directory-name guesses are never selectors.
// Layout, target file selection and semantic plan configuration reuse their
// canonical producers. This is not a dependency graph or a lowering proof.
// Rules: rules/tooling/cli.md §§12.2-12.5; rules/projects/modules.md §§2,3,7-9;
// rules/compiler/compiler_pipeline.md §26.
func (request Request) ProjectSourceRegistry() (*selection.Registry, error) {
	if request.ManifestPath == "" {
		return nil, fmt.Errorf("project module/file selectors require a governing .sec/sec.toml")
	}
	snapshot, err := os.ReadFile(request.ManifestPath)
	if err != nil {
		return nil, err
	}
	if string(snapshot) != request.Manifest {
		return nil, fmt.Errorf("project manifest changed; rebuild the selected source registry")
	}
	scope, err := project.DiscoverSourceScope(request.Root())
	if err != nil {
		return nil, err
	}
	if scope.Manifest == "" || scope.Root != request.Root() {
		return nil, fmt.Errorf("module selection must use the governing project root")
	}
	definition, known := platformtarget.Find(request.Platform)
	if !known {
		return nil, fmt.Errorf("source selection requires a registered target, got %s", request.Platform)
	}
	plan, problems := request.ScalarPlan(definition)
	if len(problems) != 0 {
		return nil, fmt.Errorf("source selection plan: %s", problems[0].Message)
	}
	analyzer := sema.NewAnalyzerWithScalarPlan(plan)
	if problems := request.Configure(analyzer, &ast.Program{}); len(problems) != 0 {
		return nil, fmt.Errorf("source selection plan: %s", problems[0].Message)
	}
	planID := analyzer.PlanFingerprints().Plan
	graph, err := modules.NewModuleInstanceGraph(planID)
	if err != nil {
		return nil, err
	}
	resolver := project.NewSourceModuleResolver(project.CompilerSourceRootFor(scope.Root), scope.Root)
	byModule := map[modules.ModuleIdentity][]string{}
	err = filepath.WalkDir(scope.Root, func(path string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return walkError
		}
		if entry.IsDir() {
			if path != scope.Root {
				if strings.HasPrefix(entry.Name(), ".") || path == filepath.Join(scope.Root, "bin") {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(path, ".sec", "sec.toml")); err == nil {
					return filepath.SkipDir // a nested project is never this project's module
				} else if !os.IsNotExist(err) {
					return err
				}
			}
			return nil
		}
		// Aliases are resolved by exact-file selection against the real catalog;
		// they must not invent another module or cause external source reads.
		if entry.Type()&os.ModeSymlink != 0 || !scope.Contains(path) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		identity, resolved := resolver.ModuleIdentity(path)
		if !resolved || !strings.HasPrefix(identity.ImportRootIdentity, "project:") {
			return nil
		}
		byModule[identity] = append(byModule[identity], path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	identities := make([]modules.ModuleIdentity, 0, len(byModule))
	for identity := range byModule {
		identities = append(identities, identity)
	}
	sort.Slice(identities, func(i, j int) bool { return identities[i].String() < identities[j].String() })
	sources, _ := request.SourceSelection()
	entries := make([]selection.Module, 0, len(identities))
	for _, identity := range identities {
		files, _ := sourceimports.TargetSources(byModule[identity], request.Platform, os.ReadFile, sources.FileActive)
		if err := graph.AddModule(identity, files); err != nil {
			return nil, err
		}
		instance, _ := graph.Instance(identity)
		entries = append(entries, selection.Module{Instance: instance, Sources: files})
	}
	return selection.New(scope.Root, planID, entries)
}
