# Regular Expressions

- **Status:** Normative
- **Created:** 2027-01-02
- **Last updated:** 2027-01-02
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Canonical path:** `rules/library/regex.md`
- **Implementation governance:** `governance/types.yaml`, `governance/core.yaml`
- **Related rulebooks:** `rules/types/contracts.md`, `rules/types/types.md`, `rules/library/core-library.md`, `rules/library/stdlib.md`, `rules/errors/errorhandling.md`, `rules/compiler/semantic_ir.md`, `rules/compiler/compile_time_evaluation.md`, `rules/foundations/grammar.md`, `rules/foundations/lexical_structure.md`

---

This rulebook owns the Sec regular-expression dialect: its syntax, matching
semantics, safety guarantees, compiled-pattern model, core operations, use in
type contracts and compile-time evaluation, errors, and conformance. Pattern
examples are decoded regex patterns unless they are shown as Sec source code.

## § 1 Scope

**§ 1(1)** One regular-expression language is shared by Sec type contracts,
compile-time evaluation and the core runtime operations. Regex support is not
limited to validating type contracts.

**§ 1(2)** The `regex` contract accepts a string pattern established by semantic
compile-time evaluation. The grammar is
`RegexContract ::= Contextual("regex") Expression`, and the contract applies to
string-like named types through the named-type chain. This rulebook owns regex
syntax and matching semantics; the contracts rulebook does not define a separate
dialect.

```sec
type ProductCode string regex "[A-Z]{3}[0-9]{5}"
```

**§ 1(3)** Sec strings are valid UTF-8. A `rune` represents a Unicode scalar
value. Matching is Unicode scalar matching, public text positions are rune
indexes, no encoding conversion is implicit, and `StringView` is the borrowed
UTF-8 text view.

**§ 1(4)** The dialect does not provide byte-oriented matching, backreferences,
lookaround, possessive quantifiers, atomic groups or capture history.

---

## § 2 Dialect and design principles

### § 2.1 Sec-owned regex dialect

**§ 2.1(1)** Sec defines and owns its normative regular-expression dialect. RE2 and Rust Regex are the principal design inspirations. Familiar regex syntax is preferred where consistent with Sec's guarantees; neither compatibility with PCRE2 nor the behavior of any external engine is normative.

**§ 2.1(2)** Compile-time and runtime execution use the same language and semantics. Implementations may change their internal engine without changing accepted pattern meaning or matching results.

**Rationale.** A Sec-owned dialect decouples language guarantees from a particular external engine.

**Diagnostics.** Refer to Sec's dialect and its version; do not promise PCRE compatibility or import host-specific error semantics.

### § 2.2 Supported and excluded constructs

**§ 2.2(1)** Sec 0.1 excludes backreferences and all lookaround constructs:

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

**§ 2.2(2)** External packages may implement more advanced or different regex dialects. Such packages do not extend or redefine the language's canonical regex contracts. Future Sec versions may reconsider excluded constructs without compromising the complexity guarantee.

**Rationale.** Excluding backreferences and lookaround supports predictable complexity; other packages can implement different dialects.

**Diagnostics.** Identify the unsupported construct and span, explain the restriction; suggest an equivalent supported expression only if genuinely equivalent, otherwise a separate library where appropriate.

### § 2.3 Complexity and resource guarantees

**§ 2.3(1)** A single matching or search operation shall have at most `O(m * n)` time complexity, where `m` denotes compiled pattern size and `n` denotes input length. For a fixed compiled pattern this is linear in input length. Exponential backtracking is forbidden.

**§ 2.3(2)** Matching-engine memory consumption must be bounded and must not grow without control. Resource exhaustion is distinct from a successful operation finding no match. § 7.3 fixes the workspace guarantee; § 9.10 and §§ 9.26–9.29 define the resource-limit API.

**§ 2.3(3)** The rulebook specifies guarantees, not a required matching algorithm. NFA, DFA and other engines are permitted if they satisfy all normative requirements.

**§ 2.3(4)** This bound concerns a single match or search, not aggregate operations such as repeated searching, splitting or replacement (§§ 10.2–10.3). § 7.2 refines the single-operation time bound to `O(m * (n + 1))` and defines the general metric; §§ 13.1–13.4 define the accounting metric.

**Rationale.** The caller needs a predictable upper bound rather than exponential backtracking.

**Diagnostics.** Separate resource exhaustion from invalid syntax and a true no-match; use the refined bounds in §§ 7.2–7.3.

### § 2.4 Unicode text, not binary data

**§ 2.4(1)** Sec 0.1 regex operates on valid UTF-8 text, including `string` and `StringView`. The matching unit is a Unicode scalar value (`rune`), and public matching positions are rune indexes.

**§ 2.4(2)** No implicit normalization or character-encoding conversion occurs. Byte-oriented regular expressions are outside Sec 0.1 and may be considered in a future version.

**Rationale.** Unicode scalars and valid UTF-8 align with Sec text and borrowed views.

**Diagnostics.** Explain that byte arrays are not regex text; an explicit validated text conversion may be applicable. Positions are rune indexes.

### § 2.5 Leftmost-first matching

**§ 2.5(1)** The matching policy is leftmost-first, not POSIX leftmost-longest. Among possible starting positions the earliest wins; alternatives are prioritized in their written order, with greedy/lazy behavior as specified in § 3.2.

| Pattern | Input | First search match |
|---|---|---|
| `a\|ab` | `abc` | `a` |
| `ab\|a` | `abc` | `ab` |

**§ 2.5(2)** Type contracts require a whole-value match. They must not be implemented merely as a first substring search followed by testing its length. Alternative priority cannot reject a whole-value match that is available through another alternative. §§ 6.1–6.10 complete the capture and priority decisions.

**Rationale.** Ordered alternatives give the programmer explicit control over match priority.

**Diagnostics.** Explain why `a\|ab` chooses `a` in a search and why whole-value matching may choose `ab`; do not diagnose a valid alternative ordering as erroneous.

### § 2.6 Versioning

**§ 2.6(1)** The regex dialect is versioned as part of the Sec language. No separate regex-version argument is required. Existing valid patterns must not change meaning within the same language version; new constructs may be introduced only without changing existing semantics within that version.

**§ 2.6(2)** Unsupported constructs are explicitly rejected. The Unicode database version is fixed for the relevant language version, so compile-time and runtime produce identical semantic results. § 12.9 fixes the version.

**Rationale.** Regex acceptance can change type contracts, so version-stable behavior is necessary.

**Diagnostics.** State the supported language/Unicode version where relevant; unsupported features must not be ignored or silently interpreted as a different dialect.

### § 2.7 Ordinary string patterns

**§ 2.7(1)** Sec 0.1 introduces no dedicated regex literal, literal delimiter or regex-literal type. Regex patterns are ordinary Sec string values. The regex parser consumes the decoded string, after Sec's own string escape interpretation.

**§ 2.7(2)** Dynamic construction of patterns is permitted. The compiler may precompile constant patterns when doing so preserves semantics. § 9.4 defines the runtime construction API.

```sec
type ProductCode string regex "[A-Z]{3}[0-9]{5}"
```

**Rationale.** Ordinary strings avoid new literal grammar and permit dynamically composed patterns.

**Diagnostics.** Distinguish Sec string decoding errors from regex errors; relate decoded pattern locations back to the original source when possible.

### § 2.8 Deterministic, environment-independent matching

**§ 2.8(1)** Matching semantics are independent of OS locale, user language settings, host Unicode database, architecture and choice of matching engine.

**§ 2.8(2)** Equal pattern and text, with equal effective flags and language version, yield equal semantic results whenever the operation completes. Locale-specific behavior is not implicitly introduced, including Turkish-specific case mapping of `I`, `i`, `İ` and `ı`.

**Rationale.** Locale and host data must not change the meaning of a contract or pattern.

**Diagnostics.** Explain locale-independent simple folding; explicit text transformations are a separate operation.

### § 2.9 Strict pattern validation

**§ 2.9(1)** Invalid and unsupported patterns are rejected rather than silently repaired or reinterpreted. The engine does not guess the programmer's intent.

| Decoded pattern | Reason for rejection |
|---|---|
| `\q` | Unknown escape |
| `[z-a]` | Reversed interval |
| `a{5,2}` | Invalid repetition bounds |
| `(abc` | Unclosed group |
| `a**` | Invalid quantification |
| `(?=abc)` | Unsupported construct |

**§ 2.9(2)** Invalid compile-time contract patterns cause compilation diagnostics. Dynamically compiled invalid patterns produce typed errors through `Result`. § 9.16 and §§ 12.1–12.6 define the error types and their reporting.

**Rationale.** Guessing or repairing malformed syntax conceals defects.

**Diagnostics.** Identify the precise escape, reversed range, missing delimiter, bad repetition or unsupported construct. Use typed runtime errors and compile-time diagnostics at their appropriate boundaries.

### § 2.10 No silent semantic degradation

**§ 2.10(1)** Target limitations may restrict availability, never change semantics. An implementation must not silently substitute ASCII for Unicode, discard parts of a pattern, alter match priority, substitute a semantically incompatible external engine or report no match when execution actually failed.

**§ 2.10(2)** Known target-capability limitations at compile time produce diagnostics. Runtime resource failures are reported through typed errors. This requirement applies to embedded and bare-metal targets as well as general-purpose systems.

**Rationale.** Availability may vary by target, but semantics must not.

**Diagnostics.** Explain the missing target capability rather than falling back to ASCII or returning no match.

### § 2.11 Explicit ASCII semantics

**§ 2.11(1)** Unicode semantics are the default. The programmer may explicitly select ASCII character-class, word-boundary and case-folding semantics without changing the underlying string representation or switching to byte matching.

**§ 2.11(2)** The ASCII mode does not imply ASCII-only input. Strict ASCII validation can be expressed using a whole-value pattern such as `[[:ascii:]]*` (§ 4.10). There is no additional strict-input flag. §§ 5.4–5.5 select `a` and specify its lexical scope.

**§ 2.11(3)** A dedicated ASCII-restricted or alternative-representation string type is not part of this rulebook. ASCII text already occupies one UTF-8 byte per scalar.

**Rationale.** Explicit ASCII classification helps protocol validation and resource-constrained systems without a new string representation.

**Diagnostics.** Distinguish `a` mode from ASCII-only input; show `[[:ascii:]]*` for whole-value ASCII validation.

---

## § 3 Pattern syntax

### § 3.1 Fundamental operators and precedence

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

**§ 3.1(1)** Precedence, highest to lowest: grouping and atoms, quantification, concatenation, alternation. Character-class-specific precedence is defined separately in § 4.4.

**Rationale.** Established operators reduce learning cost and provide a clear grammar.

**Diagnostics.** Explain malformed atoms, alternations, delimiters or missing operands in context; show grouping when precedence matters.

### § 3.2 Greedy and lazy quantifiers

**§ 3.2(1)** Quantifiers are greedy by default. A trailing `?` selects lazy priority. § 5.4 introduces the explicit `U` flag, which inverts these priorities.

| Greedy | Lazy |
|---|---|
| `a?` | `a??` |
| `a*` | `a*?` |
| `a+` | `a+?` |
| `a{n}` | `a{n}?` |
| `a{n,}` | `a{n,}?` |
| `a{n,m}` | `a{n,m}?` |

For input `abbbcbbbc`, `a.*c` first matches `abbbcbbbc`; `a.*?c` first matches `abbbc`.

**§ 3.2(2)** Possessive quantifiers (such as `a++`, `a*+`, `a?+`) and atomic groups (`(?>...)`) are not supported in Sec 0.1. Greedy/lazy behavior is a matter of priority, not an exemption from the complexity guarantee.

**Rationale.** Greedy/lazy behavior expresses priority without adding possessive or atomic semantics.

**Diagnostics.** Identify unsupported possessive suffixes or atomic-group introducers, explain supported alternatives without silently changing their meaning.

### § 3.3 Empty expressions and zero-length matches

**§ 3.3(1)** Empty patterns, empty groups, empty alternatives and quantifiers producing zero length are valid.

| Pattern | Meaning |
|---|---|
| Empty pattern (zero scalars) | Matches an empty sequence |
| `()` | Captures an empty sequence |
| `(?:)` | Empty non-capturing group |
| `a\|` | Alternation with an empty branch |
| `a{0}` | Zero occurrences |
| `a*` | May match an empty sequence |
| `(a*)*` | Valid nested repetition |

**§ 3.3(2)** Neither the matching engine nor an operation such as FindAll, Split or ReplaceAll may loop indefinitely because of zero-length matches. §§ 10.1–10.3 define progression and the adjacent empty and nonempty match rules.

**Rationale.** Empty expressions are mathematically legitimate and useful in composed patterns.

**Diagnostics.** Do not reject empty patterns or groups; document zero-length success and progression safeguards.

### § 3.4 Escape sequences

**§ 3.4(1)** The regex escape layer follows the Sec string-decoding layer. The basic escapes are:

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

**§ 3.4(2)** Regex metacharacters can be escaped for literal matching. Additional context-sensitive escapes are defined by their respective sections, including character classes, anchors, extended mode and literal quoting.

**§ 3.4(3)** Numeric escapes denote Unicode scalars, never raw encoded bytes. Surrogates (U+D800–U+DFFF) and values greater than U+10FFFF are rejected. For example, `\xFF` denotes U+00FF; `\o{101}`, `\x41` and `\u{41}` all denote U+0041.

**§ 3.4(4)** Traditional ambiguous octal notation such as `\123` is rejected. Octal is permitted through `\o{...}`; § 12.21 defines the grammar of that numeral.

**Rationale.** Explicit numeric escapes are unambiguous Unicode scalar notation, including octal without future backreference collisions.

**Diagnostics.** Distinguish unknown escape, wrong digit base/count, missing brace, surrogate and out-of-range scalar. Explain `\o{101}` rather than ambiguous `\101` and that `\xFF` denotes U+00FF.

### § 3.5 Repetition limits and resources

**§ 3.5(1)** No arbitrary fixed language-level maximum repetition count is introduced. Very large or nested repetitions are not automatically syntax errors.

```regex
a{1000000000}
(a{10000}){10000}
```

**§ 3.5(2)** Pattern compilation and execution remain subject to explicit resource limits. A valid but excessively expensive pattern must be distinguished from an invalid pattern. Implementations may represent repetition compactly instead of expanding it, provided their semantics and complexity satisfy § 2.3.

**Rationale.** A large repetition is not necessarily a complex expression; compact representations may be possible.

**Diagnostics.** Distinguish malformed bounds from exhausted representation or compilation budgets. Do not misclassify large valid counts as syntax errors.

### § 3.6 Extended mode

**§ 3.6(1)** Extended mode is explicitly selected with `(?x)` and is disabled by default. In this mode, unescaped ASCII whitespace outside character classes is ignored and `#` introduces a comment through the end of the line.

**§ 3.6(2)** Within character classes, whitespace and `#` remain literal. Outside character classes, `\#` and `\ ` permit literal matching even in extended mode.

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

§§ 5.4–5.5 settle flag syntax and scope; § 5.9 confirms that class contents retain their literal whitespace and `#`. § 12.19 defines the lexical boundaries of extended-mode skipping.

**Rationale.** Extended mode makes complicated patterns and type contracts readable.

**Diagnostics.** Explain `(?x)`, literal spaces and `#`, and the difference between class contents and outside-class comments.

### § 3.7 Literal quoting

**§ 3.7(1)** `\Q...\E` marks a sequence of literal characters; regex metacharacters within the quoted sequence do not act as operators.

```regex
\QPrice (EUR): 12.50\E
```

**§ 3.7(2)** The standard library shall provide an escaping function that safely converts arbitrary text into a literal-match regex pattern, including text containing `\E`. The rulebook of that library defines the exact API and any context-specific quoting rules.

**Rationale.** Literal quoting and escaping protect dynamically composed patterns from accidental regex syntax.

**Diagnostics.** Explain quoting boundaries and use the future safe escaping API for arbitrary literal text, including text containing `\E`; do not invent its name/signature.

### § 3.8 Nested quantifiers

