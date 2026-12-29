# Lexical Structure

- **Status:** Normative
- **Created:** 2026-07-27
- **Last updated:** 2026-12-29 (§ 17 MLIR body payload); 2026-11-21 (metadata header; last substantive update 2026-11-07)
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Canonical path:** `rules/foundations/lexical_structure.md`
- **Implementation governance:** `governance/lexer.yaml` (`frontend.lexical-structure`)
- **Related rulebooks:** `rules/foundations/grammar.md`, `rules/foundations/operators.md`, `rules/foundations/names_scopes_visibility.md`, `rules/foundations/attributes.md`, `rules/types/types.md`, `rules/compiler/compiler_known_members.md`, `rules/compiler/parser_recovery.md`, `rules/tooling/formatter.md`, `rules/tooling/diagnostics.md`, `rules/tooling/lsp.md`

---
## Purpose

This rulebook defines how Sec source text is converted into lexical tokens.

It covers:

- source encoding;
- line endings;
- whitespace;
- comments;
- identifiers;
- reserved words;
- compiler-known type names;
- contextual words and operators;
- literals;
- operators and punctuation;
- token boundaries;
- lexical diagnostics;
- source positions;
- formatter and tooling requirements.

This rulebook defines lexical structure only.

Parsing, name resolution, type checking, operator precedence, and runtime
semantics are defined by their respective rulebooks.

The lexer always tokenizes `default` as a keyword. The parser resolves its
context, including switch/select default branches, the named-type default clause
and any other separately defined default context. This contextual parsing does
not change lexical meaning.

The canonical explicit zero literals are `0t` for `char` and `0r` for `rune`;
they must not be documented as empty character source literals.

---

# 1. Source files

## 1.1 Encoding

Sec source files use UTF-8.

Invalid UTF-8 is a lexical error.

A UTF-8 byte-order mark is permitted only as the first bytes of a source file.

The compiler ignores that initial byte-order mark.

A byte-order mark anywhere else is an invalid source character.

The formatter removes an initial byte-order mark when rewriting a file.

---

## 1.2 Source extension

Ordinary Sec source files use:

```text
.sec
```

Other files such as manifests, generated MLIR, and rulebooks are not governed by
this lexical rule.

---

## 1.3 Unicode scalar values

The lexer processes Unicode scalar values rather than raw bytes.

A diagnostic source position must identify:

- file;
- one-based line;
- one-based Unicode-scalar column;
- byte offset where required by tooling.

A tab counts as one source character for lexical column tracking.

Editor display columns may differ according to tab width.

Diagnostics and LSP ranges must preserve exact byte offsets so tools can map
positions correctly.

---

# 2. Line endings

The accepted source line endings are:

```text
LF      \n
CRLF    \r\n
CR      \r
```

The lexer treats all three as line breaks.

A CRLF pair counts as one line break.

The formatter writes LF line endings by default unless an explicit formatter
configuration preserves another repository convention.

Formatted files end with exactly one newline.

---

# 3. Whitespace

The following characters are lexical whitespace outside literals:

```text
space       U+0020
tab         U+0009
line feed   U+000A
carriage return U+000D
```

Other Unicode spacing characters are not ordinary Sec whitespace.

This restriction prevents visually invisible source differences.

An unsupported spacing character outside a literal or comment is a lexical
error with a diagnostic identifying its Unicode code point.

Whitespace separates tokens when required.

Whitespace is otherwise not semantically significant.

Examples:

```sec
let value := 10

let    other    :=    20
```

Both declarations have the same meaning.

The formatter applies canonical spacing and indentation.

---

# 4. Newlines and statements

A newline is whitespace.

It is not automatically inserted as a statement terminator token.

Statement boundaries are determined by grammar.

Sec source does not require semicolons after ordinary statements:

```sec
let value := 10
value += 1
return value
```

The semicolon character is not a valid ordinary statement terminator in Sec
0.1.

Invalid:

```sec
let value := 10;
```

The lexer may still produce a semicolon token so the parser can issue a focused
diagnostic:

```text
semicolon is not used as a statement terminator in Sec
```

This also supports parser recovery for malformed foreign-style source.

A future rule may assign a specialized use to `;`, but no such use is defined
by Sec 0.1.

---

# 5. Comments

## 5.1 Line comments

A line comment begins with:

```text
//
```

and continues until the next line ending or end of file.

Example:

```sec
let value := 10 // current value
```

The line ending is not part of the comment token.

---

## 5.2 Block comments

A block comment begins with:

```text
/*
```

and ends with the first following:

```text
*/
```

Example:

```sec
/*
 * This is a block comment.
 */
```

Block comments may span lines.

---

## 5.3 Block comments do not nest

Block comments do not nest (owner decision 2026-11-07).

The first `*/` after the opening `/*` ends the comment, however many `/*`
sequences appear inside it. A `/*` inside a block comment is ordinary comment
text.

Example:

```sec
/*
 * Matches the opening /* delimiter and the documentation /** form.
 */
```

is one comment that ends at its single `*/`.

The asterisk of the opening `/*` cannot also begin the closing delimiter:
`/*/` does not end a comment.

To comment out code that itself contains a block comment, use line comments.

An unterminated block comment is one lexical error beginning at the opening
delimiter.

The lexer retains the complete comment candidate through end of file and emits
`L1015` (`lexer.unterminated-block-comment`) with the opening delimiter as the
start of its primary source range. A `/*` inside the unterminated comment
creates no additional diagnostic.

---

## 5.4 Documentation comments

A block comment beginning with:

