# Projects, Manifest, Targets, Versions, Init and Builds

- **Status:** Normative
- **Created:** Legacy rulebook; exact original creation date not established
- **Last updated:** 2027-01-02 (§ 55 native library dependency metadata; §§ 6, 25, 34, 46, 48); 2026-12-29 (§§ 17, 22, 23, 25, 26, 48 option schema and output path, MD-164); 2026-12-29 (§§ 21, 34 MLIR dialect identity); 2026-12-08 (§ 54 analysis-contract trust; § 46(5)); 2026-12-03 (§ 6(2A), Amendment stack budgets, MD-044); 2026-10-18 (MD-098 max_alignment_padding; MD-036/MD-054 [format] table)
- **Document revision:** 2.0
- **Sec language version:** 0.1
- **Canonical path:** `rules/projects/projects.md`
- **Replaces:** `rules/projects/projects.txt`
- **Repository baseline reviewed:** `main-reviewed-2026-10-04`
- **Implementation governance:** `governance/tooling_projects.yaml`
- **Related rulebooks:** `rules/projects/modules.md`, `rules/platform/platform_model.md`, `rules/platform/target_profiles.md`, `rules/foundations/attributes.md`, `rules/compiler/compiler_pipeline.md`, `rules/compiler/semantic_ir.md`, `rules/compiler/incremental_compilation.md`, `rules/compiler/compiler_testing.md`, `rules/compiler/linking.md`, `rules/declarations/static.md`, `rules/tooling/diagnostics.md`, `rules/tooling/lsp.md`, `rules/tooling/testing.md`, `rules/analysis/closure_analysis.md`

---

## § 1. Purpose and authority

§ 1(1) This rulebook defines the canonical Sec 0.1 user-project model.

§ 1(2) It owns:

- the project boundary;
- the single project manifest;
- project human-readable identity;
- project UUID identity;
- project versions and target version overrides;
- build targets;
- reusable build variants;
- project build defaults;
- compile-time project parameters;
- configuration precedence;
- build output layout;
- build-number storage and automatic increment behavior;
- project discovery;
- `sec init`;
- project-file validation and safe mutation.

§ 1(3) Canonical source-module identity, source-directory membership, imports, `ModuleName`, `ModuleIdentity`, `ModuleInstance`, `ModuleSurface`, import bindings, module graphs, import cycles and `internal` import access are owned by `rules/projects/modules.md`.

§ 1(4) This rulebook supplies the project root, project UUID, Targets, Variants, project configuration and concrete `CompilationPlan` inputs consumed by that module model.

§ 1(5) Platform capability resolution and target support are owned by the platform rulebooks.

§ 1(6) Compiler pipeline, linking, binary artifact composition, Semantic IR and target lowering are owned by their compiler rulebooks.

§ 1(7) Diagnostic identity, severity, localization and rendering are owned by `rules/tooling/diagnostics.md`.

§ 1(8) Mutable implementation status is owned by `governance/tooling_projects.yaml` and must not be maintained inside this normative rulebook.

---

## § 2. Design goals

§ 2(1) The project model is designed for:

- one clear project boundary;
- projects containing one or many independently buildable products;
- logical source organization without requiring manifest boilerplate for every module;
- deterministic project and module identity;
- reusable cross-platform build definitions;
- visible and manually editable version information;
- reproducible build selection;
- safe additive project initialization;
- transactional project-file changes;
- no hidden file replacement;
- no dependency on one prescribed application architecture.

§ 2(2) A project may be a small single-command program, a library, firmware, or a larger suite containing several commands, libraries, tools and other buildable products.

§ 2(3) Sec does not equate a project with one executable.

---

## § 3. Core terminology

### § 3.1 Project

§ 3.1(1) A **Project** is the complete source tree governed by one manifest:

```text
.sec/sec.toml
```

§ 3.1(2) A Project may contain several independently buildable products.

§ 3.1(3) Example:

```text
SEC Compiler Suite
    sec
    lsp
    support libraries
    compiler modules
    shared modules
```

§ 3.1(4) The Project is the ownership boundary for its manifest, project UUID, ordinary project-local import root, default version, Targets, Variants and project-wide configuration.

### § 3.2 ProjectName

§ 3.2(1) `ProjectName` is the human-readable name stored in `[project].name`.

§ 3.2(2) It is descriptive metadata.

§ 3.2(3) It is not:

- a Sec identifier;
- a source module name;
- a canonical import path;
- a Target name;
- the stable project identity.

§ 3.2(4) A name such as the following is valid:

```text
SEC Compiler Suite
```

§ 3.2(5) Renaming a Project does not create a new project identity.

### § 3.3 ProjectUUID

§ 3.3(1) `ProjectUUID` is the stable machine identity stored in `[project].uuid`.

§ 3.3(2) It is a UUID conforming to RFC 9562.

§ 3.3(3) Sec does not attach project semantics to a particular RFC 9562 UUID version beyond the requirement that the UUID is valid and non-nil.

§ 3.3(4) `sec init` generates a random UUIDv4.

§ 3.3(5) The manifest stores the canonical lowercase hyphenated textual representation:

```text
xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
```

§ 3.3(6) The UUID is generated once for a new Project and is then version-controlled as part of the manifest.

§ 3.3(7) Moving the Project directory, checking it out on another machine, building it in CI, or creating another checkout does not change the UUID.

§ 3.3(8) Deliberately replacing the UUID creates a new project identity for compiler identity, cache and module-import-root purposes.

### § 3.4 Target

§ 3.4(1) A **Target** is one independently buildable logical product within a Project.

§ 3.4(2) Examples include:

```text
sec
lsp
shop
worker
controller
protocol
```

§ 3.4(3) A Target is the project-model concept corresponding to a buildable subproduct or subproject.

§ 3.4(4) Sec 0.1 does not introduce a second nested Project manifest merely because a Project contains several Targets.

§ 3.4(5) A Target is not an operating-system or architecture selection.

### § 3.5 Variant

§ 3.5(1) A **Variant** is one reusable concrete platform/build configuration.

§ 3.5(2) Examples include:

```text
linux-amd64
macos-arm64
windows-amd64
cortex-m4
```

§ 3.5(3) A Target may be compiled for several Variants.

### § 3.6 Module

§ 3.6(1) A **Module** is a compiler-visible logical source grouping defined by the module rulebook.

§ 3.6(2) Ordinary directories may organize code into logical paths such as:

```text
compiler/lexer
compiler/parser
compiler/sema
lsp/protocol
lsp/workspace
inventory/orders
inventory/storage
```

§ 3.6(3) Modules are not required to be Targets.

§ 3.6(4) A Module is not a Project.

§ 3.6(5) A Module does not receive a manifest entry merely because it exists.

### § 3.7 Artifact

§ 3.7(1) An **Artifact** is an output produced for one concrete `CompilationPlan`.

§ 3.7(2) Examples include:

- executable;
- static library;
- shared library;
- firmware image;
- object file;
- MLIR output;
- LLVM IR output;
- debug-information output.

### § 3.8 ResolvedVersion

§ 3.8(1) `ResolvedVersion` is the version data used for one Target build after project defaults, target overrides and an explicit or automatic build number have been resolved.

§ 3.8(2) Conceptually:

```text
ResolvedVersion {
    Major: VersionNumber
    Minor: VersionNumber
    Revision: VersionNumber
    Build: VersionNumber
    UserDefined: optional string
    Format: string
    Rendered: string
}
```

§ 3.8(3) This is a logical tooling/compiler contract. It does not introduce a public Sec source-language struct by itself.

---

## § 4. Project boundary and single-manifest rule

§ 4(1) A Sec Project contains exactly one manifest:

```text
project/
    .sec/
        sec.toml
```

§ 4(2) The manifest governs the complete project source tree below the Project root.

§ 4(3) Nested Sec Projects are not supported in Sec 0.1.

§ 4(4) A second `.sec/sec.toml` below an already discovered Project root is an error.

§ 4(5) Applications, tools, libraries, firmware products and other independently buildable parts are represented as Targets in the root manifest.

§ 4(6) They do not receive nested manifests.

§ 4(7) Invalid:

```text
project/
    .sec/sec.toml

    compiler/
        .sec/sec.toml

    lsp/
        .sec/sec.toml
```

§ 4(8) The correct model is one Project with Targets such as `sec` and `lsp`.

§ 4(9) The single-manifest model provides one project-wide view for:

- import-root identity;
- dependency resolution when defined;
- Target and Variant selection;
- formatting;
- diagnostics;
- program analysis;
- build caching;
- platform selection;
- versioning;
- project tooling.

---

## § 5. Manifest location and format

§ 5(1) The canonical project manifest is:

```text
.sec/sec.toml
```

§ 5(2) It uses TOML syntax.

§ 5(3) Unknown top-level keys or tables are errors unless a separately specified extension mechanism owns them.

§ 5(4) Tools that modify a valid manifest must preserve comments, unrelated sections and user formatting when practical.

§ 5(5) A project tool must not deserialize and rewrite the complete manifest merely for convenience when doing so would destroy comments, ordering or unrelated user formatting.

§ 5(6) Syntax-aware edits or precise source patches are required for ordinary automatic manifest mutation.

---

## § 6. Canonical logical manifest model

§ 6(1) The project subsystem exposes the following logical model:

```text
ProjectManifest {
    Project: ProjectSection
    Version: ProjectVersion
    Build: optional BuildDefaults
    Analysis: optional AnalysisSettings
    Format: optional FormatSettings
    Profiles: map<ProjectKey, ProfileDefinition>
    Targets: map<ProjectKey, TargetDefinition>
    Variants: map<ProjectKey, VariantDefinition>
    Parameters: map<string, CompileTimeParameterValue>
}
```

§ 6(2) Additional sections owned by another rulebook may extend the manifest.

§ 6(2A) *Stack budgets (MD-044, 2026-12-03).* `AnalysisSettings`, `ProfileDefinition`, `VariantDefinition`, `TargetDefinition` and a Target's Variant definition may each carry an optional `StackBudgetSettings` table, `[analysis.stack]`, `[profile.<name>.stack]`, `[variant.<name>.stack]`, `[target.<name>.stack]` and `[target.<name>.variant.<variant>.stack]`. Their schema, measurement and merge rules are owned by "Amendment stack budgets" below.

§ 6(2B) *Native dependencies.* The manifest, and each Variant, Target and Target Variant definition, may carry `native.<name>` tables with logical native dependencies and their providers. Their schema, scopes and resolution are owned by § 55.

§ 6(3) The logical model does not require one particular host-language struct layout.

§ 6(4) `ProjectKey` is used for machine-facing manifest names such as Target, Variant and Profile names.

§ 6(5) A `ProjectKey` matches:

```text
[a-z][a-z0-9_-]*
```

§ 6(6) `ProjectKey` comparison is case-sensitive.

§ 6(7) Human-facing `ProjectName` does not use the `ProjectKey` grammar.

