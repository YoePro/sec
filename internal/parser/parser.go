package parser

import (
	"fmt"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"sec/internal/ast"
	compilerdiagnostics "sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/modules"
)

type Diagnostic struct {
	Help       string
	ID         string
	Message    string
	Primary    lexer.Token
	Expected   []lexer.TokenType
	Unexpected *lexer.Token
	Context    RecoveryContext
	Episode    int
}

type RecoveryContext string

const (
	RecoveryContextTopLevel   RecoveryContext = "top-level"
	RecoveryContextBlock      RecoveryContext = "block"
	RecoveryContextMatchArm   RecoveryContext = "match-arm"
	RecoveryContextTryHandler RecoveryContext = "try-handler"
	RecoveryContextMember     RecoveryContext = "declaration-member"
)

type RecoveryKind string

const (
	RecoveryInsertMissingToken RecoveryKind = "insert-missing-token"
	RecoverySkipTokens         RecoveryKind = "skip-tokens"
)

type RecoveryConfidence string

const (
	RecoveryExact       RecoveryConfidence = "exact"
	RecoveryUnambiguous RecoveryConfidence = "unambiguous"
	RecoveryProbable    RecoveryConfidence = "probable"
	RecoveryUnknown     RecoveryConfidence = "unknown"
)

type RecoveryEvent struct {
	Kind         RecoveryKind
	Confidence   RecoveryConfidence
	DiagnosticID string
	Start        lexer.Token
	End          lexer.Token
	Expected     []lexer.TokenType
	Skipped      int
	Context      RecoveryContext
	Episode      int
	// After is the last real token before a proven missing list separator;
	// the virtual separator sits immediately after it. It is zero for every
	// other repair. Language Corrections and LSP quick fixes insert the
	// separator there.
	After lexer.Token
	// diagnosticIndex associates the repair with the parser diagnostic that
	// caused it. It is internal bookkeeping for speculative rollback.
	diagnosticIndex int
}

type ParseResult struct {
	Program     *ast.Program
	Diagnostics []Diagnostic
	Warnings    []string
	Recovery    []RecoveryEvent
	HasErrors   bool
	Fatal       bool
}

type Parser struct {
	// syntaxRanges is opt-in source provenance, independent of semantic analysis.
	// Rules: rules/tooling/formatter.md — §5.
	syntaxRanges map[ast.Node]SyntaxRange

	l *lexer.Lexer

	// fileTarget is the file's #target compatibility directive, against
	// which statement-level @target selectors are checked for contradiction.
	fileTarget *ast.TargetDirective
	// atFileStart is true while the next top-level statement is the
	// file's first source-bearing statement, where `@target` selects the
	// whole file (attributes.md § 15).
	atFileStart bool

	// allowFinalBlockValue is set immediately before parsing a block whose
	// final statement may be a contextual result-position expression (a try
	// handler block). parseStatementBlock consumes it so nested blocks do not
	// inherit it; blockAllowsFinalValue holds it for the current block.
	allowFinalBlockValue  bool
	blockAllowsFinalValue bool
	// nextMatchIsStatement marks the match about to be parsed as a match
	// statement; matchArmsProduceValue holds, for the arms being parsed,
	// whether a block arm may end with its contextual value expression.
	nextMatchIsStatement  bool
	matchArmsProduceValue bool

	errors            []string
	warnings          []string
	diagnostics       []Diagnostic
	recovery          []RecoveryEvent
	limitReached      bool
	diagnosticKeys    map[diagnosticKey]struct{}
	recoveryContext   RecoveryContext
	diagnosticContext RecoveryContext
	activeEpisode     int
	nextEpisode       int
	episodePrimary    diagnosticLocation
	hasEpisodePrimary bool
	lexerDiagnostics  int

	curToken  lexer.Token
	peekToken lexer.Token

	stopBeforeBrace bool

	// lastGroupOpen and lastGroupClose delimit the most recently closed grouped

	// expression, so a condition can tell one enclosing group from `(a) == f(b)`.

	lastGroupOpen lexer.Token

	lastGroupClose lexer.Token
	// switchCaseStart identifies the outer case expression only; nested struct
	// values keep ordinary literal diagnostics.
	switchCaseStart lexer.Token
	// conditionContext names the if or while condition being parsed, for
	// focused `is` pattern-binding diagnostics.
	conditionContext       string
	inRefExpression        bool
	skipExpressionComments bool
	documentation          []ast.DocumentationAttachment
	sourceTokens           []lexer.Token
	// lineFirstColumns maps a source line to the column of its first token
	// (stray_brace_recovery.go).
	lineFirstColumns map[int]int
	// functionBodyDepth and switchDepth count the function bodies and switch
	// bodies being parsed. MD-132 layout evidence applies only to the
	// outermost one: closing a nested lambda body or a switch inside a case
	// returns to a context where the statement or case that follows is legal,
	// so the brace-only parse is no error there.
	functionBodyDepth int
	switchDepth       int
	sourceTokenKeys   map[string]struct{}
}

type diagnosticKey struct {
	id      string
	file    string
	line    int
	column  int
	context RecoveryContext
}

type diagnosticLocation struct {
	file    string
	line    int
	column  int
	context RecoveryContext
}

const maxParserDiagnostics = 100

func New(l *lexer.Lexer) *Parser {
	return newParser(l, false)
}

// newParser initializes the ordinary parser or an interpolation fragment parser,
// where comments are expression trivia rather than top-level AST statements.
// Rules: rules/foundations/lexical_structure.md — "14.3 Interpolated strings", comments.
func newParser(l *lexer.Lexer, skipExpressionComments bool) *Parser {
	p := &Parser{
		skipExpressionComments: skipExpressionComments,
		l:                      l,
		errors:                 []string{},
		warnings:               []string{},
		diagnosticKeys:         map[diagnosticKey]struct{}{},
		sourceTokenKeys:        map[string]struct{}{},
		recoveryContext:        RecoveryContextTopLevel,
	}

	p.nextToken()
	p.nextToken()

	return p
}

func (p *Parser) Errors() []string {
	return p.errors
}

func (p *Parser) Warnings() []string {
	return p.warnings
}

func (p *Parser) Diagnostics() []Diagnostic {
	result := make([]Diagnostic, len(p.diagnostics))
	for i, diagnostic := range p.diagnostics {
		result[i] = diagnostic
		result[i].Expected = append([]lexer.TokenType(nil), diagnostic.Expected...)
		if diagnostic.Unexpected != nil {
			unexpected := *diagnostic.Unexpected
			result[i].Unexpected = &unexpected
		}
	}
	return result
}

func (p *Parser) RecoveryEvents() []RecoveryEvent {
	result := make([]RecoveryEvent, len(p.recovery))
	for i, event := range p.recovery {
		result[i] = event
		result[i].Expected = append([]lexer.TokenType(nil), event.Expected...)
	}
	return result
}

// Parse returns the canonical parser result. ParseProgram remains available as
// a compatibility API while compiler and tooling consumers migrate.
func (p *Parser) Parse() ParseResult {
	program := p.ParseProgram()
	return ParseResult{
		Program:     program,
		Diagnostics: p.Diagnostics(),
		Warnings:    append([]string(nil), p.warnings...),
		Recovery:    p.RecoveryEvents(),
		HasErrors:   len(p.errors) > 0,
		Fatal:       false,
	}
}

func (p *Parser) ParseProgram() *ast.Program {
	program := &ast.Program{}
	p.documentation = nil
	defer func() {
		sort.SliceStable(p.documentation, func(left, right int) bool {
			leftToken := p.documentation[left].Comments[0]
			rightToken := p.documentation[right].Comments[0]
			if leftToken.File != rightToken.File {
				return leftToken.File < rightToken.File
			}
			if leftToken.Line != rightToken.Line {
				return leftToken.Line < rightToken.Line
			}
			return leftToken.Column < rightToken.Column
		})
		program.Documentation = append([]ast.DocumentationAttachment(nil), p.documentation...)
		program.Comments = buildCommentAttachments(p.sourceTokens, program)
	}()
	for p.curToken.Type != lexer.EOF {
		p.endRecoveryEpisode()
		documentation := p.collectLeadingDocumentation()

		if p.curToken.Type == lexer.EOF || p.curToken.Type == lexer.COMMENT && p.peekToken.Type == lexer.EOF {
			break
		}

		if p.isTargetDirectiveStart() && len(program.Statements) > 0 {
			p.addError("#target directive must appear before any code or declarations at %d:%d", p.curToken.Line, p.curToken.Column)
		}

		if p.curToken.Type == lexer.IMPORT && p.peekToken.Type == lexer.LPAREN {
			groupStart, groupDiagnostics := p.curToken, len(p.diagnostics)
			imports := p.parseImportGroup()
			for _, item := range imports {
				p.recordSyntaxRange(item, groupStart, p.curToken, groupDiagnostics)
			}
			program.Statements = append(program.Statements, imports...)
			if len(imports) > 0 {
				p.attachDocumentation(documentation, imports[0])
			}
			p.nextToken()
			continue
		}

		start := p.curToken
		diagnosticStart := len(p.diagnostics)
		p.atFileStart = sourceStatementCount(program.Statements) == 0
		stmt := p.parseStatement()
		p.atFileStart = false

		if parsedStatementPresent(stmt) {
			program.Statements = append(program.Statements, stmt)
			p.attachDocumentation(documentation, stmt)
			p.endRecoveryEpisode()
			p.nextToken()
			continue
		}

		recovery := p.skipStatement()
		if isDeclarationStart(start.Type) {
			program.Statements = append(program.Statements, p.invalidDeclaration(start, diagnosticStart, recovery))
		} else {
			program.Statements = append(program.Statements, p.invalidStatement(start, diagnosticStart, recovery))
		}
	}
	return program
}

func parsedStatementPresent(stmt ast.Statement) bool {
	if stmt == nil {
		return false
	}
	value := reflect.ValueOf(stmt)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !value.IsNil()
	default:
		return true
	}
}

func (p *Parser) isTargetDirectiveStart() bool {
	return p.curToken.Type == lexer.HASH &&
		p.peekToken.Type == lexer.IDENT &&
		p.peekToken.Lexeme == contextualTarget
}

// parseStatement dispatches a source statement and retains already diagnosed
// ILLEGAL tokens as invalid syntax without manufacturing dependent parser or
// semantic intent.
//
// Rules:
//   - rules/foundations/grammar.md — statement grammar
//   - rules/compiler/parser_recovery.md — "Lexer errors"
//   - rules/compiler/parser_recovery.md — "Interaction with Sema"
//
// Rules: rules/foundations/grammar.md — parseStatement; rules/tooling/formatter.md — §5.
func (p *Parser) parseStatementCore() ast.Statement {
	if statement, handled := p.parseUnsupportedVolatileAsm(); handled {
		return statement
	}
	switch p.curToken.Type {
	case lexer.HASH:
		return p.parseCompilerDirective()
	case lexer.REQUIRE:
		start := p.curToken
		p.addError("require clause may only follow a callable signature, not a non-callable type or statement, at %d:%d", start.Line, start.Column)
		p.parseExecutionRequirementClause()
		return &ast.InvalidStatement{Token: start, Message: "misplaced require clause"}

	case lexer.MODULE:
		return p.parseModuleStatement()

	case lexer.IMPORT:
		return p.parseImportStatement()

	case lexer.TYPE:
		return p.parseTypeDeclStatement()

	case lexer.UNIT:
		return p.parseUnitDeclStatement()

	case lexer.ENUM:
		return p.parseEnumDeclaration()

	case lexer.INTERFACE:
		return p.parseInterfaceDeclaration()

	case lexer.EXTERN:
		return p.parseExternFunctionDeclaration()

	case lexer.FN:
		return p.parseFunctionDeclaration()

	case lexer.FREE:
		return p.parseUnsupportedFreeStatement()

	case lexer.STRUCT:
		return p.parseStructStatement()

	case lexer.IMPL:
		return p.parseImplStatement()

	case lexer.PROPERTY:
		p.addError("property declarations are only valid inside impl blocks at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipUntilBlockStart()
		p.skipCurrentBlock()
		return nil

	case lexer.LET:
		return p.parseLetStatement()

	case lexer.STATIC:
		return p.parseStaticStatement()

	case lexer.RETURN:
		return p.parseReturnStatement()

	case lexer.TRY:
		return p.parseTryAssignmentStatement()

	case lexer.DEFER:
		return p.parseDeferStatement()

	case lexer.DISCARD:
		return p.parseDiscardStatement()

	case lexer.ASSERT:
		return p.parseAssertStatement()

	case lexer.PANIC:
		return p.parsePanicStatement()

	case lexer.CANCEL:
		return &ast.CancelStatement{Token: p.curToken}

	case lexer.IF:
		return p.parseIfStatement()

	case lexer.FOR:
		return p.parseForStatement()

	case lexer.WHILE:
		return p.parseWhileStatement()

	case lexer.SWITCH:
		return p.parseSwitchStatement()

	case lexer.SELECT:
		return p.parseSelectStatement()

	case lexer.ELSE:
		return p.parseUnexpectedElseStatement()

	case lexer.FALLTHROUGH:
		return &ast.FallthroughStatement{Token: p.curToken}

	case lexer.BREAK:
		return p.parseLoopControlStatement(false)

	case lexer.CONTINUE:
		return p.parseLoopControlStatement(true)

	case lexer.UNSAFE:
		if p.peekToken.Type == lexer.FN || p.peekToken.Type == lexer.EXTERN {
			return p.parseUnsafeFunctionDeclaration()
		}
		if p.peekToken.Type != lexer.LBRACE {
			// MD-079: `unsafe Call()` is an ordinary expression statement.
			return p.parseExpressionOrAssignmentStatement()
		}
		return p.parseUnsafeStatement()

	case lexer.ASM:
		return p.parseAsmStatement()

	case lexer.MATCH:
		return p.parseMatchStatement()

	case lexer.SPAWN, lexer.AWAIT:
		return p.parseExpressionOrAssignmentStatement()

	case lexer.ILLEGAL:
		if diagnostic, ok := p.lexerDiagnosticForToken(p.curToken); ok {
			return &ast.InvalidStatement{
				Token: p.curToken,
				Recovery: &ast.RecoveryInfo{
					DiagnosticID: diagnostic.ID,
					Message:      diagnostic.Message,
					Start:        p.curToken,
					End:          p.curToken,
					Skipped:      1,
				},
			}
		}
		return p.parseExpressionOrAssignmentStatement()

	case lexer.INCREMENT, lexer.DECREMENT:
		message := fmt.Sprintf("%s is a statement-only postfix alias; write a mutable target before it at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
		p.addError("%s", message)
		return &ast.InvalidStatement{Token: p.curToken, Message: message, Recovery: &ast.RecoveryInfo{Reported: true, Message: message}}

	case lexer.SEMICOLON:
		return p.parseSemicolonStatement()

	case lexer.QUESTION:
		p.diagnoseReservedQuestionMark()
		return nil

	case lexer.AT:
		if p.peekIsCAlias() {
			return p.parseCAliasDeclaration()
		}
		if p.recoveryContext == RecoveryContextTopLevel && p.knownAttributeSetEndsAtEOF() {
			return p.parseUnattachedAttributeSet()
		}
		if p.peekToken.Type == lexer.IDENT && compilerKnownAttributeName(p.peekToken.Lexeme) {
			return p.parseAttributedStatement()
		}
		if (p.recoveryContext == RecoveryContextTopLevel || p.recoveryContext == RecoveryContextMember) &&
			p.peekToken.Type == lexer.IDENT && !compilerKnownAttributeName(p.peekToken.Lexeme) {
			return p.parseUnknownAttribute()
		}
		return p.parseExpressionOrAssignmentStatement()

	case lexer.IDENT:
		if p.isCheckedUnreachableStatement() {
			return p.parseUnreachableStatement()
		}
		if p.curToken.Lexeme == contextualTest && p.recoveryContext == RecoveryContextTopLevel {
			return p.parseTestDeclaration()
		}
		if p.curToken.Lexeme == contextualHardware && p.recoveryContext == RecoveryContextTopLevel && isHardwareCategory(p.peekToken) {
			return p.parseHardwareDeclaration()
		}
		if p.curToken.Lexeme == contextualTest && p.peekToken.Type == lexer.STRING {
			return p.parseNestedTestDeclaration()
		}
		if p.curToken.Lexeme == contextualDo && p.peekToken.Type == lexer.LBRACE {
			return p.parseUnsupportedDoWhileStatement()
		}
		if p.curToken.Lexeme == contextualDetach {
			return p.parseDetachStatement()
		}
		if p.curToken.Lexeme == contextualJoin && p.peekToken.Type == lexer.IDENT && p.peekToken.Line == p.curToken.Line {
			return p.parseJoinStatement()
		}
		if p.peekToken.Type == lexer.COLON {
			if next := p.tokenAfterPeek(); next == lexer.WHILE || next == lexer.FOR {
				return p.parseUnsupportedLoopLabel()
			}
		}
		if p.peekToken.Type == lexer.MUT || p.peekToken.Type == lexer.COLON || p.looksLikeTypedVariableDeclaration() {
			errorsBefore := len(p.errors)
			if stmt := p.parseTypedVariableDeclaration(); stmt != nil || len(p.errors) > errorsBefore {
				return stmt
			}
		}
		return p.parseExpressionOrAssignmentStatement()

	case lexer.REF:
		errorsBefore := len(p.errors)
		if stmt := p.parseTypedVariableDeclaration(); stmt != nil || len(p.errors) > errorsBefore {
			return stmt
		}
		return p.parseExpressionOrAssignmentStatement()

	case lexer.NEW:
		// Ordinary constructor results follow the same statement discard
		// boundary as calls; Sema enforces must-use and advisory policy.
		// Rules: grammar.md — ExpressionStatement; discard.md — §11.
		return p.parseExpressionStatement()

	case lexer.SELF:
		return p.parseExpressionOrAssignmentStatement()

	case lexer.ASTERISK:
		// MD-063: `*r = value` and `*r += value` replace the whole referent.
		return p.parseExpressionOrAssignmentStatement()

	case lexer.LBRACKET:
		return p.parseTypedVariableDeclaration()

	case lexer.COMMENT:
		return p.parseCommentStatement()

	default:
		if p.blockAllowsFinalValue && p.isExpressionStart(p.curToken.Type) {
			if stmt := p.parseFinalBlockValue(); stmt != nil {
				return stmt
			}
		}
		unexpected := p.curToken
		if unexpected.Type == lexer.RANGE || unexpected.Type == lexer.RANGE_EXCLUSIVE {
			return p.rejectRangeValue(unexpected)
		}
		p.addDiagnostic(
			compilerdiagnostics.ParserUnexpectedToken,
			unexpected,
			nil,
			&unexpected,
			"unexpected token %q at %d:%d",
			unexpected.Lexeme,
			unexpected.Line,
			unexpected.Column,
		)
		return nil
	}
}

// recoverAssignmentInCondition reports `=` where an if or while condition
// requires an expression and resumes at the body brace. It reports whether
// the current token is that brace.
//
// Rules:
//   - rules/foundations/grammar.md — "Assignment is not expression syntax"
//   - rules/control-flow/flowcontrol_if.md, rules/control-flow/flowcontrol_while.md — §10 "Assignment is not an expression"
func (p *Parser) recoverAssignmentInCondition(construct string) bool {
	p.reportAssignmentInCondition(construct, p.peekToken, []lexer.TokenType{lexer.LBRACE})
	p.skipUntilBlockStart()
	return p.curToken.Type == lexer.LBRACE
}

// reportAssignmentInCondition reports the mandatory S3201 for an `=` written
// where a boolean condition is required. The parser does not know the operand
// types, so the help does not offer `==` (§ 23(4) allows it only for operands
// that support equality).
//
// Rules:
//   - rules/tooling/diagnostics.md — § 23 "Assignment in boolean-condition contexts"
//   - rules/compiler/parser_recovery.md — § 7.3 "No silent reinterpretation"
func (p *Parser) reportAssignmentInCondition(construct string, operator lexer.Token, expected []lexer.TokenType) {
	before := len(p.diagnostics)
	p.addDiagnostic(compilerdiagnostics.AssignmentInCondition, operator, expected, &operator,
		"assignment in %s condition at %d:%d", construct, operator.Line, operator.Column)
	if len(p.diagnostics) > before {
		p.diagnostics[len(p.diagnostics)-1].Help = "Assignment is a statement in Sec, not a bool condition: assign before the " + construct + " and test the value, or write the comparison the condition needs."
	}
}

// skipAssignmentConditionRest skips the rest of an assignment written as a
// condition up to, not including, the first token of kind stop at the same
// delimiter depth, or the end of the line when stop is EOF.
// Rules: rules/compiler/parser_recovery.md — § 7.3.
func (p *Parser) skipAssignmentConditionRest(stop lexer.TokenType) {
	depth := 0
	line := p.curToken.Line
	for p.peekToken.Type != lexer.EOF {
		switch p.peekToken.Type {
		case lexer.LPAREN, lexer.LBRACKET, lexer.LBRACE:
			if depth == 0 && p.peekToken.Type == stop {
				return
			}
			depth++
		case lexer.RPAREN, lexer.RBRACKET, lexer.RBRACE:
			if depth == 0 {
				return
			}
			depth--
		}
		if depth == 0 && (p.peekToken.Type == stop || stop == lexer.EOF && p.peekToken.Line != line) {
			return
		}
		p.nextToken()
	}
}

// assignmentConditionPlaceholder retains the parsed left side and the `=`
// of an assignment written as a condition inside an InvalidExpression, so
// Sema does not report a second, cascading condition-type error.
func (p *Parser) assignmentConditionPlaceholder(left ast.Expression) ast.Expression {
	return &ast.InvalidExpression{Token: p.peekToken, Message: "assignment in condition", Left: left, Operator: p.peekToken,
		Recovery: &ast.RecoveryInfo{Reported: true, DiagnosticID: compilerdiagnostics.AssignmentInCondition, Message: "assignment in condition"}}
}

// rejectRangeValue reports a range operator that would make a range a value
// and skips the rest of the line; ranges are contextual syntax only.
//
// Rules:
//   - rules/foundations/grammar.md — "Range expression in contextual positions", "Forms outside Sec 0.1"
//   - rules/foundations/operators.md — "Ranges"
func (p *Parser) rejectRangeValue(operator lexer.Token) ast.Statement {
	before := len(p.diagnostics)
	p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, operator, nil, &operator,
		"a range is not a value in Sec 0.1 at %d:%d", operator.Line, operator.Column)
	if len(p.diagnostics) > before {
		p.diagnostics[len(p.diagnostics)-1].Help = "Ranges appear only in for loops, membership tests, slicing, and switch cases, such as `for i in 0..<10` or `if value in 0..100`."
	}
	p.skipRestOfStatementLine()
	return &ast.InvalidStatement{Token: operator, Message: "range value", Recovery: &ast.RecoveryInfo{Reported: true, DiagnosticID: compilerdiagnostics.ParserInvalidExpression, Message: "range value"}}
}

// parseFinalBlockValue parses a contextual result-position expression that
// ends a try handler block, such as a literal recovery value. It is accepted
// only when the expression is immediately followed by the block's closing
// brace; otherwise the lexer state is restored and the ordinary unexpected
// token diagnostic applies.
//
// Rules:
//   - rules/errors/errorhandling.md — §21.1 "Block handler result position"
func (p *Parser) parseFinalBlockValue() ast.Statement {
	curToken, peekToken := p.curToken, p.peekToken
	lexerState := p.l.Snapshot()
	errorCount, warningCount := len(p.errors), len(p.warnings)
	token := p.curToken
	value := p.parseExpression(LOWEST)
	if value != nil && p.peekToken.Type == lexer.RBRACE && len(p.errors) == errorCount {
		return &ast.ExpressionStatement{Token: token, Expression: value}
	}
	p.curToken, p.peekToken = curToken, peekToken
	p.l.Restore(lexerState)
	p.rollbackErrors(errorCount)
	p.warnings = p.warnings[:warningCount]
	return nil
}

// knownAttributeSetEndsAtEOF recognizes a syntactically complete sequence of
// compiler-known attributes followed only by comments and end of file. It uses
// lexer snapshotting so ordinary attribute dispatch remains unchanged when a
// declaration follows.
//
// Rules:
//   - rules/foundations/attributes.md — "Attribute attachment"
//   - rules/foundations/attributes.md — "Comments and whitespace"
func (p *Parser) knownAttributeSetEndsAtEOF() bool {
	if p.peekToken.Type != lexer.IDENT || !compilerKnownAttributeName(p.peekToken.Lexeme) {
		return false
	}

	state := p.l.Snapshot()
	defer p.l.Restore(state)
	next := p.l.NextToken()
	for {
		if next.Type == lexer.LPAREN {
			delimiters := newDelimiterStack(lexer.RPAREN)
			for !delimiters.empty() {
				next = p.l.NextToken()
				if next.Type == lexer.EOF || !delimiters.canConsume(next.Type) {
					return false
				}
				delimiters.consume(next.Type)
			}
			next = p.l.NextToken()
		}
		for next.Type == lexer.COMMENT {
			next = p.l.NextToken()
		}
		if next.Type == lexer.EOF {
			return true
		}
		if next.Type != lexer.AT {
			return false
		}
		name := p.l.NextToken()
		// A following @cAlias is a declaration the set can reach.
		if name.Type != lexer.IDENT || !compilerKnownAttributeName(name.Lexeme) || name.Lexeme == cAliasAttribute {
			return false
		}
		next = p.l.NextToken()
	}
}

// parseUnattachedAttributeSet retains an invalid source node and emits the
// compiler-owned diagnostic when a complete known attribute set reaches EOF
// without the top-level declaration it must modify.
//
// Rules:
//   - rules/foundations/attributes.md — "Comments and whitespace"
//   - rules/foundations/attributes.md — "Diagnostics", attribute.unattached
func (p *Parser) parseUnattachedAttributeSet() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextAttribute)()
	start := p.curToken
	name := p.peekToken
	skipped := 1
	for p.peekToken.Type != lexer.EOF {
		p.nextToken()
		skipped++
	}
	message := fmt.Sprintf("attribute @%s is not attached to a statement", name.Lexeme)
	p.addDiagnostic(
		compilerdiagnostics.UnattachedAttribute,
		name,
		nil,
		nil,
		"%s at %d:%d",
		message,
		name.Line,
		name.Column,
	)
	recovery := p.recordSkippedRecovery(start, p.curToken, skipped, RecoveryExact)
	return &ast.InvalidStatement{
		Token:   start,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			Reported:     true,
			DiagnosticID: compilerdiagnostics.UnattachedAttribute,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

// parseUnknownAttribute rejects unregistered attributes through the canonical
// attribute diagnostic path while consuming only that attribute's optional
// argument list. This preserves the following declaration for independent
// parsing and keeps local runtime @call expressions unchanged.
//
// Rules:
//   - rules/foundations/attributes.md — "Closed attribute set"
//   - rules/foundations/attributes.md — "Attribute attachment"
//   - rules/foundations/attributes.md — "Diagnostics", attribute.unknown
func (p *Parser) parseUnknownAttribute() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextAttribute)()
	attributeToken := p.curToken
	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	nameToken := p.curToken
	message := fmt.Sprintf("unknown attribute @%s", nameToken.Lexeme)
	p.addDiagnostic(
		compilerdiagnostics.UnknownAttribute,
		attributeToken,
		nil,
		&nameToken,
		"%s at %d:%d",
		message,
		attributeToken.Line,
		attributeToken.Column,
	)
	end := nameToken
	if p.peekToken.Type == lexer.LPAREN {
		recovery := p.consumeAttributeArguments()
		end = recovery.End
	}
	return &ast.InvalidStatement{
		Token:   attributeToken,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			Reported:     true,
			DiagnosticID: compilerdiagnostics.UnknownAttribute,
			Message:      message,
			Start:        attributeToken,
			End:          end,
		},
	}
}

// parseTestDeclaration parses and retains the canonical top-level source-test
// form. The contextual spelling remains IDENT outside this declaration shape.
//
// Rules:
//   - rules/foundations/grammar.md — TestDeclaration production
//   - rules/tooling/testing.md — §5.1 "Canonical form"
//   - rules/tooling/testing.md — §42.1 "Parser"
func (p *Parser) parseTestDeclaration() *ast.TestDeclaration {
	defer p.withRecoveryContext(RecoveryContextTest)()
	declaration := &ast.TestDeclaration{Token: p.curToken}
	if p.peekToken.Type != lexer.STRING {
		unexpected := p.peekToken
		p.addDiagnostic(
			compilerdiagnostics.ParserInvalidTestDeclaration,
			unexpected,
			[]lexer.TokenType{lexer.STRING},
			&unexpected,
			"test declaration requires a string literal name at %d:%d",
			unexpected.Line,
			unexpected.Column,
		)
		declaration.Invalid = true
		if p.recoverTestBodyStart() {
			p.nextToken()
			declaration.Body = p.parseStatementBlock("test body")
		}
		return declaration
	}
	p.nextToken()
	declaration.Name = &ast.StringLiteral{
		Token: p.curToken,
		Value: trimStringQuotes(p.curToken.Lexeme),
	}

	if p.peekToken.Type == lexer.LPAREN {
		unexpected := p.peekToken
		p.addDiagnostic(
			compilerdiagnostics.ParserInvalidTestDeclaration,
			unexpected,
			nil,
			&unexpected,
			"test declarations cannot declare parameters at %d:%d",
			unexpected.Line,
			unexpected.Column,
		)
		declaration.Invalid = true
		p.nextToken()
		p.skipTestParameterList()
	}

	if p.peekToken.Type != lexer.LBRACE {
		unexpected := p.peekToken
		p.addDiagnostic(
			compilerdiagnostics.ParserInvalidTestDeclaration,
			unexpected,
			[]lexer.TokenType{lexer.LBRACE},
			&unexpected,
			"test declarations cannot declare a source-visible return type at %d:%d",
			unexpected.Line,
			unexpected.Column,
		)
		declaration.Invalid = true
		if !p.recoverTestBodyStart() {
			return declaration
		}
	}
	p.nextToken()
	if p.curToken.Type != lexer.LBRACE {
		return declaration
	}
	declaration.Body = p.parseStatementBlock("test body")
	return declaration
}

// parseNestedTestDeclaration rejects a declaration-shaped test inside an
// executable block while consuming its owned name and body for recovery.
//
// Rules:
//   - rules/tooling/testing.md — §5.3 "Top-level only"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) parseNestedTestDeclaration() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextTest)()
	start := p.curToken
	p.addDiagnostic(
		compilerdiagnostics.ParserMisplacedKeyword,
		start,
		nil,
		&start,
		"test declarations are only valid at module level at %d:%d",
		start.Line,
		start.Column,
	)
	p.nextToken()
	if p.peekToken.Type == lexer.LBRACE {
		p.nextToken()
		p.parseStatementBlock("nested test body")
	}
	return &ast.InvalidStatement{Token: start, Message: "test declaration is not at module level", Recovery: &ast.RecoveryInfo{Reported: true}}
}

