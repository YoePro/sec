package formatter

import (
	"sort"
	"strings"

	"sec/internal/ast"
	"sec/internal/cst"
	"sec/internal/lexer"
)

// importEntry is one parser-confirmed import together with the comments that
// the parser attached to it, so reordering moves them with the import.
type importEntry struct {
	alias    string
	path     string
	leading  []string
	trailing string
	order    int
}

// importDeclaration is one top-level single import or import group and the
// complete physical line range it owns, including attached leading comments.
type importDeclaration struct {
	firstLine int
	lastLine  int
	entries   []*importEntry
}

// formatImportRegion gathers every top-level import into one canonical import
// region after the module declaration: one import stays in single-import
// form, two or more form one import group, and imports are sorted
// alphabetically by logical import path (never by alias, never by a guessed
// standard-library, project or platform origin), with parser-attached
// leading and trailing comments moving with their import. Explicit
// blank-line-separated groups of one import group, with or without heading
// comments, are kept and sorted internally (headedImportGroup). No import is
// ever removed. Any source the pass cannot attribute exactly, such as a parse
// error, a detached comment inside a group, or several imports on one line,
// is left unchanged.
//
// Rules:
//   - rules/tooling/formatter.md — § 13 "Imports", § 14(1)–(5) "Top-level file layout"
//   - rules/foundations/grammar.md — "Import declarations"
//   - rules/corrections/applied/md027-md033-md036-md054-contextual-literals-formatter-configuration-correction-20261012.md — § 3
func formatImportRegion(text string, compact bool) string {
	if !strings.Contains(text, "import") {
		return text
	}
	return runFormatPass(text, func(text string, parsed cst.ParsedDocument) []formatterReplacement {
		return importRegionEdits(text, parsed, compact)
	})
}

