// Package mlirbody finds SSA values in the text of an MLIR function body
// without parsing MLIR. Editor tooling uses it to follow a source parameter into
// the body; it decides nothing about whether the body is valid.
//
// Rules: rules/tooling/lsp.md — § 37
package mlirbody

import "strings"

// Role says what one written value does, as far as its surroundings show.
type Role uint8

const (
	// Use reads a value that is already defined.
	Use Role = iota
	// Binding defines the value: a result, a block argument or an argument of
	// a nested function.
	Binding
	// Unclear is a value in a custom form that may define it.
	Unclear
)

// Value is one `%name` in the text. Start and End are byte offsets of the name
// without its `%`; a result number such as `#1` is not part of it.
type Value struct {
	Name       string
	Start, End int
	Role       Role
}

// token is one lexical unit that matters here. Punctuation is its own kind.
type token struct {
	kind       byte // '%' value, 'w' word, '@' symbol, '^' block, '"' string, else the character
	text       string
	start, end int
	closer     int // for '(': the index of its ')'
}

// Values lists the values of the text in source order. Strings and comments hold
// none.
//
// Rules: rules/tooling/lsp.md — § 37
func Values(text string) []Value {
	tokens := scan(text)
	var parents []int
	enclosing := make([]int, len(tokens))
	for i, current := range tokens {
		enclosing[i] = -1
		if len(parents) > 0 {
			enclosing[i] = parents[len(parents)-1]
		}
		switch current.kind {
		case '(', '[', '{', '<':
			parents = append(parents, i)
		case ')', ']', '}', '>':
			if len(parents) > 0 {
				opener := parents[len(parents)-1]
				parents = parents[:len(parents)-1]
				tokens[opener].closer = i
			}
		}
	}
	var values []Value
	for i, current := range tokens {
		if current.kind != '%' {
			continue
		}
		role := Use
		switch {
		case assigned(tokens, i):
			role = Binding
		case kindAt(tokens, i-1) == '=':
			// The right side of an assignment, also inside `iter_args(...)`.
		case enclosing[i] >= 0 && tokens[enclosing[i]].kind == '(':
			role = listed(tokens, enclosing[i], i)
		}
		values = append(values, Value{Name: current.text, Start: current.start + 1, End: current.end, Role: role})
	}
	return values
}

// kindAt returns the kind of token i, or zero outside the text.
func kindAt(tokens []token, i int) byte {
	if i < 0 || i >= len(tokens) {
		return 0
	}
	return tokens[i].kind
}

// assigned reports a value to the left of `=`: `%a = `, `%a:2, %b = ` and the
// loop forms `%i = %from` and `iter_args(%x = %y)`.
func assigned(tokens []token, i int) bool {
	for {
		i++
		if kindAt(tokens, i) == ':' && kindAt(tokens, i+1) == 'w' && strings.Trim(tokens[i+1].text, "0123456789") == "" {
			i += 2
		}
		if kindAt(tokens, i) != ',' || kindAt(tokens, i+1) != '%' {
			return kindAt(tokens, i) == '=' && kindAt(tokens, i+1) != '='
		}
		i++
	}
}

// listed classifies a value inside the parentheses that open at index open.
func listed(tokens []token, open, i int) Role {
	closer := tokens[open].closer
	after := byte(0)
	if closer > 0 {
		after = kindAt(tokens, closer+1)
	}
	if after == '=' {
		return Binding
	}
	switch kindAt(tokens, open-1) {
	case '^':
		// A block header ends in `:`; a branch names its target the same way.
		if after == ':' {
			return Binding
		}
		return Use
	case '@':
		// The arguments of a nested function carry their types one by one.
		if kindAt(tokens, i+1) == ':' {
			return Binding
		}
		return Use
	case 'w':
		word := tokens[open-1].text
		switch word {
		case "ins", "outs", "to", "step":
			return Use
		}
		if strings.Contains(word, ".") {
			return Use
		}
		return Unclear
	}
	if after == 'w' {
		return Unclear
	}
	return Use
}

// scan splits the text into the tokens above.
func scan(text string) []token {
	var tokens []token
	for i := 0; i < len(text); {
		start := i
		switch character := text[i]; {
		case character == ' ' || character == '\t' || character == '\r' || character == '\n':
			i++
			continue
		case character == '/' && strings.HasPrefix(text[i:], "//"):
			for i < len(text) && text[i] != '\n' && text[i] != '\r' {
				i++
			}
			continue
		case character == '"':
			i = stringEnd(text, i)
			tokens = append(tokens, token{kind: '"', start: start, end: i})
		case character == '%' || character == '@' || character == '^':
			i++
			if character == '@' && i < len(text) && text[i] == '"' {
				i = stringEnd(text, i)
			} else {
				for i < len(text) && nameByte(text[i]) {
					i++
				}
			}
			tokens = append(tokens, token{kind: character, text: text[start+1 : i], start: start, end: i})
		case character == '-' && strings.HasPrefix(text[i:], "->"):
			i += 2
			tokens = append(tokens, token{kind: 'a', start: start, end: i})
		case nameByte(character) && character != '-':
			for i < len(text) && nameByte(text[i]) && !strings.HasPrefix(text[i:], "->") {
				i++
			}
			tokens = append(tokens, token{kind: 'w', text: text[start:i], start: start, end: i})
		default:
			i++
			tokens = append(tokens, token{kind: character, start: start, end: i})
		}
	}
	return tokens
}

// stringEnd returns the offset after the string literal that starts at i.
func stringEnd(text string, i int) int {
	for i++; i < len(text) && text[i] != '\n' && text[i] != '\r'; i++ {
		switch text[i] {
		case '"':
			return i + 1
		case '\\':
			i++
		}
	}
	return min(i, len(text))
}

// nameByte reports the characters of an MLIR name after its sigil.
func nameByte(character byte) bool {
	return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character >= '0' && character <= '9' ||
		character == '_' || character == '$' || character == '.' || character == '-'
}
