package mlir

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// AssemblyProblem is one error of the target's assembler inside an inline
// assembly template.
type AssemblyProblem struct {
	// Template is the source template, and Offset a byte offset in it.
	Template string
	Offset   int
	Message  string
}

// AssemblyError says that the target's assembler rejected inline assembly.
// Rules: rules/platform/inline_assembly.md — §§ 123, 125, 127–128.
type AssemblyError struct {
	Problems []AssemblyProblem
	cause    error
}

func (e *AssemblyError) Error() string { return e.cause.Error() }

// Unwrap gives the tool's own message.
// Rules: rules/platform/inline_assembly.md — § 128.
func (e *AssemblyError) Unwrap() error { return e.cause }

var (
	inlineAsmCall  = regexp.MustCompile(`(?m)^.* asm sideeffect (?:alignstack )?"([^"]*)".*$`)
	inlineAsmError = regexp.MustCompile(`<inline asm>:(\d+):(\d+): error: (.*)\n(.*)\n(?:[^<\n].*\n|\n)*?note: !srcloc = (\d+)`)
	llvmEscape     = regexp.MustCompile(`\\([0-9A-Fa-f]{2})`)
)

// firstMarker numbers metadata that no module of the compiler reaches.
const firstMarker = 900000000

// locateAssembly finds the templates that an llc failure is about. llc names
// neither the operation nor its source, so a copy of the module with a number
// on every operation goes through the same command once more.
// Rules: rules/platform/inline_assembly.md — §§ 125, 127.
func (t Toolchain) locateAssembly(failure error, llc, llvmPath string, processor ...string) error {
	if failure == nil || !strings.Contains(failure.Error(), "<inline asm>") {
		return failure
	}
	module, err := os.ReadFile(llvmPath)
	if err != nil {
		return failure
	}
	var templates []string
	var markers strings.Builder
	marked := inlineAsmCall.ReplaceAllStringFunc(string(module), func(line string) string {
		number := len(templates)
		templates = append(templates, inlineAsmCall.FindStringSubmatch(line)[1])
		fmt.Fprintf(&markers, "!%d = !{i64 %d}\n", firstMarker+number, number)
		return fmt.Sprintf("%s, !srcloc !%d", line, firstMarker+number)
	})
	path := filepath.Join(filepath.Dir(llvmPath), "."+filepath.Base(llvmPath)+".asm")
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*")
	if err != nil {
		return failure
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(marked + "\n" + markers.String())
	if closed := file.Close(); err != nil || closed != nil {
		return failure
	}
	second := t.run(llc, append([]string{"-filetype=null", "-O0", "-x=ir", file.Name(), "-o", os.DevNull}, processor...)...)
	if second == nil {
		return failure
	}
	located := &AssemblyError{cause: failure}
	seen := map[AssemblyProblem]bool{}
	for _, match := range inlineAsmError.FindAllStringSubmatch(second.Error(), -1) {
		line, _ := strconv.Atoi(match[1])
		column, _ := strconv.Atoi(match[2])
		number, _ := strconv.Atoi(match[5])
		if number >= len(templates) {
			continue
		}
		template := llvmEscape.ReplaceAllStringFunc(templates[number], func(escape string) string {
			value, _ := strconv.ParseUint(escape[1:], 16, 8)
			return string([]byte{byte(value)})
		})
		template = strings.NewReplacer("${:uid}", "", "$$", "$").Replace(template)
		problem := AssemblyProblem{Template: template, Offset: templateOffset(template, match[4], line, column), Message: match[3]}
		if !seen[problem] {
			seen[problem] = true
			located.Problems = append(located.Problems, problem)
		}
	}
	if len(located.Problems) == 0 {
		return failure
	}
	return located
}

var localLabel = regexp.MustCompile(`^\.L[A-Za-z0-9_.$]*`)

// templateOffset finds a place of the assembler's text in the template. The
// assembler sees a tab before the first line and a number after .L labels.
// Rules: rules/platform/inline_assembly.md — § 127.
func templateOffset(template, shown string, line, column int) int {
	start := 0
	for ; line > 1; line-- {
		end := strings.IndexByte(template[start:], '\n')
		if end < 0 {
			break
		}
		start += end + 1
	}
	text, _, _ := strings.Cut(template[start:], "\n")
	at, place := 0, 0
	if strings.HasPrefix(shown, "\t") && !strings.HasPrefix(text, "\t") {
		at = 1
	}
	for at < column-1 && place < len(text) {
		label := localLabel.FindString(text[place:])
		if label == "" || place > 0 && strings.ContainsAny(text[place-1:place], "_.$") {
			at, place = at+1, place+1
			continue
		}
		at, place = at+len(label), place+len(label)
		for at < len(shown) && shown[at] >= '0' && shown[at] <= '9' {
			at++
		}
	}
	return start + place
}