// parseSemicolonStatement rejects the reserved separator while retaining one
// exact invalid node, allowing a following same-line statement to be parsed.
//
// Rules:
//   - rules/foundations/lexical_structure.md — "4. Newlines and statements"
//   - rules/foundations/grammar.md — "Statement termination"
//   - rules/compiler/parser_recovery.md — "Recovery goals"
func (p *Parser) parseSemicolonStatement() ast.Statement {
	token := p.curToken
	message := fmt.Sprintf("semicolon is not used as a statement terminator in Sec at %d:%d", token.Line, token.Column)
	p.addDiagnostic(
		compilerdiagnostics.ParserReservedSyntax,
		token,
		nil,
		&token,
		"%s",
		message,
	)
	recovery := p.recordSkippedRecovery(token, token, 1, RecoveryExact)
	return &ast.InvalidStatement{
		Token:   token,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			Reported:     true,
			DiagnosticID: compilerdiagnostics.ParserReservedSyntax,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

func (p *Parser) parseLoopControlStatement(continuing bool) ast.Statement {
	token := p.curToken
	if p.peekToken.Type == lexer.IDENT && p.peekToken.Line == token.Line {
		label := p.peekToken
		keyword := "break"
		if continuing {
			keyword = "continue"
		}
		p.addError("labeled %s is not part of Sec 0.1; remove label %s at %d:%d", keyword, label.Lexeme, label.Line, label.Column)
		p.nextToken()
		return &ast.InvalidStatement{Token: token}
	}
	// rules/control-flow/flowcontrol_while.md — §26 "No loop expression value":
	// break and continue do not carry values. The value is consumed so the
	// loop-control statement itself is retained for flow analysis.
	if p.peekToken.Line == token.Line && p.peekToken.Type != lexer.RBRACE && p.isExpressionStart(p.peekToken.Type) {
		value := p.peekToken
		p.addError("%s does not carry a value in Sec 0.1; assign the value to a variable before the loop exits at %d:%d", token.Lexeme, value.Line, value.Column)
		p.nextToken()
		p.parseExpression(LOWEST)
	}
	if continuing {
		return &ast.ContinueStatement{Token: token}
	}
	return &ast.BreakStatement{Token: token}
}

func (p *Parser) parseUnsupportedDoWhileStatement() ast.Statement {
	stmt := &ast.InvalidStatement{Token: p.curToken}
	p.addError("do ... while is not part of Sec 0.1; execute the first iteration explicitly at %d:%d", p.curToken.Line, p.curToken.Column)

	// The caller has established that the contextual `do` is followed by a
	// block. Consume both the unsupported body and its trailing condition so
	// later statements remain available to parser recovery and LSP analysis.
	p.nextToken()
	p.parseStatementBlock("unsupported do-while body")
	if p.peekToken.Type != lexer.WHILE {
		return stmt
	}
	p.nextToken()
	if p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF ||
		(p.peekToken.Line > p.curToken.Line && p.isReturnTerminatorToken(p.peekToken)) {
		return stmt
	}
	p.nextToken()
	p.parseExpression(LOWEST)
	return stmt
}

func (p *Parser) parseUnsupportedFreeStatement() ast.Statement {
	stmt := &ast.InvalidStatement{
		Token:   p.curToken,
		Message: "free is a lifecycle member and is only valid inside an impl block",
	}
	if p.peekToken.Type == lexer.LBRACE {
		p.nextToken()
		p.skipCurrentBlock()
		return stmt
	}
	p.skipInvalidImplMember()
	return stmt
}

// tokenAfterPeek returns the type of the token following peekToken without
// consuming input or retaining diagnostics produced while looking ahead.
func (p *Parser) tokenAfterPeek() lexer.TokenType {
	curToken := p.curToken
	peekToken := p.peekToken
	lexerState := p.l.Snapshot()
	errorCount := len(p.errors)
	warningCount := len(p.warnings)

	p.nextToken()
	next := p.peekToken.Type

	p.curToken = curToken
	p.peekToken = peekToken
	p.l.Restore(lexerState)
	p.rollbackErrors(errorCount)
	p.warnings = p.warnings[:warningCount]
	return next
}

// parseUnsupportedLoopLabel rejects a loop label such as `outer:` before while
// or for, then parses the labeled loop itself so its body is retained instead
// of cascading through typed-declaration recovery.
//
// Rules:
//   - rules/control-flow/flowcontrol_while.md — §16 "No labeled loop control in Sec 0.1", §27 "Parser requirements"
//   - rules/control-flow/flowcontrol_for.md — §40 "Unsupported forms"
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func (p *Parser) parseUnsupportedLoopLabel() ast.Statement {
	label := p.curToken
	p.addError("labeled loops are not supported in Sec 0.1; remove label %s at %d:%d", label.Lexeme, label.Line, label.Column)
	p.nextToken()
	p.nextToken()
	return p.parseStatement()
}

func (p *Parser) looksLikeTypedVariableDeclaration() bool {
	if !p.isTypeNameToken(p.curToken.Type) || (p.peekToken.Type != lexer.LT && p.peekToken.Type != lexer.LBRACKET && p.peekToken.Type != lexer.LPAREN) {
		return false
	}

	curToken := p.curToken
	peekToken := p.peekToken
	lexerState := p.l.Snapshot()
	errorCount := len(p.errors)
	warningCount := len(p.warnings)

	_ = p.parseTypeReference()
	ok := p.peekToken.Type == lexer.MUT || p.peekToken.Type == lexer.COLON || p.looksLikeTypedVariableGroupAfterParsedType()

	p.curToken = curToken
	p.peekToken = peekToken
	p.l.Restore(lexerState)
	p.rollbackErrors(errorCount)
	p.warnings = p.warnings[:warningCount]

	return ok
}

// looksLikeTypedVariableGroupAfterParsedType requires the named initializer
// that distinguishes a declaration group from an ordinary multiline call.
// Newlines alone are not evidence of declaration intent.
// Rules: rules/foundations/grammar.md — §§41,46; rules/tooling/formatter.md — §5(5).
func (p *Parser) looksLikeTypedVariableGroupAfterParsedType() bool {
	if p.peekToken.Type != lexer.LPAREN {
		return false
	}

	curToken := p.curToken
	peekToken := p.peekToken
	lexerState := p.l.Snapshot()
	errorCount := len(p.errors)
	warningCount := len(p.warnings)

	p.nextToken()
	if p.peekToken.Type == lexer.COMMENT {
		p.nextToken()
	}
	ok := p.peekToken.Type == lexer.IDENT
	if ok {

		p.nextToken()
		ok = p.peekToken.Type == lexer.DECLARE
	}

	p.curToken = curToken
	p.peekToken = peekToken
	p.l.Restore(lexerState)
	p.rollbackErrors(errorCount)
	p.warnings = p.warnings[:warningCount]

	return ok
}

func (p *Parser) parseDiscardStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDiscard)()
	stmt := &ast.DiscardStatement{Token: p.curToken}
	if p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF {
		p.addError("discard requires expression at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return stmt
	}
	p.nextToken()
	stmt.Value = p.parseExpression(LOWEST)
	if ident, ok := stmt.Value.(*ast.Identifier); ok {
		stmt.Name = ident
	}
	return stmt
}

// parseAssertStatement parses the two Sec 0.1 assertion forms and rejects
// function-call spelling, a missing message comma, and dynamic messages.
//
// Rules:
//   - rules/errors/panic.md — § 15.1 "Canonical syntax"
//   - rules/errors/panic.md — § 15.4 "Messages"
func (p *Parser) parseAssertStatement() ast.Statement {
	stmt := &ast.AssertStatement{Token: p.curToken}
	if p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF ||
		(p.peekToken.Line > p.curToken.Line && p.isReturnTerminatorToken(p.peekToken)) {
		p.addAssertDiagnostic(compilerdiagnostics.ParserAssertMissingCondition, p.peekToken,
			"write the bool condition that must hold, for example `assert count > 0`",
			"assert requires a condition at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return stmt
	}

	functionLike := p.peekToken.Type == lexer.LPAREN &&
		p.peekToken.Line == p.curToken.Line &&
		p.peekToken.Column == p.curToken.Column+len(p.curToken.Lexeme)
	if functionLike {
		p.addAssertDiagnostic(compilerdiagnostics.ParserFunctionLikeAssert, p.curToken,
			"assert is a statement, not a function: write `assert condition` or `assert condition, \"message\"` without the call parentheses",
			"function-like assert(...) is not valid; write assert condition at %d:%d", p.curToken.Line, p.curToken.Column)
	}

	p.nextToken()
	previousConditionContext := p.conditionContext
	p.conditionContext = "assert"
	stmt.Condition = p.parseExpression(LOWEST)
	p.conditionContext = previousConditionContext
	if stmt.Condition != nil && p.peekToken.Type == lexer.ASSIGN {
		// diagnostics.md § 23(5): assert takes a bool condition.
		stmt.Condition = p.assignmentConditionPlaceholder(stmt.Condition)
		p.reportAssignmentInCondition("assert", p.peekToken, nil)
		p.skipAssignmentConditionRest(lexer.COMMA)
	}
	if stmt.Condition == nil {
		p.addAssertDiagnostic(compilerdiagnostics.ParserAssertMissingCondition, p.curToken,
			"write the bool condition that must hold, for example `assert count > 0`",
			"assert requires a condition at %d:%d", p.curToken.Line, p.curToken.Column)
		return stmt
	}

	if p.peekToken.Type == lexer.COMMA {
		p.nextToken()
		if p.peekToken.Type != lexer.STRING {
			p.addAssertDiagnostic(compilerdiagnostics.ParserAssertMessageNotLiteral, p.peekToken,
				"an assertion message is static diagnostic metadata: use a string literal such as `\"count must be positive\"`; Sec 0.1 builds no dynamic assertion messages",
				"assert message must be a string literal at %d:%d", p.peekToken.Line, p.peekToken.Column)
			if p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
				p.nextToken()
				p.parseExpression(LOWEST)
			}
			return stmt
		}
		p.nextToken()
		stmt.Message = &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}
		return stmt
	}

	if p.peekToken.Type == lexer.STRING && p.peekToken.Line == p.curToken.Line {
		p.addAssertDiagnostic(compilerdiagnostics.ParserAssertMessageSeparator, p.peekToken,
			"separate the condition from its message with a comma: `assert condition, \"message\"`",
			"assert message requires ',' before the string literal at %d:%d", p.peekToken.Line, p.peekToken.Column)
		p.nextToken()
	}
	return stmt
}

// addAssertDiagnostic reports an assertion syntax error with its stable
// identity and a mentor help that names the canonical form, keeping the
// established message text.
//
// Rules:
//   - rules/errors/panic.md — § 15.1 "Canonical syntax", § 28(1)–(4) mentor diagnostics
func (p *Parser) addAssertDiagnostic(id string, token lexer.Token, help string, format string, args ...any) {
	before := len(p.diagnostics)
	p.addDiagnostic(id, token, nil, &token, format, args...)
	if len(p.diagnostics) > before {
		p.diagnostics[len(p.diagnostics)-1].Help = help
	}
}

// parsePanicStatement parses the canonical Sec 0.1 statement forms `panic`
// and `panic "message"`. A present payload is static diagnostic metadata
// rather than an arbitrary expression, and call-like panic(...) spelling is
// rejected.
//
// Rules:
//   - rules/errors/panic.md — § 17 "Explicit panic"
func (p *Parser) parsePanicStatement() ast.Statement {
	stmt := &ast.PanicStatement{Token: p.curToken}
	if p.peekToken.Type == lexer.LPAREN {
		p.addError("function-like panic(...) is not valid; write panic or panic \"message\" at %d:%d", p.curToken.Line, p.curToken.Column)
		p.nextToken()
		if p.peekToken.Type == lexer.STRING {
			p.nextToken()
			stmt.Message = &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}
		}
		if p.peekToken.Type == lexer.RPAREN {
			p.nextToken()
		}
		return stmt
	}

	if p.peekToken.Type == lexer.STRING && p.peekToken.Line == p.curToken.Line {
		p.nextToken()
		stmt.Message = &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}
		return stmt
	}

	if p.peekToken.Line > p.curToken.Line || p.peekToken.Type == lexer.RBRACE ||
		p.peekToken.Type == lexer.EOF || p.peekToken.Type == lexer.SEMICOLON ||
		p.peekToken.Type == lexer.COMMENT {
		return stmt
	}

	p.addError("panic message, when present, must be a string literal at %d:%d", p.peekToken.Line, p.peekToken.Column)
	if p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		p.parseExpression(LOWEST)
	}
	return stmt
}

// parseUnreachableStatement retains Sec's payload-free checked unreachable as
// a dedicated statement. The spelling remains an identifier outside this
// exact statement context because lexical_structure.md does not reserve it as
// a hard keyword.
//
// Rules:
//   - rules/errors/panic.md — § 16(1) "Checked unreachable"
//   - rules/foundations/lexical_structure.md — § 7.1 "General language keywords"
func (p *Parser) parseUnreachableStatement() ast.Statement {
	return &ast.UnreachableStatement{Token: p.curToken}
}

// isCheckedUnreachableStatement distinguishes the canonical bare statement
// from ordinary identifier uses such as a declaration, call, or expression.
//
// Rules:
//   - rules/errors/panic.md — § 16(1) "Checked unreachable"
//   - rules/foundations/lexical_structure.md — § 7.1 "General language keywords"
func (p *Parser) isCheckedUnreachableStatement() bool {
	if p.curToken.Type != lexer.IDENT || p.curToken.Lexeme != contextualUnreachable {
		return false
	}
	if p.peekToken.Line > p.curToken.Line {
		return true
	}
	switch p.peekToken.Type {
	case lexer.COMMENT, lexer.SEMICOLON, lexer.RBRACE, lexer.EOF:
		return true
	default:
		return false
	}
}

func (p *Parser) parseDetachStatement() ast.Statement {
	stmt := &ast.DetachStatement{Token: p.curToken}
	if p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF {
		p.addError("detach requires task or thread handle at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return stmt
	}
	p.nextToken()
	stmt.Value = p.parseExpression(LOWEST)
	if p.peekToken.Type == lexer.DISCARD {
		p.nextToken()
		stmt.DiscardResult = true
		stmt.DiscardToken = p.curToken
	}
	return stmt
}

// parseJoinStatement parses `join worker`. `join` is a contextual spelling:
// only a name following it on the same line makes a join statement, so
// `join(x)` or `join = 1` stay ordinary expressions.
//
// Rules:
//   - rules/foundations/grammar.md — § 61A "Join statement"
//   - rules/concurrency/threads.md — § 34 "Join semantics"
func (p *Parser) parseJoinStatement() ast.Statement {
	stmt := &ast.JoinStatement{Token: p.curToken}
	p.nextToken()
	stmt.Value = p.parseExpression(LOWEST)
	return stmt
}

func (p *Parser) parseDeferStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDefer)()
	stmt := &ast.DeferStatement{Token: p.curToken}
	if p.peekToken.Type != lexer.LBRACE {
		p.addError("defer requires a block at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return stmt
	}
	p.nextToken()
	stmt.Body = p.parseStatementBlock("defer body")
	return stmt
}

