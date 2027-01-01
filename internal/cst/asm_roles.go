package cst

import "sec/internal/lexer"

// markAsmSections gives the sections of a structured asm their layout roles:
// the label and its colon, commas between entries on one line, and the first
// token of each line that holds entries. The template is an ordinary string.
// Rules: rules/tooling/formatter.md — § 34; rules/platform/inline_assembly.md — § 158.
func (d *Document) markAsmSections(asm int) {
	open := -1
	for index, group := range d.Groups {
		if group.Open > asm && d.Elements[group.Open].Token.Type == lexer.LBRACE && (open < 0 || group.Open < d.Groups[open].Open) {
			open = index
		}
	}
	if open < 0 || d.Groups[open].Close < 0 {
		return
	}
	group := d.Groups[open]
	mark := func(index int, role Role) {
		d.Elements[index].Roles = appendUniqueRole(d.Elements[index].Roles, role)
	}
	var tokens []int
	for index := asm + 1; index < group.Close; index++ {
		if d.Elements[index].Kind == Token && d.Elements[index].Token.Type != lexer.COMMENT {
			tokens = append(tokens, index)
		}
	}
	if len(tokens) == 0 || tokens[0] != group.Open {
		return // asm "text" and a brace of something later
	}
	mark(group.Open, SpacedBefore)
	depth, section := 0, false
	for at := 1; at < len(tokens); at++ {
		index := tokens[at]
		token := d.Elements[index].Token
		label := depth == 0 && at+1 < len(tokens) && d.Elements[tokens[at+1]].Token.Type == lexer.COLON
		switch {
		case label:
			section = true
			mark(tokens[at+1], DeclarationColon)
		case depth == 0 && token.Lexeme == "noreturn" && section && d.Elements[tokens[at-1]].Token.Type != lexer.COLON:
			section = false
		case section && token.Line != d.Elements[tokens[at-1]].Token.Line && token.Type != lexer.COLON:
			mark(index, AsmSectionEntry)
		}
		switch token.Type {
		case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
			depth++
		case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
			depth--
		case lexer.COMMA:
			if depth == 0 && at+1 < len(tokens) && d.Elements[tokens[at+1]].Token.Line == token.Line {
				mark(index, SingleLineComma)
			}
		}
	}
}
