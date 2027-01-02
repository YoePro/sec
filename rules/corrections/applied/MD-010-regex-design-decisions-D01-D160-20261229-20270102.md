# MD-010 — Regular Expressions: Design Decision Checkpoint (D1–D160)

- **Status:** Design decisions complete; D1–D160 approved; not yet a canonical rulebook
- **Created:** 2026-12-01
- **Last updated:** 2026-12-29
- **Document revision:** 7.0
- **Sec language version:** 0.1
- **Decision ID:** MD-010 — regular-expressions
- **Completed blocks:** B1 (D1–D11), B2 (D12–D20), B3 (D21–D30), B4 (D31–D40), B5 (D41–D50), B6 (D51–D60), B7 (D61–D70), B8 (D71–D99), B9 (D100–D110), B10 (D111–D120), B11 (D121–D144), B12 (D145–D160)
- **Current block:** B1–B12 complete; normative drafting and integration next
- **Next step:** Write the dedicated normative regex rulebook and synchronized integration/governance amendments
- **Source:** D1–D144 checkpoint revision 6.0 dated 2026-12-28 and subsequent approved B12 design decisions through 2026-12-29. Earlier checkpoints are incorporated unchanged except for status/cross-reference updates.
- **Repository reference:** `6e589f2843aa3fc1fa812ad11f574d6d924b6dcf` (reference consulted when MD-010 design resumed; not reverified for this checkpoint)
- **Later repository observation:** `db13db180198cf3cc3839997e0abb732b6489631` was the last main reference reported in the B8 discussion, checked on 2026-12-11. B10 consulted main at `5d7ec6e70d2d97ed59197f2571198547d894e9b7`; B11 consulted `d97ea8fb67f9d09ef7c29f1af589be365b96ca11` (2026-12-26). B12 consulted main at `666435d7a80d2d578c3e1816d67bc035960e072f` (2026-12-29), including the current Semantic IR, contracts and P22 rulebooks. This checkpoint records decisions; it does not claim a fresh repository audit at delivery.
- **Related rulebooks:** `rules/types/contracts.md`, `rules/types/types.md`, `rules/foundations/grammar.md`, `rules/foundations/lexical_structure.md`, `rules/mlir/packages/sec-mlir-dialect_package22.md`
- **Decision tracking:** `missing-decisions.yaml`, MD-010
- **Canonical destination:** Dedicated regex rulebook; exact repository path not yet decided

> This checkpoint preserves the approved design decisions so that work can continue in another conversation without reopening them. It is not the finished regex rulebook, an implementation report or an instruction to close MD-010. The approved decisions are distinguished from deferred proposals and unresolved integration details. Pattern examples are decoded regex patterns unless explicitly shown as Sec source code. Where older decision text refers to a matter as not yet decided, the later approved B8–B12 decision resolves that historical open wording. No earlier paragraph or decision ID has been renumbered.

---

## § 1. Scope and existing constraints

**§ 1(1).** MD-010 defines one regular-expression language shared by Sec type contracts, compile-time evaluation and the runtime regex library. The library is not limited to validating type contracts.

**§ 1(2).** The existing `regex` contract accepts a string pattern established by semantic compile-time evaluation (MD-011). The established grammar is `RegexContract ::= Contextual("regex") Expression`. The contract applies to string-like named types through the named-type chain. The dedicated regex rulebook shall own regex syntax and matching semantics; the contracts rulebook shall reference that semantics rather than create a separate dialect.

```sec
type ProductCode string regex "[A-Z]{3}[0-9]{5}"
```

**§ 1(3).** Until MD-010 is normatively integrated and matching is implemented, the existing restrictions remain. The repository reference recorded above described semantic regex-contract validation as blocked by MD-010, with Sema retaining the pattern and rejecting the contract with S1058. Package 22 must not claim validated regex contracts through a placeholder engine or an unverified lowering path. This checkpoint does not change implementation status.

**§ 1(4).** Sec strings are valid UTF-8. A `rune` represents a Unicode scalar value; a string does not require 32 bits of storage for every scalar. Public text positions follow the established rune-index model. `StringView` is the established borrowed UTF-8 text view.

---

## § 2. B1 — Dialect and fundamental design principles

### B1-D1 — Sec-owned regex dialect

**Status: Approved.**

**§ 2.1(1).** Sec defines and owns its normative regular-expression dialect. RE2 and Rust Regex are the principal design inspirations. Familiar regex syntax is preferred where consistent with Sec's guarantees; neither compatibility with PCRE2 nor the behavior of any external engine is normative.

**§ 2.1(2).** Compile-time and runtime execution use the same language and semantics. Implementations may change their internal engine without changing accepted pattern meaning or matching results.

### B1-D2 — Supported and excluded constructs

**Status: Approved.**

**§ 2.2(1).** Sec 0.1 excludes backreferences and all lookaround constructs:

| Construct | Example | Sec 0.1 |
|---|---|---|
| Backreference | `(abc)\1` | Unsupported |
| Positive lookahead | `foo(?=bar)` | Unsupported |
| Negative lookahead | `foo(?!bar)` | Unsupported |
| Positive lookbehind | `(?<=foo)bar` | Unsupported |
| Negative lookbehind | `(?<!foo)bar` | Unsupported |
| Capturing group | `(abc)` | Supported |
| Named capture | `(?<name>abc)` | Supported |
| Non-capturing group | `(?:abc)` | Supported |
| Lazy quantifier | `.*?` | Supported |

**§ 2.2(2).** External packages may implement more advanced or different regex dialects. Such packages do not extend or redefine the language's canonical regex contracts. Future Sec versions may reconsider excluded constructs without compromising the complexity guarantee.

### B1-D3 — Complexity and resource guarantees

**Status: Approved.**

**§ 2.3(1).** A single matching or search operation shall have at most `O(m * n)` time complexity, where `m` denotes compiled pattern size and `n` denotes input length. For a fixed compiled pattern this is linear in input length. Exponential backtracking is forbidden.

**§ 2.3(2).** Matching-engine memory consumption must be bounded and must not grow without control. Resource exhaustion is distinct from a successful operation finding no match. D53 fixes the workspace guarantee; the exact resource-limit API remains to be specified in B7/B8.

**§ 2.3(3).** The rulebook specifies guarantees, not a required matching algorithm. NFA, DFA and other engines are permitted if they satisfy all normative requirements.

**§ 2.3(4).** The approved complexity bound concerns a single match or search, not yet aggregate operations such as repeated searching, splitting or replacement. D52 refines the single-operation time bound to `O(m * (n + 1))` and defines the general metric; the exact accounting metric and the complexity of aggregate operations remain to be formalized.

### B1-D4 — Unicode text, not binary data

**Status: Approved.**

**§ 2.4(1).** Sec 0.1 regex operates on valid UTF-8 text, including `string` and `StringView`. The matching unit is a Unicode scalar value (`rune`), and public matching positions are rune indexes.

**§ 2.4(2).** No implicit normalization or character-encoding conversion occurs. Byte-oriented regular expressions are outside Sec 0.1 and may be considered in a future version.

### B1-D5 — Leftmost-first matching

**Status: Approved.**

**§ 2.5(1).** The matching policy is leftmost-first, not POSIX leftmost-longest. Among possible starting positions the earliest wins; alternatives are prioritized in their written order, with greedy/lazy behavior as specified in D13.

| Pattern | Input | First search match |
|---|---|---|
| `a\|ab` | `abc` | `a` |
| `ab\|a` | `abc` | `ab` |

**§ 2.5(2).** Type contracts require a whole-value match. They must not be implemented merely as a first substring search followed by testing its length. Alternative priority cannot reject a whole-value match that is available through another alternative. D41–D50 complete the capture and priority decisions.

### B1-D6 — Versioning

**Status: Approved.**

**§ 2.6(1).** The regex dialect is versioned as part of the Sec language. No separate regex-version argument is required. Existing valid patterns must not change meaning within the same language version; new constructs may be introduced only without changing existing semantics within that version.

**§ 2.6(2).** Unsupported constructs are explicitly rejected. The Unicode database version is fixed for the relevant language version, so compile-time and runtime produce identical semantic results. The actual version identifier must be established during rulebook integration; it was not selected in D6.

### B1-D7 — Ordinary string patterns

**Status: Approved.**

**§ 2.7(1).** Sec 0.1 introduces no dedicated regex literal, literal delimiter or regex-literal type. Regex patterns are ordinary Sec string values. The regex parser consumes the decoded string, after Sec's own string escape interpretation.

**§ 2.7(2).** Dynamic construction of patterns is permitted. The compiler may precompile constant patterns when doing so preserves semantics. The exact runtime API is reserved for B8.

```sec
type ProductCode string regex "[A-Z]{3}[0-9]{5}"
```

The discussion also used `regex.Compile(...)` as an illustrative library call, not as an approved declaration or final package API.

### B1-D8 — Deterministic, environment-independent matching

**Status: Approved.**

**§ 2.8(1).** Matching semantics are independent of OS locale, user language settings, host Unicode database, architecture and choice of matching engine.

**§ 2.8(2).** Equal pattern and text, with equal effective flags and language version, yield equal semantic results whenever the operation completes. Locale-specific behavior is not implicitly introduced, including Turkish-specific case mapping of `I`, `i`, `İ` and `ı`.

### B1-D9 — Strict pattern validation

**Status: Approved.**

**§ 2.9(1).** Invalid and unsupported patterns are rejected rather than silently repaired or reinterpreted. The engine does not guess the programmer's intent.

| Decoded pattern | Reason for rejection |
|---|---|
| `\q` | Unknown escape |
| `[z-a]` | Reversed interval |
| `a{5,2}` | Invalid repetition bounds |
| `(abc` | Unclosed group |
| `a**` | Invalid quantification |
| `(?=abc)` | Unsupported construct |

**§ 2.9(2).** Invalid compile-time contract patterns cause compilation diagnostics. Dynamically compiled invalid patterns produce typed errors through `Result`. Specific error types and diagnostic identifiers are to be defined in B11.

### B1-D10 — No silent semantic degradation

**Status: Approved.**

**§ 2.10(1).** Target limitations may restrict availability, never change semantics. An implementation must not silently substitute ASCII for Unicode, discard parts of a pattern, alter match priority, substitute a semantically incompatible external engine or report no match when execution actually failed.

**§ 2.10(2).** Known target-capability limitations at compile time produce diagnostics. Runtime resource failures are reported through typed errors. This requirement applies to embedded and bare-metal targets as well as general-purpose systems.

### B1-D11 — Explicit ASCII semantics

**Status: Approved; detailed scope subsequently fixed by D21, D28 and D30.**

**§ 2.11(1).** Unicode semantics are the default. The programmer may explicitly select ASCII character-class, word-boundary and case-folding semantics without changing the underlying string representation or switching to byte matching.

**§ 2.11(2).** The ASCII mode does not imply ASCII-only input. Strict ASCII validation can be expressed using a whole-value pattern such as `[[:ascii:]]*` (D30). No additional strict-input flag has been approved. D34–D35 select `a` and specify its lexical scope.

**§ 2.11(3).** A dedicated ASCII-restricted or alternative-representation string type is a separate, deferred language-design topic for a later version of Sec, not a dependency of MD-010. ASCII text already occupies one UTF-8 byte per scalar.

---

## § 3. B2 — Pattern syntax

### B2-D12 — Fundamental operators and precedence

**Status: Approved.**

| Syntax | Meaning |
|---|---|
| `abc` | Literal scalar sequence |
| `.` | One scalar, subject to line-break and dotall rules |
| `a\|b` | Alternation |
| `(...)` | Capturing group |
| `(?:...)` | Non-capturing group |
| `[abc]` | Character class |
| `[^abc]` | Negated character class |
| `[a-z]` | Scalar range |
| `a?` | Zero or one |
| `a*` | Zero or more |
| `a+` | One or more |
| `a{n}` | Exactly n |
| `a{n,}` | At least n |
| `a{n,m}` | Between n and m, inclusive |

**§ 3.1(1).** Precedence, highest to lowest: grouping and atoms, quantification, concatenation, alternation. Character-class-specific precedence is defined separately in D24.

### B2-D13 — Greedy and lazy quantifiers

**Status: Approved.**

**§ 3.2(1).** Quantifiers are greedy by default. A trailing `?` selects lazy priority. D34 introduces the explicit `U` flag, which inverts these priorities.

| Greedy | Lazy |
|---|---|
| `a?` | `a??` |
| `a*` | `a*?` |
| `a+` | `a+?` |
| `a{n}` | `a{n}?` |
| `a{n,}` | `a{n,}?` |
| `a{n,m}` | `a{n,m}?` |

For input `abbbcbbbc`, `a.*c` first matches `abbbcbbbc`; `a.*?c` first matches `abbbc`.

**§ 3.2(2).** Possessive quantifiers (such as `a++`, `a*+`, `a?+`) and atomic groups (`(?>...)`) are not supported in Sec 0.1. Greedy/lazy behavior is a matter of priority, not an exemption from the complexity guarantee.

### B2-D14 — Empty expressions and zero-length matches

**Status: Approved.**

**§ 3.3(1).** Empty patterns, empty groups, empty alternatives and quantifiers producing zero length are valid.

| Pattern | Meaning |
|---|---|
| Empty pattern (zero scalars) | Matches an empty sequence |
| `()` | Captures an empty sequence |
| `(?:)` | Empty non-capturing group |
| `a\|` | Alternation with an empty branch |
| `a{0}` | Zero occurrences |
| `a*` | May match an empty sequence |
| `(a*)*` | Valid nested repetition |

**§ 3.3(2).** Neither the matching engine nor an operation such as FindAll, Split or ReplaceAll may loop indefinitely because of zero-length matches. Exact progression and adjacent empty/nonempty match rules are reserved for B9.

### B2-D15 — Escape sequences

**Status: Approved, including explicit octal notation.**

**§ 3.4(1).** The regex escape layer follows the Sec string-decoding layer. The approved basic escapes are:

| Regex escape | Meaning |
|---|---|
| `\n` | Line feed (U+000A) |
| `\r` | Carriage return (U+000D) |
| `\t` | Horizontal tab (U+0009) |
| `\f` | Form feed (U+000C) |
| `\v` | Vertical tab (U+000B) |
| `\a` | Bell (U+0007) |
| `\xHH` | Scalar specified by exactly two hexadecimal digits |
| `\u{HHHH}` | Scalar specified by one to six hexadecimal digits |
| `\o{...}` | Scalar specified by an explicit braced octal numeral |
| `\\` | Literal backslash |
| `\.` | Literal dot |
| `\*` | Literal asterisk |

**§ 3.4(2).** Regex metacharacters can be escaped for literal matching. Additional context-sensitive escapes are defined by their respective decisions, including character classes, anchors, extended mode and literal quoting.

**§ 3.4(3).** Numeric escapes denote Unicode scalars, never raw encoded bytes. Surrogates (U+D800–U+DFFF) and values greater than U+10FFFF are rejected. For example, `\xFF` denotes U+00FF; `\o{101}`, `\x41` and `\u{41}` all denote U+0041.

**§ 3.4(4).** Traditional ambiguous octal notation such as `\123` is rejected. Octal is permitted through `\o{...}`; the detailed lexical grammar of that numeral (including any digit-count restriction) remains to be formalized.

### B2-D16 — Repetition limits and resources

**Status: Approved (alternative C).**

**§ 3.5(1).** No arbitrary fixed language-level maximum repetition count is introduced. Very large or nested repetitions are not automatically syntax errors.

```regex
a{1000000000}
(a{10000}){10000}
```

**§ 3.5(2).** Pattern compilation and execution remain subject to explicit resource limits. A valid but excessively expensive pattern must be distinguished from an invalid pattern. Implementations may represent repetition compactly instead of expanding it, provided their semantics and complexity satisfy D3.

### B2-D17 — Extended mode

**Status: Approved.**

**§ 3.6(1).** Extended mode is explicitly selected with `(?x)` and is disabled by default. In this mode, unescaped ASCII whitespace outside character classes is ignored and `#` introduces a comment through the end of the line.

**§ 3.6(2).** Within character classes, whitespace and `#` remain literal. Outside character classes, `\#` and `\ ` permit literal matching even in extended mode.

```regex
(?x)
[A-Z]{3}       # Product category
-
[0-9]{5}       # Product number
(
    -
    [A-Z]{2}   # Optional country code
)?
```

D34–D35 settle flag syntax and scope; D39 confirms that class contents retain their literal whitespace and `#`. Exact lexical boundaries of extended-mode skipping remain for grammar integration.

### B2-D18 — Literal quoting

**Status: Approved.**

**§ 3.7(1).** `\Q...\E` marks a sequence of literal characters; regex metacharacters within the quoted sequence do not act as operators.

```regex
\QPrice (EUR): 12.50\E
```

**§ 3.7(2).** The standard library shall provide an escaping function that safely converts arbitrary text into a literal-match regex pattern, including text containing `\E`. Exact API and context-specific quoting rules remain to be specified.

### B2-D19 — Nested quantifiers

**Status: Approved.**

| Pattern | Validity |
|---|---|
| `a**` | Invalid |
| `a+*` | Invalid |
| `a{2}{3}` | Invalid |
| `(a*)*` | Valid |
| `(a+)+` | Valid |
| `(a{2}){3}` | Valid |
| `a*?` | Valid lazy quantifier |

**§ 3.8(1).** Consecutive quantification of the same atom is rejected, except for the lazy modifier. Explicit group nesting is legal.

**§ 3.8(2).** No arbitrary grammatical nesting-depth limit is imposed. Resource limits apply under D16. Nested repetition must satisfy D3, including patterns such as `(a+)+b`.

### B2-D20 — Metacharacters and contextual syntax

**Status: Approved.**