| Pattern | Validity |
|---|---|
| `a**` | Invalid |
| `a+*` | Invalid |
| `a{2}{3}` | Invalid |
| `(a*)*` | Valid |
| `(a+)+` | Valid |
| `(a{2}){3}` | Valid |
| `a*?` | Valid lazy quantifier |

**§ 3.8(1)** Consecutive quantification of the same atom is rejected, except for the lazy modifier. Explicit group nesting is legal.

**§ 3.8(2)** No arbitrary grammatical nesting-depth limit is imposed. Resource limits apply under § 3.5. Nested repetition must satisfy § 2.3, including patterns such as `(a+)+b`.

**Rationale.** Explicitly grouped nested repetition is valid and must be safe even if naive engines would backtrack exponentially.

**Diagnostics.** Point to a directly repeated quantifier and explain grouping or the lazy suffix; do not reject `(a+)+` merely for nesting.

### § 3.9 Metacharacters and contextual syntax

| Character | Outside a character class | Inside a character class |
|---|---|---|
| `.` | Scalar wildcard | Literal |
| `*`, `+`, `?` | Quantification | Literal |
| `(`, `)` | Grouping | Literal |
| `\|` | Alternation | Literal |
| `^` | Anchor | Leading negation, otherwise literal |
| `$` | Anchor | Literal |
| `-` | Literal | Range or literal according to position; `--` is also a set operator (§ 4.3) |
| `{`, `}` | Repetition syntax | Literal |
| `\` | Escape | Escape |

**§ 3.9(1)** Unmatched closing delimiters `)`, `]`, `}` outside character classes are syntax errors. Malformed repetitions such as `a{abc}` are rejected instead of being interpreted literally.

**§ 3.9(2)** Metacharacters may be escaped for literal matching. The character-class rules of §§ 4.3–4.6 additionally define nested brackets, set operators, POSIX classes and scalar ranges; they refine the contextual syntax in this table.

**Rationale.** Strict contextual syntax avoids silently guessing whether a malformed operator was intended literally.

**Diagnostics.** Identify unmatched delimiters and malformed repetitions; suggest explicit escaping for intended literal metacharacters.

---

## § 4 Unicode and character classes

### § 4.1 Predefined character classes

| Escape | Unicode default | Explicit ASCII mode |
|---|---|---|
| `\d` | `Decimal_Number` | `[0-9]` |
| `\D` | Complement of `\d` | Complement of ASCII `\d` |
| `\w` | Unicode word-character set below | `[A-Za-z0-9_]` |
| `\W` | Complement of `\w` | Complement of ASCII `\w` |
| `\s` | `White_Space` | `[ \t\n\r\f\v]` |
| `\S` | Complement of `\s` | Complement of ASCII `\s` |

**§ 4.1(1)** The Unicode word-character set is the union of `Alphabetic`, `Mark`, `Decimal_Number`, `Connector_Punctuation` and `Join_Control`.

| Scalar | Unicode `\w` | ASCII `\w` |
|---|---|---|
| `A` | Yes | Yes |
| `ö` | Yes | No |
| `漢` | Yes | No |
| `٥` | Yes | No |
| `_` | Yes | Yes |
| `😀` | No | No |

**§ 4.1(2)** `[0-9]` remains an explicit ASCII digit range and is not equivalent to Unicode `\d`. Complements operate over the valid Unicode scalar domain, including when ASCII classification is selected (§ 4.10).

**Rationale.** Unicode shorthand classes support international scripts consistently; ASCII mode is explicit.

**Diagnostics.** Explain `\d` versus `[0-9]` and the mode-dependent word/whitespace classes; correct mismatched expectations through documentation rather than rejecting valid patterns.

### § 4.2 Unicode properties

**§ 4.2(1)** The dialect supports `\p{...}` for a Unicode property and `\P{...}` for its complement, including the following Unicode property families:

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

**§ 4.2(2)** Definitions come from the Unicode version fixed by Sec, not custom competing categories or host data. A property matches scalar values, not emoji sequences or grapheme clusters. §§ 12.10–12.11 define the property-name grammar, qualified Script and Script_Extensions spellings, aliases and ambiguity.

**Rationale.** Standard Unicode property families provide rich scalar classification without inventing categories or introducing lookaround.

**Diagnostics.** Distinguish unknown/ambiguous property and value names, show supported qualified forms once decided, and use the pinned UCD. Emoji properties are not whole grapheme sequences.

### § 4.3 Set operations in character classes

**§ 4.3(1)** Character classes may contain nested classes and support union, intersection, difference, symmetric difference and leading complement.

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

**§ 4.3(2)** The set operations may be resolved during pattern compilation and must not weaken the matching-complexity guarantee.

**Rationale.** Set algebra expresses compound scalar restrictions without lookaround or weaker matching guarantees.

**Diagnostics.** Identify invalid operator operands and distinguish scalar classes from multi-scalar match expressions.

### § 4.4 Character-class precedence

| Precedence (highest first) | Construction |
|---|---|
| 1 | Nested character classes |
| 2 | Scalar ranges |
| 3 | Implicit union |
| 4 | `&&`, `--`, `~~` |
| 5 | Leading `^` complement of the complete class |

**§ 4.4(1)** Intersection, difference and symmetric difference have equal precedence and associate from left to right. Nested classes provide explicit grouping.

```regex
[a-z--[aeiou]&&[a-m]]
```

The result is the set `b, c, d, f, g, h, j, k, l, m`.

**Rationale.** Fixed precedence and left association make complex class expressions deterministic.

**Diagnostics.** Explain grouping via nested classes; do not silently reinterpret operators or assume algebraic equivalence where ordering matters.

### § 4.5 POSIX-style ASCII character classes

**§ 4.5(1)** The following POSIX-style named classes have fixed ASCII base definitions irrespective of the selected Unicode/ASCII classification mode. `ascii` and `word` are supported extensions.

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

**§ 4.5(2)** Negated POSIX class forms are supported. § 12.12 defines the interaction with case-insensitive matching.

**Rationale.** POSIX-style classes allow explicit ASCII subsets alongside Unicode classes.

**Diagnostics.** Identify unknown class names; distinguish POSIX classes from Unicode shorthands. § 12.12 resolves the case-folding interaction: POSIX positive classes remain ASCII.

### § 4.6 Scalar ranges and empty character classes

**§ 4.6(1)** Ranges are inclusive and ordered by numerical Unicode scalar value, never by locale-specific collation. Both endpoints must be single scalars; ranges crossing the surrogate interval contain only valid Unicode scalars.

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

**§ 4.6(2)** A directly empty class is invalid, but an empty set resulting from a valid set expression is legal.

**Rationale.** Numerical scalar order is locale-independent; valid set algebra can yield an empty result without a malformed empty literal.

**Diagnostics.** Identify reversed ranges, non-scalar endpoints and empty direct classes. Do not reject a valid computed empty set.

### § 4.7 No implicit Unicode normalization

**§ 4.7(1)** Canonically equivalent but differently encoded scalar sequences are not automatically equal for matching. U+00E9 and U+0065 U+0301 are distinct sequences. Normalization, if desired, is performed explicitly before matching.

**§ 4.7(2)** The wildcard, quantifiers and public match positions operate on scalars, not grapheme clusters. The regex engine does not introduce an implicit grapheme segmentation or normalization layer.

**Rationale.** Scalar matching must preserve exact Unicode sequences and avoid hidden normalization.

**Diagnostics.** Explain visually identical but distinct scalar sequences, explicit normalization and rune rather than grapheme positions.

### § 4.8 Simple case folding

**§ 4.8(1)** Case-insensitive Unicode matching uses Unicode Simple Case Folding, not full case folding or locale-specific rules. A scalar is compared against a scalar; folding does not expand one scalar into a sequence or change the match length.

| Pair | Case-insensitive match |
|---|---|
| `A`, `a` | Yes |
| `Ö`, `ö` | Yes |
| `Σ`, `ς` | Yes |
| `ß`, `SS` | No |
| `ﬃ`, `ffi` | No |

**§ 4.8(2)** In explicit ASCII mode, case folding is limited to ASCII `A`–`Z` and `a`–`z`. Full case folding may be offered separately as text-processing functionality, without changing regex semantics.

**Rationale.** Simple folding preserves one-scalar matching and avoids locale-sensitive or length-changing matching.

**Diagnostics.** Explain why `ß` and `SS` are not equivalent in regex and distinguish separate full-folding text operations.

### § 4.9 Case folding before set operations

**§ 4.9(1)** When case-insensitive matching is active, case folding applies to the constituent character sets before set operations and complement. The resulting membership is based on the appropriate simple-fold equivalence classes.

| Pattern | Result |
|---|---|
| `(?i)[a-z]` | ASCII letters and their Unicode simple-fold equivalents |
| `(?i)[^a]` | Excludes both `a` and `A` |
| `(?i)[a-z--[aeiou]]` | Excludes lowercase and uppercase vowels |
| `(?i)[a&&A]` | Contains `a` and `A` |
| `(?i)[a--A]` | Empty set |

**§ 4.9(2)** Folding changes the matching predicate, not the input or captured text. A match of `ABC` against `(?i)abc` returns the original `ABC`, not a folded replacement.

**Rationale.** Folding base sets before set algebra preserves consistent complements, intersections and differences.

**Diagnostics.** Explain outcomes such as `(?i)[a--A]` being empty; preserve original input text in captures.

### § 4.10 Exact scope of ASCII mode

**§ 4.10(1)** ASCII mode changes implicit classification and case folding, not the valid input alphabet. Explicit Unicode properties and explicit non-ASCII scalar literals remain meaningful.

| Pattern | Matches `ö` in ASCII mode? |
|---|---|
| `\w` | No |
| `\W` | Yes |
| `.` | Yes |
| `[ö]` | Yes |
| `\p{L}` | Yes |
| `[[:ascii:]]` | No |

**§ 4.10(2)** To restrict an entire input to ASCII, the programmer may use `[[:ascii:]]*` with whole-value matching. ASCII mode itself is not a request for validation, conversion or an alternative text encoding.

**§ 4.10(3)** An implementation need not include Unicode property or folding tables when the selected pattern semantics do not require them. Explicit Unicode operations must still be correctly supported or fail with the appropriate capability/resource error; § 2.10 prohibits silent substitution.

**Rationale.** ASCII classification is independent of the text domain; explicit Unicode properties remain available.

**Diagnostics.** Explain that `\W` may match non-ASCII text in ASCII mode and `.` may still match it. Do not imply ASCII mode is a byte mode.

---

## § 5 Anchors, boundaries and flags

### § 5.1 Anchors

| Anchor | Meaning |
|---|---|
| `^` | Beginning of text, or beginning of a line in multiline mode |
| `$` | End of text, or end of a line in multiline mode |
| `\A` | Absolute beginning of text, independent of flags |
| `\z` | Absolute end of text, independent of flags |
| `\b` | Word boundary (§ 5.3) |
| `\B` | Not a word boundary (§ 5.3) |

**§ 5.1(1)** Anchors are zero-width assertions and do not consume scalars. Without multiline mode, `$` matches only absolute end of text; it does not additionally match before a final line break.

**§ 5.1(2)** `\Z` and `\G` are not introduced in Sec 0.1. § 5.8 settles anchor semantics for search start offsets and independent text views. § 10.6 excludes a separate search end bound.

**Rationale.** Absolute anchors and strict `$` make boundaries predictable.

**Diagnostics.** Distinguish unsupported `\Z`/`\G` and supported absolute/line anchors. Explain `$` does not match before a trailing newline without `m`.

### § 5.2 Unicode line breaks

**§ 5.2(1)** The following characters and sequence have line-break semantics independently of OS and ASCII mode:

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

**§ 5.2(2)** Without dotall (`s`), `.` does not match line-break scalars. With multiline (`m`), `^` and `$` recognize line boundaries. CRLF is one logical line break, even though it consists of two scalars, and no line anchor matches between CR and LF.

**§ 5.2(3)** The logical CRLF rule does not change the underlying scalar representation or the fact that matching positions are rune indexes. § 10.8 defines the behavior after a final line break. § 5.7 adds the logical newline atom and § 5.8 establishes the anchor domain.

**Rationale.** Full Unicode newline recognition and logical CRLF semantics avoid OS-dependent behavior.

**Diagnostics.** Explain scalar versus logical newline, no anchor between CR/LF and the `s`/`m` distinction.

### § 5.3 Word boundaries

**§ 5.3(1)** `\b` succeeds at a position if exactly one adjacent scalar is a word character according to the active `\w` definition (§ 4.1). The missing neighbor at the beginning or end of text is treated as a non-word character.

**§ 5.3(2)** `\B` is the exact logical negation of `\b`. Word boundaries use the active Unicode or ASCII classification mode. They are not Unicode UAX #29 linguistic word segmentation; that may be provided by separate text-processing functionality.

| Input | Matches of `\b\w+\b` in Unicode mode | Matches in ASCII mode |
|---|---|---|
| `Hello world` | `Hello`, `world` | `Hello`, `world` |
| `räksmörgås` | `räksmörgås` | `r`, `ksm`, `rg`, `s` |
| `abc_123` | `abc_123` | `abc_123` |
| `漢字` | `漢字` | None |

**Rationale.** Word boundaries must use the same classification as `\w`, not unrelated linguistic segmentation.

**Diagnostics.** Explain mode-dependent boundaries and the exact complement `\B`; distinguish UAX #29 segmentation.

### § 5.4 Flag inventory and syntax

**§ 5.4(1)** The following flags are supported and disabled by default:

| Flag | Name | Effect |
|---|---|---|
| `i` | Case insensitive | Simple case folding (§§ 4.8–4.9) |
| `m` | Multiline | Line-based `^` and `$` (§§ 5.1–5.2) |
| `s` | Dotall | `.` includes line-break scalars |
| `x` | Extended | Comments and whitespace handling (§ 3.6) |
| `a` | ASCII | ASCII classification and case folding (§ 4.10) |
| `U` | Ungreedy | Inverts greedy and lazy quantifier priority |

**§ 5.4(2)** Flags may be enabled, disabled, combined and scoped as follows:

| Pattern syntax | Meaning |
|---|---|
| `(?i)` | Enable `i` for the following pattern in the current group |
| `(?-i)` | Disable `i` |
| `(?ims)` | Enable multiple flags |
| `(?im-s)` | Enable `i` and `m`, disable `s` |
| `(?i:abc)` | Enable `i` within this non-capturing group only |
| `(?-i:abc)` | Disable `i` within this non-capturing group only |

**§ 5.4(3)** The runtime pattern-compilation API shall also permit initial flag settings. Inline flag declarations modify those settings under § 5.5. §§ 9.3–9.4 define the declarations. Unknown flags are pattern errors.

**Rationale.** Conventional inline flags keep ordinary string patterns self-contained, including contracts. The explicit `a` spelling accurately describes ASCII classification without implying that Unicode scalar matching is disabled. `U` changes quantifier priority, not the set of accepted repetitions.

**Diagnostics.** Identify unknown flags and their locations; explain supported flags and distinguish an invalid flag from an unsupported regex construction. Do not ignore a flag or silently substitute another mode.

### § 5.5 Lexical flag scope

**§ 5.5(1)** Flags are lexical properties of the pattern, not dynamic state of the selected matching path. A nested group inherits the active flags at entry. Changes apply only to subsequent syntax in the current group and are restored at its closing delimiter. Scoped flag groups change flags only within the group. Alternation does not establish a separate flag scope.

| Pattern | Case-insensitive portion |
|---|---|
| `a(?i)bc` | `bc` |
| `a(?i:b)c` | `b` |
| `(?i)a(?-i)b` | `a` |
| `(a(?i)b)c` | `b` |
| `(a(?i)b\|c)d` | `b` and `c`, not `a` or `d` |

**§ 5.5(2)** All flags follow these scope rules, including `x`, `a` and `U`. No flag modifies earlier syntax retroactively.

**Rationale.** Static scope makes pattern analysis and compilation deterministic and avoids path-dependent parser or matcher settings.

**Diagnostics.** Explain lexical scope in examples, hover and relevant diagnostics. When an invalid flag-group form is encountered, identify its introducer and distinguish scoped syntax from a standalone flag declaration.

### § 5.6 Conflicting and repeated flags

**§ 5.6(1)** Within a single flag declaration each flag may occur at most once and must not be both enabled and disabled. Flag order is otherwise immaterial. Distinct declarations may change or repeat previous settings.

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

**Diagnostics.** Point to the conflicting or repeated occurrence, and where useful to the earlier occurrence; explain the distinction between changing flags in a subsequent declaration and contradicting them in one declaration. For incomplete syntax, identify the missing flag or delimiter.

### § 5.7 Logical line-break atom

**§ 5.7(1)** `\R` matches one logical line break from § 5.2: LF, CR, CRLF, VT, FF, NEL, Line Separator or Paragraph Separator. It is independent of `m`, `s` and `a`. When matching starts at the CR of CRLF, the pair is consumed as one unit, not as a selectable shorter CR match.

**§ 5.7(2)** `\R{3}` matches three logical line breaks; `\R{2,}` can match a sequence of paragraph-separating breaks. `\R` is invalid within a character class because it can consume two scalars, whereas a class matches a single scalar.

**Rationale.** Logical newline matching avoids dependence on OS-specific line endings and complements the corresponding anchor rules without introducing general multi-scalar character classes.

**Diagnostics.** For `[\R]`, explain the single-scalar constraint and suggest using `\R` as an atom outside the class. § 10.5 defines the behavior of a search that starts at the LF half of CRLF.

### § 5.8 Anchor domains and search offsets

**§ 5.8(1)** Anchors and boundary assertions are evaluated against the complete supplied text. A search start index only restricts the earliest candidate start; it does not create an artificial beginning, line boundary or word boundary.

For text `abcdef` and search start rune index 3:

| Pattern | Match |
|---|---|
| `def` | Yes |
| `^def` | No |
| `\Adef` | No |
| `def$` | Yes |
| `\bdef` | No |

**§ 5.8(2)** A `StringView` supplied as text is its own match domain; the same examples all match a view containing only `def`. Its public positions and boundaries are relative to that view, not to the underlying owner's full text. Repeated searching must not create artificial boundaries.

**Rationale.** Offsets and text slicing are different operations. Preserving the original domain during repeated searching keeps assertions meaningful and consistent.

**Diagnostics.** Explain this distinction in search API documentation and relevant diagnostics. Do not classify a valid pattern with an unsuccessful assertion as an invalid pattern.

### § 5.9 Flag syntax inside character classes

**§ 5.9(1)** Character classes inherit the flags active at their lexical location; flag declarations do not exist inside class grammar. Characters forming flag-like syntax inside a class are interpreted under the class grammar, not as a directive.

| Pattern | Meaning |
|---|---|
| `(?i)[a-z]` | Case-insensitive range |
| `(?i:[a-z])` | Locally case-insensitive range |
| `(?a:\w)` | ASCII word characters |
| `[(?i:a-z)]` | Literal class characters and range `a-z`, not a flag change |
| `(?x)[a b#]` | Space and `#` remain literal |

**Rationale.** A class is a separate syntactic context, not a flag scope. This preserves a simple set grammar and avoids flag changes in the middle of set operations.

**Diagnostics.** Do not reject valid literal class contents merely because they resemble a directive. Explain how to scope flags around a class when giving an applicable correction.

### § 5.10 Quantification of assertions and flag directives

**§ 5.10(1)** Anchors, word-boundary assertions and standalone flag declarations may not be quantified directly. Groups remain quantifiable even if their contents can match without consuming a scalar (§ 3.3, § 3.8, § 6.8).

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

**Diagnostics.** Identify the non-quantifiable construct and the quantifier; explain why a flag declaration is not a match expression. A group-based alternative may be offered when it expresses the intended operation, but not applied automatically.

---

## § 6 Groups, captures and match priority

### § 6.1 Capture numbering

**§ 6.1(1)** Group 0 denotes the entire match. Capturing groups, including named groups, receive indexes starting at 1 in the lexical order of their opening parentheses. Non-capturing groups and flag groups receive no capture index. Group identity is fixed at compilation and is independent of match path and repetition count.

Pattern: `((?<year>\d{4})-(\d{2}))-(\d{2})`, text: `2026-12-02`.

| Index | Name | Captured text |
|---:|---|---|
| 0 | — | `2026-12-02` |
| 1 | — | `2026-12` |
| 2 | `year` | `2026` |
| 3 | — | `12` |
| 4 | — | `02` |

**Rationale.** Static identities make capture references analyzable and stable across alternative branches and repeated groups.

**Diagnostics.** For statically known patterns and references, expose the capture layout and diagnose references to nonexistent groups where applicable. §§ 9.7 and 9.8 define the runtime lookup errors.

### § 6.2 Named capture groups

**§ 6.2(1)** `(?<name>...)` is the canonical named capture syntax. Names follow Sec's existing identifier rules, including Unicode identifiers, and are case-sensitive independently of `i`. Each capture name identifies exactly one group in the entire compiled pattern; duplicate names are forbidden even in distinct alternatives. Every named group also has its § 6.1 numeric index.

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

**Diagnostics.** Report an invalid or missing name precisely. For a duplicate, reference both the duplicate and original group locations. For unsupported named-group notation, show the canonical spelling. Apply the existing Sec identifier restrictions (§ 12.13); there is no second identifier grammar.

### § 6.3 Absent versus empty captures

**§ 6.3(1)** A group's participation is distinct from its capture length. Individual captures use `Option[RegexMatch]`: `None` means no capture participated on the selected path; `Some(capture)` means a capture exists, including a zero-length interval. Group 0 always exists for a successful match. §§ 9.6–9.7 define the declarations and access operations.

Pattern: `(a)?(b*)` (whole-value matches).

| Text | Group 1 | Group 2 |
|---|---|---|
| `abbb` | `Some("a")` | `Some("bbb")` |
| `bbb` | `None` | `Some("bbb")` |
| `a` | `Some("a")` | `Some("")` |
| Empty | `None` | `Some("")` |

The `Some("...")` notation in these tables abbreviates a `Capture` identifying the indicated text, not an actual `Option[string]` API.

**Rationale.** Absence is not an empty value. Sec's `Option` makes that distinction explicit and avoids sentinel values or guessing.

**Diagnostics.** Documentation and tooling shall distinguish absence, a valid empty capture, and invalid group references; §§ 9.7 and 9.8 define lookup errors.

### § 6.4 Last capture, no capture history

**§ 6.4(1)** When a group participates multiple times, its exposed capture is the most recent successful capture on the selected match path. Abandoned paths do not affect results. Capture history is not part of Sec 0.1.

| Pattern | Text | Capture |
|---|---|---|
| `(?<digit>\d)+` | `12345` | `digit` = `5` |
| `(?<digits>\d+)` | `12345` | `digits` = `12345` |

**Rationale.** A fixed set of capture slots avoids memory growing with repetition count and keeps each group's result type consistent. A future explicit capture-history facility could have independent resource requirements.

**Diagnostics.** Explain the difference between quantifying a capture and capturing a quantified expression. Repeated captures are valid; they must not be treated as syntax errors.

### § 6.5 Preserve captures across nonparticipating repetitions

**§ 6.5(1)** A successful new capture replaces its previous value. Nonparticipation during a subsequent repetition leaves an earlier successful capture unchanged. Only captures on the ultimately selected match path count.

Pattern: `(a(b)?)+`, text: `aba`.

| Group | First repetition | Second repetition | Final capture |
|---:|---|---|---|
| 0 | — | — | `aba` |
| 1 | `ab` | `a` | `a` |
| 2 | `b` | Absent | `b` |

**Rationale.** Nonparticipation is not a capture event. Clearing the slot would contradict the last-successful-capture rule and introduce engine-dependent behavior.

**Diagnostics.** Explain this rule in capture documentation and tests; no diagnostic is required merely because a repeated subgroup is absent in a later iteration.

### § 6.6 Full-match eligibility before priority

**§ 6.6(1)** Whole-value matching requires a path consuming the entire supplied text. Only eligible paths compete under leftmost-first priority. It is not equivalent to a normal first-substring search followed by testing the returned length.

| Pattern | Text | Full match |
|---|---|---|
| `a\|ab` | `ab` | Yes, `ab` (ordinary search would select `a`) |
| `a+?` | `aaa` | Yes |
| `a*?` | `aaa` | Yes |
| `a\|b` | `ab` | No |

**Rationale.** A successful alternative or lazy repetition may need to consume additional input to satisfy the whole-value condition. Prematurely selecting a substring would invalidate legitimate type-contract values.

**Diagnostics.** Distinguish search semantics from whole-value contract validation. CTE and runtime conformance must cover these examples; do not report a contract violation based on a failed post-search length check.

### § 6.7 Priority among eligible matching paths

**§ 6.7(1)** The selected match must satisfy the complete pattern and operation-specific conditions. Among eligible paths, the earliest start position wins; at that position, ordered alternatives and greedy/lazy decisions determine priority according to the pattern's structure. An initially preferred branch that cannot complete the match does not win.

| Pattern | Text | Selected result |
|---|---|---|
| `a\|ab` | `ab` | `a` |
| `ab\|a` | `ab` | `ab` |
| `(a\|ab)c` | `abc` | `abc` |
| `(ab\|a)b` | `ab` | `ab`, group 1 = `a` |
| `(a+)(a+)` | `aaaa` | Group 1 = `aaa`, group 2 = `a` |
| `(a+?)(a+)` | `aaaa` | Group 1 = `a`, group 2 = `aaa` |

**§ 6.7(2)** Optimization may not change observable match selection, including capture participation, positions and text. Alternatives must not be reordered merely for speed when doing so changes results.

**Rationale.** Priority defines observable semantics, not an engine algorithm. Successful paths may be evaluated with any conforming implementation without requiring unbounded backtracking.

**Diagnostics.** Document and explain leftmost-first and continuation eligibility rather than promising longest-match behavior. Conformance tests must detect changes to selected captures even when match existence is unchanged.

### § 6.8 Zero-length repetitions and captures

**§ 6.8(1)** A repetition consuming no scalar may not be followed by another repetition at the same position unless the quantifier's minimum count requires it. Empty captures on the selected path are recorded normally. Greedy/lazy priority still applies. An engine shall never repeat indefinitely without progress.

| Pattern | Text | Group 1 on full match |
|---|---|---|
| `()*` | Empty | `Some("")` |
| `()*?` | Empty | `None` |
| `(){3}` | Empty | `Some("")` |
| `(a?)*` | `aaa` | `Some("")` |
| `(a?)*?` | `aaa` | `Some("a")` |

**Rationale.** The termination safeguard must not make capture results depend on a particular engine's internal loop detection. Required minimum repetitions and optional repetitions must be distinguished.

**Diagnostics.** These examples are valid, not errors. Document the termination rule and verify exact captures across engines. Separate zero-width progress between distinct searches (§§ 10.1–10.3) from internal repetition progress (§ 6.8).

### § 6.9 Capture positions and half-open intervals

**§ 6.9(1)** Capture intervals are `[Start, End)`: `Start` is inclusive, `End` exclusive, and length is `End - Start`. Positions are rune indexes relative to the beginning of the supplied match domain (§ 5.8), never relative to the search offset. Empty captures have equal endpoints. Internal byte offsets may be used but must not be exposed as rune indexes.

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

**Diagnostics.** Explicitly identify rune indexes rather than byte offsets in API and diagnostic text. §§ 9.6 and 9.15 define position types and out-of-range behavior.

### § 6.10 Selective collection of match information

**§ 6.10(1)** Match operations distinguish three information levels: Boolean (existence), Match (whole-match interval), and Captures (whole match and all capturing groups). The compiler and engine may omit capture recording if not requested. Type contracts require only whole-value existence and do not materialize captures; capture groups remain legal within contract patterns.

**§ 6.10(2)** The information level must not alter pattern semantics or match selection. §§ 9.5–9.6 define the operations.

**Rationale.** Avoid paying for unrequested results, especially in frequently checked contracts and resource-constrained systems, while maintaining a single language semantics.

**Diagnostics.** Do not reject captures in a contract on the grounds that its result is Boolean. API documentation shall distinguish the result levels and their resource implications. Conformance must check that a cheaper information level does not produce different match existence or intervals.

---

## § 7 Algorithms, safety and resources

### § 7.1 Algorithm-independent matching

**§ 7.1(1)** No particular matching algorithm is mandated. Thompson NFA, DFA, lazy DFA, tagged NFA, bit-parallel methods, bounded backtracking with a verified complexity guarantee, and hybrids are permitted. Unbounded backtracking that violates the complexity guarantee is not permitted.

**§ 7.1(2)** Implementations may choose an algorithm based on pattern, requested information and target, and may switch algorithms during matching. All paths, including switching overhead, must satisfy the complexity guarantee and produce identical semantic results, including match priority, captures and whole-value acceptance.

**Rationale.** Different patterns and targets benefit from different techniques; literal searches need not use a general engine. The guarantee, not the name of the technique, determines admissibility.

**Diagnostics.** Algorithm selection is not an observable language feature. A limitation of one algorithm must not silently alter accepted values. Report unsupported target capability or resource exhaustion under §§ 2.10 and 7.5 instead.

### § 7.2 Formal single-operation time bound

**§ 7.2(1)** The maximum asymptotic time complexity for an individual matching or search operation is `O(m * (n + 1))`. Here `m` measures the pattern's semantic representation, including repetition and character-class costs, and `n` is the number of input Unicode scalars. This refines § 2.3 and includes empty input. For a fixed compiled pattern, the bound is linear in input length plus constant overhead.

**§ 7.2(2)** The bound includes locating a valid start, alternatives, greedy/lazy priority, requested captures, assertions and algorithm-switching overhead. The implementation cannot claim compliance by omitting expensive internal stages from the measurement.

**§ 7.2(3)** Pattern compilation and operations producing multiple matches or materialized output have separate resource/complexity requirements (§ 7.4 and §§ 10.1–10.4). The metric for `m` is defined by §§ 13.1–13.3 and does not depend on `n`.

**Rationale.** The cost that matters is the entire single operation, not a chosen internal matching step. Adding one to the input length handles empty strings without an artificial zero-cost requirement.

**Diagnostics.** A valid nested pattern is not an invalid pattern simply because a nonconforming engine would execute it slowly. Resource-limit errors remain distinct from grammatical or matching failures. State the single-operation guarantee accurately in API documentation.

### § 7.3 Workspace independent of input length

**§ 7.3(1)** For a fixed compiled pattern, matcher workspace is independent of input length: `O(f(m))`. Memory may depend on the pattern and capture count; captures store positions rather than copies of matched text. DFA caches and other optimizations have bounded size. Matching recursion depth must not grow with input length.

**§ 7.3(2)** This is a workspace bound, not a bound on the caller's input storage or explicitly requested aggregate/materialized results. A strict `O(m)` space bound is not imposed; bounded caches may be useful.

**Rationale.** A large text must not require proportionally larger temporary matching storage. This enables use on resource-constrained targets without ruling out bounded optimization structures.

**Diagnostics.** Explain workspace requirements separately from result allocation. An inability to satisfy the workspace limit is a resource failure, not a no-match result. Verify the bound using workspace instrumentation, not merely observed process memory.

### § 7.4 Resource-bounded pattern compilation

**§ 7.4(1)** Pattern compilation must have controllable, configurable resource limits for time, memory and internal representation size. A valid but excessively costly pattern is distinct from a malformed pattern. Overflow while processing repetition counts or calculating representation size may not produce a corrupted or incorrectly accepted pattern.

**§ 7.4(2)** Compilation failure must not publish a partially usable compiled pattern. Compact repetition or class representations are permitted. No separate asymptotic time bound for pattern compilation is mandated for Sec 0.1.

**§ 7.4(3)** CTE and runtime obey the same safety and semantic rules, though their configured resource budgets may differ. CTE additionally follows § 7.9.

**Rationale.** A hostile or simply large pattern can exhaust resources before any match occurs. Resource controls and transactional publication protect callers while permitting expensive optional optimizations.

**Diagnostics.** Distinguish syntax, unsupported constructs, arithmetic/representation limits and exhausted configured resources. Identify the exceeded resource and relevant pattern region when available; suggest a suitable larger budget or reformulation without claiming the original pattern is invalid.

### § 7.5 Configurable matching budgets

**§ 7.5(1)** Matching operations may be subject to configurable workspace, execution-work, optional elapsed-time and result-size/count budgets. Exhaustion produces a typed failure, not a successful no-match result. An aborted operation may not expose an incomplete result as successful.

**§ 7.5(2)** A portable work-budget guarantee shall not be defined by one engine's internal instruction count or state transitions. Time limits affect completion, not the language's matching semantics. CTE budget failure establishes neither contract success nor contract violation.

**Rationale.** Linear time for a fixed pattern does not imply a suitable absolute cost for every application, platform or input. Applications must be able to choose resource policies appropriate to their use case.

**Diagnostics.** Identify the exhausted budget where possible and distinguish it from cancellation, invalid pattern and a genuine no-match outcome. § 9.10 and §§ 9.26–9.29 define the limit types and error variants.

### § 7.6 Allocation-free matching with preallocated workspace

**§ 7.6(1)** Pattern compilation, matching and result materialization are separate resource phases. Compilation may allocate; result materialization may allocate according to the requested result. A compiled pattern can be reused without recompilation.

**§ 7.6(2)** An allocation-free matching path using caller-provided, preallocated workspace must be available. The operation must not perform hidden dynamic heap allocation when that path has been selected. Insufficient workspace is reported explicitly. Allocating convenience operations remain permissible.

**Rationale.** Real-time and bare-metal callers may forbid dynamic allocation. Separating setup, workspace and result construction enables predictable matching without imposing the restriction on every convenience API.

**Diagnostics.** Clearly distinguish allocating and non-allocating operations; report insufficient workspace rather than falling back to hidden heap allocation. §§ 8.2–8.3 and §§ 9.22–9.25 define workspace sizing, provisioning and ownership.

### § 7.7 Failure isolation and reuse

**§ 7.7(1)** A matching resource failure leaves the compiled pattern valid and reusable, leaves the input unchanged and leaves workspace reusable without a manual reset. Temporary resources are released under Sec's ordinary destruction rules. Aborted matching state must not influence subsequent operations.

**§ 7.7(2)** A caller may retry using a larger budget. The resource failure is scoped to the operation, not treated as corruption of the compiled pattern. § 7.8 applies the same reuse guarantees to cancellation.

**Rationale.** Predictable recovery and deterministic destruction prevent a temporary resource shortage from invalidating long-lived pattern objects or contaminating later results.

**Diagnostics.** Explain that the operation failed and that its valid pattern/workspace may be reused. Conformance must exercise success, forced failure and retry on reused state. Exact concurrency guarantees are not implied by sequential reuse.

### § 7.8 Cancellation integration

**§ 7.8(1)** Longer pattern compilation and matching operations shall be capable of integration with Sec's existing cancellation model. No independent regex cancellation mechanism is introduced. Cancellation is not no-match and follows § 7.7 failure-isolation guarantees.

**§ 7.8(2)** Cancellation checking must not degrade the asymptotic matching bound. Context-independent operations, including allocation-free matching paths, may also be offered without requiring cancellation support. Ordinary contract validation must not incur mandatory unnecessary cancellation machinery.

**Rationale.** Long-running operations should cooperate with the application's existing shutdown and task-control infrastructure, without creating an unrelated model or forcing it upon all small operations.

**Diagnostics.** Distinguish cancellation from no-match and resource-budget exhaustion; do not report a cancelled contract evaluation as a violated contract. Cancellation, effect and error behavior follow the cancellation rulebooks.

### § 7.9 Reproducible CTE resource accounting

**§ 7.9(1)** CTE uses deterministic work and memory budgets for a given compiler version and configuration. Processor speed or temporary load may not determine whether a regex contract is semantically satisfied. An external time limit may abort compilation but cannot yield a semantic match outcome.

**§ 7.9(2)** Exceeded CTE budget is diagnosed separately from a contract violation. Where possible, identify the exhausted resource and a way to resolve it. Failure to establish the value's validity does not establish that the value is invalid (nor that it is valid).

**Rationale.** Reproducible semantic evaluation distinguishes proof failure due to resource limits from a proven false condition. Host performance is not part of the type's meaning.

**Diagnostics.** Explicitly state that evaluation could not complete, identify its budget and source context, and do not issue a misleading mismatch diagnosis. The compile-time evaluation rulebook owns the general evaluation policy.

### § 7.10 Verification of complexity and security guarantees

**§ 7.10(1)** Complexity claims must have algorithmic justification and be verified through tests. Timing measurements alone are insufficient. Tests must exercise intentionally difficult patterns and untrusted inputs; work and memory consumption must be measurable independently of elapsed time. Optimizations may not weaken normative guarantees.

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

**§ 7.10(2)** The guarantees apply equally to patterns and text originating from untrusted sources. Tests support, but do not replace, the algorithmic argument. §§ 13.5 and 13.15–13.16 define conformance.

**Rationale.** Predictable cost and resource safety must be verifiable implementation properties, not aspirational claims or benchmarks restricted to friendly inputs.

**Diagnostics.** Verification failures are compiler/library implementation defects, not user pattern errors. Conformance reports should separate semantic divergence, complexity regressions, resource-limit misclassification and unexpected allocation.

---

## § 8 Compiled patterns, ownership and memory

### § 8.1 Ownership model of compiled patterns

**§ 8.1(1)** A dynamically compiled pattern is an owning, immutable object. It owns its compiled representation, follows ordinary Sec move semantics, cannot be implicitly copied, and releases its resources through ordinary deterministic destruction. A compiled pattern must not retain a borrowed reference to the source pattern string. Explicit copying and static storage are governed by § 8.6 and § 8.7 respectively.

**§ 8.1(2)** Matching uses read-only access (`ref`) to the compiled pattern. Multiple concurrent matches may use the same immutable pattern through legal read-only references, provided each operation has its own exclusive mutable workspace and all ordinary Sec lifetime, borrowing and concurrency requirements are satisfied.

| Conceptual object | Responsibility |
|---|---|
| `Pattern` | Owns the immutable dynamically compiled representation; static representation is handled by § 8.7. |
| `Workspace` | Owns or borrows mutable matching workspace. |
| `Match` | Represents the result of a match, independently of the engine's workspace. |

**Rationale.** Separating the immutable pattern from mutable execution state enables reuse, concurrent execution and allocation-free matching without introducing hidden reference counting or locking. The normal Sec ownership model suffices.

**Diagnostics.** Explain invalid implicit copies, use after move and borrow-lifetime violations using canonical Sec diagnostics. Distinguish sharing the immutable pattern from sharing mutable workspace. Do not promise unrestricted cross-task reference transfer independently of existing concurrency rules.

### § 8.2 Workspace ownership

**§ 8.2(1)** Workspace supports both owning and borrowing forms. The owning form acquires storage when constructed and releases it on destruction. The borrowing form uses existing storage supplied through exclusive mutable access and cannot outlive that storage.

**§ 8.2(2)** A workspace is reusable between operations. Matching requires exclusive mutable access; simultaneous matches require separate workspaces. Borrowed storage must never be silently grown through heap allocation. Insufficient workspace is reported as a typed failure rather than a no-match result or a hidden allocation.

**Rationale.** Ordinary ownership and borrowing provide memory safety and prevent conflicting mutable access. The caller can choose heap, stack, static or other supported storage without a separate regex-specific memory model.

**Diagnostics.** Explain overlapping mutable borrows and invalid lifetimes through established Sec rules. For insufficient capacity, identify the workspace requirement where available and suggest provisioning sufficient compatible storage.

### § 8.3 Pattern-independent reusable workspace

**§ 8.3(1)** A workspace is not permanently bound to one compiled pattern. It may be reused with any pattern for which its capacity and other memory requirements are satisfied.

**§ 8.3(2)** A compiled pattern's workspace requirements shall be queryable without performing a match. Requirements may depend on the requested information level (§ 6.10), including whether captures are requested. Compatibility is checked before matching starts; inadequate capacity is a typed failure.

**§ 8.3(3)** After an operation ends, the workspace shall not retain references to previously used patterns or input. This also applies after failure under § 7.7.

**Example.** An application using one hundred patterns sequentially may reserve one workspace meeting the requirements of every pattern instead of reserving one hundred separate workspaces. Concurrent operations still require distinct workspaces.

**Rationale.** Reuse avoids unnecessary allocations and permits callers on small targets to provision scratch storage in advance.

**Diagnostics.** Distinguish workspace incompatibility from malformed patterns and true no-match. Report required versus supplied capacity or other relevant memory requirements where available. Exact size/alignment types and query signatures are not decided.

### § 8.4 Position-based matching results

**§ 8.4(1)** The fundamental match result contains positions, not copies of matched text and not references into the input, pattern or matching workspace. An owning result owns its position data; caller-provided result storage is the separate borrowing form of § 8.5.

**§ 8.4(2)** Positions follow § 6.9: half-open rune-index intervals relative to the original match domain. The workspace may be reused immediately after matching completes. Matched text can be extracted from the original input as a borrowed `StringView`; copying it is an explicit operation.

**§ 8.4(3)** A position-based result does not itself establish the identity or unchanged contents of the original text. The caller is responsible for using positions with the correct, unchanged text. Ordinary bounds and borrowing rules still apply when accessing that text.

**Example.** A match covering the two scalars `å😀` in `Aå😀B` records `[1, 3)`. It need not keep either the string or the compiled pattern alive. Extraction from the original text is separate.

**Rationale.** Position-based results avoid copying and unnecessary lifetime dependencies, while remaining independent of the internal engine and scratch storage.

**Diagnostics.** Document that positions are rune indexes, not byte offsets, and that equal-length unrelated text is not necessarily the original match domain. Do not promise detection of arbitrary wrong-source reuse when the result contains no source identity. Apply normal bounds and lifetime diagnostics to text extraction.

### § 8.5 Owning and preallocated capture storage

**§ 8.5(1)** Capture results support an owning storage form and a caller-provided preallocated storage form. The number of capturing groups is known at pattern compilation and is queryable. Each capture requires only participation state and positions (§ 6.3, § 6.9); group zero represents the whole match (§ 6.1).

**§ 8.5(2)** Result storage is separate from matching workspace. Insufficient result capacity is a typed error. Results using caller-provided storage obey ordinary Sec borrowing rules; they may depend on that storage, but not on the original input, pattern or matching workspace. Boolean and whole-match-only operations require no separate capture storage.

**Rationale.** Full capture functionality must be available along the allocation-free execution path established by § 7.6. Requiring dynamic result allocation would otherwise defeat this guarantee for callers who need captures.

**Diagnostics.** Distinguish insufficient result storage from insufficient matching workspace. Explain required capacity, when known, and the lifetime of the borrowed result storage. The public group count excludes group zero; result buffers include it (§§ 9.8 and 9.22).

### § 8.6 Explicit copying of compiled patterns

**§ 8.6(1)** Implicit copying is prohibited. Ordinary moves transfer ownership. Explicit `.Copy()` creates a self-contained owning copy, with an independent lifetime. Copying is fallible because allocation may be required.

**§ 8.6(2)** Copying preserves flags, group identities and all semantic properties. It does not require recompiling the source regex. It introduces no hidden reference counting or shared ownership. Normal read-only borrowing is sufficient for ordinary concurrent matching.

**Rationale.** An explicit independent copy allows separate ownership and lifetimes where necessary, such as transferring ownership to different tasks, while avoiding unnecessary copying in ordinary use.

**Diagnostics.** Explain why an implicit copy is invalid and suggest a legal move, read-only borrow or explicit fallible copy as appropriate. Verify that destroying either independent copy does not invalidate the other.

### § 8.7 Statically compiled patterns

**§ 8.7(1)** Patterns may be compiled during Sec program compilation and placed in read-only static storage in the target program. Such patterns require neither runtime pattern compilation nor dynamic allocation for their representation. They are accessible through read-only references and have the same matching semantics as dynamically compiled patterns.

**§ 8.7(2)** The compiler is responsible for target-compatible static representation. Retaining the source pattern string is not required. Static patterns are not owning heap objects and must not be destroyed or freed as such. This is a distinction between storage/lifetime forms, not between regex dialects.

**§ 8.7(3)** Type contracts use the existing `regex` contract syntax directly. The compiler validates and precompiles the pattern; the programmer does not call `regex.Compile()` or import a regex package merely to declare a regex type contract.

```sec
type ProductCode string regex "[A-Z]{3}[0-9]{5}"
```

**§ 8.7(4)** Static pattern storage does not by itself guarantee allocation-free matching or result materialization. Those are governed by § 6.10, § 7.6 and § 8.5.

**Rationale.** Static compilation can eliminate the runtime pattern compiler from programs that only need precompiled patterns, particularly embedded and bare-metal applications. Read-only storage avoids unnecessary startup work and allocation while preserving contract semantics.

**Diagnostics.** Report invalid constant patterns at their source location and distinguish target representation/capacity limitations from invalid syntax. Do not require runtime compilation, a library import or a library call for a regex contract. Verify target-compatible static data and absence of destruction of static pattern storage.

### § 8.8 Opaque compiled representation and portability

**§ 8.8(1)** The compiled representation is opaque, with no guaranteed public binary layout. It may differ between target platforms and compiler versions. Static representations are produced for the selected target.

**§ 8.8(2)** Direct copying of the in-memory representation is not a supported serialization mechanism. Portable storage uses the source pattern, relevant initial flags and the regex dialect version. This describes the information to preserve; it defines no serialization format or API. A portable compiled-pattern format is deferred beyond Sec 0.1.

**Rationale.** Implementation freedom, portability and future optimization require avoiding a permanent public ABI for engine-private structures.

**Diagnostics.** Do not advertise raw internal bytes as a portable representation. Explain version or target incompatibility when relevant. Explicitly distinguish `.Copy()` from byte-wise serialization and reconstruction. This section defines no serialization interface.

### § 8.9 Full immutability and execution-state separation

**§ 8.9(1)** The compiled pattern is fully immutable, including internally. Matching may not mutate it, lazily initialize its structures, update internal statistics or employ internal locks to enable concurrent pattern sharing.

**§ 8.9(2)** Mutable matching state, including lazy DFA caches and other mutable optimization structures, belongs to the workspace rather than the compiled pattern. Separate workspaces allow concurrent tasks or threads to match against the same immutable pattern through valid read-only references under ordinary Sec borrowing and lifetime rules.

**Rationale.** Actual immutability, rather than a merely read-only public API, allows read-only static storage, eliminates internal synchronization for pattern sharing, and improves predictability while still permitting mutable per-operation optimizations.

**Diagnostics.** Conflicting workspace access is a borrowing or concurrency issue, not a reason to require mutable access to the pattern. Hidden mutation of a pattern, unexpected synchronization for its sharing or a write to read-only pattern storage is an implementation defect. Verify read-only storage and independent concurrent operations with distinct workspaces.

### § 8.10 Equality and identity of compiled patterns

**§ 8.10(1)** The compiled pattern type does not provide `==` or `!=` in Sec 0.1. No general compiled-pattern hash function is required. Its internal representation never defines public equality.

**§ 8.10(2)** The programmer may use the original pattern string and initial flags as a cache key within a fixed dialect version. For persistent or cross-version storage, § 8.8 additionally requires retaining the relevant dialect-version information. No canonical cache-key type or hashing API is introduced.

| Candidate notion of equality | Reason not to adopt as public pattern equality |
|---|---|
| Representation equality | Depends on private engine and target details. |
| Source equality | Source text need not be retained; different source text can express equivalent behavior. |
| Language equality | Accepting the same whole strings does not establish identical search, priority or captures. |
| Full behavioral equality | No simple, generally cheap public contract has been established. |

**Example.** `a+` and `aa*` accept the same set of whole strings, but the absence of a public pattern equality operator means this observation does not define `Pattern == Pattern`.

**Rationale.** The possible definitions of equality differ materially, and requiring one would risk expensive or misleading semantics as well as constraining opaque representation choices. The programmer can select a source-based identity policy when needed.

**Diagnostics.** An attempted built-in `==` or `!=` on compiled patterns should explain that the type has no such comparison. Suggest source-and-flag keys when the programmer wants cache identity, not as a proof of semantic equivalence. Do not invent a hash or semantic-equivalence API.

---

## § 9 Public core API and the library boundary

**§ 9(1)** Declaration fragments in this chapter give the public surface. Private
representations, visibility and effect annotations, the overload set and lifetime
spelling follow the ordinary rules for Sec declarations.

### § 9.1 Language/core versus standard library

**§ 9.1(1)** The canonical regex dialect and basic regex functionality belong to the language/core/runtime. Compiler support for static patterns, contract validation and compile-time evaluation uses this same facility. Ordinary dynamic compilation, matching, searching, captures and workspace support are fundamental operations, not dependent on importing a standard-library regex package.

**§ 9.1(2)** Extensions and convenience operations that can be built on the fundamental facilities belong in libraries. Predefined patterns in particular (such as e-mail addresses or personal identity number formats) are library concerns. Split/replace and higher-level convenience APIs should not duplicate the fundamental matching interface. This rulebook defines no standard-library module or API.

**§ 9.1(3)** Standard-library packages have their own rulebooks. This rulebook governs the language and core facility only.

**Rationale.** Contracts and CTE must have canonical semantics regardless of whether an optional library is present. Avoid multiple competing APIs and keep the standard library independently governed.

**Diagnostics.** Do not require a regex package import to declare a regex type contract; do not advise a duplicate library compilation call when the core operation suffices. Distinguish unsupported language constructs from features of independent packages.

### § 9.2 Dynamic compilation and linkage

**§ 9.2(1)** Dynamic regex compilation is part of the core facility. The language permits runtime patterns as well as static precompiled patterns. A program that only needs statically compiled patterns does not inherently need to link the runtime regex compiler; the implementation may omit unused runtime compilation machinery.

**Rationale.** Maintain general-purpose dynamic use without imposing needless runtime code on embedded or contract-only programs.

**Diagnostics.** Distinguish a dynamic compilation failure from static pattern validation. Verify that static-only programs need not include a runtime parser or compiler when the target and linkage allow it.

### § 9.3 Fundamental public type inventory

**§ 9.3(1)** The canonical public names now include:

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
| `RegexPatternError` | Invalid pattern detail; see § 9.16 |
| `RegexCompileError` | Dynamic pattern compilation failure |
| `RegexMatchError` | Search/matching failure |

There is no separate `RegexCapture` type; a capture is a `RegexMatch` inside an `Option` (§ 9.6). Use these canonical names rather than parallel synonyms.

**Rationale.** Explicit types and one canonical representation per concept avoid ambiguity and duplicate APIs.

**Diagnostics.** Identify the specific type or information level expected; no separate capture-interval type is required.

### § 9.4 Explicit construction

**§ 9.4(1)** Dynamic construction uses ordinary fallible `init` semantics rather than a separate public Compile or New function. Call forms:

```sec
let pattern := try Regex("[A-Z]+")
let configured := try Regex("[A-Z]+", options)
let empty := try Regex("")
```

The constructor result is `Result[Regex, RegexCompileError]` (§ 9.16). There is no parameterless constructor for an uncompiled pattern. An empty pattern is valid and must be requested explicitly. The compiler may precompile a pattern as appropriate; materialization does not change the meaning of the program.

**Rationale.** A constructed regex must be a usable pattern, with no uninitialized public state. Ordinary construction conventions suffice.

**Diagnostics.** Distinguish omission of a required pattern from a valid empty pattern, and malformed pattern from allocation/resource failure.

### § 9.5 Fundamental matching operations

**§ 9.5(1)** Results distinguish normal no-match from typed failure:

| Operation | Return type | Domain |
|---|---|---|
| `IsMatch` | `Result[bool, RegexMatchError]` | Search |
| `IsFullMatch` | `Result[bool, RegexMatchError]` | Entire domain |
| `Find` | `Result[Option[RegexMatch], RegexMatchError]` | Search |
| `Captures` | `Result[Option[RegexCaptures], RegexMatchError]` | Search |
| `CapturesFull` | `Result[Option[RegexCaptures], RegexMatchError]` | Entire domain |

**§ 9.5(2)** Accept both `string` and `StringView`, with explicit workspace overloads. Search offsets, options, context and caller-supplied result storage are refined in the following sections. Do not introduce redundant aliases or `FindFull`: for a successful full match the whole interval is already known. Boolean and interval-only operations do not require capture-buffer storage.

**Rationale.** Choose the required information level; a failed operation must not masquerade as an ordinary nonmatch.

**Diagnostics.** Distinguish search and full-match semantics, and `Ok(None)` from `Err(...)`. A capture result is not required merely to establish existence.

### § 9.6 A single interval type

**§ 9.6(1)** `RegexMatch` represents a half-open rune interval both for the complete match and for individual participating capturing groups. Its read-only public properties are `Start: uint`, `End: uint`, `Len: uint`, and `IsEmpty: bool`. Length is the difference of the endpoints; an empty interval has equal endpoints. A group that did not participate is represented by `None` of `Option[RegexMatch]`; a participating empty group is `Some` of a zero-length interval.

**Rationale.** The two roles have the same position semantics. A second interval type adds no useful distinction.

**Diagnostics.** Explain absence versus empty participation and use rune indexes, not byte offsets. The results contain no input identity; § 8.4 continues to apply.

### § 9.7 Capture result access

**§ 9.7(1)** `RegexCaptures.Match` is the whole-match interval (`RegexMatch`). `RegexCaptures.Len` is the number of capture slots, including slot zero. Indexed lookup is:

```sec
fn Get(index: uint) Result[Option[RegexMatch], IndexError]
```

An invalid index is an `IndexError`; a valid nonparticipating capture is `Ok(None)`. Slot zero always participates when a capture result exists.

**§ 9.7(2)** There is no duplicate named-group lookup on `RegexCaptures`. Name-to-index metadata belongs to the compiled pattern (§ 9.8); result storage remains positions only and does not retain a pattern.

**Rationale.** A caller must be able to distinguish an invalid group index from a valid but absent group; result ownership remains independent.

**Diagnostics.** Explain that slot zero is included in `Len`. Suggest resolving a name against the compiled pattern before indexed lookup; do not conflate an unknown name with an unmatched group.

### § 9.8 Compiled group metadata and flags

**§ 9.8(1)** `Regex.GroupCount: uint` counts explicit capture groups, excluding whole-match slot zero.

```sec
fn GroupIndex(name: string) Option[uint]
fn GroupName(index: uint) Result[Option[StringView], IndexError]
```

`GroupIndex` returns the number of the named group, if any. `GroupName` distinguishes a valid unnamed group from an invalid index; the returned name view borrows the compiled regex. § 12.24 defines the lookup of group zero.

**§ 9.8(2)** `Regex.Flags` exposes the initial flags, not a purported union of all lexically scoped inline flags.

**Rationale.** Keep compile-time metadata with the immutable compiled representation, and keep result storage independent. Region-specific inline flag states cannot be summarized as a single active set.

**Diagnostics.** Document the differing counts (`GroupCount` excludes zero, `Len` includes zero), and the name-view lifetime. Do not infer a local inline flag state from initial flags.

### § 9.9 Initial flag type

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

**§ 9.9(1)** All flags default to false. §§ 5.4–5.6 define the meanings and lexical behavior of inline flags. Options set the initial lexical state, not a separate mode system.

**Rationale.** A typed, named flag set is clear and avoids magic integer values or duplicate independently interpreted configuration.

**Diagnostics.** Explain the actual scope of ASCII mode and the distinct multiline/dot flags; honor inline scope, including scoped disabling.

### § 9.10 Shared resource limits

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

**§ 9.10(1)** Compilation and matching share this type rather than duplicate equivalent resource settings. See §§ 7.4–7.5 for the guarantees and §§ 9.26–9.29 for memory and timeout handling.

**Rationale.** Distinct resource dimensions serve different needs; one common typed configuration avoids duplication.

**Diagnostics.** Identify the exhausted resource instead of reporting a generic mismatch or invalid syntax.

### § 9.11 Phase-specific option types and optional limits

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

**§ 9.11(1)** For an optional resource limit, `None` denotes the documented default policy, not necessarily unlimited capacity. `Some(0)` is an explicit zero budget, not an alias for the default. § 9.29 defines nonpositive durations. Representation-size limits are specific to pattern compilation.

**Rationale.** Option expresses absence without overloading zero or inventing a sentinel. Compilation and matching configuration differ and should not produce a combined type with irrelevant settings.

**Diagnostics.** Make default limits visible in documentation; identify a deliberately zero budget rather than silently reverting to defaults.

### § 9.12 Workspace requirements and result modes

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

`RegexWorkspaceRequirements` is the value type exposing read-only `Size: uint` and `Alignment: uint` (§ 9.24). The query on `Regex` is:

```sec
fn WorkspaceRequirements(mode: RegexMatchMode) RegexWorkspaceRequirements
```

**§ 9.12(1)** The query is infallible and allocation-free. The requirements are independent of input length and exclude the separate caller-provided result buffer. They are sufficient for the selected information level.

**Rationale.** Callers can provision exact compatible workspace in advance; resource selection follows § 6.10 and § 8.3.

**Diagnostics.** Report mismatches against requirements for the requested information mode. Do not confuse result-buffer capacity with scratch memory.

### § 9.13 Owning and borrowed workspace construction

**§ 9.13(1)** `RegexWorkspace(requirements)` constructs owning storage, returning `Result[RegexWorkspace, AllocationError]`. The borrowing constructor accepts an exclusive mutable borrow of caller-provided buffer storage and a requirements value; § 9.14 defines its error. Use ordinary `init` and `free` conventions, not a separate New or Destroy API.

**§ 9.13(2)** Read-only workspace properties are `Capacity: uint`, `Alignment: uint` and `OwnsMemory: bool`. Neither storage form silently grows. Matching requires exclusive access and does not retain input or pattern after the call.

**Rationale.** Both memory provisioning models share one reusable abstraction, with explicit allocation and established borrow rules.

**Diagnostics.** Distinguish allocation failure from incompatible existing storage. Do not suggest hidden growth as recovery.

### § 9.14 Workspace error type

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

**§ 9.14(1)** Borrowed workspace creation returns `Result[RegexWorkspace, RegexWorkspaceError]`. The same type is embedded in `RegexMatchError.Workspace` for compatibility failures on reuse. No separate constructor-versus-match workspace error type.

**Rationale.** Both operations check the same memory compatibility concept. Typed required/available information supports actionable recovery.

**Diagnostics.** Report required versus available capacity and required alignment. A capacity or alignment failure is not a no-match or an allocation failure.

### § 9.15 Common resource-limit errors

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

**§ 9.15(1)** Compilation and matching reuse this error type. Representation-limit exhaustion belongs specifically to compilation (§ 9.16).

**Rationale.** Equivalent resource failures have equivalent meaning across phases; separate types would duplicate variants.

**Diagnostics.** Distinguish each limit and an unavailable time source; never convert these into no-match or an invalid-pattern error.

### § 9.16 Dynamic compilation errors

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
    // Cancellation or an expired context deadline.
    Context(ContextError)
}
```

**§ 9.16(1)** `RegexPatternError` identifies the category and the decoded-pattern rune range; §§ 12.1–12.6 define its declaration and categories. A valid but excessively costly pattern is not necessarily invalid.

**§ 9.16(2)** Compilation and matching integrate with cancellation (§ 7.8). They reuse `ContextError` through the `Context(ContextError)` error variant and a constructor that takes an explicit `ref Context`. There is no regex-specific cancellation mechanism.

**Rationale.** Compile-time pattern errors, resource limits and allocation have different causes; the same typed boundary supports runtime and diagnostic integration.

**Diagnostics.** Identify the pattern region and failure category where available, including the distinction between syntactically valid patterns and resource exhaustion.

### § 9.17 Search start separate from options

**§ 9.17(1)** Search operations `IsMatch`, `Find` and `Captures` may accept an explicit start index as a separate parameter. Do not duplicate it inside `RegexMatchOptions`. Full-domain operations have no search offset. The index is rune-based and does not change the anchor/boundary domain (§ 5.8).

**Rationale.** A location is a semantic argument of searching rather than a generic resource option, and a start offset is not meaningful for full matching.

**Diagnostics.** Distinguish out-of-domain search positions from no match. Explain that a view creates its own domain whereas a search offset does not.

### § 9.18 Match error type and cancellation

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

**§ 9.18(1)** Context-aware matching overloads accept an explicit `ref Context`. Ordinary operations do not require a task, thread or implicit lexical context. Reuse existing Sec context/cancellation semantics; `ContextError.Cancelled` and `ContextError.DeadlineExceeded` remain distinct from the operation's own timeout. Terminal task cancellation is governed separately by Sec's existing rules and is not converted into an ordinary regex failure.

**Rationale.** Preserve canonical cancellation behavior without adding an independent cancellation mechanism or obligatory context overhead.

**Diagnostics.** Distinguish context deadline, requested context cancellation, operation timeout, workspace error, allocation error, invalid index and genuine nonmatch. Never diagnose a canceled validation as a proven mismatch.

### § 9.19 One capture result type, two storage forms

**§ 9.19(1)** `RegexCaptures` supports an owning form and a borrowed form backed by a caller-provided result buffer. Required capacity in slots is `Regex.GroupCount + 1` (including whole-match slot zero). Borrowed results never implicitly grow. Keep result-storage capacity separate from matching workspace.

**§ 9.19(2)** Ordinary borrowing and lifetime rules govern a borrowed result, independently of the input, pattern and workspace. The exclusive borrow that protects a published borrowed result cannot be violated by reuse of the backing storage; the workspace itself can be reused after the operation.

**Rationale.** One public result abstraction avoids API duplication while allowing full captures without allocating.

**Diagnostics.** Report insufficient capture capacity separately from scratch capacity; distinguish the result-buffer lifetime from input and workspace lifetime.

### § 9.20 Transactional result publication

**§ 9.20(1)** An operation using caller-provided result storage writes the required slots only on successful match publication. No match or failure (including cancellation before publication) leaves the result buffer unchanged. Excess capacity beyond the required slots remains unchanged.

**§ 9.20(2)** The workspace may hold temporary candidate captures. Only after a successful operation is ready to publish are the final positions committed to the result storage. This is a semantic transactional requirement, not a requirement for specific internal code or machine-level atomic writes.

**Rationale.** A failed operation must not destroy previous caller data or leave a partially useful capture result behind.

**Diagnostics.** Do not claim a match result was published when the operation failed. Verify success, no match, budget failure, cancellation and repeated reuse of prepopulated result buffers.

### § 9.21 Typed caller-provided capture storage

**§ 9.21(1)** Result storage is a typed sequence of `Option[RegexMatch]` slots (including index zero), not an opaque byte buffer. The operation takes exclusive mutable access to the caller's typed storage. Use the existing Sec slice/borrow spelling when writing the final signatures; illustrative call:

```sec
let captures := try pattern.Captures(text, ref mut workspace, ref mut buffer)
```

**§ 9.21(2)** Insufficient capture capacity uses `RegexMatchError.InsufficientCaptureCapacity` with `Required: uint` and `Available: uint` measured in capture slots (§ 9.18's final union). No separate capture-capacity error type is needed.

**Rationale.** Typed storage expresses actual result values, avoids untyped layout/alignment handling for public captures, and separates result data from opaque scratch storage.

**Diagnostics.** Explain required slot count including group zero rather than reporting a number of raw bytes. Apply normal type and borrow diagnostics to the supplied buffer.

### § 9.22 Validate output capacity before matching

**§ 9.22(1)** Caller-provided capture capacity is validated before matching begins, even if the input would ultimately produce no match. A pattern with three explicit groups requires four slots; providing three gives `InsufficientCaptureCapacity` independently of the input's content. The buffer remains unchanged under § 9.20.

**Rationale.** Predictable requirements, early detection of programming errors independent of test data, avoidance of needless matching work, and consistency with workspace validation.

**Diagnostics.** Report the required and available slot counts, not a no-match result. Test inadequate capacity on both matching and nonmatching inputs.

### § 9.23 Explicit independent copy of captures

```sec
fn Copy() Result[RegexCaptures, AllocationError]
```

**§ 9.23(1)** `RegexCaptures.Copy()` creates an independent owning copy regardless of whether the original owns or borrows its buffer. Only capture positions and participation state are copied, not input text or the compiled pattern. No duplicate `Clone()` or `ToOwned()` is required. Ordinary destruction and lifetime rules apply.

**Rationale.** A caller may retain results beyond the lifetime or reuse of a supplied buffer while preserving explicit allocation and ownership.

**Diagnostics.** Explain that the copy can fail due to allocation and that it does not preserve old input text. A borrowed result must still obey its own lifetime until released.

### § 9.24 Validated workspace requirements

**§ 9.24(1)** `RegexWorkspaceRequirements` is immutable with readable `Size` and `Alignment`. Callers cannot manufacture invalid requirement values; the query on a compiled pattern produces valid values (and § 9.25 combines valid values). Final declarations must enforce this invariant, including any default construction or conversion paths allowed by Sec.

**§ 9.24(2)** Consequently the owning constructor need not report malformed or invalid requirements and retains `Result[RegexWorkspace, AllocationError]`. Borrowed buffer incompatibility remains fallible.

**Rationale.** The type system prevents invalid alignment or capacity requirements rather than adding unnecessary constructor error variants.

**Diagnostics.** Explain why arbitrary construction or modification of requirements is not allowed. Suggest obtaining requirements from the compiled regex; do not advise unsafe construction.

### § 9.25 Combining requirements

```sec
fn Combine(other: RegexWorkspaceRequirements) RegexWorkspaceRequirements
```

**§ 9.25(1)** The operation combines two valid requirements using the greater `Size` and greater `Alignment` respectively. It is infallible, allocation-free, associative and commutative, and leaves operands unchanged. The resulting workspace is suitable for either individual requirement. The canonical alignment invariant and target alignment model must support this property; no arbitrary alignment values are admitted.

**Rationale.** A caller can provision one workspace for sequential use with many patterns and modes without circumventing the validated type.

**Diagnostics.** Recommend combining requirements before allocating shared sequential workspace. Separate workspace instances are still required for simultaneous operations.

### § 9.26 Memory budgets include required preallocated storage

**§ 9.26(1)** `RegexLimits.MaxMemory` constrains the operation's total attributable memory requirement, not only new dynamic allocation. Required scratch storage and result storage count even when supplied in advance. Unused excess buffer capacity does not count. Existing input and an existing compiled regex are excluded from a matching operation's memory budget. Compilation has its own attributable memory costs.

**Rationale.** Allocation-free and bounded-memory guarantees are independent. Preallocation must not circumvent the configured memory budget.

**Diagnostics.** Explain a memory-limit failure even on the allocation-free path. Do not report the entire size of an oversized supplied buffer as operation memory merely because that storage is available.

### § 9.27 Elapsed monotonic timeout

**§ 9.27(1)** An operation's timeout measures elapsed monotonic time rather than processor execution time or civil/calendar time. The budget covers the entire operation, including setup and result materialization/publication. Scheduling and waiting count. Civil clock adjustments must not affect it.

**§ 9.27(2)** Timeout is not a real-time scheduling guarantee. Checking and cancellation must preserve the matching complexity and transactional publication guarantees. CTE uses deterministic work/memory accounting as defined in § 7.9, not a host-dependent timeout as a semantic result.

**Rationale.** A portable and coherent elapsed-time policy is independent of locale, wall-clock adjustments, scheduler load and the chosen matching algorithm.

**Diagnostics.** Distinguish operation timeout from context deadline, and runtime timeout from a compiler's external resource-abort mechanism.

### § 9.28 Timeout availability is a target/platform capability

**§ 9.28(1)** If a requested elapsed-time budget cannot be enforced because a usable monotonic time source is unavailable, the operation returns `RegexLimitError.TimeoutUnavailable` through its normal phase-specific error type before compilation/matching begins. Do not ignore the timeout or substitute civil wall-clock time. An operation not requiring a time budget remains usable with work and memory limits.

**§ 9.28(2)** Availability depends on the platform's actual ability to provide monotonically advancing elapsed time to Sec, not on whether the platform runs an operating system. Ordinary bare-metal targets may well have usable timers; missing hardware or inaccessible/unconfigured timing facilities are the exception. A nonpositive duration (§ 9.29) can be recognized as already expired without measuring elapsed time.

**Rationale.** A missing capability must be exposed, not silently weaken a guarantee. A bare-metal classification by itself is insufficient to identify the capability.

**Diagnostics.** Explain the actual missing or unavailable monotonic time source; do not diagnose all bare-metal targets as incapable of timeout. Distinguish capability failure from expiry of an enforceable timeout.

### § 9.29 Nonpositive elapsed-time budgets

**§ 9.29(1)** `duration` permits negative values. For `RegexLimits.Timeout`, `None` uses the documented default policy, a positive explicit duration is the elapsed-time budget, and a zero or negative explicit duration is immediately expired. The operation returns `RegexLimitError.Timeout` without attempting pattern compilation or matching. No separate invalid-negative-duration error is introduced.

| Value | Meaning |
|---|---|
| `None` | Documented default policy |
| `Some(100<ms>)` | Positive 100 ms budget |
| `Some(0<ms>)` | Immediate timeout |
| A negative duration | Immediate timeout |

**Rationale.** Remaining time can legitimately be negative when computed relative to an already passed deadline. Immediate expiry is consistent with that meaning and avoids needless error variants or conversions.

**Diagnostics.** Explain that the budget is already expired rather than describing negative duration as an invalid Sec value. Do not fall back to defaults for explicit zero.

---

## § 10 Repeated searches and aggregate operations

**§ 10(1)** This chapter fixes core search semantics and the principles that
aggregate operations built on the core facility must keep. It declares no
standard-library API (§ 9.1).

### § 10.1 Progression of nonoverlapping repeated searches

**§ 10.1(1)** A repeated nonoverlapping search starts its next individual search at the previous nonempty match's `End`. If that end equals the input's rune length, a final search at that position remains possible.

**§ 10.1(2)** After an empty match strictly before the end of the input, the next search starts one rune after the empty match's position. After an empty match at the input's end, the sequence terminates. The final empty match is valid and must not be suppressed merely because the previous nonempty match ended there. A normal no-match terminates the search sequence; an error is not normal termination.

**§ 10.1(3)** All calls retain the original input/view as the matching domain. The explicit search offset does not redefine anchor or boundary positions (§ 5.8, § 9.17).

| Pattern | Input | Ordered nonoverlapping results |
|---|---|---|
| `a*` | `aaa` | `[0, 3)`, `[3, 3)` |
| Empty pattern | `ab` | `[0, 0)`, `[1, 1)`, `[2, 2)` |
| Empty pattern | Empty string | `[0, 0)` |

**Rationale.** Progress prevents infinite loops while preserving legitimate zero-width matches, including at the end of a domain. Maintaining the original domain preserves the meaning of assertions.

**Diagnostics.** Explain nonprogress when an application repeatedly uses the same start after an empty result; advance in runes, not bytes, and guard against advancing past the end. Do not silently drop valid empty results. A search at the end of the domain is valid.

### § 10.2 Budget scope for repeated and aggregate searches

**§ 10.2(1)** Separate calls to a fundamental operation such as `Find()` each have their own operation budget. A single future aggregate operation such as `FindAll()` must use a shared operation-level budget spanning its internal searches. The work or elapsed-time budget shall not reset for each internal search. The memory budget continues to measure attributable memory in accordance with § 9.26 rather than summing freed memory cumulatively across separate stages.

**Rationale.** Resetting a budget on every internal search could make a nominal bound meaningless for an aggregate operation with many matches.

**Diagnostics.** Distinguish an exhausted shared budget from a normally completed search sequence. A programmer explicitly calling `Find()` repeatedly and wishing to bound their entire loop must manage that aggregate policy; an API must not misrepresent per-call limits as a whole-loop limit.

### § 10.3 Complexity of aggregate operations

**§ 10.3(1)** § 7.2's time bound is for one individual search. Repeated individual searches are not automatically linear in their combined input length. A future aggregate operation must document its own complexity guarantee and obey the resource-budget scope in § 10.2.

**Example.** A pattern `a.*z|a` applied repeatedly to a long string containing only `a` may cause an implementation to examine the remaining suffix before the first alternative can be rejected in each individual search. A succession of such searches can have quadratic total time, although an appropriate engine or optimization may avoid that cost. This is not an assertion that all engines must exhibit quadratic time.

**Rationale.** A bound on each search is not a proof of a bound on a sequence of searches. Do not promise performance guarantees that have not been established.

**Diagnostics.** Clearly distinguish single-operation bounds, aggregate cost and output-materialization cost. Tests and algorithmic justification for future aggregate operations must match the guarantees actually made.

### § 10.4 Failure and publication for aggregate results

**§ 10.4(1)** A materialized aggregate result must not present an incomplete collection as a successfully completed operation if the operation fails or is interrupted. For a successively delivered result stream, already delivered results remain valid; the subsequent failure is reported explicitly.

**§ 10.4(2)** A resource error or cancellation must not be reported as ordinary end of the result sequence. Individual result publication remains transactional under § 9.20. Exact aggregate result types, iterator interfaces, and buffer/rollback semantics are not defined by this rulebook.

**Rationale.** Callers must know whether a complete operation succeeded or a sequence was cut short. The streaming distinction avoids invalidating results that were already validly delivered.

**Diagnostics.** Distinguish ordinary exhaustion from typed failure. Verify that partially materialized unsuccessful results are not mislabeled as complete, and that previously yielded valid results remain usable after a later error.

### § 10.5 Search start at the LF half of CRLF

**§ 10.5(1)** Within the original domain, CRLF is one logical line break. The atom `\R` matches the entire CRLF when starting at CR, and shall not match LF separately when the immediately preceding rune in that domain is CR. This remains true when the explicit search start is at LF. If later logical line breaks occur, a search may of course continue to them.

**§ 10.5(2)** The scalar atom `\n` can still match the LF independently; it represents a rune, not a logical line break. A new `StringView` starting at an LF has its own domain under § 5.8, so a preceding CR outside the view does not prevent that LF from matching `\R`.

| Domain | Starting position | Pattern | Result |
|---|---:|---|---|
| `A\r\nB` | 1 | `\R` | `[1, 3)` |
| `A\r\nB` | 2 | `\R` | No match in this example |
| `A\r\nB` | 2 | `\n` | `[2, 3)` |
| View containing `\nB` | 0 | `\R` | `[0, 1)` in the view |

**Rationale.** Logical line-break recognition is symmetric with line anchors: neither permits a boundary inside a CRLF pair. A view is an independent domain, whereas an offset is not.

**Diagnostics.** Explain the difference between a rune and a logical line break and between an offset and a new view. An engine must not classify LF as isolated merely because a search started there.

### § 10.6 No explicit upper search bound in Sec 0.1

**§ 10.6(1)** Sec 0.1 core provides a search start index but does not provide a separate end index that limits search within an unchanged original domain. A `StringView` may be used when the programmer intends to establish a separate, bounded matching domain.

| Alternative | Disposition |
|---|---|
| A: No explicit search end | Sec 0.1 rule |
| B: End constrains search but does not change match domain | A genuine additional semantic feature; not part of Sec 0.1 |
| C: End redefines the matching domain | Redundant with `StringView`; not introduced |

**Rationale.** A domain-preserving upper bound would introduce real additional semantics, including which eligible matches can consume past the bound and how assertions see the unchanged domain. These complexities are not justified yet; a domain-changing bound would duplicate views.

**Diagnostics.** Suggest a separate view only when the programmer intends to change the domain. Do not claim that filtering a normal search result by its end is semantically equivalent to an engine searching within a domain-preserving upper bound. Core provides no such API.

### § 10.7 Requested result count versus resource limit

**§ 10.7(1)** A programmer-requested result selection limit (for example, return at most the first 100 matches) is different from a resource ceiling on an operation requesting all matches. Reaching the semantic selection limit can be successful. Exceeding a resource ceiling is a typed failure rather than a silently truncated, purportedly complete result.

**§ 10.7(2)** For an all-results operation with a resource ceiling of 100 matches, 100 actual matches can be successful if the operation establishes completion. If a 101st match exists, completion under that ceiling is impossible. A future API must keep this distinction explicit; exact configuration fields and error surface belong to the standard-library rulebook that defines that API.

**Rationale.** An intentionally limited result and an incomplete result caused by resource exhaustion have different meanings.

**Diagnostics.** Explain whether the intended selection completed or whether the resource limit prevented completion. Never silently truncate an all-results operation at its resource bound.

### § 10.8 Trailing empty line in multiline mode

**§ 10.8(1)** A final logical line break creates a trailing empty line in the original domain. In multiline mode `^` matches the position after the final logical line break and `$` matches the domain's end. No special exclusion of this trailing empty line is introduced.

| Decoded input | Expression (multiline) | Qualifying positions |
|---|---|---|
| `ABC\r\n` | `^` | 0, 5 |
| `ABC\r\n` | `$` | 3, 5 |
| `ABC\r\n` | `^$` | 5 |

CRLF's internal position 4 is neither a line start nor a line end. The same ordinary endpoint rules apply to an empty input domain.

**Rationale.** This follows the existing definition of logical line breaks and anchors; inventing an exception for the last empty line would break symmetry.

**Diagnostics.** Explain why a trailing empty line can match a zero-width line expression and why there is no anchor between CR and LF. Include the end-of-input position in conformance tests.

### § 10.9 Extended-mode comment termination

**§ 10.9(1)** In extended mode, an unescaped `#` comment outside a character class terminates at the first logical line break as defined by § 5.2, or at end of pattern. The terminating logical line break is consumed as part of the ignored comment, including both runes of CRLF and non-ASCII line separators.