// importRegionEdits computes the import-region rewrite of one snapshot as
// line removals and one region insertion.
// Rules: rules/tooling/formatter.md — § 13, § 14(1)–(5).
func importRegionEdits(text string, parsed cst.ParsedDocument, compact bool) []formatterReplacement {
	if parsed.Parse.HasErrors || parsed.Program == nil {
		return nil
	}
	document := parsed.Document
	comments := importRegionComments(document)
	// The physical line view comes from the CST line layout of this snapshot.
	layoutRows := document.LineLayout()
	lines := make([]string, len(layoutRows))
	for i, row := range layoutRows {
		lines[i] = text[row.Span.Start:row.Span.End]
	}
	tokens := importRegionTokens(document)
	tokensByLine := map[int][]lexer.Token{}
	for _, token := range tokens {
		tokensByLine[token.Line] = append(tokensByLine[token.Line], token)
	}

	moduleLine := 0
	firstDeclarationLine := 0
	declarations := []*importDeclaration{}
	byImportToken := map[int]*importDeclaration{}
	entryByAnchor := map[int]*importEntry{}
	entryByLine := map[int]*importEntry{}
	ownedAnchors := map[int]bool{}
	order := 0
	statements, ok := importRegionStatements(document)
	if !ok {
		return nil
	}
	for _, statement := range statements {
		switch {
		case statement.module:
			if moduleLine != 0 || len(declarations) > 0 {
				return nil
			}
			moduleLine = statement.Token.Line
		default:
			// An import selected by @target/@when keeps its own declaration
			// and position: merging or reordering would move the attribute
			// onto another statement (attributes.md § 16).
			if moduleLine == 0 || statement.selected {
				return nil
			}
			declaration, grouped := byImportToken[statement.Token.ByteStart]
			if !grouped {
				declaration = &importDeclaration{firstLine: statement.Token.Line}
				byImportToken[statement.Token.ByteStart] = declaration
				declarations = append(declarations, declaration)
				ownedAnchors[statement.Token.ByteStart] = true
			}
			first := statement.PathToken
			if statement.Alias != "" {
				if statement.AliasToken.Line != statement.PathToken.Line {
					return nil
				}
				first = statement.AliasToken
			}
			entry := &importEntry{alias: statement.Alias, path: statement.Path, order: order}
			order++
			declaration.entries = append(declaration.entries, entry)
			entryByAnchor[first.ByteStart] = entry
			ownedAnchors[first.ByteStart] = true
			ownedAnchors[statement.PathToken.ByteStart] = true
			entryByAnchor[-1-statement.PathToken.ByteStart] = entry
			entryByLine[statement.PathToken.Line] = entry
		}
	}
	if len(declarations) == 0 {
		return nil
	}

	// Establish each declaration's exact line span and require that its lines
	// hold nothing but its own tokens.
	for _, declaration := range declarations {
		importToken, ok := tokenStartingAt(tokensByLine, declaration.firstLine, "import")
		if !ok {
			return nil
		}
		lineTokens := tokensByLine[declaration.firstLine]
		if len(lineTokens) >= 2 && lineTokens[1].Type == lexer.LPAREN {
			if len(lineTokens) != 2 || lineTokens[0].ByteStart != importToken.ByteStart {
				return nil
			}
			closeLine := 0
			for line := declaration.firstLine + 1; line <= len(lines); line++ {
				candidates := tokensByLine[line]
				if len(candidates) == 1 && candidates[0].Type == lexer.RPAREN {
					closeLine = line
					break
				}
				if len(candidates) == 0 {
					continue
				}
				if !importItemLine(candidates) {
					return nil
				}
			}
			if closeLine == 0 {
				return nil
			}
			ownedAnchors[lineTokens[1].ByteStart] = true
			ownedAnchors[tokensByLine[closeLine][0].ByteStart] = true
			declaration.lastLine = closeLine
		} else {
			if len(declaration.entries) != 1 || !importItemLine(lineTokens[1:]) || lineTokens[0].ByteStart != importToken.ByteStart {
				return nil
			}
			declaration.lastLine = declaration.firstLine
		}
	}

	// The first real token after the module line that no import owns starts
	// the first ordinary declaration, including any attribute line.
	for _, token := range tokens {
		if token.Line <= moduleLine || token.Line >= declarations[0].firstLine && commentInsideImportDeclaration(declarations, token.Line, token.Line) {
			continue
		}
		firstDeclarationLine = token.Line
		break
	}

	// MD-055: a group whose blank-line-separated runs carry heading comments
	// keeps its runs; the comments inside it are attributed by its lines.
	headed, headedOK := headedImportGroup(importLineComments(document), tokensByLine, declarations, entryByLine)
	if !headedOK {
		return nil
	}

	// Attach parser-owned comment groups; a comment the pass cannot attribute
	// to exactly one import keeps the whole region unchanged.
	for _, attachment := range comments {
		if len(attachment.Comments) == 0 {
			continue
		}
		first := attachment.Comments[0]
		last := attachment.Comments[len(attachment.Comments)-1]
		lastLine := tokenLastLine(last)
		inside := commentInsideImportDeclaration(declarations, first.Line, lastLine)
		if headed != nil && inside {
			continue
		}
		switch attachment.Placement {
		case ast.CommentTrailing:
			if entry, ok := entryByAnchor[-1-attachment.Anchor.ByteStart]; ok && strings.HasPrefix(first.Lexeme, "//") {
				entry.trailing = first.Lexeme
				continue
			}
			if ownedAnchors[attachment.Anchor.ByteStart] || inside {
				return nil
			}
		case ast.CommentLeading, ast.CommentDocumentation:
			if entry, ok := entryByAnchor[attachment.Anchor.ByteStart]; ok {
				entry.leading = append(entry.leading, lines[first.Line-1:lastLine]...)
				continue
			}
			if declaration, ok := byImportToken[attachment.Anchor.ByteStart]; ok && len(declaration.entries) == 1 && attachment.Anchor.Line == declaration.firstLine && tokensByLine[declaration.firstLine][0].Type == lexer.IMPORT && !declarationIsGroup(tokensByLine, declaration) {
				declaration.entries[0].leading = append(declaration.entries[0].leading, lines[first.Line-1:lastLine]...)
				if first.Line < declaration.firstLine {
					declaration.firstLine = first.Line
				}
				continue
			}
			if ownedAnchors[attachment.Anchor.ByteStart] || inside {
				return nil
			}
		default:
			if inside || ownedAnchors[attachment.Anchor.ByteStart] {
				return nil
			}
		}
	}

	entries := []*importEntry{}
	removed := map[int]bool{}
	for _, declaration := range declarations {
		entries = append(entries, declaration.entries...)
		for line := declaration.firstLine; line <= declaration.lastLine; line++ {
			removed[line] = true
		}
	}
	sortImportEntries(entries)
	region := renderImportRegion(entries)
	if headed != nil {
		region = renderHeadedImportGroup(headed)
	}

	insertBefore := declarations[0].firstLine
	if firstDeclarationLine != 0 && firstDeclarationLine < insertBefore {
		insertBefore = leadingCommentStart(comments, firstDeclarationLine)
	}
	// The region is inserted at the start of its line (before any removal
	// that starts there) and every removed line goes with its line break.
	lineStarts := make([]int, len(lines)+1)
	for index, line := range lines {
		lineStarts[index+1] = lineStarts[index] + len(line) + 1
	}
	edits := []formatterReplacement{{
		start: lineStarts[insertBefore-1],
		end:   lineStarts[insertBefore-1],
		text:  "\n" + strings.Join(region, "\n") + "\n\n",
	}}
	for number := 1; number <= len(lines); number++ {
		if !removed[number] {
			continue
		}
		end := lineStarts[number]
		if end > len(text) {
			// The final line has no line break of its own; the one before it
			// goes, unless that line's own removal already takes it.
			start := lineStarts[number-1]
			if start > 0 && !removed[number-1] && insertBefore != number {
				start--
			}
			edits = append(edits, formatterReplacement{start: start, end: len(text)})
			continue
		}
		edits = append(edits, formatterReplacement{start: lineStarts[number-1], end: end})
	}
	return edits
}

