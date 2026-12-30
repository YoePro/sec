package linking

import (
	"debug/elf"
	"fmt"
	"io"
	"sort"
	"strings"
)

// VerifyArtifact checks a linked image against its plan. The linker's success
// is not evidence for any of these facts. A stripped image has no names for
// private code; there the plan relies on its inputs holding the code and on
// having asked the linker to remove nothing.
// Rules: rules/compiler/linking.md — §§ 37–39, 44, 50–51, 54, 64.3.
func (plan LinkPlan) VerifyArtifact(path string) error {
	if plan.fingerprint == "" {
		return fmt.Errorf("artifact verification needs an issued link plan")
	}
	file, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	environment := plan.request.Environment
	if err := verifyELFTarget(file, environment, elf.ET_DYN); err != nil {
		return err
	}
	for _, check := range []func(*elf.File) error{plan.verifyLoading, plan.verifyEntry, plan.verifyLibraries, plan.verifyImports, plan.verifyDefinitions} {
		if err := check(file); err != nil {
			return err
		}
	}
	return nil
}

// verifyLoading checks that the image is a program and names its loader.
// Rules: rules/compiler/linking.md — §§ 16, 51.
func (plan LinkPlan) verifyLoading(file *elf.File) error {
	const positionIndependentProgram = 0x08000000 // DF_1_PIE
	flags, err := file.DynValue(elf.DT_FLAGS_1)
	if err != nil {
		return err
	}
	if len(flags) != 1 || flags[0]&positionIndependentProgram == 0 {
		return fmt.Errorf("it is a shared library, not an executable")
	}
	for _, segment := range file.Progs {
		if segment.Type != elf.PT_INTERP {
			continue
		}
		data, err := io.ReadAll(segment.Open())
		if err != nil {
			return err
		}
		if loader := strings.TrimRight(string(data), "\x00"); loader != plan.request.Environment.DynamicLoader {
			return fmt.Errorf("its dynamic loader is %q, expected %q", loader, plan.request.Environment.DynamicLoader)
		}
		return nil
	}
	return fmt.Errorf("it names no dynamic loader")
}

// verifyEntry checks that the image starts inside its own code and, when names
// remain, at the target's physical entry.
// Rules: rules/compiler/linking.md — §§ 37, 51.
func (plan LinkPlan) verifyEntry(file *elf.File) error {
	executable := false
	for _, segment := range file.Progs {
		executable = executable || segment.Type == elf.PT_LOAD && segment.Flags&elf.PF_X != 0 && file.Entry >= segment.Vaddr && file.Entry < segment.Vaddr+segment.Filesz
	}
	if !executable {
		return fmt.Errorf("its entry address 0x%x is not in executable code", file.Entry)
	}
	if plan.request.Strip {
		return nil
	}
	symbols, err := file.Symbols()
	if err != nil {
		return err
	}
	for _, symbol := range symbols {
		if symbol.Name == plan.request.Environment.Entry.Physical && symbol.Section != elf.SHN_UNDEF {
			if symbol.Value == file.Entry {
				return nil
			}
			return fmt.Errorf("it does not start at %s", symbol.Name)
		}
	}
	return fmt.Errorf("it does not hold the physical entry %s", plan.request.Environment.Entry.Physical)
}

// verifyLibraries compares the libraries the image loads with the resolved
// dependencies. No library search path may come along.
// Rules: rules/compiler/linking.md — §§ 6, 51, 54.
func (plan LinkPlan) verifyLibraries(file *elf.File) error {
	needed, err := file.DynString(elf.DT_NEEDED)
	if err != nil {
		return err
	}
	var expected []string
	for _, dependency := range plan.Dependencies {
		expected = append(expected, dependency.Realization.LoaderIdentity)
	}
	sort.Strings(needed)
	sort.Strings(expected)
	if strings.Join(needed, "\n") != strings.Join(expected, "\n") {
		return fmt.Errorf("it loads %q, but the plan resolved %q", needed, expected)
	}
	for _, tag := range []elf.DynTag{elf.DT_RPATH, elf.DT_RUNPATH} {
		if paths, err := file.DynString(tag); err != nil || len(paths) != 0 {
			return fmt.Errorf("it carries a library search path %q the plan does not have", paths)
		}
	}
	return nil
}

// verifyImports permits only the resolved imports and the optional symbols the
// startup objects ask for.
// Rules: rules/compiler/linking.md — §§ 20–21, 51.
func (plan LinkPlan) verifyImports(file *elf.File) error {
	symbols, err := file.DynamicSymbols()
	if err != nil {
		return err
	}
	planned := map[string]bool{}
	for _, name := range plan.Imports {
		planned[name] = true
	}
	for _, symbol := range symbols {
		if symbol.Section != elf.SHN_UNDEF || symbol.Name == "" || planned[symbol.Name] {
			continue
		}
		if elf.ST_BIND(symbol.Info) == elf.STB_WEAK && plan.optional[symbol.Name] {
			continue
		}
		return fmt.Errorf("it imports %q, which the plan did not resolve", symbol.Name)
	}
	return nil
}

// verifyDefinitions checks that every live definition of the Sec objects is
// still there, and that a stripped image really has no symbol table.
// Rules: rules/compiler/linking.md — §§ 38–39, 44–45, 51; rules/projects/projects.md — § 22(9).
func (plan LinkPlan) verifyDefinitions(file *elf.File) error {
	symbols, err := readELFSymbols(file)
	if err != nil {
		return err
	}
	if plan.request.Strip {
		if len(symbols.Defined)+len(symbols.Local) != 0 {
			return fmt.Errorf("it still has a symbol table although it should be stripped")
		}
		return nil
	}
	for _, required := range plan.Required {
		// The linker may make a global name of the program local.
		found := symbols.Local[required.Name]
		if _, defined := symbols.Defined[required.Name]; defined {
			found++
		}
		if found < required.Count {
			return fmt.Errorf("it lacks %s, required as %s", required.Name, required.Description)
		}
	}
	return nil
}