**§ 10.9(2)** Outside comments, § 3.6 still governs ignored ASCII whitespace. Comment handling does not turn every non-ASCII line separator into globally ignored whitespace.

**Example.** In an extended-mode decoded pattern containing `a# comment`, then U+2028 LINE SEPARATOR, then `b`, the comment and its terminator are ignored, leaving adjacent atoms `a` and `b`.

**Rationale.** Use one definition of logical line break across the dialect while preserving the explicit distinction between whitespace and comments in extended mode.

**Diagnostics.** Distinguish the lexically ignored comment region from literal non-ASCII characters outside comments and from class contents. Test all logical line-break forms and a comment ending at the pattern's end.

### § 10.10 Immutable original domain for transformations

**§ 10.10(1)** A future ordinary aggregate split or replacement operation must determine its matches against the original input, not a progressively modified match domain. Text inserted during replacement is not searched again within that same operation. Search priority, zero-width progression and anchor semantics remain those of the original domain.

**Example.** Replacing pattern `a` with literal text `aa` in original input `a` produces `aa`, not another recursive replacement of the inserted text.

**Rationale.** Searching new output would change later match positions and semantics and could produce recursive replacement loops. The original domain yields predictable selections and positions.

**Diagnostics.** Explain that repeat-until-stable or recursive transformations are separate explicit operations, not ordinary replacement. Detailed replacement syntax, split edge cases, result types and library APIs belong to the separately governed standard-library design.