```text
/**
```

is a documentation comment.

Example:

```sec
/**
 * Returns the current temperature.
 */
fn CurrentTemperature() Temperature {
}
```

Documentation comments are lexically comments.

Their attachment to declarations and supported documentation tags are tooling
rules, not separate token syntax.

The lexer must preserve enough source information for:

- formatter attachment;
- LSP hover text;
- generated documentation;
- source mapping.

A sequence beginning with `///` is currently an ordinary line comment.

Sec 0.1 does not assign separate documentation semantics to `///`.

---

## 5.5 Comment preservation

Comments are not part of expression grammar.

The frontend must nevertheless retain comments or comment source ranges for:

- formatting;
- documentation generation;
- editor tooling;
- source-to-source transformations.

Comments separate surrounding tokens.

Example:

```sec
value/* comment */+1
```

is lexically equivalent to:

```sec
value + 1
```

A comment cannot be inserted inside a multi-character token.

Example:

```sec
1./* comment */.<10
```

does not contain the `..<` token.

---

# 6. Identifiers

## 6.1 Identifier form

An identifier begins with:

- a Unicode letter; or
- underscore `_`.

Subsequent characters may be:

- Unicode letters;
- ASCII digits `0` through `9`;
- underscore `_`.

Conceptual grammar:

```text
IdentifierStart
    := UnicodeLetter
     | "_"

IdentifierContinue
    := UnicodeLetter
     | ASCIIDigit
     | "_"

Identifier
    := IdentifierStart { IdentifierContinue }
```

Examples:

```sec
value
currentValue
HTTPServer
_speed
__state
Ω
Σ
μs
Meter2
```

Invalid identifier characters include:

- hyphen;
- whitespace;
- punctuation;
- emoji;
- combining marks outside a normalized identifier;
- non-ASCII digits.

Examples:

```text
current-value
value name
value🙂
```

These do not form one valid identifier.

---

## 6.2 Unicode normalization

Every identifier must already be encoded in Unicode Normalization Form C:

```text
NFC
```

The compiler does not silently rewrite an identifier into NFC.

A non-NFC identifier is rejected with a diagnostic showing the normalized
spelling.

Reason:

- visually identical identifiers must not create different symbols;
- linker and tooling names must be stable;
- source search and diagnostics must remain predictable.

Identifier comparison is:

- case-sensitive;
- based on exact NFC Unicode scalar values;
- not locale-sensitive.

Examples:

```text
Value
value
```

are different identifiers.

### Visually confusable identifiers

Identifier identity remains the exact NFC-normalized spelling. Confusable
detection never changes identifier identity.

Visually confusable identifiers are detected with Unicode Technical Standard
#39 (UTS #39), using the confusable skeleton data from `confusables.txt`. The
normative confusable-data version is the same Unicode version the compiler uses
for its other Unicode tables.

Two declarations whose spellings are different but visually confusable are a
compile-time error when they occupy the same namespace and scope in which the
declarations would otherwise conflict. The error is not a warning and is not
suppressible.

Identifiers in distinct scopes that do not otherwise conflict remain legal. For
example, locals in two separate functions may have visually confusable
spellings.

Unit symbols occupy a separate unit-symbol namespace
(`rules/foundations/names_scopes_visibility.md`). Confusable comparison does not
treat the unit-symbol namespace and the ordinary identifier namespace as one
shared namespace, so unit symbol `<s>` and an ordinary variable `s` never
collide, by spelling or by confusability.

The skeleton is the UTS #39 skeleton: the NFD form with each code point
replaced by its `confusables.txt` prototype, normalized to NFD again. The
compiler pins the data to its Unicode version; a compiler update must not move
the confusable data to a different Unicode version than its other Unicode
tables. The mandatory diagnostic `S1099` (`names.confusable-identifier`)
identifies both declarations and explains that the identifiers are distinct
spellings whose UTS #39 confusable forms collide in the same declaration
domain.

These rules record decision MD-001 (`rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` § 2).

Mixed scripts are allowed because Sec units and scientific code may validly use
names such as:

```sec
μs
Ω
```

---

## 6.3 Bare underscore

The spelling:

```text
_
```

is a dedicated contextual symbol.

It is not an ordinary user binding name.

Its meaning is determined by grammar.

Existing meanings include:

- ignored match pattern;
- reserved unnamed register bits;
- explicit discard positions defined by another rule.

The lexer must distinguish bare `_` from identifiers beginning with underscore:

```text
_
_name
__name
```

`_name` and `__name` are ordinary identifiers with visibility semantics defined
by:

```text
names_scopes_visibility.md
```

Bare `_` must not be treated as a declaration that suppresses every unrelated
diagnostic.

---

## 6.4 No escaped identifiers

Sec does not support escaped identifiers.

A reserved word cannot be used as an identifier by quoting or escaping it.

Invalid conceptual forms:

```text
`match`
\match
@"match"
```

Raw-string syntax does not create an identifier.

This keeps diagnostics, formatting, code search, and symbol naming direct.

---

# 7. Reserved words

Reserved words cannot be used as names for:

- variables;
- constants;
- functions;
- parameters;
- fields;
- properties;
- events;
- types;
- modules;
- imports;
- generic parameters;
- labels;
- aliases.

Global reservation applies only to spellings deliberately defined as hard language
keywords or reserved language words. Contextual spellings are governed by their
separate contextual rules and remain ordinary identifiers outside those contexts
when those rules explicitly permit it.

---

## 7.1 General language keywords

The general Sec keyword set includes:

```text
after
asm
assert
await
break
cancel
capture
case
continue
default
defer
discard
else
enum
extends
extern
fallthrough
false
fn
for
free
get
if
impl
implements
import
in
interface
let
match
module
mut
new
null
panic
property
range
ref
require
return
select
self
spawn
static
struct
switch
true
try
type
union
unit
unsafe
where
while
```

Some listed words are not yet fully implemented. A word may remain reserved when
its language role has already been deliberately established even if implementation
is incomplete. A spelling must not be reserved merely because it might be useful
for unspecified future syntax.

`null` is reserved so that no user binding can shadow the foreign/raw-pointer
sentinel. It is not a general value: Sema permits it, and the `is null` /
`is not null` tests, only inside `unsafe` as defined by `rules/platform/ffi.md`
§ 11 (MD-024, `rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md` § 5.2).

Lowercase `arena` is an ordinary identifier as required by `arena.md`. Lowercase
`sec` names the language or tool only in prose and command contexts; it is an
ordinary source identifier. Neither spelling has a dedicated token category.

---

## 7.2 Context-specific reserved words

The following words are reserved but interpreted only in specific contexts:

```text
task
thread
process
```

`new` is a hard keyword in every context. It cannot be used as a declaration,
parameter, field, property, module, alias, or generic-parameter name. `init`
remains an identifier lexically and is interpreted contextually only in bare
`init(...) { ... }` lifecycle-member form inside an `impl`.

Examples:

```sec
let values: set[int]

property Value: int {
    set value {
    }
}

let worker := try spawn task Work()
let worker := try spawn thread Work()
```

Although the parser uses context to determine their role, these reserved words are
not valid user declaration names.

Invalid:

```sec
let task := 1

fn thread() void {
}
```

`set` is intentionally different: it is a contextual spelling defined in section 9
and remains a valid ordinary identifier outside set-type and property-setter
contexts.

`process` remains reserved as the contextual modifier for the canonical
`spawn process` form.

**Amendment MD-138 (2026-11-24, Sec 0.1.1, `rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md` §§ 2(2), 10(1)).** The
hard keyword `require` introduces the execution requirement clause
(`grammar.md` § 101A); its lexical treatment is unchanged. `task` and `thread`
keep the contextual treatment above, extended to requirement-entry positions.
`cancellable` is recognized contextually only as a requirement entry; it gets no
token category, is not reserved and stays a valid ordinary identifier
everywhere else. `process` is not a requirement entry in Sec 0.1.1. All
spellings are case-sensitive.

---

## 7.3 Contract words

Compiler-known contract spellings are reserved:

```text
even
exactLen
exactByteLen
finite
maxLen
maxByteLen
minLen
minByteLen
multipleOf
notEmpty
odd
regex
unique
```

`minByteLen`, `maxByteLen`, and `exactByteLen` are reserved string-only
length contracts; their unit is the encoded byte count `SizeOf`. `minLen`, `maxLen`, and `exactLen`
use the scalar count `Len` on strings (MD-058). See `rules/types/contracts.md` revision 2.1.

Additional contract words must be added to this rulebook when they become
canonical.

`regex` is the pattern contract of `rules/types/contracts.md`. Like the other
contract words it is reserved without a dedicated hard-keyword token: it is
lexed identifier-like and resolved contextually in contract position, so
`let regex := "abc"`, `fn regex() void {}`, and `type regex string` are
invalid user declarations. The length contracts `minLen`, `maxLen`, and
`exactLen` are listed here as synchronization of their already normative
contracts (MD-009; `rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` §§ 10.1–10.5, 10.16–10.18).

A contract spelling is not available as a user declaration name merely because
it appears only after a type.

### 7.3.1 Contextual `scale` (MD-049)

Integrated 2026-11-22 from `rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md` (MD-049, owner-locked 2026-11-21). The correction holds the full normative text and test vectors T01–T65; this section is its owning summary. `scale` is **not** a reserved contract word: it is an ordinary identifier everywhere except at the head of a `ScaleContract` in a named-type declaration (`rules/foundations/grammar.md` § 17(10)), so `let scale := 3` and a field or function named `scale` stay legal. It is case-sensitive; `Scale` remains the decimal instance property and unit metadata field. This is an explicit exception to the reserved list above.

---

## 7.4 Modifiers

Language modifiers are reserved declaration names.

This includes words such as:

```text
extern
free
mut
ref
static
unsafe
task
thread
process
```

A modifier may be lexed contextually, but it cannot be reused as a user symbol.

---

# 8. Compiler-known lowercase type names

Fundamental types and first-class compiler-known type constructors use lowercase
names.

Except for spellings explicitly defined as contextual, these names cannot be
redeclared or used as names for variables, functions, fields, parameters, modules,
or user-defined types. The built-in collection spelling `set` is contextual and is
defined separately in section 9.

The initial reserved type-name set includes:

```text
any
bool
byte
char
decimal
decimal128
date
time
datetime
duration
float
float32
float64
int
int8
int16
int32
int64
int128
int256
uint
uint8
uint16
uint32
uint64
uint128
uint256
rune
string
void

bit
register

list
map
set
vector
matrix
tensor
tensor_view
```

Examples:

```sec
let value: int := 10
let values: list[int]
let pixels: matrix[Pixel, 480, 640]
```

Invalid:

```sec
let int := 10

fn map() void {
}

type string struct {
}
```

The lexer may represent built-in type names as dedicated token kinds or as
reserved identifier-like tokens.

The parser and Sema behavior must be identical either way.