// importRun is one blank-line-separated run of a grouped import declaration
// with its optional group heading.
type importRun struct {
	heading []string
	entries []*importEntry
}

// headedImportGroup recognizes a single grouped import declaration whose
// imports form explicit blank-line-separated groups (MD-033), optionally
// introduced by standalone `//` heading comments (MD-055). A heading is the
// comment block that starts a run, directly above or separated by blank
// lines from the run's first import; a comment between two imports of a run
// leads the next import, and an end-of-line `//` comment trails its import.
// It returns nil, true for a group of one run without a heading (the
// ordinary region pass applies) and false when a comment's owner or the
// group layout is ambiguous: a comment that ends a run or the group, a block
// comment, or explicit groups combined with further import declarations.
// Such a region is left unchanged.
//
// Rules:
//   - rules/tooling/formatter.md — § 13 "Imports"
//   - rules/corrections/applied/md028-md032-md055-try-switch-import-comments-correction-20261012.md — § 4
//   - rules/corrections/applied/md027-md033-md036-md054-contextual-literals-formatter-configuration-correction-20261012.md — § 3
func headedImportGroup(commentsByLine map[int][]cst.Element, tokensByLine map[int][]lexer.Token, declarations []*importDeclaration, entryByLine map[int]*importEntry) ([]importRun, bool) {
	// Each line is classified from its CST tokens and comment elements, so
	// comment delimiters inside string literals never count.
	blank := func(line int) bool { return len(tokensByLine[line]) == 0 && len(commentsByLine[line]) == 0 }
	lineComment := func(line int) (string, bool) {
		comments := commentsByLine[line]
		if len(tokensByLine[line]) > 0 || len(comments) != 1 || !strings.HasPrefix(comments[0].Text, "//") {
			return "", false
		}
		return strings.TrimSpace(comments[0].Text), true
	}
	blockComment := func(line int) bool {
		for _, comment := range commentsByLine[line] {
			if !strings.HasPrefix(comment.Text, "//") {
				return true
			}
		}
		return false
	}
	hasHeading := false
	var runs []importRun
	leading := map[*importEntry][]string{}
	trailing := map[*importEntry]string{}
	for _, declaration := range declarations {
		if !declarationIsGroup(tokensByLine, declaration) {
			continue
		}
		current := importRun{}
		var pending []string
		blankSinceItem := true
		flush := func() bool {
			if len(pending) > 0 {
				return false
			}
			if len(current.entries) > 0 {
				runs = append(runs, current)
			} else if len(current.heading) > 0 {
				return false
			}
			current = importRun{}
			blankSinceItem = true
			return true
		}
		for line := declaration.firstLine + 1; line < declaration.lastLine; line++ {
			comment, isLineComment := lineComment(line)
			switch {
			case blank(line):
				if len(current.entries) > 0 {
					if !flush() {
						return nil, false
					}
				}
			case isLineComment:
				if len(current.entries) == 0 && blankSinceItem {
					current.heading = append(current.heading, comment)
					if line > declaration.firstLine+1 && blank(line-1) && len(current.heading) > 1 {
						return nil, false
					}
					continue
				}
				pending = append(pending, comment)
			case blockComment(line):
				if len(current.heading) > 0 || hasHeading {
					return nil, false
				}
				return nil, true
			default:
				entry, ok := entryByLine[line]
				if !ok {
					return nil, true
				}
				leading[entry] = pending
				pending = nil
				// Only a line comment can follow the entry's tokens here;
				// a block comment was handled above.
				if comments := commentsByLine[line]; len(comments) > 0 {
					trailing[entry] = strings.TrimSpace(comments[len(comments)-1].Text)
				}
				current.entries = append(current.entries, entry)
				blankSinceItem = false
			}
			if len(current.heading) > 0 {
				hasHeading = true
			}
		}
		if !flush() {
			return nil, false
		}
	}
	if !hasHeading && len(runs) < 2 {
		return nil, true
	}
	if len(declarations) != 1 {
		return nil, false
	}
	for _, run := range runs {
		for _, entry := range run.entries {
			entry.leading, entry.trailing = leading[entry], trailing[entry]
		}
	}
	return runs, true
}