### § 10.11 Overlapping matches using existing search operations

**§ 10.11(1)** No special overlapping search mode is added to core in Sec 0.1. The programmer can search repeatedly with explicit start positions. To allow overlaps between successive matches, use the previous match's `Start + 1` rather than its `End` for the next search. The increment is one Unicode scalar (rune), not one encoded byte.

**§ 10.11(2)** Guard the end of the domain before adding one: if the previous match starts at the input's rune length, stop. A search that finds no match terminates normally; a typed failure must be handled or propagated. All searches use the original input domain. Each search still returns the normal prioritized match under § 2.5 and § 6.7; this technique discovers matches at different starts and does not enumerate alternative matches at an identical start.

**Worked example.** Pattern `ana` on input `banana` (rune length 6):

| Search start | Returned interval | Next search start |
|---:|---|---:|
| 0 | `[1, 4)` | 2 (1 + 1) |
| 2 | `[3, 6)` | 4 (3 + 1) |
| 4 | No match | Stop |

Using § 10.1's nonoverlapping progression would instead search from offset 4 after the first match, missing the overlapping match at offset 3.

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

This applies to empty matches too. Checking before the addition avoids both stepping beyond the end of the domain and unnecessary overflow risk. Do not mutate or replace the input between calls. If the application desires an aggregate budget, apply § 10.2's distinction between separate calls and an explicitly budgeted aggregate operation.