§ 6(8) `[format]` is a recognized optional top-level table holding the project formatting configuration (`FormatSettings`). A manifest contains at most one `[format]` table. `formatter.md` § 4 owns the meaning, defaults and domains of its keys; this rulebook owns its placement and loading (MD-036/MD-054, 2026-10-12).

§ 6(9) Unknown `[format]` keys, wrongly typed values and duplicate keys are manifest errors. An absent table or an omitted key applies the formatter default for that setting.

§ 6(10) Explicit formatter invocation options take precedence over `[format]`, which takes precedence over the formatter defaults (`formatter.md` § 4(20)); an explicit option never rewrites the manifest.

§ 6(11) `[format].max_alignment_padding` is a project-owned integer number of spaces in `1..1024` (`formatter.md` § 4(14)); `0`, negative, out-of-range and non-integer values are manifest errors. When it is omitted the formatter uses four times `indentation_width` (16 by default), so adding the key requires no new `format_version`. It has no `sec fmt` command-line override, and `sec init` writes it only as the commented example `# max_alignment_padding = 16` (MD-098, 2026-10-18).

§ 6(12) A directory scan by `sec fmt` uses the project root and manifest of this rulebook as its configuration boundary, and skips the reserved `.sec/` and `bin/` subtrees (`formatter.md` §§ 28(9)–28(13), MD-037, 2026-10-27). File selection for formatting is not the compilation source graph and does not change what a module or Target contains.

§ 6(13) *Hardware tables (MD-111, 2026-10-30, `rules/corrections/applied/MD-111-hardware-facts-approved-decision-20261030-20261121.md` § 9).* The manifest may contain exactly three hardware table families, `[hardware.region.<key>]`, `[hardware.resource.<key>]` and `[hardware.endpoint.<key>]`, where `<key>` is a `ProjectKey`. Their members use the schemas of `rules/platform/hardware-register-access.md` § 11.7 with the same names. An optional nonempty `variants = ["<key>", ...]` limits applicability; omitted means every compatible selected Variant, and a referenced region or resource must be applicable wherever an endpoint using it is. Unknown hardware tables or keys, duplicate identities, wrong TOML types and Variant mismatches are manifest errors, and no second hardware manifest exists.

§ 6(14) A table is either an *independent definition* (no `override`; every required member present) or a *project override*: `override = { module = "<import path>", declaration = "<Identifier>" }`, an inline table with exactly those two strings, selects one source declaration of the same category. `module` is the canonical import-path spelling resolved by the existing import-root resolver to exactly one selected `ModuleIdentity` (never a short module name, file path or alias); `declaration` is the case-sensitive declaration name. A missing, ambiguous, inaccessible or unselected module, a wrong category, a project-declared target or more than one target is an error, and there is no fallback by display name or enumeration order.

§ 6(15) An override is per property: each supplied member is checked against the same schema as source, absent members inherit by canonical source identity, an identical value is silent, and a changed value produces one warning naming the property, the source value and location, the project value and location, and the effective Target/Variant. An invalid override is an error with no fallback to the source value. The project has precedence only over the explicitly selected source declaration and may not weaken Target or Device constraints, forge capabilities or change `register[N]` semantics.

§ 6(16) An endpoint table may contain `name = "<Identifier>"`, which exports the effective endpoint to source as `Project.<name>`; duplicate exported names are errors, and `name` does not rename an overridden source declaration. Regions and resources have no `Project.*` export.

§ 6(17) Value encoding: enum members are the exact strings of the schema (for example `kind = "mmio"`, `read_effect = "non_destructive"`); `HardwareDomainAddress` and `HardwareDomainExtent` members accept a nonnegative TOML integer or a string holding exactly one unsigned decimal or `0x` hexadecimal literal with no whitespace, sign or exponent; `width`, `alignment`, `read_widths` and `write_widths` stay TOML integers. Symbolic `region`/`resource` members are bare strings naming manifest keys of that category, or inline selectors `{ module = "...", declaration = "..." }` naming source declarations. The project editor preserves comments and unrelated tables.

---

## § 7. `[project]`

§ 7(1) Every manifest contains exactly one `[project]` table.

§ 7(2) Its canonical schema is:

```text
ProjectSection {
    name: required ProjectName
    uuid: required ProjectUUID
    module: optional ModuleName
}
```

§ 7(3) Example:

```toml
[project]
name = "SEC Compiler Suite"
uuid = "550e8400-e29b-41d4-a716-446655440000"
```

§ 7(4) `name` is a non-empty TOML string.

§ 7(5) Leading or trailing whitespace is part of the human-readable name and should normally be diagnosed as suspicious rather than silently trimmed.

§ 7(6) `uuid` must parse as a valid non-nil RFC 9562 UUID.

§ 7(7) The optional `module` field is only the expected `ModuleName` override for a source module formed directly by `.sec` files in the Project root.

§ 7(8) `[project].module` is not:

- the Project identity;
- a Target name;
- a module search path;
- a list of Modules;
- an import prefix.

§ 7(9) Ordinary nested Modules are discovered from source directories and imports and are not declared through `[project].module`.

---

## § 8. Project version model

§ 8(1) Every Sec 0.1 Project manifest contains exactly one `[version]` table.

§ 8(2) Its canonical schema is:

```text
ProjectVersion {
    major: required VersionNumber
    minor: required VersionNumber
    revision: required VersionNumber
    build: required VersionNumber
    userdefined: optional UserDefinedVersion
    format: required VersionFormat
}
```

§ 8(3) `VersionNumber` is a non-negative TOML integer in the range:

```text
0 .. 9223372036854775807
```

§ 8(4) `major`, `minor`, `revision` and `build` are independent stored values.

§ 8(5) `build` is visible, explicit project data. It is not authoritative hidden compiler state.

§ 8(6) Changing `major`, `minor` or `revision` does not automatically reset, increment or otherwise modify `build`.

§ 8(7) The programmer may manually set `build` to a new valid value when a release series, synchronization process or other project workflow requires it.

§ 8(8) Sec does not require semantic-versioning semantics for these fields.

§ 8(9) The names `major`, `minor`, `revision` and `build` describe Sec's structured project version components.

§ 8(10) Example:

```toml
[version]
major = 1
minor = 0
revision = 3
build = 123
userdefined = "alpha"
format = "[major].[minor].[revision]-[userdefined].[build]"
```

§ 8(11) The example resolves to:

```text
1.0.3-alpha.123
```

---

## § 9. User-defined version component

§ 9(1) `userdefined` is an optional project-defined version component.

§ 9(2) Its purpose is to carry project-specific version classification such as:

```text
alpha
beta
rc1
windows
nightly
```

§ 9(3) A non-empty `userdefined` value must match:

```text
[A-Za-z0-9][A-Za-z0-9._-]*
```

§ 9(4) The value is inserted into the rendered version exactly as stored.

§ 9(5) The version formatter does not automatically add, remove or normalize punctuation around `userdefined`.

§ 9(6) Example:

```toml
userdefined = "windows"
format = "[major].[minor].[revision]-[userdefined].[build]"
```

may render:

```text
1.0.3-windows.123
```

§ 9(7) Another Project may choose:

```toml
userdefined = "alpha"
format = "[major].[minor].[revision]-[userdefined]-[build]"
```

and render:

```text
1.0.3-alpha-123
```

---

## § 10. Version format

§ 10(1) `version.format` defines the rendered version string.

§ 10(2) Sec 0.1 defines exactly these placeholders:

```text
[major]
[minor]
[revision]
[build]
[userdefined]
```

§ 10(3) Numeric placeholders render as ordinary unsigned base-10 text without leading zero padding, except that zero renders as `0`.

§ 10(4) `[userdefined]` renders the resolved user-defined component verbatim.

§ 10(5) All other characters in the format string are literal.

§ 10(6) A bracketed ASCII identifier that is not one of the placeholders in § 10(2) is a manifest error.

§ 10(7) A format referencing `[userdefined]` is invalid when the resolved version has no user-defined component.

§ 10(8) Sec 0.1 defines no conditional punctuation, optional groups or formatter directives inside a version format.

§ 10(9) Therefore the formatter must not silently remove separators when an optional component is absent.

§ 10(10) A resolved version format must produce a non-empty string.

§ 10(11) The rendered version is metadata and is not automatically used as a filesystem path or artifact filename.

---

## § 11. Target version overrides

§ 11(1) A Target may inherit the complete Project version or override selected components.

§ 11(2) Target overrides are declared under:

```toml
[target.<name>.version]
```

§ 11(3) The logical schema is:

```text
TargetVersionOverride {
    major: optional VersionNumber
    minor: optional VersionNumber
    revision: optional VersionNumber
    build: optional VersionNumber
    userdefined: optional string
    format: optional VersionFormat
}
```

§ 11(4) Resolution begins with `[version]`.

§ 11(5) Every field explicitly present in `[target.<name>.version]` replaces the corresponding Project field.

§ 11(6) Every omitted field is inherited.

§ 11(7) A target may explicitly clear an inherited `userdefined` component using:

```toml
userdefined = ""
```

§ 11(8) An empty target `userdefined` means "no resolved user-defined component". It is not a rendered empty component.

§ 11(9) If clearing `userdefined` causes the inherited format to reference an unavailable `[userdefined]`, the Target configuration is invalid until the Target also supplies a compatible format.

§ 11(10) Example using the Project release numbers with an independent Target build series:

```toml
[target.sec.version]
build = 421
userdefined = "alpha"
```

§ 11(11) Example of a fully independent Target version:

```toml
[target.lsp.version]
major = 0
minor = 8
revision = 2
build = 97
userdefined = "beta"
format = "[major].[minor].[revision]-[userdefined].[build]"
```

§ 11(12) A Target's resolved version is a Target property and does not vary implicitly between its Variants.

§ 11(13) Operating system, architecture and Variant identity are separate build metadata.

§ 11(14) Sec never inserts the Variant or OS into a version string unless the programmer explicitly places equivalent text in `userdefined` or otherwise chooses a version format containing that text literally.

---

## § 12. Project version example for a suite

§ 12(1) A Project containing several independently buildable tools may use:

```toml
[project]
name = "SEC Compiler Suite"
uuid = "550e8400-e29b-41d4-a716-446655440000"

[version]
major = 1
minor = 0
revision = 3
build = 123
userdefined = "alpha"
format = "[major].[minor].[revision]-[userdefined].[build]"

[target.sec]
kind = "command"
source = "cmd/sec"
artifact = "sec"
variants = ["linux-amd64", "windows-amd64"]

[target.sec.version]
build = 421

[target.lsp]
kind = "command"
source = "cmd/lsp"
artifact = "sec-lsp"
variants = ["linux-amd64", "windows-amd64"]

[target.lsp.version]
major = 0
minor = 8
revision = 2
build = 97
userdefined = "beta"
```

§ 12(2) In this example:

```text
Project human name
    SEC Compiler Suite

Project UUID
    one stable identity for the complete source tree

Target sec
    independently buildable product

Target lsp
    independently buildable product

compiler/parser
lsp/protocol
etc.
    ordinary logical source Modules
```