Nominal core types remain ordinary uppercase identifiers:

```sec
Result[T, E]
Option[T]
Task[T]
Thread[T]
Shape[Rank]
Strides[Rank]
```

They are not lexical keywords.

They are unavailable for conflicting declarations because core symbols are
predeclared before user code.

---

# 9. Contextual spelling `set`

The spelling:

```text
set
```

has two language roles.

## 9.1 Built-in collection type

In type position followed by generic arguments:

```sec
set[int]
set[UserID, 128]
```

it denotes the built-in set type constructor.

---

## 9.2 Property setter

Inside property accessor grammar:

```sec
property Value: int {
    set value {
    }
}
```

it introduces an infallible setter.

After `try` in the same grammar:

```sec
property Value: Percent {
    try set value {
    }
}
```

it introduces a fallible setter.

---

## 9.3 Identifier use and contextual resolution

`set` is not globally reserved.

Outside the built-in set-type and property-setter contexts, it is an ordinary
identifier:

```sec
let set := 1

fn set(value: int) int {
    return value
}
```

In type position where the built-in set constructor grammar applies, `set[...]`
resolves to the compiler-known collection type. Inside property accessor grammar,
`set value { ... }` and `try set value { ... }` resolve as property setters.

The lexer must preserve the spelling without globally rejecting ordinary identifier
uses. The parser resolves the contextual role from grammar. Sema validates the
resolved type or member semantics.

The parser must not require different source spellings for the collection type and
property setter.

The formatter and syntax highlighter determine presentation from syntactic context.

---

**Amendment MD-111 (2026-10-30, `rules/corrections/applied/MD-111-hardware-facts-approved-decision-20261030-20261121.md` §§ 8(1), 10(1)).** `hardware`
is a contextual word, not a reserved keyword: it starts a hardware fact
declaration only at a module-scope declaration boundary when followed by
`region`, `resource` or `endpoint`, and stays an ordinary identifier elsewhere.
`alias` is a contextual marker only as the second argument of `@address(...)`.
Neither adds a lexical keyword, and lexer, parser, formatter, editor grammar and
Sema share this one contextual treatment.

# 10. Contextual operator `x`

The spelling:

```text
x
```

is not a reserved word.

It remains a valid ordinary identifier:

```sec
let x := 10

fn Scale(x: float) float {
    return x * 2.0
}
```

Between expressions in infix operator position, `x` denotes shaped
linear-algebraic multiplication:

```sec
let result := left x right
```

The lexer emits ordinary identifier spelling for `x`.

The parser recognizes it as a contextual operator only when:

- a complete left expression precedes it;
- a valid right expression can follow it;
- it is not in declaration-name position;
- it is not part of member access;
- it is not the callee at the beginning of a call expression.

Examples:

```sec
x(value)          // call the function or callable named x
left x right      // contextual matrix-multiplication operator
object.x          // member named x
```

Whether the operands support matrix multiplication is checked by Sema.

The formatter writes one space around operator `x`:

```sec
left x right
```

## 10.1 Contextual compound operator `not in`

`not` remains an ordinary identifier lexically. When it occurs between a
complete left expression and the hard keyword `in`, and a right membership
operand follows, the parser resolves the two tokens as the single contextual
operator `not in` defined by `operators.md`.

```sec
value not in values
```

Outside that exact infix position, `not` remains a legal identifier. The lexer
must not reserve it globally. Tooling may classify the contextual `not` token
as an operator after parsing.

No whitespace is required for lexical recognition, but canonical formatting
always inserts it.

---

# 11. Boolean literals

The boolean literals are:

```text
true
false
```

They are reserved tokens, not identifiers.

There is no `nil` keyword.

`None`, `Some`, `Ok`, and `Err` are nominal variant or constructor names, not
keywords.

---

# 12. Numeric literals

## 12.1 General rule

A sign is not part of a numeric literal.

Examples:

```sec
-10
+10
```

are tokenized as unary operator followed by numeric literal.

Numeric literals remain untyped until context and Sema determine their type,
subject to explicit family suffixes.

---

## 12.2 Decimal integer literals

A decimal integer literal contains ASCII digits:

```sec
0
9
123
1000000
```

Leading zeroes are permitted but have no octal meaning:

```sec
0010
```

is decimal ten.

Octal requires the explicit `0o` prefix.

---

## 12.3 Base-prefixed integer literals

Binary:

```sec
0b1000
0B1000
```

Octal:

```sec
0o10
0O10
```

Hexadecimal:

```sec
0xFF
0Xff
```

The prefix is case-insensitive.

Digits after the prefix must be valid for that base.

A base prefix with no following digit is one malformed numeric literal.

Invalid:

```sec
0b
0o9
0x
0xGG
```

The lexer should consume the maximal malformed numeric candidate and issue one
focused diagnostic rather than split it into misleading tokens.

A base-prefixed candidate with no valid digit, a malformed separator sequence,
or an invalid identifier-like suffix emits `L1010`
(`lexer.malformed-base-literal`). An ASCII decimal digit that is outside the
selected base emits `L1011` (`lexer.invalid-base-digit`). The primary range is
the complete malformed candidate in both cases.

---

## 12.4 Fractional literals

A fractional literal uses a period as decimal separator:

```sec
3.14
0.5
.5
```

Locale-specific comma decimal syntax is not accepted.

Invalid:

```sec
3,14
```

A trailing period does not form a numeric literal:

```sec
1.
```

Write:

```sec
1.0
```

This prevents ambiguity with member access and range tokens.

---