**Rationale.** No new low-level mode is needed for this functionality. The explicit start argument is expressive enough, while preserving the canonical priority and rune-domain semantics. A future convenience function may be considered in stdlib.

**Diagnostics.** Document the difference between `End` (nonoverlapping advancement after nonempty matches) and `Start + 1` (overlapping advancement). Explain why the end check is necessary and why this does not enumerate every possible alternative at the same start.

---

## § 11 Type contracts and compile-time evaluation

### § 11.1 Allocation-free runtime contract validation

**§ 11.1(1)** A regex type contract uses the statically established compiled pattern and Boolean match mode. The compiler shall provision the necessary temporary workspace without hidden heap allocation. The requirements are known from the pattern and independent of input length (§ 7.3, § 8.7, § 9.12). If the target cannot support the required validation, diagnose that limitation rather than silently allocate, omit validation or weaken semantics.

**Rationale and diagnostics.** A type invariant must not introduce an invisible allocation failure at an otherwise nonallocating boundary. Explicit ordinary regex operations retain their allocating and nonallocating variants.

### § 11.2 No independent runtime regex-contract budget

**§ 11.2(1)** Runtime contract validation has no separate configurable regex work or timeout budget. Whether a value satisfies its type contract must not depend on load or elapsed time. Apply the existing contract order and failure mapping: a genuine whole-value nonmatch is a regex contract violation. Do not invent regex-specific resource variants of `ContractError`. CTE remains subject to § 7.9 and the canonical evaluator policy.