---

## § 13. Source directories and logical Modules

§ 13(1) Module semantics are owned by `rules/projects/modules.md`.

§ 13(2) For project layout purposes, one source directory containing applicable `.sec` files forms one source Module.

§ 13(3) The complete logical location is the canonical import path.

§ 13(4) Intermediate organizational directories do not require special manifest declarations.

§ 13(5) Example:

```text
compiler/
    lexer/
        lexer.sec
    parser/
        parser.sec

lsp/
    protocol/
        protocol.sec
    workspace/
        workspace.sec
```

§ 13(6) The leaf source files may declare:

```sec
module lexer
module parser
module protocol
module workspace
```

§ 13(7) Their canonical project import paths remain:

```text
compiler/lexer
compiler/parser
lsp/protocol
lsp/workspace
```

§ 13(8) The compiler must never identify these Modules only by their short `ModuleName`.

§ 13(9) Project-local `ModuleIdentity` incorporates the Project import-root identity derived from the stable Project UUID.

§ 13(10) A Project may use arbitrary ordinary organizational paths such as:

```text
compiler
lsp
inventory
domain
application
services
features
components
adapters
infrastructure
```

§ 13(11) Such directory names receive no language semantics unless another normative rule explicitly reserves one.

---

## § 14. Project-root source files

§ 14(1) `.sec` files may exist directly in the Project root.

§ 14(2) Those files form one root source Module.

§ 14(3) For a root library Module, the expected `ModuleName` is:

1. `[project].module` when present;
2. otherwise `[project].name` only when the complete ProjectName is a valid Sec `ModuleName`.

§ 14(4) Example:

```toml
[project]
name = "codec"
uuid = "..."
module = "codec"
```

§ 14(5) Root source files then declare:

```sec
module codec
```

§ 14(6) A human-readable ProjectName such as:

```text
SEC Compiler Suite
```

is not required to be a valid ModuleName.

§ 14(7) When root source files form a library Module and the ProjectName is not a valid ModuleName, `[project].module` is required.

§ 14(8) A root minimal command Target may instead use:

```sec
module main
```

with Target source:

```toml
source = "."
```

§ 14(9) One root source directory cannot simultaneously be `module main` and a differently named root library Module.

---

## § 15. Reserved and recognized directories

### § 15.1 Reserved directories

§ 15.1(1) The following Project-root directory names are reserved:

```text
cmd
bin
.sec
```

### § 15.2 `cmd`

§ 15.2(1) `cmd` is the canonical source root for executable and firmware entry Targets.

§ 15.2(2) Example:

```text
cmd/
    sec/
        main.sec
    lsp/
        main.sec
```

§ 15.2(3) `.sec` files may not exist directly in `cmd/`.

§ 15.2(4) Each child entry directory is an ordinary source Module and normally declares:

```sec
module main
```

§ 15.2(5) Reusable implementation code should normally live in ordinary non-entry Modules.

### § 15.3 `bin`

§ 15.3(1) `bin` is reserved for generated build output.

§ 15.3(2) `bin` is never a project source Module.

§ 15.3(3) Imports from `bin/...` are invalid.

§ 15.3(4) Project `.sec` source files below `bin` are invalid project source.

§ 15.3(5) `sec clean` may remove compiler-owned outputs whose ownership is known.

§ 15.3(6) The compiler must not delete unknown user files merely because they are below `bin`.

### § 15.4 `.sec`

§ 15.4(1) `.sec` stores the manifest and compiler/tooling project state.

§ 15.4(2) Source Modules must not be declared below `.sec`.

### § 15.5 `internal`

§ 15.5(1) `internal` is recognized as an access-control path marker.

§ 15.5(2) It is not a general code-organization mechanism.

§ 15.5(3) It is optional.

§ 15.5(4) Project authors may organize logical code directly under paths such as `compiler/`, `lsp/`, `inventory/` or other ordinary directories instead of placing everything below `internal/`.

§ 15.5(5) Whenever `internal` occurs, its import-access semantics are mandatory and are defined by `rules/projects/modules.md`.

§ 15.5(6) `.sec` files may not exist directly in an `internal` marker directory.

§ 15.5(7) The path segment remains part of the canonical import path but does not become the short source `ModuleName`.

### § 15.6 `testdata`

§ 15.6(1) `testdata` is recognized as a directory for test material at any depth of the Project.

§ 15.6(2) `.sec` files below a `testdata` directory are not source Modules of the Project. The path and module-name rules for Project sources do not apply to them.

§ 15.6(3) Test material is not normative. It is corrected when a rule changes.

---

## § 16. Standard library and platform roots

§ 16(1) Standard-library and compiler platform resolution is not ordinary project-local shadowing.

§ 16(2) Standard-library Modules use their canonical logical paths directly, for example:

```sec
import "io"
import "net/http"
```

§ 16(3) The compiler-reserved platform import root is:

```text
platform
```

§ 16(4) Example:

```sec
import "platform/linux/amd64"
```

§ 16(5) A project-local Module must not silently replace a canonical standard-library Module or compiler-reserved platform Module with the same import path.

§ 16(6) Detailed import-root precedence and `ModuleIdentity` semantics are owned by `rules/projects/modules.md`.

---

## § 17. Targets

§ 17(1) A Target is declared under:

```toml
[target.<name>]
```

§ 17(2) `<name>` is a `ProjectKey`.

§ 17(3) Initial Target kinds are:

```text
command
library
firmware
test
```

§ 17(4) The logical Target schema is:

```text
TargetDefinition {
    kind: required TargetKind
    source: required ProjectRelativeModulePath
    artifact: optional string
    variants: required non-empty list<ProjectKey>
    version: optional TargetVersionOverride
    parameters: optional map<string, CompileTimeParameterValue>
    build_counter: optional BuildCounterDefinition
    output: optional ProjectRelativeArtifactPath
    variant_overrides: optional map<ProjectKey, TargetVariantOverride>
}
```

§ 17(5) `source` identifies the Target's entry Module directory relative to the Project root.

§ 17(6) The complete source graph is derived by resolving imports.

§ 17(7) The manifest must not contain a manually maintained list of every Module used by a Target.

§ 17(8) `artifact` is the artifact base name.

§ 17(9) When omitted, the Target name is the default artifact base name.

§ 17(10) A Target owns logical product identity, entry Module, Target kind, artifact base name, selected Variants, optional version overrides, Target-specific settings and build-number behavior.

§ 17(11) The Target source and Target kind do not vary per Variant.

§ 17(12) If two outputs require different entry Modules or are semantically different products, they are different Targets.

§ 17(13) `output` replaces the derived output path of § 26(1) for the Target; § 26(7)–(10) define it (MD-164).

---

## § 18. Test Target boundary

§ 18(1) Ordinary language test declarations and `sec test` do not require a manifest Target of kind `test`.

§ 18(2) `sec test` creates a `TestCompilationPlan` according to the testing rulebooks.

§ 18(3) The manifest `test` Target kind denotes an explicitly buildable test-oriented product or artifact.

§ 18(4) A test Target does not grant friend visibility or change ordinary Module access rules by itself.

---

## § 19. Variants

§ 19(1) Reusable Variants are declared under:

```toml
[variant.<name>]
```

§ 19(2) `<name>` is a `ProjectKey`.

§ 19(3) Example:

```toml
[variant.linux-amd64]
os = "linux"
arch = "amd64"
abi = "gnu"

[variant.macos-arm64]
os = "macos"
arch = "arm64"

[variant.windows-amd64]
os = "windows"
arch = "amd64"
abi = "msvc"
```

§ 19(4) Canonical operating-system names include:

```text
linux
windows
macos
freebsd
netbsd
baremetal
freertos
```

§ 19(5) The source-level operating-system name is `macos`, not `darwin`.

§ 19(6) Canonical architecture names initially include:

```text
amd64
arm64
arm32
riscv32
```

§ 19(7) A Variant may additionally declare fields owned by the target/profile rules, including:

```text
cpu
features
abi
toolchain
profile
```

§ 19(7a) `cpu` names one processor of the Variant's architecture and `features` lists CPU features to enable beyond that processor's own (`rules/platform/platform_model.md` § 6):

```toml
[variant.server]
os = "linux"
arch = "amd64"
cpu = "x86-64-v3"
features = ["aes"]
```

Both keys are also accepted in `[target.<name>]` and `[target.<name>.variant.<variant-name>]`. Each follows the scope order of § 25(2): a more specific scope replaces the value. An omitted `cpu` selects the architecture's generic processor. A name that the architecture does not have, and a repeated or empty feature name, is a configuration error.

§ 19(7b) `abi` states the ABI of the Variant's platform. Every registered platform has one ABI (`sec platform target info` shows it), which applies when `abi` is omitted. It may be named as the registry does or by the environment that ends the target triple, so `linux-riscv64` accepts both `lp64d` and `gnu`. Naming another one is a configuration error; the compiler never builds for a different ABI than the one requested.

§ 19(8) Project manifests express toolchain intent.

§ 19(9) Machine-specific SDK paths, compiler installation paths and local toolchain paths belong in user or CI configuration rather than the portable Project manifest.

§ 19(10) Variant-specific project settings do not create a different ProjectUUID or Target identity.

§ 19(11) (MD-139, accepted 2026-11-20) The `profile` field of `[variant.<name>]` selects the **target profile**, not a build profile: `hosted`, `rtos`, `baremetal`, or a registered derived target profile with exactly one base family (`rules/platform/target_profiles.md` § 41). `[target.<name>].profile` and `[target.<name>.variant.<variant-name>].profile` select it for a Target and a Target-specific Variant. When every scope omits it, the target registry's explicit default for the concrete target applies.

§ 19(12) Allocation policy is selected by an optional table with the same keys in each scope:

```toml
[variant.board-m4.allocation]
mode = "embedded-arena"
provider = "board-primary-arena"

[target.firmware.allocation]
mode = "noalloc"

[target.app.variant.linux-amd64.allocation]
mode = "hosted"
```

§ 19(13) `mode` is `hosted`, `embedded-arena` or `noalloc`. `provider` names a provider identity in the selected target's verified provider catalog; naming it creates no provider. `provider` together with `mode = "noalloc"` is contradictory. Unknown keys, invalid modes and empty provider names are configuration errors.


**Amendment MD-151 (2026-11-24, owner accepted revision 1 as written, `rules/corrections/applied/MD-151-system-heap-provider-proposal-20261124-20261124.md` § 2(3)).** Catalog records, including `sec.system-heap.v1`, are maintained compiler/toolchain target metadata (`rules/platform/target_profiles.md` § 41A); `provider` references a record's identity through this syntax and can neither create nor override one. MD-151 adds no manifest key.

§ 19(14) The target profile and allocation table follow the scope order of § 25(2) items 4–6: reusable Variant, then Target, then Target-specific Variant. A higher scope replaces a lower one only where the target property's mutability class permits it.