func (p *Parser) parseCompilerDirective() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDirective)()
	if p.peekToken.Type != lexer.IDENT {
		p.addError("expected compiler directive name after '#' at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}

	hashToken := p.curToken
	p.nextToken()
	switch p.curToken.Lexeme {
	case contextualTarget:
		return p.parseTargetDirective(hashToken)
	default:
		p.addError("unknown compiler directive #%s at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
		return nil
	}
}

func (p *Parser) parseMatchStatement() ast.Statement {
	// A match statement that ends a value-producing block is that block's
	// contextual value, so its arms keep the result position.
	// Rules: rules/foundations/grammar.md — § 56(2), § 57 "Match statement".
	p.nextMatchIsStatement = !p.blockAllowsFinalValue
	expr := p.parseMatchExpression()
	if expr == nil {
		return nil
	}
	return &ast.MatchStatement{Token: expr.Token, Match: expr}
}

// parseIfStatement retains an explicit invalid condition when the consequence
// block starts immediately after if. The valid consequence and any following
// else branch remain attached to the recovered statement.
//
// Rules:
//   - rules/foundations/grammar.md — IfStatement
//   - rules/compiler/parser_recovery.md — "If recovery", "Missing condition"
//
// currentTokenClosesGroup reports that the current token is the `)` of the
// grouped expression opened at open. A condition that merely begins with `(`
// and ends with `)` is not one group: `(a) == f(b)` ends in a call's delimiter.
func (p *Parser) currentTokenClosesGroup(open lexer.Token) bool {
	return p.curToken.Type == lexer.RPAREN &&
		p.lastGroupOpen.ByteStart == open.ByteStart &&
		p.lastGroupClose.ByteStart == p.curToken.ByteStart
}

func (p *Parser) parseIfStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextIf)()
	stmt := &ast.IfStatement{Token: p.curToken}

	if p.peekToken.Type == lexer.LBRACE {
		missing := p.peekToken
		message := fmt.Sprintf("if statement missing condition at %d:%d", missing.Line, missing.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, missing, nil, &missing, "%s", message)
		stmt.Condition = p.invalidExpression(missing, message, compilerdiagnostics.ParserInvalidExpression)
		p.nextToken()
		stmt.Consequence = p.parseStatementBlock("if body")
	} else {
		parenthesized := p.peekToken.Type == lexer.LPAREN
		p.nextToken()
		if parenthesized {
			stmt.ConditionOpen = p.curToken
		}
		previousStopBeforeBrace := p.stopBeforeBrace
		previousConditionContext := p.conditionContext
		p.stopBeforeBrace = true
		p.conditionContext = "if"
		stmt.Condition = p.parseExpression(LOWEST)
		p.stopBeforeBrace = previousStopBeforeBrace
		p.conditionContext = previousConditionContext
		if stmt.Condition == nil {
			return nil
		}
		// MD-006 § 7.17: the positive Option binding is valid only as the
		// complete if condition; elsewhere Sema reports it.
		if binding, ok := stmt.Condition.(*ast.OptionBindingTestExpression); ok && !binding.Negated && binding.Group == nil {
			stmt.Condition = binding.Subject
			stmt.OptionBinding = &ast.OptionIfBinding{Token: binding.SomeToken, Subject: binding.Subject, Binding: binding.Binding}
		}
		if parenthesized && p.currentTokenClosesGroup(stmt.ConditionOpen) {
			stmt.ConditionClose = p.curToken
		}

		if p.peekToken.Type == lexer.DECLARE {
			stmt.Condition = p.recoverConditionBindingDeclaration(stmt.Condition, "if")
			if p.curToken.Type != lexer.LBRACE {
				return stmt
			}
			stmt.Consequence = p.parseStatementBlock("if body")
		} else if p.peekToken.Type == lexer.ASSIGN {
			stmt.Condition = p.assignmentConditionPlaceholder(stmt.Condition)
			if !p.recoverAssignmentInCondition("if") {
				return stmt
			}
			stmt.Consequence = p.parseStatementBlock("if body")
		} else if p.peekToken.Type != lexer.LBRACE {
			recovered, found := p.recoverConditionBodyBrace("if", stmt.Condition)
			if !found {
				p.addError("expected '{' after if condition at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return stmt
			}
			stmt.Condition = recovered
			stmt.Consequence = p.parseStatementBlock("if body")
		} else {
			p.nextToken()
			stmt.Consequence = p.parseStatementBlock("if body")
		}
	}
	if stmt.Consequence == nil {
		return nil
	}

	if p.peekToken.Type != lexer.ELSE {
		return stmt
	}

	p.nextToken()
	switch p.peekToken.Type {
	case lexer.IF:
		p.nextToken()
		elseIf := p.parseIfStatement()
		if elseIf == nil {
			return nil
		}
		elseIfStmt := elseIf.(*ast.IfStatement)
		stmt.Alternative = &ast.BlockStatement{
			Token:      elseIfStmt.Token,
			Statements: []ast.Statement{elseIf},
		}
	case lexer.LBRACE:
		p.nextToken()
		stmt.Alternative = p.parseStatementBlock("else body")
		if stmt.Alternative == nil {
			return nil
		}
	default:
		p.addError("expected 'if' or '{' after else at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}

	return stmt
}

// parseIsExpression parses the contextual `is` state tests as ordinary
// expressions at the non-chainable equality level, without reserving
// is/not/available/empty globally: ownership availability, Option None,
// union and Option variant tests, the union empty-state test, the raw
// pointer null test, and the positive Option binding `is Some(binding)`.
// `is not` negates every non-binding test. A union payload
// pattern is rejected with the focused match-only diagnostic.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.1–7.12, 7.17–7.24
//   - rules/foundations/operators.md — "State tests with is"
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests" and §13 "No pattern binding in if"
//   - rules/control-flow/flowcontrol_while.md — §8 "`is` state tests"
//   - rules/declarations/unions.md — §8.1 "Active variant test", §8.2 "Empty-state test"
//   - rules/memory/ownership.md — §21 "is available and is not available"
func (p *Parser) parseIsExpression(subject ast.Expression) ast.Expression {
	isToken := p.curToken
	negated := false
	if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualNot {
		p.nextToken()
		negated = true
	}
	if p.peekToken.Type == lexer.NULL {
		// rules/platform/ffi.md §11; MD-024 §5.3: `is null` and `is not null`
		// are the exact symmetric raw-pointer tests.
		p.nextToken()
		return &ast.NullTestExpression{Token: isToken, Subject: subject, NullToken: p.curToken, Negated: negated}
	}
	if p.peekToken.Type != lexer.IDENT {
		p.addError("is test expects a union variant, empty, None, Some, available, or null at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return subject
	}
	switch p.peekToken.Lexeme {
	case contextualAvailable:
		p.nextToken()
		return &ast.AvailabilityExpression{Token: isToken, Place: subject, Negated: negated}
	case contextualNone:
		return p.finishOptionAbsenceIfCondition(subject, isToken, negated)
	case contextualSome:
		p.nextToken()
		someToken := p.curToken
		if p.peekToken.Type != lexer.LPAREN {
			return &ast.StateTestExpression{Token: isToken, Subject: subject, Variant: &ast.Identifier{Token: someToken, Value: someToken.Lexeme}, Negated: negated}
		}
		p.nextToken()
		if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme == "_" {
			p.addError("Option Some test must bind an identifier at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return subject
		}
		p.nextToken()
		binding := &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
		if p.peekToken.Type != lexer.RPAREN {
			p.addError("Option Some binding expects ')' at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return subject
		}
		p.nextToken()
		test := &ast.OptionBindingTestExpression{Token: isToken, Subject: subject, SomeToken: someToken, Binding: binding, Negated: negated}
		if negated {
			p.reportNegatedOptionBinding(test)
		}
		return test
	case contextualEmpty:
		p.nextToken()
		return &ast.StateTestExpression{Token: isToken, Subject: subject, Empty: true, Negated: negated}
	default:
		p.nextToken()
		test := &ast.StateTestExpression{Token: isToken, Subject: subject, Variant: &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}, Negated: negated}
		if p.peekToken.Type == lexer.DOT {
			p.nextToken()
			if p.peekToken.Type != lexer.IDENT {
				p.addError("expected variant name after '.' in is test at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return subject
			}
			p.nextToken()
			test.Owner = test.Variant
			test.Variant = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
		}
		if p.peekToken.Type == lexer.LPAREN {
			p.reportConditionPatternBinding(test.Variant.Token, p.stateTestContext())
			p.nextToken()
			p.skipConditionPatternPayload()
			return subject
		}
		return test
	}
}

// reportNegatedOptionBinding rejects a binding on the path where the value is
// known not to be Some: there is no payload to bind. The binding is never
// deleted silently, because it records explicit programmer intent.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md — §§ 7.21–7.25
//   - rules/corrections/applied/if-errorhandling-correction-20260824.md — "Negative binding is invalid"
func (p *Parser) reportNegatedOptionBinding(test *ast.OptionBindingTestExpression) {
	test.Rejected = true
	binding := test.Binding.Value
	p.addDiagnostic(compilerdiagnostics.ParserInvalidPattern, test.SomeToken, nil, nil,
		"negative Option binding is invalid; use match: %s cannot be bound because the value is not Some on this path and has no Some payload; write `is not Some` when no payload is needed, or test `is Some(%s)` positively at %d:%d",
		binding, binding, test.SomeToken.Line, test.SomeToken.Column)
}

// stateTestContext names the condition whose expression is being parsed for
// focused pattern-binding diagnostics.
func (p *Parser) stateTestContext() string {
	if p.conditionContext != "" {
		return p.conditionContext
	}
	return "an is"
}

// recoverConditionBindingDeclaration rejects the declaration-shaped pattern
// binding `Pattern := value` in an if or while condition. The condition is
// replaced by an invalid expression so Sema does not report the pattern's
// names as undefined, and parsing resumes at the body brace.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §13 "No pattern binding in `if`"
//   - rules/control-flow/flowcontrol_while.md — §8 "`is` state tests"
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func (p *Parser) recoverConditionBindingDeclaration(condition ast.Expression, context string) ast.Expression {
	token := expressionToken(condition)
	if token.Type == "" {
		token = p.peekToken
	}
	p.reportConditionPatternBinding(token, context)
	message := fmt.Sprintf("pattern binding is not allowed in %s condition; use match", context)
	invalid := p.invalidExpression(token, message, compilerdiagnostics.ParserInvalidPattern)
	p.nextToken()
	p.skipUntilBlockStart()
	invalid.Recovery.End = p.curToken
	return invalid
}

// reportConditionPatternBinding rejects payload binding or destructuring in an
// if or while condition and directs the programmer to match.
//
// Rules:
//   - rules/control-flow/flowcontrol_if.md — §13 "No pattern binding in `if`", §28 "Required diagnostics"
//   - rules/control-flow/flowcontrol_while.md — §8 "`is` state tests", §30 "Required diagnostics"
//   - rules/compiler/parser_recovery.md — "Parser diagnostic IDs": P2009 parser.invalid-pattern
func (p *Parser) reportConditionPatternBinding(token lexer.Token, context string) {
	p.addDiagnostic(compilerdiagnostics.ParserInvalidPattern, token, nil, &token,
		"pattern binding is not allowed in %s condition; use match at %d:%d", context, token.Line, token.Column)
}

// finishOptionAbsenceIfCondition constructs the existing bool-valued Option
// match after the contextual `is` token has already been consumed.
//
// Rules:
//   - rules/errors/errorhandling.md — §28 "if tests for Option"
//   - rules/control-flow/flowcontrol_if.md — §12 "State tests"
func (p *Parser) finishOptionAbsenceIfCondition(subject ast.Expression, isToken lexer.Token, negated bool) ast.Expression {
	p.nextToken()
	noneToken := p.curToken
	trueToken := isToken
	trueToken.Type, trueToken.Lexeme = lexer.TRUE, "true"
	falseToken := isToken
	falseToken.Type, falseToken.Lexeme = lexer.FALSE, "false"
	noneResult, fallbackResult := true, false
	if negated {
		noneResult, fallbackResult = false, true
	}
	return &ast.MatchExpression{
		Token:                isToken,
		Subject:              subject,
		OptionAbsenceTest:    true,
		OptionAbsenceNegated: negated,
		Arms: []*ast.MatchArm{
			{
				Token: noneToken,
				Pattern: &ast.MatchPattern{
					Token: noneToken, Kind: ast.MatchPatternVariant,
					Name: contextualNone, NameToken: noneToken,
				},
				Body: &ast.BooleanLiteral{Token: trueToken, Value: noneResult},
			},
			{
				Token: isToken,
				Pattern: &ast.MatchPattern{
					Token: isToken, Kind: ast.MatchPatternCatchAll, Name: "_",
				},
				Body: &ast.BooleanLiteral{Token: falseToken, Value: fallbackResult},
			},
		},
	}
}

func (p *Parser) parseForStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextFor)()
	stmt := &ast.ForStatement{Token: p.curToken}

	if p.peekToken.Type == lexer.LBRACE {
		p.nextToken()
		stmt.Body = p.parseStatementBlock("for body")
		return stmt
	}

	p.nextToken()
	if p.curToken.Type == lexer.CONSUME_ARROW {
		p.rejectConsumingForHeader(p.curToken)
		p.nextToken()
	}
	errorsBefore := len(p.errors)
	first, ok := p.parseForBinding()
	if !ok && len(p.errors) > errorsBefore {
		p.skipMalformedForHeader(stmt)
		return stmt
	}
	if !ok {
		if p.curToken.Type == lexer.NEW {
			p.reportNewKeywordName(p.curToken, "a loop binding name")
		} else {
			p.addError("for loop requires an iterable expression at %d:%d", p.curToken.Line, p.curToken.Column)
		}
		p.skipMalformedForHeader(stmt)
		return stmt
	}
	stmt.Bindings = append(stmt.Bindings, first)

	for p.peekToken.Type == lexer.COMMA {
		p.nextToken()
		p.nextToken()
		errorsBefore := len(p.errors)
		next, ok := p.parseForBinding()
		if !ok && len(p.errors) > errorsBefore {
			p.skipMalformedForHeader(stmt)
			return stmt
		}
		if !ok {
			if p.curToken.Type == lexer.NEW {
				p.reportNewKeywordName(p.curToken, "a loop binding name")
				p.skipMalformedForHeader(stmt)
				return stmt
			}
			p.addError("expected loop binding after ',' at %d:%d", p.curToken.Line, p.curToken.Column)
			p.skipMalformedForHeader(stmt)
			return stmt
		}
		stmt.Bindings = append(stmt.Bindings, next)
	}

	if p.peekToken.Type == lexer.SEMICOLON || p.curToken.Type == lexer.SEMICOLON || p.peekToken.Type == lexer.DECLARE || p.peekToken.Type == lexer.ASSIGN {
		p.addError("C-style for loops are not supported; use a range or while at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipMalformedForHeader(stmt)
		return stmt
	}

	if p.peekToken.Type != lexer.IN {
		p.addError("condition-only for loops are not supported; use while at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipMalformedForHeader(stmt)
		return stmt
	}

	p.nextToken()
	if p.peekToken.Type == lexer.LBRACE || p.peekToken.Type == lexer.EOF {
		p.addError("for loop requires an iterable expression at %d:%d", p.peekToken.Line, p.peekToken.Column)
		p.skipMalformedForHeader(stmt)
		return stmt
	}

	p.nextToken()
	if p.curToken.Type == lexer.MOVE_ASSIGN || p.curToken.Type == lexer.IDENT && p.curToken.Lexeme == contextualMove && p.isExpressionStart(p.peekToken.Type) && p.peekToken.Type != lexer.LBRACE {
		p.rejectConsumingForHeader(p.curToken)
		p.nextToken()
	}
	previousStopBeforeBrace := p.stopBeforeBrace
	p.stopBeforeBrace = true
	stmt.Iterable = p.parseRangeOrExpression()
	p.stopBeforeBrace = previousStopBeforeBrace
	if stmt.Iterable == nil {
		p.skipMalformedForHeader(stmt)
		return stmt
	}

	if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualStep {
		p.nextToken()
		stmt.StepToken = p.curToken
		if p.peekToken.Type == lexer.LBRACE || p.peekToken.Type == lexer.EOF {
			p.addError("for range step requires an expression at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipMalformedForHeader(stmt)
			return stmt
		}
		p.nextToken()
		previousStopBeforeBrace = p.stopBeforeBrace
		p.stopBeforeBrace = true
		stmt.Step = p.parseExpression(LOWEST)
		p.stopBeforeBrace = previousStopBeforeBrace
		if stmt.Step == nil {
			p.skipMalformedForHeader(stmt)
			return stmt
		}
	}

	if p.peekToken.Type != lexer.LBRACE {
		p.addError("expected '{' after for iterable at %d:%d", p.peekToken.Line, p.peekToken.Column)
		p.skipMalformedForHeader(stmt)
		return stmt
	}
	p.nextToken()
	stmt.Body = p.parseStatementBlock("for body")

	return stmt
}

// parseWhileStatement retains an explicit invalid condition when the loop body
// starts immediately after while, preserving the body and its outer boundary.
// Non-binding `is` state tests are accepted in the condition, while payload
// binding and declaration-shaped patterns are rejected with match guidance.
//
// Rules:
//   - rules/foundations/grammar.md — WhileStatement
//   - rules/control-flow/flowcontrol_while.md — §8 "`is` state tests", §9 "No declarations in the header", §27 "Parser requirements"
//   - rules/compiler/parser_recovery.md — "While recovery", "Missing condition"
func (p *Parser) parseWhileStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextWhile)()
	stmt := &ast.WhileStatement{Token: p.curToken}

	if p.peekToken.Type == lexer.LBRACE {
		missing := p.peekToken
		message := fmt.Sprintf("while statement missing condition at %d:%d", missing.Line, missing.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, missing, nil, &missing, "%s", message)
		stmt.Condition = p.invalidExpression(missing, message, compilerdiagnostics.ParserInvalidExpression)
		p.nextToken()
		stmt.Body = p.parseStatementBlock("while body")
		return stmt
	}

	parenthesized := p.peekToken.Type == lexer.LPAREN
	p.nextToken()
	if parenthesized {
		stmt.ConditionOpen = p.curToken
	}
	if p.curToken.Type == lexer.LET || p.curToken.Type == lexer.REF || p.curToken.Type == lexer.STATIC ||
		(p.curToken.Type == lexer.IDENT && (p.peekToken.Type == lexer.MUT || p.peekToken.Type == lexer.COLON || p.looksLikeTypedVariableDeclaration())) {
		declaration := p.curToken
		p.addDiagnostic(
			compilerdiagnostics.ParserSyntaxError,
			declaration,
			nil,
			&declaration,
			"declaration is not allowed in while condition; declare the value before the loop at %d:%d",
			declaration.Line,
			declaration.Column,
		)
		p.skipUntilBlockStart()
		if p.curToken.Type == lexer.LBRACE {
			stmt.Body = p.parseStatementBlock("while body")
		}
		return stmt
	}
	previousStopBeforeBrace := p.stopBeforeBrace
	previousConditionContext := p.conditionContext
	p.stopBeforeBrace = true
	p.conditionContext = "while"
	stmt.Condition = p.parseExpression(LOWEST)
	p.stopBeforeBrace = previousStopBeforeBrace
	p.conditionContext = previousConditionContext
	if stmt.Condition == nil {
		return nil
	}
	// rules/control-flow/flowcontrol_while.md §8: a while condition never binds.
	if binding, ok := stmt.Condition.(*ast.OptionBindingTestExpression); ok && !binding.Negated {
		p.reportConditionPatternBinding(binding.SomeToken, "while")
		stmt.Condition = binding.Subject
	}
	if parenthesized && p.currentTokenClosesGroup(stmt.ConditionOpen) {
		stmt.ConditionClose = p.curToken
	}

	if p.peekToken.Type == lexer.DECLARE {
		stmt.Condition = p.recoverConditionBindingDeclaration(stmt.Condition, "while")
		if p.curToken.Type == lexer.LBRACE {
			stmt.Body = p.parseStatementBlock("while body")
		}
		return stmt
	}

	if p.peekToken.Type != lexer.LBRACE {
		if p.peekToken.Type == lexer.ASSIGN {
			stmt.Condition = p.assignmentConditionPlaceholder(stmt.Condition)
			if !p.recoverAssignmentInCondition("while") {
				return stmt
			}
			stmt.Body = p.parseStatementBlock("while body")
			return stmt
		}
		recovered, found := p.recoverConditionBodyBrace("while", stmt.Condition)
		if !found {
			p.addError("expected '{' after while condition at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return stmt
		}
		stmt.Condition = recovered
		stmt.Body = p.parseStatementBlock("while body")
		return stmt
	}
	p.nextToken()
	stmt.Body = p.parseStatementBlock("while body")
	if stmt.Body == nil {
		return nil
	}
	if p.peekToken.Type == lexer.ELSE {
		unsupported := p.peekToken
		p.addError("while ... else is not part of Sec 0.1; use explicit state after the loop at %d:%d", unsupported.Line, unsupported.Column)
		p.nextToken()
		if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			// Consume the unsupported branch so one invalid construct does not
			// turn its body into unrelated statements in the enclosing scope.
			p.parseStatementBlock("unsupported while else body")
		}
	}

	return stmt
}

// parseForBinding parses one loop binding position: a name, `ref name`,
// `ref mut name`, or the discard `_`. A reference mode on `_` is rejected
// because a discard binds nothing to borrow.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §4 "Loop bindings", §6 "Shared element iteration", §7 "Mutable element iteration", §9 "Discard bindings"
func (p *Parser) parseForBinding() (ast.ForBinding, bool) {
	defer p.withRecoveryContext(RecoveryContextFor)()
	switch p.curToken.Type {
	case lexer.IDENT:
		return ast.ForBinding{Token: p.curToken, Name: p.curToken.Lexeme}, true
	case lexer.UNDERSCORE:
		return ast.ForBinding{Token: p.curToken, Name: "_", Discard: true}, true
	case lexer.REF:
		modeToken := p.curToken
		mode := ast.ForBindingRef
		if p.peekToken.Type == lexer.MUT {
			p.nextToken()
			mode = ast.ForBindingRefMut
		}
		switch p.peekToken.Type {
		case lexer.IDENT:
			p.nextToken()
			return ast.ForBinding{Token: p.curToken, Name: p.curToken.Lexeme, Mode: mode, ModeToken: modeToken}, true
		case lexer.UNDERSCORE:
			p.nextToken()
			p.addError("a discard loop binding takes no %s mode; write _ at %d:%d", mode, modeToken.Line, modeToken.Column)
			return ast.ForBinding{Token: p.curToken, Name: "_", Discard: true}, true
		default:
			p.addError("expected loop binding name after %s at %d:%d", mode, p.peekToken.Line, p.peekToken.Column)
			return ast.ForBinding{}, false
		}
	default:
		return ast.ForBinding{}, false
	}
}

// rejectConsumingForHeader reports the consuming for forms that Sec 0.1 does
// not define: the `->` binding arrow and a `<-` or `move` iterable source. The
// rest of the header is then parsed normally so the loop body is retained.
//
// Rules:
//   - rules/control-flow/flowcontrol_for.md — §4 "Loop bindings", §36 "No consuming `for` in Sec 0.1", §40 "Unsupported forms"
func (p *Parser) rejectConsumingForHeader(token lexer.Token) {
	p.addError("consuming for iteration is not part of Sec 0.1; iterate with a plain, ref, or ref mut binding and use the collection's explicit owning operation to extract elements at %d:%d", token.Line, token.Column)
}

func (p *Parser) skipMalformedForHeader(stmt *ast.ForStatement) {
	start, end, skipped := p.curToken, p.curToken, 0
	delimiters := newDelimiterStack()
	for p.curToken.Type != lexer.EOF {
		if delimiters.empty() && p.curToken.Type == lexer.LBRACE {
			if skipped > 0 {
				p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
			}
			stmt.Body = p.parseStatementBlock("for body")
			return
		}
		if delimiters.empty() && p.curToken.Type == lexer.RBRACE {
			break
		}
		if !delimiters.canConsume(p.curToken.Type) {
			break
		}
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
		if delimiters.empty() && p.peekToken.Type == lexer.LBRACE {
			p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
			p.nextToken()
			stmt.Body = p.parseStatementBlock("for body")
			return
		}
		p.nextToken()
	}
	if skipped > 0 {
		p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
	} else {
		p.endRecoveryEpisode()
	}
}

// parseSwitchStatement parses switch clauses and retains their partial AST at
// EOF; the unterminated-body diagnostic still blocks ordinary code generation.
// Rules: rules/control-flow/flowcontrol_switch.md — switch statements;
// rules/compiler/parser_recovery.md — "Recovery goals", "Error blocks code generation".
func (p *Parser) parseSwitchStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextSwitch)()
	stmt := &ast.SwitchStatement{Token: p.curToken}

	if p.peekToken.Type != lexer.LBRACE {
		parenthesized := p.peekToken.Type == lexer.LPAREN
		p.nextToken()
		if parenthesized {
			stmt.SubjectOpen = p.curToken
		}
		previousStopBeforeBrace := p.stopBeforeBrace
		p.stopBeforeBrace = true
		stmt.Subject = p.parseExpression(LOWEST)
		p.stopBeforeBrace = previousStopBeforeBrace
		if stmt.Subject == nil {
			return nil
		}
		if parenthesized && p.currentTokenClosesGroup(stmt.SubjectOpen) {
			stmt.SubjectClose = p.curToken
		}
	}

	if p.peekToken.Type != lexer.LBRACE {
		p.addError("expected '{' after switch at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return stmt
	}
	p.nextToken()
	p.nextToken()
	p.switchDepth++
	defer func() { p.switchDepth-- }()

	for p.curToken.Type != lexer.EOF {
		if p.curToken.Type == lexer.RBRACE {
			// MD-132: a deeper-indented `}` followed by another case keeps
			// the outermost switch open instead of closing it early.
			if p.switchDepth == 1 && p.strayClosingBrace(stmt.Token, "switch", switchContinuesWith) {
				p.nextToken()
				continue
			}
			break
		}
		if p.curToken.Type == lexer.COMMENT {
			p.nextToken()
			continue
		}

		start := p.curToken
		switch {
		case p.curToken.Type == lexer.CASE:
			caseClause := p.parseSwitchCaseClause(false, stmt.Subject == nil)
			if caseClause != nil {
				stmt.Cases = append(stmt.Cases, caseClause)
			}
		case p.curToken.Type == lexer.DEFAULT:
			defaultClause := p.parseSwitchCaseClause(true, stmt.Subject == nil)
			if defaultClause != nil {
				if stmt.Default != nil {
					stmt.DuplicateDefaultTokens = append(stmt.DuplicateDefaultTokens, defaultClause.Token)
				} else {
					stmt.Default = defaultClause
				}
			}
			if p.curToken.Type != lexer.RBRACE && p.curToken.Type != lexer.EOF {
				stmt.DefaultNotFinalToken = p.curToken
			}
		default:
			p.addError("expected switch case or default at %d:%d", p.curToken.Line, p.curToken.Column)
			p.skipStatement()
			p.nextToken()
		}
		// A failed clause header must never be retried on the same token.
		// rules/compiler/parser_recovery.md — "Recovery invariants": "Progress".
		if p.curToken == start && p.curToken.Type != lexer.EOF {
			p.nextToken()
			p.recordSkippedRecovery(start, start, 1, RecoveryProbable)
		}
	}

	if p.curToken.Type == lexer.EOF {
		p.addError("unterminated switch body")
	}

	return stmt
}

// parseStatementInExpressionPosition rejects switch or while used where a
// value is required. The complete statement is skipped as one balanced region
// so value-shaped bodies do not cascade into statement errors, and an invalid
// expression keeps the enclosing construct.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §30 "Switch is not an expression"
//   - rules/control-flow/flowcontrol_switch.md — §40 "Required diagnostics": "switch is a statement and does not produce a value"
//   - rules/control-flow/flowcontrol_while.md — §26 "No loop expression value"
//   - rules/compiler/parser_recovery.md — "Parser diagnostic IDs": P2011 parser.misplaced-keyword
func (p *Parser) parseStatementInExpressionPosition() ast.Expression {
	start := p.curToken
	advice := "use match or assign from the switch cases"
	if start.Type == lexer.WHILE {
		advice = "use an explicit variable assigned inside the loop"
	}
	message := fmt.Sprintf("%s is a statement and does not produce a value; %s at %d:%d", start.Lexeme, advice, start.Line, start.Column)
	p.addDiagnostic(compilerdiagnostics.ParserMisplacedKeyword, start, nil, &start, "%s", message)
	invalid := p.invalidExpression(start, message, compilerdiagnostics.ParserMisplacedKeyword)
	recovery := p.skipUnsupportedConditionalExpression()
	invalid.Recovery.Start = recovery.Start
	invalid.Recovery.End = recovery.End
	invalid.Recovery.Skipped = recovery.Skipped
	return invalid
}

// parseSelectStatement preserves ordered branches and their partial bodies at EOF
// while retaining the syntax error that prevents code generation.
// Rules: rules/concurrency/select.md — "Core syntax";
// rules/compiler/parser_recovery.md — "Block recovery", "Compiler result".
func (p *Parser) parseSelectStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextSelect)()
	stmt := &ast.SelectStatement{Token: p.curToken}
	if !p.expectPeek(lexer.LBRACE) {
		return stmt
	}
	p.nextToken()

	for p.curToken.Type != lexer.RBRACE && p.curToken.Type != lexer.EOF {
		if p.curToken.Type == lexer.COMMENT {
			p.nextToken()
			continue
		}

		start := p.curToken
		branch := p.parseSelectBranch()
		// A failed branch header can return a partial node without consuming
		// its first token. Do not retry that same token indefinitely.
		// rules/compiler/parser_recovery.md — "Recovery goals".
		if p.curToken == start {
			p.nextToken()
			p.recordSkippedRecovery(start, start, 1, RecoveryProbable)
		}
		if branch != nil {
			if branch.Kind == ast.SelectDefaultBranch {
				if hasSelectDefault(stmt) {
					stmt.DuplicateDefaultTokens = append(stmt.DuplicateDefaultTokens, branch.Token)
				}
				if p.curToken.Type != lexer.RBRACE && p.curToken.Type != lexer.EOF {
					stmt.DefaultNotFinalToken = p.curToken
				}
			}
			if branch.Kind == ast.SelectTimeoutBranch && hasSelectDefault(stmt) {
				stmt.UnreachableTimeoutToken = branch.Token
			}
			stmt.Branches = append(stmt.Branches, branch)
			continue
		}

		p.skipSelectBranch()
	}

	if p.curToken.Type == lexer.EOF {
		p.addError("unterminated select body")
	}
	return stmt
}

func hasSelectDefault(stmt *ast.SelectStatement) bool {
	for _, branch := range stmt.Branches {
		if branch != nil && branch.Kind == ast.SelectDefaultBranch {
			return true
		}
	}
	return false
}

func (p *Parser) parseSelectBranch() *ast.SelectBranch {
	defer p.withRecoveryContext(RecoveryContextSelect)()
	branch := &ast.SelectBranch{Token: p.curToken, Kind: ast.SelectOperationBranch}

	switch p.curToken.Type {
	case lexer.DEFAULT:
		branch.Kind = ast.SelectDefaultBranch
		if !p.expectPeek(lexer.ARROW) {
			return branch
		}
	case lexer.AFTER:
		branch.Kind = ast.SelectTimeoutBranch
		p.nextToken()
		branch.Value = p.parseExpression(LOWEST)
		if branch.Value == nil {
			return branch
		}
		if !p.expectPeek(lexer.ARROW) {
			return branch
		}
	default:
		if p.curToken.Type == lexer.IDENT && p.curToken.Lexeme == contextualJoin && p.peekToken.Type == lexer.IDENT && p.peekToken.Line == p.curToken.Line {
			// grammar.md § 63: a selectable `join handle` branch.
			branch.Kind = ast.SelectJoinBranch
			p.nextToken()
			branch.Value = p.parseExpression(LOWEST)
			if branch.Value == nil || !p.expectPeek(lexer.ARROW) {
				return branch
			}
			break
		}
		if p.curToken.Type == lexer.IDENT && p.peekToken.Type == lexer.DECLARE {
			branch.Binding = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
			p.nextToken()
			p.nextToken()
		}
		branch.Value = p.parseExpression(LOWEST)
		if branch.Value == nil {
			return branch
		}
		if !p.expectPeek(lexer.ARROW) {
			return branch
		}
	}

	if !p.expectPeek(lexer.LBRACE) {
		return branch
	}
	branch.Body = p.parseStatementBlock("select branch")
	if branch.Body == nil {
		return branch
	}
	p.nextToken()
	return branch
}

func (p *Parser) skipSelectBranch() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 0
	delimiters := newDelimiterStack()
	for p.curToken.Type != lexer.EOF {
		if delimiters.empty() && (p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.DEFAULT || p.curToken.Type == lexer.AFTER || p.curToken.Type == lexer.IDENT || p.curToken.Type == lexer.AWAIT) {
			break
		}
		if !delimiters.canConsume(p.curToken.Type) {
			break
		}
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
		p.nextToken()
	}
	if skipped == 0 {
		p.endRecoveryEpisode()
		return RecoveryEvent{}
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

func (p *Parser) parseSwitchCaseClause(isDefault bool, subjectless bool) *ast.SwitchCase {
	defer p.withRecoveryContext(RecoveryContextSwitch)()
	clause := &ast.SwitchCase{Token: p.curToken, Default: isDefault}

	if isDefault {
		if p.peekToken.Type != lexer.COLON {
			p.addError("expected ':' after default at %d:%d", p.peekToken.Line, p.peekToken.Column)
			// Consume the default keyword before skipping: the clause skipper
			// stops at DEFAULT, so skipping from it would make no progress.
			// rules/compiler/parser_recovery.md — "Recovery invariants": "Progress".
			p.nextToken()
			p.skipSwitchClause()
			return clause
		}
		p.nextToken()
		clause.ColonToken = p.curToken
		p.nextToken()
		clause.Body = p.parseSwitchCaseBody()
		return clause
	}

	p.nextToken()
	for {
		item := p.parseSwitchCaseItem(subjectless)
		if item == nil {
			p.skipSwitchClause()
			return clause
		}
		clause.Items = append(clause.Items, item)

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			p.nextToken()
			continue
		case lexer.COLON:
			p.nextToken()
			clause.ColonToken = p.curToken
			p.nextToken()
			clause.Body = p.parseSwitchCaseBody()
			return clause
		case lexer.WHERE:
			return p.recoverSwitchCaseGuard(clause)
		default:
			if !subjectless && p.peekToken.Type == lexer.OR {
				p.addError("use ',' between switch case values; '||' creates a boolean expression at %d:%d", p.peekToken.Line, p.peekToken.Column)
				p.skipSwitchClause()
				return clause
			}
			p.addError("expected ',' or ':' after switch case item at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipSwitchClause()
			return clause
		}
	}
}

// recoverSwitchCaseGuard rejects a match-style `where` guard after a switch
// case item. The guard expression is consumed and the clause body is retained
// so later clauses and statements are parsed normally.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — §29 "No switch case guards"
//   - rules/control-flow/flowcontrol_switch.md — §40 "Required diagnostics": "switch case guards are not part of Sec 0.1"
//   - rules/compiler/parser_recovery.md — "Parser diagnostic IDs": P2011 parser.misplaced-keyword
func (p *Parser) recoverSwitchCaseGuard(clause *ast.SwitchCase) *ast.SwitchCase {
	p.nextToken()
	where := p.curToken
	p.addDiagnostic(compilerdiagnostics.ParserMisplacedKeyword, where, nil, &where,
		"switch case guards are not part of Sec 0.1; use a subjectless switch, if, or match at %d:%d", where.Line, where.Column)
	if p.peekToken.Type != lexer.COLON {
		p.nextToken()
		if p.parseExpression(LOWEST) == nil {
			p.skipSwitchClause()
			return clause
		}
	}
	if p.peekToken.Type != lexer.COLON {
		p.addError("expected ':' after switch case at %d:%d", p.peekToken.Line, p.peekToken.Column)
		p.nextToken()
		p.skipSwitchClause()
		return clause
	}
	p.nextToken()
	clause.ColonToken = p.curToken
	p.nextToken()
	clause.Body = p.parseSwitchCaseBody()
	return clause
}

// parseSwitchCaseBody parses the statements of one switch clause up to the next
// clause or the closing brace. A statement that fails to parse is replaced by an
// invalid-statement placeholder so the partial AST never contains nil nodes.
//
// Rules:
//   - rules/control-flow/flowcontrol_switch.md — switch case clauses
//   - rules/compiler/parser_recovery.md — "Recovery invariants", "Block recovery"
func (p *Parser) parseSwitchCaseBody() *ast.BlockStatement {
	defer p.withRecoveryContext(RecoveryContextSwitch)()
	block := &ast.BlockStatement{Token: p.curToken}
	for p.curToken.Type != lexer.RBRACE && p.curToken.Type != lexer.EOF && p.curToken.Type != lexer.CASE && p.curToken.Type != lexer.DEFAULT {
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF || p.peekToken.Type == lexer.CASE || p.peekToken.Type == lexer.DEFAULT) {
				p.nextToken()
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF || p.curToken.Type == lexer.CASE || p.curToken.Type == lexer.DEFAULT {
				break
			}
		}

		start := p.curToken
		diagnosticStart := len(p.diagnostics)
		stmt := p.parseStatement()
		if parsedStatementPresent(stmt) {
			block.Statements = append(block.Statements, stmt)
			p.attachDocumentation(documentation, stmt)
			p.endRecoveryEpisode()
			p.nextToken()
			continue
		}

		recovery := p.skipStatement()
		block.Statements = append(block.Statements, p.invalidStatement(start, diagnosticStart, recovery))
	}
	return block
}

func (p *Parser) skipSwitchClause() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 0
	delimiters := newDelimiterStack()
	for p.curToken.Type != lexer.EOF {
		if delimiters.empty() && (p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.CASE || p.curToken.Type == lexer.DEFAULT) {
			break
		}
		if !delimiters.canConsume(p.curToken.Type) {
			break
		}
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
		p.nextToken()
	}
	if skipped == 0 {
		p.endRecoveryEpisode()
		return RecoveryEvent{}
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

func (p *Parser) parseUnsafeStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextUnsafe)()
	stmt := &ast.UnsafeStatement{Token: p.curToken}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	stmt.Body = p.parseStatementBlock("unsafe body")
	if stmt.Body == nil {
		return nil
	}

	return stmt
}

func isSwitchClauseStart(token lexer.Token) bool {
	return token.Type == lexer.CASE || token.Type == lexer.DEFAULT
}

func expressionToken(expr ast.Expression) lexer.Token {
	switch expr := expr.(type) {
	case *ast.InvalidExpression:
		return expr.Token
	case *ast.Identifier:
		return expr.Token
	case *ast.IntegerLiteral:
		return expr.Token
	case *ast.FloatLiteral:
		return expr.Token
	case *ast.StringLiteral:
		return expr.Token
	case *ast.CharLiteral:
		return expr.Token
	case *ast.BooleanLiteral:
		return expr.Token
	case *ast.InterpolatedStringLiteral:
		return expr.Token
	case *ast.PrefixExpression:
		return expr.Token
	case *ast.InfixExpression:
		return expr.Token
	case *ast.AvailabilityExpression:
		return expr.Token
	case *ast.ConversionExpression:
		return expr.Token
	case *ast.CallExpression:
		return expr.Token
	case *ast.RuntimeCallExpression:
		return expr.Token
	case *ast.TryExpression:
		return expr.Token
	case *ast.MatchExpression:
		return expr.Token
	case *ast.SpreadExpression:
		return expr.Token
	case *ast.RangeExpression:
		return expr.Token
	case *ast.MemberExpression:
		return expr.Token
	case *ast.ArrayLiteral:
		return expr.Token
	case *ast.SetLiteral:
		return expr.Token
	case *ast.BlockExpression:
		return expr.Token
	case *ast.IndexExpression:
		return expr.Token
	case *ast.SliceExpression:
		return expr.Token
	case *ast.RefExpression:
		return expr.Token
	case *ast.StructLiteral:
		return expr.Token
	case *ast.CollectionLiteral:
		return expr.Token
	default:
		return lexer.Token{}
	}
}

func (p *Parser) parseUnexpectedElseStatement() ast.Statement {
	stmt := &ast.InvalidStatement{Token: p.curToken}
	unexpected := p.curToken
	p.addDiagnostic(
		compilerdiagnostics.ParserMisplacedKeyword,
		unexpected,
		nil,
		&unexpected,
		"else without matching if at %d:%d",
		unexpected.Line,
		unexpected.Column,
	)

	if p.peekToken.Type == lexer.LBRACE {
		p.nextToken()
		p.parseStatementBlock("else body")
	}

	return stmt
}

func (p *Parser) parseModuleStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextModule)()
	stmt := &ast.ModuleStatement{
		Token: p.curToken,
	}

	if !isPathSegmentToken(p.peekToken.Type) {
		p.addError("module declaration missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}
	p.nextToken()

	nameToken := p.curToken
	stmt.NameToken = nameToken
	stmt.Path = p.parseDottedPath()
	if strings.Contains(stmt.Path, ".") {
		p.addError("module declaration must contain one identifier, got %q at %d:%d", stmt.Path, nameToken.Line, nameToken.Column)
	}

	return stmt
}

func (p *Parser) parseTargetDirective(hashToken lexer.Token) ast.Statement {
	defer p.withRecoveryContext(RecoveryContextDirective)()
	stmt := &ast.TargetDirective{Token: hashToken}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}

	seen := map[string]bool{}
	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
		if !p.expectPeek(lexer.IDENT) {
			p.skipCompilerDirective()
			return nil
		}
		name := p.curToken.Lexeme
		if name != "os" && name != "arch" {
			p.addError("unknown #target argument %q at %d:%d", name, p.curToken.Line, p.curToken.Column)
			p.skipCompilerDirective()
			return nil
		}
		if seen[name] {
			p.addError("duplicate #target argument %q at %d:%d", name, p.curToken.Line, p.curToken.Column)
			p.skipCompilerDirective()
			return nil
		}
		seen[name] = true

		if !p.expectPeek(lexer.COLON) {
			p.skipCompilerDirective()
			return nil
		}
		if p.peekToken.Type != lexer.STRING {
			p.addError("#target arguments must be compile-time string literals at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipCompilerDirective()
			return nil
		}
		p.nextToken()

		value := trimStringQuotes(p.curToken.Lexeme)
		switch name {
		case "os":
			stmt.OS = value
		case "arch":
			stmt.Arch = value
		}

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
		case lexer.RPAREN:
		default:
			p.addError("expected ',' or ')' in #target directive at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipCompilerDirective()
			return nil
		}
	}

	if !p.expectPeek(lexer.RPAREN) {
		return nil
	}
	if stmt.OS == "" || stmt.Arch == "" {
		p.addError("#target requires os and arch arguments at %d:%d", hashToken.Line, hashToken.Column)
		return nil
	}

	// `arch: "any"` in the compatibility form places no arch restriction.
	stmt.Selectors = []ast.TargetSelector{{Token: hashToken, Name: "os", Value: stmt.OS}}
	if stmt.Arch != "any" {
		stmt.Selectors = append(stmt.Selectors, ast.TargetSelector{Token: hashToken, Name: "arch", Value: stmt.Arch})
	}
	p.fileTarget = stmt
	return stmt
}

func (p *Parser) skipCompilerDirective() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack(lexer.RPAREN)
	for p.peekToken.Type != lexer.EOF && !delimiters.empty() {
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

func (p *Parser) parseImportStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextImport)()
	stmt := &ast.ImportStatement{
		Token: p.curToken,
	}

	if p.peekToken.Type == lexer.IDENT {
		p.nextToken()
		stmt.AliasToken = p.curToken
		stmt.Alias = p.curToken.Lexeme
	}

	if !p.expectPeek(lexer.STRING) {
		return nil
	}

	stmt.PathToken = p.curToken
	stmt.Path = trimStringQuotes(p.curToken.Lexeme)
	p.validateImportPath(stmt.Path, p.curToken)

	return stmt
}

func (p *Parser) parseImportGroup() []ast.Statement {
	defer p.withRecoveryContext(RecoveryContextImport)()
	importToken := p.curToken
	p.nextToken()
	imports := []ast.Statement{}

	for {
		p.nextToken()
		for p.curToken.Type == lexer.COMMENT {
			p.nextToken()
		}
		if p.curToken.Type == lexer.RPAREN {
			return imports
		}
		if p.curToken.Type == lexer.EOF {
			p.addError("unterminated import group at %d:%d", importToken.Line, importToken.Column)
			return imports
		}

		stmt := &ast.ImportStatement{Token: importToken}
		if p.curToken.Type == lexer.IDENT {
			stmt.AliasToken = p.curToken
			stmt.Alias = p.curToken.Lexeme
			if !p.expectPeek(lexer.STRING) {
				return imports
			}
		} else if p.curToken.Type != lexer.STRING {
			p.addError("expected import path or alias, got %q at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
			return imports
		}
		stmt.PathToken = p.curToken
		stmt.Path = trimStringQuotes(p.curToken.Lexeme)
		p.validateImportPath(stmt.Path, p.curToken)
		imports = append(imports, stmt)
	}
}

func (p *Parser) validateImportPath(path string, token lexer.Token) {
	if err := modules.ValidateImportPath(path); err != nil {
		p.addError("invalid import path %q: %s at %d:%d", path, err, token.Line, token.Column)
	}
}

func (p *Parser) parseCommentStatement() ast.Statement {
	return &ast.CommentStatement{
		Token: p.curToken,
		Text:  p.curToken.Lexeme,
	}
}

func (p *Parser) parseTypeDeclStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextTypeDeclaration)()
	stmt := &ast.TypeDeclStatement{
		Token: p.curToken,
	}
	if p.reversedTypeDeclarationKind() {
		kind := p.peekToken
		p.nextToken()
		name := "Name"
		if p.peekToken.Type == lexer.IDENT {
			name = p.peekToken.Lexeme
		}
		p.addDiagnostic(
			compilerdiagnostics.ParserMisplacedKeyword,
			kind,
			[]lexer.TokenType{lexer.IDENT},
			&kind,
			"type declaration name must come before %s; write 'type %s %s' at %d:%d",
			kind.Lexeme,
			name,
			kind.Lexeme,
			kind.Line,
			kind.Column,
		)
		return nil
	}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}

	stmt.Name = &ast.Identifier{
		Token: p.curToken,
		Value: p.curToken.Lexeme,
	}

	if p.isAttachedGenericListStart(stmt.Name) {
		p.nextToken()
		stmt.GenericParameters = p.parseGenericParameters(false)
		if stmt.GenericParameters == nil {
			return nil
		}
	}

	p.rejectAdditionalTypeDeclarationNames(stmt.Name.Value)

	// rules/concurrency/mutex.md §§5–6,8,13(1), cancellation.md §§35–36,43(4),
	// rules/concurrency/threads.md §7(1), thread_local.md §30(1):
	// the canonical opaque runtime identities omit their base type.
	// Source provenance and declaration ownership are checked by Sema.
	if ((stmt.Name.Value == "Instant" && len(stmt.GenericParameters) == 0) ||
		stmt.Name.Value == "Mutex" || stmt.Name.Value == "MutexGuard" || stmt.Name.Value == "Context" || stmt.Name.Value == "ContextSource" || stmt.Name.Value == "ThreadAttachment" || stmt.Name.Value == "CpuSet") &&
		(p.peekToken.Type == lexer.EOF || p.peekToken.Line > p.curToken.Line) {
		return stmt
	}

	if p.peekToken.Type == lexer.ASSIGN {
		p.nextToken()
		assignToken := p.curToken
		stmt.AssignToken = assignToken

		if !p.expectPeekTypeStart() {
			return nil
		}

		assignedType := p.parseTypeReference()

		if p.isContractStart(p.peekToken) {
			stmt.Contract = p.parseContractSequence()
			if stmt.Contract == nil {
				return nil
			}
		}
		if p.peekToken.Type == lexer.DEFAULT {
			p.nextToken()
			stmt.DefaultToken = p.curToken
			if !p.expectPeekExpressionStart() {
				return nil
			}
			stmt.Default = p.parseExpression(LOWEST)
		}

		if p.peekToken.Type == lexer.IDENT && !p.isStatementStart(p.peekToken.Type) {
			stmt.Variants = []*ast.Identifier{
				{Token: assignedType.Token, Value: assignedType.Name},
			}

			for p.peekToken.Type == lexer.IDENT && !p.isStatementStart(p.peekToken.Type) {
				p.nextToken()
				stmt.Variants = append(stmt.Variants, &ast.Identifier{
					Token: p.curToken,
					Value: p.curToken.Lexeme,
				})
			}

			stmt.AssignedType = nil
		} else {
			stmt.AssignedType = assignedType
		}
		variantNames := make([]string, 0, len(stmt.Variants))
		for _, variant := range stmt.Variants {
			variantNames = append(variantNames, variant.Value)
		}
		p.reportLegacyAssignedType(assignToken, stmt.Name.Value, variantNames)

		return stmt
	}

	if p.peekToken.Type == lexer.ENUM {
		p.nextToken()
		enum := &ast.EnumDeclaration{
			Token:             stmt.Token,
			Name:              stmt.Name,
			GenericParameters: stmt.GenericParameters,
		}
		if !p.parseEnumUnderlying(enum) {
			return nil
		}
		return p.parseEnumBody(enum)
	}

	if p.peekToken.Type == lexer.STRUCT {
		p.nextToken()
		if p.peekToken.Type == lexer.IMPLEMENTS {
			p.rejectTypeImplementsClause(stmt.Name.Value)
		}
		stmt.StructType = p.parseStructType()
		return stmt
	}

	if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualRegister {
		p.nextToken()
		stmt.RegisterType = p.parseRegisterType()
		if p.peekToken.Type == lexer.IMPLEMENTS {
			p.rejectTypeImplementsClause(stmt.Name.Value)
		}
		return stmt
	}

	if p.peekToken.Type == lexer.UNION {
		p.nextToken()
		stmt.Union = true
		// rules/errors/errorhandling.md section 3.2 places the concrete-error
		// marker after the union kind: `type Name union error { ... }`.
		if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualError {
			p.nextToken()
			stmt.ErrorType = true
			stmt.ErrorToken = p.curToken
		}
		if p.peekToken.Type == lexer.IMPLEMENTS {
			p.rejectTypeImplementsClause(stmt.Name.Value)
		}
		if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			stmt.UnionVariants = p.parseUnionType()
		}
		return stmt
	}

	// rules/foundations/grammar.md, NamedTypeDeclaration: the base is any
	// TypeReference, including FunctionType (`type Callback fn(int) int`) and
	// ReferenceType. A type start on the declaration's own line is therefore
	// the base type even when its keyword can also start a statement.
	sameLineTypeStart := p.peekToken.Line == p.curToken.Line && isTypeStart(p.peekToken.Type)
	if p.peekToken.Type == lexer.EOF || p.isStatementStart(p.peekToken.Type) && !sameLineTypeStart {
		p.addError(
			"type declaration missing base type after %q at %d:%d",
			stmt.Name.Value,
			stmt.Name.Token.Line,
			stmt.Name.Token.Column+len([]rune(stmt.Name.Value)),
		)
		return nil
	}

	if !p.expectPeekTypeStart() {
		return nil
	}

	stmt.BaseType = p.parseTypeReference()

	if p.peekToken.Type == lexer.IMPLEMENTS {
		p.rejectTypeImplementsClause(stmt.Name.Value)
	}

	if p.isContractStart(p.peekToken) {
		stmt.Contract = p.parseContractSequence()
		if stmt.Contract == nil {
			return nil
		}
	}
	if p.peekToken.Type == lexer.DEFAULT {
		p.nextToken()
		stmt.DefaultToken = p.curToken
		if !p.expectPeekExpressionStart() {
			return nil
		}
		stmt.Default = p.parseExpression(LOWEST)
	}
	p.rejectAdditionalUnderlyingTypes(stmt.Name.Value, p.curToken.Line)

	return stmt
}

// rejectTypeImplementsClause retains recovery while diagnosing noncanonical
// conformance placement. Rules: rules/declarations/interfaces.md — §§4,12.
func (p *Parser) rejectTypeImplementsClause(typeName string) {
	p.nextToken()
	p.addInterfacePlacementDiagnostic(p.curToken, "interface conformance for %s belongs on its primary impl; use impl %s implements Interface at %d:%d", typeName, typeName, p.curToken.Line, p.curToken.Column)
	_ = p.parseImplementsList()
}

func (p *Parser) reversedTypeDeclarationKind() bool {
	if p.peekToken.Type == lexer.STRUCT || p.peekToken.Type == lexer.UNION {
		return true
	}
	return p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualRegister
}