**Rationale and diagnostics.** The programmer can bound input with an earlier length contract where appropriate, for example a fixed-length code followed by a regex. Explain costs and target restrictions rather than reporting a resource failure as a mismatch.

### § 11.3 Provable unsatisfiability, not mandatory complete proof

**§ 11.3(1)** Reject a contract conjunction established to be unsatisfiable, such as a whole value required to satisfy both `[0-9]+` and `[A-Z]+`. Complete proof of every possible conjunction of regex and other contracts is not mandatory. Failure or exhaustion of optional proof analysis is not proof of impossibility; retain the normal checks if satisfiability is unknown.

**Rationale and diagnostics.** Diagnose the conflicting conditions upon a sound proof, with related declaration locations where useful. Do not reject an unproved but potentially valid type.

### § 11.4 Defaults are validated, not generated from regex

**§ 11.4(1)** Apply the canonical default rules. An inherited or primitive default is usable only when it satisfies every applicable contract. If no valid default is available, the type has no default as prescribed by those rules. Do not synthesize a default by finding an arbitrary witness of a regex.

**§ 11.4(2)** An explicit default must be the declared default and must satisfy the regex as well as every other contract. An explicitly declared invalid default is a declaration error, not a reason to search for another default or silently suppress it. For `[A-Z]+`, an explicit value `"ABC"` satisfies the regex while `""` does not.

