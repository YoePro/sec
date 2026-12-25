package sourceimports

import (
	"path/filepath"
	"strings"

	"sec/internal/lexer"
)

// ModuleConflict is one selected source file whose module header does not fit
// the imported module. Missing means that the file has no module declaration;
// Actual then holds the file only. Directory means that Expected is the name
// of the source directory rather than the name another file declares.
type ModuleConflict struct {
	Expected  string
	Actual    lexer.Token
	Missing   bool
	Directory bool
}

// ModuleConflicts checks the directory module header before body qualification.
// This detects inconsistent namespaces even when a source body is incomplete.
// directory is the name the source directory requires, or empty when the
// first file sets the name. Selected paths and overlay reading are supplied
// by the owning frontend; a source that the plan leaves out reads as nil.
// The first result is the ModuleName that the first file declares.
// Rules: rules/projects/modules.md — §§3,4,9,21.
func ModuleConflicts(paths []string, directory string, read func(string) ([]byte, error)) (string, []ModuleConflict) {
	expected, declared := directory, ""
	var result []ModuleConflict
	for _, path := range paths {
		data, err := read(path)
		if err != nil || data == nil {
			continue
		} // The source reader owns I/O diagnostics.
		found := false
		l := lexer.NewWithFile(string(data), path)
		for token := l.NextToken(); token.Type != lexer.EOF; token = l.NextToken() {
			if token.Type != lexer.MODULE {
				continue
			}
			found = true
			name := l.NextToken()
			if name.Type != lexer.IDENT {
				break
			}
			if declared == "" {
				declared = name.Lexeme
			}
			if expected == "" {
				expected = name.Lexeme
			}
			if name.Lexeme != expected {
				result = append(result, ModuleConflict{Expected: expected, Actual: name, Directory: directory != ""})
			}
			break
		}
		if !found {
			result = append(result, ModuleConflict{Expected: expected, Actual: lexer.Token{File: path, Line: 1, Column: 1}, Missing: true})
		}
	}
	return declared, result
}

// DirectoryModuleName is the ModuleName that a directory module imported
// through path must declare, or empty when the import names a single source
// file or an entry module below cmd, whose name is `main`.
// Rules: rules/projects/modules.md — §§3,9; rules/projects/projects.md — §15.2(4).
func DirectoryModuleName(path string, sourcePaths []string) string {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	last := segments[len(segments)-1]
	if len(sourcePaths) == 0 || segments[0] == "cmd" || filepath.Base(filepath.Dir(sourcePaths[0])) != last ||
		len(sourcePaths) == 1 && filepath.Base(sourcePaths[0]) == last+".sec" && len(segments) > 1 && filepath.Base(filepath.Dir(sourcePaths[0])) == segments[len(segments)-2] {
		return ""
	}
	return last
}