| Character | Outside a character class | Inside a character class |
|---|---|---|
| `.` | Scalar wildcard | Literal |
| `*`, `+`, `?` | Quantification | Literal |
| `(`, `)` | Grouping | Literal |
| `\|` | Alternation | Literal |
| `^` | Anchor | Leading negation, otherwise literal |
| `$` | Anchor | Literal |
| `-` | Literal | Range or literal according to position; `--` is also a set operator (D23) |
| `{`, `}` | Repetition syntax | Literal |
| `\` | Escape | Escape |

**§ 3.9(1).** Unmatched closing delimiters `)`, `]`, `}` outside character classes are syntax errors. Malformed repetitions such as `a{abc}` are rejected instead of being interpreted literally.

**§ 3.9(2).** Metacharacters may be escaped for literal matching. The later character-class decisions D23–D26 additionally define nested brackets, set operators, POSIX classes and scalar ranges; they refine the contextual syntax in this table.

---

## § 4. B3 — Unicode and character classes

### B3-D21 — Predefined character classes

**Status: Approved.**

| Escape | Unicode default | Explicit ASCII mode |
|---|---|---|
| `\d` | `Decimal_Number` | `[0-9]` |
| `\D` | Complement of `\d` | Complement of ASCII `\d` |
| `\w` | Unicode word-character set below | `[A-Za-z0-9_]` |
| `\W` | Complement of `\w` | Complement of ASCII `\w` |
| `\s` | `White_Space` | `[ \t\n\r\f\v]` |
| `\S` | Complement of `\s` | Complement of ASCII `\s` |

**§ 4.1(1).** The Unicode word-character set is the union of `Alphabetic`, `Mark`, `Decimal_Number`, `Connector_Punctuation` and `Join_Control`.

| Scalar | Unicode `\w` | ASCII `\w` |
|---|---|---|
| `A` | Yes | Yes |
| `ö` | Yes | No |
| `漢` | Yes | No |
| `٥` | Yes | No |
| `_` | Yes | Yes |
| `😀` | No | No |

**§ 4.1(2).** `[0-9]` remains an explicit ASCII digit range and is not equivalent to Unicode `\d`. Complements operate over the valid Unicode scalar domain, including when ASCII classification is selected (D30).

### B3-D22 — Unicode properties

**Status: Approved.**

**§ 4.2(1).** The dialect supports `\p{...}` for a Unicode property and `\P{...}` for its complement, including the following Unicode property families:

- General Category;
- Script;
- Script Extensions;
- Binary Properties;
- official aliases for supported property names and values.

| Pattern | Meaning |
|---|---|
| `\p{L}` | Letter category |
| `\p{Lu}` | Uppercase Letter |
| `\p{Ll}` | Lowercase Letter |
| `\p{Nd}` | Decimal Number |
| `\p{M}` | Mark category |
| `\p{Greek}` | Greek script |
| `\p{Latin}` | Latin script |
| `\p{White_Space}` | Unicode White_Space |
| `\p{Emoji}` | Unicode Emoji property |
| `\P{L}` | Complement of the Letter category |

**§ 4.2(2).** Definitions come from the Unicode version fixed by Sec, not custom competing categories or host data. A property matches scalar values, not emoji sequences or grapheme clusters. The exact property-name grammar, qualified Script/Script_Extensions spelling, alias normalization and ambiguity resolution require specification before the final rulebook is complete.

### B3-D23 — Set operations in character classes

**Status: Approved.**

**§ 4.3(1).** Character classes may contain nested classes and support union, intersection, difference, symmetric difference and leading complement.

| Syntax | Set operation |
|---|---|
| `ab` | Implicit union |
| `&&` | Intersection |
| `--` | Difference |
| `~~` | Symmetric difference |
| Leading `^` | Complement |

| Pattern | Meaning |
|---|---|
| `[a-z--[aeiou]]` | ASCII lowercase consonants |
| `[\p{Greek}&&\p{Lu}]` | Greek uppercase letters |
| `[\p{L}--\p{Latin}]` | Letters outside the Latin script |
| `[[a-f]~~[d-z]]` | `a`–`c` and `g`–`z` |

**§ 4.3(2).** The set operations may be resolved during pattern compilation and must not weaken the matching-complexity guarantee.

### B3-D24 — Character-class precedence

**Status: Approved.**

| Precedence (highest first) | Construction |
|---|---|
| 1 | Nested character classes |
| 2 | Scalar ranges |
| 3 | Implicit union |
| 4 | `&&`, `--`, `~~` |
| 5 | Leading `^` complement of the complete class |

**§ 4.4(1).** Intersection, difference and symmetric difference have equal precedence and associate from left to right. Nested classes provide explicit grouping.

```regex
[a-z--[aeiou]&&[a-m]]
```

The result is the set `b, c, d, f, g, h, j, k, l, m`.

### B3-D25 — POSIX-style ASCII character classes

**Status: Approved.**

**§ 4.5(1).** The following POSIX-style named classes have fixed ASCII base definitions irrespective of the selected Unicode/ASCII classification mode. `ascii` and `word` are supported extensions.

| Class notation inside `[...]` | ASCII base set |
|---|---|
| `[:alnum:]` | `[A-Za-z0-9]` |
| `[:alpha:]` | `[A-Za-z]` |
| `[:ascii:]` | U+0000–U+007F |
| `[:blank:]` | Space and horizontal tab |
| `[:cntrl:]` | U+0000–U+001F and U+007F |
| `[:digit:]` | `[0-9]` |
| `[:graph:]` | U+0021–U+007E |
| `[:lower:]` | `[a-z]` |
| `[:print:]` | U+0020–U+007E |
| `[:punct:]` | ASCII punctuation and symbols (graph minus alphanumeric) |
| `[:space:]` | `[ \t\r\n\v\f]` |
| `[:upper:]` | `[A-Z]` |
| `[:word:]` | `[A-Za-z0-9_]` |
| `[:xdigit:]` | `[A-Fa-f0-9]` |

```regex
[[:alpha:][:digit:]]+
[[:^digit:]]
[[:xdigit:]]{8}
```

**§ 4.5(2).** The approved examples include the negated POSIX class form. The interaction of the strict ASCII definition with Unicode case-insensitive expansion is not fully resolved by D25 and D29; see § 8. This checkpoint does not select one interpretation silently.

### B3-D26 — Scalar ranges and empty character classes

**Status: Approved.**

**§ 4.6(1).** Ranges are inclusive and ordered by numerical Unicode scalar value, never by locale-specific collation. Both endpoints must be single scalars; ranges crossing the surrogate interval contain only valid Unicode scalars.

| Pattern | Result |
|---|---|
| `[a-z]` | U+0061–U+007A |
| `[α-ω]` | U+03B1–U+03C9 |
| `[z-a]` | Invalid reversed interval |
| `[a-a]` | Singleton set |
| `[\d-z]` | Invalid nonscalar endpoint |
| `[-abc]` | Literal hyphen, a, b and c |
| `[abc-]` | a, b, c and literal hyphen |
| `[]` | Syntax error |
| `[^]` | Syntax error |
| `[a--a]` | Valid empty set, never matches a scalar |
| `[^a--a]` | Complement of the empty set, all valid scalars |

**§ 4.6(2).** A directly empty class is invalid, but an empty set resulting from a valid set expression is legal. The original discussion explicitly clarified that `[]` is the empty-class syntax, not a Markdown checkbox.

### B3-D27 — No implicit Unicode normalization

**Status: Approved.**

**§ 4.7(1).** Canonically equivalent but differently encoded scalar sequences are not automatically equal for matching. U+00E9 and U+0065 U+0301 are distinct sequences. Normalization, if desired, is performed explicitly before matching.

**§ 4.7(2).** The wildcard, quantifiers and public match positions operate on scalars, not grapheme clusters. The regex engine does not introduce an implicit grapheme segmentation or normalization layer.

### B3-D28 — Simple case folding

**Status: Approved.**

**§ 4.8(1).** Case-insensitive Unicode matching uses Unicode Simple Case Folding, not full case folding or locale-specific rules. A scalar is compared against a scalar; folding does not expand one scalar into a sequence or change the match length.

| Pair | Case-insensitive match |
|---|---|
| `A`, `a` | Yes |
| `Ö`, `ö` | Yes |
| `Σ`, `ς` | Yes |
| `ß`, `SS` | No |
| `ﬃ`, `ffi` | No |

**§ 4.8(2).** In explicit ASCII mode, case folding is limited to ASCII `A`–`Z` and `a`–`z`. Full case folding may be offered separately as text-processing functionality, without changing regex semantics.

### B3-D29 — Case folding before set operations

**Status: Approved.**

**§ 4.9(1).** When case-insensitive matching is active, case folding applies to the constituent character sets before set operations and complement. The resulting membership is based on the appropriate simple-fold equivalence classes.

| Pattern | Result |
|---|---|
| `(?i)[a-z]` | ASCII letters and their Unicode simple-fold equivalents |
| `(?i)[^a]` | Excludes both `a` and `A` |
| `(?i)[a-z--[aeiou]]` | Excludes lowercase and uppercase vowels |
| `(?i)[a&&A]` | Contains `a` and `A` |
| `(?i)[a--A]` | Empty set |

**§ 4.9(2).** Folding changes the matching predicate, not the input or captured text. A match of `ABC` against `(?i)abc` returns the original `ABC`, not a folded replacement.

### B3-D30 — Exact scope of ASCII mode

**Status: Approved.**

**§ 4.10(1).** ASCII mode changes implicit classification and case folding, not the valid input alphabet. Explicit Unicode properties and explicit non-ASCII scalar literals remain meaningful.

| Pattern | Matches `ö` in ASCII mode? |
|---|---|
| `\w` | No |
| `\W` | Yes |
| `.` | Yes |
| `[ö]` | Yes |
| `\p{L}` | Yes |
| `[[:ascii:]]` | No |

**§ 4.10(2).** To restrict an entire input to ASCII, the programmer may use `[[:ascii:]]*` with whole-value matching. ASCII mode itself is not a request for validation, conversion or an alternative text encoding.

**§ 4.10(3).** An implementation need not include Unicode property or folding tables when the selected pattern semantics do not require them. Explicit Unicode operations must still be correctly supported or fail with the appropriate capability/resource error; D10 prohibits silent substitution.

---

## § 5. B4 — Anchors, boundaries and flags

### B4-D31 — Anchors

**Status: Approved.**

| Anchor | Meaning |
|---|---|
| `^` | Beginning of text, or beginning of a line in multiline mode |
| `$` | End of text, or end of a line in multiline mode |
| `\A` | Absolute beginning of text, independent of flags |
| `\z` | Absolute end of text, independent of flags |
| `\b` | Word boundary (D33) |
| `\B` | Not a word boundary (D33) |

**§ 5.1(1).** Anchors are zero-width assertions and do not consume scalars. Without multiline mode, `$` matches only absolute end of text; it does not additionally match before a final line break.

**§ 5.1(2).** `\Z` and `\G` are not introduced in Sec 0.1. D38 settles anchor semantics for search start offsets and independent text views. Escape spellings within character classes and a separately bounded search end, if offered, remain integration details.

### B4-D32 — Unicode line breaks

**Status: Approved.**

**§ 5.2(1).** The following characters and sequence have line-break semantics independently of OS and ASCII mode:

| Representation | Scalar(s) | Name |
|---|---|---|
| `\n` | U+000A | Line Feed (LF) |
| `\r` | U+000D | Carriage Return (CR) |
| `\r\n` | U+000D U+000A | CRLF |
| `\v` | U+000B | Vertical Tab |
| `\f` | U+000C | Form Feed |
| `\u{85}` | U+0085 | Next Line (NEL) |
| `\u{2028}` | U+2028 | Line Separator |
| `\u{2029}` | U+2029 | Paragraph Separator |

**§ 5.2(2).** Without dotall (`s`), `.` does not match line-break scalars. With multiline (`m`), `^` and `$` recognize line boundaries. CRLF is one logical line break, even though it consists of two scalars, and no line anchor matches between CR and LF.

**§ 5.2(3).** The logical CRLF rule does not change the underlying scalar representation or the fact that matching positions are rune indexes. Exact final-empty-line behavior and the complete formal anchor-position predicate remain integration details. D37 adds the logical newline atom and D38 establishes the anchor domain.

### B4-D33 — Word boundaries

**Status: Approved.**

**§ 5.3(1).** `\b` succeeds at a position if exactly one adjacent scalar is a word character according to the active `\w` definition (D21). The missing neighbor at the beginning or end of text is treated as a non-word character.

**§ 5.3(2).** `\B` is the exact logical negation of `\b`. Word boundaries use the active Unicode or ASCII classification mode. They are not Unicode UAX #29 linguistic word segmentation; that may be provided by separate text-processing functionality.

| Input | Matches of `\b\w+\b` in Unicode mode | Matches in ASCII mode |
|---|---|---|
| `Hello world` | `Hello`, `world` | `Hello`, `world` |
| `räksmörgås` | `räksmörgås` | `r`, `ksm`, `rg`, `s` |
| `abc_123` | `abc_123` | `abc_123` |
| `漢字` | `漢字` | None |

### B4-D34 — Flag inventory and syntax

**Status: Approved.**

**§ 5.4(1).** The following flags are supported and disabled by default:

| Flag | Name | Effect |
|---|---|---|
| `i` | Case insensitive | Simple case folding (D28–D29) |
| `m` | Multiline | Line-based `^` and `$` (D31–D32) |
| `s` | Dotall | `.` includes line-break scalars |
| `x` | Extended | Comments and whitespace handling (D17) |
| `a` | ASCII | ASCII classification and case folding (D30) |
| `U` | Ungreedy | Inverts greedy and lazy quantifier priority |

**§ 5.4(2).** Flags may be enabled, disabled, combined and scoped as follows:

| Pattern syntax | Meaning |
|---|---|
| `(?i)` | Enable `i` for the following pattern in the current group |
| `(?-i)` | Disable `i` |
| `(?ims)` | Enable multiple flags |
| `(?im-s)` | Enable `i` and `m`, disable `s` |
| `(?i:abc)` | Enable `i` within this non-capturing group only |
| `(?-i:abc)` | Disable `i` within this non-capturing group only |

**§ 5.4(3).** The runtime pattern-compilation API shall also permit initial flag settings. Inline flag declarations modify those settings under D35. Exact API declarations are reserved for B8. Unknown flags are pattern errors.

**Rationale.** Conventional inline flags keep ordinary string patterns self-contained, including contracts. The explicit `a` spelling accurately describes ASCII classification without implying that Unicode scalar matching is disabled. `U` changes quantifier priority, not the set of accepted repetitions.

**Diagnostic guidance.** Identify unknown flags and their locations; explain supported flags and distinguish an invalid flag from an unsupported regex construction. Do not ignore a flag or silently substitute another mode.

### B4-D35 — Lexical flag scope

**Status: Approved.**

**§ 5.5(1).** Flags are lexical properties of the pattern, not dynamic state of the selected matching path. A nested group inherits the active flags at entry. Changes apply only to subsequent syntax in the current group and are restored at its closing delimiter. Scoped flag groups change flags only within the group. Alternation does not establish a separate flag scope.

| Pattern | Case-insensitive portion |
|---|---|
| `a(?i)bc` | `bc` |
| `a(?i:b)c` | `b` |
| `(?i)a(?-i)b` | `a` |
| `(a(?i)b)c` | `b` |
| `(a(?i)b\|c)d` | `b` and `c`, not `a` or `d` |

**§ 5.5(2).** All flags follow these scope rules, including `x`, `a` and `U`. No flag modifies earlier syntax retroactively.

**Rationale.** Static scope makes pattern analysis and compilation deterministic and avoids path-dependent parser or matcher settings.

**Diagnostic guidance.** Explain lexical scope in examples, hover and relevant diagnostics. When an invalid flag-group form is encountered, identify its introducer and distinguish scoped syntax from a standalone flag declaration.

### B4-D36 — Conflicting and repeated flags

**Status: Approved.**

**§ 5.6(1).** Within a single flag declaration each flag may occur at most once and must not be both enabled and disabled. Flag order is otherwise immaterial. Distinct declarations may change or repeat previous settings.

| Pattern | Validity | Reason |
|---|---|---|
| `(?ims)` | Valid | Distinct flags |
| `(?ii)` | Invalid | Repeated flag |
| `(?i-i)` | Invalid | Conflicting instructions |
| `(?i)(?i)` | Valid | Separate declarations |
| `(?i)(?-i)` | Valid | Explicit subsequent change |
| `(?q)` | Invalid | Unknown flag |
| `(?i-)` | Invalid | Missing disabled flag |

**Rationale.** A single declaration is a set of unambiguous instructions, not a last-wins sequence that can conceal accidental contradictions.

**Diagnostic guidance.** Point to the conflicting or repeated occurrence, and where useful to the earlier occurrence; explain the distinction between changing flags in a subsequent declaration and contradicting them in one declaration. For incomplete syntax, identify the missing flag or delimiter.

### B4-D37 — Logical line-break atom

**Status: Approved.**

**§ 5.7(1).** `\R` matches one logical line break from D32: LF, CR, CRLF, VT, FF, NEL, Line Separator or Paragraph Separator. It is independent of `m`, `s` and `a`. When matching starts at the CR of CRLF, the pair is consumed as one unit, not as a selectable shorter CR match.

**§ 5.7(2).** `\R{3}` matches three logical line breaks; `\R{2,}` can match a sequence of paragraph-separating breaks. `\R` is invalid within a character class because it can consume two scalars, whereas a class matches a single scalar.

**Rationale.** Logical newline matching avoids dependence on OS-specific line endings and complements the corresponding anchor rules without introducing general multi-scalar character classes.

**Diagnostic guidance.** For `[\R]`, explain the single-scalar constraint and suggest using `\R` as an atom outside the class. The precise behavior when a search starts at the LF half of CRLF remains an integration detail, not a newly approved rule (see § 8).

### B4-D38 — Anchor domains and search offsets

**Status: Approved.**

**§ 5.8(1).** Anchors and boundary assertions are evaluated against the complete supplied text. A search start index only restricts the earliest candidate start; it does not create an artificial beginning, line boundary or word boundary.

For text `abcdef` and search start rune index 3:

| Pattern | Match |
|---|---|
| `def` | Yes |
| `^def` | No |
| `\Adef` | No |
| `def$` | Yes |
| `\bdef` | No |

**§ 5.8(2).** A `StringView` supplied as text is its own match domain; the same examples all match a view containing only `def`. Its public positions and boundaries are relative to that view, not to the underlying owner's full text. Repeated searching must not create artificial boundaries.

**Rationale.** Offsets and text slicing are different operations. Preserving the original domain during repeated searching keeps assertions meaningful and consistent.

**Diagnostic guidance.** Explain this distinction in search API documentation and relevant diagnostics. Do not classify a valid pattern with an unsuccessful assertion as an invalid pattern.

### B4-D39 — Flag syntax inside character classes

**Status: Approved.**

**§ 5.9(1).** Character classes inherit the flags active at their lexical location; flag declarations do not exist inside class grammar. Characters forming flag-like syntax inside a class are interpreted under the class grammar, not as a directive.

| Pattern | Meaning |
|---|---|
| `(?i)[a-z]` | Case-insensitive range |
| `(?i:[a-z])` | Locally case-insensitive range |
| `(?a:\w)` | ASCII word characters |
| `[(?i:a-z)]` | Literal class characters and range `a-z`, not a flag change |
| `(?x)[a b#]` | Space and `#` remain literal |

**Rationale.** A class is a separate syntactic context, not a flag scope. This preserves a simple set grammar and avoids flag changes in the middle of set operations.

**Diagnostic guidance.** Do not reject valid literal class contents merely because they resemble a directive. Explain how to scope flags around a class when giving an applicable correction.

### B4-D40 — Quantification of assertions and flag directives

**Status: Approved.**

**§ 5.10(1).** Anchors, word-boundary assertions and standalone flag declarations may not be quantified directly. Groups remain quantifiable even if their contents can match without consuming a scalar (D14, D19, D48).

| Pattern | Validity | Reason |
|---|---|---|
| `^*` | Invalid | Directly quantified anchor |
| `$?` | Invalid | Directly quantified anchor |
| `\b+` | Invalid | Directly quantified assertion |
| `(?i)*` | Invalid | Flag declaration is not a match expression |
| `(?i:a)+` | Valid | Quantified scoped group |
| `(?:^a)*` | Valid | Quantified group |
| `(?:^)*` | Valid | Quantified zero-width group |
| `()*` | Valid | Quantified empty capture |

**Rationale.** Distinguish assertions and directives from groups that are valid match expressions without adding restrictions on what a group may contain. Termination remains a matching-engine obligation.

**Diagnostic guidance.** Identify the non-quantifiable construct and the quantifier; explain why a flag declaration is not a match expression. A group-based alternative may be offered when it expresses the intended operation, but not applied automatically.

---

## § 6. B5 — Groups, captures and match priority

### B5-D41 — Capture numbering

**Status: Approved.**

**§ 6.1(1).** Group 0 denotes the entire match. Capturing groups, including named groups, receive indexes starting at 1 in the lexical order of their opening parentheses. Non-capturing groups and flag groups receive no capture index. Group identity is fixed at compilation and is independent of match path and repetition count.

Pattern: `((?<year>\d{4})-(\d{2}))-(\d{2})`, text: `2026-12-02`.

| Index | Name | Captured text |
|---:|---|---|
| 0 | — | `2026-12-02` |
| 1 | — | `2026-12` |
| 2 | `year` | `2026` |
| 3 | — | `12` |
| 4 | — | `02` |

**Rationale.** Static identities make capture references analyzable and stable across alternative branches and repeated groups.

**Diagnostic guidance.** For statically known patterns and references, expose the capture layout and diagnose references to nonexistent groups where applicable. Exact runtime lookup errors belong to B8/B11.

### B5-D42 — Named capture groups

**Status: Approved.**

**§ 6.2(1).** `(?<name>...)` is the canonical named capture syntax. Names follow Sec's existing identifier rules, including Unicode identifiers, and are case-sensitive independently of `i`. Each capture name identifies exactly one group in the entire compiled pattern; duplicate names are forbidden even in distinct alternatives. Every named group also has its D41 numeric index.

| Pattern | Validity |
|---|---|
| `(?<year>\d{4})` | Valid |
| `(?<first_name>\w+)` | Valid |
| `(?<år>\d{4})` | Valid |
| `(?<123>\d+)` | Invalid identifier start |
| `(?<>\d+)` | Missing name |
| `(?<id>a)(?<id>b)` | Duplicate name |
| `(?<id>a)\|(?<id>b)` | Duplicate name |
| `(?P<name>a)` | Unsupported spelling |
| `(?'name'a)` | Unsupported spelling |

**Rationale.** A unique name maps directly to one static capture slot, avoiding ambiguity and supporting type checking, API design and editor tooling. One syntax is sufficient.

**Diagnostic guidance.** Report an invalid or missing name precisely. For a duplicate, reference both the duplicate and original group locations. For unsupported named-group notation, show the canonical spelling. Confirm the application of all existing Sec identifier restrictions during integration rather than inventing a second identifier grammar.

### B5-D43 — Absent versus empty captures

**Status: Approved.**

**§ 6.3(1).** A group's participation is distinct from its capture length. Individual captures use `Option[Capture]`: `None` means no capture participated on the selected path; `Some(capture)` means a capture exists, including a zero-length interval. Group 0 always exists for a successful match. The exact `Capture` declaration and access API are reserved for B8.

Pattern: `(a)?(b*)` (whole-value matches).

| Text | Group 1 | Group 2 |
|---|---|---|
| `abbb` | `Some("a")` | `Some("bbb")` |
| `bbb` | `None` | `Some("bbb")` |
| `a` | `Some("a")` | `Some("")` |
| Empty | `None` | `Some("")` |

The `Some("...")` notation in these tables abbreviates a `Capture` identifying the indicated text, not an actual `Option[string]` API.

**Rationale.** Absence is not an empty value. Sec's `Option` makes that distinction explicit and avoids sentinel values or guessing.

**Diagnostic guidance.** Documentation and tooling shall distinguish absence, a valid empty capture, and invalid group references; exact lookup error handling remains open.

### B5-D44 — Last capture, no capture history

**Status: Approved (alternative A).**

**§ 6.4(1).** When a group participates multiple times, its exposed capture is the most recent successful capture on the selected match path. Abandoned paths do not affect results. Capture history is not part of Sec 0.1.

| Pattern | Text | Capture |
|---|---|---|
| `(?<digit>\d)+` | `12345` | `digit` = `5` |
| `(?<digits>\d+)` | `12345` | `digits` = `12345` |

**Rationale.** A fixed set of capture slots avoids memory growing with repetition count and keeps each group's result type consistent. A future explicit capture-history facility could have independent resource requirements.

**Diagnostic guidance.** Explain the difference between quantifying a capture and capturing a quantified expression. Repeated captures are valid; they must not be treated as syntax errors.

### B5-D45 — Preserve captures across nonparticipating repetitions

**Status: Approved (alternative A).**

**§ 6.5(1).** A successful new capture replaces its previous value. Nonparticipation during a subsequent repetition leaves an earlier successful capture unchanged. Only captures on the ultimately selected match path count.

Pattern: `(a(b)?)+`, text: `aba`.

| Group | First repetition | Second repetition | Final capture |
|---:|---|---|---|
| 0 | — | — | `aba` |
| 1 | `ab` | `a` | `a` |
| 2 | `b` | Absent | `b` |

**Rationale.** Nonparticipation is not a capture event. Clearing the slot would contradict the last-successful-capture rule and introduce engine-dependent behavior.

**Diagnostic guidance.** Explain this rule in capture documentation and tests; no diagnostic is required merely because a repeated subgroup is absent in a later iteration.

### B5-D46 — Full-match eligibility before priority

**Status: Approved.**

**§ 6.6(1).** Whole-value matching requires a path consuming the entire supplied text. Only eligible paths compete under leftmost-first priority. It is not equivalent to a normal first-substring search followed by testing the returned length.

| Pattern | Text | Full match |
|---|---|---|
| `a\|ab` | `ab` | Yes, `ab` (ordinary search would select `a`) |
| `a+?` | `aaa` | Yes |
| `a*?` | `aaa` | Yes |
| `a\|b` | `ab` | No |

**Rationale.** A successful alternative or lazy repetition may need to consume additional input to satisfy the whole-value condition. Prematurely selecting a substring would invalidate legitimate type-contract values.

**Diagnostic guidance.** Distinguish search semantics from whole-value contract validation. CTE and runtime conformance must cover these examples; do not report a contract violation based on a failed post-search length check.

### B5-D47 — Priority among eligible matching paths

**Status: Approved.**

**§ 6.7(1).** The selected match must satisfy the complete pattern and operation-specific conditions. Among eligible paths, the earliest start position wins; at that position, ordered alternatives and greedy/lazy decisions determine priority according to the pattern's structure. An initially preferred branch that cannot complete the match does not win.

| Pattern | Text | Selected result |
|---|---|---|
| `a\|ab` | `ab` | `a` |
| `ab\|a` | `ab` | `ab` |
| `(a\|ab)c` | `abc` | `abc` |
| `(ab\|a)b` | `ab` | `ab`, group 1 = `a` |
| `(a+)(a+)` | `aaaa` | Group 1 = `aaa`, group 2 = `a` |
| `(a+?)(a+)` | `aaaa` | Group 1 = `a`, group 2 = `aaa` |

**§ 6.7(2).** Optimization may not change observable match selection, including capture participation, positions and text. Alternatives must not be reordered merely for speed when doing so changes results.

**Rationale.** Priority defines observable semantics, not an engine algorithm. Successful paths may be evaluated with any conforming implementation without requiring unbounded backtracking.

**Diagnostic guidance.** Document and explain leftmost-first and continuation eligibility rather than promising longest-match behavior. Conformance tests must detect changes to selected captures even when match existence is unchanged.

### B5-D48 — Zero-length repetitions and captures

**Status: Approved.**

**§ 6.8(1).** A repetition consuming no scalar may not be followed by another repetition at the same position unless the quantifier's minimum count requires it. Empty captures on the selected path are recorded normally. Greedy/lazy priority still applies. An engine shall never repeat indefinitely without progress.

| Pattern | Text | Group 1 on full match |
|---|---|---|
| `()*` | Empty | `Some("")` |
| `()*?` | Empty | `None` |
| `(){3}` | Empty | `Some("")` |
| `(a?)*` | `aaa` | `Some("")` |
| `(a?)*?` | `aaa` | `Some("a")` |

**Rationale.** The termination safeguard must not make capture results depend on a particular engine's internal loop detection. Required minimum repetitions and optional repetitions must be distinguished.

**Diagnostic guidance.** These examples are valid, not errors. Document the termination rule and verify exact captures across engines. Separate zero-width progress between distinct searches (B9) from internal repetition progress (D48).

### B5-D49 — Capture positions and half-open intervals

**Status: Approved.**

**§ 6.9(1).** Capture intervals are `[Start, End)`: `Start` is inclusive, `End` exclusive, and length is `End - Start`. Positions are rune indexes relative to the beginning of the supplied match domain (D38), never relative to the search offset. Empty captures have equal endpoints. Internal byte offsets may be used but must not be exposed as rune indexes.

Text: `Aå😀B`.

| Captured text | Start | End | Length |
|---|---:|---:|---:|
| `A` | 0 | 1 | 1 |
| `å` | 1 | 2 | 1 |
| `😀` | 2 | 3 | 1 |
| `å😀` | 1 | 3 | 2 |
| Entire text | 0 | 4 | 4 |
| Empty at end | 4 | 4 | 0 |

**Rationale.** Half-open rune intervals align with Sec text slicing, make empty results natural, and permit extracting matched text without copying where ownership and borrowing rules allow. No claim of constant-time UTF-8 rune-to-byte translation is made.

**Diagnostic guidance.** Explicitly identify rune indexes rather than byte offsets in API and diagnostic text. Exact position types and out-of-range behavior remain B8 decisions.

### B5-D50 — Selective collection of match information

**Status: Approved.**

**§ 6.10(1).** Match operations distinguish three information levels: Boolean (existence), Match (whole-match interval), and Captures (whole match and all capturing groups). The compiler and engine may omit capture recording if not requested. Type contracts require only whole-value existence and do not materialize captures; capture groups remain legal within contract patterns.

**§ 6.10(2).** The information level must not alter pattern semantics or match selection. The exact operations and signatures belong to B8.

**Rationale.** Avoid paying for unrequested results, especially in frequently checked contracts and resource-constrained systems, while maintaining a single language semantics.

**Diagnostic guidance.** Do not reject captures in a contract on the grounds that its result is Boolean. API documentation shall distinguish the result levels and their resource implications. Conformance must check that a cheaper information level does not produce different match existence or intervals.

---

## § 7. B6 — Algorithms, safety and complexity guarantees

### B6-D51 — Algorithm-independent matching

**Status: Approved.**

**§ 7.1(1).** No particular matching algorithm is mandated. Thompson NFA, DFA, lazy DFA, tagged NFA, bit-parallel methods, bounded backtracking with a verified complexity guarantee, and hybrids are permitted. Unbounded backtracking that violates the complexity guarantee is not permitted.

**§ 7.1(2).** Implementations may choose an algorithm based on pattern, requested information and target, and may switch algorithms during matching. All paths, including switching overhead, must satisfy the complexity guarantee and produce identical semantic results, including match priority, captures and whole-value acceptance.

**Rationale.** Different patterns and targets benefit from different techniques; literal searches need not use a general engine. The guarantee, not the name of the technique, determines admissibility.

**Diagnostic guidance.** Algorithm selection is not an observable language feature. A limitation of one algorithm must not silently alter accepted values. Report unsupported target capability or resource exhaustion under D10/D55 instead.

### B6-D52 — Formal single-operation time bound

**Status: Approved.**

**§ 7.2(1).** The maximum asymptotic time complexity for an individual matching or search operation is `O(m * (n + 1))`. Here `m` measures the pattern's semantic representation, including repetition and character-class costs, and `n` is the number of input Unicode scalars. This refines D3 and includes empty input. For a fixed compiled pattern, the bound is linear in input length plus constant overhead.

**§ 7.2(2).** The bound includes locating a valid start, alternatives, greedy/lazy priority, requested captures, assertions and algorithm-switching overhead. The implementation cannot claim compliance by omitting expensive internal stages from the measurement.

**§ 7.2(3).** Pattern compilation and operations producing multiple matches or materialized output have separate resource/complexity requirements (D54 and B9). An exact accounting metric for `m` must be formalized in normative integration without weakening this guarantee or allowing it to depend on `n`.

**Rationale.** The cost that matters is the entire single operation, not a chosen internal matching step. Adding one to the input length handles empty strings without an artificial zero-cost requirement.

**Diagnostic guidance.** A valid nested pattern is not an invalid pattern simply because a nonconforming engine would execute it slowly. Resource-limit errors remain distinct from grammatical or matching failures. State the single-operation guarantee accurately in API documentation.

### B6-D53 — Workspace independent of input length

**Status: Approved.**

**§ 7.3(1).** For a fixed compiled pattern, matcher workspace is independent of input length: `O(f(m))`. Memory may depend on the pattern and capture count; captures store positions rather than copies of matched text. DFA caches and other optimizations have bounded size. Matching recursion depth must not grow with input length.

**§ 7.3(2).** This is a workspace bound, not a bound on the caller's input storage or explicitly requested aggregate/materialized results. A strict `O(m)` space bound is not imposed; bounded caches may be useful.

**Rationale.** A large text must not require proportionally larger temporary matching storage. This enables use on resource-constrained targets without ruling out bounded optimization structures.

**Diagnostic guidance.** Explain workspace requirements separately from result allocation. An inability to satisfy the workspace limit is a resource failure, not a no-match result. Verify the bound using workspace instrumentation, not merely observed process memory.

### B6-D54 — Resource-bounded pattern compilation

**Status: Approved.**

**§ 7.4(1).** Pattern compilation must have controllable, configurable resource limits for time, memory and internal representation size. A valid but excessively costly pattern is distinct from a malformed pattern. Overflow while processing repetition counts or calculating representation size may not produce a corrupted or incorrectly accepted pattern.

**§ 7.4(2).** Compilation failure must not publish a partially usable compiled pattern. Compact repetition or class representations are permitted. No separate asymptotic time bound for pattern compilation is mandated for Sec 0.1.

**§ 7.4(3).** CTE and runtime obey the same safety and semantic rules, though their configured resource budgets may differ. CTE additionally follows D59.

**Rationale.** A hostile or simply large pattern can exhaust resources before any match occurs. Resource controls and transactional publication protect callers while permitting expensive optional optimizations.

**Diagnostic guidance.** Distinguish syntax, unsupported constructs, arithmetic/representation limits and exhausted configured resources. Identify the exceeded resource and relevant pattern region when available; suggest a suitable larger budget or reformulation without claiming the original pattern is invalid.

### B6-D55 — Configurable matching budgets

**Status: Approved.**

**§ 7.5(1).** Matching operations may be subject to configurable workspace, execution-work, optional elapsed-time and result-size/count budgets. Exhaustion produces a typed failure, not a successful no-match result. An aborted operation may not expose an incomplete result as successful.

**§ 7.5(2).** A portable work-budget guarantee shall not be defined by one engine's internal instruction count or state transitions. Time limits affect completion, not the language's matching semantics. CTE budget failure establishes neither contract success nor contract violation.

**Rationale.** Linear time for a fixed pattern does not imply a suitable absolute cost for every application, platform or input. Applications must be able to choose resource policies appropriate to their use case.

**Diagnostic guidance.** Identify the exhausted budget where possible and distinguish it from cancellation, invalid pattern and a genuine no-match outcome. The concrete budget types, units, defaults and error variants remain to be designed in B7/B8/B11.

### B6-D56 — Allocation-free matching with preallocated workspace

**Status: Approved.**

**§ 7.6(1).** Pattern compilation, matching and result materialization are separate resource phases. Compilation may allocate; result materialization may allocate according to the requested result. A compiled pattern can be reused without recompilation.

**§ 7.6(2).** An allocation-free matching path using caller-provided, preallocated workspace must be available. The operation must not perform hidden dynamic heap allocation when that path has been selected. Insufficient workspace is reported explicitly. Allocating convenience operations remain permissible.

**Rationale.** Real-time and bare-metal callers may forbid dynamic allocation. Separating setup, workspace and result construction enables predictable matching without imposing the restriction on every convenience API.

**Diagnostic guidance.** Clearly distinguish allocating and non-allocating operations; report insufficient workspace rather than falling back to hidden heap allocation. Exact workspace sizing, alignment, provisioning and ownership API belongs to B7/B8.

### B6-D57 — Failure isolation and reuse

**Status: Approved.**

**§ 7.7(1).** A matching resource failure leaves the compiled pattern valid and reusable, leaves the input unchanged and leaves workspace reusable without a manual reset. Temporary resources are released under Sec's ordinary destruction rules. Aborted matching state must not influence subsequent operations.

**§ 7.7(2).** A caller may retry using a larger budget. The resource failure is scoped to the operation, not treated as corruption of the compiled pattern. D58 applies the same reuse guarantees to cancellation.

**Rationale.** Predictable recovery and deterministic destruction prevent a temporary resource shortage from invalidating long-lived pattern objects or contaminating later results.

**Diagnostic guidance.** Explain that the operation failed and that its valid pattern/workspace may be reused. Conformance must exercise success, forced failure and retry on reused state. Exact concurrency guarantees are not implied by sequential reuse.

### B6-D58 — Cancellation integration

**Status: Approved.**

**§ 7.8(1).** Longer pattern compilation and matching operations shall be capable of integration with Sec's existing cancellation model. No independent regex cancellation mechanism is introduced. Cancellation is not no-match and follows D57 failure-isolation guarantees.

**§ 7.8(2).** Cancellation checking must not degrade the asymptotic matching bound. Context-independent operations, including allocation-free matching paths, may also be offered without requiring cancellation support. Ordinary contract validation must not incur mandatory unnecessary cancellation machinery.

**Rationale.** Long-running operations should cooperate with the application's existing shutdown and task-control infrastructure, without creating an unrelated model or forcing it upon all small operations.

**Diagnostic guidance.** Distinguish cancellation from no-match and resource-budget exhaustion; do not report a cancelled contract evaluation as a violated contract. Resolve concrete API/effect/error integration against the canonical cancellation rulebooks in B7/B8/B10/B11.

### B6-D59 — Reproducible CTE resource accounting

**Status: Approved.**

**§ 7.9(1).** CTE uses deterministic work and memory budgets for a given compiler version and configuration. Processor speed or temporary load may not determine whether a regex contract is semantically satisfied. An external time limit may abort compilation but cannot yield a semantic match outcome.

**§ 7.9(2).** Exceeded CTE budget is diagnosed separately from a contract violation. Where possible, identify the exhausted resource and a way to resolve it. Failure to establish the value's validity does not establish that the value is invalid (nor that it is valid).

**Rationale.** Reproducible semantic evaluation distinguishes proof failure due to resource limits from a proven false condition. Host performance is not part of the type's meaning.

**Diagnostic guidance.** Explicitly state that evaluation could not complete, identify its budget and source context, and do not issue a misleading mismatch diagnosis. The broader CTE policy remains owned by the relevant canonical rulebook; B10 will integrate regex with it.

### B6-D60 — Verification of complexity and security guarantees

**Status: Approved.**

**§ 7.10(1).** Complexity claims must have algorithmic justification and be verified through tests. Timing measurements alone are insufficient. Tests must exercise intentionally difficult patterns and untrusted inputs; work and memory consumption must be measurable independently of elapsed time. Optimizations may not weaken normative guarantees.

| Test category | Required purpose |
|---|---|
| Nested quantifiers, e.g. `(a+)+b` on long nonmatching text | Detect exponential execution growth |
| Empty and zero-width repetition | Detect nontermination and incorrect captures |
| Large and nested repetition counts | Detect overflow, unbounded expansion and incorrect resource handling |
| Extensive Unicode class expressions | Exercise representation and compilation budgets |
| Large inputs for a fixed pattern | Verify input-length-independent workspace |
| Exhausted budgets | Verify typed failure, cleanup and reusable state |
| Engine/algorithm switching | Verify identical observable semantics and total cost accounting |
| Allocation-free execution | Verify absence of hidden dynamic allocation |

**§ 7.10(2).** The guarantees apply equally to patterns and text originating from untrusted sources. Tests support, but do not replace, the algorithmic argument. B12 shall establish the full conformance and integration plan.

**Rationale.** Predictable cost and resource safety must be verifiable implementation properties, not aspirational claims or benchmarks restricted to friendly inputs.

**Diagnostic guidance.** Verification failures are compiler/library implementation defects, not user pattern errors. Conformance reports should separate semantic divergence, complexity regressions, resource-limit misclassification and unexpected allocation. No test result or implementation completion is claimed by this checkpoint.

---

## § 7A. B7 — Compiled patterns, ownership and memory

This block records D61–D70 as approved in the design discussion through 2026-12-09. `Pattern`, `Workspace`, `Match`, and `Capture` are working names; exact public declarations and signatures belong to B8. The ownership and semantic guarantees are approved independently of those names. Diagnostic and verification guidance below records the rationale and its implications, not new diagnostic identifiers or error variants.

### B7-D61 — Ownership model of compiled patterns

**Status: Approved.**

**§ 7A.1(1).** A dynamically compiled pattern is an owning, immutable object. It owns its compiled representation, follows ordinary Sec move semantics, cannot be implicitly copied, and releases its resources through ordinary deterministic destruction. A compiled pattern must not retain a borrowed reference to the source pattern string. Explicit copying and static storage are governed by D66 and D67 respectively.

**§ 7A.1(2).** Matching uses read-only access (`ref`) to the compiled pattern. Multiple concurrent matches may use the same immutable pattern through legal read-only references, provided each operation has its own exclusive mutable workspace and all ordinary Sec lifetime, borrowing and concurrency requirements are satisfied.

| Conceptual object | Responsibility |
|---|---|
| `Pattern` | Owns the immutable dynamically compiled representation; static representation is handled by D67. |
| `Workspace` | Owns or borrows mutable matching workspace. |
| `Match` | Represents the result of a match, independently of the engine's workspace. |

**Rationale.** Separating the immutable pattern from mutable execution state enables reuse, concurrent execution and allocation-free matching without introducing hidden reference counting or locking. The normal Sec ownership model suffices.

**Diagnostic guidance.** Explain invalid implicit copies, use after move and borrow-lifetime violations using canonical Sec diagnostics. Distinguish sharing the immutable pattern from sharing mutable workspace. Do not promise unrestricted cross-task reference transfer independently of existing concurrency rules.

### B7-D62 — Workspace ownership

**Status: Approved.**

**§ 7A.2(1).** Workspace supports both owning and borrowing forms. The owning form acquires storage when constructed and releases it on destruction. The borrowing form uses existing storage supplied through exclusive mutable access and cannot outlive that storage.

**§ 7A.2(2).** A workspace is reusable between operations. Matching requires exclusive mutable access; simultaneous matches require separate workspaces. Borrowed storage must never be silently grown through heap allocation. Insufficient workspace is reported as a typed failure rather than a no-match result or a hidden allocation.

**Rationale.** Ordinary ownership and borrowing provide memory safety and prevent conflicting mutable access. The caller can choose heap, stack, static or other supported storage without a separate regex-specific memory model.

**Diagnostic guidance.** Explain overlapping mutable borrows and invalid lifetimes through established Sec rules. For insufficient capacity, identify the workspace requirement where available and suggest provisioning sufficient compatible storage. The exact owning/borrowing type declarations and memory interfaces remain open for B8.

### B7-D63 — Pattern-independent reusable workspace

**Status: Approved; alternative B.**

**§ 7A.3(1).** A workspace is not permanently bound to one compiled pattern. It may be reused with any pattern for which its capacity and other memory requirements are satisfied.

**§ 7A.3(2).** A compiled pattern's workspace requirements shall be queryable without performing a match. Requirements may depend on the requested information level (D50), including whether captures are requested. Compatibility is checked before matching starts; inadequate capacity is a typed failure.

**§ 7A.3(3).** After an operation ends, the workspace shall not retain references to previously used patterns or input. This also applies after failure under D57.

**Example.** An application using one hundred patterns sequentially may reserve one workspace meeting the requirements of every pattern instead of reserving one hundred separate workspaces. Concurrent operations still require distinct workspaces.

**Rationale.** Reuse avoids unnecessary allocations and permits callers on small targets to provision scratch storage in advance.

**Diagnostic guidance.** Distinguish workspace incompatibility from malformed patterns and true no-match. Report required versus supplied capacity or other relevant memory requirements where available. Exact size/alignment types and query signatures are not decided.

### B7-D64 — Position-based matching results

**Status: Approved; alternative C.**

**§ 7A.4(1).** The fundamental match result contains positions, not copies of matched text and not references into the input, pattern or matching workspace. An owning result owns its position data; caller-provided result storage is the separate borrowing form approved in D65.

**§ 7A.4(2).** Positions follow D49: half-open rune-index intervals relative to the original match domain. The workspace may be reused immediately after matching completes. Matched text can be extracted from the original input as a borrowed `StringView`; copying it is an explicit operation.

**§ 7A.4(3).** A position-based result does not itself establish the identity or unchanged contents of the original text. The caller is responsible for using positions with the correct, unchanged text. Ordinary bounds and borrowing rules still apply when accessing that text.

**Example.** A match covering the two scalars `å😀` in `Aå😀B` records `[1, 3)`. It need not keep either the string or the compiled pattern alive. Extraction from the original text is separate.

**Rationale.** Position-based results avoid copying and unnecessary lifetime dependencies, while remaining independent of the internal engine and scratch storage.

**Diagnostic guidance.** Document that positions are rune indexes, not byte offsets, and that equal-length unrelated text is not necessarily the original match domain. Do not promise detection of arbitrary wrong-source reuse when the result contains no source identity. Apply normal bounds and lifetime diagnostics to text extraction.

### B7-D65 — Owning and preallocated capture storage

**Status: Approved.**

**§ 7A.5(1).** Capture results support an owning storage form and a caller-provided preallocated storage form. The number of capturing groups is known at pattern compilation and is queryable. Each capture requires only participation state and positions (D43, D49); group zero represents the whole match (D41).

**§ 7A.5(2).** Result storage is separate from matching workspace. Insufficient result capacity is a typed error. Results using caller-provided storage obey ordinary Sec borrowing rules; they may depend on that storage, but not on the original input, pattern or matching workspace. Boolean and whole-match-only operations require no separate capture storage.

**Rationale.** Full capture functionality must be available along the allocation-free execution path established by D56. Requiring dynamic result allocation would otherwise defeat this guarantee for callers who need captures.

**Diagnostic guidance.** Distinguish insufficient result storage from insufficient matching workspace. Explain required capacity, when known, and the lifetime of the borrowed result storage. Do not imply that the public group count includes or excludes group zero until the exact query and buffer layout are defined in B8.

### B7-D66 — Explicit copying of compiled patterns

**Status: Approved.**

**§ 7A.6(1).** Implicit copying is prohibited. Ordinary moves transfer ownership. Explicit `.Copy()` creates a self-contained owning copy, with an independent lifetime. Copying is fallible because allocation may be required.

**§ 7A.6(2).** Copying preserves flags, group identities and all semantic properties. It does not require recompiling the source regex. It introduces no hidden reference counting or shared ownership. Normal read-only borrowing is sufficient for ordinary concurrent matching.

**Rationale.** An explicit independent copy allows separate ownership and lifetimes where necessary, such as transferring ownership to different tasks, while avoiding unnecessary copying in ordinary use.

**Diagnostic guidance.** Explain why an implicit copy is invalid and suggest a legal move, read-only borrow or explicit fallible copy as appropriate. Do not invent a copy error type or exact signature before B8/B11. Verify that destroying either independent copy does not invalidate the other.

### B7-D67 — Statically compiled patterns

**Status: Approved.**

**§ 7A.7(1).** Patterns may be compiled during Sec program compilation and placed in read-only static storage in the target program. Such patterns require neither runtime pattern compilation nor dynamic allocation for their representation. They are accessible through read-only references and have the same matching semantics as dynamically compiled patterns.

**§ 7A.7(2).** The compiler is responsible for target-compatible static representation. Retaining the source pattern string is not required. Static patterns are not owning heap objects and must not be destroyed or freed as such. This is a distinction between storage/lifetime forms, not between regex dialects.

**§ 7A.7(3).** Type contracts use the existing `regex` contract syntax directly. The compiler validates and precompiles the pattern; the programmer does not call `regex.Compile()` or import a regex package merely to declare a regex type contract.

```sec
type ProductCode string regex "[A-Z]{3}[0-9]{5}"
```

**§ 7A.7(4).** Static pattern storage does not by itself guarantee allocation-free matching or result materialization. Those are governed by D50, D56 and D65. The exact public mechanism for requesting static compilation outside contracts remains to be decided in B8/B10.

**Rationale.** Static compilation can eliminate the runtime pattern compiler from programs that only need precompiled patterns, particularly embedded and bare-metal applications. Read-only storage avoids unnecessary startup work and allocation while preserving contract semantics.

**Diagnostic guidance.** Report invalid constant patterns at their source location and distinguish target representation/capacity limitations from invalid syntax. Do not require runtime compilation, a library import or a library call for a regex contract. Verify target-compatible static data and absence of destruction of static pattern storage. No exact static API syntax or lowering encoding is approved here.

### B7-D68 — Opaque compiled representation and portability

**Status: Approved.**

**§ 7A.8(1).** The compiled representation is opaque, with no guaranteed public binary layout. It may differ between target platforms and compiler versions. Static representations are produced for the selected target.

**§ 7A.8(2).** Direct copying of the in-memory representation is not a supported serialization mechanism. Portable storage uses the source pattern, relevant initial flags and the regex dialect version. This is a description of the information to preserve, not an approved serialization format or API. A portable compiled-pattern format is deferred beyond Sec 0.1.

**Rationale.** Implementation freedom, portability and future optimization require avoiding a permanent public ABI for engine-private structures.

**Diagnostic guidance.** Do not advertise raw internal bytes as a portable representation. Explain version or target incompatibility when relevant. Explicitly distinguish `.Copy()` from byte-wise serialization and reconstruction. A specific diagnostic or serialization interface is not established by this decision.

### B7-D69 — Full immutability and execution-state separation

**Status: Approved.**

**§ 7A.9(1).** The compiled pattern is fully immutable, including internally. Matching may not mutate it, lazily initialize its structures, update internal statistics or employ internal locks to enable concurrent pattern sharing.

**§ 7A.9(2).** Mutable matching state, including lazy DFA caches and other mutable optimization structures, belongs to the workspace rather than the compiled pattern. Separate workspaces allow concurrent tasks or threads to match against the same immutable pattern through valid read-only references under ordinary Sec borrowing and lifetime rules.

**Rationale.** Actual immutability, rather than a merely read-only public API, allows read-only static storage, eliminates internal synchronization for pattern sharing, and improves predictability while still permitting mutable per-operation optimizations.

**Diagnostic guidance.** Conflicting workspace access is a borrowing or concurrency issue, not a reason to require mutable access to the pattern. Hidden mutation of a pattern, unexpected synchronization for its sharing or a write to read-only pattern storage is an implementation defect. Verify read-only storage and independent concurrent operations with distinct workspaces.

### B7-D70 — Equality and identity of compiled patterns

**Status: Approved.**

**§ 7A.10(1).** The compiled pattern type does not provide `==` or `!=` in Sec 0.1. No general compiled-pattern hash function is required. Its internal representation never defines public equality.

**§ 7A.10(2).** The programmer may use the original pattern string and initial flags as a cache key within a fixed dialect version. For persistent or cross-version storage, D68 additionally requires retaining the relevant dialect-version information. No canonical cache-key type or hashing API is introduced.

| Candidate notion of equality | Reason not to adopt as public pattern equality |
|---|---|
| Representation equality | Depends on private engine and target details. |
| Source equality | Source text need not be retained; different source text can express equivalent behavior. |
| Language equality | Accepting the same whole strings does not establish identical search, priority or captures. |
| Full behavioral equality | No simple, generally cheap public contract has been established. |

**Example.** `a+` and `aa*` accept the same set of whole strings, but the absence of a public pattern equality operator means this observation does not define `Pattern == Pattern`.

**Rationale.** The possible definitions of equality differ materially, and requiring one would risk expensive or misleading semantics as well as constraining opaque representation choices. The programmer can select a source-based identity policy when needed.

**Diagnostic guidance.** An attempted built-in `==` or `!=` on compiled patterns should explain that the type has no such comparison. Suggest source-and-flag keys when the programmer wants cache identity, not as a proof of semantic equivalence. Do not invent a hash or semantic-equivalence API.

---

## § 7B. B8 — Public language/core regex API and library boundary

This block records D71–D99 as approved. It specifies the basic Sec regex facility, including operational types and resource policy. It is not a standard-library implementation plan. The declaration fragments document the agreed public surface; private representations, visibility and effect annotations, overload matrices and exact lifetime syntax must be reconciled with current canonical Sec rules before final normative integration. The current declaration syntax is `type Name struct`; the planned removal of `type` from struct declarations is not enacted by MD-010. Enum syntax already omits `type`.

### B8-D71 — Language/core versus standard library

**Status: Approved.**

**§ 7B.1(1).** The canonical regex dialect and basic regex functionality belong to the language/core/runtime. Compiler support for static patterns, contract validation and compile-time evaluation uses this same facility. Ordinary dynamic compilation, matching, searching, captures and workspace support are fundamental operations, not dependent on importing a standard-library regex package.

**§ 7B.1(2).** Extensions and convenience operations that can be built on the fundamental facilities belong in libraries. Predefined patterns in particular (such as e-mail addresses or personal identity number formats) are library concerns. Split/replace and higher-level convenience APIs should not duplicate the fundamental matching interface. A possible future library module name is `regexp`; no final path or detailed standard-library API is approved.

**§ 7B.1(3).** The inclusion of the library boundary in this language decision book is exceptional and intentionally shallow. Standard-library packages have their own rulebooks and lifecycle. **Do not implement, stub, generate, schedule or mark implementation of a standard-library regex package as part of MD-010.** This restriction applies explicitly to Claude, Codex and any other implementation agent. A future library book must separately authorize such work. Basic language/core support remains in scope.

**Rationale.** Contracts and CTE must have canonical semantics regardless of whether an optional library is present. Avoid multiple competing APIs and keep the standard library independently governed.

**Diagnostic guidance.** Do not require a regex package import to declare a regex type contract; do not advise a duplicate library compilation call when the core operation suffices. Distinguish unsupported language constructs from features of independent packages.

### B8-D72 — Dynamic compilation and linkage

**Status: Approved.**

**§ 7B.2(1).** Dynamic regex compilation is part of the core facility. The language permits runtime patterns as well as static precompiled patterns. A program that only needs statically compiled patterns does not inherently need to link the runtime regex compiler; the implementation may omit unused runtime compilation machinery.

**Rationale.** Maintain general-purpose dynamic use without imposing needless runtime code on embedded or contract-only programs.

**Diagnostic guidance.** Distinguish a dynamic compilation failure from static pattern validation. Verify that static-only programs need not include a runtime parser or compiler when the target and linkage allow it.

### B8-D73 — Fundamental public type inventory

**Status: Approved, with later refinements in D76, D82, D84–D86 and D88.**

**§ 7B.3(1).** The canonical public names now include:

| Type | Responsibility |
|---|---|
| `Regex` | Immutable compiled pattern |
| `RegexWorkspace` | Exclusive reusable matching scratch storage |
| `RegexMatch` | Half-open whole-match or individual capture interval |
| `RegexCaptures` | All capture slots, including group zero |
| `RegexFlags` | Initial flags |
| `RegexCompileOptions` | Compilation configuration |
| `RegexMatchOptions` | Matching configuration |
| `RegexLimits` | Shared resource limits |
| `RegexMatchMode` | Requested result information level |
| `RegexWorkspaceRequirements` | Validated capacity and alignment requirement |
| `RegexWorkspaceError` | Compatibility and borrowed workspace creation failures |
| `RegexLimitError` | Resource-limit outcomes |
| `RegexPatternError` | Invalid pattern detail; definition belongs to B11 |
| `RegexCompileError` | Dynamic pattern compilation failure |
| `RegexMatchError` | Search/matching failure |

The earlier tentative separate `RegexCapture` type is superseded by `RegexMatch` plus `Option` (D76). Use these canonical names rather than parallel synonyms.

**Rationale.** Explicit types and one canonical representation per concept avoid ambiguity and duplicate APIs.

**Diagnostic guidance.** Identify the specific type or information level expected; no separate capture-interval type is required.

### B8-D74 — Explicit construction

**Status: Approved.**

**§ 7B.4(1).** Dynamic construction uses ordinary fallible `init` semantics rather than a separate public Compile or New function. Illustrative approved call forms:

```sec
let pattern := try Regex("[A-Z]+")
let configured := try Regex("[A-Z]+", options)
let empty := try Regex("")
```

The constructor result is `Result[Regex, RegexCompileError]` (D86). There is no parameterless constructor for an uncompiled pattern. An empty pattern is valid and must be requested explicitly. The compiler may precompile a pattern as appropriate; static materialization outside contracts is an integration question for B10.

**Rationale.** A constructed regex must be a usable pattern, with no uninitialized public state. Ordinary construction conventions suffice.

**Diagnostic guidance.** Distinguish omission of a required pattern from a valid empty pattern, and malformed pattern from allocation/resource failure.

### B8-D75 — Fundamental matching operations

**Status: Approved.**

**§ 7B.5(1).** Results distinguish normal no-match from typed failure:

| Operation | Return type | Domain |
|---|---|---|
| `IsMatch` | `Result[bool, RegexMatchError]` | Search |
| `IsFullMatch` | `Result[bool, RegexMatchError]` | Entire domain |
| `Find` | `Result[Option[RegexMatch], RegexMatchError]` | Search |
| `Captures` | `Result[Option[RegexCaptures], RegexMatchError]` | Search |
| `CapturesFull` | `Result[Option[RegexCaptures], RegexMatchError]` | Entire domain |

**§ 7B.5(2).** Accept both `string` and `StringView`, with explicit workspace overloads. Search offsets, options, context and caller-supplied result storage are refined in subsequent decisions. Do not introduce redundant aliases or `FindFull`: for a successful full match the whole interval is already known. Boolean and interval-only operations do not require capture-buffer storage.

**Rationale.** Choose the required information level; a failed operation must not masquerade as an ordinary nonmatch.

**Diagnostic guidance.** Distinguish search and full-match semantics, and `Ok(None)` from `Err(...)`. A capture result is not required merely to establish existence.

### B8-D76 — A single interval type

**Status: Approved.**

**§ 7B.6(1).** `RegexMatch` represents a half-open rune interval both for the complete match and for individual participating capturing groups. Its read-only public properties are `Start: uint`, `End: uint`, `Len: uint`, and `IsEmpty: bool`. Length is the difference of the endpoints; an empty interval has equal endpoints. A group that did not participate is represented by `None` of `Option[RegexMatch]`; a participating empty group is `Some` of a zero-length interval.

**Rationale.** The two roles have the same position semantics. A second interval type adds no useful distinction.

**Diagnostic guidance.** Explain absence versus empty participation and use rune indexes, not byte offsets. The results contain no input identity; D64 continues to apply.

### B8-D77 — Capture result access

**Status: Approved.**

**§ 7B.7(1).** `RegexCaptures.Match` is the whole-match interval (`RegexMatch`). `RegexCaptures.Len` is the number of capture slots, including slot zero. Indexed lookup is:

```sec
fn Get(index: uint) Result[Option[RegexMatch], IndexError]
```

An invalid index is an `IndexError`; a valid nonparticipating capture is `Ok(None)`. Slot zero always participates when a capture result exists.

**§ 7B.7(2).** There is no duplicate named-group lookup on `RegexCaptures`. Name-to-index metadata belongs to the compiled pattern (D78); result storage remains positions only and does not retain a pattern.

**Rationale.** A caller must be able to distinguish an invalid group index from a valid but absent group; result ownership remains independent.

**Diagnostic guidance.** Explain that slot zero is included in `Len`. Suggest resolving a name against the compiled pattern before indexed lookup; do not conflate an unknown name with an unmatched group.

### B8-D78 — Compiled group metadata and flags

**Status: Approved.**

**§ 7B.8(1).** `Regex.GroupCount: uint` counts explicit capture groups, excluding whole-match slot zero.

```sec
fn GroupIndex(name: string) Option[uint]
fn GroupName(index: uint) Result[Option[StringView], IndexError]
```

`GroupIndex` returns the number of the named group, if any. `GroupName` distinguishes a valid unnamed group from an invalid index; the returned name view borrows the compiled regex. Exact slot-zero lookup handling is to be made explicit during API integration, consistent with the distinction between whole match and explicit groups.

**§ 7B.8(2).** `Regex.Flags` exposes the initial flags, not a purported union of all lexically scoped inline flags.

**Rationale.** Keep compile-time metadata with the immutable compiled representation, and keep result storage independent. Region-specific inline flag states cannot be summarized as a single active set.

**Diagnostic guidance.** Document the differing counts (`GroupCount` excludes zero, `Len` includes zero), and the name-view lifetime. Do not infer a local inline flag state from initial flags.

### B8-D79 — Initial flag type

**Status: Approved.**

```sec
type RegexFlags struct {
    // i: simple case-insensitive matching.
    CaseInsensitive: bool
    // m: multiline anchors.
    Multiline: bool
    // s: dot includes line breaks.
    DotAll: bool
    // x: extended syntax.
    Extended: bool
    // a: ASCII classification where specified.
    ASCII: bool
    // U: invert default greediness.
    Ungreedy: bool
}
```

**§ 7B.9(1).** All flags default to false. D34–D36 define the meanings and lexical behavior of inline flags. Options set the initial lexical state, not a separate mode system.

**Rationale.** A typed, named flag set is clear and avoids magic integer values or duplicate independently interpreted configuration.

**Diagnostic guidance.** Explain the actual scope of ASCII mode and the distinct multiline/dot flags; honor inline scope, including scoped disabling.

### B8-D80 — Shared resource limits

**Status: Approved; D81 and D96–D99 refine semantics.**

```sec
type RegexLimits struct {
    // Operation-attributable memory budget in bytes.
    MaxMemory: Option[uint64]
    // Execution-work budget.
    MaxWork: Option[uint64]
    // Elapsed monotonic time budget.
    Timeout: Option[duration]
}
```

**§ 7B.10(1).** Compilation and matching share this type rather than duplicate equivalent resource settings. See D54–D55 for the guarantees and D96–D99 for memory and timeout handling. Exact work accounting and default policies remain integration work.

**Rationale.** Distinct resource dimensions serve different needs; one common typed configuration avoids duplication.

**Diagnostic guidance.** Identify the exhausted resource instead of reporting a generic mismatch or invalid syntax.

### B8-D81 — Phase-specific option types and optional limits

**Status: Approved; D87 removes search offset from match options.**

```sec
type RegexCompileOptions struct {
    // Initial lexical flags.
    Flags: RegexFlags
    // Limits for compilation.
    Limits: RegexLimits
    // Limit on the compiled representation.
    MaxRepresentationSize: Option[uint64]
}

type RegexMatchOptions struct {
    // Limits for individual matching operations.
    Limits: RegexLimits
}
```

**§ 7B.11(1).** For an optional resource limit, `None` denotes the documented default policy, not necessarily unlimited capacity. `Some(0)` is an explicit zero budget, not an alias for the default. D99 defines nonpositive durations. Representation-size limits are specific to pattern compilation.

**Rationale.** Option expresses absence without overloading zero or inventing a sentinel. Compilation and matching configuration differ and should not produce a combined type with irrelevant settings.

**Diagnostic guidance.** Make default limits visible in documentation; identify a deliberately zero budget rather than silently reverting to defaults.

### B8-D82 — Workspace requirements and result modes

**Status: Approved; D94–D95 refine the requirements type.**

```sec
enum RegexMatchMode {
    // Existence only.
    Boolean
    // Whole-match interval.
    Match
    // Whole match and all capturing groups.
    Captures
}
```

`RegexWorkspaceRequirements` is the value type exposing read-only `Size: uint` and `Alignment: uint` (D94). The query on `Regex` is:

```sec
fn WorkspaceRequirements(mode: RegexMatchMode) RegexWorkspaceRequirements
```

**§ 7B.12(1).** The query is infallible and allocation-free. The requirements are independent of input length and exclude the separate caller-provided result buffer. They are sufficient for the selected information level.

**Rationale.** Callers can provision exact compatible workspace in advance; resource selection follows D50 and D63.

**Diagnostic guidance.** Report mismatches against requirements for the requested information mode. Do not confuse result-buffer capacity with scratch memory.

### B8-D83 — Owning and borrowed workspace construction

**Status: Approved.**

**§ 7B.13(1).** `RegexWorkspace(requirements)` constructs owning storage, returning `Result[RegexWorkspace, AllocationError]`. The borrowing constructor accepts an exclusive mutable borrow of caller-provided buffer storage and a requirements value; D84 defines its error. Use ordinary `init` and `free` conventions, not a separate New or Destroy API.

**§ 7B.13(2).** Read-only workspace properties are `Capacity: uint`, `Alignment: uint` and `OwnsMemory: bool`. Neither storage form silently grows. Matching requires exclusive access and does not retain input or pattern after the call.

**Rationale.** Both memory provisioning models share one reusable abstraction, with explicit allocation and established borrow rules.

**Diagnostic guidance.** Distinguish allocation failure from incompatible existing storage. Do not suggest hidden growth as recovery.

### B8-D84 — Workspace error type

**Status: Approved.**

```sec
type RegexWorkspaceError union error {
    // Supplied storage has insufficient capacity.
    InsufficientCapacity {
        Required: uint
        Available: uint
    }
    // Supplied storage does not satisfy alignment requirements.
    InvalidAlignment {
        Required: uint
    }
}
```

**§ 7B.14(1).** Borrowed workspace creation returns `Result[RegexWorkspace, RegexWorkspaceError]`. The same type is embedded in `RegexMatchError.Workspace` for compatibility failures on reuse. No separate constructor-versus-match workspace error type.

**Rationale.** Both operations check the same memory compatibility concept. Typed required/available information supports actionable recovery.

**Diagnostic guidance.** Report required versus available capacity and required alignment. A capacity or alignment failure is not a no-match or an allocation failure.

### B8-D85 — Common resource-limit errors

**Status: Approved; D98 extends the enum.**

```sec
enum RegexLimitError error {
    // The operation exceeds its memory budget.
    MemoryLimitExceeded
    // The operation exceeds its work budget.
    WorkLimitExceeded
    // The operation's time budget expires.
    Timeout
    // A requested time budget cannot be enforced.
    TimeoutUnavailable
}
```

**§ 7B.15(1).** Compilation and matching reuse this error type. Representation-limit exhaustion belongs specifically to compilation (D86).

**Rationale.** Equivalent resource failures have equivalent meaning across phases; separate types would duplicate variants.

**Diagnostic guidance.** Distinguish each limit and an unavailable time source; never convert these into no-match or an invalid-pattern error.

### B8-D86 — Dynamic compilation errors

**Status: Approved; context mapping must be reconciled with D58/D88.**

```sec
type RegexCompileError union error {
    // The decoded pattern is invalid.
    InvalidPattern(RegexPatternError)
    // Memory allocation failed.
    Allocation(AllocationError)
    // A configured resource budget could not be respected.
    Limit(RegexLimitError)
    // The representation exceeds its limit.
    RepresentationLimitExceeded
}
```

**§ 7B.16(1).** `RegexPatternError` identifies the category and decoded-pattern rune range. Its exact declaration and diagnostic taxonomy are reserved for B11; no exhaustive variants are invented here. A valid but excessively costly pattern is not necessarily invalid.

**§ 7B.16(2).** D58 separately requires cancellation integration for compilation as well as matching. The declaration above records the variants explicitly approved in D86; the canonical integration consequence is to reuse `ContextError`, not create a regex-specific cancellation mechanism. The analogous `Context(ContextError)` variant and context-aware constructor are the proposed exact completion to verify during B11 integration; do not treat their exact declaration as separately approved merely by this checkpoint.

**Rationale.** Compile-time pattern errors, resource limits and allocation have different causes; the same typed boundary supports runtime and diagnostic integration.

**Diagnostic guidance.** Identify the pattern region and failure category where available, including the distinction between syntactically valid patterns and resource exhaustion.

### B8-D87 — Search start separate from options

**Status: Approved.**

**§ 7B.17(1).** Search operations `IsMatch`, `Find` and `Captures` may accept an explicit start index as a separate parameter. Do not duplicate it inside `RegexMatchOptions`. Full-domain operations have no search offset. The index is rune-based and does not change the anchor/boundary domain (D38).

**Rationale.** A location is a semantic argument of searching rather than a generic resource option, and a start offset is not meaningful for full matching.

**Diagnostic guidance.** Distinguish out-of-domain search positions from no match. Explain that a view creates its own domain whereas a search offset does not.

### B8-D88 — Match error type and cancellation

**Status: Approved; D91 extends the union.**

```sec
type RegexMatchError union error {
    // A required allocation failed.
    Allocation(AllocationError)
    // Scratch storage is incompatible.
    Workspace(RegexWorkspaceError)
    // An operation resource budget failed.
    Limit(RegexLimitError)
    // A search index is invalid.
    Index(IndexError)
    // Explicit context cancellation or context deadline.
    Context(ContextError)
    // Caller-provided capture storage is too small.
    InsufficientCaptureCapacity {
        Required: uint
        Available: uint
    }
}
```

**§ 7B.18(1).** Context-aware matching overloads accept an explicit `ref Context`. Ordinary operations do not require a task, thread or implicit lexical context. Reuse existing Sec context/cancellation semantics; `ContextError.Cancelled` and `ContextError.DeadlineExceeded` remain distinct from the operation's own timeout. Terminal task cancellation is governed separately by Sec's existing rules and is not converted into an ordinary regex failure.

**Rationale.** Preserve canonical cancellation behavior without adding an independent cancellation mechanism or obligatory context overhead.

**Diagnostic guidance.** Distinguish context deadline, requested context cancellation, operation timeout, workspace error, allocation error, invalid index and genuine nonmatch. Never diagnose a canceled validation as a proven mismatch.

### B8-D89 — One capture result type, two storage forms

**Status: Approved.**

**§ 7B.19(1).** `RegexCaptures` supports an owning form and a borrowed form backed by a caller-provided result buffer. Required capacity in slots is `Regex.GroupCount + 1` (including whole-match slot zero). Borrowed results never implicitly grow. Keep result-storage capacity separate from matching workspace.

**§ 7B.19(2).** Ordinary borrowing and lifetime rules govern a borrowed result, independently of the input, pattern and workspace. The exclusive borrow that protects a published borrowed result cannot be violated by reuse of the backing storage; the workspace itself can be reused after the operation.

**Rationale.** One public result abstraction avoids API duplication while allowing full captures without allocating.

**Diagnostic guidance.** Report insufficient capture capacity separately from scratch capacity; distinguish the result-buffer lifetime from input and workspace lifetime.

### B8-D90 — Transactional result publication

**Status: Approved.**

**§ 7B.20(1).** An operation using caller-provided result storage writes the required slots only on successful match publication. No match or failure (including cancellation before publication) leaves the result buffer unchanged. Excess capacity beyond the required slots remains unchanged.

**§ 7B.20(2).** The workspace may hold temporary candidate captures. Only after a successful operation is ready to publish are the final positions committed to the result storage. This is a semantic transactional requirement, not a requirement for specific internal code or machine-level atomic writes.

**Rationale.** A failed operation must not destroy previous caller data or leave a partially useful capture result behind.

**Diagnostic guidance.** Do not claim a match result was published when the operation failed. Verify success, no match, budget failure, cancellation and repeated reuse of prepopulated result buffers.

### B8-D91 — Typed caller-provided capture storage

**Status: Approved.**

**§ 7B.21(1).** Result storage is a typed sequence of `Option[RegexMatch]` slots (including index zero), not an opaque byte buffer. The operation takes exclusive mutable access to the caller's typed storage. Use the existing Sec slice/borrow spelling when writing the final signatures; illustrative call:

```sec
let captures := try pattern.Captures(text, ref mut workspace, ref mut buffer)
```

**§ 7B.21(2).** Insufficient capture capacity uses `RegexMatchError.InsufficientCaptureCapacity` with `Required: uint` and `Available: uint` measured in capture slots (D88's final union). No separate capture-capacity error type is needed.

**Rationale.** Typed storage expresses actual result values, avoids untyped layout/alignment handling for public captures, and separates result data from opaque scratch storage.

**Diagnostic guidance.** Explain required slot count including group zero rather than reporting a number of raw bytes. Apply normal type and borrow diagnostics to the supplied buffer.

### B8-D92 — Validate output capacity before matching

**Status: Approved.**

**§ 7B.22(1).** Caller-provided capture capacity is validated before matching begins, even if the input would ultimately produce no match. A pattern with three explicit groups requires four slots; providing three gives `InsufficientCaptureCapacity` independently of the input's content. The buffer remains unchanged under D90.

**Rationale.** Predictable requirements, early detection of programming errors independent of test data, avoidance of needless matching work, and consistency with workspace validation.

**Diagnostic guidance.** Report the required and available slot counts, not a no-match result. Test inadequate capacity on both matching and nonmatching inputs.

### B8-D93 — Explicit independent copy of captures

**Status: Approved.**

```sec
fn Copy() Result[RegexCaptures, AllocationError]
```

**§ 7B.23(1).** `RegexCaptures.Copy()` creates an independent owning copy regardless of whether the original owns or borrows its buffer. Only capture positions and participation state are copied, not input text or the compiled pattern. No duplicate `Clone()` or `ToOwned()` is required. Ordinary destruction and lifetime rules apply.

**Rationale.** A caller may retain results beyond the lifetime or reuse of a supplied buffer while preserving explicit allocation and ownership.

**Diagnostic guidance.** Explain that the copy can fail due to allocation and that it does not preserve old input text. A borrowed result must still obey its own lifetime until released.

### B8-D94 — Validated workspace requirements

**Status: Approved; refines D82–D83.**

**§ 7B.24(1).** `RegexWorkspaceRequirements` is immutable with readable `Size` and `Alignment`. Callers cannot manufacture invalid requirement values; the query on a compiled pattern produces valid values (and D95 combines valid values). Final declarations must enforce this invariant, including any default construction or conversion paths allowed by Sec.

**§ 7B.24(2).** Consequently the owning constructor need not report malformed or invalid requirements and retains `Result[RegexWorkspace, AllocationError]`. Borrowed buffer incompatibility remains fallible.

**Rationale.** The type system prevents invalid alignment or capacity requirements rather than adding unnecessary constructor error variants.

**Diagnostic guidance.** Explain why arbitrary construction or modification of requirements is not allowed. Suggest obtaining requirements from the compiled regex; do not advise unsafe construction.

### B8-D95 — Combining requirements

**Status: Approved.**

```sec
fn Combine(other: RegexWorkspaceRequirements) RegexWorkspaceRequirements
```

**§ 7B.25(1).** The operation combines two valid requirements using the greater `Size` and greater `Alignment` respectively. It is infallible, allocation-free, associative and commutative, and leaves operands unchanged. The resulting workspace is suitable for either individual requirement. The canonical alignment invariant and target alignment model must support this property; no arbitrary alignment values are admitted.

**Rationale.** A caller can provision one workspace for sequential use with many patterns and modes without circumventing the validated type.

**Diagnostic guidance.** Recommend combining requirements before allocating shared sequential workspace. Separate workspace instances are still required for simultaneous operations.

### B8-D96 — Memory budgets include required preallocated storage

**Status: Approved.**

**§ 7B.26(1).** `RegexLimits.MaxMemory` constrains the operation's total attributable memory requirement, not only new dynamic allocation. Required scratch storage and result storage count even when supplied in advance. Unused excess buffer capacity does not count. Existing input and an existing compiled regex are excluded from a matching operation's memory budget. Compilation has its own attributable memory costs.

**Rationale.** Allocation-free and bounded-memory guarantees are independent. Preallocation must not circumvent the configured memory budget.

**Diagnostic guidance.** Explain a memory-limit failure even on the allocation-free path. Do not report the entire size of an oversized supplied buffer as operation memory merely because that storage is available.

### B8-D97 — Elapsed monotonic timeout

**Status: Approved.**

**§ 7B.27(1).** An operation's timeout measures elapsed monotonic time rather than processor execution time or civil/calendar time. The budget covers the entire operation, including setup and result materialization/publication. Scheduling and waiting count. Civil clock adjustments must not affect it.

**§ 7B.27(2).** Timeout is not a real-time scheduling guarantee. Checking and cancellation must preserve the matching complexity and transactional publication guarantees. CTE uses deterministic work/memory accounting as defined in D59, not a host-dependent timeout as a semantic result.

**Rationale.** A portable and coherent elapsed-time policy is independent of locale, wall-clock adjustments, scheduler load and the chosen matching algorithm.

**Diagnostic guidance.** Distinguish operation timeout from context deadline, and runtime timeout from a compiler's external resource-abort mechanism.

### B8-D98 — Timeout availability is a target/platform capability

**Status: Approved with the user's clarification.**

**§ 7B.28(1).** If a requested elapsed-time budget cannot be enforced because a usable monotonic time source is unavailable, the operation returns `RegexLimitError.TimeoutUnavailable` through its normal phase-specific error type before compilation/matching begins. Do not ignore the timeout or substitute civil wall-clock time. An operation not requiring a time budget remains usable with work and memory limits.

**§ 7B.28(2).** Availability depends on the platform's actual ability to provide monotonically advancing elapsed time to Sec, not on whether the platform runs an operating system. Ordinary bare-metal targets may well have usable timers; missing hardware or inaccessible/unconfigured timing facilities are the exception. A nonpositive duration (D99) can be recognized as already expired without measuring elapsed time.

**Rationale.** A missing capability must be exposed, not silently weaken a guarantee. A bare-metal classification by itself is insufficient to identify the capability.

**Diagnostic guidance.** Explain the actual missing or unavailable monotonic time source; do not diagnose all bare-metal targets as incapable of timeout. Distinguish capability failure from expiry of an enforceable timeout.

### B8-D99 — Nonpositive elapsed-time budgets

**Status: Approved.**

**§ 7B.29(1).** `duration` permits negative values, as the user clarified. For `RegexLimits.Timeout`, `None` uses the documented default policy, a positive explicit duration is the elapsed-time budget, and a zero or negative explicit duration is immediately expired. The operation returns `RegexLimitError.Timeout` without attempting pattern compilation or matching. No separate invalid-negative-duration error is introduced.

| Value | Meaning |
|---|---|
| `None` | Documented default policy |
| `Some(100<ms>)` | Positive 100 ms budget |
| `Some(0<ms>)` | Immediate timeout |
| A negative duration | Immediate timeout |

**Rationale.** Remaining time can legitimately be negative when computed relative to an already passed deadline. Immediate expiry is consistent with that meaning and avoids needless error variants or conversions.

**Diagnostic guidance.** Explain that the budget is already expired rather than describing negative duration as an invalid Sec value. Do not fall back to defaults for explicit zero.

---

## § 7C. B9 — Repeated searches, search domains and aggregate-operation boundaries

D100–D110 are approved. This block establishes core search semantics and general principles for operations that may later be built on the core facility. It does not specify complete standard-library APIs or authorize their implementation. D71 remains binding.

### B9-D100 — Progression of nonoverlapping repeated searches

**Status: Approved.**

**§ 7C.1(1).** A repeated nonoverlapping search starts its next individual search at the previous nonempty match's `End`. If that end equals the input's rune length, a final search at that position remains possible.

**§ 7C.1(2).** After an empty match strictly before the end of the input, the next search starts one rune after the empty match's position. After an empty match at the input's end, the sequence terminates. The final empty match is valid and must not be suppressed merely because the previous nonempty match ended there. A normal no-match terminates the search sequence; an error is not normal termination.

**§ 7C.1(3).** All calls retain the original input/view as the matching domain. The explicit search offset does not redefine anchor or boundary positions (D38, D87).

| Pattern | Input | Ordered nonoverlapping results |
|---|---|---|
| `a*` | `aaa` | `[0, 3)`, `[3, 3)` |
| Empty pattern | `ab` | `[0, 0)`, `[1, 1)`, `[2, 2)` |
| Empty pattern | Empty string | `[0, 0)` |

**Rationale.** Progress prevents infinite loops while preserving legitimate zero-width matches, including at the end of a domain. Maintaining the original domain preserves the meaning of assertions.

**Diagnostic guidance.** Explain nonprogress when an application repeatedly uses the same start after an empty result; advance in runes, not bytes, and guard against advancing past the end. Do not silently drop valid empty results. A search at the end of the domain is valid.

### B9-D101 — Budget scope for repeated and aggregate searches

**Status: Approved.**

**§ 7C.2(1).** Separate calls to a fundamental operation such as `Find()` each have their own operation budget. A single future aggregate operation such as `FindAll()` must use a shared operation-level budget spanning its internal searches. The work or elapsed-time budget shall not reset for each internal search. The memory budget continues to measure attributable memory in accordance with D96 rather than summing freed memory cumulatively across separate stages.

**Rationale.** Resetting a budget on every internal search could make a nominal bound meaningless for an aggregate operation with many matches.

**Diagnostic guidance.** Distinguish an exhausted shared budget from a normally completed search sequence. A programmer explicitly calling `Find()` repeatedly and wishing to bound their entire loop must manage that aggregate policy; an API must not misrepresent per-call limits as a whole-loop limit.

### B9-D102 — Complexity of aggregate operations

**Status: Approved.**

**§ 7C.3(1).** D52's time bound is for one individual search. Repeated individual searches are not automatically linear in their combined input length. A future aggregate operation must document its own complexity guarantee and obey the resource-budget scope in D101.

**Example.** A pattern `a.*z|a` applied repeatedly to a long string containing only `a` may cause an implementation to examine the remaining suffix before the first alternative can be rejected in each individual search. A succession of such searches can have quadratic total time, although an appropriate engine or optimization may avoid that cost. This is not an assertion that all engines must exhibit quadratic time.

**Rationale.** A bound on each search is not a proof of a bound on a sequence of searches. Do not promise performance guarantees that have not been established.

**Diagnostic guidance.** Clearly distinguish single-operation bounds, aggregate cost and output-materialization cost. Tests and algorithmic justification for future aggregate operations must match the guarantees actually made.

### B9-D103 — Failure and publication for aggregate results

**Status: Approved.**

**§ 7C.4(1).** A materialized aggregate result must not present an incomplete collection as a successfully completed operation if the operation fails or is interrupted. For a successively delivered result stream, already delivered results remain valid; the subsequent failure is reported explicitly.

**§ 7C.4(2).** A resource error or cancellation must not be reported as ordinary end of the result sequence. Individual result publication remains transactional under D90. Exact aggregate result types, iterator interfaces, and buffer/rollback semantics are outside this book's detailed API scope.

**Rationale.** Callers must know whether a complete operation succeeded or a sequence was cut short. The streaming distinction avoids invalidating results that were already validly delivered.

**Diagnostic guidance.** Distinguish ordinary exhaustion from typed failure. Verify that partially materialized unsuccessful results are not mislabeled as complete, and that previously yielded valid results remain usable after a later error.

### B9-D104 — Search start at the LF half of CRLF

**Status: Approved.**

**§ 7C.5(1).** Within the original domain, CRLF is one logical line break. The atom `\R` matches the entire CRLF when starting at CR, and shall not match LF separately when the immediately preceding rune in that domain is CR. This remains true when the explicit search start is at LF. If later logical line breaks occur, a search may of course continue to them.

**§ 7C.5(2).** The scalar atom `\n` can still match the LF independently; it represents a rune, not a logical line break. A new `StringView` starting at an LF has its own domain under D38, so a preceding CR outside the view does not prevent that LF from matching `\R`.

| Domain | Starting position | Pattern | Result |
|---|---:|---|---|
| `A\r\nB` | 1 | `\R` | `[1, 3)` |
| `A\r\nB` | 2 | `\R` | No match in this example |
| `A\r\nB` | 2 | `\n` | `[2, 3)` |
| View containing `\nB` | 0 | `\R` | `[0, 1)` in the view |

**Rationale.** Logical line-break recognition is symmetric with line anchors: neither permits a boundary inside a CRLF pair. A view is an independent domain, whereas an offset is not.

**Diagnostic guidance.** Explain the difference between a rune and a logical line break and between an offset and a new view. An engine must not classify LF as isolated merely because a search started there.

### B9-D105 — No explicit upper search bound in Sec 0.1

**Status: Approved, alternative A; explicitly reconsiderable in a later revision if dogfooding shows a need.**

**§ 7C.6(1).** Sec 0.1 core provides a search start index but does not provide a separate end index that limits search within an unchanged original domain. A `StringView` may be used when the programmer intends to establish a separate, bounded matching domain.

| Alternative | Disposition |
|---|---|
| A: No explicit search end | Approved for Sec 0.1 |
| B: End constrains search but does not change match domain | Deferred, genuine additional semantic feature; reconsider if needed |
| C: End redefines the matching domain | Redundant with `StringView`; not introduced |

**Rationale.** A domain-preserving upper bound would introduce real additional semantics, including which eligible matches can consume past the bound and how assertions see the unchanged domain. These complexities are not justified yet; a domain-changing bound would duplicate views.

**Diagnostic guidance.** Suggest a separate view only when the programmer intends to change the domain. Do not claim that filtering a normal search result by its end is semantically equivalent to an engine searching within a domain-preserving upper bound. No such core API is approved.

### B9-D106 — Requested result count versus resource limit

**Status: Approved.**

**§ 7C.7(1).** A programmer-requested result selection limit (for example, return at most the first 100 matches) is different from a resource ceiling on an operation requesting all matches. Reaching the semantic selection limit can be successful. Exceeding a resource ceiling is a typed failure rather than a silently truncated, purportedly complete result.

**§ 7C.7(2).** For an all-results operation with a resource ceiling of 100 matches, 100 actual matches can be successful if the operation establishes completion. If a 101st match exists, completion under that ceiling is impossible. A future API must keep this distinction explicit; exact configuration fields and error surface belong to the separate stdlib book.

**Rationale.** An intentionally limited result and an incomplete result caused by resource exhaustion have different meanings.

**Diagnostic guidance.** Explain whether the intended selection completed or whether the resource limit prevented completion. Never silently truncate an all-results operation at its resource bound.

### B9-D107 — Trailing empty line in multiline mode

**Status: Approved as a consequence of D32 and D104.**

**§ 7C.8(1).** A final logical line break creates a trailing empty line in the original domain. In multiline mode `^` matches the position after the final logical line break and `$` matches the domain's end. No special exclusion of this trailing empty line is introduced.

| Decoded input | Expression (multiline) | Qualifying positions |
|---|---|---|
| `ABC\r\n` | `^` | 0, 5 |
| `ABC\r\n` | `$` | 3, 5 |
| `ABC\r\n` | `^$` | 5 |

CRLF's internal position 4 is neither a line start nor a line end. The same ordinary endpoint rules apply to an empty input domain.

**Rationale.** This follows the existing definition of logical line breaks and anchors; inventing an exception for the last empty line would break symmetry.

**Diagnostic guidance.** Explain why a trailing empty line can match a zero-width line expression and why there is no anchor between CR and LF. Include the end-of-input position in conformance tests.

### B9-D108 — Extended-mode comment termination

**Status: Approved.**

**§ 7C.9(1).** In extended mode, an unescaped `#` comment outside a character class terminates at the first logical line break as defined by D32, or at end of pattern. The terminating logical line break is consumed as part of the ignored comment, including both runes of CRLF and non-ASCII line separators.

**§ 7C.9(2).** Outside comments, D17 still governs ignored ASCII whitespace. Comment handling does not turn every non-ASCII line separator into globally ignored whitespace.

**Example.** In an extended-mode decoded pattern containing `a# comment`, then U+2028 LINE SEPARATOR, then `b`, the comment and its terminator are ignored, leaving adjacent atoms `a` and `b`.

**Rationale.** Use one definition of logical line break across the dialect while preserving the explicit distinction between whitespace and comments in extended mode.

**Diagnostic guidance.** Distinguish the lexically ignored comment region from literal non-ASCII characters outside comments and from class contents. Test all approved logical line-break forms and a comment ending at the pattern's end.

### B9-D109 — Immutable original domain for transformations

**Status: Approved.**

**§ 7C.10(1).** A future ordinary aggregate split or replacement operation must determine its matches against the original input, not a progressively modified match domain. Text inserted during replacement is not searched again within that same operation. Search priority, zero-width progression and anchor semantics remain those of the original domain.

**Example.** Replacing pattern `a` with literal text `aa` in original input `a` produces `aa`, not another recursive replacement of the inserted text.

**Rationale.** Searching new output would change later match positions and semantics and could produce recursive replacement loops. The original domain yields predictable selections and positions.

**Diagnostic guidance.** Explain that repeat-until-stable or recursive transformations are separate explicit operations, not ordinary replacement. Detailed replacement syntax, split edge cases, result types and library APIs are deferred to the separately governed standard-library design.

### B9-D110 — Overlapping matches using existing search operations

**Status: Approved; the user explicitly requested documenting the programmer's technique.**

**§ 7C.11(1).** No special overlapping search mode is added to core in Sec 0.1. The programmer can search repeatedly with explicit start positions. To allow overlaps between successive matches, use the previous match's `Start + 1` rather than its `End` for the next search. The increment is one Unicode scalar (rune), not one encoded byte.

**§ 7C.11(2).** Guard the end of the domain before adding one: if the previous match starts at the input's rune length, stop. A search that finds no match terminates normally; a typed failure must be handled or propagated. All searches use the original input domain. Each search still returns the normal prioritized match under D5 and D47; this technique discovers matches at different starts and does not enumerate alternative matches at an identical start.

**Worked example.** Pattern `ana` on input `banana` (rune length 6):

| Search start | Returned interval | Next search start |
|---:|---|---:|
| 0 | `[1, 4)` | 2 (1 + 1) |
| 2 | `[3, 6)` | 4 (3 + 1) |
| 4 | No match | Stop |

Using D100's nonoverlapping progression would instead search from offset 4 after the first match, missing the overlapping match at offset 3.

**Programmer guidance (pseudocode; not a new Sec declaration or a validated overload signature):**

```text
start = 0
length = input's rune length

repeat:
    result = Find(input, start) on the same compiled Regex
    if result is an error:
        handle or propagate the error; stop this sequence
    if result is None:
        stop
    hit = the returned RegexMatch
    process hit
    if hit.Start == length:
        stop
    start = hit.Start + 1
```

This applies to empty matches too. Checking before the addition avoids both stepping beyond the end of the domain and unnecessary overflow risk. Do not mutate or replace the input between calls. If the application desires an aggregate budget, apply D101's distinction between separate calls and an explicitly budgeted aggregate operation.

**Rationale.** No new low-level mode is needed for this functionality. The explicit start argument is expressive enough, while preserving the canonical priority and rune-domain semantics. A future convenience function may be considered in stdlib.

**Diagnostic guidance.** Document the difference between `End` (nonoverlapping advancement after nonempty matches) and `Start + 1` (overlapping advancement). Explain why the end check is necessary and why this does not enumerate every possible alternative at the same start.

---

## § 7D. B10 — Type contracts and compile-time evaluation

### B10-D111 — Allocation-free runtime contract validation

**Status: Approved.**

**§ 7D.1(1).** A regex type contract uses the statically established compiled pattern and Boolean match mode. The compiler shall provision the necessary temporary workspace without hidden heap allocation. The requirements are known from the pattern and independent of input length (D53, D67, D82). If the target cannot support the required validation, diagnose that limitation rather than silently allocate, omit validation or weaken semantics.

**Rationale and diagnostics.** A type invariant must not introduce an invisible allocation failure at an otherwise nonallocating boundary. Explicit ordinary regex operations retain their approved allocating and nonallocating variants.

### B10-D112 — No independent runtime regex-contract budget

**Status: Approved.**

**§ 7D.2(1).** Runtime contract validation has no separate configurable regex work or timeout budget. Whether a value satisfies its type contract must not depend on load or elapsed time. Apply the existing contract order and failure mapping: a genuine whole-value nonmatch is a regex contract violation. Do not invent regex-specific resource variants of `ContractError`. CTE remains subject to D59 and the canonical evaluator policy.

**Rationale and diagnostics.** The programmer can bound input with an earlier length contract where appropriate, for example a fixed-length code followed by a regex. Explain costs and target restrictions rather than reporting a resource failure as a mismatch.

### B10-D113 — Provable unsatisfiability, not mandatory complete proof

**Status: Approved.**

**§ 7D.3(1).** Reject a contract conjunction established to be unsatisfiable, such as a whole value required to satisfy both `[0-9]+` and `[A-Z]+`. Complete proof of every possible conjunction of regex and other contracts is not mandatory. Failure or exhaustion of optional proof analysis is not proof of impossibility; retain the normal checks if satisfiability is unknown.

**Rationale and diagnostics.** Diagnose the conflicting conditions upon a sound proof, with related declaration locations where useful. Do not reject an unproved but potentially valid type.

### B10-D114 — Defaults are validated, not generated from regex

**Status: Approved.**

**§ 7D.4(1).** Apply the canonical default rules. An inherited or primitive default is usable only when it satisfies every applicable contract. If no valid default is available, the type has no default as prescribed by those rules. Do not synthesize a default by finding an arbitrary witness of a regex.

**§ 7D.4(2).** An explicit default must be the declared default and must satisfy the regex as well as every other contract. An explicitly declared invalid default is a declaration error, not a reason to search for another default or silently suppress it. For `[A-Z]+`, an explicit value `"ABC"` satisfies the regex while `""` does not.

**Rationale and diagnostics.** A valid regex may permit many values; the compiler cannot infer the programmer's intended default. Point at the invalid explicit default and the violated contract.

### B10-D115 — Ordinary regex construction during CTE

**Status: Approved.**

**§ 7D.5(1).** The ordinary `Regex(...)` construction operation may be evaluated through semantic CTE. An invalid pattern from an ordinary construction remains a typed `RegexCompileError.InvalidPattern` and may be handled by the evaluated Sec program. An unhandleable failure of required CTE, or an invalid direct regex contract declaration, is a compile-time diagnostic. Compiler evaluator exhaustion is not a fabricated target operation failure.

**Rationale and diagnostics.** CTE executes the same Sec semantics, including error handling. Distinguish invalid contract declarations, intentionally handled construction errors and evaluator failure.

### B10-D116 — CTE and timeout

**Status: Approved.**

**§ 7D.6(1).** With `Timeout = None`, CTE uses deterministic evaluator policy, not ambient elapsed time. An explicit nonpositive duration produces the immediate typed timeout of D99. A positive duration requiring an elapsed monotonic time measurement is not a permitted CTE operation. Do not simulate `TimeoutUnavailable` merely because an evaluator has no ambient runtime clock. Optional evaluation must not change the observable result of runtime execution.

**Rationale and diagnostics.** Required CTE cannot depend on the speed or load of the compilation host; identify the time-dependent operation and explain the CTE restriction.

### B10-D117 — Explicit resource limits versus evaluator limits

**Status: Approved.**

**§ 7D.7(1).** Explicit regex memory/work limits remain operation-level, typed limits when evaluating ordinary Sec regex operations at compile time. Independent compiler evaluator resource exhaustion is an external evaluation failure, not a catchable `RegexLimitError`. Never manufacture an operation error to allow a CTE program to catch compiler exhaustion.

**Rationale and diagnostics.** Keep the program's requested budget and the compiler's protective budget separate and explain which failed.

### B10-D118 — Static compiled patterns through normal static initialization

**Status: Approved.**

**§ 7D.8(1).** Ordinary immutable static initialization of `Regex` uses semantic CTE followed by materialization of a compatible read-only target representation. No separate `StaticRegex` type, special regex literal or new static syntax is introduced. There is no hidden runtime compilation or allocation to initialize a static pattern.

**Rationale and diagnostics.** Reuse the canonical distinction between evaluation and materialization; report target representation/materialization limitations at the appropriate boundary. Static-only regex use does not require the dynamic pattern compiler (D72).

### B10-D119 — Static materialization of match results and storage

**Status: Approved.**

**§ 7D.9(1).** `RegexMatch` is an ordinary interval value, subject to normal static materialization rules. Sec 0.1 does not introduce special static materialization support for the owning/borrowing resource types `RegexCaptures` or `RegexWorkspace`. A separately provided static buffer may be used for a runtime workspace when permitted by the ordinary storage/borrowing rules.

**Rationale and diagnostics.** CTE evaluability does not imply static materializability. Do not conflate an interval value with a live resource owner or borrowed storage.

### B10-D120 — Optional precompilation of runtime construction

**Status: Approved.**

**§ 7D.10(1).** A compiler may precompile a known pattern in an ordinary runtime expression such as `let pattern := try Regex("[A-Z]+")` if all observable semantics are maintained, including ownership, explicit budgets and ordinary error handling. A known invalid pattern in such an expression is not automatically a required-CTE declaration error.

**Rationale and diagnostics.** Optional optimization must not silently change a runtime operation into mandatory CTE. D125 establishes optional diagnostic policy for a known-invalid runtime pattern.

**B10 integration consequences (not new decisions).** Under the canonical contracts rules, direct regex patterns are ordinary required-CTE string expressions. Conjunction is evaluated in source order after intrinsic target validity; the first failed regex contract maps to the existing `ContractError.Violation` with `Kind: ContractKind.Regex` and the declaration index. Preserve the existing checked conversion wrapper `ConversionError.Contract`, assignment and unchecked/panic boundaries. Known invalid values are subject to the existing compile-time rules. Do not redefine the general contract or evaluation error types here.

---

## § 7E. B11 — Pattern errors, diagnostics, Unicode and grammar refinements

### B11-D121 — Structured pattern error and decoded rune range

**Status: Approved.**

```sec
type RegexPatternError struct {
    // The classified pattern failure.
    Kind: RegexPatternErrorKind
    // Inclusive starting rune index in the decoded pattern.
    Start: uint
    // Exclusive ending rune index in the decoded pattern.
    End: uint
}
```

**§ 7E.1(1).** The primary span is half-open and uses decoded pattern rune positions. A zero-width span at the end can identify missing syntax. No allocated message, original pattern copy or presentation-dependent string is required in the value.

**Rationale and diagnostics.** The typed failure can be returned without allocating diagnostic text; compiler/IDE and application presentation can use the category and position.

### B11-D122 — Pattern-error kind is an error enum

**Status: Approved; D134 adds one member.**

```sec
enum RegexPatternErrorKind error {
    // Unexpected syntax at this position.
    UnexpectedToken
    // Required syntax is missing at the end.
    UnexpectedEnd
    // A group is not closed.
    UnclosedGroup
    // A character class is not closed.
    UnclosedCharacterClass
    // Invalid group introducer or group form.
    InvalidGroup
    // Capture name violates the capture identifier rules.
    InvalidCaptureName
    // This exact capture name is already declared.
    DuplicateCaptureName
    // A distinct capture name is confusable in this namespace (D134).
    ConfusableCaptureName
    // Invalid or malformed escape.
    InvalidEscape
    // The numeric value is not a Unicode scalar.
    InvalidUnicodeScalar
    // Unknown, ambiguous or invalid Unicode property specification.
    InvalidUnicodeProperty
    // Invalid character class expression.
    InvalidCharacterClass
    // Invalid range.
    InvalidRange
    // Invalid repetition syntax or bounds.
    InvalidQuantifier
    // Invalid flag directive.
    InvalidFlags
    // Recognized construct is not supported by this dialect.
    UnsupportedConstruct
}
```

**§ 7E.2(1).** Use an error enum, not a union with duplicated payloads. The enclosing `RegexPatternError` carries a uniform span; the outer `RegexCompileError.InvalidPattern` carries the struct. Compiler diagnostics may have more specific messages than this compact runtime classification.

**Rationale and diagnostics.** Typed categories stay stable while precise syntax explanations and localization can evolve independently. No stable compiler diagnostic identifiers are assigned here.

### B11-D123 — One primary runtime pattern error

**Status: Approved.**

**§ 7E.3(1).** Runtime compilation reports the first identified error deterministically for the same pattern and dialect. Compiler and LSP may recover to report further independent errors. No allocating runtime list of pattern failures is required.

**Rationale and diagnostics.** Runtime parsing must remain economical; editor recovery should avoid cascades and need not change runtime semantics.

### B11-D124 — Decoded-to-source mapping

**Status: Approved.**

**§ 7E.4(1).** Map the engine's decoded rune span to the original Sec source range wherever provenance permits. For example, in the Sec source `type Code string regex "\\q"`, the decoded regex escape `\q` is invalid, and the source diagnostic covers the escape's original spelling `\\q`. When CTE produces a string without precise source provenance, mark the relevant expression and identify the decoded rune range; do not fabricate an exact source position.

**Rationale and diagnostics.** Sec source escaping and regex escaping are separate layers. Report the responsible layer accurately.

### B11-D125 — Mandatory errors versus optional known-invalid runtime diagnostics

**Status: Approved.**

**§ 7E.5(1).** An invalid direct regex contract declaration, or an invalid pattern that prevents required CTE from succeeding, is an error. For a known-invalid ordinary runtime construction that is otherwise legal Sec, an optional configurable Information diagnostic is appropriate; do not make the construction a compile-time error merely because the pattern is known.

**Rationale and diagnostics.** Code may deliberately exercise and handle runtime compilation errors. Preserve D115/D120 and the programmer's error-handling boundary.

### B11-D126 — Related diagnostic positions

**Status: Approved.**

**§ 7E.6(1).** The compiler/LSP may attach related positions to the primary error, such as the first declaration of a duplicate capture name, an earlier conflicting flag or a corresponding delimiter. Runtime `RegexPatternError` retains only its primary span.

**Rationale and diagnostics.** Show the cause and conflict without enlarging the runtime error payload.

### B11-D127 — Safe diagnostic fixes

**Status: Approved.**

**§ 7E.7(1).** Offer automatic fixes only where the correction is unambiguous. For ambiguous intent or unsupported constructs, explain the problem and possible alternatives; do not automatically rewrite to a potentially different regex.

**Rationale and diagnostics.** A syntactically valid rewrite may change which values satisfy a type contract.

### B11-D128 — Semantically scoped LSP support

**Status: Approved.**

**§ 7E.8(1).** Apply regex parsing and diagnostics to semantically identified regex contexts, not arbitrary string literals. Employ the same dialect/parser semantics with bounded responsive analysis. Incomplete editing states are not necessarily finalized invalid patterns; do not run expansive CTE on every keystroke.

**Rationale and diagnostics.** IDE support should be helpful without speculative interpretation of unrelated strings or undue latency.

### B11-D129 — Pinned Unicode baseline

**Status: Approved.**

**§ 7E.9(1).** Sec regex uses Unicode **18.0.0** as its baseline. Reuse and, where needed, extend the canonical Sec Unicode data generation and core tables instead of independently duplicating them. Host Go Unicode tables, host locale and target libraries must not select regex semantics. Capture-name confusability data and property matching must be pinned consistently with the regex dialect.

**Rationale and diagnostics.** Upgrade of Unicode semantics can change type acceptance and must be intentional. The canonical generator and source provenance are documented in `cmd/unicodegen/README.md`; a generated-table/version mismatch is an integration defect, not permission to change semantics.

### B11-D130 — Qualified property names and aliases

**Status: Approved.**

**§ 7E.10(1).** Support qualified property forms including `\p{Script=Greek}`, `\p{sc=Grek}`, `\p{Script_Extensions=Greek}` and `\p{General_Category=Lu}` alongside approved unambiguous bare names such as `\p{Greek}`. Require qualification if a bare alias is ambiguous. Use official aliases for supported property families; do not accept arbitrary unsupported properties.

**Rationale and diagnostics.** Explicit qualification resolves collisions without inventing a precedence rule. Show a supported qualified form in diagnostics.

### B11-D131 — Unicode loose symbolic alias matching

**Status: Approved.**

**§ 7E.11(1).** Match symbolic property-name and value aliases according to Unicode UAX #44 rule LM3: ignore case, whitespace, hyphens and underscores; ignore one initial `is` prefix, not recursively. Apply the pinned rule and official alias data, including its defined disambiguation constraints. Do not apply loose matching to actual matched text, capture names or flags.

**Rationale and diagnostics.** Familiar equivalent Unicode spellings are interoperable; the regex's actual text and identifiers retain their own exact semantics. Reference: [UAX #44 — Matching Rules](https://www.unicode.org/reports/tr44/#Matching_Rules).

### B11-D132 — POSIX classes remain strictly ASCII under case folding

**Status: Approved.**

**§ 7E.12(1).** Positive POSIX-style ASCII classes are closed under ASCII case folding only, even when Unicode case-insensitive mode is active. Thus `(?i)[[:upper:]]` does not include U+212A KELVIN SIGN, whereas `(?i)[A-Z]` under Unicode folding can include it. Apply complement over the full scalar domain where requested; the ASCII restriction belongs to the positive POSIX set, not to the domain.

**Rationale and diagnostics.** The explicit POSIX classes must remain reliable ASCII subsets; ordinary literal/range sets retain the normal Unicode folding semantics.

### B11-D133 — Capture-name namespace and lexical rules

**Status: Approved.**

**§ 7E.13(1).** Capture names obey the established Sec identifier shape and NFC requirement, with case-sensitive exact identity. They inhabit an independent namespace scoped to the complete regex. Sec keywords and reserved type spellings may be used as capture names because they do not declare Sec language symbols.

**Rationale and diagnostics.** Reuse identifier validity, not unrelated source-language keyword restrictions. Exact names do not undergo UAX #44 property alias matching.

### B11-D134 — Confusable capture names

**Status: Approved.**

**§ 7E.14(1).** Distinct capture names confusable under the canonical UTS #39-based identifier-confusability policy within one regex are invalid. Add `ConfusableCaptureName` to `RegexPatternErrorKind` (D122). Exact duplicate names use `DuplicateCaptureName`. For example, a Latin `account` and a distinct name beginning with Cyrillic U+0430 instead of Latin `a` may not coexist.

**Rationale and diagnostics.** Named lookup should not admit deceptive near-identical declarations. Mark the conflicting name and, in compiler/LSP diagnostics, the earlier declaration. Reconcile the compiler's existing identifier data-version selection with D129; do not silently use host-dependent confusability data.

### B11-D135 — Explicit binary property values

**Status: Approved.**

**§ 7E.15(1).** Qualified binary-property values are accepted, including `\p{Alphabetic=Yes}` equivalent to `\p{Alphabetic}`, and `\p{Alphabetic=No}` equivalent to `\P{Alphabetic}`. Use the official binary value aliases and D131 matching rules. Uppercase `\P` complements the requested property set under the established folding/complement rules.

**Rationale and diagnostics.** Explicit binary values integrate with qualified property syntax without redundant classification rules.

### B11-D136 — Word assertion is not a backspace escape

**Status: Approved.**

**§ 7E.16(1).** The escape `\b` means the word-boundary assertion; it is invalid in a character class, as is `\B`. Write `[\x08]` for the actual U+0008 scalar.

**Rationale and diagnostics.** One escape must not change meaning to an unrelated character according to context. Explain the scalar spelling when appropriate.

### B11-D137 — Literal quoting within classes

**Status: Approved.**

**§ 7E.17(1).** `\Q...\E` is supported within character classes. Its contents contribute literal scalar members; e.g. `[\Q]-&\E]` matches any of the three scalars `]`, `-`, `&`. Quoted metacharacters do not close the class or form set operators.

**Rationale and diagnostics.** Literal quoting is useful for constructing classes as well as normal sequences; quoting does not turn a class into a multi-scalar match.

### B11-D138 — Strictly paired quotation

**Status: Approved.**

**§ 7E.18(1).** Each `\Q` must be terminated by `\E`. An unclosed quote or stray unquoted `\E` is invalid. The empty quote `\Q\E` is valid as an empty sequence outside a character class.

**Rationale and diagnostics.** Do not silently quote to pattern end or guess about an unmatched terminator.

### B11-D139 — Extended mode does not splice lexical units

**Status: Approved.**

**§ 7E.19(1).** Extended mode skips applicable whitespace/comments between lexical syntax units, not within a unit such as a numeric escape, quantifier token, group introducer or flag directive. Thus `a {2,3}` may be valid with extended mode, while `a{2, 3}`, `\x 41` and `(? i)` are invalid. The lazy suffix is adjacent to its quantifier. Unicode property alias matching remains governed independently by D131. Quoted and class contents follow their own lexical rules.

**Rationale and diagnostics.** Extended mode improves layout without allowing misspelled tokens to be invisibly repaired. Identify the malformed unit.

### B11-D140 — Exact escaped literal whitelist

**Status: Approved.**

**§ 7E.20(1).** The individual characters that may be escaped to express themselves are:

```text
\ . ^ $ * + ? ( ) [ ] { } | - & ~ : #
```

and ASCII space. This set applies in ordinary and character-class contexts, not inside quoted text or the interior of a structured lexical token. The other previously approved escapes retain their defined meanings. An unknown escape such as `\@` is invalid; write `@` for that literal scalar.

**Rationale and diagnostics.** A strict shared list prevents unknown escapes from concealing mistakes and leaves room for future explicit syntax.

### B11-D141 — Explicit octal scalar grammar

**Status: Approved.**

**§ 7E.21(1).** The grammar of an octal scalar escape is `\o{<1–7 ASCII octal digits>}`. There are no signs or separators. The value must be a Unicode scalar (not a surrogate and at most U+10FFFF). For example `\o{4177777}` is the maximum scalar, while `\o{128}` and `\o{}` are invalid.

**Rationale and diagnostics.** Octal remains useful and unambiguous; distinguish malformed octal spelling from a well-formed numeral that is not a scalar.

### B11-D142 — Explicit operands for class set operators

**Status: Approved.**

**§ 7E.22(1).** Binary set operators require syntactic operands on both sides. `[a&&b]` and `[a--a]` are valid expressions with empty results; `[a&&]` and `[&&a]` are invalid. Write `[\&\&]` to express literal ampersands instead of intersection syntax.

**Rationale and diagnostics.** Distinguish a missing operand from a valid computed empty set; never reinterpret an incomplete operator as literal characters.

### B11-D143 — Quotation does not introduce grouping

**Status: Approved.**

**§ 7E.23(1).** Literal quotation is lexical. `\Qab\E+` matches `a` followed by one or more occurrences of `b`, whereas `(?:\Qab\E)+` repeats the sequence `ab`. No implicit grouping or capture is introduced by quotation.

**Rationale and diagnostics.** Normal quantifier binding remains unchanged by the way literal characters are written. Show explicit noncapturing grouping where repeating the entire quoted sequence is intended.

### B11-D144 — Group zero is a valid unnamed group index

**Status: Approved.**

**§ 7E.24(1).** For `Regex.GroupName(index: uint) Result[Option[StringView], IndexError]`, the domain is `0..GroupCount` inclusive. `GroupName(0)` returns `Ok(None)`; a valid positive group returns its name if named, otherwise `Ok(None)`; an index exceeding `GroupCount` returns `Err(IndexError)` with the canonical error payload. Group zero cannot have a name.

**Rationale and diagnostics.** Index validity is symmetric with `RegexCaptures.Get`; an unnamed valid group is not an invalid group index. `GroupCount` still excludes group zero.

**B11 integration consequences (not additional decisions).**

- Complete D86's compilation error union with `Context(ContextError)`, and context-aware construction with explicit `ref Context`, directly from D58 and D88. Use the existing context semantics, with no implicit ambient context. This resolves the proposed completion in § 7B.16(2).
- D26, D137, D138, D142 and D143 together imply that `[\Q\E]` is an invalid empty direct class, `[a\Q\E]` is equivalent to `[a]`, and `[a&&\Q\E]` has a missing syntactic operand; quoted emptiness cannot manufacture a class member.
- D29/D135 imply folding of the positive set before complement (e.g. `(?i)\P{Lu}` excludes both `A` and `a`). D33 keeps boundary classification consistent with the relevant word set and makes `\B` its complement.
- D66, D93 and the ordinary explicit copy/allocation rules imply `Regex.Copy() Result[Regex, AllocationError]` for an independent owned copy, without reparsing, including copying from a statically compiled representation. Exact owner, borrower and declaration spelling remain an integration check, not a second Copy API.

---

## § 7F. B12 — Formal semantics, Semantic IR, lowering and conformance

### B12-D145 — Semantic cost of bounded repetition

**Status: Approved.**

**§ 7F.1(1).** Refine D52 by measuring the semantic expansion of bounded repetition independently from the internal representation selected by an engine. A literal `a` contributes one literal occurrence, `a{10}` contributes ten occurrences, `a{1000000}` contributes one million occurrences. An unbounded repetition such as `a*` has constant structural cost for its literal body. D148 defines the full weighted structural measure, including repetition overhead.

**Rationale and diagnostics.** A compact counter representation can save memory without making one million semantically required occurrences equivalent to one. The bound is on the entire operation; the semantic cost does not prescribe expansion or compiled storage size. Use the separate representation limit where storage is the issue.

### B12-D146 — Canonical character-class cost

**Status: Approved.**

**§ 7F.2(1).** The cost of a character class is the number of disjoint contiguous scalar intervals in its final canonical set, with a minimum cost of one. Calculate the set after the approved folding and set operations; this is a semantic metric, not a requirement to store intervals. The scalar domain excludes surrogates.

| Decoded pattern | Interval cost (no case folding) |
|---|---:|
| `[a-z]` | 1 |
| `[abc]` | 1 |
| `[ace]` | 3 |
| `[a-zA-Z]` | 2 |
| `[a--a]` | 1 |

**Rationale and diagnostics.** Equivalent final scalar sets have the same matching contribution regardless of how they are produced. Calculating the set itself is pattern-compilation work, not additional per-input matching cost. A valid computed empty class still has structural cost.

### B12-D147 — Capture-mode cost

**Status: Approved.**

**§ 7F.3(1).** Let `m` be the structural semantic pattern cost and `g` be the compiled capture-group count excluding group zero. The single-operation time bounds of D52 are refined by match mode:

| Mode | Time bound |
|---|---|
| Boolean | O(m * (n + 1)) |
| Match | O(m * (n + 1)) |
| Captures | O(m * (g + 1) * (n + 1)) |

Here `n` is the input's scalar count. All three are linear in input length for a fixed pattern. This is a permitted upper bound, not a requirement to store capture slots per state or to compute unrequested captures. Workspace remains input-length independent (D53).

**Rationale and diagnostics.** Capture bookkeeping may require extra work for competing paths. The programmer who requires only Boolean existence or the whole-match interval need not pay the capture-mode complexity factor. Do not equate this asymptotic measure with an actual charged work budget (D156).

### B12-D148 — Weighted canonical expression-tree accounting

**Status: Approved.**

**§ 7F.4(1).** Calculate the structural measure from the canonical semantic expression tree **before optimization**. Use D145 and D146 for literal and class contributions and the following structural rules.

| Construction | Structural contribution |
|---|---|
| Sequence or alternation | 1 + sum of child costs |
| Capturing group | 1 + body cost |
| Noncapturing group | Body cost |
| Bounded repetition | 1 + maximum count × body cost |
| Unbounded repetition | 1 + (minimum count + 1) × body cost |

Thus nested repetition multiplies the body contribution, while ordinary unbounded repetition with a fixed body and minimum has fixed cost. Implementation-specific optimizer expansion, machine code size, engine selection and input length do not redefine `m`.

**Rationale and diagnostics.** The complexity claim has a stable semantic denominator and cannot be made vacuous by choosing a larger implementation representation. Use mathematical nonnegative arithmetic for the accounting; an implementation must not silently wrap an overflowing estimate. Exact grammar normalization and constant-cost leaf cases are drafting/integration details derived from earlier semantics, not an additional public API.

### B12-D149 — Independent conformance reference engine

**Status: Approved.**

**§ 7F.5(1).** Require an independent reference matcher that implements the formal match semantics directly. It is test-only, may be slow and deliberately restricted to bounded small test cases, and is exempt from production-engine complexity requirements within that test-only role. It shall never serve as a normal execution fallback.

**§ 7F.5(2).** Use it to compare complete selected semantic results, including match intervals, alternative priority, greedy/lazy decisions, capture participation and positions, and empty-match behavior.

**Rationale and diagnostics.** Comparing the production engine against another invocation of itself does not independently validate correctness. Reference-model limitations are test restrictions, not language restrictions. D159 further separates reference input from production parsing.

### B12-D150 — Phase boundary for validated patterns

**Status: Approved.**

**§ 7F.6(1).** For statically established patterns, Sema owns interpretation and validation of the evaluated regex pattern; Semantic IR preserves the validated target-independent semantic pattern representation; lowering creates the target-appropriate executable representation. Semantic IR does not reparse the pattern string.

**§ 7F.6(2).** Reuse the resolved named-contract predicate plan and origin/ordinal metadata of P22 rather than invent a parallel contract mechanism. This preserves static pattern validation and ordinary contract control flow. Runtime dynamic compilation is a separate approved core operation (D72, D151).

**Rationale and diagnostics.** A validated program must not rely on an IR pass reinterpreting source syntax. Invalid pattern syntax belongs to its original validation boundary; a missing or inconsistent validated plan is a compiler/integration defect. Repository basis: `666435d7a80d2d578c3e1816d67bc035960e072f`, `rules/compiler/semantic_ir.md` and `rules/mlir/packages/sec-mlir-dialect_package22.md` (§§ 10, 14, 24–26). P22's MLIR operations are a specification, not an implementation claim.

### B12-D151 — Ordinary public operations lower as core calls

**Status: Approved.**

**§ 7F.7(1).** Represent ordinary public regex operations as regular calls to core through the existing call/lowering machinery. No dedicated mandatory per-method MLIR operation family, such as `sec.regex.find` or `sec.regex.captures`, is introduced. Compiler optimizations are permitted when semantics, effects, ownership, failure and resource accounting are preserved.

**Rationale and diagnostics.** The regex engine should evolve independently of MLIR's dialect surface as far as possible. Avoid making a second public implementation or an obligatory external regex runtime.

### B12-D152 — Reuse of identical validated pattern representations

**Status: Approved.**

**§ 7F.8(1).** A compiler may reuse a validated immutable pattern representation when the decoded pattern string, initial regex flags, dialect version and Unicode version are identical. Distinct named-type contract declarations retain their own origin and diagnostic identity even where they reference one representation.

**Rationale and diagnostics.** Static patterns need not occupy duplicate storage solely because distinct types use the same regex. This permission does not establish public equality or identity for `Regex`, permit invalid ownership sharing, waive explicit error/budget behavior, or make target-specific compiled representations portable. Target representation reuse must obey normal compatibility rules.

### B12-D153 — Compiler-known internal full-match entry for contracts

**Status: Approved.**

**§ 7F.9(1).** Provide an internal compiler-known entry to the same core matcher for the validated, statically established regex-contract pattern and guaranteed sufficient workspace. The entry logically returns Boolean directly. It is not a public method and not a separate regex engine. The public `Regex.IsFullMatch()` retains its ordinary `Result[bool, RegexMatchError]` boundary.

**§ 7F.9(2).** The internal call is valid only when compilation has established all prerequisites for the infallible contract path (D111/D112); it does not apply the configurable public match-operation budgets. Do not suppress a genuine missing capability or inadequate workspace by returning false.

**Rationale and diagnostics.** Standard contract checking cannot manufacture error branches for conditions proven impossible; neither should it conflate setup failure with a violation. If the required prerequisites cannot be established, diagnose the limitation at compilation or reject invalid lowering evidence. The internal implementation symbol and ABI are not new Sec public declarations.

### B12-D154 — Default timeout is no timeout

**Status: Approved.**

**§ 7F.10(1).** Refine D81/D99: `RegexLimits.Timeout = None` always means no elapsed-time budget. An ordinary regex operation without an explicitly requested timeout does not require a monotonic time source. Other limits retain their independent policies. Positive and nonpositive explicit timeout behavior remains governed by D97–D99 and D116.

**Rationale and diagnostics.** The default operation is usable on targets lacking a monotonic clock and does not introduce a time-dependent result. Do not diagnose missing clocks merely because the timeout field has its default value.

### B12-D155 — Other default resource limits

**Status: Approved.**

**§ 7F.11(1).** The documented defaults for `MaxMemory`, `MaxWork` and `MaxRepresentationSize` may depend on the target and profile. They must be documented and must not automatically vary with transient system load. D81 continues to distinguish explicit `Some(0)` from `None`. No mandatory universal numeric defaults are established.

**Rationale and diagnostics.** Resource profiles for a Cortex-M0 and a workstation need not be identical. State the applicable defaults and distinguish an operation budget from an actual allocation failure or the compiler's independent evaluator budget.

### B12-D156 — Work budget counts executed work

**Status: Approved.**

**§ 7F.12(1).** `MaxWork` counts deterministic accounted work actually performed by the operation, not the theoretical worst-case semantic cost `m`. Document the implementation's work units; account for all operation phases and algorithm switching. No wall clock is needed. A more efficient engine may finish under a smaller budget.

**Rationale and diagnostics.** The asymptotic complexity guarantee is not a mandatory work tariff. D55 disallows claiming portable exact instruction-count boundaries from one engine's internals. D59/D117 require independent deterministic CTE accounting; D120 requires optional optimization to preserve observable ordinary runtime results, including explicit work-limit behavior. Semantic conformance comparisons use sufficient budgets; precise resource-boundary tests use the documented implementation accounting.

### B12-D157 — Representation-size accounting

**Status: Approved.**

**§ 7F.13(1).** `MaxRepresentationSize` measures the finished target-specific compiled pattern representation, including its group metadata and required padding. Common Unicode tables, temporary compilation storage and matching workspace are excluded. Temporary compilation storage is subject to `MaxMemory` (D96). A pattern's semantic cost from D145–D148 is distinct from its representation size.

**Rationale and diagnostics.** Pattern storage, compilation working memory and matching workspace are separately useful dimensions. A compact representation is allowed even for a semantically large bounded repetition. Do not report the size of shared Unicode tables as the compiled representation of every individual regex.

### B12-D158 — Simultaneous resource failures

**Status: Approved.**

**§ 7F.14(1).** When multiple resource limits have been exceeded, report the one detected first. The engine is not required to perform additional work to establish a universal priority among simultaneous resource failures. Preserve all earlier mandatory pre-operation checks and their prescribed semantics, including nonpositive explicit timeout and required storage/indices/capability checks. No-match remains distinct from every resource failure.

**Rationale and diagnostics.** Searching for a preferred error after a budget has already failed would require more prohibited or unnecessary work. Tests of individual limit errors isolate the condition being exercised; do not assume an unapproved order for simultaneous resource failures.

### B12-D159 — Independently verify production parsing

**Status: Approved.**

**§ 7F.15(1).** Generate semantic expression trees for differential testing. Pass each tree directly to the independent reference matcher and render an equivalent regex string for the production parser and matcher. Compare their complete semantic results. The reference result must not depend on the production parser's interpretation of that string.

**Rationale and diagnostics.** A shared parser defect can make two matchers agree on an incorrect expression. Independent semantic input helps expose parsing as well as execution divergence. Separate malformed-source and diagnostic tests are still required by B11.

### B12-D160 — One shared semantic conformance corpus

**Status: Approved.**

**§ 7F.16(1).** Reuse one corpus of semantic test cases across compile-time evaluation, dynamic pattern compilation, static compiled patterns, regex contracts, and matching with preallocated workspace. Each applicable operation is verified against the expected result, not merely against another execution path. Test resource limits and target-specific characteristics separately.

**Rationale and diagnostics.** Sharing expected outcomes prevents phase-specific test suites from silently diverging. Test each operation at its proper information level (Boolean, full match, interval, captures), with sufficient resources for semantic comparison. D60's algorithmic complexity justification and instrumented cost/memory/security tests remain mandatory; agreement alone does not establish complexity or allocation guarantees.

**B12 integration consequences (not new decisions).**

- Preserve D46–D48 literally: choose the earliest eligible start, then the first eligible path in the ordered alternative/repetition semantics; whole-match eligibility applies before priority. An empty iteration closes only its own repetition to further iterations at that position, except while its minimum still requires repetition. Captures on an abandoned path do not publish; the selected path obeys D44/D45. Reference-model bounded enumeration is a test oracle, not permission for production backtracking.
- The P22 predicate verifier must reject missing or inconsistent validated pattern evidence and invalid contract check placement; lowering shall not bypass the intrinsic-conversion success guard or first-failure identity. Derive this from the existing P22 verification requirements, D111/D112 and D150/D153.
- Static-only linking may omit the dynamic compiler (D72); proven/eliminated contract checks do not require a runtime matcher solely for eliminated operations. Reuse does not remove obligations to validate static materialization, target compatibility, effects, or workspace evidence.
- Document and test resource arithmetic, target capability, conformance and alignment without inventing independent semantics. Preserve the existing source-language declaration grammar until its canonical rules actually change.

---

## § 8. Open details, deferred proposals and integration boundaries

**§ 8(1).** B1–B12 are complete as approved design blocks. The following inventory concerns normative drafting, verification of current canonical declarations and language rules, and integration; it does not reopen approved decisions or claim implementation completion. Only a genuinely new conflict or unresolved design fork should be returned to the user.

| Topic | Drafting/integration task |
|---|---|
| Unicode | Integrate the pinned 18.0.0 data, official aliases, scalar classifications and confusability (D129–D135); verify canonical generator inputs/hashes and align compiler/core data versions without duplication. |
| Grammar and semantics | Assemble the complete grammar, logical line-break/anchor predicates, flags, lexical units, set syntax, ordered path and zero-progress rules and examples, including D104/D107/D108, D136–D143 and D46–D48. |
| Complexity | Formalize D145–D148 as a canonical weighted measure and D147's mode-dependent bound; preserve D53 workspace guarantee. Verify cost tests and algorithmic rationale with D60/D149/D159/D160. |
| Resource API | Document D154–D158 defaults and metrics, verify alignment and arithmetic invariants, target clock and error mapping. Numeric default values need not be universal. |
| Core API and ownership | Verify exact owning module, complete canonical declarations including Copy, overloads, borrowing, lifetime, visibility, effects, workspace and publication; use the current declaration grammar. |
| Contract and CTE integration | Amend canonical references/gates using D111–D120 and D150/D153; reuse current P22 resolved predicate plan, ordered errors, static materialization and no hidden allocations. |
| Diagnostics | Bind precise syntax/error categories and spans to current compiler diagnostic identifiers, source provenance and CLI/LSP conventions. |
| Semantic IR and lowering | Verify current schema, target compatibility, static representation and ordinary calls; no extra per-method regex op family, no duplicate contract evaluator. |
| Conformance | Specify shared test corpus, independently generated reference inputs, malformed patterns, negative verifier fixtures and runtime/CTE/target coverage (D60, D149, D159–D160). |
| Aggregate operations | D100–D110 establish progression, overlapping search guidance, budgets, complexity and publication boundaries. Detailed API/implementation remains deferred to separate library books. No implementation or stubs under MD-010. |
| Governance | Determine canonical regex book path/authority, trace all D1–D160 into stable paragraphs and existing governance owner fragments; synchronize MD-010/P22 cross-references and distinguish design closure from implementation status. |

**§ 8(2).** The user raised reusable predefined regex patterns/macros as a possible standard-library feature during D17. Examples included e-mail addresses and SSNs; the discussion also proposed IP addresses, UUIDs, MAC addresses, national personal identity numbers, postal codes and ISO date formats. D71 places such predefined patterns in a separately governed optional library. The illustrative module path `stdlib/regex/patterns` is not approved and `regexp` is only a possible module name. Detailed composition, predefined patterns and library APIs are deferred to a separate standard-library book, not an MD-010 implementation task.

**§ 8(3).** Reusable patterns must not be confused with full semantic validators: a pattern can check a personal identity number's shape without checking its checksum, and a date-shaped string need not be a valid calendar date. No concrete predefined pattern, macro grammar, module path or library API has been approved. Do not instruct an implementation agent to implement or stub this library as part of MD-010.

**§ 8(4).** The following remain outside Sec 0.1 or deferred: a special ASCII-restricted/alternate-representation string type, byte-oriented regex, backreferences, lookaround, possessive quantifiers, atomic groups and capture history. Full case folding and linguistic word segmentation are possible separate library functionality, not features of the approved regex dialect. External libraries remain free to provide other dialects.

**§ 8(5).** Representation synchronization: the inherited D1–D70 text describes valid UTF-8 strings and views. The user had also discussed 32-bit string representation and deferred a possible explicit 8-bit type. Do not use this checkpoint to decide physical storage width or encoding: the B10 review of `rules/types/contracts.md` confirmed its explicit UTF-8 encoded byte count and Unicode scalar count distinction; confirm all current string/type rules at normative integration. The stable MD-010 commitment is valid Unicode text, Unicode scalar matching, rune-index positions and no implicit encoding conversion.

---

## § 9. Continuation plan

**§ 9(1).** All twelve design blocks are approved. Proceed to the dedicated normative rulebook, integrating decisions and their rationales/diagnostics rather than asking the same questions again. Check the current repository main HEAD before repository-dependent drafting. Do not mark regex implementation complete, or implement standard-library extensions under MD-010.

| Block | Scope | State |
|---|---|---|
| B1 | Dialect and fundamental principles | Complete: D1–D11 |
| B2 | Pattern syntax, operators and quantifiers | Complete: D12–D20 |
| B3 | Unicode, character classes and properties | Complete: D21–D30 |
| B4 | Anchors, boundaries and flags | Complete: D31–D40 |
| B5 | Groups, captures and match priority | Complete: D41–D50 |
| B6 | Algorithms, safety and complexity guarantees | Complete: D51–D60 |
| B7 | Compiled patterns, ownership and memory | Complete: D61–D70 |
| B8 | Fundamental language/core API and library boundary | Complete: D71–D99 |
| B9 | Search progression and aggregate-operation boundaries | Complete: D100–D110 |
| B10 | Type contracts and compile-time evaluation | Complete: D111–D120 |
| B11 | Pattern errors, diagnostics, Unicode and grammar refinements | Complete: D121–D144 |
| B12 | Formal semantics, Semantic IR, lowering and conformance | Complete: D145–D160 |

**§ 9(2).** Preserve D1–D160 as the globally consecutive decision history. Any later genuinely new clarification must reference its original decision ID and distinguish refinement from supersession; do not renumber the history.

**§ 9(3).** Continue one design question at a time, obtaining the user's approval before locking it. Illustrative API names, candidate designs and deferred ideas are not approved public declarations. When an earlier decision already determines an outcome, record its consequence rather than asking the user to approve the same principle again.

**§ 9(4).** Before normative integration, verify the current repository reference and canonical rulebooks, resolve the open details, write the dedicated regex rulebook, and synchronize cross-references, status inventory and governance ownership. Keep design completion, normative integration and implementation verification distinct. No repository files or governance entries have been changed by this checkpoint. Check the current main HEAD before repository-dependent work, and reread only relevant changed material. Do not implement standard-library extensions under MD-010 (D71).

**§ 9(5).** The user explicitly requested, after D40, that the final rulebook retain the motivations behind all decisions so that diagnostics can help the programmer understand and correct problems. For every applicable rule, preserve normative requirements, rationale, valid and invalid examples, and diagnostic requirements. Apply this retroactively to D1–D40 and to all later decisions. Valid constructs should not be misdiagnosed merely because they are unusual. Use the approved B11 error variants; do not invent stable compiler diagnostic codes before integration.

---

## § 10. Retrospective rationale and diagnostic guidance for D1–D33

**§ 10(1).** The previous checkpoint retained the original decisions and many examples. This companion matrix explicitly records their motivations and diagnostic implications, as requested after D40. Its diagnostic suggestions are drafting guidance for B11 and the final rulebook, not newly approved diagnostic identifiers or independently approved semantics. The approved examples in §§ 2–5 remain authoritative. Where a decision has no invalid source form, documentation or verification takes the place of a manufactured diagnostic.

| Decision | Rationale | Diagnostic / documentation guidance |
|---|---|---|
| D1 | A Sec-owned dialect decouples language guarantees from a particular external engine. | Refer to Sec's dialect and its version; do not promise PCRE compatibility or import host-specific error semantics. |
| D2 | Excluding backreferences and lookaround supports predictable complexity; other packages can implement different dialects. | Identify the unsupported construct and span, explain the restriction; suggest an equivalent supported expression only if genuinely equivalent, otherwise a separate library where appropriate. |
| D3 | The caller needs a predictable upper bound rather than exponential backtracking. | Separate resource exhaustion from invalid syntax and a true no-match; use the refined bounds in D52–D53. |
| D4 | Unicode scalars and valid UTF-8 align with Sec text and borrowed views. | Explain that byte arrays are not regex text; an explicit validated text conversion may be applicable. Positions are rune indexes. |
| D5 | Ordered alternatives give the programmer explicit control over match priority. | Explain why `a\|ab` chooses `a` in a search and why whole-value matching may choose `ab`; do not diagnose a valid alternative ordering as erroneous. |
| D6 | Regex acceptance can change type contracts, so version-stable behavior is necessary. | State the supported language/Unicode version where relevant; unsupported features must not be ignored or silently interpreted as a different dialect. |
| D7 | Ordinary strings avoid new literal grammar and permit dynamically composed patterns. | Distinguish Sec string decoding errors from regex errors; relate decoded pattern locations back to the original source when possible. |
| D8 | Locale and host data must not change the meaning of a contract or pattern. | Explain locale-independent simple folding; explicit text transformations are a separate operation. |
| D9 | Guessing or repairing malformed syntax conceals defects. | Identify the precise escape, reversed range, missing delimiter, bad repetition or unsupported construct. Use typed runtime errors and compile-time diagnostics at their appropriate boundaries. |
| D10 | Availability may vary by target, but semantics must not. | Explain the missing target capability rather than falling back to ASCII or returning no match. |
| D11 | Explicit ASCII classification helps protocol validation and resource-constrained systems without a new string representation. | Distinguish `a` mode from ASCII-only input; show `[[:ascii:]]*` for whole-value ASCII validation. |
| D12 | Established operators reduce learning cost and provide a clear grammar. | Explain malformed atoms, alternations, delimiters or missing operands in context; show grouping when precedence matters. |
| D13 | Greedy/lazy behavior expresses priority without adding possessive or atomic semantics. | Identify unsupported possessive suffixes or atomic-group introducers, explain supported alternatives without silently changing their meaning. |
| D14 | Empty expressions are mathematically legitimate and useful in composed patterns. | Do not reject empty patterns or groups; document zero-length success and progression safeguards. |
| D15 | Explicit numeric escapes are unambiguous Unicode scalar notation, including octal without future backreference collisions. | Distinguish unknown escape, wrong digit base/count, missing brace, surrogate and out-of-range scalar. Explain `\o{101}` rather than ambiguous `\101` and that `\xFF` denotes U+00FF. |
| D16 | A large repetition is not necessarily a complex expression; compact representations may be possible. | Distinguish malformed bounds from exhausted representation or compilation budgets. Do not misclassify large valid counts as syntax errors. |
| D17 | Extended mode makes complicated patterns and type contracts readable. | Explain `(?x)`, literal spaces and `#`, and the difference between class contents and outside-class comments. |
| D18 | Literal quoting and escaping protect dynamically composed patterns from accidental regex syntax. | Explain quoting boundaries and use the future safe escaping API for arbitrary literal text, including text containing `\E`; do not invent its name/signature. |
| D19 | Explicitly grouped nested repetition is valid and must be safe even if naive engines would backtrack exponentially. | Point to a directly repeated quantifier and explain grouping or the lazy suffix; do not reject `(a+)+` merely for nesting. |
| D20 | Strict contextual syntax avoids silently guessing whether a malformed operator was intended literally. | Identify unmatched delimiters and malformed repetitions; suggest explicit escaping for intended literal metacharacters. |
| D21 | Unicode shorthand classes support international scripts consistently; ASCII mode is explicit. | Explain `\d` versus `[0-9]` and the mode-dependent word/whitespace classes; correct mismatched expectations through documentation rather than rejecting valid patterns. |
| D22 | Standard Unicode property families provide rich scalar classification without inventing categories or introducing lookaround. | Distinguish unknown/ambiguous property and value names, show supported qualified forms once decided, and use the pinned UCD. Emoji properties are not whole grapheme sequences. |
| D23 | Set algebra expresses compound scalar restrictions without lookaround or weaker matching guarantees. | Identify invalid operator operands and distinguish scalar classes from multi-scalar match expressions. |
| D24 | Fixed precedence and left association make complex class expressions deterministic. | Explain grouping via nested classes; do not silently reinterpret operators or assume algebraic equivalence where ordering matters. |
| D25 | POSIX-style classes allow explicit ASCII subsets alongside Unicode classes. | Identify unknown class names; distinguish POSIX classes from Unicode shorthands. D132 resolves the case-folding interaction: POSIX positive classes remain ASCII. |
| D26 | Numerical scalar order is locale-independent; valid set algebra can yield an empty result without a malformed empty literal. | Identify reversed ranges, non-scalar endpoints and empty direct classes. Do not reject a valid computed empty set. |
| D27 | Scalar matching must preserve exact Unicode sequences and avoid hidden normalization. | Explain visually identical but distinct scalar sequences, explicit normalization and rune rather than grapheme positions. |
| D28 | Simple folding preserves one-scalar matching and avoids locale-sensitive or length-changing matching. | Explain why `ß` and `SS` are not equivalent in regex and distinguish separate full-folding text operations. |
| D29 | Folding base sets before set algebra preserves consistent complements, intersections and differences. | Explain outcomes such as `(?i)[a--A]` being empty; preserve original input text in captures. |
| D30 | ASCII classification is independent of the text domain; explicit Unicode properties remain available. | Explain that `\W` may match non-ASCII text in ASCII mode and `.` may still match it. Do not imply ASCII mode is a byte mode. |
| D31 | Absolute anchors and strict `$` make boundaries predictable. | Distinguish unsupported `\Z`/`\G` and supported absolute/line anchors. Explain `$` does not match before a trailing newline without `m`. |
| D32 | Full Unicode newline recognition and logical CRLF semantics avoid OS-dependent behavior. | Explain scalar versus logical newline, no anchor between CR/LF and the `s`/`m` distinction. |
| D33 | Word boundaries must use the same classification as `\w`, not unrelated linguistic segmentation. | Explain mode-dependent boundaries and the exact complement `\B`; distinguish UAX #29 segmentation. |

**End of checkpoint — D1–D160 approved; B1–B12 complete. Next: normative rulebook and integration/governance amendments. No implementation completion or repository modification is claimed.**