**Rationale and diagnostics.** A valid regex may permit many values; the compiler cannot infer the programmer's intended default. Point at the invalid explicit default and the violated contract.

### § 11.5 Ordinary regex construction during CTE

**§ 11.5(1)** The ordinary `Regex(...)` construction operation may be evaluated through semantic CTE. An invalid pattern from an ordinary construction remains a typed `RegexCompileError.InvalidPattern` and may be handled by the evaluated Sec program. An unhandleable failure of required CTE, or an invalid direct regex contract declaration, is a compile-time diagnostic. Compiler evaluator exhaustion is not a fabricated target operation failure.

**Rationale and diagnostics.** CTE executes the same Sec semantics, including error handling. Distinguish invalid contract declarations, intentionally handled construction errors and evaluator failure.

### § 11.6 CTE and timeout

**§ 11.6(1)** With `Timeout = None`, CTE uses deterministic evaluator policy, not ambient elapsed time. An explicit nonpositive duration produces the immediate typed timeout of § 9.29. A positive duration requiring an elapsed monotonic time measurement is not a permitted CTE operation. Do not simulate `TimeoutUnavailable` merely because an evaluator has no ambient runtime clock. Optional evaluation must not change the observable result of runtime execution.

**Rationale and diagnostics.** Required CTE cannot depend on the speed or load of the compilation host; identify the time-dependent operation and explain the CTE restriction.

### § 11.7 Explicit resource limits versus evaluator limits

**§ 11.7(1)** Explicit regex memory/work limits remain operation-level, typed limits when evaluating ordinary Sec regex operations at compile time. Independent compiler evaluator resource exhaustion is an external evaluation failure, not a catchable `RegexLimitError`. Never manufacture an operation error to allow a CTE program to catch compiler exhaustion.

**Rationale and diagnostics.** Keep the program's requested budget and the compiler's protective budget separate and explain which failed.

### § 11.8 Static compiled patterns through normal static initialization

**§ 11.8(1)** Ordinary immutable static initialization of `Regex` uses semantic CTE followed by materialization of a compatible read-only target representation. No separate `StaticRegex` type, special regex literal or new static syntax is introduced. There is no hidden runtime compilation or allocation to initialize a static pattern.

**Rationale and diagnostics.** Reuse the canonical distinction between evaluation and materialization; report target representation/materialization limitations at the appropriate boundary. Static-only regex use does not require the dynamic pattern compiler (§ 9.2).

### § 11.9 Static materialization of match results and storage

**§ 11.9(1)** `RegexMatch` is an ordinary interval value, subject to normal static materialization rules. Sec 0.1 does not introduce special static materialization support for the owning/borrowing resource types `RegexCaptures` or `RegexWorkspace`. A separately provided static buffer may be used for a runtime workspace when permitted by the ordinary storage/borrowing rules.

**Rationale and diagnostics.** CTE evaluability does not imply static materializability. Do not conflate an interval value with a live resource owner or borrowed storage.

### § 11.10 Optional precompilation of runtime construction

**§ 11.10(1)** A compiler may precompile a known pattern in an ordinary runtime expression such as `let pattern := try Regex("[A-Z]+")` if all observable semantics are maintained, including ownership, explicit budgets and ordinary error handling. A known invalid pattern in such an expression is not automatically a required-CTE declaration error.

**Rationale and diagnostics.** Optional optimization must not silently change a runtime operation into mandatory CTE. § 12.5 establishes optional diagnostic policy for a known-invalid runtime pattern.

### § 11.11 Consequences

**§ 11.11(1)** The following follow from the rules above.

Under the contracts rules, direct regex patterns are ordinary required compile-time string expressions. Conjunction is evaluated in source order after intrinsic target validity; the first failed regex contract maps to the existing `ContractError.Violation` with `Kind: ContractKind.Regex` and the declaration index. Checked conversion wraps it as `ConversionError.Contract`; assignment and unchecked or panic boundaries, and the compile-time treatment of known invalid values, are those of the contracts rules. This rulebook defines no further contract or evaluation error type.

---

## § 12 Pattern errors, diagnostics, Unicode and grammar

### § 12.1 Structured pattern error and decoded rune range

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

**§ 12.1(1)** The primary span is half-open and uses decoded pattern rune positions. A zero-width span at the end can identify missing syntax. No allocated message, original pattern copy or presentation-dependent string is required in the value.

**Rationale and diagnostics.** The typed failure can be returned without allocating diagnostic text; compiler/IDE and application presentation can use the category and position.

### § 12.2 Pattern-error kind is an error enum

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
    // A distinct capture name is confusable in this namespace (§ 12.14).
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

**§ 12.2(1)** Use an error enum, not a union with duplicated payloads. The enclosing `RegexPatternError` carries a uniform span; the outer `RegexCompileError.InvalidPattern` carries the struct. Compiler diagnostics may have more specific messages than this compact runtime classification.

**Rationale and diagnostics.** Typed categories stay stable while precise syntax explanations and localization can evolve independently. No stable compiler diagnostic identifiers are assigned here.

### § 12.3 One primary runtime pattern error

**§ 12.3(1)** Runtime compilation reports the first identified error deterministically for the same pattern and dialect. Compiler and LSP may recover to report further independent errors. No allocating runtime list of pattern failures is required.

**Rationale and diagnostics.** Runtime parsing must remain economical; editor recovery should avoid cascades and need not change runtime semantics.

### § 12.4 Decoded-to-source mapping

**§ 12.4(1)** Map the engine's decoded rune span to the original Sec source range wherever provenance permits. For example, in the Sec source `type Code string regex "\\q"`, the decoded regex escape `\q` is invalid, and the source diagnostic covers the escape's original spelling `\\q`. When CTE produces a string without precise source provenance, mark the relevant expression and identify the decoded rune range; do not fabricate an exact source position.

**Rationale and diagnostics.** Sec source escaping and regex escaping are separate layers. Report the responsible layer accurately.

### § 12.5 Mandatory errors versus optional known-invalid runtime diagnostics

**§ 12.5(1)** An invalid direct regex contract declaration, or an invalid pattern that prevents required CTE from succeeding, is an error. For a known-invalid ordinary runtime construction that is otherwise legal Sec, an optional configurable Information diagnostic is appropriate; do not make the construction a compile-time error merely because the pattern is known.

**Rationale and diagnostics.** Code may deliberately exercise and handle runtime compilation errors. Preserve §§ 11.5 and 11.10 and the programmer's error-handling boundary.

### § 12.6 Related diagnostic positions

**§ 12.6(1)** The compiler/LSP may attach related positions to the primary error, such as the first declaration of a duplicate capture name, an earlier conflicting flag or a corresponding delimiter. Runtime `RegexPatternError` retains only its primary span.

**Rationale and diagnostics.** Show the cause and conflict without enlarging the runtime error payload.

### § 12.7 Safe diagnostic fixes

**§ 12.7(1)** Offer automatic fixes only where the correction is unambiguous. For ambiguous intent or unsupported constructs, explain the problem and possible alternatives; do not automatically rewrite to a potentially different regex.

**Rationale and diagnostics.** A syntactically valid rewrite may change which values satisfy a type contract.

### § 12.8 Semantically scoped LSP support

**§ 12.8(1)** Apply regex parsing and diagnostics to semantically identified regex contexts, not arbitrary string literals. Employ the same dialect/parser semantics with bounded responsive analysis. Incomplete editing states are not necessarily finalized invalid patterns; do not run expansive CTE on every keystroke.

**Rationale and diagnostics.** IDE support should be helpful without speculative interpretation of unrelated strings or undue latency.

### § 12.9 Pinned Unicode baseline

**§ 12.9(1)** Sec regex uses Unicode **18.0.0** as its baseline. Reuse and, where needed, extend the canonical Sec Unicode data generation and core tables instead of independently duplicating them. Host Go Unicode tables, host locale and target libraries must not select regex semantics. Capture-name confusability data and property matching must be pinned consistently with the regex dialect.

**Rationale and diagnostics.** Upgrade of Unicode semantics can change type acceptance and must be intentional. The canonical generator and source provenance are documented in `cmd/unicodegen/README.md`; a mismatch between generated tables and the required version is an implementation defect, not permission to change semantics.

### § 12.10 Qualified property names and aliases

**§ 12.10(1)** Support qualified property forms including `\p{Script=Greek}`, `\p{sc=Grek}`, `\p{Script_Extensions=Greek}` and `\p{General_Category=Lu}` alongside unambiguous bare names such as `\p{Greek}`. Require qualification if a bare alias is ambiguous. Use official aliases for supported property families; do not accept arbitrary unsupported properties.

**Rationale and diagnostics.** Explicit qualification resolves collisions without inventing a precedence rule. Show a supported qualified form in diagnostics.

### § 12.11 Unicode loose symbolic alias matching

**§ 12.11(1)** Match symbolic property-name and value aliases according to Unicode UAX #44 rule LM3: ignore case, whitespace, hyphens and underscores; ignore one initial `is` prefix, not recursively. Apply the pinned rule and official alias data, including its defined disambiguation constraints. Do not apply loose matching to actual matched text, capture names or flags.

**Rationale and diagnostics.** Familiar equivalent Unicode spellings are interoperable; the regex's actual text and identifiers retain their own exact semantics. Reference: [UAX #44 — Matching Rules](https://www.unicode.org/reports/tr44/#Matching_Rules).

### § 12.12 POSIX classes remain strictly ASCII under case folding

**§ 12.12(1)** Positive POSIX-style ASCII classes are closed under ASCII case folding only, even when Unicode case-insensitive mode is active. Thus `(?i)[[:upper:]]` does not include U+212A KELVIN SIGN, whereas `(?i)[A-Z]` under Unicode folding can include it. Apply complement over the full scalar domain where requested; the ASCII restriction belongs to the positive POSIX set, not to the domain.

**Rationale and diagnostics.** The explicit POSIX classes must remain reliable ASCII subsets; ordinary literal/range sets retain the normal Unicode folding semantics.

### § 12.13 Capture-name namespace and lexical rules

**§ 12.13(1)** Capture names obey the established Sec identifier shape and NFC requirement, with case-sensitive exact identity. They inhabit an independent namespace scoped to the complete regex. Sec keywords and reserved type spellings may be used as capture names because they do not declare Sec language symbols.

**Rationale and diagnostics.** Reuse identifier validity, not unrelated source-language keyword restrictions. Exact names do not undergo UAX #44 property alias matching.

### § 12.14 Confusable capture names

**§ 12.14(1)** Distinct capture names confusable under the canonical UTS #39-based identifier-confusability policy within one regex are invalid. Add `ConfusableCaptureName` to `RegexPatternErrorKind` (§ 12.2). Exact duplicate names use `DuplicateCaptureName`. For example, a Latin `account` and a distinct name beginning with Cyrillic U+0430 instead of Latin `a` may not coexist.

**Rationale and diagnostics.** Named lookup should not admit deceptive near-identical declarations. Mark the conflicting name and, in compiler/LSP diagnostics, the earlier declaration. Identifier data use the version required by § 12.9; host-dependent confusability data are not used.

### § 12.15 Explicit binary property values

**§ 12.15(1)** Qualified binary-property values are accepted, including `\p{Alphabetic=Yes}` equivalent to `\p{Alphabetic}`, and `\p{Alphabetic=No}` equivalent to `\P{Alphabetic}`. Use the official binary value aliases and § 12.11 matching rules. Uppercase `\P` complements the requested property set under the established folding/complement rules.

**Rationale and diagnostics.** Explicit binary values integrate with qualified property syntax without redundant classification rules.

### § 12.16 Word assertion is not a backspace escape

**§ 12.16(1)** The escape `\b` means the word-boundary assertion; it is invalid in a character class, as is `\B`. Write `[\x08]` for the actual U+0008 scalar.

**Rationale and diagnostics.** One escape must not change meaning to an unrelated character according to context. Explain the scalar spelling when appropriate.

### § 12.17 Literal quoting within classes

**§ 12.17(1)** `\Q...\E` is supported within character classes. Its contents contribute literal scalar members; e.g. `[\Q]-&\E]` matches any of the three scalars `]`, `-`, `&`. Quoted metacharacters do not close the class or form set operators.

**Rationale and diagnostics.** Literal quoting is useful for constructing classes as well as normal sequences; quoting does not turn a class into a multi-scalar match.

### § 12.18 Strictly paired quotation

**§ 12.18(1)** Each `\Q` must be terminated by `\E`. An unclosed quote or stray unquoted `\E` is invalid. The empty quote `\Q\E` is valid as an empty sequence outside a character class.

**Rationale and diagnostics.** Do not silently quote to pattern end or guess about an unmatched terminator.

### § 12.19 Extended mode does not splice lexical units