## 12.5 Exponent notation

Scientific exponent notation is supported for decimal-form literals:

```sec
1e3
1E3
1.5e-2
.5E+4
```

The exponent contains:

- `e` or `E`;
- optional `+` or `-`;
- one or more ASCII decimal digits.

If the marker and optional sign are not followed by an ASCII decimal digit,
the lexer retains the maximal malformed exponent candidate and emits `L1014`
(`lexer.missing-exponent-digits`) over its complete source range. A malformed
digit separator in the exponent remains the more specific `L1012` error.

An exponent literal without an explicit `g` suffix follows Sec's ordinary exact
decimal literal inference.

Examples:

```sec
let exact := 1.25e-3
let floating := 1.25e-3g
```

Exponent notation is not permitted on binary, octal, or hexadecimal literals.

---

## 12.6 Digit separators

Underscore may separate digits for readability:

```sec
1_000_000
0b1111_0000
0o755_000
0xFFFF_FFFF
1_234.567_890
1.25e1_000
```

A digit separator:

- must occur between two valid digits of the current numeric component;
- has no semantic value;
- may appear multiple times only when each underscore remains between digits.

Invalid:

```sec
_100
100_
1__000
0x_FF
1_.5
1._5
1e_3
1e3_
```

An underscore after a completed literal begins an identifier only when token
separation makes that unambiguous.

An underscore that is not between two valid digits of its current numeric
component emits `L1012` (`lexer.invalid-digit-separator`). The primary range is
the complete malformed numeric token retained by the lexer.

The formatter may preserve valid digit grouping.

It must not silently change a literal's value.

---

## 12.7 Numeric family suffixes

A one-letter suffix may select the numeric family:

```text
i    signed integer family
u    unsigned integer family
g    binary floating-point family
m    exact decimal family
t    char scalar type
r    rune scalar type
```

Examples:

```sec
8i
8u
8g
8m
65t
65r
1.5g
1.5m
1e3g
1e3m
```

The suffix selects a family, not a fixed width.

Width is selected by context or explicit type:

```sec
let small: int8 := 8i
let wide: int128 := 8i
let exact: decimal128 := 8m
```

`t` and `r` apply only to integer literals and select the exact `char` and
`rune` scalar types. They have two distinct value checks:

- a `t` literal must be in `0..255`, even when a larger value is a valid
  Unicode scalar value;
- an `r` literal must be a Unicode scalar value: within `0..U+10FFFF` and
  outside the surrogate range `U+D800..U+DFFF`.

Binary, octal, decimal, and hexadecimal integer-form literals accept
`i`, `u`, `g`, `m`, `t`, or `r`. The canonical suffix letters are not
hexadecimal digits, so hexadecimal family suffixes are unambiguous.

Fractional and exponent forms accept only `g` or `m`.

Invalid:

```sec
1.5t
1e3r
```

A suffix must be adjacent to the literal.

For decimal-form literals, an identifier-like continuation is one malformed
numeric candidate when it is not exactly one permitted family suffix. A suffix
that is valid for integer-form literals but forbidden on fractional or exponent
forms is diagnosed by the same rule. The lexer consumes the maximal candidate
and emits `L1013` (`lexer.invalid-numeric-suffix`) over its complete source
range. A standalone legacy `c`, `d`, or `f` suffix retains its dedicated parser
migration diagnostic.

---

## 12.8 Range disambiguation

The range tokens are:

```text
..     inclusive range
..<    exclusive upper bound
```

Examples:

```sec
1..10
1..<10
```

The lexer must not interpret the first period as a fractional point when it is
followed by another period.

Tokenization:

```text
1..10
```

becomes:

```text
INT("1")
RANGE("..")
INT("10")
```

A leading range remains valid tokenization:

```sec
..10
```

Whether it is valid grammar depends on context.

---

## 12.9 Exact source lexeme

The compiler must retain the original numeric lexeme through the stage where
exact interpretation is required.

In particular, decimal literals must not be converted through binary floating
point before exact decimal construction.

Digit separators are removed only during semantic numeric interpretation.

---

# 13. Character literals

A character literal uses single quotes:

```sec
'A'
'\n'
'Ω'
```

After escape processing, a character literal must contain exactly one Unicode
scalar value. Closed literals with zero or multiple scalars receive mandatory
`L1009` (`lexer.character-literal-length`) on the complete literal. An invalid
escape retains its specific escape diagnostic without an additional length
diagnostic. The original source spelling is preserved.

Invalid:

```sec
''
'AB'
```

A newline cannot occur directly inside a character literal.

Supported escapes are defined in the escape section below.

Whether the literal initializes `char`, `rune`, or another compatible type is
determined by Sema and the type rules. It is a `rune` by default,
independently of its scalar's numeric value. An explicitly expected `char` may
shape it to `char` only when the decoded scalar is in `0..255`; this applies
when a `char` is expected, when compared directly to a `char` value, or as a
`char` `switch` case. Thus `if ch == '$'` is valid when `ch` is a `char`.

An unterminated character literal is one lexical error beginning at its opening
quote. The lexer retains the complete candidate through the first physical line
ending or end of file and emits mandatory `L1018`
(`lexer.unterminated-character-literal`). The physical line ending is not part
of the token, so tokenization can resume on the following line. If the literal
ends inside an already diagnosed malformed escape, that more specific escape
diagnostic is retained without an additional unterminated-character diagnostic.

---

# 14. String literals

## 14.1 Ordinary strings

An ordinary string uses double quotes:

```sec
"hello"
"hello\nworld"
```