func (p *Parser) parseUnitDeclStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextUnit)()
	stmt := &ast.UnitDeclStatement{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	stmt.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	stmt.BaseType = &ast.TypeReference{Token: stmt.Name.Token, Name: "decimal"}

	if p.peekToken.Type == lexer.EOF || p.peekToken.Line > stmt.Name.Token.Line {
		return stmt
	}

	if p.peekToken.Type == lexer.IDENT && isUnitCategoryName(p.peekToken.Lexeme) {
		p.nextToken()
		stmt.Category = p.curToken.Lexeme
		return stmt
	}

	if !isTypeStart(p.peekToken.Type) {
		return stmt
	}
	p.nextToken()
	stmt.BaseType = p.parseTypeReference()

	if p.peekToken.Type == lexer.IDENT && p.peekToken.Line == stmt.Name.Token.Line {
		p.nextToken()
		if isUnitCategoryName(p.curToken.Lexeme) {
			stmt.Category = p.curToken.Lexeme
		} else {
			p.addError("unit %s category must be physical, currency, information, ratio, or other, got %q at %d:%d", stmt.Name.Value, p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
		}
	}

	return stmt
}

func isUnitCategoryName(name string) bool {
	switch name {
	case "physical", "currency", "information", "ratio", "other":
		return true
	default:
		return false
	}
}

func (p *Parser) parseInterfaceDeclaration() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	stmt := &ast.InterfaceDeclaration{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	stmt.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if p.isAttachedGenericListStart(stmt.Name) {
		p.nextToken()
		stmt.GenericParameters = p.parseGenericParameters(false)
		if stmt.GenericParameters == nil {
			return nil
		}
	}

	if p.peekToken.Type == lexer.IMPLEMENTS {
		p.nextToken()
		stmt.Implements = p.parseImplementsList()
		if stmt.Implements == nil {
			return nil
		}
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMember
	defer func() { p.recoveryContext = previousContext }()

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.endRecoveryEpisode()
		p.nextToken()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}
		switch p.curToken.Type {
		case lexer.FN:
			fn := p.parseFunctionSignature(true)
			if fn == nil {
				return nil
			}
			stmt.Methods = append(stmt.Methods, fn)
			p.attachDocumentation(documentation, fn)
		case lexer.MUT:
			if !p.expectPeek(lexer.FN) {
				return nil
			}
			fn := p.parseFunctionSignature(true)
			if fn == nil {
				return nil
			}
			fn.ReceiverCapability = ast.ReceiverMutable
			stmt.Methods = append(stmt.Methods, fn)
			p.attachDocumentation(documentation, fn)
		case lexer.AT:
			attributes, attached := p.parseAttributeSet()
			if !attached {
				return nil
			}
			if !p.parseAttributedInterfaceMethod(stmt, attributes, documentation) {
				return nil
			}
		case lexer.CONSUME_ARROW:
			invalid := p.parseConsumingInterfaceReceiver()
			if invalid != nil {
				stmt.InvalidMembers = append(stmt.InvalidMembers, invalid)
			}
		case lexer.STATIC:
			// rules/declarations/static.md, sections 11-12; properties.md,
			// section 10. Interfaces preserve the static/instance category.
			if p.peekToken.Type == lexer.FN {
				p.nextToken()
				fn := p.parseFunctionSignature(true)
				if fn == nil {
					return nil
				}
				fn.Static = true
				stmt.Methods = append(stmt.Methods, fn)
				p.attachDocumentation(documentation, fn)
				break
			}
			if p.peekToken.Type == lexer.PROPERTY {
				p.nextToken()
				property := p.parseInterfaceProperty()
				if property == nil {
					return nil
				}
				property.Static = true
				stmt.Properties = append(stmt.Properties, property)
				p.attachDocumentation(documentation, property)
				break
			}
			p.addError("static inside interface must modify fn or property at %d:%d", p.curToken.Line, p.curToken.Column)
			return nil
		case lexer.PROPERTY:
			property := p.parseInterfaceProperty()
			if property == nil {
				return nil
			}
			stmt.Properties = append(stmt.Properties, property)
			p.attachDocumentation(documentation, property)
		case lexer.IDENT:
			if p.curToken.Lexeme != contextualEvent {
				if p.peekToken.Type == lexer.COLON {
					p.addError("interfaces cannot require stored field %q; use a property or method at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
					line := p.curToken.Line
					for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE && p.peekToken.Line == line {
						p.nextToken()
					}
					continue
				} else {
					p.addError("interface block may only contain method, property, event, and permitted associated requirements at %d:%d", p.curToken.Line, p.curToken.Column)
				}
				p.skipCurrentBlock()
				return nil
			}
			event := p.parseInterfaceEvent()
			if event == nil {
				return nil
			}
			stmt.Events = append(stmt.Events, event)
			p.attachDocumentation(documentation, event)
		default:
			p.addError("interface block may only contain fn, property, and event requirements at %d:%d", p.curToken.Line, p.curToken.Column)
			p.skipCurrentBlock()
			return nil
		}
	}

	if !p.expectPeek(lexer.RBRACE) {
		return stmt
	}

	return stmt
}

// parseAttributedInterfaceMethod attaches an attribute set to the following
// shared, mutable or static interface method requirement. Only the verified
// effect guarantees are accepted there; a set before any other member is
// reported and that member is then parsed by the ordinary member loop. It
// returns false when the method signature itself cannot be parsed.
//
// Rules:
//   - rules/foundations/grammar.md — § 27 InterfaceMethod, § 27(7) (MD-053)
//   - rules/foundations/attributes.md — § 68(7)
//   - rules/declarations/interfaces.md — § 2 Amendment MD-053
func (p *Parser) parseAttributedInterfaceMethod(stmt *ast.InterfaceDeclaration, attributes []*ast.Attribute, documentation []lexer.Token) bool {
	receiver := ast.ReceiverShared
	static := false
	switch {
	case p.peekToken.Type == lexer.FN:
	case p.peekToken.Type == lexer.MUT && p.tokenAfterPeek() == lexer.FN:
		p.nextToken()
		receiver = ast.ReceiverMutable
	case p.peekToken.Type == lexer.STATIC && p.tokenAfterPeek() == lexer.FN:
		p.nextToken()
		static = true
	default:
		for _, attribute := range attributes {
			p.addDiagnostic(compilerdiagnostics.AttributeNotAllowedOnTarget, attribute.Token, nil, nil,
				"@%s may only precede an interface method requirement inside an interface, not a property, event or the interface itself at %d:%d",
				attribute.Name.Value, attribute.Token.Line, attribute.Token.Column)
		}
		return true
	}
	p.nextToken()
	start := p.curToken
	fn := p.parseFunctionSignature(true)
	if fn == nil {
		return false
	}
	if receiver == ast.ReceiverMutable {
		fn.ReceiverCapability = ast.ReceiverMutable
	}
	fn.Static = static
	fn.Attributes = p.acceptAttributes(attributes, attributeOnInterfaceMethod, start)
	stmt.Methods = append(stmt.Methods, fn)
	p.attachDocumentation(documentation, fn)
	return true
}

// parseInterfaceEvent parses an interface event requirement and retains an
// invalid payload TypeReference when the committed bracketed payload is empty
// or malformed, preserving later interface members.
//
// Rules:
//   - rules/foundations/grammar.md — "Interface declaration", InterfaceEvent production
//   - rules/compiler/parser_recovery.md — "Interface recovery"
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
func (p *Parser) parseInterfaceEvent() *ast.InterfaceEvent {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	event := &ast.InterfaceEvent{Token: p.curToken}
	if p.peekToken.Type != lexer.IDENT {
		p.nextToken()
		p.addError("event requirement missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		return nil
	}
	p.nextToken()
	event.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	if !p.expectPeek(lexer.LBRACKET) {
		return event
	}
	if !p.expectPeekTypeStart() {
		event.Payload = p.invalidTypeReference(p.peekToken, "")
		p.recoverInterfaceEventPayload()
		return event
	}
	event.Payload = p.parseTypeReference()
	if !p.expectPeek(lexer.RBRACKET) {
		return event
	}
	return event
}

// recoverInterfaceEventPayload skips an invalid single payload to its owned
// closing bracket without consuming the interface's closing brace or a later
// interface member at the same delimiter depth.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Interface recovery"
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
func (p *Parser) recoverInterfaceEventPayload() {
	if p.peekToken.Type == lexer.RBRACKET {
		p.nextToken()
		return
	}
	delimiters := newDelimiterStack()
	startLine := p.peekToken.Line
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			if p.peekToken.Type == lexer.RBRACKET {
				p.nextToken()
				return
			}
			if p.peekToken.Type == lexer.RBRACE || (p.peekToken.Line > startLine && p.isInterfaceMemberStart(p.peekToken)) {
				return
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return
		}
		p.nextToken()
		delimiters.consume(p.curToken.Type)
	}
}

// parseImplementsList parses a committed conformance list, retaining invalid
// type positions and later comma-separated interface references instead of
// discarding the owning interface or impl declaration.
//
// Rules:
//   - rules/foundations/grammar.md — "Implements clause"
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes", "Nil use"
func (p *Parser) parseImplementsList() []*ast.TypeReference {
	interfaces := []*ast.TypeReference{}

	for {
		if !p.expectPeekTypeStart() {
			unexpected := p.peekToken
			interfaces = append(interfaces, p.invalidTypeReference(unexpected, ""))
			if !p.recoverImplementsTypeReference() {
				return interfaces
			}
			continue
		}
		interfaces = append(interfaces, p.parseTypeReference())
		if p.peekToken.Type != lexer.COMMA {
			return interfaces
		}
		p.nextToken()
	}
}

// recoverImplementsTypeReference skips one malformed conformance entry to a
// top-level comma while leaving a declaration body, contract/default tail, or
// outer closing delimiter for the owning parser.
//
// Rules:
//   - rules/foundations/grammar.md — "Implements clause"
//   - rules/compiler/parser_recovery.md — "Declaration-header recovery"
func (p *Parser) recoverImplementsTypeReference() bool {
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			switch p.peekToken.Type {
			case lexer.COMMA:
				p.nextToken()
				return true
			case lexer.LBRACE, lexer.RBRACE, lexer.DEFAULT:
				return false
			}
			if p.isContractStart(p.peekToken) {
				return false
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return false
		}
		p.nextToken()
		delimiters.consume(p.curToken.Type)
	}
	return false
}

// parseInterfaceProperty parses an interface property requirement and retains
// the committed property with an invalid type when its declared type is
// missing or malformed, preserving its accessors and later interface members.
//
// Rules:
//   - rules/foundations/grammar.md — "Interface declaration", InterfaceProperty production
//   - rules/declarations/properties.md — "Interface property requirements"
//   - rules/compiler/parser_recovery.md — "Interface recovery", "Property recovery"
func (p *Parser) parseInterfaceProperty() *ast.InterfaceProperty {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	property := &ast.InterfaceProperty{Token: p.curToken}
	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	property.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if !p.expectPeek(lexer.COLON) {
		return nil
	}
	if !p.expectPeekTypeStart() {
		property.Type = p.invalidTypeReference(p.peekToken, "")
		if !p.recoverInterfacePropertyBodyStart() {
			return property
		}
	} else {
		property.Type = p.parseTypeReference()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return property
	}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMember
	defer func() { p.recoveryContext = previousContext }()

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.endRecoveryEpisode()
		p.nextToken()
		switch p.curToken.Type {
		case lexer.GET:
			if property.RequiresGet {
				p.addError("duplicate get in interface property %q", property.Name.Value)
				return nil
			}
			property.RequiresGet = true
		case lexer.IDENT:
			if p.curToken.Lexeme != contextualSet {
				p.addError("unexpected token %q in interface property %s at %d:%d", p.curToken.Lexeme, property.Name.Value, p.curToken.Line, p.curToken.Column)
				return nil
			}
			if !p.parseInterfacePropertySetter(property, false) {
				continue
			}
		case lexer.TRY:
			if !p.expectPeekContextualSet() {
				return nil
			}
			if !p.parseInterfacePropertySetter(property, true) {
				continue
			}
		case lexer.COMMENT:
			continue
		default:
			p.addError("unexpected token %q in interface property %s at %d:%d", p.curToken.Lexeme, property.Name.Value, p.curToken.Line, p.curToken.Column)
			return nil
		}
	}

	if !property.RequiresGet && !property.RequiresSet {
		p.addError("interface property %q must require get or set", property.Name.Value)
		return nil
	}

	if !p.expectPeek(lexer.RBRACE) {
		return property
	}
	return property
}

// recoverInterfacePropertyBodyStart skips a malformed declared-type tail up
// to the property's body brace without consuming a later interface member or
// the interface's own closing brace.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Interface recovery", "Property recovery"
func (p *Parser) recoverInterfacePropertyBodyStart() bool {
	if p.peekToken.Type == lexer.LBRACE {
		return true
	}
	start, end, skipped := p.peekToken, p.peekToken, 0
	delimiters := newDelimiterStack()
	record := func() {
		if skipped > 0 {
			p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
		}
	}
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			if p.peekToken.Type == lexer.LBRACE {
				record()
				return true
			}
			if p.peekToken.Type == lexer.RBRACE || (p.peekToken.Line > start.Line && p.isInterfaceMemberStart(p.peekToken)) {
				record()
				return false
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			record()
			return false
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	record()
	return false
}

func (p *Parser) parseInterfacePropertySetter(property *ast.InterfaceProperty, fallible bool) bool {
	defer p.withRecoveryContext(RecoveryContextInterface)()
	if property.RequiresSet {
		p.addError("duplicate set in interface property %q", property.Name.Value)
		if p.peekToken.Type == lexer.IDENT {
			p.nextToken()
		}
		return false
	}
	property.RequiresSet = true
	property.SetterFallible = fallible
	property.SetToken = p.curToken
	if p.peekToken.Type != lexer.IDENT {
		p.addError(
			"setter for %s must declare value parameter at %d:%d",
			property.Name.Value,
			property.SetToken.Line,
			property.SetToken.Column,
		)
		return false
	}
	p.nextToken()
	property.SetterParameter = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	// rules/errors/errorhandling.md — §24.1: `try set value ErrorType`.
	if fallible && p.peekToken.Line == p.curToken.Line && p.isTypeNameToken(p.peekToken.Type) {
		p.nextToken()
		property.SetterErrorType = p.parseTypeReference()
	}
	return true
}

// parseEnumDeclaration preserves generic enum parameters for ordinary generic
// registration and concrete nominal instantiation in Sema.
//
// Rules:
//   - rules/declarations/generics.md — "Generic enums"
//   - rules/foundations/grammar.md — "Generic enums"
func (p *Parser) parseEnumDeclaration() *ast.EnumDeclaration {
	defer p.withRecoveryContext(RecoveryContextEnum)()
	enum := &ast.EnumDeclaration{Token: p.curToken}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	enum.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	if p.isAttachedGenericListStart(enum.Name) {
		p.nextToken()
		enum.GenericParameters = p.parseGenericParameters(false)
		if enum.GenericParameters == nil {
			return nil
		}
	}

	if !p.parseEnumUnderlying(enum) {
		return nil
	}

	return p.parseEnumBody(enum)
}

// parseEnumUnderlying parses an enum's optional representation and retains an
// invalid underlying TypeReference when an explicit representation is missing
// or malformed but the enum body remains recoverable.
//
// Rules:
//   - rules/declarations/enums.md — "Declaration forms"
//   - rules/foundations/grammar.md — "Enum declaration"
//   - rules/compiler/parser_recovery.md — "Declaration-header recovery"
func (p *Parser) parseEnumUnderlying(enum *ast.EnumDeclaration) bool {
	defer p.withRecoveryContext(RecoveryContextEnum)()
	hadColon := false
	if p.peekToken.Type == lexer.COLON {
		p.nextToken()
		hadColon = true
	}
	if p.peekToken.Type == lexer.LBRACE {
		if hadColon {
			unexpected := p.peekToken
			p.addDiagnostic(
				compilerdiagnostics.ParserInvalidTypeReference,
				unexpected,
				nil,
				&unexpected,
				"expected enum underlying type after ':' at %d:%d",
				unexpected.Line,
				unexpected.Column,
			)
			enum.UnderlyingType = p.invalidTypeReference(unexpected, "")
		}
		return true
	}
	if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualError {
		p.nextToken()
		enum.ErrorType = true
		enum.ErrorToken = p.curToken
		return true
	}
	if !p.expectPeekTypeStart() {
		enum.UnderlyingType = p.invalidTypeReference(p.peekToken, "")
		return p.recoverEnumBodyStart()
	}
	if p.curToken.Lexeme != contextualBit {
		enum.UnderlyingType = p.parseTypeReference()
		p.parseOptionalEnumErrorMarker(enum)
		return true
	}

	enum.BitUnderlying = true
	enum.UnderlyingBitWidth = 1
	if p.peekToken.Type != lexer.LBRACKET {
		p.parseOptionalEnumErrorMarker(enum)
		return true
	}
	p.nextToken()
	width, ok := p.parseRegisterWidth("enum bit width")
	if !ok {
		return false
	}
	enum.UnderlyingBitWidth = width
	if !p.expectPeek(lexer.RBRACKET) {
		return false
	}
	p.parseOptionalEnumErrorMarker(enum)
	return true
}

// recoverEnumBodyStart skips a malformed underlying-type tail to a reliable
// enum body brace without consuming a later declaration or enclosing member.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Declaration-header recovery"
func (p *Parser) recoverEnumBodyStart() bool {
	if p.peekToken.Type == lexer.LBRACE {
		return true
	}
	delimiters := newDelimiterStack()
	startLine := p.peekToken.Line
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			if p.peekToken.Type == lexer.LBRACE {
				return true
			}
			if p.peekToken.Type == lexer.RBRACE || (p.peekToken.Line > startLine && (isDeclarationStart(p.peekToken.Type) || p.isImplMemberStart(p.peekToken))) {
				return false
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			return false
		}
		p.nextToken()
		delimiters.consume(p.curToken.Type)
	}
	return false
}

// parseOptionalEnumErrorMarker retains the canonical post-representation
// marker from rules/declarations/enums.md. `error` is a marker here, not an
// integer representation type.
func (p *Parser) parseOptionalEnumErrorMarker(enum *ast.EnumDeclaration) {
	defer p.withRecoveryContext(RecoveryContextEnum)()
	if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme != contextualError {
		return
	}
	p.nextToken()
	enum.ErrorType = true
	enum.ErrorToken = p.curToken
}

// parseEnumBody parses enum members and retains malformed member positions as
// invalid EnumValue nodes while recovering to later members or the body close.
// Real body/member endpoints are retained for exact source-tooling ranges.
//
// Rules:
//   - rules/declarations/enums.md — "Enum members"
//   - rules/concurrency/atomics.md — §6(1–4), canonical associated-value core enum
//   - rules/compiler/parser_recovery.md — "Enum recovery", "Missing value name"
func (p *Parser) parseEnumBody(enum *ast.EnumDeclaration) *ast.EnumDeclaration {
	defer p.withRecoveryContext(RecoveryContextEnum)()
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	enum.BodyOpen = p.curToken

	seenValue := false
	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}
		if p.curToken.Type != lexer.IDENT {
			diagnosticStart := len(p.diagnostics)
			if p.curToken.Type == lexer.NEW {
				p.reportNewKeywordName(p.curToken, "an enum value name")
			} else {
				p.addError("expected enum value name, got %q at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
			}
			recovery := p.recoverInvalidEnumValue(p.curToken)
			enum.Values = append(enum.Values, p.invalidEnumValue(p.curToken, diagnosticStart, recovery))
			seenValue = true
			continue
		}

		seenValue = true
		value := &ast.EnumValue{
			Token: p.curToken,
			Name:  &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme},
		}
		// atomics.md §6(1–4) defines this associated-value core enum. This
		// exception does not introduce payload members for ordinary enums.
		if p.peekToken.Type == lexer.LPAREN {
			if enum.Name.Value != "CompareExchangeResult" {
				p.addError("associated-value enum members are only defined for CompareExchangeResult at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
			p.nextToken()
			if !p.expectPeekTypeStart() {
				return nil
			}
			value.Payload = p.parseTypeReference()
			if value.Payload == nil || !p.expectPeek(lexer.RPAREN) {
				return nil
			}
		}
		if p.peekToken.Type == lexer.DEFAULT {
			p.nextToken()
			value.Default = true
			value.DefaultToken = p.curToken
		}
		if p.peekToken.Type == lexer.ASSIGN || p.peekToken.Type == lexer.COLON {
			if p.peekToken.Type == lexer.COLON {
				p.reportLegacyEnumColonInitializer(p.peekToken, value.Name.Value)
			}
			p.nextToken()
			value.InitializerToken = p.curToken
			p.nextToken()
			value.Initializer = p.parseExpression(LOWEST)
			if value.Initializer == nil {
				return nil
			}
		}
		value.EndToken = p.curToken
		enum.Values = append(enum.Values, value)
		p.attachDocumentation(documentation, value)
		p.skipPeekOrdinaryComments()

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
		case lexer.COMMENT:
			continue
		case lexer.RBRACE:
			continue
		default:
			if p.peekToken.Type == lexer.IDENT && p.peekToken.Line > p.curToken.Line {
				continue
			}
			p.addError("expected ',' or '}' after enum value at %d:%d", p.peekToken.Line, p.peekToken.Column)
			for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
				p.nextToken()
			}
			return enum
		}
	}

	if !seenValue {
		p.addError("enum %s must declare at least one value", enum.Name.Value)
	}

	if !p.expectPeek(lexer.RBRACE) {
		return enum
	}
	enum.BodyClose = p.curToken

	return enum
}