**§ 12.19(1)** Extended mode skips applicable whitespace/comments between lexical syntax units, not within a unit such as a numeric escape, quantifier token, group introducer or flag directive. Thus `a {2,3}` may be valid with extended mode, while `a{2, 3}`, `\x 41` and `(? i)` are invalid. The lazy suffix is adjacent to its quantifier. Unicode property alias matching remains governed independently by § 12.11. Quoted and class contents follow their own lexical rules.

**Rationale and diagnostics.** Extended mode improves layout without allowing misspelled tokens to be invisibly repaired. Identify the malformed unit.

### § 12.20 Exact escaped literal whitelist

**§ 12.20(1)** The individual characters that may be escaped to express themselves are:

```text
\ . ^ $ * + ? ( ) [ ] { } | - & ~ : #
```

and ASCII space. This set applies in ordinary and character-class contexts, not inside quoted text or the interior of a structured lexical token. The other escapes retain their defined meanings. An unknown escape such as `\@` is invalid; write `@` for that literal scalar.

**Rationale and diagnostics.** A strict shared list prevents unknown escapes from concealing mistakes and leaves room for future explicit syntax.

### § 12.21 Explicit octal scalar grammar

**§ 12.21(1)** The grammar of an octal scalar escape is `\o{<1–7 ASCII octal digits>}`. There are no signs or separators. The value must be a Unicode scalar (not a surrogate and at most U+10FFFF). For example `\o{4177777}` is the maximum scalar, while `\o{128}` and `\o{}` are invalid.

**Rationale and diagnostics.** Octal remains useful and unambiguous; distinguish malformed octal spelling from a well-formed numeral that is not a scalar.

### § 12.22 Explicit operands for class set operators

**§ 12.22(1)** Binary set operators require syntactic operands on both sides. `[a&&b]` and `[a--a]` are valid expressions with empty results; `[a&&]` and `[&&a]` are invalid. Write `[\&\&]` to express literal ampersands instead of intersection syntax.

**Rationale and diagnostics.** Distinguish a missing operand from a valid computed empty set; never reinterpret an incomplete operator as literal characters.

### § 12.23 Quotation does not introduce grouping

**§ 12.23(1)** Literal quotation is lexical. `\Qab\E+` matches `a` followed by one or more occurrences of `b`, whereas `(?:\Qab\E)+` repeats the sequence `ab`. No implicit grouping or capture is introduced by quotation.

**Rationale and diagnostics.** Normal quantifier binding remains unchanged by the way literal characters are written. Show explicit noncapturing grouping where repeating the entire quoted sequence is intended.

### § 12.24 Group zero is a valid unnamed group index

**§ 12.24(1)** For `Regex.GroupName(index: uint) Result[Option[StringView], IndexError]`, the domain is `0..GroupCount` inclusive. `GroupName(0)` returns `Ok(None)`; a valid positive group returns its name if named, otherwise `Ok(None)`; an index exceeding `GroupCount` returns `Err(IndexError)` with the canonical error payload. Group zero cannot have a name.

**Rationale and diagnostics.** Index validity is symmetric with `RegexCaptures.Get`; an unnamed valid group is not an invalid group index. `GroupCount` still excludes group zero.

### § 12.25 Consequences

**§ 12.25(1)** The following follow from the rules above.

- § 4.6, § 12.17, § 12.18, § 12.22 and § 12.23 together imply that `[\Q\E]` is an invalid empty direct class, `[a\Q\E]` is equivalent to `[a]`, and `[a&&\Q\E]` has a missing syntactic operand; quoted emptiness cannot manufacture a class member.
- §§ 4.9 and 12.15 imply folding of the positive set before complement (e.g. `(?i)\P{Lu}` excludes both `A` and `a`). § 5.3 keeps boundary classification consistent with the relevant word set and makes `\B` its complement.
- § 8.6, § 9.23 and the ordinary explicit copy/allocation rules imply `Regex.Copy() Result[Regex, AllocationError]` for an independent owned copy, without reparsing, including copying from a statically compiled representation. There is only one Copy operation, and ownership and borrowing follow the ordinary Sec rules.

---

## § 13 Semantics, Semantic IR, lowering and conformance

### § 13.1 Semantic cost of bounded repetition

**§ 13.1(1)** Refine § 7.2 by measuring the semantic expansion of bounded repetition independently from the internal representation selected by an engine. A literal `a` contributes one literal occurrence, `a{10}` contributes ten occurrences, `a{1000000}` contributes one million occurrences. An unbounded repetition such as `a*` has constant structural cost for its literal body. § 13.4 defines the full weighted structural measure, including repetition overhead.

**Rationale and diagnostics.** A compact counter representation can save memory without making one million semantically required occurrences equivalent to one. The bound is on the entire operation; the semantic cost does not prescribe expansion or compiled storage size. Use the separate representation limit where storage is the issue.

### § 13.2 Canonical character-class cost

**§ 13.2(1)** The cost of a character class is the number of disjoint contiguous scalar intervals in its final canonical set, with a minimum cost of one. Calculate the set after folding and set operations; this is a semantic metric, not a requirement to store intervals. The scalar domain excludes surrogates.

| Decoded pattern | Interval cost (no case folding) |
|---|---:|
| `[a-z]` | 1 |
| `[abc]` | 1 |
| `[ace]` | 3 |
| `[a-zA-Z]` | 2 |
| `[a--a]` | 1 |

**Rationale and diagnostics.** Equivalent final scalar sets have the same matching contribution regardless of how they are produced. Calculating the set itself is pattern-compilation work, not additional per-input matching cost. A valid computed empty class still has structural cost.

### § 13.3 Capture-mode cost

**§ 13.3(1)** Let `m` be the structural semantic pattern cost and `g` be the compiled capture-group count excluding group zero. The single-operation time bounds of § 7.2 are refined by match mode:

| Mode | Time bound |
|---|---|
| Boolean | O(m * (n + 1)) |
| Match | O(m * (n + 1)) |
| Captures | O(m * (g + 1) * (n + 1)) |

Here `n` is the input's scalar count. All three are linear in input length for a fixed pattern. This is a permitted upper bound, not a requirement to store capture slots per state or to compute unrequested captures. Workspace remains input-length independent (§ 7.3).

**Rationale and diagnostics.** Capture bookkeeping may require extra work for competing paths. The programmer who requires only Boolean existence or the whole-match interval need not pay the capture-mode complexity factor. Do not equate this asymptotic measure with an actual charged work budget (§ 13.12).

### § 13.4 Weighted canonical expression-tree accounting

**§ 13.4(1)** Calculate the structural measure from the canonical semantic expression tree **before optimization**. Use § 13.1 and § 13.2 for literal and class contributions and the following structural rules.

| Construction | Structural contribution |
|---|---|
| Sequence or alternation | 1 + sum of child costs |
| Capturing group | 1 + body cost |
| Noncapturing group | Body cost |
| Bounded repetition | 1 + maximum count × body cost |
| Unbounded repetition | 1 + (minimum count + 1) × body cost |

Thus nested repetition multiplies the body contribution, while ordinary unbounded repetition with a fixed body and minimum has fixed cost. Implementation-specific optimizer expansion, machine code size, engine selection and input length do not redefine `m`.

**Rationale and diagnostics.** The complexity claim has a stable semantic denominator and cannot be made vacuous by choosing a larger implementation representation. Use mathematical nonnegative arithmetic for the accounting; an implementation must not silently wrap an overflowing estimate.

### § 13.5 Independent conformance reference engine

**§ 13.5(1)** Require an independent reference matcher that implements the formal match semantics directly. It is test-only, may be slow and deliberately restricted to bounded small test cases, and is exempt from production-engine complexity requirements within that test-only role. It shall never serve as a normal execution fallback.

**§ 13.5(2)** Use it to compare complete selected semantic results, including match intervals, alternative priority, greedy/lazy decisions, capture participation and positions, and empty-match behavior.

**Rationale and diagnostics.** Comparing the production engine against another invocation of itself does not independently validate correctness. Reference-model limitations are test restrictions, not language restrictions. § 13.15 further separates reference input from production parsing.

### § 13.6 Phase boundary for validated patterns

**§ 13.6(1)** For statically established patterns, Sema owns interpretation and validation of the evaluated regex pattern; Semantic IR preserves the validated target-independent semantic pattern representation; lowering creates the target-appropriate executable representation. Semantic IR does not reparse the pattern string.

**§ 13.6(2)** Reuse the resolved named-contract predicate plan and origin/ordinal metadata of the named-contract mechanism rather than invent a parallel contract mechanism. This preserves static pattern validation and ordinary contract control flow. Runtime dynamic compilation is a separate core operation (§ 9.2, § 13.7).

**Rationale and diagnostics.** A validated program must not rely on an IR pass reinterpreting source syntax. Invalid pattern syntax belongs to its original validation boundary; a missing or inconsistent validated plan is a compiler defect.

### § 13.7 Ordinary public operations lower as core calls

**§ 13.7(1)** Represent ordinary public regex operations as regular calls to core through the existing call/lowering machinery. No dedicated mandatory per-method MLIR operation family, such as `sec.regex.find` or `sec.regex.captures`, is introduced. Compiler optimizations are permitted when semantics, effects, ownership, failure and resource accounting are preserved.

**Rationale and diagnostics.** The regex engine should evolve independently of MLIR's dialect surface as far as possible. Avoid making a second public implementation or an obligatory external regex runtime.

### § 13.8 Reuse of identical validated pattern representations

**§ 13.8(1)** A compiler may reuse a validated immutable pattern representation when the decoded pattern string, initial regex flags, dialect version and Unicode version are identical. Distinct named-type contract declarations retain their own origin and diagnostic identity even where they reference one representation.

**Rationale and diagnostics.** Static patterns need not occupy duplicate storage solely because distinct types use the same regex. This permission does not establish public equality or identity for `Regex`, permit invalid ownership sharing, waive explicit error/budget behavior, or make target-specific compiled representations portable. Target representation reuse must obey normal compatibility rules.

### § 13.9 Compiler-known internal full-match entry for contracts

**§ 13.9(1)** Provide an internal compiler-known entry to the same core matcher for the validated, statically established regex-contract pattern and guaranteed sufficient workspace. The entry logically returns Boolean directly. It is not a public method and not a separate regex engine. The public `Regex.IsFullMatch()` retains its ordinary `Result[bool, RegexMatchError]` boundary.

**§ 13.9(2)** The internal call is valid only when compilation has established all prerequisites for the infallible contract path (§§ 11.1 and 11.2); it does not apply the configurable public match-operation budgets. Do not suppress a genuine missing capability or inadequate workspace by returning false.

**Rationale and diagnostics.** Standard contract checking cannot manufacture error branches for conditions proven impossible; neither should it conflate setup failure with a violation. If the required prerequisites cannot be established, diagnose the limitation at compilation or reject invalid lowering evidence. The internal implementation symbol and ABI are not new Sec public declarations.

### § 13.10 Default timeout is no timeout

**§ 13.10(1)** Refine §§ 9.11 and 9.29: `RegexLimits.Timeout = None` always means no elapsed-time budget. An ordinary regex operation without an explicitly requested timeout does not require a monotonic time source. Other limits retain their independent policies. Positive and nonpositive explicit timeout behavior remains governed by §§ 9.27–9.29 and § 11.6.

**Rationale and diagnostics.** The default operation is usable on targets lacking a monotonic clock and does not introduce a time-dependent result. Do not diagnose missing clocks merely because the timeout field has its default value.

### § 13.11 Other default resource limits

**§ 13.11(1)** The documented defaults for `MaxMemory`, `MaxWork` and `MaxRepresentationSize` may depend on the target and profile. They must be documented and must not automatically vary with transient system load. § 9.11 continues to distinguish explicit `Some(0)` from `None`. No mandatory universal numeric defaults are established.

**Rationale and diagnostics.** Resource profiles for a Cortex-M0 and a workstation need not be identical. State the applicable defaults and distinguish an operation budget from an actual allocation failure or the compiler's independent evaluator budget.

### § 13.12 Work budget counts executed work

**§ 13.12(1)** `MaxWork` counts deterministic accounted work actually performed by the operation, not the theoretical worst-case semantic cost `m`. Document the implementation's work units; account for all operation phases and algorithm switching. No wall clock is needed. A more efficient engine may finish under a smaller budget.

**Rationale and diagnostics.** The asymptotic complexity guarantee is not a mandatory work tariff. § 7.5 disallows claiming portable exact instruction-count boundaries from one engine's internals. §§ 7.9 and 11.7 require independent deterministic CTE accounting; § 11.10 requires optional optimization to preserve observable ordinary runtime results, including explicit work-limit behavior. Semantic conformance comparisons use sufficient budgets; precise resource-boundary tests use the documented implementation accounting.

### § 13.13 Representation-size accounting

**§ 13.13(1)** `MaxRepresentationSize` measures the finished target-specific compiled pattern representation, including its group metadata and required padding. Common Unicode tables, temporary compilation storage and matching workspace are excluded. Temporary compilation storage is subject to `MaxMemory` (§ 9.26). A pattern's semantic cost from §§ 13.1–13.4 is distinct from its representation size.

**Rationale and diagnostics.** Pattern storage, compilation working memory and matching workspace are separately useful dimensions. A compact representation is allowed even for a semantically large bounded repetition. Do not report the size of shared Unicode tables as the compiled representation of every individual regex.

### § 13.14 Simultaneous resource failures

**§ 13.14(1)** When multiple resource limits have been exceeded, report the one detected first. The engine is not required to perform additional work to establish a universal priority among simultaneous resource failures. Preserve all earlier mandatory pre-operation checks and their prescribed semantics, including nonpositive explicit timeout and required storage/indices/capability checks. No-match remains distinct from every resource failure.

**Rationale and diagnostics.** Searching for a preferred error after a budget has already failed would require more prohibited or unnecessary work. Tests of individual limit errors isolate the condition being exercised; do not assume any other order for simultaneous resource failures.

### § 13.15 Independently verify production parsing

**§ 13.15(1)** Generate semantic expression trees for differential testing. Pass each tree directly to the independent reference matcher and render an equivalent regex string for the production parser and matcher. Compare their complete semantic results. The reference result must not depend on the production parser's interpretation of that string.

**Rationale and diagnostics.** A shared parser defect can make two matchers agree on an incorrect expression. Independent semantic input helps expose parsing as well as execution divergence. Separate malformed-source and diagnostic tests are still required (§§ 12.1–12.6).

### § 13.16 One shared semantic conformance corpus

**§ 13.16(1)** Reuse one corpus of semantic test cases across compile-time evaluation, dynamic pattern compilation, static compiled patterns, regex contracts, and matching with preallocated workspace. Each applicable operation is verified against the expected result, not merely against another execution path. Test resource limits and target-specific characteristics separately.

**Rationale and diagnostics.** Sharing expected outcomes prevents phase-specific test suites from silently diverging. Test each operation at its proper information level (Boolean, full match, interval, captures), with sufficient resources for semantic comparison. § 7.10's algorithmic complexity justification and instrumented cost/memory/security tests remain mandatory; agreement alone does not establish complexity or allocation guarantees.

### § 13.17 Consequences

**§ 13.17(1)** The following follow from the rules above.

- Under §§ 6.6–6.8, matching chooses the earliest eligible start, then the first eligible path in the ordered alternative/repetition semantics; whole-match eligibility applies before priority. An empty iteration closes only its own repetition to further iterations at that position, except while its minimum still requires repetition. Captures on an abandoned path do not publish; the selected path obeys §§ 6.4 and 6.5. Reference-model bounded enumeration is a test oracle, not permission for production backtracking.
- The contract predicate verifier must reject missing or inconsistent validated pattern evidence and invalid contract check placement; lowering must not bypass the intrinsic-conversion success guard or first-failure identity. This follows from §§ 11.1 and 11.2 and §§ 13.6 and 13.9.
- Static-only linking may omit the dynamic compiler (§ 9.2); proven/eliminated contract checks do not require a runtime matcher solely for eliminated operations. Reuse does not remove obligations to validate static materialization, target compatibility, effects, or workspace evidence.
- Resource arithmetic, target capability, conformance and alignment are documented and tested without introducing independent semantics. This rulebook does not change the Sec declaration grammar.