// renderHeadedImportGroup keeps every run and its heading, sorts imports
// within each run only, places each heading directly above its run's first
// import and separates runs with one blank line.
func renderHeadedImportGroup(runs []importRun) []string {
	region := []string{"import ("}
	for index, run := range runs {
		if index > 0 {
			region = append(region, "")
		}
		for _, heading := range run.heading {
			region = append(region, "    "+heading)
		}
		entries := append([]*importEntry(nil), run.entries...)
		sortImportEntries(entries)
		for _, entry := range entries {
			for _, comment := range entry.leading {
				region = append(region, "    "+comment)
			}
			spelled := "\"" + entry.path + "\""
			if entry.alias != "" {
				spelled = entry.alias + " " + spelled
			}
			if entry.trailing != "" {
				spelled += " " + entry.trailing
			}
			region = append(region, "    "+spelled)
		}
	}
	return append(region, ")")
}

// sortImportEntries orders imports alphabetically by logical import path,
// then alias, then source order; it never classifies a path (MD-033).
func sortImportEntries(entries []*importEntry) {
	sort.SliceStable(entries, func(left, right int) bool {
		a, b := entries[left], entries[right]
		if a.path != b.path {
			return a.path < b.path
		}
		if a.alias != b.alias {
			return a.alias < b.alias
		}
		return a.order < b.order
	})
}

// renderImportRegion emits the single-import form for one import and one
// import group of a single alphabetic sequence otherwise.
func renderImportRegion(entries []*importEntry) []string {
	item := func(entry *importEntry) string {
		spelled := "\"" + entry.path + "\""
		if entry.alias != "" {
			spelled = entry.alias + " " + spelled
		}
		if entry.trailing != "" {
			spelled += " " + entry.trailing
		}
		return spelled
	}
	if len(entries) == 1 {
		region := append([]string(nil), trimmedLines(entries[0].leading)...)
		return append(region, "import "+item(entries[0]))
	}
	region := []string{"import ("}
	for _, entry := range entries {
		for _, comment := range trimmedLines(entry.leading) {
			region = append(region, "    "+comment)
		}
		region = append(region, "    "+item(entry))
	}
	return append(region, ")")
}