// recoverInvalidEnumValue synchronizes one malformed enum member at a comma,
// a later-line identifier, the enum's closing brace, or EOF while respecting
// nested delimiter ownership.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Enum recovery"
func (p *Parser) recoverInvalidEnumValue(start lexer.Token) RecoveryEvent {
	end, skipped := start, 1
	delimiters := newDelimiterStack()
	delimiters.consume(start.Type)
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() {
			if p.peekToken.Type == lexer.COMMA {
				p.nextToken()
				end = p.curToken
				skipped++
				break
			}
			if p.peekToken.Type == lexer.RBRACE || (p.peekToken.Type == lexer.IDENT && p.peekToken.Line > start.Line) {
				break
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

// invalidEnumValue creates the source-ordered recovery node associated with
// the diagnostic that caused enum-member synchronization.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Enum recovery", "Missing value name"
func (p *Parser) invalidEnumValue(start lexer.Token, diagnosticStart int, recovery RecoveryEvent) *ast.EnumValue {
	message := "invalid enum member"
	diagnosticID := compilerdiagnostics.ParserUnexpectedToken
	if diagnosticStart < len(p.diagnostics) {
		message = p.diagnostics[diagnosticStart].Message
		diagnosticID = p.diagnostics[diagnosticStart].ID
	}
	return &ast.EnumValue{
		Token:   start,
		Invalid: true,
		Recovery: &ast.RecoveryInfo{
			DiagnosticID: diagnosticID,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

// Rules: rules/foundations/grammar.md — parseFunctionDeclaration; rules/tooling/formatter.md — §5.
func (p *Parser) parseFunctionDeclarationCore() *ast.FunctionDeclaration {
	defer p.withRecoveryContext(RecoveryContextFunction)()
	fn := &ast.FunctionDeclaration{Token: p.curToken}
	// Retain the actual endpoint, including nested bodies and same-line declarations.
	// Rules: rules/tooling/cli.md — §5.3; rules/analysis/call_graph.md — Callable node.
	defer func() { fn.EndToken = p.curToken }()

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	fn.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if p.isAttachedGenericListStart(fn.Name) {
		p.nextToken()
		fn.GenericParameters = p.parseGenericParameters(true)
		if fn.GenericParameters == nil {
			return nil
		}
	}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	fn.ParameterOpen = p.curToken

	fn.Parameters = p.parseParameters(true)
	if fn.Parameters == nil {
		return nil
	}

	p.parseRequiredFunctionReturnType(fn)
	fn.ExecutionRequirements = p.parseExecutionRequirements()

	p.skipPeekComments()
	if p.peekToken.Type != lexer.LBRACE {
		if fn.ReturnType != nil && !fn.ReturnType.Invalid {
			p.reportUnimplementedFunction(fn)
		}
		return fn
	}
	fn.Body = p.parseFunctionBlockStatement()
	if fn.Body == nil {
		return nil
	}

	return fn
}

// reportUnimplementedFunction identifies a complete ordinary signature without
// a body, retaining the declaration for tooling while rejecting compilation.
// Rules: rules/declarations/functions.md — "4. No ordinary bodyless prototypes";
// rules/compiler/parser_recovery.md — "Recovery goals".
func (p *Parser) reportUnimplementedFunction(fn *ast.FunctionDeclaration) {
	before := len(p.diagnostics)
	p.addDiagnostic(compilerdiagnostics.ParserUnimplementedFunction, fn.Name.Token, nil, nil,
		"Unimplemented function %s", fn.Name.Value)
	if len(p.diagnostics) == before {
		return
	}
	help := unimplementedFunctionHelp(fn)
	p.diagnostics[len(p.diagnostics)-1].Help = help
	p.errors[len(p.errors)-1] += "\nhelp: " + help
}

func (p *Parser) parseExternFunctionDeclaration() *ast.FunctionDeclaration {
	defer p.withRecoveryContext(RecoveryContextFunction)()
	externToken := p.curToken
	if !p.expectPeek(lexer.STRING) {
		p.addError("extern declaration requires ABI string at %d:%d", p.peekToken.Line, p.peekToken.Column)
		return nil
	}
	abi := trimStringQuotes(p.curToken.Lexeme)
	if !p.expectPeek(lexer.FN) {
		return nil
	}

	fn := p.parseFunctionSignature(abi == "Sec")
	if fn == nil {
		return nil
	}
	fn.Token = externToken
	fn.Extern = true
	fn.ABI = abi
	if fn.ExecutionRequirements != nil {
		p.addError("require clauses are not permitted on foreign function declarations at %d:%d", fn.ExecutionRequirements.Token.Line, fn.ExecutionRequirements.Token.Column)
		fn.ExecutionRequirements.Invalid = true
	}
	if p.peekToken.Type == lexer.LBRACE {
		fn.Body = p.parseFunctionBlockStatement()
		if fn.Body == nil {
			return nil
		}
		p.addError("extern function declarations may not have a Sec body at %d:%d", externToken.Line, externToken.Column)
	}
	return fn
}

func (p *Parser) parseFunctionSignature(allowVariadic bool) *ast.FunctionDeclaration {
	defer p.withRecoveryContext(RecoveryContextFunction)()
	fn := &ast.FunctionDeclaration{Token: p.curToken}
	// Retain the actual endpoint, including nested bodies and same-line declarations.
	// Rules: rules/tooling/cli.md — §5.3; rules/analysis/call_graph.md — Callable node.
	defer func() { fn.EndToken = p.curToken }()

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}
	fn.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if p.isAttachedGenericListStart(fn.Name) {
		p.nextToken()
		fn.GenericParameters = p.parseGenericParameters(allowVariadic)
		if fn.GenericParameters == nil {
			return nil
		}
	}

	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}
	fn.ParameterOpen = p.curToken

	fn.Parameters = p.parseParameters(allowVariadic)
	if fn.Parameters == nil {
		return nil
	}

	p.parseRequiredFunctionReturnType(fn)
	fn.ExecutionRequirements = p.parseExecutionRequirements()

	return fn
}

// parseRequiredFunctionReturnType retains an invalid TypeReference when a
// committed function signature reaches its body or next member without the
// mandatory return type. It never infers void.
//
// Rules:
//   - rules/foundations/grammar.md — "Function declaration"
//   - rules/compiler/parser_recovery.md — "Function recovery", "Missing return type"
func (p *Parser) parseRequiredFunctionReturnType(fn *ast.FunctionDeclaration) {
	defer p.withRecoveryContext(RecoveryContextType)()
	if p.isMissingFunctionReturnTypeBoundary() {
		unexpected := p.peekToken
		p.addDiagnostic(
			compilerdiagnostics.ParserInvalidTypeReference,
			unexpected,
			nil,
			&unexpected,
			"expected next token to be type, got %q at %d:%d",
			unexpected.Type,
			unexpected.Line,
			unexpected.Column,
		)
		fn.ReturnType = p.invalidTypeReference(unexpected, "")
		return
	}
	if !p.expectPeekTypeStart() {
		fn.ReturnType = p.invalidTypeReference(p.peekToken, "")
		return
	}
	fn.ReturnType = p.parseTypeReference()
}

// isMissingFunctionReturnTypeBoundary disambiguates a later-line declaration
// or member start from callable return-type syntax during recovery. Same-line
// fn, mut fn, and consuming fn tokens remain available as valid type starts.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Function recovery", "Missing return type"
func (p *Parser) isMissingFunctionReturnTypeBoundary() bool {
	switch p.peekToken.Type {
	case lexer.LBRACE, lexer.RBRACE, lexer.EOF:
		return true
	}
	if p.peekToken.Line <= p.curToken.Line {
		return false
	}
	if p.recoveryContext == RecoveryContextTopLevel {
		return isDeclarationStart(p.peekToken.Type)
	}
	if p.recoveryContext != RecoveryContextMember {
		return false
	}
	if p.isImplMemberStart(p.peekToken) {
		return true
	}
	switch p.peekToken.Type {
	case lexer.MUT, lexer.CONSUME_ARROW:
		return true
	case lexer.IDENT:
		return p.peekToken.Lexeme == contextualEvent
	default:
		return false
	}
}

func (p *Parser) isAttachedGenericListStart(name *ast.Identifier) bool {
	if name == nil || p.peekToken.Type != lexer.LBRACKET {
		return false
	}
	return p.peekToken.Line == name.Token.Line &&
		p.peekToken.Column == name.Token.Column+len([]rune(name.Value))
}

// skipGenericParameterList advances to the next parameter separator, list
// closer, or declaration boundary without consuming an outer construct.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Generic parameter recovery"
func (p *Parser) skipGenericParameterList() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack(lexer.RBRACKET)
	for p.peekToken.Type != lexer.EOF && !delimiters.empty() {
		if delimiters.depth() == 1 {
			switch p.peekToken.Type {
			case lexer.COMMA:
				p.nextToken()
				end = p.curToken
				skipped++
				return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
			case lexer.LBRACE, lexer.LPAREN, lexer.IMPLEMENTS, lexer.DEFAULT:
				return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
			}
			if p.isContractStart(p.peekToken) {
				return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
			}
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

// parseParameters parses a parameter list. Native variadic parameters belong
// only to ordinary Sec function/method declarations under
// rules/declarations/functions.md sections 28, 36, and 41; initializers and
// lambdas intentionally pass false until their own rulebooks permit them.
func (p *Parser) parseParameters(allowVariadic bool) []*ast.Parameter {
	defer p.withRecoveryContext(RecoveryContextParameters)()
	parameters := []*ast.Parameter{}

	// Comments between parameters are trivia owned by the lossless CST and
	// comment attachments (rules/foundations/lexical_structure.md §5.5).
	p.skipPeekComments()
	if p.peekToken.Type == lexer.RPAREN {
		p.nextToken()
		return parameters
	}

	for {
		p.skipPeekComments()
		consuming := false
		if p.peekToken.Type == lexer.CONSUME_ARROW {
			p.nextToken()
			consuming = true
		}
		if p.peekToken.Type == lexer.REF {
			if consuming {
				p.addError("consuming parameter cannot use ref type at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
			p.nextToken()
		}
		ref := p.curToken.Type == lexer.REF
		mutableRef := false
		if ref && p.peekToken.Type == lexer.MUT {
			p.nextToken()
			mutableRef = true
		}

		if p.peekToken.Type == lexer.NEW {
			p.reportNewKeywordName(p.peekToken, "a parameter name")
			return nil
		}
		if p.peekToken.Type != lexer.IDENT && p.peekToken.Type != lexer.SELF {
			p.addError("expected next token to be %q, got %q at %d:%d", lexer.IDENT, p.peekToken.Type, p.peekToken.Line, p.peekToken.Column)
			return nil
		}
		p.nextToken()
		if ref && p.curToken.Type != lexer.SELF {
			// Grammar § 33 spells a borrowed parameter `name: ref Type`. The
			// legacy prefix form is diagnosed but still parsed into the
			// canonical borrowed type so downstream recovery stays precise.
			//
			// Rules:
			//   - rules/foundations/grammar.md § 33 — Parameter
			//   - rules/compiler/parser_recovery.md — "Parameter-list recovery"
			spelling := "ref"
			if mutableRef {
				spelling = "ref mut"
			}
			p.addError("legacy parameter spelling `%s %s: Type` is not supported; write `%s: %s Type` at %d:%d", spelling, p.curToken.Lexeme, p.curToken.Lexeme, spelling, p.curToken.Line, p.curToken.Column)
		}

		parameter := &ast.Parameter{
			Token:      p.curToken,
			Name:       &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme},
			Ref:        ref,
			MutableRef: mutableRef,
			Consuming:  consuming,
		}

		if ref && p.curToken.Type == lexer.SELF && p.peekToken.Type != lexer.COLON {
			parameter.Type = &ast.TypeReference{Token: p.curToken, Name: "self", Ref: true, MutableRef: mutableRef}
			parameters = append(parameters, parameter)
			switch p.peekToken.Type {
			case lexer.COMMA:
				p.nextToken()
				if p.peekToken.Type == lexer.RPAREN {
					p.nextToken()
					return parameters
				}
				continue
			case lexer.RPAREN:
				p.nextToken()
				return parameters
			default:
				p.addError("expected ',' or ')' after parameter at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
		}

		if p.peekToken.Type == lexer.COMMA || p.peekToken.Type == lexer.RPAREN {
			// A bare parameter name without `: Type` still belongs to the
			// declaration. Retain it with syntax-only invalid type metadata and
			// resume at the next parameter boundary instead of discarding the
			// whole function.
			//
			// Rules:
			//   - rules/compiler/parser_recovery.md — "Parameter-list recovery", "Missing type", "Invalid AST nodes"
			//   - rules/declarations/functions.md — every parameter declares its type
			p.addError("parameter %s needs a type; write `%s: Type` at %d:%d", parameter.Name.Value, parameter.Name.Value, p.peekToken.Line, p.peekToken.Column)
			parameter.Type = p.invalidTypeReference(p.peekToken, "")
			parameters = append(parameters, parameter)
			p.nextToken()
			p.endRecoveryEpisode()
			if p.curToken.Type == lexer.RPAREN {
				return parameters
			}
			if p.peekToken.Type == lexer.RPAREN {
				p.nextToken()
				return parameters
			}
			continue
		}
		if !p.expectPeek(lexer.COLON) {
			return nil
		}

		variadic := false
		if p.peekToken.Type == lexer.SPREAD {
			if !allowVariadic {
				p.addError("native variadic parameters are not supported in this declaration at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
			if consuming {
				p.addError("consuming variadic parameters are not supported at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
			if ref || mutableRef {
				p.addError("variadic parameter cannot use ref type at %d:%d", p.peekToken.Line, p.peekToken.Column)
				return nil
			}
			p.nextToken()
			variadic = true
		}
		if !p.expectPeekTypeStart() {
			// A committed `name:` parameter still belongs to the declaration when
			// its type is absent. Retain the parameter with syntax-only invalid type
			// metadata and resume at the next parameter boundary.
			//
			// Rules:
			//   - rules/compiler/parser_recovery.md — "Parameter-list recovery", "Missing type"
			//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
			switch p.peekToken.Type {
			case lexer.COMMA, lexer.RPAREN:
				parameter.Type = p.invalidTypeReference(p.peekToken, "")
				parameter.Variadic = variadic
				parameters = append(parameters, parameter)
				p.nextToken()
				p.endRecoveryEpisode()
				if p.curToken.Type == lexer.RPAREN {
					return parameters
				}
				if p.peekToken.Type == lexer.RPAREN {
					p.nextToken()
					return parameters
				}
				continue
			default:
				return nil
			}
		}
		parameter.Type = p.parseTypeReference()
		if parameter.Type != nil && p.peekToken.Type == lexer.REQUIRE {
			clause := p.parseExecutionRequirements()
			p.addError("require clause may only follow a callable signature, not this parameter type, at %d:%d", clause.Token.Line, clause.Token.Column)
			clause.Invalid = true
			parameter.Type.ExecutionRequirements = clause
			parameter.Type = p.markInvalidTypeReference(parameter.Type)
		}
		parameter.Variadic = variadic
		if ref {
			parameter.Type.Ref = true
			parameter.Type.MutableRef = mutableRef
		}
		parameters = append(parameters, parameter)
		p.skipPeekComments()
		if variadic {
			switch p.peekToken.Type {
			case lexer.RPAREN:
				p.nextToken()
				return parameters
			case lexer.COMMA:
				p.nextToken()
				if p.peekToken.Type == lexer.RPAREN {
					p.nextToken()
					return parameters
				}
			}
			p.addError("variadic parameter must be last at %d:%d", parameter.Token.Line, parameter.Token.Column)
			return nil
		}

		parameterEnd := p.curToken
		p.skipPeekComments()
		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			p.skipPeekComments()
			if p.peekToken.Type == lexer.RPAREN {
				p.nextToken()
				return parameters
			}
		case lexer.RPAREN:
			p.nextToken()
			return parameters
		default:
			if p.looksLikeNextParameter(parameterEnd) {
				p.recoverMissingSeparator(parameterEnd, p.peekToken, ")", "parameter")
				continue
			}
			p.addError("expected ',' or ')' after parameter at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil
		}
	}
}

func (p *Parser) parseFunctionBlockStatement() *ast.BlockStatement {
	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	return p.parseStatementBlock("function body")
}

// parseStatementBlock preserves parsed statements even when EOF leaves the block
// unterminated. The error diagnostic still prevents ordinary code generation.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Recovery goals", "Error blocks code generation"
//
// Rules: rules/foundations/grammar.md — parseStatementBlock; rules/tooling/formatter.md — §5.
func (p *Parser) parseStatementBlockCore(name string) *ast.BlockStatement {
	defer p.withRecoveryContext(RecoveryContextBlock)()
	block := &ast.BlockStatement{Token: p.curToken}
	// Source provenance for synthesized callable wrappers uses the same parser endpoint.
	// Rules: rules/analysis/call_graph.md — Callable node; rules/tooling/cli.md — §5.3.
	defer func() { block.EndToken = p.curToken }()
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextBlock
	previousAllowsFinal := p.blockAllowsFinalValue
	p.blockAllowsFinalValue = p.allowFinalBlockValue
	p.allowFinalBlockValue = false
	defer func() {
		p.recoveryContext = previousContext
		p.blockAllowsFinalValue = previousAllowsFinal
	}()

	opener := p.curToken
	if p.peekStartsEnclosingDeclaration(opener) {
		p.addError("unterminated %s", name)
		return block
	}
	if name == "function body" {
		p.functionBodyDepth++
		defer func() { p.functionBodyDepth-- }()
	}
	p.nextToken()
	for p.curToken.Type != lexer.EOF {
		if p.curToken.Type == lexer.RBRACE {
			// MD-132: inside a function body, a deeper-indented `}` followed
			// by a statement-only token cannot end the function.
			if name == "function body" && p.functionBodyDepth == 1 && p.strayClosingBrace(opener, name, functionBodyContinuesWith) {
				p.nextToken()
				continue
			}
			break
		}
		p.endRecoveryEpisode()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				p.nextToken()
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}

		start := p.curToken
		diagnosticStart := len(p.diagnostics)
		stmt := p.parseStatement()
		if parsedStatementPresent(stmt) {
			block.Statements = append(block.Statements, stmt)
			p.attachDocumentation(documentation, stmt)
			p.endRecoveryEpisode()
			if p.peekStartsEnclosingDeclaration(opener) {
				// parser_recovery.md § 37.3: a virtual `}` before a
				// top-level declaration keeps that declaration.
				p.addError("unterminated %s", name)
				return block
			}
			p.nextToken()
			continue
		}

		recovery := p.skipStatement()
		block.Statements = append(block.Statements, p.invalidStatement(start, diagnosticStart, recovery))
	}

	if p.curToken.Type == lexer.EOF {
		p.addError("unterminated %s", name)
	}

	return block
}

// peekStartsEnclosingDeclaration reports a top-level declaration keyword at
// the start of a later line in column 1 as the next token: a reliable
// enclosing boundary at which an unterminated block receives a virtual `}`
// instead of absorbing the declaration.
//
// Rules:
//   - rules/compiler/parser_recovery.md — § 37.3 "Missing closing brace"
//   - rules/foundations/grammar.md — § 67A(3) focused recovery
func (p *Parser) peekStartsEnclosingDeclaration(opener lexer.Token) bool {
	next := p.peekToken
	if next.Column != 1 || next.Line <= opener.Line {
		return false
	}
	switch next.Type {
	case lexer.TYPE, lexer.IMPL, lexer.INTERFACE, lexer.ENUM, lexer.STRUCT, lexer.UNIT, lexer.IMPORT, lexer.EXTERN, lexer.MODULE:
		return true
	case lexer.FN:
		return p.tokenAfterPeek() == lexer.IDENT
	}
	return false
}

// rejectChainedAssignment reports `a = b = c`: assignment is a statement and
// produces no value (rules/foundations/grammar.md "Assignment is not
// expression syntax"). The first assignment is retained and the rest of the
// chain on the same line is skipped, so the enclosing block stays intact.
//
// Rules:
//   - rules/foundations/grammar.md — "Assignment is not expression syntax", "Assignment statements"
//   - rules/compiler/parser_recovery.md — "Assignment recovery"
func (p *Parser) rejectChainedAssignment() {
	if !p.isAssignmentOperator(p.peekToken.Type) || p.peekToken.Line != p.curToken.Line {
		return
	}
	operator := p.peekToken
	p.addDiagnostic(compilerdiagnostics.ParserInvalidAssignmentExpr, operator, nil, &operator,
		"assignment is a statement and cannot be chained; write each assignment as its own statement at %d:%d", operator.Line, operator.Column)
	p.skipRestOfStatementLine()
}

func (p *Parser) isReturnTerminator(t lexer.TokenType) bool {
	switch t {
	case lexer.MODULE,
		lexer.COMMENT,
		lexer.IMPORT,
		lexer.TYPE,
		lexer.ENUM,
		lexer.STRUCT,
		lexer.INTERFACE,
		lexer.IMPL,
		lexer.PROPERTY,
		lexer.FN,
		lexer.LET,
		lexer.RETURN,
		lexer.IF,
		lexer.FOR,
		lexer.WHILE,
		lexer.SWITCH,
		lexer.BREAK,
		lexer.CANCEL,
		lexer.CONTINUE,
		lexer.UNSAFE,
		lexer.ASM,
		lexer.DEFER,
		lexer.DISCARD,
		lexer.ASSERT,
		lexer.PANIC:
		return true
	default:
		return false
	}
}

// isReturnTerminatorToken extends hard statement starters with contextual
// checked unreachable so a bare return on the preceding line remains bare.
//
// Rules:
//   - rules/errors/panic.md — § 16(1) "Checked unreachable"
func (p *Parser) isReturnTerminatorToken(token lexer.Token) bool {
	return p.isReturnTerminator(token.Type) ||
		(token.Type == lexer.IDENT && token.Lexeme == contextualUnreachable)
}

func (p *Parser) parseStructStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextStruct)()
	stmt := &ast.StructStatement{
		Token: p.curToken,
	}

	if !p.expectPeek(lexer.IDENT) {
		return nil
	}

	stmt.Name = &ast.Identifier{
		Token: p.curToken,
		Value: p.curToken.Lexeme,
	}
	p.reportFutureStructDeclaration(stmt.Token, stmt.Name.Value)

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	stmt.Fields = p.parseStructFields()

	if !p.expectPeek(lexer.RBRACE) {
		return stmt
	}

	return stmt
}

func (p *Parser) parseStructType() *ast.StructType {
	defer p.withRecoveryContext(RecoveryContextStruct)()
	structType := &ast.StructType{Token: p.curToken}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}

	structType.Fields = p.parseStructFields()

	if !p.expectPeek(lexer.RBRACE) {
		return structType
	}

	return structType
}

// parseRegisterFields parses register layout fields and retains a bit field
// with an invalid width expression when an empty owned bracket suffix can be
// recovered without consuming later fields.
//
// Rules:
//   - rules/declarations/registers.md — "Register field types"
//   - rules/foundations/grammar.md — "Register declaration", RegisterField production
//   - rules/compiler/parser_recovery.md — "Register recovery"
func (p *Parser) parseRegisterFields() []*ast.RegisterField {
	defer p.withRecoveryContext(RecoveryContextRegister)()
	fields := []*ast.RegisterField{}
	if p.peekToken.Type == lexer.RBRACE {
		return fields
	}

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}
		if p.curToken.Type != lexer.IDENT && p.curToken.Type != lexer.UNDERSCORE {
			p.addError("expected register field name, got %q", p.curToken.Lexeme)
			return fields
		}

		field := &ast.RegisterField{
			Token:  p.curToken,
			Name:   &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme},
			Access: ast.RegisterReadWrite,
		}
		if p.peekToken.Type != lexer.COLON {
			p.addError("missing ':' after register field name %q at %d:%d", field.Name.Value, field.Name.Token.Line, field.Name.Token.Column)
			if p.skipMalformedStructField() {
				continue
			}
			return fields
		}
		p.nextToken()

		if !p.expectPeek(lexer.IDENT) {
			return fields
		}
		if p.curToken.Lexeme == contextualBit {
			field.Width = 1
			if p.peekToken.Type == lexer.LBRACKET {
				p.nextToken()
				widthExpression, width, ok := p.parseRegisterWidthExpression("bit field width")
				field.WidthExpression = widthExpression
				if !ok {
					field.Width = 0
					if p.peekToken.Type != lexer.RBRACKET {
						return fields
					}
					p.nextToken()
				} else {
					field.Width = width
					if !p.expectPeek(lexer.RBRACKET) {
						return fields
					}
				}
			}
			if p.peekToken.Type == lexer.LT {
				p.nextToken()
				field.Unit, field.UnitExpression = p.parseUnit()
			}
		} else {
			field.Type = p.parseTypeReference()
		}
		if isRegisterFieldAccessPrefix(p.peekToken) {
			field.Access = p.parseRegisterFieldAccessModifier()
			if isRegisterFieldAccessPrefix(p.peekToken) {
				p.addError("register field %s has more than one access modifier at %d:%d", field.Name.Value, p.peekToken.Line, p.peekToken.Column)
				return fields
			}
		}
		for isRegisterShadowModifier(p.peekToken) && p.peekToken.Line == p.curToken.Line {
			p.nextToken()
			if field.Shadow != "" {
				p.reportShadowModifierConflict("register field "+field.Name.Value, field.Shadow, p.curToken)
				return fields
			}
			field.Shadow = p.curToken.Lexeme
			if isRegisterFieldAccessPrefix(p.peekToken) {
				p.addError("register field %s: the access modifier precedes the shadow modifier at %d:%d", field.Name.Value, p.peekToken.Line, p.peekToken.Column)
				return fields
			}
		}

		fields = append(fields, field)
		p.attachDocumentation(documentation, field)
		p.skipPeekOrdinaryComments()
		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			if p.peekToken.Type == lexer.RBRACE {
				return fields
			}
		case lexer.COMMENT:
			continue
		case lexer.RBRACE:
			return fields
		default:
			if (p.peekToken.Type == lexer.IDENT || p.peekToken.Type == lexer.UNDERSCORE) && p.peekToken.Line > p.curToken.Line {
				continue
			}
			p.addError("expected ',' or '}' after register field at %d:%d", p.peekToken.Line, p.peekToken.Column)
			for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
				p.nextToken()
			}
			return fields
		}
	}

	return fields
}

func isRegisterFieldAccessPrefix(token lexer.Token) bool {
	if token.Type != lexer.IDENT {
		return false
	}
	return token.Lexeme == contextualRead || token.Lexeme == contextualWrite || token.Lexeme == contextualClear
}

// parseRegisterFieldAccessModifier parses the closed hyphenated modifier set
// and rejects the superseded clear-on-read spelling with a focused migration
// diagnostic. The AST stores one normalized fact so later phases do not
// reconstruct it from tokens.
//
// Rules:
//   - rules/declarations/registers.md — § 11.3 "Specialized write semantics"
//   - rules/declarations/registers.md — § 11.4 "Specialized read semantics"
//   - rules/corrections/applied/hardware-register-access-cross-rulebook-correction-20260828.md — § 1.1 "Canonical destructive-read spelling"
func (p *Parser) parseRegisterFieldAccessModifier() ast.RegisterFieldAccess {
	defer p.withRecoveryContext(RecoveryContextRegister)()
	p.nextToken()
	prefix := p.curToken
	if !p.expectPeek(lexer.MINUS) || !p.expectPeek(lexer.IDENT) {
		return ast.RegisterFieldAccess("")
	}
	modifier := prefix.Lexeme + "-" + p.curToken.Lexeme
	if p.peekToken.Type == lexer.MINUS && (modifier == "write-one" || modifier == "write-zero" || modifier == "clear-on") {
		p.nextToken()
		if !p.expectPeek(lexer.IDENT) {
			return ast.RegisterFieldAccess("")
		}
		modifier += "-" + p.curToken.Lexeme
	}
	if modifier == "clear-on-read" {
		p.addError("register field access modifier %q is obsolete; use %q at %d:%d", modifier, "read-clear", prefix.Line, prefix.Column)
		return ast.RegisterFieldAccess("")
	}
	switch ast.RegisterFieldAccess(modifier) {
	case ast.RegisterReadWrite,
		ast.RegisterReadOnly,
		ast.RegisterWriteOnly,
		ast.RegisterWriteOneClear,
		ast.RegisterWriteOneSet,
		ast.RegisterWriteOneToggle,
		ast.RegisterWriteZeroClear,
		ast.RegisterWriteZeroSet,
		ast.RegisterWriteZeroToggle,
		ast.RegisterReadClear,
		ast.RegisterReadSet:
		return ast.RegisterFieldAccess(modifier)
	default:
		p.addError("unknown register field access modifier %q at %d:%d", modifier, prefix.Line, prefix.Column)
		return ast.RegisterFieldAccess("")
	}
}

func (p *Parser) parseRegisterWidth(kind string) (int64, bool) {
	defer p.withRecoveryContext(RecoveryContextRegister)()
	if p.peekToken.Type == lexer.MINUS {
		p.nextToken()
		minus := p.curToken
		if !p.expectPeek(lexer.INT) {
			return 0, false
		}
		width, ok := ast.ParseIntegerLiteralInt64("-" + p.curToken.Lexeme)
		if !ok {
			p.addError("invalid %s %q at %d:%d", kind, "-"+p.curToken.Lexeme, minus.Line, minus.Column)
			return 0, false
		}
		return width, true
	}

	if !p.expectPeek(lexer.INT) {
		return 0, false
	}
	width, ok := ast.ParseIntegerLiteralInt64(p.curToken.Lexeme)
	if !ok {
		p.addError("invalid %s %q at %d:%d", kind, p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
		return 0, false
	}
	return width, true
}

// parseRegisterWidthExpression preserves the complete constant expression, or
// an InvalidExpression for an empty width position. Positivity and constantness
// are semantic properties deliberately checked by Sema. The cached int64 value
// keeps literal AST consumers stable.
//
// Rules:
//   - rules/declarations/registers.md — "Width", "Register field types"
//   - rules/compiler/parser_recovery.md — "Register recovery"
func (p *Parser) parseRegisterWidthExpression(kind string) (ast.Expression, int64, bool) {
	defer p.withRecoveryContext(RecoveryContextRegister)()
	if p.peekToken.Type == lexer.RBRACKET || p.peekToken.Type == lexer.EOF {
		unexpected := p.peekToken
		message := fmt.Sprintf("missing %s at %d:%d", kind, unexpected.Line, unexpected.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, unexpected, nil, &unexpected, "%s", message)
		return p.invalidExpression(unexpected, message, compilerdiagnostics.ParserInvalidExpression), 0, false
	}
	p.nextToken()
	expression := p.parseExpression(LOWEST)
	if expression == nil {
		return nil, 0, false
	}
	width := int64(0)
	if value, ok := parserRegisterLiteralWidth(expression); ok {
		width = value
	}
	return expression, width, true
}

// parserRegisterLiteralWidth only supplies the compatibility cache above. It does
// not decide whether an expression is a legal compile-time constant; that
// decision remains in Sema where named constants are available.
func parserRegisterLiteralWidth(expression ast.Expression) (int64, bool) {
	switch expression := expression.(type) {
	case *ast.IntegerLiteral:
		return ast.ParseIntegerLiteralInt64(expression.Token.Lexeme)
	case *ast.PrefixExpression:
		if expression.Operator != "+" && expression.Operator != "-" {
			return 0, false
		}
		value, ok := parserRegisterLiteralWidth(expression.Right)
		if !ok {
			return 0, false
		}
		if expression.Operator == "-" {
			value = -value
		}
		return value, true
	}
	return 0, false
}

func (p *Parser) parseUnionType() []*ast.UnionVariant {
	defer p.withRecoveryContext(RecoveryContextUnion)()
	variants := []*ast.UnionVariant{}

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}
		if p.curToken.Type != lexer.IDENT {
			p.addError("expected union variant name at %d:%d", p.curToken.Line, p.curToken.Column)
			p.skipBraceBlock()
			return variants
		}

		variant := &ast.UnionVariant{
			Token: p.curToken,
			Name:  &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme},
		}

		if p.peekToken.Type == lexer.LPAREN {
			p.nextToken()
			variant.Payload = p.parseUnionVariantPayload(variant.Token)
		} else if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			variant.PayloadFields = p.parseStructFields()
			if !p.expectPeek(lexer.RBRACE) {
				return variants
			}
		}
		if p.peekToken.Type == lexer.DEFAULT {
			p.nextToken()
			variant.Default = true
			variant.DefaultToken = p.curToken
		}

		variants = append(variants, variant)
		p.attachDocumentation(documentation, variant)
		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
		}
	}

	if !p.expectPeek(lexer.RBRACE) {
		return variants
	}
	return variants
}

func (p *Parser) parseStructFields() []*ast.StructField {
	defer p.withRecoveryContext(RecoveryContextStruct)()
	fields := []*ast.StructField{}

	if p.peekToken.Type == lexer.RBRACE {
		return fields
	}

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		var documentation []lexer.Token

		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}

		if p.curToken.Type == lexer.NEW {
			p.reportNewKeywordName(p.curToken, "a field name")
			return fields
		}
		if p.curToken.Type != lexer.IDENT {
			p.addError("expected struct field name, got %q", p.curToken.Lexeme)
			return fields
		}

		field := &ast.StructField{
			Token: p.curToken,
			Name: &ast.Identifier{
				Token: p.curToken,
				Value: p.curToken.Lexeme,
			},
		}

		if p.peekToken.Type != lexer.COLON {
			// rules/compiler/parser_recovery.md, "Missing field colon": a
			// following type start proves the bounded virtual-colon repair.
			if !isTypeStart(p.peekToken.Type) {
				p.addError("missing ':' after struct field name %q at %d:%d", field.Name.Value, field.Name.Token.Line, field.Name.Token.Column)
				if p.skipMalformedStructField() {
					continue
				}
				return fields
			}
			unexpected := p.peekToken
			p.addDiagnostic(
				compilerdiagnostics.ParserMissingToken,
				unexpected,
				[]lexer.TokenType{lexer.COLON},
				&unexpected,
				"missing ':' after struct field name %q at %d:%d",
				field.Name.Value,
				field.Name.Token.Line,
				field.Name.Token.Column,
			)
			p.nextToken()
		} else {
			p.nextToken()
			// rules/compiler/parser_recovery.md, "Invalid field type": after the
			// field and colon commit this grammar alternative, retain an invalid
			// type node instead of abandoning the field or its later siblings.
			// `unsafe` goes on to parseTypeReference for its MD-059 diagnostic.
			if !isTypeStart(p.peekToken.Type) && p.peekToken.Type != lexer.UNSAFE {
				unexpected := p.peekToken
				p.addDiagnostic(
					compilerdiagnostics.ParserInvalidTypeReference,
					unexpected,
					nil,
					&unexpected,
					"expected struct field type, got %q at %d:%d",
					unexpected.Type,
					unexpected.Line,
					unexpected.Column,
				)
				field.Type = p.invalidTypeReference(unexpected, "")
				p.attachDocumentation(documentation, field)
				fields = append(fields, field)
				if p.skipMalformedStructField() {
					continue
				}
				return fields
			}
			p.nextToken()
		}

		field.Type = p.parseTypeReference()
		if p.isContractStart(p.peekToken) {
			contractStart := p.peekToken
			field.Contract = p.parseContractSequence()
			owner := "a struct field"
			if field.Name != nil {
				owner = "field " + field.Name.Value
			}
			p.reportLegacyInlineContract(contractStart, owner)
		}
		p.attachDocumentation(documentation, field)
		if p.peekToken.Type == lexer.RAW_STRING {
			p.nextToken()
			field.TagToken = p.curToken
			tags, ok := p.parseStructTag(p.curToken)
			if !ok {
				// rules/declarations/struct.md, Field-tag recovery;
				// correction16.md keeps the valid field and synchronizes at its
				// comma instead of discarding every later struct field.
				fields = append(fields, field)
				if p.skipMalformedStructField() {
					continue
				}
				return fields
			}
			field.Tags = tags
		}
		fields = append(fields, field)

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			p.endRecoveryEpisode()
			if p.peekToken.Type == lexer.RBRACE {
				return fields
			}
		case lexer.COMMENT:
			// A comment after a field is trivia, not a separator: the next
			// field still needs the comma (rules/compiler/parser_recovery.md —
			// "Missing comma").
			next, following := p.peekPastComments()
			switch {
			case next.Type == lexer.RBRACE || next.Type == lexer.COMMA || next.Type == lexer.EOF:
			case next.Type == lexer.IDENT && following.Type == lexer.COLON && nextItemOnLaterLine(p.curToken, next):
				p.recoverMissingSeparator(p.curToken, next, "}", "struct field")
			default:
				p.addError("expected ',' or '}' after struct field at %d:%d", next.Line, next.Column)
			}
			continue
		case lexer.RBRACE:
			return fields
		default:
			if p.looksLikeNextStructField() {
				p.recoverMissingSeparator(p.curToken, p.peekToken, "}", "struct field")
				continue
			}
			p.addError("expected ',' or '}' after struct field at %d:%d", p.peekToken.Line, p.peekToken.Column)
			for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
				p.nextToken()
			}
			return fields
		}
	}

	return fields
}

func (p *Parser) skipMalformedStructField() bool {
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() && (p.peekToken.Type == lexer.COMMA || p.peekToken.Type == lexer.RBRACE) {
			break
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	continued := p.peekToken.Type == lexer.COMMA
	if continued {
		p.nextToken()
		end = p.curToken
		skipped++
	}
	p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
	return continued
}

// parseStructTag implements the open-key field-tag grammar from
// rules/declarations/struct.md. correction16.md requires separators to be
// recognized only outside quoted values and malformed quote structure to fail.
func (p *Parser) parseStructTag(token lexer.Token) ([]ast.StructTag, bool) {
	defer p.withRecoveryContext(RecoveryContextStruct)()
	if len(token.Lexeme) < 2 || token.Lexeme[0] != '`' || token.Lexeme[len(token.Lexeme)-1] != '`' {
		p.addError("invalid struct field tag")
		return nil, false
	}
	raw := []rune(token.Lexeme[1 : len(token.Lexeme)-1])
	if len(raw) == 0 {
		return nil, true
	}

	tags := []ast.StructTag{}
	for offset := 0; ; {
		for offset < len(raw) && unicode.IsSpace(raw[offset]) {
			offset++
		}
		if offset == len(raw) {
			return tags, true
		}

		keyStart := offset
		for offset < len(raw) && raw[offset] != ':' && !unicode.IsSpace(raw[offset]) && raw[offset] != '"' {
			offset++
		}
		if offset == keyStart || offset >= len(raw) || raw[offset] != ':' {
			p.addError("invalid struct field tag")
			return nil, false
		}
		key := string(raw[keyStart:offset])
		offset++
		if offset >= len(raw) || raw[offset] != '"' {
			p.addError("invalid struct field tag")
			return nil, false
		}
		offset++

		var value strings.Builder
		closed := false
		for offset < len(raw) {
			ch := raw[offset]
			if ch == '"' {
				offset++
				closed = true
				break
			}
			if ch == '\\' {
				if offset+1 >= len(raw) {
					break
				}
				// Struct tags are nested in a raw Sec literal. Preserve the
				// escape spelling while using it only to find the closing quote.
				value.WriteRune(ch)
				offset++
				value.WriteRune(raw[offset])
				offset++
				continue
			}
			value.WriteRune(ch)
			offset++
		}
		if !closed || offset < len(raw) && !unicode.IsSpace(raw[offset]) {
			p.addError("invalid struct field tag")
			return nil, false
		}

		tags = append(tags, ast.StructTag{
			Key:   key,
			Value: value.String(),
		})
	}
}

func (p *Parser) parseImplStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextImpl)()
	stmt := &ast.ImplStatement{Token: p.curToken}

	if p.peekToken.Type == lexer.EXTENDS {
		p.nextToken()
		stmt.Extends = true
	}
	if !p.expectPeekTypeStart() {
		return nil
	}
	stmt.Target = p.parseTypeReference()
	if stmt.Target != nil && stmt.Target.UnitOnly && stmt.Target.UnitExpression != nil && stmt.Target.UnitExpression.Kind == ast.UnitExpressionName {
		// MD-040: `impl <Unit>` names the unit; Name carries its spelling.
		stmt.Target.Name = stmt.Target.Unit
	}
	if p.peekToken.Type == lexer.IMPLEMENTS {
		p.nextToken()
		implementsToken := p.curToken
		stmt.Implements = p.parseImplementsList()
		if stmt.Implements == nil {
			return nil
		}
		if stmt.Extends {
			p.addInterfacePlacementDiagnostic(implementsToken, "impl extends %s cannot declare interface conformance; place implements on the primary impl at %d:%d", stmt.Target.Name, implementsToken.Line, implementsToken.Column)
			stmt.ConformanceRecovery = &ast.RecoveryInfo{Reported: true, DiagnosticID: compilerdiagnostics.ParserInterfaceConformancePlacement, Start: implementsToken, End: p.curToken}
		}
	}

	if p.peekToken.Type == lexer.FOR {
		p.nextToken()
		invalid := &ast.InvalidStatement{
			Token:   p.curToken,
			Message: "separate impl Interface for Type syntax is not supported; use impl Type implements Interface",
		}
		p.addInterfacePlacementDiagnostic(p.curToken, "%s at %d:%d", invalid.Message, p.curToken.Line, p.curToken.Column)
		invalid.Recovery = &ast.RecoveryInfo{Reported: true, DiagnosticID: compilerdiagnostics.ParserInterfaceConformancePlacement, Start: p.curToken, Message: invalid.Message}
		p.skipUntilBlockStart()
		p.skipCurrentBlock()
		return invalid
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	previousContext := p.recoveryContext
	p.recoveryContext = RecoveryContextMember
	defer func() { p.recoveryContext = previousContext }()

	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.endRecoveryEpisode()
		p.nextToken()
		var documentation []lexer.Token
		if p.curToken.Type == lexer.COMMENT {
			documentation = p.collectLeadingDocumentation()
			if p.curToken.Type == lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF) {
				break
			}
			if p.curToken.Type == lexer.RBRACE || p.curToken.Type == lexer.EOF {
				break
			}
		}

		if p.curToken.Type == lexer.MUT && p.peekToken.Type == lexer.FN {
			p.reportMutFnInImpl()
			p.nextToken()
		}
		switch p.curToken.Type {
		case lexer.TYPE:
			parsed := p.parseTypeDeclStatement()
			typeDecl, ok := parsed.(*ast.TypeDeclStatement)
			if !ok {
				continue
			}
			p.appendImplMember(stmt, documentation, typeDecl)
		case lexer.UNIT:
			parsed := p.parseUnitDeclStatement()
			unitDecl, ok := parsed.(*ast.UnitDeclStatement)
			if !ok {
				continue
			}
			p.appendImplMember(stmt, documentation, unitDecl)
		case lexer.ENUM:
			enum := p.parseEnumDeclaration()
			if enum == nil {
				continue
			}
			p.appendImplMember(stmt, documentation, enum)
		case lexer.UNSAFE:
			if member := p.parseUnsafeImplMethod(); member != nil {
				p.appendImplMember(stmt, documentation, member)
			}
		case lexer.FN:
			fn := p.parseFunctionDeclaration()
			if fn == nil {
				continue
			}
			p.appendImplMember(stmt, documentation, fn)
		case lexer.AT:
			if member := p.parseAttributedImplMember(); member != nil {
				p.appendImplMember(stmt, documentation, member)
			}
		case lexer.IDENT:
			if p.curToken.Lexeme == contextualInit && p.peekToken.Type == lexer.LPAREN {
				initializer := p.parseInitDeclaration()
				if initializer != nil {
					p.appendImplMember(stmt, documentation, initializer)
				}
				continue
			}
			if p.curToken.Lexeme == contextualEvent {
				event := p.parseEventDeclaration()
				if event == nil {
					continue
				}
				p.appendImplMember(stmt, documentation, event)
				continue
			}
			message := "impl block may only contain type, unit, enum, property, event, init, and fn declarations"
			if p.peekToken.Type == lexer.COLON {
				if p.isUnitMetadataName(p.curToken.Lexeme) {
					p.appendImplMember(stmt, documentation, p.parseUnitMetadataDeclaration())
					continue
				}
				message = unitImplFieldMessage(stmt.Target, p.curToken.Lexeme)
			} else if p.isAssignmentOperator(p.peekToken.Type) {
				message = "executable statements are not allowed inside impl"
			}
			start, diagnosticStart := p.curToken, len(p.diagnostics)
			recovery := p.skipInvalidImplMember()
			p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
		case lexer.STATIC:
			if p.peekToken.Type == lexer.FN {
				p.nextToken()
				fn := p.parseFunctionDeclaration()
				if fn == nil {
					continue
				}
				fn.Static = true
				p.appendImplMember(stmt, documentation, fn)
				continue
			}
			if p.peekToken.Type == lexer.LET {
				parsed := p.parseStaticStatement()
				if let, ok := parsed.(*ast.LetStatement); ok {
					p.appendImplMember(stmt, documentation, let)
				}
				continue
			}
			if p.peekToken.Type == lexer.PROPERTY {
				// rules/declarations/static.md, sections 11-12. A static
				// property is an impl member with no implicit receiver.
				p.nextToken()
				property := p.parsePropertyDeclaration()
				if property == nil {
					continue
				}
				property.Static = true
				p.appendImplMember(stmt, documentation, property)
				continue
			}
			start, diagnosticStart := p.curToken, len(p.diagnostics)
			message := "static inside impl must modify fn, let, or property"
			recovery := p.skipInvalidImplMember()
			p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
		case lexer.FREE:
			// rules/declarations/impl.md §19 and grammar.md FreeDeclaration:
			// `free` Block, with no parameters, return type, or name.
			if p.peekToken.Type == lexer.LBRACE {
				free := &ast.FreeDeclaration{Token: p.curToken}
				free.Body = p.parseFunctionBlockStatement()
				if free.Body != nil {
					p.appendImplMember(stmt, documentation, free)
				}
				continue
			}
			start, diagnosticStart := p.curToken, len(p.diagnostics)
			message := "free declarations take no parameters or return type; write free { ... }"
			recovery := p.skipInvalidImplMember()
			p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
		case lexer.PROPERTY:
			property := p.parsePropertyDeclaration()
			if property == nil {
				continue
			}
			p.appendImplMember(stmt, documentation, property)
		case lexer.STRUCT:
			start, diagnosticStart := p.curToken, len(p.diagnostics)
			message := "struct declarations inside impl must use type Name struct"
			recovery := p.skipInvalidImplMember()
			p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
		case lexer.LET:
			// rules/declarations/static.md section 6 and
			// rules/declarations/impl.md section 13 make a direct immutable let
			// the canonical associated-value spelling. Sema retains let mut so
			// it can issue the dedicated mutable-storage diagnostic.
			parsed := p.parseLetStatement()
			switch declaration := parsed.(type) {
			case *ast.LetStatement:
				p.appendImplMember(stmt, documentation, declaration)
			case *ast.LetGroupStatement:
				for index, member := range declaration.Lets {
					if index > 0 {
						documentation = nil
					}
					p.appendImplMember(stmt, documentation, member)
				}
			}
		default:
			message := "impl block may only contain type, unit, enum, property, event, and fn declarations"
			if p.curToken.Type == lexer.IDENT && p.peekToken.Type == lexer.COLON {
				if p.isUnitMetadataName(p.curToken.Lexeme) {
					p.appendImplMember(stmt, documentation, p.parseUnitMetadataDeclaration())
					continue
				}
				message = unitImplFieldMessage(stmt.Target, p.curToken.Lexeme)
			} else if p.curToken.Type == lexer.IDENT && p.isAssignmentOperator(p.peekToken.Type) {
				message = "executable statements are not allowed inside impl"
			}
			start, diagnosticStart := p.curToken, len(p.diagnostics)
			recovery := p.skipInvalidImplMember()
			p.appendImplMember(stmt, documentation, p.invalidMember(start, diagnosticStart, recovery, message))
		}
	}

	if !p.expectPeek(lexer.RBRACE) {
		return stmt
	}

	return stmt
}

