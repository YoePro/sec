package testsupport

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SourceMatrixCase is one program of a source matrix directory. Want is a part
// of the only error the program has; it is empty for a valid program.
// Rules: rules/compiler/compiler_testing.md — §§ 33, 64.
type SourceMatrixCase struct {
	Name, Path, Source, Want string
}

// LoadSourceMatrix reads every program of one matrix directory in name order. A
// name ends in `_valid` or `_invalid`, and only an invalid program says what its
// error is, in a `// want:` line.
// Rules: rules/compiler/compiler_testing.md — §§ 33, 64.
func LoadSourceMatrix(directory string) ([]SourceMatrixCase, error) {
	paths, err := filepath.Glob(filepath.Join(directory, "*.sec"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("source matrix %s has no programs", directory)
	}
	cases := make([]SourceMatrixCase, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		entry := SourceMatrixCase{Name: strings.TrimSuffix(filepath.Base(path), ".sec"), Path: path, Source: string(data)}
		for line := range strings.Lines(entry.Source) {
			if want, ok := strings.CutPrefix(line, "// want: "); ok {
				entry.Want = strings.TrimSpace(want)
			}
		}
		invalid := strings.HasSuffix(entry.Name, "_invalid")
		if !invalid && !strings.HasSuffix(entry.Name, "_valid") || invalid != (entry.Want != "") {
			return nil, fmt.Errorf("%s: the name and the want line disagree", path)
		}
		cases = append(cases, entry)
	}
	return cases, nil
}