Ordinary string literals cannot contain an unescaped physical newline.

An ordinary string is decoded through the escape rules.

An unterminated ordinary string is one lexical error beginning at its opening
quote. The lexer retains the complete candidate through the first physical line
ending or end of file and emits mandatory `L1016`
(`lexer.unterminated-ordinary-string`). The physical line ending is not part of
the token, so tokenization can resume on the following line. If the string ends
inside an already diagnosed malformed escape, that more specific escape
diagnostic is retained without an additional unterminated-string diagnostic.

---

## 14.2 Raw strings

A raw string uses backticks:

```sec
`raw text`
```

Raw strings:

- may span physical lines;
- do not process backslash escapes;
- preserve their content exactly apart from source line-ending normalization
  chosen by the frontend;
- end at the next backtick.

Example:

```sec
let text := `first line
second line`
```

A raw string cannot directly contain a backtick.

Sec 0.1 defines no doubled-backtick escape.

An unterminated raw string is one lexical error beginning at its opening
backtick. The lexer retains the complete candidate through end of file and
emits mandatory `L1017` (`lexer.unterminated-raw-string`). Embedded physical
line endings remain part of the raw-string token and its diagnostic range.

Raw strings are also used by grammar rules that attach metadata or annotations
to declarations:

```sec
field: int `json:"field"`
```

The consuming grammar determines whether a raw-string token is a normal string
expression or declaration metadata.

---

## 14.3 Interpolated strings

An interpolated string begins with:

```text
$"
```

and ends with the matching unescaped double quote.

Example:

```sec
$"Hello {name}"
```

An unescaped single `{` begins an interpolation expression.

The matching `}` ends that interpolation.

Nested braces inside the expression are balanced according to normal Sec
expression grammar.

Literal braces are written by doubling them:

```sec
$"{{value}}"
```

which produces:

```text
{value}
```

An unmatched single `}` in interpolated-string text is invalid source. The
lexer emits mandatory `L1021` (`lexer.unescaped-interpolation-closing-brace`)
whose primary range is exactly the offending `}`; the message states that a
single `}` is not valid in interpolated-string text and that `}}` writes a
literal closing brace. The malformed candidate is retained, not replaced by one
generic `ILLEGAL` token: a frontend that tokenizes an interpolated string as one
token keeps that token with its exact source spelling and marks it malformed,
and a segmented frontend keeps the offending `}` in the surrounding malformed
text segment. Recovery treats the brace as malformed text only and stays in
interpolated-string text mode, so later valid interpolation openings and the
closing quote are still recognized; each further unmatched single `}` reached
during recovery receives its own `L1021`. The unterminated newline and end-of-file
boundaries below remain the recovery boundary when no closing quote follows,
and `L1021` does not suppress `L1019`. Recovery never makes the source valid and
never produces a string value as though `}}` had been written (MD-005;
`rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` § 6).

String escapes remain available in the non-expression portions.

For a valid interpolated string, the frontend materializes each non-expression
text portion with the same escape inventory as an ordinary string. Doubled
braces first become one literal brace. Parser and tooling data retain the exact
source spelling and range independently of this decoded text value.

Interpolated strings cannot contain an unescaped physical newline.

An unterminated interpolated string is one lexical error beginning at its `$"`
prefix. The lexer retains the complete candidate through the first physical
line ending or end of file and emits mandatory `L1019`
(`lexer.unterminated-interpolated-string`). This includes end of input before a
started interpolation expression has reached its matching `}`. The physical
line ending is not part of the token, so tokenization can resume on the
following line. A more specific lexer error inside the candidate, such as a
malformed escape, suppresses the additional unterminated-string diagnostic.

The frontend may initially tokenize the entire interpolated string as one token,
but parser-visible interpolation expressions must retain accurate nested source
ranges and normal Sec expression diagnostics.

Each embedded expression is analyzed as an ordinary expression in the current
scope. Name resolution, type facts, ownership checks, and effects therefore
apply at the embedded expression's own source range. The complete interpolated
literal has type `string`; the later conversion and materialization of embedded
values does not suppress frontend analysis.

Runtime interpolation is a fallible materialization operation. One interpolated
string, together with any concatenation it forms a chain with, is semantically
one materialization that produces one resulting `string`; the language requires
no observable intermediate `string` values. Because runtime materialization may
fail, a runtime interpolation requires the ordinary `try` handling of a fallible
expression. An interpolation that is fully resolved at compile time may fold to
static string data and is not a runtime fallible operation. The direct
concatenation operator follows the same rule
(`rules/foundations/operators.md`, "String concatenation"). Runtime
materialization uses the canonical active allocation context of
`rules/memory/allocation.md`, resolved by the frontend, with `StringError` as
its failure type; an allocation failure is `StringError.Allocation` (MD-004,
`rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md`
§ 5, amended by the 2026-10-03 `StringError` decision,
`rules/library/core-library.md` § 15.1).

---

## 14.4 Byte strings

Sec 0.1 does not define a byte-string literal syntax.

A byte buffer is created through:

- a byte array;
- a collection constructor;
- string conversion;
- an explicit core or stdlib API.

Any existing lexer token named `BYTES` without source syntax is an implementation
placeholder and must not define language behavior.

A future byte-string syntax requires an explicit rulebook update.

---

# 15. Escapes

The following escapes are valid in ordinary strings, interpolated string text,
and character literals where applicable:

```text
\\          backslash
\"          double quote
\'          single quote
\n          line feed
\r          carriage return
\t          horizontal tab
\0          zero
\xNN        exactly two hexadecimal digits
\u{H...}    one to six hexadecimal digits naming a Unicode scalar value
```