// reportMutFnInImpl rejects `mut fn` on an impl method at the current `mut`.
// Only an interface, which has no body to derive from, states receiver
// capability; a concrete method derives it. Parsing continues with the method
// so its body stays checked and no missing-member error follows.
// Rules: rules/declarations/impl.md — "Receiver"; rules/declarations/functions.md
// — interface receiver capability.
func (p *Parser) reportMutFnInImpl() {
	token := p.curToken
	before := len(p.diagnostics)
	p.addDiagnostic(compilerdiagnostics.ParserMutFnInImpl, token, nil, &token,
		"mut fn is only valid in an interface declaration, not on an impl method at %d:%d", token.Line, token.Column)
	if len(p.diagnostics) > before {
		p.diagnostics[len(p.diagnostics)-1].Help = "Write `fn`: the compiler derives a concrete method's receiver mutation from its body."
	}
}

// appendImplMember retains one parsed impl member and consumes any immediately
// preceding documentation group for that declaration.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §5.4 "Documentation comments"
//   - rules/tooling/formatter.md — "Documentation comment"
func (p *Parser) appendImplMember(stmt *ast.ImplStatement, documentation []lexer.Token, member ast.ImplMember) {
	stmt.Members = append(stmt.Members, member)
	p.attachDocumentation(documentation, member)
}

func (p *Parser) parseInitDeclaration() *ast.InitDeclaration {
	defer p.withRecoveryContext(RecoveryContextFunction)()
	initializer := &ast.InitDeclaration{Token: p.curToken}
	// curToken is contextual identifier `init`, peekToken is `(`.
	p.nextToken()
	initializer.ParameterOpen = p.curToken
	initializer.Parameters = p.parseParameters(false)
	if initializer.Parameters == nil {
		return nil
	}
	if isTypeStart(p.peekToken.Type) {
		p.nextToken()
		initializer.ErrorType = p.parseTypeReference()
	}
	initializer.Body = p.parseFunctionBlockStatement()
	if initializer.Body == nil {
		return nil
	}
	return initializer
}

func (p *Parser) parseUnitMetadataDeclaration() *ast.UnitMetadataDeclaration {
	defer p.withRecoveryContext(RecoveryContextUnit)()
	metadata := &ast.UnitMetadataDeclaration{
		Token: p.curToken,
		Name:  p.curToken.Lexeme,
	}
	startLine := p.curToken.Line
	p.nextToken()
	for p.peekToken.Type != lexer.EOF {
		if p.peekToken.Type == lexer.RBRACE {
			return metadata
		}
		if p.peekToken.Line > startLine {
			return metadata
		}
		p.nextToken()
		metadata.Value = append(metadata.Value, p.curToken)
	}
	return metadata
}

func (p *Parser) skipInvalidImplMember() RecoveryEvent {
	return p.skipInvalidImplMemberFrom(p.curToken)
}

func (p *Parser) skipInvalidImplMemberFrom(start lexer.Token) RecoveryEvent {
	end := p.curToken
	skipped := 1
	if start != p.curToken {
		skipped++
	}
	startLine := start.Line
	delimiters := newDelimiterStack()
	delimiters.consume(p.curToken.Type)

	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() && p.peekToken.Type == lexer.RBRACE {
			break
		}
		if delimiters.empty() && p.peekToken.Line > startLine && p.isImplMemberStart(p.peekToken) {
			break
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}

		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

func (p *Parser) skipCurrentBlockRecovery(start lexer.Token) RecoveryEvent {
	if p.curToken.Type != lexer.LBRACE {
		return RecoveryEvent{}
	}
	return p.skipBalancedBlockFrom(start, false)
}

func (p *Parser) parseEventDeclaration() *ast.EventDeclaration {
	defer p.withRecoveryContext(RecoveryContextEvent)()
	event := &ast.EventDeclaration{Token: p.curToken}
	if p.peekToken.Type != lexer.IDENT {
		p.nextToken()
		p.addError("event declaration missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		p.skipInvalidImplMember()
		return nil
	}
	p.nextToken()
	event.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	if p.peekToken.Type != lexer.IDENT || p.peekToken.Lexeme != contextualUsing {
		p.nextToken()
		p.addError("event %s must specify storage with using at %d:%d", event.Name.Value, p.curToken.Line, p.curToken.Column)
		p.skipInvalidImplMember()
		return event
	}
	p.nextToken()
	if p.peekToken.Type != lexer.IDENT {
		p.nextToken()
		p.addError("event %s using missing storage field at %d:%d", event.Name.Value, p.curToken.Line, p.curToken.Column)
		p.skipInvalidImplMember()
		return event
	}
	p.nextToken()
	event.Storage = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	if p.peekToken.Type == lexer.LBRACE {
		// rules/foundations/grammar.md — "Event declaration": no event body
		// syntax exists, so a block is rejected rather than silently skipped;
		// the declaration is retained and the block consumed for recovery.
		p.nextToken()
		p.addError("event %s has no body; `event %s using %s` declares it completely at %d:%d",
			event.Name.Value, event.Name.Value, event.Storage.Value, p.curToken.Line, p.curToken.Column)
		p.skipCurrentBlock()
	}
	return event
}

func (p *Parser) parsePropertyDeclaration() *ast.PropertyDeclaration {
	defer p.withRecoveryContext(RecoveryContextProperty)()
	property := &ast.PropertyDeclaration{Token: p.curToken}

	if p.peekToken.Type != lexer.IDENT {
		p.nextToken()
		if p.curToken.Type == lexer.NEW {
			p.reportNewKeywordName(p.curToken, "a property name")
		} else {
			p.addError("property declaration missing name at %d:%d", p.curToken.Line, p.curToken.Column)
		}
		if p.curToken.Type == lexer.LBRACE {
			p.skipCurrentBlock()
		}
		return nil
	}
	p.nextToken()
	property.Name = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}

	if p.peekToken.Type != lexer.COLON {
		p.nextToken()
		p.addError(
			"expected ':' after property name %s at %d:%d",
			property.Name.Value,
			p.curToken.Line,
			p.curToken.Column,
		)
		if p.curToken.Type == lexer.LBRACE {
			p.skipCurrentBlock()
		} else if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			p.skipCurrentBlock()
		}
		return nil
	}
	p.nextToken()

	if !isTypeStart(p.peekToken.Type) {
		unexpected := p.peekToken
		p.addDiagnostic(
			compilerdiagnostics.ParserInvalidTypeReference,
			unexpected,
			nil,
			&unexpected,
			"property %s missing type after ':' at %d:%d",
			property.Name.Value,
			unexpected.Line,
			unexpected.Column,
		)
		property.Type = p.invalidTypeReference(unexpected, "")
	} else {
		p.nextToken()
		property.Type = p.parseTypeReference()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return property
	}

	// pending is an attachment set written before the next accessor
	// (MD-030); it annotates exactly that get, set or try set.
	var pending []*ast.Attribute
	attachPending := func(token lexer.Token) []*ast.Attribute {
		accepted := p.acceptAttributes(pending, attributeOnAccessor, token)
		pending = nil
		return accepted
	}
	for p.peekToken.Type != lexer.RBRACE && p.peekToken.Type != lexer.EOF {
		p.nextToken()
		switch p.curToken.Type {
		case lexer.AT:
			attributes, attached := p.parseAttributeSet()
			if !attached {
				return property
			}
			pending = append(pending, attributes...)
			continue
		case lexer.GET:
			if property.Getter != nil {
				p.addError("duplicate get in property %q", property.Name.Value)
				if p.peekToken.Type == lexer.LBRACE {
					p.nextToken()
					p.skipCurrentBlock()
				}
				p.skipPropertyRemainder()
				return nil
			}
			if !p.expectPeek(lexer.LBRACE) {
				p.skipPropertyRemainder()
				return nil
			}
			getterToken := p.curToken
			property.Getter = p.parseStatementBlock("property getter")
			if property.Getter == nil {
				p.skipPropertyRemainder()
				return nil
			}
			property.GetterAttributes = attachPending(getterToken)
		case lexer.IDENT:
			if p.curToken.Lexeme != contextualSet {
				p.addError("unexpected token %q in property %s at %d:%d", p.curToken.Lexeme, property.Name.Value, p.curToken.Line, p.curToken.Column)
				p.skipPropertyRemainder()
				return nil
			}
			if property.Setter != nil {
				p.addError("duplicate set in property %q", property.Name.Value)
				if p.peekToken.Type == lexer.IDENT {
					p.nextToken()
				}
				if p.peekToken.Type == lexer.LBRACE {
					p.nextToken()
					p.skipCurrentBlock()
				}
				p.skipPropertyRemainder()
				return nil
			}
			property.Setter = p.parsePropertySetter(property.Name.Value, false)
			if property.Setter == nil {
				p.skipPropertyRemainder()
				return nil
			}
			property.Setter.Attributes = attachPending(property.Setter.Token)
		case lexer.TRY:
			if !p.expectPeekContextualSet() {
				p.skipPropertyRemainder()
				return nil
			}
			if property.Setter != nil {
				p.addError("duplicate set in property %q", property.Name.Value)
				if p.peekToken.Type == lexer.IDENT {
					p.nextToken()
				}
				if p.peekToken.Type == lexer.LBRACE {
					p.nextToken()
					p.skipCurrentBlock()
				}
				p.skipPropertyRemainder()
				return nil
			}
			property.Setter = p.parsePropertySetter(property.Name.Value, true)
			if property.Setter == nil {
				p.skipPropertyRemainder()
				return nil
			}
			property.Setter.Attributes = attachPending(property.Setter.Token)
		case lexer.COMMENT:
			continue
		default:
			p.addError("unexpected token %q in property block at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
			p.skipPropertyRemainder()
			return nil
		}
	}

	for _, attribute := range pending {
		p.addDiagnostic(compilerdiagnostics.UnattachedAttribute, attribute.Name.Token, nil, nil,
			"attribute @%s is not attached to a get, set or try set accessor at %d:%d", attribute.Name.Value, attribute.Name.Token.Line, attribute.Name.Token.Column)
	}
	if property.Getter == nil && property.Setter == nil {
		if property.Type != nil && property.Type.Invalid {
			if p.peekToken.Type == lexer.RBRACE {
				p.nextToken()
			}
			return property
		}
		p.addError("property %q must have get or set", property.Name.Value)
		if p.peekToken.Type == lexer.RBRACE {
			p.nextToken()
		}
		return nil
	}

	if !p.expectPeek(lexer.RBRACE) {
		return property
	}

	return property
}

func (p *Parser) parsePropertySetter(propertyName string, fallible bool) *ast.PropertySetter {
	defer p.withRecoveryContext(RecoveryContextProperty)()
	setter := &ast.PropertySetter{Token: p.curToken, Fallible: fallible}

	if p.peekToken.Type != lexer.IDENT {
		unexpected := p.peekToken
		message := fmt.Sprintf(
			"setter for %s must declare value parameter at %d:%d",
			propertyName,
			unexpected.Line,
			unexpected.Column,
		)
		p.addDiagnostic(
			compilerdiagnostics.ParserUnexpectedToken,
			unexpected,
			[]lexer.TokenType{lexer.IDENT},
			&unexpected,
			"%s",
			message,
		)
		setter.Invalid = true
		setter.Recovery = &ast.RecoveryInfo{
			DiagnosticID: compilerdiagnostics.ParserUnexpectedToken,
			Message:      message,
			Start:        unexpected,
			End:          unexpected,
		}
		if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			setter.Body = p.parseStatementBlock("property setter")
		}
		return setter
	}
	p.nextToken()
	setter.Parameter = &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	// rules/errors/errorhandling.md — §24: `try set value ErrorType { ... }`.
	if fallible && p.peekToken.Type != lexer.LBRACE && p.isTypeNameToken(p.peekToken.Type) {
		p.nextToken()
		setter.ErrorType = p.parseTypeReference()
	}

	if !p.expectPeek(lexer.LBRACE) {
		return nil
	}
	setter.Body = p.parseStatementBlock("property setter")
	if setter.Body == nil {
		return nil
	}

	return setter
}

func (p *Parser) skipCurrentBlock() RecoveryEvent {
	if p.curToken.Type != lexer.LBRACE {
		return RecoveryEvent{}
	}
	return p.skipBalancedBlock(false)
}

func (p *Parser) skipBalancedBlock(reportUnterminated bool) RecoveryEvent {
	return p.skipBalancedBlockFrom(p.curToken, reportUnterminated)
}

func (p *Parser) skipBalancedBlockFrom(start lexer.Token, reportUnterminated bool) RecoveryEvent {
	end, skipped := p.curToken, 1
	if start != p.curToken {
		skipped++
	}
	delimiters := newDelimiterStack(lexer.RBRACE)
	for !delimiters.empty() {
		p.nextToken()
		if p.curToken.Type == lexer.EOF {
			if reportUnterminated {
				p.addError("unterminated block")
			}
			break
		}
		if !delimiters.canConsume(p.curToken.Type) {
			break
		}
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

func (p *Parser) skipBraceBlock() RecoveryEvent {
	if p.curToken.Type != lexer.LBRACE {
		return RecoveryEvent{}
	}
	return p.skipBalancedBlock(true)
}

func (p *Parser) skipPropertyRemainder() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack(lexer.RBRACE)
	for p.peekToken.Type != lexer.EOF && !delimiters.empty() {
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

// parseTypeReference retains an explicitly invalid node for malformed base,
// qualified-name, and unit-annotation forms before delegating valid suffixes.
// A parser diagnostic must never leave a valid-looking shortened type behind.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
//   - rules/foundations/grammar.md — "Type-reference grammar", "Unit annotation"
//
// Rules: rules/foundations/grammar.md — parseTypeReference; rules/tooling/formatter.md — §5.
func (p *Parser) parseTypeReferenceCore() *ast.TypeReference {
	defer p.withRecoveryContext(RecoveryContextType)()
	if p.curToken.Type == lexer.REF {
		return p.parseReferenceTypeReference()
	}

	if p.curToken.Type == lexer.LT {
		token := p.curToken
		unit, unitExpression := p.parseUnit()
		ref := &ast.TypeReference{
			Token:          token,
			Name:           "",
			Unit:           unit,
			UnitExpression: unitExpression,
			UnitOnly:       true,
		}
		if unitExpression == nil {
			return p.markInvalidTypeReference(ref)
		}
		return ref
	}

	if p.curToken.Type == lexer.UNSAFE && p.peekToken.Type != lexer.FN {
		unexpected := p.curToken
		p.addDiagnostic(compilerdiagnostics.ParserInvalidTypeReference, unexpected, nil, &unexpected,
			"expected a type, got `unsafe`: `unsafe` marks declarations and blocks, not types")
		return p.invalidTypeReference(unexpected, "")
	}
	if p.curToken.Type == lexer.UNSAFE && p.peekToken.Type == lexer.FN {
		// MD-059: Sec 0.1 deliberately has no unsafe function type; unsafe
		// is a property of declarations, and foreign callables use c::fn.
		p.addDiagnostic(compilerdiagnostics.ParserInvalidTypeReference, p.curToken, nil, nil,
			"Sec 0.1 has no unsafe function type: `unsafe` belongs to function declarations, not to fn(...) types; call an unsafe function directly inside `unsafe { }` or wrap it in a safe function that discharges its obligations")
		p.nextToken()
		return p.markInvalidTypeReference(p.parseFunctionTypeReference())
	}
	if p.curToken.Type == lexer.FN {
		return p.parseFunctionTypeReference()
	}
	if p.curToken.Type == lexer.MUT || p.curToken.Type == lexer.CONSUME_ARROW {
		return p.parseCapabilityFunctionTypeReference()
	}

	if p.curToken.Type == lexer.LBRACKET {
		return p.parsePrefixSequenceTypeReference()
	}

	if p.curToken.Type == lexer.LPAREN {
		return p.parseParenthesizedTypeReference()
	}

	if p.atForeignQualifier() {
		foreign := p.parseForeignQualifiedName()
		ref := &ast.TypeReference{Token: foreign.Token, Name: foreign.Name, ForeignSeparators: foreign.Separators}
		if !foreign.Valid {
			return p.markInvalidTypeReference(ref)
		}
		return p.parsePostfixTypeReference(ref)
	}

	ref := &ast.TypeReference{
		Token:     p.curToken,
		NameToken: p.curToken,
		Name:      p.curToken.Lexeme,
	}

	for p.peekToken.Type == lexer.DOT {
		p.nextToken()
		if !p.expectPeek(lexer.IDENT) {
			return p.markInvalidTypeReference(ref)
		}
		ref.NameToken = p.curToken
		ref.Name += "." + p.curToken.Lexeme
	}

	if p.peekToken.Type == lexer.LT {
		p.nextToken()

		unit, unitExpression := p.parseUnit()
		ref.Unit = unit
		ref.UnitExpression = unitExpression
		if unitExpression == nil {
			return p.markInvalidTypeReference(ref)
		}
	}

	return p.parsePostfixTypeReference(ref)
}

func (p *Parser) parseParenthesizedTypeReference() *ast.TypeReference {
	token := p.curToken
	if !p.expectPeekTypeStart() {
		return p.invalidTypeReference(token, "")
	}
	ref := p.parseTypeReference()
	if !p.expectPeek(lexer.RPAREN) {
		return p.markInvalidTypeReference(ref)
	}
	ref.Grouping = append(ref.Grouping, ast.TypeGrouping{Open: token, Close: p.curToken})
	return p.parsePostfixTypeReference(ref)
}

func (p *Parser) parseReferenceTypeReference() *ast.TypeReference {
	refToken := p.curToken
	mutable := false
	if p.peekToken.Type == lexer.MUT {
		p.nextToken()
		mutable = true
	}
	if !p.expectPeekTypeStart() {
		ref := p.invalidTypeReference(refToken, "ref")
		ref.Ref = true
		ref.MutableRef = mutable
		return ref
	}
	inner := p.parseTypeReference()
	inner.Ref = true
	inner.MutableRef = mutable
	inner.ReferentToken = inner.Token
	inner.Token = refToken
	return inner
}

// parseFunctionTypeReference retains the complete callable shape but marks the
// outer type invalid when any parameter or return type is an invalid retained
// reference. Composite validity must not hide a diagnosed child failure.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
//   - rules/foundations/grammar.md — "Function type"
func (p *Parser) parseFunctionTypeReference() *ast.TypeReference {
	ref := &ast.TypeReference{
		Token:              p.curToken,
		Name:               "fn",
		FunctionCapability: ast.CallableShared,
	}
	invalidChild := false

	if !p.expectPeek(lexer.LPAREN) {
		return p.markInvalidTypeReference(ref)
	}

	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
		// Callable parameter modes are outside TypeReference: -> fn() void
		// here consumes a shared callable parameter; parentheses can instead
		// make the consuming capability part of its nested type.
		// Rules: rules/foundations/grammar.md — §101; lambda-functions.md — §7.
		consuming, variadic := false, false
		if ref.FunctionVariadic {
			p.addError("variadic function type parameter must be last at %d:%d", p.peekToken.Line, p.peekToken.Column)
			invalidChild = true
		}
		if p.peekToken.Type == lexer.CONSUME_ARROW {
			p.nextToken()
			consuming = true
		}
		if p.peekToken.Type == lexer.SPREAD {
			p.nextToken()
			variadic = true
		}
		if consuming && variadic {
			p.addError("consuming variadic function type parameters are not supported at %d:%d", p.curToken.Line, p.curToken.Column)
			invalidChild = true
		}
		if !p.expectPeekTypeStart() {
			// A missing parameter type at a list boundary is retained as an
			// invalid type so the list, and the declaration around it, keep
			// their structure (rules/compiler/parser_recovery.md — "Missing
			// type", "Invalid nodes").
			if p.peekToken.Type != lexer.COMMA && p.peekToken.Type != lexer.RPAREN {
				return p.markInvalidTypeReference(ref)
			}
			ref.FunctionParameterTypes = append(ref.FunctionParameterTypes, p.invalidTypeReference(p.peekToken, ""))
			ref.FunctionParameterConsuming = append(ref.FunctionParameterConsuming, consuming)
			invalidChild = true
			if p.peekToken.Type == lexer.COMMA {
				p.nextToken()
			}
			continue
		}
		parameterType := p.parseTypeReference()
		ref.FunctionParameterTypes = append(ref.FunctionParameterTypes, parameterType)
		ref.FunctionParameterConsuming = append(ref.FunctionParameterConsuming, consuming)
		ref.FunctionVariadic = ref.FunctionVariadic || variadic
		if parameterType != nil && parameterType.Ref && (consuming || variadic) {
			p.addError("consuming or variadic function type parameter cannot use ref at %d:%d", parameterType.Token.Line, parameterType.Token.Column)
			invalidChild = true
		}
		if parameterType == nil || parameterType.Invalid {
			invalidChild = true
		}

		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
	}

	if !p.expectPeek(lexer.RPAREN) {
		return p.markInvalidTypeReference(ref)
	}

	if !p.expectPeekTypeStart() {
		if p.peekToken.Type == lexer.COMMA || p.peekToken.Type == lexer.RPAREN || p.peekToken.Type == lexer.LBRACE {
			ref.FunctionReturnType = p.invalidTypeReference(p.peekToken, "")
		}
		return p.markInvalidTypeReference(ref)
	}
	ref.FunctionReturnType = p.parseTypeReference()
	ref.ExecutionRequirements = p.parseExecutionRequirements()
	if ref.ExecutionRequirements != nil && ref.ExecutionRequirements.Invalid {
		invalidChild = true
	}
	if ref.FunctionReturnType == nil || ref.FunctionReturnType.Invalid {
		invalidChild = true
	}
	if invalidChild {
		return p.markInvalidTypeReference(ref)
	}

	return ref
}

// parseCapabilityFunctionTypeReference implements the callable type prefixes
// from rules/declarations/lambda-functions.md. Lambda expressions themselves
// still begin with plain fn; mut fn and -> fn are type syntax only.
func (p *Parser) parseCapabilityFunctionTypeReference() *ast.TypeReference {
	prefix := p.curToken
	capability := ast.CallableMutable
	if prefix.Type == lexer.CONSUME_ARROW {
		capability = ast.CallableConsuming
	}
	if !p.expectPeek(lexer.FN) {
		return p.invalidTypeReference(prefix, prefix.Lexeme)
	}
	ref := p.parseFunctionTypeReference()
	ref.Token = prefix
	ref.FunctionCapability = capability
	return ref
}

type typeSequenceSuffix struct {
	slice            bool
	length           int64
	lengthExpression ast.Expression
	token            lexer.Token
}

// parsePostfixTypeReference parses sequence and generic bracket suffixes while
// retaining a marked TypeReference whenever a suffix cannot be completed.
// Later parser stages must not mistake a diagnosed partial suffix for a valid
// nominal type.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
//   - rules/foundations/grammar.md — "Type-reference grammar"
func (p *Parser) parsePostfixTypeReference(ref *ast.TypeReference) *ast.TypeReference {
	suffixes := []typeSequenceSuffix{}

	for p.peekToken.Type == lexer.LBRACKET {
		p.nextToken()
		token := p.curToken
		if isCollectionShapedTypeName(ref.Name) {
			ref = p.parseCollectionShapedTypeReferenceArgs(ref, token)
			if ref.Invalid {
				return ref
			}
			continue
		}
		if ref.Name == "Event" || ref.Name == "EventStorage" {
			ref = p.parseEventTypeReferenceArgs(ref, token)
			if ref.Invalid {
				return ref
			}
			continue
		}

		switch p.peekToken.Type {
		case lexer.RBRACKET:
			p.nextToken()
			suffixes = append(suffixes, typeSequenceSuffix{slice: true, token: token})
		case lexer.INT:
			diagnosticStart := len(p.diagnostics)
			p.nextToken()
			lengthExpr := p.parseExpression(LOWEST)
			if lengthExpr == nil || len(p.diagnostics) > diagnosticStart {
				suffixes = append(suffixes, typeSequenceSuffix{lengthExpression: lengthExpr, token: token})
				if p.peekToken.Type == lexer.RBRACKET {
					p.nextToken()
				}
				return p.markInvalidTypeReference(applyTypeSequenceSuffixes(ref, suffixes))
			}
			var length int64
			if literal, ok := lengthExpr.(*ast.IntegerLiteral); ok {
				if cached, representable := ast.ParseIntegerLiteralInt64(literal.Token.Lexeme); representable {
					length = cached
				}
			}
			// Keep the int64 field only as a checked parser compatibility cache;
			// Sema always consumes the exact expression.
			suffix := typeSequenceSuffix{length: length, lengthExpression: lengthExpr, token: token}
			if !p.expectPeek(lexer.RBRACKET) {
				suffixes = append(suffixes, suffix)
				return p.markInvalidTypeReference(applyTypeSequenceSuffixes(ref, suffixes))
			}
			suffixes = append(suffixes, suffix)
		case lexer.MINUS, lexer.FLOAT, lexer.TRUE, lexer.FALSE:
			diagnosticStart := len(p.diagnostics)
			p.nextToken()
			lengthExpr := p.parseExpression(LOWEST)
			suffix := typeSequenceSuffix{lengthExpression: lengthExpr, token: token}
			if lengthExpr == nil || len(p.diagnostics) > diagnosticStart {
				suffixes = append(suffixes, suffix)
				if p.peekToken.Type == lexer.RBRACKET {
					p.nextToken()
				}
				return p.markInvalidTypeReference(applyTypeSequenceSuffixes(ref, suffixes))
			}
			if !p.expectPeek(lexer.RBRACKET) {
				suffixes = append(suffixes, suffix)
				return p.markInvalidTypeReference(applyTypeSequenceSuffixes(ref, suffixes))
			}
			suffixes = append(suffixes, suffix)
		default:
			diagnosticStart := len(p.diagnostics)
			ref.TypeArgs = p.parseTypeArgs()
			if len(p.diagnostics) > diagnosticStart || p.curToken.Type != lexer.RBRACKET {
				return p.markInvalidTypeReference(applyTypeSequenceSuffixes(ref, suffixes))
			}
			for _, argument := range ref.TypeArgs {
				if argument == nil || argument.Invalid {
					return p.markInvalidTypeReference(applyTypeSequenceSuffixes(ref, suffixes))
				}
			}
			ref.TypeArgumentOpen = token
			ref.TypeArgumentClose = p.curToken
		}
	}

	return applyTypeSequenceSuffixes(ref, suffixes)
}

// applyTypeSequenceSuffixes builds the retained sequence-type nesting after
// the suffix scan, including a final incomplete suffix before it is marked
// invalid by the caller.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
//   - rules/foundations/grammar.md — "Fixed array type", "Owning dynamic array type"
func applyTypeSequenceSuffixes(ref *ast.TypeReference, suffixes []typeSequenceSuffix) *ast.TypeReference {
	for i := len(suffixes) - 1; i >= 0; i-- {
		suffix := suffixes[i]
		ref = &ast.TypeReference{
			Token:                 suffix.token,
			ElementType:           ref,
			Slice:                 suffix.slice,
			ArrayLength:           suffix.length,
			ArrayLengthExpression: suffix.lengthExpression,
		}
	}

	return ref
}

// parseCollectionShapedTypeReferenceArgs retains the collection constructor and
// all completed arguments, marking the enclosing reference invalid when its
// required type/constant argument structure is malformed.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
//   - rules/foundations/grammar.md — "Collection and shaped types"
//   - rules/collections/collections.md — "Compiler-known collection type constructors"
func (p *Parser) parseCollectionShapedTypeReferenceArgs(ref *ast.TypeReference, token lexer.Token) *ast.TypeReference {
	typeCount := collectionShapedTypeArgumentCount(ref.Name)
	for i := 0; i < typeCount; i++ {
		if !p.expectPeekTypeStart() {
			if p.peekToken.Type == lexer.RBRACKET {
				p.nextToken()
			}
			return p.markInvalidTypeReference(ref)
		}
		argument := p.parseTypeReference()
		ref.TypeArgs = append(ref.TypeArgs, argument)
		if argument == nil || argument.Invalid {
			return p.markInvalidTypeReference(ref)
		}
		if i < typeCount-1 {
			if !p.expectPeek(lexer.COMMA) {
				if p.peekToken.Type == lexer.RBRACKET {
					p.nextToken()
				}
				return p.markInvalidTypeReference(ref)
			}
			continue
		}
		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
		}
	}

	// A runtime-shaped owning tensor has one element-type argument followed by
	// the compiler-known metadata type Shape[Rank]. Retain Shape[Rank] as a
	// type argument rather than misclassifying it as a static extent
	// expression; Sema then owns the exact tensor-form validation.
	//
	// Rules:
	//   - rules/collections/shaped-types.md — §3.4 "Runtime-shaped owning tensor"
	if ref.Name == "tensor" && p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == "Shape" {
		p.nextToken()
		shape := p.parseTypeReference()
		ref.TypeArgs = append(ref.TypeArgs, shape)
		if shape == nil || shape.Invalid {
			return p.markInvalidTypeReference(ref)
		}
		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
		}
	}

	for p.peekToken.Type != lexer.RBRACKET && p.peekToken.Type != lexer.EOF {
		diagnosticStart := len(p.diagnostics)
		p.nextToken()
		arg := p.parseExpression(LOWEST)
		if arg == nil || len(p.diagnostics) > diagnosticStart {
			if p.peekToken.Type == lexer.RBRACKET {
				p.nextToken()
			}
			return p.markInvalidTypeReference(ref)
		}
		ref.ConstArgs = append(ref.ConstArgs, arg)
		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
		break
	}

	if !p.expectPeek(lexer.RBRACKET) {
		return p.markInvalidTypeReference(ref)
	}
	ref.TypeArgumentOpen = token
	ref.TypeArgumentClose = p.curToken
	return ref
}

func isCollectionShapedTypeName(name string) bool {
	if lexer.IsContextualCollectionShapedTypeName(name) {
		return true
	}
	switch name {
	case "Shape", "Strides", "TensorLayout", "Axes", "AxisList":
		return true
	default:
		return false
	}
}

func collectionShapedTypeArgumentCount(name string) int {
	if count, ok := lexer.ContextualTypeNameArgumentCount(name); ok {
		return count
	}
	switch name {
	case "Shape", "Strides", "TensorLayout", "Axes", "AxisList":
		return 0
	default:
		return 1
	}
}

// parseEventTypeReferenceArgs retains invalid Event/EventStorage references and
// their completed payload information instead of returning a valid-looking
// type after a malformed payload, capacity, or closing bracket.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
//   - rules/foundations/grammar.md — "Event types"
func (p *Parser) parseEventTypeReferenceArgs(ref *ast.TypeReference, token lexer.Token) *ast.TypeReference {
	if !p.expectPeekTypeStart() {
		if p.peekToken.Type == lexer.RBRACKET {
			p.nextToken()
		}
		return p.markInvalidTypeReference(ref)
	}
	payload := p.parseTypeReference()
	ref.TypeArgs = []*ast.TypeReference{payload}
	if payload == nil || payload.Invalid {
		return p.markInvalidTypeReference(ref)
	}
	if p.peekToken.Type == lexer.COMMA {
		// rules/concurrency/events.md — "Explicit capacity": the capacity is a
		// compile-time value greater than zero, not only an integer literal.
		p.nextToken()
		if !p.isExpressionStart(p.peekToken.Type) {
			p.nextToken()
			p.addError("%s capacity must be a compile-time integer at %d:%d", ref.Name, p.curToken.Line, p.curToken.Column)
			if p.peekToken.Type == lexer.RBRACKET {
				p.nextToken()
			}
			return p.markInvalidTypeReference(ref)
		}
		p.nextToken()
		capacity := p.parseExpression(LOWEST)
		if capacity == nil {
			return p.markInvalidTypeReference(ref)
		}
		ref.EventCapacityExpression = capacity
		ref.EventCapacitySet = true
	}
	if !p.expectPeek(lexer.RBRACKET) {
		return p.markInvalidTypeReference(ref)
	}
	_ = token
	return ref
}

