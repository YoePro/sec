package assembly

import "strings"

// Statement is one instruction, directive or assignment of a template.
type Statement struct {
	// Name is the lower-case mnemonic or directive without x86 prefixes.
	Name string
	// Operands is the text after the name without comments.
	Operands string
	// Offset and OperandOffset are byte offsets in the template.
	Offset, OperandOffset int
}

// Label is one label definition. Index is the statement that follows it.
type Label struct {
	Name          string
	Offset, Index int
}

// Template is a template split into its statements and labels.
type Template struct {
	Statements []Statement
	Labels     []Label
	// Unterminated is the offset of an open comment or string, or -1.
	Unterminated int
}

// Scan splits a template by the target's comment and separator rules. Offsets
// refer to the unchanged template.
// Rules: rules/platform/inline_assembly.md — §§ 10–11, 66, 127.
func (t Target) Scan(text string) Template {
	return t.scan(text, Contract{})
}

// scan also knows the declared aliases, which are no x86 pseudo prefixes.
func (t Target) scan(text string, contract Contract) Template {
	result := Template{Unterminated: -1}
	clean := []byte(text)
	start, quoted := 0, false
	blank := func(from, to int) {
		for ; from < to; from++ {
			clean[from] = ' '
		}
	}
	lineEnd := func(at int) int {
		if end := strings.IndexByte(text[at:], '\n'); end >= 0 {
			return at + end
		}
		return len(text)
	}
	for at := 0; at < len(text); at++ {
		if quoted {
			switch text[at] {
			case '\\':
				at++
			case '"':
				quoted = false
			}
			continue
		}
		rest := text[at:]
		switch {
		case text[at] == '"':
			quoted = true
			result.Unterminated = at
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				result.Unterminated = at
				return result
			}
			blank(at, at+end+4)
			at += end + 3
		case t.startsComment(rest, strings.TrimSpace(string(clean[start:at])) == ""):
			end := lineEnd(at)
			blank(at, end)
			at = end - 1
		case text[at] == '\n', text[at] == '\r', t.separator(rest):
			t.addStatement(&result, contract, string(clean[start:at]), start)
			if text[at] == '%' {
				at++
			}
			start = at + 1
		}
	}
	if quoted {
		return result
	}
	result.Unterminated = -1
	t.addStatement(&result, contract, string(clean[start:]), start)
	return result
}

// darwinARM is the one supported assembler with other separators.
func (t Target) darwinARM() bool { return t.OS == "macos" && t.family() == a64 }

func (t Target) separator(rest string) bool {
	if t.darwinARM() {
		return strings.HasPrefix(rest, "%%")
	}
	return rest[0] == ';'
}

func (t Target) startsComment(rest string, first bool) bool {
	switch {
	case strings.HasPrefix(rest, "//"):
		return true
	case rest[0] == '#':
		// Elsewhere # marks an ARM immediate.
		return first || t.family() == x86 || t.family() == riscv
	case rest[0] == '@':
		return t.family() == arm
	case rest[0] == ';':
		return t.darwinARM()
	}
	return false
}

var x86Prefixes = map[string]bool{
	"lock": true, "rep": true, "repe": true, "repz": true, "repne": true, "repnz": true, "notrack": true, "bnd": true,
	"data16": true, "addr32": true, "xacquire": true, "xrelease": true, "rex.w": true, "rex64": true,
	"cs": true, "ds": true, "es": true, "fs": true, "gs": true, "ss": true,
}

func (t Target) addStatement(result *Template, contract Contract, text string, offset int) {
	skip := func(count int) {
		text, offset = text[count:], offset+count
		trimmed := strings.TrimLeft(text, " \t\r\v\f")
		offset += len(text) - len(trimmed)
		text = trimmed
	}
	skip(0)
	// Any number of labels can precede a statement.
	for {
		end := 0
		for end < len(text) && symbolByte(text[end]) {
			end++
		}
		after := strings.TrimLeft(text[end:], " \t")
		if end == 0 || !strings.HasPrefix(after, ":") {
			break
		}
		result.Labels = append(result.Labels, Label{Name: text[:end], Offset: offset, Index: len(result.Statements)})
		skip(len(text) - len(after) + 1)
	}
	begin := offset
	for {
		if t.family() == x86 && strings.HasPrefix(text, "{") {
			if end := strings.IndexByte(text, '}'); end > 0 {
				if _, declared := contract.Aliases[text[1:end]]; !declared {
					skip(end + 1)
					continue
				}
			}
		}
		text = strings.TrimRight(text, " \t\r\v\f")
		if text == "" {
			return
		}
		// sym = value is an assignment like .set.
		if symbol, value, found := strings.Cut(text, "="); found && !strings.HasPrefix(value, "=") && plainSymbol(strings.TrimSpace(symbol)) {
			result.Statements = append(result.Statements, Statement{Name: ".set", Operands: strings.TrimSpace(symbol) + "," + value, Offset: begin, OperandOffset: offset})
			return
		}
		end := strings.IndexAny(text, " \t")
		if end < 0 {
			end = len(text)
		}
		name := strings.ToLower(text[:end])
		if t.family() == x86 && x86Prefixes[name] {
			skip(end)
			continue
		}
		statement := Statement{Name: name, Offset: begin}
		skip(end)
		statement.Operands, statement.OperandOffset = text, offset
		result.Statements = append(result.Statements, statement)
		return
	}
}

func symbolByte(c byte) bool {
	return c == '_' || c == '.' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func plainSymbol(text string) bool {
	for index := range len(text) {
		if !symbolByte(text[index]) {
			return false
		}
	}
	return text != "" && (text[0] < '0' || text[0] > '9')
}

// splitOperands separates operands at commas outside brackets.
func splitOperands(text string) []string {
	var operands []string
	depth, start, quoted := 0, 0, false
	for index := range len(text) {
		switch c := text[index]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			depth--
		case c == ',' && depth == 0:
			operands = append(operands, strings.TrimSpace(text[start:index]))
			start = index + 1
		}
	}
	if rest := strings.TrimSpace(text[start:]); rest != "" || len(operands) != 0 {
		operands = append(operands, rest)
	}
	return operands
}