Examples:

```sec
"\n"
"\x41"
"\u{03A9}"
'\u{03BC}'
```

`\xNN` contributes the scalar value represented by the byte value.

`\u{...}` must denote a valid Unicode scalar value.

It must not denote:

- a surrogate code point;
- a value above `U+10FFFF`;
- an empty digit sequence.

Unknown or malformed escapes are lexical errors. The lexer reports `L1006`
(`lexer.unknown-escape`) for unknown codes, `L1007` (`lexer.malformed-escape`)
for malformed or incomplete syntax, and `L1008` (`lexer.invalid-unicode-escape`)
for surrogate or out-of-range Unicode scalar values. Diagnostics identify the
original escape span; recovery does not rewrite source text.

A backslash followed by a physical newline is not a line-continuation escape in
Sec 0.1.

---

# 16. Operators and punctuation

The lexer recognizes the longest valid token at the current source position.

## 16.1 Assignment and arrows

```text
=       assignment
:=      declaration assignment
<-      move assignment
:<-     move declaration assignment
=>      arm or mapping arrow
->      consuming interface receiver marker
```

---

## 16.2 Arithmetic

```text
+       addition or unary plus
-       subtraction or unary minus
*       multiplication
/       division
%       remainder
++      increment statement alias
--      decrement statement alias
```

Compound assignment:

```text
+=
-=
*=
/=
%=
```

The contextual matrix-multiplication operator `x` is lexically an identifier and
is described separately.

---

## 16.3 Comparison and logical operators

```text
==
!=
<
<=
>
>=
&&
||
!
```

---

## 16.4 Bitwise operators

```text
&
|
^
~
<<
>>
```

Compound forms:

```text
&=
|=
^=
<<=
>>=
```

---

## 16.5 Range and spread

```text
.       member or qualified access
..      inclusive range
..<     exclusive upper-bound range
...     spread
```

Longest-match order for period-prefixed tokens is:

```text
...
..<
..
.
```

A period followed immediately by a decimal digit may begin a fractional
literal:

```sec
.5
```

---

## 16.6 Delimiters and punctuation

```text
,       comma
:       colon
::      foreign qualification separator (c::int, c::stddef::size_t)
?       question mark
@       attribute marker
#       reserved directive marker

( )
{ }
[ ]
```

`@` begins attribute syntax as defined by `attributes.md`.

`::` is one token. It appears only in C foreign qualification such as `c::int`,
`c::stddef::size_t`, `c::fn(...)`, `c::flex[T]`, and `c::callback(...)`, and
contains no whitespace inside or around it: `c :: int` and `c: :int` are not a
qualification, and the lexer never joins separated `:` tokens into `::`
(MD-020, `rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md` § 2.4).

`#` is reserved for compiler or source-directive syntax.

Until another canonical rule assigns a use, `#` outside a literal or comment is
a parser error rather than an ordinary user-defined operator.

Semicolon is lexed only for focused rejection and recovery as described above.

---

# 17. Longest-match rule

When several tokens share a prefix, the lexer chooses the longest valid token.

Examples:

```text
... before ..
..< before ..
<<= before <<
>>= before >>
+= before +
++ before +
-- before -
:<- before :
:= before :
:: before :
<- before <
=> before =
-> before -
```

The longest-match rule does not cross:

- whitespace;
- comments;
- end of file;
- literal boundaries.

Malformed composite punctuation must produce focused tokenization rather than
silently changing meaning.

---

# 18. Token boundaries

Two adjacent identifier characters form one identifier.

Example:

```text
value1
```

is one identifier.

A reserved word followed by an identifier character is one identifier when the
full spelling is not reserved:

```text
letValue
```

is an identifier, not `let` followed by `Value`.

A numeric literal followed immediately by a Unicode letter is valid only when
the letter is a recognized numeric suffix and the remaining spelling is valid.

Invalid:

```text
10meters
```

This must not silently tokenize as `10` and `meters`.

Write an explicit separator or unit conversion according to the unit rules.

---

# 19. Attributes and annotations

The lexical attribute marker is:

```text
@
```

Example conceptual form:

```sec
@noAlloc
fn Poll() void {
}
```

The lexer treats the attribute name as an identifier or reserved attribute word
according to the attribute grammar defined by `attributes.md`.

Attributes are not comments.

Raw declaration metadata such as:

```sec
field: int `json:"field"`
```

uses raw-string tokens and is distinct from `@` attributes.

---

# 20. Lexical errors

A lexical error must:

- identify the source range;
- preserve lexer progress where safe;
- avoid cascading into character-by-character errors;
- emit a stable lexer diagnostic ID;
- continue from a reliable token boundary when possible.

Required lexical error categories include:

```text
invalid UTF-8
invalid source character
unsupported Unicode whitespace
non-NFC identifier
invalid identifier character
unterminated block comment
unterminated ordinary string
unterminated raw string
unterminated interpolated string
unterminated character literal
invalid escape sequence
invalid Unicode escape
invalid character literal length
malformed numeric literal
invalid base digit
missing exponent digits
invalid digit separator
invalid numeric suffix
unexpected byte-order mark
```

An illegal source character produces one `ILLEGAL` token, emits mandatory
`L1020` (`lexer.invalid-source-character`) over that Unicode scalar, and then
advances by exactly one scalar unless a larger malformed token has already been
recognized. A scalar already owned by a more specific lexer diagnostic, such
as invalid UTF-8 recovery, does not receive an additional `L1020`.