// parsePrefixSequenceTypeReference preserves the compatibility sequence shape
// and propagates an invalid retained element type to the enclosing reference.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes"
//   - rules/foundations/grammar.md — "Prefix sequence compatibility types"
func (p *Parser) parsePrefixSequenceTypeReference() *ast.TypeReference {
	ref := &ast.TypeReference{
		Token: p.curToken,
	}

	if p.peekToken.Type == lexer.INT {
		p.nextToken()
		bigValue, ok := ast.ParseIntegerLiteralLexeme(p.curToken.Lexeme)
		if !ok {
			p.addError("invalid array length %q at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
			return p.markInvalidTypeReference(ref)
		}
		ref.ArrayLengthExpression = &ast.IntegerLiteral{Token: p.curToken, BigValue: bigValue}
		if length, representable := ast.ParseIntegerLiteralInt64(p.curToken.Lexeme); representable {
			ref.ArrayLength = length
		}
	} else {
		ref.Slice = true
	}

	if !p.expectPeek(lexer.RBRACKET) {
		return p.markInvalidTypeReference(ref)
	}
	if !p.expectPeekTypeStart() {
		return p.markInvalidTypeReference(ref)
	}

	ref.ElementType = p.parseTypeReference()
	if ref.ElementType == nil || ref.ElementType.Invalid {
		return p.markInvalidTypeReference(ref)
	}
	length := ""
	if ref.ArrayLengthExpression != nil {
		length = ref.ArrayLengthExpression.String()
	}
	p.reportPrefixSequenceType(ref.Token, length, typeReferenceSpelling(ref.ElementType))

	return ref
}

func (p *Parser) parseUnit() (string, *ast.UnitExpression) {
	defer p.withRecoveryContext(RecoveryContextUnit)()
	if p.curToken.Type != lexer.LT {
		p.addError("expected unit to start with '<', got %q", p.curToken.Lexeme)
		return "", nil
	}

	p.nextToken()

	// A builder keeps this linear when a speculative scan runs far ahead.
	var spelling strings.Builder
	tokens := []lexer.Token{}

	// A unit expression never contains a block or statement delimiter, so
	// the scan stops there instead of reaching a later `>` (BUG-000032): a
	// speculative unit conversion then falls back to a comparison. A unit
	// expression is written on one line, so a line change ends it as well.
	line := p.curToken.Line
	for p.curToken.Type != lexer.GT && p.curToken.Type != lexer.EOF && !isUnitScanBoundary(p.curToken.Type) && p.curToken.Line == line {
		spelling.WriteString(p.curToken.Lexeme)
		tokens = append(tokens, p.curToken)
		p.nextToken()
	}
	unit := spelling.String()

	if p.curToken.Type != lexer.GT {
		p.addError("unterminated unit type")
		return "", nil
	}

	expression, err := parseUnitExpressionTokens(tokens)
	if err != nil {
		p.addError("invalid unit expression %s: %s", unit, err)
		return unit, nil
	}
	expression.Source = unit
	return unit, expression
}

// isUnitScanBoundary reports tokens that end a statement, block, arm or
// list, or are comparison/logical operators, and therefore cannot occur
// inside a unit expression.
// Rules: rules/types/units.md — "Structural unit expressions"; rules/foundations/grammar.md — "Unit conversion expression".
func isUnitScanBoundary(tokenType lexer.TokenType) bool {
	switch tokenType {
	case lexer.LBRACE, lexer.RBRACE, lexer.SEMICOLON, lexer.COMMA, lexer.ASSIGN, lexer.ARROW, lexer.RETURN,
		lexer.EQ, lexer.NEQ, lexer.LT, lexer.LTE, lexer.GTE, lexer.AND, lexer.OR, lexer.NOT:
		return true
	}
	return false
}

// unitSyntaxParser implements the structural grammar in
// rules/types/units.md, "Structural unit expressions". It constructs a
// first-class AST while the outer parser keeps the exact compact source
// spelling used by formatter and diagnostics.
type unitSyntaxParser struct {
	tokens []lexer.Token
	pos    int
}

func parseUnitExpressionTokens(tokens []lexer.Token) (*ast.UnitExpression, error) {
	if len(tokens) == 0 {
		return nil, fmt.Errorf("expected a unit factor")
	}
	p := unitSyntaxParser{tokens: tokens}
	expression, err := p.parseProduct()
	if err != nil {
		return nil, err
	}
	if p.pos != len(p.tokens) {
		return nil, fmt.Errorf("unexpected %q", p.tokens[p.pos].Lexeme)
	}
	return expression, nil
}

func (p *unitSyntaxParser) parseProduct() (*ast.UnitExpression, error) {
	left, err := p.parseFactor()
	if err != nil {
		return nil, err
	}
	for p.pos < len(p.tokens) && (p.tokens[p.pos].Type == lexer.ASTERISK || p.tokens[p.pos].Type == lexer.SLASH) {
		op := p.tokens[p.pos]
		p.pos++
		right, err := p.parseFactor()
		if err != nil {
			return nil, err
		}
		kind := ast.UnitExpressionMultiply
		if op.Type == lexer.SLASH {
			kind = ast.UnitExpressionDivide
		}
		left = &ast.UnitExpression{Token: op, Kind: kind, Left: left, Right: right}
	}
	return left, nil
}

func (p *unitSyntaxParser) parseFactor() (*ast.UnitExpression, error) {
	atom, err := p.parseAtom()
	if err != nil {
		return nil, err
	}
	if p.pos >= len(p.tokens) || p.tokens[p.pos].Type != lexer.BIT_XOR {
		return atom, nil
	}
	token := p.tokens[p.pos]
	p.pos++
	sign := 1
	if p.pos < len(p.tokens) && (p.tokens[p.pos].Type == lexer.PLUS || p.tokens[p.pos].Type == lexer.MINUS) {
		if p.tokens[p.pos].Type == lexer.MINUS {
			sign = -1
		}
		p.pos++
	}
	if p.pos >= len(p.tokens) || p.tokens[p.pos].Type != lexer.INT {
		return nil, fmt.Errorf("unit exponent must be a signed integer")
	}
	exponent64, err := strconv.ParseInt(p.tokens[p.pos].Lexeme, 10, 32)
	if err != nil || exponent64 == 0 {
		return nil, fmt.Errorf("unit exponent must be a non-zero signed integer")
	}
	p.pos++
	return &ast.UnitExpression{Token: token, Kind: ast.UnitExpressionPower, Left: atom, Exponent: sign * int(exponent64)}, nil
}

func (p *unitSyntaxParser) parseAtom() (*ast.UnitExpression, error) {
	if p.pos >= len(p.tokens) {
		return nil, fmt.Errorf("expected a unit factor")
	}
	token := p.tokens[p.pos]
	if token.Type == lexer.LPAREN {
		p.pos++
		expression, err := p.parseProduct()
		if err != nil {
			return nil, err
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos].Type != lexer.RPAREN {
			return nil, fmt.Errorf("expected ')' in unit expression")
		}
		p.pos++
		return &ast.UnitExpression{Token: token, Kind: ast.UnitExpressionGroup, Left: expression}, nil
	}
	if token.Type == lexer.INT && token.Lexeme == "1" {
		p.pos++
		return &ast.UnitExpression{Token: token, Kind: ast.UnitExpressionIdentity}, nil
	}
	if token.Type != lexer.IDENT {
		return nil, fmt.Errorf("expected a unit name, 1, or parenthesized unit expression")
	}
	name := token.Lexeme
	nameToken := token
	p.pos++
	for p.pos+1 < len(p.tokens) && p.tokens[p.pos].Type == lexer.DOT && p.tokens[p.pos+1].Type == lexer.IDENT {
		nameToken = p.tokens[p.pos+1]
		name += "." + p.tokens[p.pos+1].Lexeme
		p.pos += 2
	}
	return &ast.UnitExpression{Token: token, NameToken: nameToken, Kind: ast.UnitExpressionName, Name: name}, nil
}

// parseTypeArgs parses a bracketed generic type-argument list, retaining an
// invalid TypeReference for each malformed argument position and resuming at
// the next top-level comma or closing bracket when possible.
//
// Rules:
//   - rules/declarations/generics.md — "Generic arguments"
//   - rules/foundations/grammar.md — "Generic type arguments"
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
func (p *Parser) parseTypeArgs() []*ast.TypeReference {
	defer p.withRecoveryContext(RecoveryContextGenericArguments)()
	typeArgs := []*ast.TypeReference{}

	for p.peekToken.Type != lexer.EOF {
		if p.peekToken.Type == lexer.RBRACKET {
			if len(typeArgs) == 0 {
				unexpected := p.peekToken
				p.expectPeekTypeStart()
				typeArgs = append(typeArgs, p.invalidTypeReference(unexpected, ""))
			}
			p.nextToken()
			return typeArgs
		}

		if !p.expectPeekTypeStart() {
			unexpected := p.peekToken
			typeArgs = append(typeArgs, p.invalidTypeReference(unexpected, ""))
			if !p.recoverGenericTypeArgument() {
				return typeArgs
			}
			if p.curToken.Type == lexer.RBRACKET {
				return typeArgs
			}
			continue
		}

		typeArgs = append(typeArgs, p.parseTypeReference())

		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
	}

	if !p.expectPeek(lexer.RBRACKET) {
		return typeArgs
	}

	return typeArgs
}

// recoverGenericTypeArgument skips one malformed generic argument without
// consuming a delimiter owned by the surrounding expression or declaration.
// It leaves the current token on a recovered comma or closing bracket.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Generic argument recovery"
func (p *Parser) recoverGenericTypeArgument() bool {
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF {
		next := p.peekToken.Type
		if delimiters.empty() {
			switch next {
			case lexer.COMMA, lexer.RBRACKET:
				p.nextToken()
				return true
			case lexer.RPAREN, lexer.LBRACE:
				return false
			}
		}
		if !delimiters.consume(next) {
			return false
		}
		p.nextToken()
	}
	return false
}

func (p *Parser) parseContractSequence() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contracts := []ast.Contract{}
	var firstToken lexer.Token
	for p.isContractStart(p.peekToken) {
		p.nextToken()
		if len(contracts) == 0 {
			firstToken = p.curToken
		}
		contract := p.parseCurrentContract()
		if contract == nil {
			return nil
		}
		contracts = append(contracts, contract)
	}
	if len(contracts) == 0 {
		return nil
	}
	if len(contracts) == 1 {
		return contracts[0]
	}
	return &ast.ContractList{Token: firstToken, Contracts: contracts}
}

func (p *Parser) parseCurrentContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	switch {
	case p.curToken.Type == lexer.RANGE_KW:
		return p.parseRangeContract()
	case p.curToken.Type == lexer.IN:
		return p.parseMembershipContract()
	case p.curToken.Type == lexer.IDENT:
		switch lexer.ContractWordRoleOf(p.curToken.Lexeme) {
		case lexer.ValueContractWord:
			return p.parseValueContract(p.curToken.Lexeme)
		case lexer.MarkerContractWord:
			return &ast.MarkerContract{Token: p.curToken, Name: p.curToken.Lexeme}
		case lexer.PatternContractWord:
			return p.parseRegexContract()
		case lexer.ScaleContractWord:
			return p.parseScaleContract()
		}
	}
	p.addError("unknown contract %q at %d:%d", p.curToken.Lexeme, p.curToken.Line, p.curToken.Column)
	return nil
}

// parseRegexContract parses `regex Pattern`, retaining the pattern as an
// ordinary constant expression. Whether it is a compile-time string is a Sema
// decision; the parser does not interpret the regular-expression syntax.
//
// Rules:
//   - rules/types/contracts.md — "String and collection contracts"
//   - rules/foundations/grammar.md — "Type contracts" (sequential contracts)
//
// A pattern missing at the end of the type declaration (end of file, a new
// line, or a following statement start) is retained as an invalid expression
// so the declaration and its later siblings survive. A following contract
// word or `default` is a synchronization point, never a pattern.
//
// Recovery: rules/compiler/parser_recovery.md — "Type-contract recovery", "Bounded damage"
func (p *Parser) parseRegexContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.RegexContract{Token: p.curToken}
	if p.isAtTypeDeclEnd() || p.peekToken.Line > p.curToken.Line || p.isContractStart(p.peekToken) || !p.isExpressionStart(p.peekToken.Type) {
		unexpected := p.peekToken
		message := fmt.Sprintf("missing regex contract pattern at %d:%d", unexpected.Line, unexpected.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, unexpected, nil, &unexpected, "%s", message)
		contract.Pattern = p.invalidExpression(unexpected, message, compilerdiagnostics.ParserInvalidExpression)
		return contract
	}
	p.nextToken()
	contract.Pattern = p.parseExpression(LOWEST)
	if contract.Pattern == nil {
		return nil
	}
	return contract
}

// parseMembershipContract retains the complete ordered membership syntax,
// including an empty list, so Sema can issue the canonical type diagnostic
// instead of collapsing the declaration into a generic parser failure.
//
// Rules:
//   - rules/foundations/grammar.md — "Type contracts", MembershipContract
//   - rules/types/contracts.md — "Ordered membership"
//   - rules/types/default_values.md — "Empty in [...] list"
func (p *Parser) parseMembershipContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.MembershipContract{Token: p.curToken}
	if !p.expectPeek(lexer.LBRACKET) {
		return nil
	}
	for p.peekToken.Type != lexer.RBRACKET && p.peekToken.Type != lexer.EOF {
		if !p.expectPeekExpressionStart() {
			return nil
		}
		value := p.parseExpression(LOWEST)
		if value == nil {
			return nil
		}
		contract.Values = append(contract.Values, value)
		if p.peekToken.Type == lexer.COMMA {
			p.nextToken()
			continue
		}
	}
	if !p.expectPeek(lexer.RBRACKET) {
		return nil
	}
	return contract
}

// parseScaleContract parses `scale Expression` (MD-049). A missing argument
// is kept as an invalid expression without consuming a following `range`,
// `default` or other contract, so the declaration survives recovery.
//
// Rules:
//   - rules/foundations/grammar.md — § 17(10)
//   - rules/foundations/lexical_structure.md — § 7.3.1
func (p *Parser) parseScaleContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.MarkerContract{Token: p.curToken, Name: p.curToken.Lexeme}
	if p.isAtTypeDeclEnd() || p.peekToken.Line > p.curToken.Line || p.peekToken.Type == lexer.DEFAULT ||
		p.peekToken.Type == lexer.RANGE_KW || p.isContractStart(p.peekToken) || !p.isExpressionStart(p.peekToken.Type) {
		unexpected := p.peekToken
		message := fmt.Sprintf("missing scale contract argument at %d:%d", unexpected.Line, unexpected.Column)
		p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, unexpected, nil, &unexpected, "%s", message)
		contract.Value = p.invalidExpression(unexpected, message, compilerdiagnostics.ParserInvalidExpression)
		return contract
	}
	p.nextToken()
	contract.Value = p.parseExpression(LOWEST)
	if contract.Value == nil {
		return nil
	}
	return contract
}

func (p *Parser) parseValueContract(name string) ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.MarkerContract{Token: p.curToken, Name: name}
	if !p.expectPeekExpressionStart() {
		return nil
	}
	contract.Value = p.parseExpression(LOWEST)
	if contract.Value == nil {
		return nil
	}
	return contract
}

func (p *Parser) expectPeekExpressionStart() bool {
	if p.isExpressionStart(p.peekToken.Type) {
		p.nextToken()
		return true
	}
	unexpected := p.peekToken
	p.addDiagnostic(
		compilerdiagnostics.ParserInvalidExpression,
		unexpected,
		nil,
		&unexpected,
		"expected next token to be expression, got %q at %d:%d",
		unexpected.Type,
		unexpected.Line,
		unexpected.Column,
	)
	return false
}

// parseRangeContract parses `range [Expression] RangeOperator [Expression]`.
// Each bound is an ordinary expression; the owning semantic rule evaluates it
// in a SemanticCompileTimeRequiredContext. Expression parsing stops at the
// range operator because ranges are not infix operators, so
// `MinimumPort..MaximumPort` yields two bounds. An upper bound must start on
// the operator's line and cannot be `default` or a following contract word,
// which keeps an open-ended range (`range 1..`) unambiguous.
//
// Rules:
//   - rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md — §§ 3.11–3.14, 3.40
//   - rules/foundations/grammar.md — "Type contracts", RangeContract
//   - rules/compiler/parser_recovery.md — "Type-contract recovery", "Range contract"
func (p *Parser) parseRangeContract() ast.Contract {
	defer p.withRecoveryContext(RecoveryContextContract)()
	contract := &ast.RangeContract{
		Token: p.curToken,
	}

	if p.isRangeContractBoundStart(p.peekToken) {
		p.nextToken()
		contract.Min = p.parseExpression(LOWEST)
		if contract.Min == nil {
			return nil
		}
		// `1...` is a misspelled range operator, not a spread bound.
		if spread, ok := contract.Min.(*ast.SpreadExpression); ok {
			p.addError("expected range operator ('..' or '..<'), got %q at %d:%d", spread.Token.Lexeme, spread.Token.Line, spread.Token.Column)
			return nil
		}
	}

	if !p.expectPeekRangeOperator() {
		return nil
	}

	contract.Exclusive = p.curToken.Type == lexer.RANGE_EXCLUSIVE

	if !p.isAtTypeDeclEnd() && p.peekToken.Line == p.curToken.Line && p.isRangeContractBoundStart(p.peekToken) {
		p.nextToken()
		contract.Max = p.parseExpression(LOWEST)
		if contract.Max == nil {
			return nil
		}
	}

	if !p.requireRangeBound(contract) {
		return nil
	}

	return contract
}

// isRangeContractBoundStart reports whether token starts a range bound
// expression rather than the range operator, `default`, or another contract.
func (p *Parser) isRangeContractBoundStart(token lexer.Token) bool {
	// MD-049 § 14(4): an identifier spelled `scale` that can be a bound
	// expression is one (`range 0..scale`); write `scale N range 0..` for an
	// open bound with a scale contract.
	if token.Type == lexer.IDENT && lexer.ContractWordRoleOf(token.Lexeme) == lexer.ScaleContractWord {
		return true
	}
	if token.Type == lexer.RANGE || token.Type == lexer.RANGE_EXCLUSIVE || token.Type == lexer.DEFAULT || p.isContractStart(token) {
		return false
	}
	return p.isExpressionStart(token.Type)
}

func (p *Parser) parseNumberLiteral() ast.Expression {
	switch p.curToken.Type {
	case lexer.INT:
		value, ok := ast.ParseIntegerLiteralInt64(p.curToken.Lexeme)
		if !ok {
			p.addError("could not parse integer %q", p.curToken.Lexeme)
			return nil
		}

		return &ast.IntegerLiteral{
			Token: p.curToken,
			Value: value,
		}

	case lexer.FLOAT:
		value, ok := ast.ParseFloatLiteralFloat64(p.curToken.Lexeme)
		if !ok {
			p.addError("could not parse float %q", p.curToken.Lexeme)
			return nil
		}

		return &ast.FloatLiteral{
			Token: p.curToken,
			Value: value,
		}

	default:
		p.addError("expected number, got %q", p.curToken.Lexeme)
		return nil
	}
}

func (p *Parser) parseDottedPath() string {
	path := p.curToken.Lexeme

	for p.peekToken.Type == lexer.DOT {
		p.nextToken()

		if !isPathSegmentToken(p.peekToken.Type) {
			p.addError("expected next token to be %q, got %q at %d:%d", lexer.IDENT, p.peekToken.Type, p.peekToken.Line, p.peekToken.Column)
			return path
		}
		p.nextToken()

		path += "." + p.curToken.Lexeme
	}

	return path
}

func isPathSegmentToken(tokenType lexer.TokenType) bool {
	switch tokenType {
	case lexer.IDENT,
		lexer.IMPL,
		lexer.INTERFACE,
		lexer.IMPLEMENTS,
		lexer.TYPE,
		lexer.UNIT,
		lexer.STRUCT,
		lexer.ENUM,
		lexer.UNION,
		lexer.FN,
		lexer.LET,
		lexer.FOR,
		lexer.WHILE,
		lexer.MATCH,
		lexer.SWITCH:
		return true
	default:
		return false
	}
}

func (p *Parser) expectPeek(t lexer.TokenType) bool {
	if p.peekToken.Type == t {
		p.nextToken()
		if isClosingDelimiter(t) {
			p.endRecoveryEpisode()
		}
		return true
	}

	unexpected := p.peekToken
	if t == lexer.IDENT && unexpected.Type == lexer.NEW {
		p.reportNewKeywordName(unexpected, "a name")
		return false
	}
	p.addDiagnostic(
		compilerdiagnostics.ParserMissingToken,
		unexpected,
		[]lexer.TokenType{t},
		&unexpected,
		"expected next token to be %q, got %q at %d:%d",
		t,
		unexpected.Type,
		unexpected.Line,
		unexpected.Column,
	)

	return false
}

func (p *Parser) expectPeekTypeStart() bool {
	// `unsafe` in a type position is diagnosed by parseTypeReference: Sec 0.1
	// has no unsafe function type (MD-059).
	if isTypeStart(p.peekToken.Type) || p.peekToken.Type == lexer.UNSAFE {
		p.nextToken()
		return true
	}

	unexpected := p.peekToken
	p.addDiagnostic(
		compilerdiagnostics.ParserInvalidTypeReference,
		unexpected,
		nil,
		&unexpected,
		"expected next token to be type, got %q at %d:%d",
		unexpected.Type,
		unexpected.Line,
		unexpected.Column,
	)

	return false
}

func (p *Parser) expectPeekContextualSet() bool {
	if p.peekToken.Type == lexer.IDENT && p.peekToken.Lexeme == contextualSet {
		p.nextToken()
		return true
	}
	p.addError("expected 'set', got %q at %d:%d", p.peekToken.Lexeme, p.peekToken.Line, p.peekToken.Column)
	return false
}

func (p *Parser) nextToken() {
	p.curToken = p.peekToken
	p.peekToken = p.l.NextToken()
	p.recordSourceToken(p.peekToken)
	for p.peekToken.Type == lexer.COMMENT && (p.skipExpressionComments || p.isInlineBlockComment(p.peekToken)) {
		p.peekToken = p.l.NextToken()
		p.recordSourceToken(p.peekToken)
	}
	p.collectLexerDiagnostics()
}

// isInlineBlockComment reports a one-line `/* ... */` with code before it and
// more code after it on the same line, such as `c: int /* note */,` or
// `a /* note */ + b`. Such a comment is inline trivia inside a construct: it
// stays in the recorded source tokens (comment attachment and the formatter
// keep it) but never splits the construct for the grammar. Trailing and
// standalone comments keep their existing handling.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§5.4–5.5 comments and preservation
//   - rules/tooling/formatter.md — § 12(9a) inline, trailing and standalone comments
func (p *Parser) isInlineBlockComment(comment lexer.Token) bool {
	if !strings.HasPrefix(comment.Lexeme, "/*") || strings.ContainsAny(comment.Lexeme, "\r\n") {
		return false
	}
	previous := p.curToken
	if previous.Type == "" || previous.Type == lexer.EOF || previous.Type == lexer.COMMENT {
		return false
	}
	previousEnd := previous.EndLine
	if previousEnd == 0 {
		previousEnd = previous.Line
	}
	if previousEnd != comment.Line {
		return false
	}
	state := p.l.Snapshot()
	next := p.l.NextToken()
	p.l.Restore(state)
	return next.Type != lexer.EOF && next.Line == comment.Line
}

func (p *Parser) collectLexerDiagnostics() {
	diagnostics := p.l.Diagnostics()
	for p.lexerDiagnostics < len(diagnostics) {
		diagnostic := diagnostics[p.lexerDiagnostics]
		p.lexerDiagnostics++
		p.addDiagnostic(diagnostic.ID, diagnostic.Primary, nil, nil, "%s", diagnostic.Message)
	}
}

// lexerDiagnosticForToken keeps an already diagnosed ILLEGAL token under
// lexer ownership when Pratt parsing retains it as an InvalidExpression. This
// prevents a second parser diagnostic after a stable statement boundary while
// still preserving the malformed token for Sema and tooling.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Lexer errors"
//   - rules/compiler/parser_recovery.md — "Parser error episodes"
//   - rules/foundations/lexical_structure.md — §20 "Lexical errors"
func (p *Parser) lexerDiagnosticForToken(token lexer.Token) (Diagnostic, bool) {
	for index := len(p.diagnostics) - 1; index >= 0; index-- {
		diagnostic := p.diagnostics[index]
		definition, known := compilerdiagnostics.Lookup(diagnostic.ID)
		if !known || definition.Family != "lexer" {
			continue
		}
		primary := diagnostic.Primary
		if primary.File == token.File && primary.Line == token.Line && primary.Column == token.Column && primary.Lexeme == token.Lexeme {
			return diagnostic, true
		}
	}
	return Diagnostic{}, false
}

func (p *Parser) addError(format string, args ...any) {
	p.addDiagnostic(compilerdiagnostics.ParserSyntaxError, p.curToken, nil, nil, format, args...)
}

func (p *Parser) addDiagnostic(id string, primary lexer.Token, expected []lexer.TokenType, unexpected *lexer.Token, format string, args ...any) {
	if p.limitReached {
		return
	}
	// Interpolation re-lexes source already seen by the outer lexer. The
	// same lexical error stays one occurrence even if its syntax owner differs.
	// Rules: rules/compiler/parser_recovery.md §§14,17 (lexer errors).
	if definition, known := compilerdiagnostics.Lookup(id); known && definition.Family == "lexer" {
		if existing, found := p.lexerDiagnosticForToken(primary); found && existing.ID == id {
			return
		}
	}
	context := p.currentRecoveryContext()
	key := diagnosticKey{id: id, file: primary.File, line: primary.Line, column: primary.Column, context: context}
	if _, duplicate := p.diagnosticKeys[key]; duplicate {
		return
	}
	location := diagnosticLocation{file: primary.File, line: primary.Line, column: primary.Column, context: context}
	if p.activeEpisode != 0 && p.hasEpisodePrimary && p.episodePrimary == location {
		return
	}
	if len(p.diagnostics) == maxParserDiagnostics-1 {
		id = compilerdiagnostics.ParserRecoveryLimit
		expected = nil
		unexpected = nil
		format = "parser diagnostic limit reached after %d errors at %d:%d"
		args = []any{maxParserDiagnostics, primary.Line, primary.Column}
		p.limitReached = true
		key.id = id
	}
	episode := p.ensureRecoveryEpisode()
	if !p.hasEpisodePrimary {
		p.episodePrimary = location
		p.hasEpisodePrimary = true
	}
	message := fmt.Sprintf(format, args...)
	diagnosticIndex := len(p.diagnostics)
	p.errors = append(p.errors, message)
	p.diagnostics = append(p.diagnostics, Diagnostic{
		ID:         id,
		Message:    message,
		Primary:    primary,
		Expected:   append([]lexer.TokenType(nil), expected...),
		Unexpected: unexpected,
		Context:    context,
		Episode:    episode,
	})
	p.diagnosticKeys[key] = struct{}{}
	if id == compilerdiagnostics.ParserMissingToken && len(expected) > 0 {
		p.recovery = append(p.recovery, RecoveryEvent{
			Kind:            RecoveryInsertMissingToken,
			Confidence:      RecoveryUnambiguous,
			DiagnosticID:    id,
			diagnosticIndex: diagnosticIndex,
			Start:           primary,
			End:             primary,
			Expected:        append([]lexer.TokenType(nil), expected...),
			Context:         context,
			Episode:         episode,
		})
	}
}

func (p *Parser) ensureRecoveryEpisode() int {
	if p.activeEpisode == 0 {
		p.nextEpisode++
		p.activeEpisode = p.nextEpisode
	}
	return p.activeEpisode
}

func (p *Parser) endRecoveryEpisode() {
	p.activeEpisode = 0
	p.episodePrimary = diagnosticLocation{}
	p.hasEpisodePrimary = false
}

func isClosingDelimiter(t lexer.TokenType) bool {
	return t == lexer.RPAREN || t == lexer.RBRACKET || t == lexer.RBRACE
}

func (p *Parser) rollbackErrors(count int) {
	p.errors = p.errors[:count]
	p.diagnostics = p.diagnostics[:count]
	if count < maxParserDiagnostics {
		p.limitReached = false
	}
	out := p.recovery[:0]
	for _, event := range p.recovery {
		if event.diagnosticIndex >= 0 && event.diagnosticIndex >= count {
			continue
		}
		out = append(out, event)
	}
	p.recovery = out
	p.diagnosticKeys = make(map[diagnosticKey]struct{}, len(p.diagnostics))
	p.nextEpisode = 0
	for _, diagnostic := range p.diagnostics {
		p.diagnosticKeys[diagnosticKey{
			id: diagnostic.ID, file: diagnostic.Primary.File,
			line: diagnostic.Primary.Line, column: diagnostic.Primary.Column,
			context: diagnostic.Context,
		}] = struct{}{}
		if diagnostic.Episode > p.nextEpisode {
			p.nextEpisode = diagnostic.Episode
		}
	}
	p.endRecoveryEpisode()
}

func (p *Parser) addWarning(format string, args ...any) {
	p.warnings = append(p.warnings, fmt.Sprintf(format, args...))
}

func trimStringQuotes(s string) string {
	if unquoted, ok := lexer.DecodeStringLiteral(s); ok {
		return unquoted
	}

	return s
}

func trimCharQuotes(s string) string {
	if unquoted, ok := lexer.DecodeCharacterLiteral(s); ok {
		return unquoted
	}

	return s
}