func trimmedLines(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

// importItemLine reports whether one physical line holds exactly one import
// item: an optional alias followed by its path.
func importItemLine(tokens []lexer.Token) bool {
	switch len(tokens) {
	case 1:
		return tokens[0].Type == lexer.STRING
	case 2:
		return tokens[0].Type == lexer.IDENT && tokens[1].Type == lexer.STRING
	default:
		return false
	}
}

func declarationIsGroup(tokensByLine map[int][]lexer.Token, declaration *importDeclaration) bool {
	tokens := tokensByLine[declaration.firstLine]
	return len(tokens) >= 2 && tokens[1].Type == lexer.LPAREN
}

func commentInsideImportDeclaration(declarations []*importDeclaration, first, last int) bool {
	for _, declaration := range declarations {
		if last >= declaration.firstLine && first <= declaration.lastLine {
			return true
		}
	}
	return false
}

func tokenStartingAt(tokensByLine map[int][]lexer.Token, line int, lexeme string) (lexer.Token, bool) {
	tokens := tokensByLine[line]
	if len(tokens) == 0 || tokens[0].Lexeme != lexeme {
		return lexer.Token{}, false
	}
	return tokens[0], true
}

func tokenLastLine(token lexer.Token) int {
	if token.EndLine >= token.Line {
		return token.EndLine
	}
	return token.Line
}

// leadingCommentStart returns the first line of a comment group the parser
// attached as leading to the declaration starting on line, so the import
// region is inserted above that declaration's comments rather than between.
func leadingCommentStart(comments []ast.CommentAttachment, line int) int {
	for _, attachment := range comments {
		if (attachment.Placement == ast.CommentLeading || attachment.Placement == ast.CommentDocumentation) && attachment.Anchor.Line == line && len(attachment.Comments) > 0 {
			return attachment.Comments[0].Line
		}
	}
	return line
}

// importRegionStatement is one top-level module declaration or import entry
// read from the CST: the module keyword, or an import entry's keyword (shared
// by the entries of a group), alias and path tokens and selection marker.
type importRegionStatement struct {
	module     bool
	selected   bool
	Token      lexer.Token
	AliasToken lexer.Token
	PathToken  lexer.Token
	Alias      string
	Path       string
}

// importRegionStatements lists the top-level module declaration and import
// entries in source order from the CST: ModuleStatement and ImportStatement
// syntax nodes directly under Program and the parser-owned import roles of
// their tokens. A grouped declaration is one node whose entries are its
// ImportAlias/ImportPath tokens. It reports false when an import node has no
// confirmed keyword or entry.
// Rules: rules/tooling/formatter.md — §§ 5(2)–(5), 13.
func importRegionStatements(document cst.Document) ([]importRegionStatement, bool) {
	statements := []importRegionStatement{}
	previous := cst.Span{Start: -1, End: -1}
	for _, node := range document.Syntax {
		if node.Parent < 0 || document.Syntax[node.Parent].Kind != "Program" || node.First < 0 {
			continue
		}
		switch node.Kind {
		case "ModuleStatement":
			for index := node.First; index <= node.Last; index++ {
				if document.Elements[index].Kind == cst.Token {
					statements = append(statements, importRegionStatement{module: true, Token: document.Elements[index].Token})
					break
				}
			}
		case "ImportStatement":
			if node.Span == previous {
				continue
			}
			previous = node.Span
			var keyword lexer.Token
			selected, found := false, false
			var alias lexer.Token
			for index := node.First; index <= node.Last; index++ {
				element := document.Elements[index]
				switch {
				case element.HasRole(cst.ImportKeyword):
					keyword, found = element.Token, true
					selected = element.HasRole(cst.ImportSelected)
				case element.HasRole(cst.ImportAlias):
					alias = element.Token
				case element.HasRole(cst.ImportPath):
					if !found {
						return nil, false
					}
					statement := importRegionStatement{selected: selected, Token: keyword, PathToken: element.Token, Path: importPathValue(element.Text)}
					if alias.Type != "" {
						statement.AliasToken, statement.Alias = alias, alias.Lexeme
					}
					statements = append(statements, statement)
					alias = lexer.Token{}
				}
			}
			if !found {
				return nil, false
			}
		}
	}
	return statements, true
}

// importPathValue decodes an import path string token.
func importPathValue(lexeme string) string {
	if value, ok := lexer.DecodeStringLiteral(lexeme); ok {
		return value
	}
	return lexeme
}

// importRegionComments returns the parser-established comment groups from
// the CST trivia attachments, with their anchor and comment tokens.
// Rules: rules/tooling/formatter.md — §§ 5(2)–(5), 12, 13.
func importRegionComments(document cst.Document) []ast.CommentAttachment {
	comments := make([]ast.CommentAttachment, 0, len(document.Trivia))
	for _, trivia := range document.Trivia {
		attachment := ast.CommentAttachment{Placement: trivia.Placement}
		if trivia.Anchor >= 0 {
			attachment.Anchor = document.Elements[trivia.Anchor].Token
		}
		for _, index := range trivia.Elements {
			if document.Elements[index].Kind == cst.Comment {
				attachment.Comments = append(attachment.Comments, document.Elements[index].Token)
			}
		}
		comments = append(comments, attachment)
	}
	return comments
}

// importRegionTokens returns the real (non-comment) tokens of the shared CST
// token tape, in source order.
// Rules: rules/tooling/formatter.md — § 5(1)–(4), § 13.
// importLineComments maps every physical line to the comment elements that
// cover it; a block comment covers each line it spans.
// Rules: rules/tooling/formatter.md — § 5(2)–(5), § 13.
func importLineComments(document cst.Document) map[int][]cst.Element {
	byLine := map[int][]cst.Element{}
	for _, element := range document.Elements {
		if element.Kind != cst.Comment {
			continue
		}
		last, _ := element.Token.EndPosition()
		for line := element.Token.Line; line <= max(last, element.Token.Line); line++ {
			byLine[line] = append(byLine[line], element)
		}
	}
	return byLine
}

func importRegionTokens(document cst.Document) []lexer.Token {
	tokens := []lexer.Token{}
	for _, element := range document.Elements {
		if element.Kind == cst.Token || element.Kind == cst.Error {
			tokens = append(tokens, element.Token)
		}
	}
	return tokens
}