An embedded `U+0000` is not end of file. At an ordinary token boundary it is
an invalid source character governed by `L1020`, after which lexing continues.
Inside a literal or comment it remains content governed by that token's own
lexical rules. Frontends must therefore represent end of input independently
from the rune value zero.

---

# 21. Lexer and parser boundary

The lexer is responsible for:

- source decoding;
- whitespace;
- comments;
- identifier spelling;
- reserved-word recognition;
- literal boundaries;
- escape validation;
- operator and punctuation tokens;
- source locations;
- malformed-token diagnostics.

The parser is responsible for:

- grammatical role;
- contextual `set` type/accessor resolution;
- contextual operator `x`;
- contextual compound operator `not in`;
- declaration structure;
- type-argument structure;
- expression precedence;
- statement boundaries;
- property accessor context;
- attribute structure;
- raw metadata placement.

Sema is responsible for:

- name resolution;
- reserved symbol conflicts not enforced lexically;
- type validity;
- literal range;
- contextual literal type;
- matrix-operator operand validity;
- contract validity;
- annotation meaning.

The implementation may move a validation earlier when that improves diagnostics,
but the user-visible semantics must remain the same.

---

# 22. Formatter requirements

The formatter must:

- preserve comments;
- preserve literal values;
- preserve raw-string content;
- write canonical spaces around operators;
- write `left x right`;
- remove trailing whitespace;
- write one final newline;
- avoid semicolon insertion;
- preserve valid digit separators unless a numeric formatting rule explicitly
  canonicalizes them;
- keep declaration metadata attached to its declaration;
- preserve Unicode identifier spelling exactly after NFC validation.

The formatter must not rename identifiers or normalize them silently.

---

# 23. LSP and syntax-highlighting requirements

Tooling must distinguish:

- hard keyword;
- contextual reserved word;
- built-in lowercase type;
- nominal type;
- ordinary identifier;
- contextual operator `x`;
- property `set`;
- collection type `set`;
- bare `_`;
- visibility-prefixed identifier;
- literal;
- comment;
- documentation comment;
- attribute;
- raw declaration metadata.

Semantic highlighting may refine the lexer's initial token classification.

For example, lexer spelling `x` may begin as an identifier and later be
highlighted as an operator after parsing.

---

# 24. Implementation governance

Current implementation state for this rulebook is tracked by
`frontend.lexical-structure` in `implementation-status.yaml`.

---

# 25. Required tests

The lexer test suite must include valid and invalid coverage for:

```text
UTF-8 and BOM
LF, CRLF, and CR
ASCII whitespace
unsupported Unicode whitespace
ASCII identifiers
Unicode identifiers
NFC and non-NFC identifiers
bare _
_name
__name
reserved words
built-in type names
contextual set
identifier x
operator x
line comments
block comments containing /* text (no nesting)
documentation comments
ordinary strings
raw strings
interpolated strings
character literals
escapes
integer bases
fractions
leading-period fractions
exponents
digit separators
suffixes
ranges
spread
longest-match punctuation
semicolons
illegal characters
unterminated tokens
source positions
```

Invalid integration cases must document:

```sec
/* Expected error: ...
 * Reason: ...
 */
```

Lexer unit tests must verify:

- token type;
- source lexeme;
- byte range;
- line;
- column;
- recovery token after an error.

---

# 26. Required synchronization

This rulebook must be synchronized with:

```text
names_scopes_visibility.md
types.md
contracts.md
properties.md
shaped-types.md
declarations/registers.md
enums.md
types/units.md
functions.md
declarations/lambda-functions.md
attributes.md
operators.md
grammar.md
formatter.md
diagnostics.md
parser_recovery.md
core-library.md
stdlib.md
compiler_pipeline.md
implementation-status.yaml
VS Code grammar
LSP token classification
lexer implementation
lexer tests
parser implementation
parser tests
```

When a new keyword, modifier, contract word, compiler-known lowercase type, or
punctuation token is introduced, this rulebook and the tooling inventories must
be updated in the same change.

---

# 27. Design summary

Sec source is UTF-8 and Unicode-aware, but intentionally strict about invisible
or ambiguous source text.

Identifiers are case-sensitive NFC spellings.

Keywords, modifiers, contract words, and compiler-known lowercase type names
cannot be reused as declarations.

`set` is a contextual spelling: it denotes the built-in set type or a property
setter in those grammar contexts and remains an ordinary identifier elsewhere.

`x` remains an ordinary identifier spelling and becomes matrix multiplication
only in infix expression context.

Block comments do not nest, literals retain exact source information, semicolons do not
terminate statements, and the lexer always prefers the longest valid token.

---

## 17. MLIR body payload

After the contextual word `mlir` introduces a function body
(`rules/foundations/grammar.md` § 32), the lexer frames the payload up to the
matching closing brace using MLIR lexical rules: braces inside string literals and
comments do not count. The payload is retained byte for byte with its source
ranges and is not tokenized as Sec. `mlir` is contextual and remains usable as an
identifier elsewhere.

The word is the marker only when a callable signature is complete before it and
`{` follows, with only whitespace and comments between. A signature that still
needs its result type takes `mlir` as a type name: `fn F() mlir { ... }` has a Sec
body. For a function without a name, the marker stands on the line where the
signature ends.

An unterminated payload emits `L1022` (`lexer.unterminated-mlir-body`) on its opening
brace. The payload then ends before the first following line that starts a Sec
declaration, or at the end of the file when no such line exists.