// skipStatement consumes a failed statement up to the next reliable
// boundary: a following declaration at top level, the closing brace of the
// enclosing block, a statement start on a later line, or an unbalanced
// delimiter. An owned boundary (declaration, statement, or closing brace)
// stays current for its owner even when it is the last token of the file;
// otherwise the skip advances onto the end of the file.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "General statement synchronization", "Recovery goals"
func (p *Parser) skipStatement() RecoveryEvent {
	start := p.curToken
	end := start
	skipped := 1
	delimiters := newDelimiterStack()
	delimiters.consume(p.curToken.Type)

	boundary := false
	for p.peekToken.Type != lexer.EOF {
		if p.recoveryContext == RecoveryContextTopLevel && p.peekToken.Line > start.Line && isOuterDeclarationRecoveryStart(p.peekToken.Type, !delimiters.empty()) {
			p.nextToken()
			boundary = true
			break
		}
		if delimiters.empty() && p.peekToken.Type == lexer.RBRACE {
			p.nextToken()
			boundary = true
			break
		}
		if delimiters.empty() && p.peekToken.Line > start.Line && p.isStatementStart(p.peekToken.Type) {
			p.nextToken()
			boundary = true
			break
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			p.nextToken()
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	if !boundary && p.peekToken.Type == lexer.EOF && p.curToken.Type != lexer.EOF {
		p.nextToken()
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

// invalidStatement retains a recovered statement. A node carrying Recovery
// is always backed by a parser diagnostic, so Sema never reports it again; a
// failure that produced no diagnostic reports one here.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Invalid AST nodes", "Diagnostic deduplication"
func (p *Parser) invalidStatement(start lexer.Token, diagnosticStart int, recovery RecoveryEvent) *ast.InvalidStatement {
	message := "invalid statement"
	diagnosticID := compilerdiagnostics.ParserInvalidStatement
	if diagnosticStart < len(p.diagnostics) {
		diagnostic := p.diagnostics[diagnosticStart]
		message = diagnostic.Message
		diagnosticID = diagnostic.ID
	} else {
		p.addDiagnostic(diagnosticID, start, nil, nil, "%s", message)
	}
	return &ast.InvalidStatement{
		Token:   start,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			Reported:     true,
			DiagnosticID: diagnosticID,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

func (p *Parser) invalidDeclaration(start lexer.Token, diagnosticStart int, recovery RecoveryEvent) *ast.InvalidDeclaration {
	message := "invalid declaration"
	if diagnosticStart < len(p.diagnostics) {
		message = p.diagnostics[diagnosticStart].Message
	} else {
		p.addDiagnostic(compilerdiagnostics.ParserInvalidDeclaration, start, nil, nil, "%s", message)
	}
	return &ast.InvalidDeclaration{
		Token:   start,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			Reported:     true,
			DiagnosticID: compilerdiagnostics.ParserInvalidDeclaration,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

func (p *Parser) invalidMember(start lexer.Token, diagnosticStart int, recovery RecoveryEvent, fallback string) *ast.InvalidMember {
	message := fallback
	reported := diagnosticStart < len(p.diagnostics)
	if reported {
		message = p.diagnostics[diagnosticStart].Message
	}
	return &ast.InvalidMember{
		Token:   start,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			Reported:     reported,
			DiagnosticID: compilerdiagnostics.ParserInvalidBlockMember,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

func (p *Parser) invalidPattern(start lexer.Token, diagnosticStart int, recovery RecoveryEvent) *ast.InvalidPattern {
	message := "invalid pattern"
	if diagnosticStart < len(p.diagnostics) {
		message = p.diagnostics[diagnosticStart].Message
	}
	return &ast.InvalidPattern{
		Token:   start,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			DiagnosticID: compilerdiagnostics.ParserInvalidPattern,
			Message:      message,
			Start:        recovery.Start,
			End:          recovery.End,
			Skipped:      recovery.Skipped,
		},
	}
}

func (p *Parser) invalidMatchPattern(start lexer.Token, diagnosticStart int, recovery RecoveryEvent) *ast.MatchPattern {
	message := "invalid match pattern"
	if diagnosticStart < len(p.diagnostics) {
		message = p.diagnostics[diagnosticStart].Message
	}
	return &ast.MatchPattern{
		Token: start, Kind: ast.MatchPatternInvalid, Invalid: true,
		Recovery: &ast.RecoveryInfo{
			DiagnosticID: compilerdiagnostics.ParserInvalidPattern,
			Message:      message, Start: recovery.Start, End: recovery.End, Skipped: recovery.Skipped,
		},
	}
}

func (p *Parser) recordSkippedRecovery(start, end lexer.Token, skipped int, confidence RecoveryConfidence) RecoveryEvent {
	event := RecoveryEvent{
		Kind:            RecoverySkipTokens,
		Confidence:      confidence,
		Start:           start,
		End:             end,
		Skipped:         skipped,
		Context:         p.currentRecoveryContext(),
		Episode:         p.activeEpisode,
		diagnosticIndex: -1,
	}
	if p.activeEpisode != 0 && len(p.diagnostics) > 0 {
		diagnosticIndex := len(p.diagnostics) - 1
		diagnostic := p.diagnostics[diagnosticIndex]
		if diagnostic.Episode == p.activeEpisode {
			event.DiagnosticID = diagnostic.ID
			event.Context = diagnostic.Context
			event.diagnosticIndex = diagnosticIndex
		}
	}
	p.recovery = append(p.recovery, event)
	p.endRecoveryEpisode()
	return event
}

func (p *Parser) invalidExpression(token lexer.Token, message string, diagnosticID string) *ast.InvalidExpression {
	return &ast.InvalidExpression{
		Token:   token,
		Message: message,
		Recovery: &ast.RecoveryInfo{
			DiagnosticID: diagnosticID,
			Message:      message,
			Start:        token,
			End:          token,
		},
	}
}

func (p *Parser) invalidTypeReference(token lexer.Token, name string) *ast.TypeReference {
	message := "invalid type reference"
	diagnosticID := compilerdiagnostics.ParserInvalidTypeReference
	if len(p.diagnostics) > 0 {
		diagnostic := p.diagnostics[len(p.diagnostics)-1]
		message = diagnostic.Message
		diagnosticID = diagnostic.ID
	}
	return &ast.TypeReference{
		Token:   token,
		Name:    name,
		Invalid: true,
		Recovery: &ast.RecoveryInfo{
			DiagnosticID: diagnosticID,
			Message:      message,
			Start:        token,
			End:          token,
		},
	}
}

func (p *Parser) markInvalidTypeReference(ref *ast.TypeReference) *ast.TypeReference {
	if ref == nil {
		return p.invalidTypeReference(p.curToken, "")
	}
	invalid := p.invalidTypeReference(ref.Token, ref.Name)
	ref.Invalid = true
	ref.Recovery = invalid.Recovery
	return ref
}

func (p *Parser) isAtEnd() bool {
	return p.curToken.Type == lexer.EOF
}

func (p *Parser) isAtTypeDeclEnd() bool {
	return p.peekToken.Type == lexer.EOF || p.isStatementStart(p.peekToken.Type)
}

func (p *Parser) parseAssignmentStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextAssignment)()
	stmt := &ast.AssignmentStatement{Token: p.curToken, Ownership: ast.OwnershipCopy}

	stmt.Target = p.parseExpression(LOWEST)
	if stmt.Target == nil {
		return nil
	}

	if !p.expectPeekAssignmentOperator() {
		return nil
	}

	stmt.Operator = p.curToken.Lexeme
	if p.curToken.Type == lexer.MOVE_ASSIGN {
		stmt.Ownership = ast.OwnershipMove
	}
	stmt.Value = p.parseAssignmentValue(p.curToken, false)
	if stmt.Value == nil {
		return nil
	}
	p.rejectChainedAssignment()

	return stmt
}

// parseTryAssignmentStatement parses both locally handled and naked fallible
// assignments. A missing handler is semantic propagation, not parser recovery.
//
// Rules:
//   - rules/foundations/grammar.md — TryAssignmentStatement
//   - rules/errors/errorhandling.md — §23 "Fallible assignment"
//   - rules/tooling/formatter.md — §§5,19(2–6) real handler-list provenance
func (p *Parser) parseTryAssignmentStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextTry)()
	stmt := &ast.TryAssignmentStatement{Token: p.curToken}

	p.nextToken()
	previousStopBeforeBrace := p.stopBeforeBrace
	p.stopBeforeBrace = true
	target := p.parseExpression(LOWEST)
	p.stopBeforeBrace = previousStopBeforeBrace
	if target == nil {
		return nil
	}

	if invalid := p.rejectIndexedDeclarationMutation(target, stmt.Token, true); invalid != nil {
		return invalid
	}

	if !p.isAssignmentOperator(p.peekToken.Type) {
		tryExpr := &ast.TryExpression{Token: stmt.Token, Expression: target}
		if p.peekToken.Type == lexer.LBRACE {
			p.nextToken()
			tryExpr.HandlersOpen = p.curToken
			tryExpr.Handlers = p.parseTryHandlerBlock()
			if tryExpr.Handlers == nil {
				return nil
			}
		}
		return &ast.ExpressionStatement{Token: stmt.Token, Expression: tryExpr}
	}

	if !p.expectPeekAssignmentOperator() {
		return nil
	}

	assignment := &ast.AssignmentStatement{
		Token:     expressionToken(target),
		Target:    target,
		Operator:  p.curToken.Lexeme,
		Ownership: ast.OwnershipCopy,
	}
	if p.curToken.Type == lexer.MOVE_ASSIGN {
		assignment.Ownership = ast.OwnershipMove
	}
	assignment.Value = p.parseAssignmentValue(p.curToken, true)
	if assignment.Value == nil {
		return nil
	}
	stmt.Assignment = assignment
	if p.peekToken.Type == lexer.LBRACE {
		p.nextToken()
		stmt.HandlersOpen = p.curToken
		stmt.Handlers = p.parseTryHandlerBlock()
		if stmt.Handlers == nil {
			return nil
		}
	}
	return stmt
}

func (p *Parser) parseExpressionOrAssignmentStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextExpression)()
	token := p.curToken
	expr := p.parseExpression(LOWEST)
	if expr == nil {
		return nil
	}
	if p.isPostfixMutationAlias(p.peekToken.Type) && p.peekToken.Line == p.curToken.Line {
		return p.parsePostfixMutationAlias(token, expr)
	}

	if invalid := p.rejectIndexedDeclarationMutation(expr, token, false); invalid != nil {
		return invalid
	}

	if !p.isAssignmentOperator(p.peekToken.Type) {
		return &ast.ExpressionStatement{Token: token, Expression: expr}
	}

	stmt := &ast.AssignmentStatement{Token: token, Target: expr, Ownership: ast.OwnershipCopy}
	p.nextToken()
	stmt.Operator = p.curToken.Lexeme
	if p.curToken.Type == lexer.MOVE_ASSIGN {
		stmt.Ownership = ast.OwnershipMove
	}
	stmt.Value = p.parseAssignmentValue(p.curToken, false)
	if stmt.Value == nil {
		return nil
	}
	p.rejectChainedAssignment()

	return stmt
}

// parseAssignmentValue retains an explicit invalid source expression when a
// reliable boundary immediately follows an assignment operator. The boundary
// remains unconsumed for the enclosing block or list parser. Try assignments
// may additionally stop a valid expression before their handler brace.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Assignment recovery"
//   - rules/compiler/parser_recovery.md — "Missing right expression"
//   - rules/compiler/parser_recovery.md — "Expression recovery"
func (p *Parser) parseAssignmentValue(operator lexer.Token, stopBeforeBrace bool) ast.Expression {
	defer p.withRecoveryContext(RecoveryContextAssignment)()
	if isMissingOperandBoundary(p.peekToken.Type) {
		return p.missingOperandExpression(operator, p.peekToken)
	}
	p.nextToken()
	previousStopBeforeBrace := p.stopBeforeBrace
	if stopBeforeBrace {
		p.stopBeforeBrace = true
	}
	value := p.parseExpression(LOWEST)
	p.stopBeforeBrace = previousStopBeforeBrace
	return value
}

// parsePostfixMutationAlias converts a complete statement-only ++ or -- into
// the same assignment AST used by += 1 or -= 1. The original alias token is
// retained solely for source-aware formatter and tooling behavior.
//
// Rules:
//   - rules/foundations/operators.md — "Increment and decrement aliases"
//   - rules/foundations/grammar.md — "Increment and decrement aliases"
func (p *Parser) parsePostfixMutationAlias(token lexer.Token, target ast.Expression) ast.Statement {
	p.nextToken()
	alias := p.curToken
	if p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE &&
		p.peekToken.Type != lexer.COMMENT && p.peekToken.Line == alias.Line {
		message := fmt.Sprintf("%s is a statement-only alias and cannot be followed by an expression at %d:%d", alias.Lexeme, alias.Line, alias.Column)
		p.addError("%s", message)
		for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE &&
			p.peekToken.Type != lexer.COMMENT && p.peekToken.Line == alias.Line {
			p.nextToken()
		}
		return &ast.InvalidStatement{Token: token, Message: message, Recovery: &ast.RecoveryInfo{Reported: true, Message: message}}
	}
	operator := "+="
	if alias.Type == lexer.DECREMENT {
		operator = "-="
	}
	oneToken := alias
	oneToken.Type = lexer.INT
	oneToken.Lexeme = "1"
	return &ast.AssignmentStatement{
		Token:        token,
		Target:       target,
		Operator:     operator,
		Ownership:    ast.OwnershipCopy,
		Value:        &ast.IntegerLiteral{Token: oneToken, Value: 1, BigValue: big.NewInt(1)},
		PostfixAlias: alias,
	}
}

// isPostfixMutationAlias recognizes the two statement-only source aliases.
//
// Rules:
//   - rules/foundations/operators.md — "Increment and decrement aliases"
func (p *Parser) isPostfixMutationAlias(tokenType lexer.TokenType) bool {
	return tokenType == lexer.INCREMENT || tokenType == lexer.DECREMENT
}

func (p *Parser) parseExpressionStatement() ast.Statement {
	stmt := &ast.ExpressionStatement{Token: p.curToken}
	stmt.Expression = p.parseExpression(LOWEST)
	if stmt.Expression == nil {
		return nil
	}
	return stmt
}

func (p *Parser) expectPeekAssignmentOperator() bool {
	if p.isAssignmentOperator(p.peekToken.Type) {
		p.nextToken()
		return true
	}

	unexpected := p.peekToken
	p.addDiagnostic(
		compilerdiagnostics.ParserMissingToken,
		unexpected,
		assignmentOperators(),
		&unexpected,
		"expected next token to be assignment operator, got %q at %d:%d",
		unexpected.Type,
		unexpected.Line,
		unexpected.Column,
	)

	return false
}

// parseLetStatement parses a variable declaration.
//
// Supported forms:
//
//	let value: int
//	let mut value: int
//	let value := 42
//	let mut value := 42
//	let value: int := 42
//
// Parsing order:
//
//  1. Consume the mandatory 'let' keyword.
//  2. Optionally consume 'mut'.
//  3. Parse the variable identifier.
//  4. Optionally parse an explicit type declaration after ':'.
//  5. Optionally parse an initializer after ':='.
//
// Notes:
//
//   - Variables are immutable unless the 'mut' keyword is present.
//   - Type declarations and initializers are independent.
//   - The parser only verifies syntax. It does not verify that the type
//     exists, that the initializer matches the declared type, or that the
//     variable is used correctly. Those checks belong to semantic analysis.
//
// Grammar:
//
//	LetStatement
//	    := "let"
//	       ["mut"]
//	       Identifier
//	       [ ":" TypeReference ]
//	       [ ":=" Expression | ":<-" Expression | "<-" Expression ]
func (p *Parser) parseLetStatement() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextBinding)()
	token := p.curToken
	mutable := false

	if p.peekToken.Type == lexer.MUT {
		p.nextToken()
		mutable = true
	}

	first := p.parseLetDeclarator(token, mutable, nil, nil)
	if first == nil {
		return nil
	}
	if !p.letDeclaratorMayOmitInitializer(first) {
		p.addError("let declaration requires initializer for %q at %d:%d", first.Name.Value, first.Name.Token.Line, first.Name.Token.Column)
		p.skipDeclarationRest()
		return nil
	}

	lets := []*ast.LetStatement{first}
	for p.peekToken.Type == lexer.COMMA {
		p.nextToken()
		if p.peekToken.Type == lexer.EOF || p.isStatementStart(p.peekToken.Type) {
			break
		}

		next := p.parseLetDeclarator(token, mutable, nil, nil)
		if next == nil {
			return nil
		}
		if !p.letDeclaratorMayOmitInitializer(next) {
			p.addError("let declaration requires initializer for %q at %d:%d", next.Name.Value, next.Name.Token.Line, next.Name.Token.Column)
			p.skipDeclarationRest()
			return nil
		}
		lets = append(lets, next)
	}

	if len(lets) == 1 {
		return first
	}

	return &ast.LetGroupStatement{Token: token, Lets: lets}
}

func (p *Parser) consumeAttributeArguments() RecoveryEvent {
	p.nextToken()
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack(lexer.RPAREN)
	for !delimiters.empty() && p.peekToken.Type != lexer.EOF {
		if delimiters.depth() == 1 && p.peekToken.Line > p.curToken.Line && isDeclarationStart(p.peekToken.Type) {
			break
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

func (p *Parser) letDeclaratorMayOmitInitializer(stmt *ast.LetStatement) bool {
	if stmt.Value != nil {
		return true
	}

	return stmt.Type != nil
}

func (p *Parser) parseTypedVariableDeclaration() ast.Statement {
	defer p.withRecoveryContext(RecoveryContextBinding)()
	token := p.curToken
	typ := p.parseTypeReference()
	var contract ast.Contract
	if p.isContractStart(p.peekToken) {
		contractStart := p.peekToken
		contract = p.parseContractSequence()
		if contract == nil {
			return nil
		}
		p.reportLegacyInlineContract(contractStart, "a variable declaration")
	}

	if p.peekToken.Type == lexer.LPAREN {
		return p.parseTypedVariableGroupDeclaration(token, typ, contract)
	}

	mutable := false
	if p.peekToken.Type == lexer.MUT {
		p.nextToken()
		mutable = true
	}

	if p.peekToken.Type != lexer.COLON {
		if mutable && p.peekToken.Type == lexer.IDENT {
			p.addError("typed mutable declaration requires ':' after mut; write %s mut: %s at %d:%d", parserTypeReferenceName(typ), p.peekToken.Lexeme, p.peekToken.Line, p.peekToken.Column)
			p.skipDeclarationRest()
			return nil
		}
		return nil
	}
	p.nextToken()

	first := p.parseLetDeclarator(token, mutable, typ, contract)
	if first == nil {
		return nil
	}

	if !mutable && first.Value == nil {
		p.reportImmutableRequiresInitializer(first.Name)
		p.skipDeclarationRest()
		return nil
	}

	lets := []*ast.LetStatement{first}
	for p.peekToken.Type == lexer.COMMA {
		p.nextToken()
		if p.peekToken.Type == lexer.EOF || p.isStatementStart(p.peekToken.Type) {
			break
		}

		next := p.parseLetDeclarator(token, mutable, typ, contract)
		if next == nil {
			return nil
		}
		if !mutable && next.Value == nil {
			p.reportImmutableRequiresInitializer(next.Name)
			p.skipDeclarationRest()
			return nil
		}
		lets = append(lets, next)
	}

	if len(lets) == 1 {
		return first
	}

	return &ast.LetGroupStatement{Token: token, Lets: lets}
}

func (p *Parser) parseTypedVariableGroupDeclaration(token lexer.Token, typ *ast.TypeReference, contract ast.Contract) ast.Statement {
	defer p.withRecoveryContext(RecoveryContextBinding)()
	if !p.expectPeek(lexer.LPAREN) {
		return nil
	}

	lets := []*ast.LetStatement{}
	for p.peekToken.Type != lexer.RPAREN && p.peekToken.Type != lexer.EOF {
		if p.peekToken.Type == lexer.COMMENT {
			p.nextToken()
			continue
		}
		let := p.parseLetDeclarator(token, false, typ, contract)
		if let == nil {
			return nil
		}
		if let.Value == nil {
			p.reportImmutableRequiresInitializer(let.Name)
			p.skipDeclarationRest()
			return nil
		}
		lets = append(lets, let)

		switch p.peekToken.Type {
		case lexer.COMMA:
			p.nextToken()
			if p.peekToken.Type == lexer.RPAREN {
				p.nextToken()
				if len(lets) == 1 {
					return lets[0]
				}
				return &ast.LetGroupStatement{Token: token, Lets: lets}
			}
		case lexer.RPAREN:
			p.nextToken()
			if len(lets) == 1 {
				return lets[0]
			}
			return &ast.LetGroupStatement{Token: token, Lets: lets}
		default:
			p.addError("expected ',' or ')' after typed declaration at %d:%d", p.peekToken.Line, p.peekToken.Column)
			p.skipDeclarationRest()
			return nil
		}
	}

	if p.peekToken.Type == lexer.RPAREN {
		p.nextToken()
	}
	if len(lets) == 0 {
		p.addError("typed declaration group requires at least one declaration at %d:%d", token.Line, token.Column)
		return nil
	}
	if len(lets) == 1 {
		return lets[0]
	}
	return &ast.LetGroupStatement{Token: token, Lets: lets}
}

// reportImmutableRequiresInitializer emits the compiler-owned diagnostic for
// immutable declarations that omit their required explicit initializer.
//
// Rules:
//   - rules/types/default_values.md — "Immutable declarations without initializer"
//   - rules/types/default_values.md — "Diagnostics", variables.immutable-requires-initializer
func (p *Parser) reportImmutableRequiresInitializer(name *ast.Identifier) {
	p.addDiagnostic(
		compilerdiagnostics.ImmutableRequiresInitializer,
		name.Token,
		nil,
		nil,
		"immutable binding %q requires an initializer at %d:%d",
		name.Value,
		name.Token.Line,
		name.Token.Column,
	)
}

func parserTypeReferenceName(ref *ast.TypeReference) string {
	if ref == nil {
		return "type"
	}
	name := ref.Name
	if name == "" && ref.UnitOnly {
		name = "<" + ref.Unit + ">"
	}
	if name == "" {
		name = ref.Token.Lexeme
	}
	if len(ref.TypeArgs) > 0 || len(ref.ConstArgs) > 0 {
		args := make([]string, 0, len(ref.TypeArgs)+len(ref.ConstArgs))
		for _, arg := range ref.TypeArgs {
			args = append(args, parserTypeReferenceName(arg))
		}
		for _, arg := range ref.ConstArgs {
			args = append(args, arg.String())
		}
		name += "[" + strings.Join(args, ", ") + "]"
	}
	if ref.Ref {
		prefix := "ref "
		if ref.MutableRef {
			prefix = "ref mut "
		}
		name = prefix + name
	}
	return name
}

func (p *Parser) skipDeclarationRest() RecoveryEvent {
	start, end, skipped := p.curToken, p.curToken, 1
	delimiters := newDelimiterStack()
	for p.peekToken.Type != lexer.EOF {
		if delimiters.empty() && (p.peekToken.Type == lexer.RBRACE || p.isStatementStart(p.peekToken.Type)) {
			break
		}
		if !delimiters.canConsume(p.peekToken.Type) {
			break
		}
		p.nextToken()
		end = p.curToken
		skipped++
		delimiters.consume(p.curToken.Type)
	}
	if p.peekToken.Type == lexer.EOF {
		p.nextToken()
	}
	return p.recordSkippedRecovery(start, end, skipped, RecoveryProbable)
}

// recoverMissingLetInitializer handles an initializer operator (the current
// token) with no value: the next token is `}` or the end of file, or a
// statement keyword on a later line. The binding is retained with an invalid
// value expression, and the following statement is left for ordinary parsing
// instead of being consumed as the initializer.
//
// Rules:
//   - rules/compiler/parser_recovery.md — "Recovery goals", "Invalid AST nodes"
//   - rules/foundations/grammar.md — "Let declarations"
func (p *Parser) recoverMissingLetInitializer(stmt *ast.LetStatement) bool {
	operator := p.curToken
	next := p.peekToken
	missing := next.Type == lexer.RBRACE || next.Type == lexer.EOF
	if !missing && next.Line > operator.Line {
		switch next.Type {
		case lexer.RETURN, lexer.LET, lexer.IF, lexer.FOR, lexer.WHILE, lexer.SWITCH, lexer.MATCH,
			lexer.DEFER, lexer.BREAK, lexer.CONTINUE:
			missing = true
		}
	}
	if !missing {
		return false
	}
	name := ""
	if stmt.Name != nil {
		name = stmt.Name.Value
	}
	message := fmt.Sprintf("let %s needs a value after %s", name, operator.Lexeme)
	p.addDiagnostic(compilerdiagnostics.ParserInvalidExpression, operator, nil, nil, "%s", message)
	stmt.Value = p.invalidExpression(operator, message, compilerdiagnostics.ParserInvalidExpression)
	p.endRecoveryEpisode()
	return true
}

func (p *Parser) parseLetDeclarator(token lexer.Token, mutable bool, inheritedType *ast.TypeReference, inheritedContract ast.Contract) *ast.LetStatement {
	defer p.withRecoveryContext(RecoveryContextBinding)()
	if p.peekToken.Type != lexer.IDENT && isKeywordSpelling(p.peekToken) {
		// rules/foundations/lexical_structure.md § 7: a keyword is never a
		// declaration name. Statement recovery skips the rest of the
		// declaration.
		keyword := p.peekToken
		p.addDiagnostic(compilerdiagnostics.ParserMisplacedKeyword, keyword, []lexer.TokenType{lexer.IDENT}, &keyword,
			"`%s` is a reserved keyword and cannot name a binding; choose another name at %d:%d", keyword.Lexeme, keyword.Line, keyword.Column)
		return nil
	}
	if !p.expectPeek(lexer.IDENT) {
		return nil
	}

	stmt := &ast.LetStatement{
		Token:     token,
		Mutable:   mutable,
		Ownership: ast.OwnershipCopy,
		Name: &ast.Identifier{
			Token: p.curToken,
			Value: p.curToken.Lexeme,
		},
		Type:     inheritedType,
		Contract: inheritedContract,
	}

	if stmt.Type == nil && p.peekToken.Type == lexer.COLON {

		p.nextToken()
		colon := p.curToken

		unsafeType := p.peekToken.Type == lexer.UNSAFE // diagnosed by parseTypeReference (MD-059)
		if p.peekToken.Type == lexer.EOF || (p.isStatementStart(p.peekToken.Type) && !isTypeStart(p.peekToken.Type) && !unsafeType) {
			p.addError(
				"let statement missing type after ':' at %d:%d",
				colon.Line,
				colon.Column,
			)
			return nil
		}

		if !p.expectPeekTypeStart() {
			return nil
		}

		stmt.Type = p.parseTypeReference()
		if p.isContractStart(p.peekToken) {
			contractStart := p.peekToken
			stmt.Contract = p.parseContractSequence()
			if stmt.Contract == nil {
				return nil
			}
			owner := "a variable declaration"
			if stmt.Name != nil {
				owner = "variable " + stmt.Name.Value
			}
			p.reportLegacyInlineContract(contractStart, owner)
		}
	}

	initializerErrorCount := len(p.errors)
	switch p.peekToken.Type {
	case lexer.DECLARE:
		p.nextToken()
		if p.recoverMissingLetInitializer(stmt) {
			return stmt
		}
		p.nextToken()
		stmt.Value = p.parseExpression(LOWEST)
	case lexer.MOVE_DECLARE:
		if stmt.Type != nil {
			p.addError("typed move initializer must use '<-', got ':<-' at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil
		}
		stmt.Ownership = ast.OwnershipMove
		p.nextToken()
		if p.recoverMissingLetInitializer(stmt) {
			return stmt
		}
		p.nextToken()
		stmt.Value = p.parseExpression(LOWEST)
	case lexer.MOVE_ASSIGN:
		if stmt.Type == nil {
			p.addError("inferred move initializer must use ':<-', got '<-' at %d:%d", p.peekToken.Line, p.peekToken.Column)
			return nil
		}
		stmt.Ownership = ast.OwnershipMove
		p.nextToken()
		if p.recoverMissingLetInitializer(stmt) {
			return stmt
		}
		p.nextToken()
		stmt.Value = p.parseExpression(LOWEST)
	}
	if p.rejectLegacyWordMoveInitializer(stmt) {
		return nil
	}
	if stmt.Value == nil && len(p.errors) > initializerErrorCount {
		// The initializer failed after the binding was committed. Retain the
		// binding with an invalid value so later uses do not cascade into
		// undefined-name errors (rules/compiler/parser_recovery.md — "Invalid
		// nodes").
		if stmt.Name == nil || p.curToken.Type == lexer.DECLARE || p.curToken.Type == lexer.MOVE_DECLARE || p.curToken.Type == lexer.MOVE_ASSIGN {
			return nil
		}
		stmt.Value = p.invalidExpression(stmt.Name.Token, "invalid initializer", compilerdiagnostics.ParserInvalidExpression)
		return stmt
	}
	if stmt.Value == nil && (p.curToken.Type == lexer.DECLARE || p.curToken.Type == lexer.MOVE_DECLARE || p.curToken.Type == lexer.MOVE_ASSIGN) {
		return nil
	}

	if p.peekToken.Type == lexer.ASSIGN {
		p.addError(
			"let initializer must use ':=', got '=' at %d:%d",
			p.peekToken.Line,
			p.peekToken.Column,
		)
		return nil
	}

	return stmt
}

// rejectLegacyWordMoveInitializer diagnoses the removed `move source` form
// without reserving `move`, which remains a valid ordinary identifier. The
// check is limited to a second expression on the same source line after an
// initializer whose complete parsed value is the identifier `move`.
//
// Rules:
//   - rules/corrections/applied/unions-ownership-v2-correction-20260826.md — "Canonical move syntax"
//   - rules/memory/ownership.md — §10 "Explicit move syntax"
func (p *Parser) rejectLegacyWordMoveInitializer(stmt *ast.LetStatement) bool {
	identifier, ok := stmt.Value.(*ast.Identifier)
	if !ok || identifier.Value != contextualMove || p.peekToken.Line != identifier.Token.Line || !p.isExpressionStart(p.peekToken.Type) {
		return false
	}

	p.addError(
		"legacy word-form move syntax is not supported; use ':<-' for an inferred declaration or '<-' for a typed declaration at %d:%d",
		identifier.Token.Line,
		identifier.Token.Column,
	)
	for p.peekToken.Type != lexer.EOF && p.peekToken.Type != lexer.RBRACE && p.peekToken.Line == identifier.Token.Line {
		p.nextToken()
	}
	return true
}

func (p *Parser) parseStaticStatement() ast.Statement {
	token := p.curToken
	if p.peekToken.Type == lexer.FN {
		p.nextToken()
		fn := p.parseFunctionDeclaration()
		if fn != nil {
			fn.Token = token
			fn.Static = true
		}
		return fn
	}
	if p.peekToken.Type != lexer.LET {
		p.addError("static must modify a declaration, got %q at %d:%d", p.peekToken.Lexeme, p.peekToken.Line, p.peekToken.Column)
		return nil
	}
	p.nextToken()
	stmt := p.parseLetStatement()
	switch stmt := stmt.(type) {
	case *ast.LetStatement:
		stmt.Static = true
		stmt.Token = token
		return stmt
	case *ast.LetGroupStatement:
		stmt.Token = token
		for _, let := range stmt.Lets {
			let.Static = true
			let.Token = token
		}
		return stmt
	default:
		return stmt
	}
}

/*
func (p *Parser) parseExpression() ast.Expression {
	switch p.curToken.Type {
	case lexer.IDENT:
		return &ast.Identifier{Token: p.curToken, Value: p.curToken.Lexeme}
	case lexer.INT, lexer.FLOAT:
		return p.parseNumberLiteral()
	case lexer.STRING:
		return &ast.StringLiteral{Token: p.curToken, Value: trimStringQuotes(p.curToken.Lexeme)}
	default:
		p.addError("unexpected expression %q", p.curToken.Lexeme)
		return nil
	}
}
*/

func (p *Parser) peekIs(t lexer.TokenType) bool {
	return p.peekToken.Type == t
}

func (p *Parser) currentIs(t lexer.TokenType) bool {
	return p.curToken.Type == t
}

func (p *Parser) skipComments() {
	for p.curToken.Type == lexer.COMMENT {
		p.nextToken()
	}
}

// collectLeadingDocumentation consumes comment trivia and retains only a
// contiguous `/** ... */` group immediately followed by source on the next
// physical line. Ordinary comments, inline documentation comments, and blank
// lines detach the pending group.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§5.4–5.5
//   - rules/tooling/formatter.md — "Documentation comment"
func (p *Parser) collectLeadingDocumentation() []lexer.Token {
	documentation := []lexer.Token{}
	for p.curToken.Type == lexer.COMMENT {
		comment := p.curToken
		if strings.HasPrefix(comment.Lexeme, "/**") {
			if len(documentation) > 0 {
				previous := documentation[len(documentation)-1]
				if comment.Line != tokenEndLine(previous)+1 {
					documentation = nil
				}
			}
			documentation = append(documentation, comment)
		} else {
			documentation = nil
		}
		if p.peekToken.Type != lexer.COMMENT && (p.peekToken.Type == lexer.RBRACE || p.peekToken.Type == lexer.EOF || p.peekToken.Type == lexer.CASE || p.peekToken.Type == lexer.DEFAULT) {
			return nil
		}
		p.nextToken()
	}
	if len(documentation) == 0 {
		return nil
	}
	last := documentation[len(documentation)-1]
	if p.curToken.Line != tokenEndLine(last)+1 {
		return nil
	}
	return documentation
}

// attachDocumentation records a comment group only for declaration AST
// nodes. A documentation comment before an executable statement is not
// silently reinterpreted as declaration documentation.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §5.4 "Documentation comments"
//   - rules/tooling/formatter.md — "Documentation comment"
func (p *Parser) attachDocumentation(documentation []lexer.Token, node ast.Node) {
	if len(documentation) == 0 {
		return
	}
	if isDocumentableDeclaration(node) {
		comments := append([]lexer.Token(nil), documentation...)
		p.documentation = append(p.documentation, ast.DocumentationAttachment{
			Comments:    comments,
			Declaration: node,
		})
	}
}

// isDocumentableDeclaration identifies declaration-shaped AST nodes accepted
// as documentation targets by the current grammar.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §5.4 "Documentation comments"
//   - rules/foundations/grammar.md — declaration grammar
func isDocumentableDeclaration(node ast.Node) bool {
	switch node.(type) {
	case *ast.ModuleStatement, *ast.ImportStatement,
		*ast.TypeDeclStatement, *ast.UnitDeclStatement, *ast.EnumDeclaration,
		*ast.EnumValue, *ast.UnionVariant, *ast.InterfaceDeclaration, *ast.InterfaceProperty,
		*ast.InterfaceEvent, *ast.StructStatement, *ast.StructField,
		*ast.RegisterField,
		*ast.FunctionDeclaration, *ast.LetStatement, *ast.LetGroupStatement,
		*ast.ImplStatement, *ast.InitDeclaration, *ast.FreeDeclaration, *ast.PropertyDeclaration,
		*ast.EventDeclaration, *ast.UnitMetadataDeclaration, *ast.TestDeclaration:
		return true
	default:
		return false
	}
}

// tokenEndLine returns the one-based physical line at a token's exclusive end,
// using the lexer-owned range and treating CRLF as one line ending.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §2 "Line endings"
//   - rules/foundations/lexical_structure.md — §5.4 "Documentation comments"
func tokenEndLine(token lexer.Token) int {
	line, _ := token.EndPosition()
	return line
}

func (p *Parser) skipPeekComments() {
	for p.peekToken.Type == lexer.COMMENT {
		p.nextToken()
	}
}

// skipPeekOrdinaryComments consumes ordinary comment trivia while leaving a
// documentation comment for the enclosing declaration-list parser to attach.
//
// Rules:
//   - rules/foundations/lexical_structure.md — §§5.4–5.5
func (p *Parser) skipPeekOrdinaryComments() {
	for p.peekToken.Type == lexer.COMMENT && !strings.HasPrefix(p.peekToken.Lexeme, "/**") {
		p.nextToken()
	}
}

// reportNewKeywordName is the targeted migration diagnostic for source that
// still uses `new` as a name: `new` became a hard keyword with lifecycle
// construction and cannot name a declaration, parameter, field, property,
// module, alias, generic parameter or binding in any context.
//
// Rules:
//   - rules/foundations/lexical_structure.md — § 7.2 (`new` is a hard keyword in every context)
//   - rules/declarations/impl.md — revision 2.0 source-compatibility change
func (p *Parser) reportNewKeywordName(token lexer.Token, role string) {
	p.addDiagnostic(compilerdiagnostics.ParserMisplacedKeyword, token, []lexer.TokenType{lexer.IDENT}, &token,
		"`new` is a hard keyword since lifecycle construction (`new Type(...)`) and cannot be used as %s; rename it at %d:%d", role, token.Line, token.Column)
}

// isKeywordSpelling reports a token spelled like an identifier that the lexer
// classified as a keyword.
func isKeywordSpelling(token lexer.Token) bool {
	if token.Lexeme == "" || token.Type == lexer.IDENT {
		return false
	}
	for index, char := range token.Lexeme {
		letter := char == '_' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
		if !letter && (index == 0 || char < '0' || char > '9') {
			return false
		}
	}
	return true
}

// sourceStatementCount counts the source-bearing statements parsed so far;
// comments are not source-bearing.
func sourceStatementCount(statements []ast.Statement) int {
	count := 0
	for _, statement := range statements {
		if _, comment := statement.(*ast.CommentStatement); !comment {
			count++
		}
	}
	return count
}