§ 19(14a) (MD-152, owner decision 2026-12-13, `rules/corrections/applied/MD-152-strict-bounded-memory-policy-correction-20261213.md` § 2) The allocation table of § 19(12) accepts the optional key `bounded_memory`. Its only values are `permissive` and `strict`:

```toml
[variant.board-m4.allocation]
mode = "embedded-arena"
provider = "board-primary-arena"
bounded_memory = "strict"
```

The policy is independent of the target-profile family, of `mode` and of `provider`. Neither `baremetal` nor `embedded-arena` implies `strict`, and naming a provider establishes no capacity guarantee. When no scope sets the key, the policy is `permissive`, unless the target or platform declares `strict` mandatory. The key follows the scope order and mutability classes of § 19(14). A project scope that sets `permissive` where the target or platform requires `strict` is a configuration error. Any other value is a configuration error. Build profiles (§ 19(15)) cannot change the policy, and no CLI option selects it. Resolution, plan freezing and the strict obligations are defined in `rules/platform/target_profiles.md` § 41B and `rules/memory/arena.md` § 114A.

§ 19(15) `[build].profile`, `[profile.<name>]` and `sec build --profile` keep selecting build-option profiles (§ 22). They never alias or override the target profile, and a build profile cannot enable allocation.

§ 19(16) (MD-021, accepted 2026-11-20) A Variant may select C-binding facts: `c_runtime` (target C-runtime family), `c_runtime_version` (the target's verified API/ABI baseline, `MAJOR.MINOR[.PATCH]`; unknown when absent, never taken from the host) and `c_bindings = { id = "...", version = "...", environment = "..." }` where `id` is required, `version` is an exact (`=1.0.0`) or comparator-conjunction constraint and `environment` names a key in that package. Unknown fields and invalid constraints are configuration errors (`rules/platform/platform_model.md` § 31).

---

## § 20. Build command behavior

§ 20(1) The canonical Target build command is:

```text
sec build <target>
```

§ 20(2) It builds every Variant listed by the Target unless command-line filtering narrows the set.

§ 20(3) Example:

```text
sec build sec
```

§ 20(4) Filters may include:

```text
sec build sec --variant linux-amd64
sec build sec --os linux
sec build sec --arch amd64
sec build sec --profile debug
```

§ 20(5) Filters select configured Variants.

§ 20(6) They do not silently create undeclared Variants.

§ 20(7) By default, the tool attempts every selected Variant and reports an aggregate result.

§ 20(8) `--fail-fast` may stop after the first failed Variant.

§ 20(9) The command exits unsuccessfully if any requested Variant fails.

---

## § 21. CompilationPlan integration

§ 21(1) Every selected Target-and-Variant pair produces one concrete `CompilationPlan`.

§ 21(2) Conceptually, Project resolution contributes at least:

```text
CompilationPlan {
    ProjectUUID
    ProjectName
    Target
    Variant
    ResolvedVersion
    SourceGraph
    OS
    Architecture
    ABI
    CPU
    CPUFeatures
    Profile
    CompilerOptions
    CompileTimeParameters
    OutputDirectory
    LinkConfiguration
}
```

§ 21(3) This list defines project-model inputs and does not replace the complete `CompilationPlan` contract owned by the compiler/platform rulebooks.

§ 21(4) The compiler may reuse target-independent work only when reuse is sound for the complete plan-sensitive dependency model.

§ 21(5) Variant-specific source selection, layout and lowering occur before architecture-specific assumptions may be committed.

§ 21(6) A multi-Variant build is not one polymorphic CompilationPlan.

§ 21(7) Diagnostics for a plan-specific failure should identify the affected Target and Variant.

§ 21(8) Resolved MLIR dialect identities and versions used by the program (`rules/projects/modules.md` § 28) are part of the CompilationPlan.

---

## § 22. Profiles and compiler options

§ 22(1) Compiler options configure compilation behavior.

§ 22(2) They are distinct from program compile-time parameters.

§ 22(3) Project defaults may be declared under `[build]`.

Example:

```toml
[build]
profile = "release"
diagnostics = "default"
ownership_bookkeeping = "allowed"
```

§ 22(4) Profiles are reusable named compiler-option groups.

Example:

```toml
[profile.release]
optimization = "speed"
debug = "line"
strip = true

[profile.debug]
optimization = "none"
debug = "full"
strip = false
```

§ 22(5) Profile names are `ProjectKey` values.

§ 22(6) (MD-164, owner decision 2026-12-29, `rules/corrections/applied/MD-154-MD-158-MD-164-policy-and-project-configuration-correction-20261229-20261229.md` § 4.) The compiler-option set is compiler-versioned and typed. Sec 0.1.1 has these options:

| Key | TOML type | Values | When unset |
| --- | --- | --- | --- |
| `optimization` | string | `none`, `speed`, `size` | `none` |
| `debug` | string | `none`, `line`, `full` | `none` |
| `debug_placement` | string | `embedded`, `separate` | `embedded` |
| `strip` | boolean | `true`, `false` | `false` |
| `lto` | string | `none`, `thin`, `full` | `none` |
| `diagnostics` | string | `minimal`, `default`, `mentor`, `strict` | the preset and fallback rules of `rules/tooling/diagnostics.md` § 18 |
| `ownership_bookkeeping` | string | `allowed`, `forbidden` | `allowed`, unless the target or platform makes `forbidden` mandatory |

`[build]` gives defaults, and `[profile.<name>]` may set the same options. `[build].profile` selects a build-option profile; it is not itself an option of a profile.

§ 22(7) An unknown key, a wrong TOML type, a value outside the table and a key in a scope that does not take it are configuration errors. Sec 0.1 has no extension mechanism for compiler options. Manifest sections that another rulebook owns are not compiler options and stay valid.

§ 22(8) `optimization` is a goal. `none` asks for no voluntary optimization, `speed` puts run-time performance first and `size` puts a compact artifact first. No level changes the meaning of the source, disables a mandatory check, skips a required transformation or selects FastMath.

§ 22(9) `debug` selects `None`, `LineTables` or `Full`, and `debug_placement` the placement of the payload (`rules/compiler/debug_information.md`). Generation, placement and stripping are separate operations: stripping the runtime image keeps a separate companion at its requested level. A combination that would silently drop the requested payload is an error.

§ 22(10) `lto` selects no, thin or full link-time optimization (`rules/compiler/linking.md` §§ 47–48). A mode, level or placement that the selected target or toolchain does not support is a configuration error. It is never replaced by a weaker one.

§ 22(11) `ownership_bookkeeping` states whether the compiler may introduce dynamic ownership state (`rules/memory/destruction.md` § 11.2). The target and platform side is `rules/platform/target_profiles.md` § 41C.

§ 22(12) `backend` is not an option: Sec has one compilation track (MD-101). `warnings` is replaced by `diagnostics`. `bounds_checks` and `overflow_checks` are editor settings (§ 23(5)). Each of these keys under `[build]` or `[profile.<name>]` is an error that names what to write instead; none of them is kept as an alias.

§ 22(13) A build profile is a named group of options. It is neither a built-in release or debug kind nor a target profile (§ 19(15)). The same options resolve for ordinary builds and test builds.

---

## § 23. Project analysis and tooling settings

§ 23(1) Project-wide analysis and tooling resource settings may be declared in their owning manifest sections.

§ 23(2) The currently defined closure/LSP budget setting remains:

```toml
[analysis]
lsp_depth = "interactive"
```

§ 23(3) Supported values and reload behavior are owned by `rules/analysis/closure_analysis.md` and `rules/tooling/lsp.md`.

§ 23(4) Resource and precision settings must not disable required language safety analysis.

§ 23(5) (MD-164) `[analysis]` also takes two booleans, both `true` when unset:

```toml
[analysis]
lsp_depth = "interactive"
bounds_checks = true
overflow_checks = true
```

They control only optional bounds and overflow analysis in the editor, within the selected `lsp_depth`. With `false` the LSP may leave that analysis out, and it must not present analysis it left out as a proof. Neither key affects `sec check`, compilation, Semantic IR, lowering or the running program: the mandatory bounds and arithmetic checks always apply.

---

## § 24. Compile-time parameters

§ 24(1) Compile-time parameters are typed program configuration values supplied by project/build configuration.

§ 24(2) They are not compiler options.

§ 24(3) They are not textual preprocessor macros.

§ 24(4) The Project declaration is:

```toml
[parameters]
telemetry = false
maximum_connections = 1000
product_name = "Shop"
```

§ 24(5) Sec 0.1 project parameters may use these TOML scalar kinds:

```text
bool
integer
float
string
```

§ 24(6) Arrays, inline tables, date/time values and nested parameter tables are not Sec 0.1 compile-time parameter values unless a later rule extends the model.

§ 24(7) The first declaration of a parameter under project `[parameters]` establishes its configuration type.

§ 24(8) Target-specific overrides use:

```toml
[target.shop.parameters]
maximum_connections = 2000
```

§ 24(9) Variant-specific overrides use:

```toml
[variant.windows-amd64.parameters]
native_service = true
```

§ 24(10) Target-and-Variant-specific overrides use:

```toml
[target.shop.variant.windows-amd64.parameters]
service_name = "ShopService"
```

§ 24(11) Every override must preserve the original parameter type.

§ 24(12) An override must not introduce a parameter that has no project-level declaration unless a later rule explicitly permits scoped parameter declarations.

§ 24(13) Compile-time parameters must not contain secrets.

§ 24(14) They may appear in generated machine code, IR, object files, debug information or caches.

§ 24(15) Passwords, private keys and authentication tokens belong in runtime or protected external configuration.

§ 24(16) Exact Sec source syntax for reading compile-time parameters is owned separately.

---

## § 25. Configuration precedence

§ 25(1) Settings are merged from least specific to most specific.

§ 25(2) The canonical ordinary build-setting precedence is:

```text
1. compiler defaults
2. project [build] settings
3. selected profile
4. reusable Variant settings
5. Target settings
6. Target-specific Variant settings
7. command-line overrides
```

§ 25(3) A more specific value replaces a less specific value only when that option's type and owning semantics permit replacement.

§ 25(4) Command-line overrides affect only the current invocation unless a command explicitly performs a manifest-editing operation.

§ 25(5) Ordinary `sec build` overrides do not rewrite the manifest.

§ 25(5a) (MD-164) The options of § 22(6) follow this order. Profile selection, diagnostic rule and category policy, and mandatory target or platform constraints keep their own rules. A less strict project value never overrides a mandatory constraint.

§ 25(6) Version resolution uses the separate rules in §§ 8–11 and build-number rules in §§ 27–30 rather than generic compiler-option precedence.

§ 25(7) Native dependency provider lists follow the scope order and replacement rules of § 55.3, not the generic option merge: profiles and command-line overrides select no native provider.

---

## § 26. Build output

§ 26(1) Default output layout is:

```text
bin/<target>/<variant>/<profile>/<artifact>
```

§ 26(2) Example:

```text
bin/
    sec/
        linux-amd64/
            release/
                sec
        windows-amd64/
            release/
                sec.exe
```

§ 26(3) Platform-appropriate filename extensions are applied by target tooling.

§ 26(4) Outputs remain separated by Target, Variant and Profile.

§ 26(5) One Variant must not overwrite another Variant's output.

§ 26(6) Artifact naming must not use ProjectName as an implicit filesystem path component.

§ 26(7) (MD-164) `[target.<name>].output` replaces the derived path with one artifact path, relative to the Project root:

```text
bin/myapp            valid
/opt/myapp           invalid: absolute
../../myapp          invalid: leaves the Project
bin/../myapp         invalid: contains ..
```

§ 26(8) The path must not be absolute, rooted or drive-relative and must have no `..` component. The real destination must also lie inside the Project root: existing path components are checked, including symbolic links and equivalent mechanisms. Containment holds until the artifact is published, and a destination that cannot be verified is an error.

§ 26(9) The naming rules of § 26(3) still apply. After naming, no two artifacts of the Targets, Variants and Profiles may have the same path. A fixed `output` that would serve more than one such combination is a configuration error; there is no path template.

§ 26(10) Output paths are validated before any output is created or replaced. The diagnostic names the path, its scope and the reason.

---

## § 27. Build component and manual control

§ 27(1) `build` is the fourth canonical numeric version component.

§ 27(2) The authoritative stored Project build value is:

```toml
[version]
build = <number>
```

§ 27(3) A Target that uses an independent Target build sequence stores it explicitly as:

```toml
[target.<name>.version]
build = <number>
```

§ 27(4) There is no authoritative hidden build counter in `.sec/state/build-counters.toml`.

§ 27(5) A programmer may edit an authoritative build value manually.

§ 27(6) Manual edits are not considered corruption merely because the value moves backward, jumps forward or is reset.

§ 27(7) Such edits deliberately redefine the next automatic-counter baseline.

§ 27(8) Tooling must therefore read the current manifest value before allocating an automatic candidate.

§ 27(9) The compiler must not infer a reset merely from a changed `major`, `minor` or `revision`.

---

## § 28. Automatic build counter

§ 28(1) A Target may enable automatic build-number advancement.

§ 28(2) Existing Sec 0.1 syntax is retained:

```toml
[target.shop.build_counter]
enabled = true
scope = "target"
```

§ 28(3) Supported scopes are exactly:

```text
target
project
```

§ 28(4) `target` is the default when `scope` is omitted.

### § 28.1 Target scope

§ 28.1(1) `scope = "target"` uses the Target's explicit local version build field as the authoritative stored counter.

§ 28.1(2) Therefore this configuration requires:

```toml
[target.shop.version]
build = 142
```

§ 28.1(3) Inheriting `[version].build` is not sufficient for a Target-scoped automatic counter because the manifest would otherwise contain no visible Target-local counter to adjust manually.

### § 28.2 Project scope

§ 28.2(1) `scope = "project"` uses `[version].build` as the authoritative shared counter.

§ 28.2(2) A Target configured with project-scoped automatic build numbering must not also declare a conflicting local `target.<name>.version.build`.

§ 28.2(3) A project-scoped build candidate becomes the resolved Target build component for that invocation.

§ 28.2(4) Several Targets may deliberately share one project build sequence.

---

## § 29. Build-number allocation and commit

§ 29(1) For an automatic counter, the candidate number is:

```text
stored build + 1
```

§ 29(2) Overflow beyond the maximum `VersionNumber` is a build-configuration error.

§ 29(3) One logical Target build allocates at most one candidate number.

§ 29(4) If one command builds several Variants of the same Target, every selected Variant uses the same candidate.

§ 29(5) A filtered build is still a logical build and may consume a build number on success.

§ 29(6) The authoritative manifest build value is updated only after every requested Variant succeeds.

§ 29(7) If any requested Variant fails:

- the candidate is not committed;
- the manifest remains unchanged;
- the next build attempt may reuse the same candidate.

§ 29(8) Automatic build-number mutation must be serialized for the affected authoritative counter.

§ 29(9) Compiler-owned lock files or temporary transactional metadata may exist under `.sec/state/`, but they are not authoritative counter storage.

§ 29(10) The implementation must:

1. determine the authoritative manifest build field;
2. acquire the corresponding project/Target build-counter lock;
3. parse the current manifest and read the committed value;
4. reserve `value + 1` for the invocation;
5. resolve the complete Target version using that candidate;
6. build every requested Variant;
7. verify that the relevant manifest version field has not been externally changed since reservation;
8. on complete success, update only the authoritative build field using a syntax-aware atomic manifest edit;
9. on failure or concurrent manifest change, leave the manifest value unchanged;
10. release the lock.

§ 29(11) Automatic build-number editing must preserve manifest comments and unrelated formatting.

§ 29(12) If the manifest commit cannot be completed safely after successful compilation, the build invocation fails and must not present the candidate as a committed build number.

---

## § 30. Explicit build numbers

§ 30(1) CI or release tooling may provide an explicit build component:

```text
sec build shop --build-number 2841
```

§ 30(2) An explicit build number:

- must satisfy `VersionNumber`;
- replaces the resolved `Build` component for the current invocation;
- is used by every selected Variant of the Target;
- does not advance or rewrite the Project or Target manifest build value;
- participates in rendered version resolution;
- participates in artifact/cache identity wherever the resolved version affects output.

§ 30(3) An explicit build number takes precedence over automatic counter allocation for that invocation.

§ 30(4) The command must not reserve or commit an automatic build number when `--build-number` is supplied.

§ 30(5) An explicit number may therefore reproduce an earlier build identity without mutating the manifest.

---

## § 31. Rendered version during a build

§ 31(1) Version formatting occurs after the final build component has been selected.

§ 31(2) Therefore an automatic candidate or explicit CLI build number is visible through `[build]` substitution in the rendered version for that invocation.

§ 31(3) Example manifest:

```toml
[version]
major = 1
minor = 0
revision = 3
build = 122
userdefined = "alpha"
format = "[major].[minor].[revision]-[userdefined].[build]"
```

§ 31(4) An automatic successful candidate `123` renders:

```text
1.0.3-alpha.123
```

§ 31(5) The stored manifest is then updated to:

```toml
build = 123
```

§ 31(6) A failed build renders its candidate internally for compilation but does not commit that candidate to project state.

---

## § 32. Build metadata

§ 32(1) The compiler/toolchain should expose typed compile-time build metadata through the separately defined compiler-known/core build-metadata API.

§ 32(2) Required conceptual facts include:

```text
ProjectUUID
ProjectName
TargetName
VariantName
VersionMajor
VersionMinor
VersionRevision
VersionBuild
VersionUserDefined when present
VersionRendered
OperatingSystem
Architecture
Profile
SourceRevision when available
DirtySourceStatus when available
```

§ 32(3) These facts are structured values, not textual macro substitution.

§ 32(4) The exact Sec source declarations are owned by the rulebook that defines the build-metadata API.

§ 32(5) Project version and build are no longer separate unrelated stores: `build` is an explicit version component, while still remaining separately addressable as structured metadata.

§ 32(6) Current time is not embedded by default.

§ 32(7) Build timestamps require explicit separately defined behavior because ambient time reduces reproducibility.

§ 32(8) The build-metadata API is `core.BuildInfo` with `BuildInfo.Current()` (MD-143; `rules/library/core-library.md` § 28, `rules/compiler/compiler_known_members.md` § 113B). Its `BuildProfile` and `TargetProfile` fields together replace the conceptual `Profile` of § 32(2); optional facts are `Option` values; §§ 33–34 govern its reproducibility and cache identity.

---

## § 33. Reproducible builds

§ 33(1) A reproducible build must resolve the same relevant `CompilationPlan` inputs.

§ 33(2) A command requesting reproducibility must not silently allocate a new automatic build number.

§ 33(3) `--build-number` may be used to provide the original build component without rewriting the manifest.

§ 33(4) Source revision and dirty-source status are metadata only when available and requested/defined by the owning build-metadata contract.

§ 33(5) No compiler-host timestamp is an implicit reproducibility input.

---

## § 34. Build and cache identity

§ 34(1) Build caches must include every input that may affect semantic or generated output.

§ 34(2) Relevant project inputs include at least:

- compiler/toolchain compatibility identity;
- ProjectUUID;
- Target identity;
- Variant identity;
- resolved platform/ABI/CPU features;
- selected Profile;
- compiler options;
- compile-time parameters;
- resolved version fields when observable in generated output or build metadata;
- source hashes;
- dependency hashes;
- selected platform-module hashes;
- target directives;
- relevant `CompilationPlan` capability state.

§ 34(3) ProjectName is not a substitute for ProjectUUID in semantic project identity.

§ 34(4) A Project rename must not by itself turn every Module into a different logical Module.

§ 34(5) Changing ProjectUUID intentionally invalidates project-identity-dependent cache/module identities.

§ 34(6) Cache reuse remains governed by the incremental-compilation rulebook. A cache is never canonical truth.

§ 34(7) The dialect identities and versions of § 21 are part of the build and cache identity; an incompatible environment invalidates reused results.

§ 34(8) Resolved native dependencies take part in build and cache identity through their provider identities, versions, revisions and content fingerprints (§ 55.5).

---

## § 35. `sec init` purpose

§ 35(1) `sec init` creates or extends a Sec Project safely.

§ 35(2) It must be:

- additive;
- idempotent;
- conflict-aware;
- transactional;
- non-destructive.

§ 35(3) It must never overwrite an existing conflicting user file.

§ 35(4) It must never replace an existing valid manifest wholesale.

§ 35(5) It must never create a nested `.sec/sec.toml` inside an existing Project.

---

## § 36. Project discovery

§ 36(1) Project discovery searches the current directory and then parent directories for:

```text
.sec/sec.toml
```

§ 36(2) The nearest enclosing manifest defines the active Project.

§ 36(3) Discovery stops at filesystem/project boundaries defined by the tooling implementation only after no valid enclosing Project can exist.

§ 36(4) If no manifest exists, `sec init` may create a Project in the selected directory.

§ 36(5) If a manifest exists, `sec init` extends or validates that Project.

§ 36(6) It does not create another Project below it.

---

## § 37. New-project `sec init`

§ 37(1) When creating a new Project, `sec init` must create a complete valid `[project]` and `[version]` model.

§ 37(2) Unless the command receives explicit creation options, initial values are:

```toml
[project]
name = "<final project-directory name>"
uuid = "<new RFC 9562 UUIDv4>"

[version]
major = 0
minor = 1
revision = 0
build = 0
format = "[major].[minor].[revision].[build]"
```

§ 37(3) `userdefined` is omitted by default.

§ 37(4) A user may subsequently edit the human Project name without changing UUID.

§ 37(5) A Project creation interface may accept an explicit human-readable name, but it must still generate a UUID unless an explicitly supported import/migration operation provides one.

§ 37(6) The default application profile may create:

```text
.sec/sec.toml
cmd/<target>/main.sec
bin/
internal/
```

§ 37(7) `internal/` is only a recommended starting structure and is not required for ordinary Project organization.

§ 37(8) A minimal profile may create:

```text
.sec/sec.toml
main.sec
```

with a root command Target.

---

## § 38. `sec init module`

§ 38(1) A normal Module may be added with:

```text
sec init module inventory/orders
```

§ 38(2) This creates an appropriate source directory and starter source file without adding a manifest Target.

§ 38(3) Example output:

```text
inventory/orders/orders.sec
```

with:

```sec
module orders
```

§ 38(4) Intermediate directories are ordinary logical organization.

§ 38(5) An internal Module may be created through a path containing the recognized marker:

```text
sec init module inventory/internal/storage
```

§ 38(6) `sec init module` must apply module/path validation from `rules/projects/modules.md`.

---

## § 39. `sec init` Target creation

§ 39(1) A command Target may be added with:

```text
sec init command worker
```

§ 39(2) It creates an entry Module such as:

```text
cmd/worker/main.sec
```

§ 39(3) The starter file declares:

```sec
module main

fn main() int {
    return 0
}
```

§ 39(4) The manifest is extended additively with a compatible `[target.worker]` entry.

§ 39(5) Initial Target creation forms may include:

```text
sec init command <name>
sec init library <name>
sec init firmware <name>
sec init test <name>
```

§ 39(6) A creation command must not invent a second Project identity.

§ 39(7) A new Target inherits the Project version until a Target version override is explicitly introduced.

§ 39(8) Target-specific automatic build numbering is not enabled implicitly.

---

## § 40. Idempotence

§ 40(1) Repeating the same compatible `sec init` operation succeeds as a no-op.

§ 40(2) It must not duplicate:

- manifest tables;
- Target declarations;
- files;
- directories;
- version fields;
- UUIDs.

§ 40(3) Re-running `sec init` on an existing Project never regenerates its UUID.

---

## § 41. Existing manifest preservation

§ 41(1) When `.sec/sec.toml` already exists, `sec init` must:

- parse and validate it;
- preserve ProjectUUID;
- preserve ProjectName unless an explicit rename operation was requested;
- preserve version values unless an explicit version/build operation requested a change;
- preserve comments;
- preserve unknown but permitted extension sections;
- preserve user ordering and formatting when practical;
- add only requested missing sections or keys;
- reject incompatible existing declarations.

§ 41(2) It must not deserialize and rewrite the complete manifest in a way that destroys comments or formatting.

§ 41(3) Automatic build-number commits are also subject to the same syntax-aware preservation requirement.

---

## § 42. Existing files and conflicts

§ 42(1) `sec init` applies these rules:

```text
missing file
    create it

identical generated file
    no-op

compatible existing user file
    preserve it

conflicting existing file
    error and change nothing
```

§ 42(2) A conflict in any planned operation aborts the complete init transaction.

---

## § 43. Transactional init behavior

§ 43(1) Before applying an init operation, tooling must:

1. discover the Project;
2. read and validate the manifest;
3. inspect relevant existing files;
4. calculate the complete change plan;
5. detect every known conflict.

§ 43(2) If any planned operation conflicts, no operation is applied.

§ 43(3) The implementation must not create early files or directories and later discover an avoidable conflict that leaves a partial init operation.

§ 43(4) Where the host filesystem cannot provide one atomic transaction across all paths, the tool must use staging/rollback or another strategy that preserves the all-or-nothing programmer-visible contract as far as the host permits.

---

## § 44. Dry run

§ 44(1) `sec init` supports:

```text
sec init --dry-run
```

and corresponding subcommand dry-run behavior.

§ 44(2) Dry run performs discovery, parsing, validation and change planning but does not modify files.

§ 44(3) Dry-run output should identify planned creates, manifest edits and conflicts.

---

## § 45. Project-root invocation

§ 45(1) `sec init` may be invoked from any directory inside a Project.

§ 45(2) It operates on the single manifest found by upward Project discovery.

§ 45(3) It never creates:

```text
subdirectory/.sec/sec.toml
```

inside an existing Project.

---

## § 46. Dependency and linking boundary

§ 46(1) Native libraries, objects, import libraries, frameworks and search paths are project/package/build metadata resolved into the active `CompilationPlan`.

§ 46(2) FFI declarations carry symbol and ABI semantics and must not duplicate linker dependency metadata through ad-hoc per-function project configuration.

§ 46(3) Dependency acquisition/version-solving semantics that are not yet normatively defined are outside this revision.

§ 46(4) This rulebook must not be interpreted as permission for an implementation to invent package-manager semantics.

§ 46(4A) The native dependency and provider metadata of § 46(1) is specified by § 55.

§ 46(5) Analysis-contract packages (`rules/platform/ffi.md` § 57) are selected by the existing resolver; their authorization is § 54. Neither introduces package fetching, dependency solving or package-manager behavior.

---

## § 47. Architecture recommendations

§ 47(1) Sec does not require one application architecture.

§ 47(2) The compiler must not infer business meaning merely from ordinary directory names.

§ 47(3) Organize Modules by responsibility and reason for change.

§ 47(4) A Project may choose structures such as:

```text
compiler/
    lexer/
    parser/
    sema/

lsp/
    protocol/
    workspace/
```

or:

```text
inventory/
    orders/
    stock/
    storage/
```

§ 47(5) `internal` should be introduced where the import-access boundary is desired, not as a mandatory container for all implementation code.

§ 47(6) Directory names such as `utils`, `helpers`, `common`, `misc` or `shared` may receive mentor advice when they accumulate unrelated responsibilities.

§ 47(7) Such organization advice is not a language error.

---

## § 48. Project validation

§ 48(1) Project/compiler tooling validates at least:

- exactly one Project manifest governs the Project;
- no nested Project manifest exists;
- `[project]` exists exactly once;
- ProjectName is non-empty;
- ProjectUUID is a valid non-nil RFC 9562 UUID;
- `[version]` exists exactly once;
- all required numeric version fields are valid `VersionNumber`;
- version placeholders are known;
- `[userdefined]` references resolve;
- Target version inheritance resolves completely;
- automatic Target counters have explicit Target-local build storage;
- project-scoped counters do not conflict with Target-local build overrides;
- every source directory obeys module naming/membership rules;
- root-module declarations match the root project-module rules;
- reserved directories are used correctly;
- Target names are unique;
- Variant names are unique;
- Profile names are unique;
- Target source paths exist and form valid entry Modules;
- each Target has at least one configured Variant;
- every referenced Variant exists;
- Target and Variant settings are compatible;
- compiler options are known, correctly typed, in range and in a scope that takes them (§ 22(6)–(12));
- compile-time parameter override types match;
- output paths stay inside the Project and do not collide (§ 26(7)–(10));
- automatic build-number mutation can identify exactly one authoritative build field;
- init operations are conflict-free before application.

§ 48(2) Project diagnostics should identify:

- the violated project rule;
- the relevant manifest key or path;
- the invalid value;
- the expected form;
- a safe correction when one is known.

§ 48(3) Stable diagnostic IDs are allocated and transported according to `rules/tooling/diagnostics.md`.

§ 48(4) Native dependency tables are validated strictly under § 55.2(3), and resolution failures are reported under § 55.7(2).

---

## § 49. Required implementation model

§ 49(1) The implementation must represent Project identity independently from display name and filesystem path.

§ 49(2) At minimum, the resolved project layer must make these facts available without reparsing ad-hoc strings:

```text
ProjectUUID
ProjectName
ProjectRoot
ProjectVersion
Targets
Variants
Profiles
CompileTimeParameters
```

§ 49(3) Version formatting must operate on parsed structured version fields, not by parsing a precomposed version string back into components.

§ 49(4) Module resolution must consume ProjectUUID/import-root identity rather than ProjectName.

§ 49(5) Build-number mutation must use the parsed manifest syntax tree or an equivalently precise editing representation.

§ 49(6) Tooling must not use a hidden mutable counter as the authoritative value after revision 2.0.

---

## § 50. Required conformance tests

§ 50(1) Project tests must cover at least:

- creation of a new Project with human ProjectName and RFC 9562 UUID;
- UUID stability across repeated `sec init`;
- Project rename without UUID change;
- rejection of nil/invalid UUID;
- rejection of nested manifests;
- multi-Target suite Projects;
- ordinary Modules grouped below arbitrary logical directories;
- `internal` access-control behavior remaining separate from ordinary organization;
- project version parsing;
- Target version inheritance;
- Target numeric override;
- Target `userdefined` override;
- Target `userdefined = ""` clear behavior;
- unknown version placeholder rejection;
- missing `[userdefined]` rejection when format requires it;
- exact rendering of major/minor/revision/build;
- manual build reset/jump acceptance;
- no automatic build reset after major/minor/revision changes;
- Target-scoped counter requiring a Target-local build field;
- project-scoped counter using `[version].build`;
- failed automatic build leaving manifest unchanged;
- successful automatic build committing exactly one increment;
- multi-Variant Target build using one candidate number;
- parallel counter serialization;
- explicit `--build-number` leaving manifest unchanged;
- comment-preserving manifest build update;
- init dry run;
- init conflict rollback;
- no-op idempotent init;
- stable cache/module identity under Project directory moves.

§ 50(2) Tests that validate ModuleIdentity/import behavior should be shared with or reference the module conformance suite rather than duplicate a second independent module model.

---

## § 51. Governance boundary

§ 51(1) The primary implementation-governance owner for this rulebook is:

```text
governance/tooling_projects.yaml
```

§ 51(2) That fragment owns implementation tracking for:

- Project discovery;
- manifest parsing and validation;
- ProjectName and ProjectUUID;
- Project version parsing and rendering;
- Target version overrides;
- Target/Variant project configuration;
- build-number storage and mutation;
- `sec init`;
- project-file editing and preservation.

§ 51(3) Module semantics referenced by this book remain governed by the module/declaration governance owner rather than being duplicated into project tooling status.

§ 51(4) `CompilationPlan`, linking and compiler-pipeline implementation status remain governed by compiler/platform fragments.

§ 51(5) Diagnostic definition/output implementation status remains governed by `governance/errors_diagnostics.yaml`.

§ 51(6) LSP-specific project reload/editor behavior remains governed by `governance/tooling_lsp.yaml`.

§ 51(7) A governance audit for revision 2.0 must therefore synchronize affected integrations rather than copying their implementation status into this rulebook.

---

## § 52. Compatibility and superseded revision-1 rules

§ 52(1) Revision 2.0 preserves the existing:

- single-manifest model;
- Target model;
- Variant model;
- one-directory/one-Module project-layout input;
- `internal` access-control marker;
- `cmd`, `bin` and `.sec` reserved directories;
- `CompilationPlan` per Target-and-Variant model;
- transactional `sec init` model.

§ 52(2) Revision 2.0 changes the project-version/build model.

§ 52(3) The revision-1 hidden authoritative build-counter file:

```text
.sec/state/build-counters.toml
```

is superseded.

§ 52(4) Compiler-owned state below `.sec/state/` may still contain locks, transaction journals or other non-authoritative tooling state.

§ 52(5) Authoritative build values are now the explicit manifest `build` fields defined by this rulebook.

§ 52(6) Revision-1 wording that treats project version as an unspecified independent string is superseded by the structured `[version]` model.

§ 52(7) Revision-1 wording that might suggest `internal` is the preferred general organizational root is narrowed: `internal` is an access-control marker, while ordinary directories provide general logical organization.

---

## § 53. Normative summary

§ 53(1) A Sec Project is one complete source tree governed by exactly one `.sec/sec.toml`.

§ 53(2) A Project may contain many independently buildable Targets.

§ 53(3) Nested Project manifests are not supported in Sec 0.1.

§ 53(4) `[project].name` is human-readable and is not stable semantic identity.

§ 53(5) `[project].uuid` is the stable RFC 9562 project identity.

§ 53(6) `sec init` generates a UUIDv4 once and never regenerates it for an existing Project.

§ 53(7) Ordinary logical source organization uses Modules and canonical import paths; `internal` is only an access-control marker.

§ 53(8) `[project].module` is only the optional root source ModuleName override.

§ 53(9) Every Project has structured `major`, `minor`, `revision` and `build` version components.

§ 53(10) `userdefined` is optional and `format` explicitly defines rendered version spelling.

§ 53(11) Version formatting recognizes only `[major]`, `[minor]`, `[revision]`, `[build]` and `[userdefined]`.

§ 53(12) A Target may override Project version fields individually.

§ 53(13) Target version resolution is independent of platform Variant unless the programmer explicitly chooses version text that says otherwise.

§ 53(14) The authoritative build value is visible in the manifest.

§ 53(15) A programmer may manually change or reset a build value.

§ 53(16) Automatic build numbering increments the selected manifest build field transactionally and only commits after successful requested builds.

§ 53(17) Failed automatic builds do not commit the candidate build number.

§ 53(18) Explicit `--build-number` changes the current invocation only and does not mutate the manifest.

§ 53(19) Changing major, minor or revision never silently resets build.

§ 53(20) Ordinary Modules require no manifest entry unless they are also Target entry Modules.

§ 53(21) A Target is a logical product; a Variant is one concrete platform/build configuration.

§ 53(22) Every Target-and-Variant pair produces a concrete `CompilationPlan`.

§ 53(23) `sec init` is additive, idempotent, conflict-aware, transactional and non-destructive.

§ 53(24) Project tooling implementation status belongs in `governance/tooling_projects.yaml`, while modules, compiler plans, platform behavior, diagnostics and LSP behavior remain in their respective governance owners.

---

## Amendment stack budgets (MD-044, 2026-12-03)

Integrated from `rules/corrections/applied/MD-044-stack-budget-project-contracts-correction-2026-12-03-20261203.md` §§ 1–3, 6(1), 7(1)–(2), 9. `rules/analysis/stack_analysis.md` (Amendment stack budgets) owns physical-domain binding, platform constraints and validation; `rules/tooling/diagnostics.md` §§ 5(14)–5(15) owns the `C` configuration namespace.

**SB(1) Purpose.** A project may require a verified finite stack bound for a physical stack domain. A budget limits demand; it does not reserve memory, allocate a stack, select a scheduler or change the execution model. The selected CompilationPlan determines the platform, runtime, physical stack domains and resource facts; platform capacity and project policy stay independent. Budgets may vary by build profile, Variant, Target and Target-specific Variant without changing the source program. This section supplies the manifest producer of the existing immutable `StackBudget` model (`stack_analysis.md` § 59); it changes no stack-bound inference, adds no source declaration, runtime stack API or CLI budget option, and leaves the external/callable contract producers of MD-045 open.

**SB(2) Tables.** In increasing precedence: `[analysis.stack]`, `[profile.<name>.stack]`, `[variant.<name>.stack]`, `[target.<name>.stack]`, `[target.<name>.variant.<variant>.stack]`. For example:

```toml
[analysis.stack]
measurement = "machine"
main = 16384
thread = 8192

[profile.release.stack]
main = 8192

[variant.board-m4.stack]
main = 4096
interrupt = 1024

[target.controller.stack]
main = 3072

[target.controller.variant.board-m4.stack]
main = 2048
```

`[profile.<name>.stack]` belongs to the selected build-option profile (§ 22), not to a target-profile family. Variant, Target and Target-specific Variant tables must name valid declared project identities.

**SB(3) Fields.** The only fields are `measurement`, `main`, `thread`, `task` and `interrupt`, all optional. A domain field is a nonnegative TOML integer giving an exact byte count; zero is a finite zero-byte budget, not an absent one. Negative, non-integer and out-of-domain values, unit strings, booleans and unknown fields are invalid; nothing is rounded, truncated or unit-guessed. `measurement` accepts exactly `"machine"` and `"semantic"` and defaults to `"machine"` for its own table. A measurement field alone creates no budget, an omitted domain field creates no declaration at that scope (it does not remove an inherited budget), and there is no `unlimited` sentinel.

**SB(4) Measurement and precedence.** Each table has one measurement level for every budget it declares, so each declared selector yields a pair `(MeasurementLevel, MaximumBytes)` before merging; the default of SB(3) is local to the table and never inherited. Declarations merge per selector in the scope order of SB(2), following § 25: a more specific declaration replaces the whole earlier pair for that selector, a table cannot reinterpret an inherited byte limit at another level, and unmentioned selectors keep their earlier pair and provenance. With `[analysis.stack] measurement = "semantic", main = 16384, thread = 8192` and `[variant.board-m4.stack] main = 4096`, the effective main budget on `board-m4` is machine 4096 B while the inherited thread budget stays semantic 8192 B; other Variants keep the project defaults. This says nothing about whether either selector binds a physical domain.

**SB(5) Validation.** Manifest loading validates the typed schema and keeps source provenance. Invalid keys, values and measurements, and the inapplicable explicit Variant declarations of `stack_analysis.md` (Amendment stack budgets) SB-A(4), are mandatory configuration errors in the `C` namespace with the offending TOML span and scope or Variant when available; registry allocation follows `diagnostics.md` § 5(8) and reuses an equivalent existing identity. Unselected Variants must still have valid syntax. An invalid configuration cannot activate an invented or partial budget or publish a valid CompilationPlan; plan construction resolves the selected scope declarations and hands the validated, immutable budgets to stack analysis.

**SB(6) Identity and reuse.** Budget facts and proof reuse are compatible only with the selected CompilationPlan, canonical domain mapping, measurement level, platform/runtime identity and dependency fingerprints. A configuration edit invalidates the affected policy and validation results; a changed budget needs a fresh comparison, while an independent requirement proof may be reused under its existing compatibility rules.

## § 54. Analysis-contract trust

§ 54(1) Authorization of external analysis-contract packages (`rules/platform/ffi.md` § 57) is explicit and non-transitive. The default authorized set is empty. The manifest expresses it in these tables, in increasing precedence (§ 25):

```toml
[analysis.trust]
external_contracts = ["vendor.crypto-bindings"]

[profile.release.trust]
external_contracts = ["vendor.crypto-bindings"]

[variant.board-m4.trust]
external_contracts = ["vendor.hardware-bindings"]

[target.controller.trust]
external_contracts = ["vendor.hardware-bindings"]

[target.controller.variant.board-m4.trust]
external_contracts = []
```

`[profile.<name>.trust]` belongs to the selected build-option profile (§ 22), not to a target-profile family. The last example authorizes no external package for that Target and Variant.

§ 54(2) Schema 1 permits only `external_contracts` in these tables. Its value is an array of unique nonempty canonical package ID strings, never filenames, URLs, paths, wildcards, versions or policy expressions. An omitted field inherits the previous list; a present list replaces it completely, including an empty list. There is no implicit union and no transitive grant. The selected scope and source locations are retained. The list names trusted providers; the resolver independently selects the exact compatible version and fingerprint, and a newly resolved package version requires fresh validation and proof compatibility even when its provider stays authorized.

§ 54(3) A selected scope must refer to declared, valid project identities. All table syntax and value domains are always checked; only selected scopes activate authorization and compatibility checks. An authorized ID must resolve unambiguously to an eligible package in the selected plan; an absent or ambiguous selected package is a configuration error. A package may contain records irrelevant to the current plan, and authorization alone neither activates nor proves them. Definitions trusted by the compiler's own trust model (`CompilerTrusted`) need no project entry.

§ 54(4) An ordinary import, a transitive dependency, a library version match, an `unsafe` context or a declaration attribute never grants authority. An unauthorized external guarantee is unavailable to proof consumers. An unauthorized optional descriptor does not invalidate an otherwise valid program; a required proof that depends on it fails with an explanation. Invalid explicit trust configuration is a configuration (`C`) diagnostic, independent of proof satisfaction. No command-line override or environment-variable authorization exists.

§ 54(5) The normalized effective authorization set, the selected package identities, exact versions and fingerprints and the compatibility facts are frozen in or against the immutable CompilationPlan (`rules/platform/platform_model.md` § 23) and are available before dependent analysis proofs are published.

---

## § 55. Native library dependency metadata

### § 55.1 Ownership

§ 55.1(1) A logical native dependency states what a build needs and which compatibility requirements apply. A provider states a concrete implementation and its physical link inputs. The model `LogicalNativeDependency` → `CompilationPlan` → `ResolvedNativeDependency` → typed `LinkInput` (`rules/compiler/linking.md` §§ 5–6) is authoritative. There is no new Sec source syntax, per-function linker annotation, package manager, package fetching, dependency solver, automatic deployment or runtime loader enforcement.

§ 55.1(2) Native dependency metadata is permitted in the project's `.sec/sec.toml` and in the `c-bindings.toml` of an explicitly selected C binding package. Both use the same table schema. Platform-, runtime- and toolchain-owned native requirements remain authoritative under `rules/compiler/linking.md`. A binding package's metadata contributes only when that package and environment are selected; discovery activates nothing. A binding environment is not a general third-party package manager and does not change the restrictions on canonical C names.

§ 55.1(3) A binding package may declare a dependency, its requirements and eligible default providers. The project may select another compatible provider under the same logical name without restating the defaults. Requirements accumulate: a project selection or a more specific scope cannot weaken or discard a package's requirements or mandatory platform constraints. An incompatible replacement is an error, never a silent fallback to the default.

§ 55.1(4) A foreign declaration and its `@link_name` determine the foreign symbol and ABI, not a library path or dependency.

### § 55.2 Schema

```toml
[native.crypto]
required_version = ">=3.5.0, <4.0.0"

[[native.crypto.providers]]
id = "openssl.crypto"
os = "linux"
arch = "amd64"
abi = "gnu"
kind = "shared"
system = "crypto"

[[native.crypto.providers]]
id = "openssl.crypto"
os = "windows"
arch = "amd64"
abi = "msvc"
kind = "shared"
path = "vendor/openssl/lib/libcrypto.lib"
runtime_path = "vendor/openssl/bin/libcrypto-3-x64.dll"
```

§ 55.2(1) The example is illustrative; it does not state that the files or providers exist. The logical name is a case-sensitive `ProjectKey` in the native-dependency namespace. It is not a module name, foreign symbol, file name or provider identity. `required_version` is an optional nonempty native version constraint (§ 55.5); its absence guarantees no version. A dependency may state requirements without providers when the project or package defaults supply the selection. A provider list never changes the logical name.

§ 55.2(2) Provider fields:

| Field | Meaning |
|---|---|
| `id` | Canonical nonempty, case-sensitive implementation-component identity, separate from the logical name. Stated explicitly or obtained from the authoritative selected system or platform provider registry; never inferred from a file name. |
| `os`, `arch`, `abi` | Optional target selectors, normalized by the target registry. Every stated selector must match; an omitted one restricts nothing. |
| `kind` | Required: `"static"`, `"shared"`, `"object"` or `"framework"`. |
| `path` | Exact build-time link input, relative to the effective authorized root. |
| `system` | Library name resolved by the selected target's SDK, platform or toolchain (§ 55.7). |
| `library` | Library name resolved in the declared `search_paths`. |
| `search_paths` | Nonempty list of relative search directories, used with `library`. |
| `root` | Optional case-sensitive name of an external root (§ 55.4). |
| `runtime_path` | Optional relative path of the corresponding runtime implementation, for inspection, verification or distribution. Not a loader directive. |
| `version` | Optional exact numeric native version (§ 55.5). |
| `revision` | Optional nonempty opaque supplier revision, independent of version order. |
| `load_contract` | Optional reference to independently established deployment or load-constraint evidence (§ 55.6). |

§ 55.2(3) Exactly one of `path`, `system` and `library` selects the location mechanism. `search_paths` belongs to `library` and is no fallback for an unresolved path. Unknown keys, wrong TOML types, duplicate keys, invalid selector values, conflicting locator fields and malformed constraints are configuration errors. The record shape is validated before a provider is used.

§ 55.2(4) The selected `LinkEnvironment` owns the permitted artifact formats and typed input realization:

| Kind | Physical representation |
|---|---|
| `static` | Target-compatible static archive. |
| `shared` | Shared-library input, or a target's import library that refers to a dynamic implementation. |
| `object` | Target-compatible native object file. |
| `framework` | Target-supported framework input; static or shared behavior follows the resolved artifact and linkage model. |

An import library is a physical `ImportLibrary` input of a shared provider, not a separate logical dependency and no proof that the dynamic implementation is fixed. A file suffix such as `.lib` does not determine the kind. A static/shared mismatch and a wrong object format, architecture or ABI are rejected.

§ 55.2(5) Build-time location is not runtime loading policy. `path` is the linker input; on Windows it may be the import library. `runtime_path` identifies the runtime binary for inspection, content identity and explicit distribution; it copies and installs nothing. Neither field puts the build machine's file path into the output's load records: library identity and load names come from the `LinkEnvironment` and the resolved artifact. Runtime search paths, load names and deployment policy are governed separately, and no RPATH, DLL search path or equivalent is set from these fields. If the selected artifacts and toolchain cannot produce portable linkage without embedding the build location, that is reported.

### § 55.3 Scopes

§ 55.3(1) The project table families, from least to most specific, are:

```toml
[native.crypto]

[variant.linux-amd64.native.crypto]

[target.app.native.crypto]

[target.app.variant.windows-amd64.native.crypto]
```

Each may hold the same requirements and provider list. There is no profile or command-line scope for native dependencies.

§ 55.3(2) A more specific scope may add a logical dependency or replace the whole provider list of an inherited one. Lists are never appended or merged by position, selector, file name or priority. An absent list inherits; a present list replaces; an explicit empty list supplies no provider and removes no requirement. The effective list is resolved before a candidate is selected.

§ 55.3(3) A selected binding package contributes its default list and mandatory requirements as the lower level. Package-level declarations apply to its selected environment; environment-specific declarations use `environments.<environment>.native.<name>` with the same composition and replacement rules. Declarations of unselected environments have no effect. Project scopes then apply in the order of § 55.3(1).

§ 55.3(4) More specific requirements may narrow compatibility, never relax inherited package constraints: a candidate satisfies all applicable requirements together. Selection is not highest-version selection or dependency solving.

### § 55.4 Paths and named roots

§ 55.4(1) `path`, `runtime_path` and `search_paths` are normalized relative paths. Absolute paths, drive and UNC prefixes, parent traversal and resolved escapes from the authorized root are rejected. Paths are never resolved against the working directory of the invocation.

§ 55.4(2) Without `root`, project paths are relative to the Project root and package paths to the owning package root, not to the location of the TOML file. Owner and origin survive scope selection; a project override does not turn inherited package paths into project paths.

§ 55.4(3) Installed libraries and SDKs outside those roots are reached through named external roots:

```toml
[[native.crypto.providers]]
id = "openssl.crypto"
kind = "shared"
root = "openssl"
path = "lib/libcrypto.lib"
runtime_path = "bin/libcrypto-3-x64.dll"
```

The machine-local user or CI configuration maps the logical root name to an authorized directory; the portable manifest never holds that absolute path. The build request carries the mapping as native root names to resolved directories (a `native_roots` map of the machine configuration). This rulebook prescribes no further manifest, configuration file name or command-line flag.

§ 55.4(4) An undefined, ambiguous or unusable root is a configuration error, not permission to search the host. A root is an explicit build input with provenance; it grants no trust to a library or its analysis contracts.

§ 55.4(5) Normalized locators, resolved file identities, root provenance, target and toolchain facts and content fingerprints are frozen in the CompilationPlan and LinkPlan. A material change of the chosen inputs invalidates affected build, link and analysis caches; directory placement alone is not implementation identity.

### § 55.5 Versions, revisions and identity

§ 55.5(1) Native versions use the numeric model of § 19(16): `MAJOR.MINOR[.PATCH]` with an omitted patch read as zero, componentwise decimal comparison and comma-separated conjunctions of `=`, `>`, `>=`, `<` and `<=`. There is no implicit latest, wildcard or order of vendor suffixes, and the C binding package version schema is unchanged. The earlier selected version is no lock: a later compatible installation may be selected.

§ 55.5(2) When the provider or SDK supplies reliable version metadata, the actual numeric version of the selected artifact is resolved and `version` may be omitted. An explicit exact `version` is also allowed and recorded as declared rather than independently verified; it never hides an established contradictory artifact version. Under a version constraint, a candidate whose version can be neither established nor declared does not satisfy it. An unconstrained dependency may have an unknown version, which supplies no version-specific proof.

§ 55.5(3) A supplier revision is separate opaque metadata, for example `version = "3.5.0"` with `revision = "fix2"`. It implies no later version, semantic fix or ABI or contract equivalence. Supplier labels are normalized only from known provider metadata, never from file names. An exact numeric constraint restricts the version, not the revision or binary.

§ 55.5(4) The compiler fingerprints the resolved link-input bytes and, when available, the runtime implementation bytes, and keeps at least the logical dependency, provider identity, numeric version or unknown, revision, provenance, target, ABI and kind, artifact fingerprints and their association with the selected symbol implementation. A binary is never identified by provider ID, version string or file name alone, and an import library's fingerprint is distinct from that of the library it refers to.

§ 55.5(5) Each compilation resolves and freezes its inputs. A later compatible version or revised binary is a new resolved input for reproducibility, cache validation and contract coverage; reproducing an earlier compilation needs equivalent input identities, not merely the same version interval. Changed bytes are never substituted into a frozen plan.

### § 55.6 Load constraints

§ 55.6(1) A library identified at link time or present at `runtime_path` does not prove which implementation is loaded at execution, and a compatible version does not prove that every revision, fork, build, interposed symbol or replacement keeps a claimed guarantee (`rules/platform/ffi.md` § 57.4).

§ 55.6(2) A provider may refer to a separately established load or deployment contract with `load_contract = "production.crypto"`. The reference resolves to evidence owned by the provider, platform or deployment mechanism; it is no Boolean promise or self-authorizing string and enforces nothing at run time. A stated reference resolves to the intended evidence or is reported as invalid or unavailable; no load guarantee is made from the name.

§ 55.6(3) A version declaration, revision string or content hash establishes neither external trust nor deployment enforcement. Static linking may fix an implementation where symbol resolution and the execution model prove it, without thereby establishing a stack guarantee or authorizing an attestation. Without sufficient load constraints, ordinary dynamic linking remains legal and no hard proof depends on the missing guarantee.

### § 55.7 Resolution

§ 55.7(1) The three locator mechanisms are: `path`, one exact file under the effective root; `system`, a name resolved through the selected target's configured SDK, sysroot, platform or toolchain library facilities, which is the opt-in to target system search and never a fallback to the compiler host; and `library` with `search_paths`, which searches only the named directories under the authorized root with the naming conventions of the target and kind.

```toml
[native.kernel32]

[[native.kernel32.providers]]
os = "windows"
kind = "shared"
system = "kernel32"
```

Here the target's system resolver establishes the canonical provider identity.

§ 55.7(2) After scope selection, target selectors, requirements and artifact validation, exactly one eligible provider satisfies a logical dependency (`rules/compiler/linking.md` § 73). Several distinct candidates are ambiguous and none is unresolved. The diagnostic names the logical dependency, requirements, selected scope, plan target and the candidates with their provenance and failure reasons. The same resolved input met twice is one implementation.

### § 55.8 Required tests

§ 55.8(1) Tests cover: a project dependency and selected package defaults, and inactive unselected metadata; compatible replacement with inherited requirements, and failing incompatible replacement; list inheritance, replacement and empty lists in every scope; shared library, Windows import library with DLL, Windows static archive, object and framework inputs; exact paths, named roots and search directories independent of the working directory, root escape and cross targets; system resolution without host fallback; wrong-target exclusion and ambiguity independent of order; version intervals, opaque revisions, unknown and declared versions; invalidation by changed binaries and frozen plans; no implicit runtime search path; actual component identity of foreign symbols and unusable dynamic load evidence; authorized contracts with established load constraints; strict TOML validation and CLI and LSP parity; and one end-to-end non-default native function that links in a real build with its provenance kept through Semantic IR, MLIR and artifact verification.

---

## References

- RFC 9562 — Universally Unique IDentifiers (UUIDs): https://www.rfc-editor.org/rfc/rfc9562.html


## Amendment — canonical CLI project selectors (MD-160)

The canonical module paths of § 13 and logical Targets, Variants and build
profiles of §§ 18, 20–22 and 25 are selected for testing through
`rules/tooling/cli.md` § 12. A positional test selector names a declared Target,
never a guessed directory or module. Explicit module/file scope chooses project
tests under that same configuration, including an explicitly named integration
module outside the production import graph. No Target of kind test is required
for ordinary language tests. This changes neither production build products nor
project ownership, containment or source-selection rules.
