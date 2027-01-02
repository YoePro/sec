# MD-176 — Native library dependency and provider metadata

- **Document:** Owner decision and rulebook correction
- **Date:** 2027-01-01
- **Revision:** 1.0
- **Target version:** 0.1.1
- **Decision status:** Decided
- **Implementation status:** To be synchronized and implemented
- **Repository baseline:** `YoePro/sec`, main at `71ce559eafb8437c4d08af4fecbf8485b4ef106e`
- **Normative owners:** `rules/projects/projects.md`, `rules/compiler/linking.md`, `rules/platform/ffi.md`
- **Primary governance owner:** `governance/ffi.yaml`, `frontend.ffi-v2`

## § 1 Resolution

**§ 1(1)** MD-176 is resolved using the shared project/binding-package metadata model (Option A), with the refinements D01–D08 below. Separate the logical dependency and its compatibility requirements from the concrete provider and its physical link inputs.

**§ 1(2)** The existing `LogicalNativeDependency` → `CompilationPlan` → `ResolvedNativeDependency` → typed `LinkInput` model remains authoritative. No new Sec source syntax, per-function linker annotation, package manager, package fetching, dependency solver, automatic deployment mechanism or runtime loader enforcement is introduced.

## § 2 D01 and D02 — Metadata ownership and provider choice

**§ 2(1)** Native dependency metadata is permitted in:

- the project's single `.sec/sec.toml`;
- the `c-bindings.toml` of an explicitly selected C binding package.

Both use the same logical dependency/provider table schema. Existing platform, runtime and toolchain-owned native requirements remain authoritative under linking.md. A binding package's dependency metadata contributes only when that package/environment is selected. Discovery alone does not activate it. The C binding environment is not a general third-party package manager and does not change MD-021's restrictions on canonical C names.

**§ 2(2)** A binding package may declare a native dependency, its requirements and one or more eligible default providers. The project may explicitly select another compatible provider through the same logical dependency name. It does not need to restate every default already supplied by a selected package.

**§ 2(3)** Requirements declared for a logical dependency accumulate; a project provider selection or more-specific scope cannot weaken or discard a binding package's compatibility requirements or mandatory platform constraints. An incompatible replacement is an error, not permission to fall back silently to the default provider.

**§ 2(4)** A foreign declaration and its `@link_name` determine the foreign symbol and ABI, not a native library path or dependency. No change to FFI source declarations is required.

## § 3 D03 — Canonical dependency and provider schema

**§ 3(1)** A logical dependency is declared as a named TOML table, with a list of zero or more provider records:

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

The example is illustrative configuration, not a declaration that these files or providers exist. A provider may omit an explicit numeric version when the resolver can establish it from the selected installation.

**§ 3(2)** The logical name is a case-sensitive `ProjectKey` in the native-dependency namespace. It is not a Sec module name, foreign symbol, physical filename or provider identity. The optional `required_version` is a nonempty native-version constraint (§ 6). Absence does not imply a version guarantee. A dependency may contain requirements without providers when selection is to be supplied by the project or binding-package defaults. A provider list never changes the logical name.

**§ 3(3)** Each provider record has the following fields:

| Field | Type and meaning |
|---|---|
| `id` | Canonical nonempty, case-sensitive implementation-component identity. This is separate from the logical dependency name. Supply it explicitly, or obtain it from the authoritative selected system/platform provider registry. Do not infer identity from a filename. |
| `os`, `arch`, `abi` | Optional target selectors, normalized by the existing target registry. All specified selectors must match; omission imposes no restriction. |
| `kind` | Required string: `"static"`, `"shared"`, `"object"` or `"framework"`. |
| `path` | Exact build-time link-input path, relative to the effective authorized root. |
| `system` | Native library name resolved by the selected target's SDK/platform/toolchain; see § 8. |
| `library` | Native library name to resolve using explicitly declared `search_paths`; see § 8. |
| `search_paths` | Nonempty list of relative search directories, used with `library`. |
| `root` | Optional case-sensitive named external search root; see § 5. |
| `runtime_path` | Optional relative path locating the corresponding runtime implementation for inspection/verification or distribution inputs. Not a loader directive. |
| `version` | Optional exact numeric native version, either established by the resolver or explicitly declared when no independent value is available; see § 6. |
| `revision` | Optional nonempty opaque supplier-specific revision string, independent of numeric version ordering. |
| `load_contract` | Optional reference to independently established deployment/load-constraint evidence; see § 7. |

Exactly one of `path`, `system` or `library` selects the link-input location mechanism. `search_paths` belongs to the `library` mechanism, not a fallback for an unresolved exact path. Unknown keys, wrong TOML types, duplicate keys, invalid selector values, conflicting locator fields and malformed constraints are configuration errors. Validate record shape before using a provider.

**§ 3(4)** The selected `LinkEnvironment` owns the permitted artifact formats and typed input realization:

| Provider kind | Physical representation |
|---|---|
| `static` | Target-compatible static archive. |
| `shared` | Shared-library input or target-specific import library referring to a dynamic implementation. |
| `object` | Target-compatible native object file. |
| `framework` | Target-supported framework input; actual static/shared behavior follows its resolved artifact and linkage model. |

An import library is a physical `ImportLibrary` input for a shared provider, not a separate logical dependency or proof that the dynamic implementation is fixed. A suffix such as Windows `.lib` does not determine the linkage kind. Static/shared incompatibility, wrong object format, architecture or ABI is rejected using the selected environment's existing validation.

**§ 3(5)** Build-time location is not runtime loading policy:

- `path` identifies the input provided to the linker. On Windows this may be the import library rather than the DLL.
- `runtime_path` identifies the corresponding runtime binary, when available, for build-time inspection, content identity and explicit distribution workflows. It is not an implicit copy or install instruction.
- Neither field is an instruction to embed the build-machine filesystem path in the output's dynamic load records. The artifact's native library identity and load-name conventions come from the selected `LinkEnvironment` and resolved artifact.
- Runtime search paths, load names and deployment policy remain separately and explicitly governed by the platform/linking model. Do not set RPATH, DLL search paths or an equivalent loader path implicitly from either field. Prevent accidental embedding of the build location as a runtime dependency; if the selected artifacts/toolchain cannot implement the required portable linkage, report it rather than silently producing such a dependency.

Existing independent debug-information path and reproducibility policies are not changed.

## § 4 D04 — Scope, addition and replacement

**§ 4(1)** Project metadata supports the following table families, ordered from least to most specific:

```toml
[native.crypto]

[variant.linux-amd64.native.crypto]

[target.app.native.crypto]

[target.app.variant.windows-amd64.native.crypto]
```

Each table may contain the same logical requirements and provider list. For example, a Target-specific Variant can replace its inherited provider list with a static library:

```toml
[[target.app.variant.windows-amd64.native.crypto.providers]]
id = "openssl.crypto"
kind = "static"
path = "vendor/openssl/lib/libcrypto.lib"
```

This follows the existing projects.md § 25 scope order. Do not introduce profile-based or arbitrary command-line native dependency semantics through this correction.

**§ 4(2)** A more-specific scope may add a new logical dependency or replace the entire provider list of an inherited dependency. Provider lists do not append or merge by array position, selector, filename or incidental priority. An absent provider-list field inherits the selected lower-level list; a present list replaces it. An explicit empty list supplies no providers, not permission to remove an existing requirement. Resolve the effective list before selecting a candidate.

**§ 4(3)** A selected binding package contributes its default list and mandatory requirements as the lower-level input. Package-level declarations apply to its selected environment; where native dependencies are environment-specific, the existing selected environment may carry the same `native.<name>` table family under `environments.<environment>`, using the same requirement composition and provider-list replacement semantics. Do not activate declarations belonging only to unselected environments. Project scopes then apply in § 4(1) order.

**§ 4(4)** More-specific requirements can narrow compatibility but cannot relax inherited binding-package constraints: a candidate must satisfy the conjunction of all applicable requirements. Version selection is not highest-version selection or dependency solving. A missing or ambiguous compatible provider is a resolution error (linking.md § 55).

## § 5 D05 — Portable paths and named external roots

**§ 5(1)** All paths written in portable project or binding-package metadata, including `path`, `runtime_path` and `search_paths`, are normalized relative paths. Reject absolute paths, drive/UNC prefixes, parent traversal and resolved filesystem escapes from the authorized root. Do not resolve relative paths against the invocation's current working directory.

**§ 5(2)** With no `root`, project paths are relative to the Project root and binding-package paths to the owning package root, not to the location of the TOML file. The owner and origin survive scope selection and resolution; a project override does not reinterpret inherited package paths as project paths.

**§ 5(3)** Installed libraries or SDKs outside either root are accessed using named external roots:

```toml
[[native.crypto.providers]]
id = "openssl.crypto"
kind = "shared"
root = "openssl"
path = "lib/libcrypto.lib"
runtime_path = "bin/libcrypto-3-x64.dll"
```

The machine-local user/CI configuration supplies the mapping from the logical root name to an actual authorized directory. The portable manifest never contains that absolute path. Represent this input canonically as a map of native-root names to resolved directory locations in the build request (for example a `native_roots` map in the existing machine-configuration mechanism). This correction does not introduce a new project manifest or prescribe a separate machine-configuration filename or command-line flag.

**§ 5(4)** A requested but undefined, ambiguous or unusable root is a configuration/resolution error, not permission to search the host. A root is an explicit build input with provenance, not a grant of trust to a library or its analysis contracts.

**§ 5(5)** Freeze the normalized locator, resolved file identities, effective root provenance, target/toolchain facts and content fingerprints in the CompilationPlan/LinkPlan as appropriate. Material changes to the chosen inputs invalidate affected build, link and analysis caches; incidental directory placement alone is not the native semantic implementation identity.

## § 6 D06 — Versions, revisions and resolved implementation identity

**§ 6(1)** Reuse the existing numeric native-version model: `MAJOR.MINOR[.PATCH]` (normalize an omitted patch to zero), decimal componentwise comparison, and conjunctive comparator constraints (`=`, `>`, `>=`, `<`, `<=`) separated by commas. See projects.md § 19(16), ffi.md § 57.5 and the existing MD-021 version implementation. This does not change the separate C binding package version schema. No implicit latest, wildcard or invented ordering of vendor suffixes is introduced.

```toml
[native.crypto]
required_version = ">=3.5.0, <4.0.0"
```

Both 3.5.0 and 3.5.1 can satisfy this requirement. The previously selected version is not a lock that prevents a later compatible installation from being selected.

**§ 6(2)** When the selected provider/SDK supplies reliable native-version metadata, resolve the actual numeric version for the selected artifact. The provider's `version` field may be omitted to permit resolution from the installed provider. Because native binaries do not always expose a machine-readable version, an explicit exact version declaration is also allowed for ordinary dependency resolution; record its declared provenance rather than treating it as independently verified. An established contradictory artifact version must not be hidden by that declaration. When a version constraint applies but the version cannot be established or declared, the candidate cannot satisfy the requirement. An unconstrained dependency may have an unknown native version; this supplies no version-specific proof.

**§ 6(3)** Supplier-specific revisions are separate opaque metadata, for example:

```toml
version = "3.5.0"
revision = "fix2"
```

An installed provider identified by its supplier as `3.5.0-fix2` may therefore satisfy the numeric 3.5.0 requirement without inventing a comparison rule for arbitrary suffixes. A provider-specific revision does not automatically imply a later numeric version, a semantic fix, or ABI/contract equivalence. Normalize supplier labels only from known provider metadata, not by guessing from filenames. An exact numeric constraint restricts the numeric version, not a particular revision or binary.

**§ 6(4)** The compiler fingerprints the actual resolved native link-input bytes and, when available, corresponding runtime implementation bytes. Preserve at least the logical dependency, canonical provider identity, numeric version (or unknown), supplier revision if known, provenance, target/ABI/linkage kind, exact artifact fingerprints and their association with the selected symbol implementation. Do not identify a binary solely by the provider ID, version string or filename. Distinguish an import-library fingerprint from the implementation of the DLL/shared library it refers to.

**§ 6(5)** Each compilation resolves and freezes its actual inputs. A subsequent compatible version or revised binary may be selected under the same dependency declaration, but is a new resolved input for the purposes of reproducibility, cache validation and contract coverage. Reproducing the earlier compilation requires the earlier equivalent input identities, not merely satisfaction of the same version interval. Do not silently substitute changed bytes into a frozen plan.

## § 7 D07 — Runtime loading constraints and analysis-contract trust

**§ 7(1)** Apply ffi.md § 57.4 without weakening it. A dynamic library identified at link time or present at `runtime_path` is not proof of the implementation that will be loaded at execution. A compatible version alone does not prove that all revisions, forks, builds, interposed symbols or replacements preserve the claimed guarantees.

**§ 7(2)** A provider may refer to a separately established load/deployment contract:

```toml
[[native.crypto.providers]]
id = "openssl.crypto"
kind = "shared"
system = "crypto"
load_contract = "production.crypto"
```

The field refers to canonical evidence resolved by the owning provider/platform/deployment mechanism. It is not a Boolean promise or a self-authorizing trust string. An explicitly supplied reference must resolve to the intended evidence or report its invalid/unavailable resolution; never manufacture a load guarantee from the metadata name. The reference does not itself enforce anything at run time.

**§ 7(3)** Only publish an external stack/reentry guarantee for a foreign call when the existing MD-045/ffi.md § 57 conditions are satisfied: exact symbol/declaration and ABI correspondence; appropriate attestation and project authorization; canonical implementation identity or attested implementation family; native version coverage; and an established constraint covering every implementation that may execute. The plan's selected load-contract evidence and fingerprint form part of that proof. Build-time version declarations, supplier revision strings, and content hashes do not by themselves establish external-trust classification or deployment enforcement.

**§ 7(4)** Static linking may establish a fixed implementation where the actual symbol resolution and execution model prove it, but it does not automatically establish the claimed stack guarantee or authorize an attestation. When load constraints are absent or insufficient, ordinary permitted dynamic linking remains legal; no hard proof may depend on the unavailable implementation-specific guarantee. Sec does not add a runtime loader-enforcement mechanism in 0.1.1.

## § 8 D08 — Search and deterministic candidate resolution

**§ 8(1)** Support three explicit locator mechanisms:

- `path`: resolve one exact file under the effective root.
- `system`: resolve a library name through the selected target's explicitly configured SDK, sysroot, platform or toolchain library facilities. This is the opt-in to target-system library search, not arbitrary fallback to the compiler host.
- `library` and `search_paths`: search only the named directories under the effective authorized root, using the target/linkage-kind naming conventions.

```toml
[[native.crypto.providers]]
id = "openssl.crypto"
kind = "shared"
root = "openssl"
library = "crypto"
search_paths = ["lib", "lib64"]
```

For example, an explicitly requested Windows system library may be resolved through the selected Windows SDK:

```toml
[native.kernel32]

[[native.kernel32.providers]]
os = "windows"
kind = "shared"
system = "kernel32"
```

The latter example requires the owning target/system resolver to establish the corresponding canonical provider identity.

**§ 8(2)** Follow linking.md §§ 53–56. Resolve target-compatible artifacts in the compiler's canonical resolver before producing linker arguments. An incompatible candidate, including a wrong-machine file in an earlier directory, cannot satisfy the dependency. Search ordering, provider-array ordering, directory enumeration order and highest available version are not implicit priority policies.

**§ 8(3)** After applying the selected scope, target selectors, requirements and supported artifact validation, exactly one eligible resolved provider must satisfy a logical dependency. More than one distinct eligible candidate is ambiguous; none is unresolved. Report the logical name, relevant requirements, selected scope, plan target and candidate provenance/failure reasons. Do not silently fall back to overridden lists or unrelated host libraries. Repeated references to the identical resolved input are not distinct physical implementations merely because the same file was encountered twice.

**§ 8(4)** Freeze the selected dependencies into the CompilationPlan and materialize provenance-bearing typed LinkInputs for concrete linker invocation. Preserve dependency identity through Semantic IR, Sec MLIR, symbol resolution, artifact verification and relevant analysis consumers. The resolved LinkPlan is authoritative over native linking order, system defaults, dynamic imports and artifact verification; provider selection does not invent a separate linker-order policy.

## § 9 Verification requirements

| ID | Required coverage |
|---|---|
| T01 | Project declares and links a native dependency; selected C binding package contributes defaults; unselected metadata does not activate. |
| T02 | Project selects a compatible replacement; inherited binding requirements remain enforced; incompatible replacement fails without fallback. |
| T03 | Project/Variant/Target/Target-specific Variant adds or replaces complete provider lists. Omitted list inherits; incompatible or empty effective list with a requirement fails. |
| T04 | Linux shared library, Windows import library plus DLL, Windows static archive, native object and supported framework produce the correct typed link inputs; same file suffix is not the linkage classifier. |
| T05 | Exact paths, named external roots and relative search directories resolve independently of current working directory, reject root escape, and work for cross-target builds. |
| T06 | Explicit system resolution uses selected target/toolchain facts; missing providers and absent or invalid roots fail without host fallback. |
| T07 | Wrong-target candidate is excluded; multiple distinct compatible candidates are ambiguous irrespective of list/search order; no implicit newest-version policy. |
| T08 | Required version interval accepts compatible patch revisions; opaque supplier revision is separate; unknown required version fails; explicit declared version is distinguished from independently established version. |
| T09 | Changed binary/revision/version invalidates dependent facts and cache identity; import-library and runtime implementation fingerprints remain distinct; frozen plan never substitutes changed files. |
| T10 | Build input and runtime inspection paths do not become implicit runtime search paths. The artifact is checked for nonportable unintended runtime linkage. |
| T11 | Static and dynamic foreign symbols resolve to actual component identities; incomplete or untrusted dynamic load evidence cannot authorize hard stack/reentry guarantees. |
| T12 | Independently authorized, compatible contract plus established load constraint can supply the applicable proof under ffi.md § 57; mismatch, interposition or replacement outside coverage invalidates it. |
| T13 | Strict TOML validation, wrong kinds/locators/selectors, conflicting native constraints, manifest diagnostics and equivalent CLI/LSP resolution from the same plan. |
| T14 | An end-to-end non-default native function resolves through manifest metadata and links in a real build; Semantic IR/MLIR and final artifact verification retain its dependency provenance. |

These are implementation and verification requirements, not a claim that the current compiler implements them.

## § 10 Synchronization instructions for Claude Code / Codex

**§ 10(1)** Read the current repository HEAD and reconcile with the actual rulebooks, governance schema and missing-decision list. The baseline above is the reviewed state. Do not revert concurrent unrelated work.

**§ 10(2)** Integrate the native manifest schema into projects.md §§ 6, 19, 25, 33–34, 46 and 48–50, and the dependency resolution and linkage requirements into linking.md §§ 4–7, 49–56 and 60–61 as applicable. Update ffi.md §§ 44, 56 and 57.4–57.5, preserving the existing trust and implementation-coverage rules. Extend the versioned C binding metadata schema consistently with MD-021's strict reader and schema-evolution rules; preserve the meaning and continued support of existing valid binding-package descriptors. Update relevant CompilationPlan, IR/MLIR and CLI/LSP documentation. Preserve stable paragraph numbering and existing revision/date conventions.

**§ 10(3)** In `governance/ffi.yaml`, integration `frontend.ffi-v2`:

- `FFI-000069`: replace the MD-176 blocker with implementation of the project and binding-package native dependency/provider schema, effective scopes, root resolution, version/revision semantics, target-qualified candidate resolution and link inputs.
- `FFI-000070`: remove the design blocker and retain the requirement for resolved native dependency identity/provenance in Semantic IR and Sec MLIR.
- `FFI-000071`: remove the library-metadata design blocker, retain the work to bind actual resolved foreign symbols, provider versions and independent load constraints to trusted MD-045 analysis facts, and retain its separate runtime/platform registry work.

These remain non-completed implementation obligations until verified. Do not close unrelated FFI items or change the provenance classification rules.

**§ 10(4)** Coordinate with `governance/compiler.yaml`, integration `compiler.linking` (especially `COMP-000152` and `COMP-000163`), and `governance/tooling_projects.yaml`, integrations `tooling.project-targets-and-configuration` and `tooling.project-discovery-and-boundary`. Preserve existing typed link-input, cross-target and artifact-verification evidence. Track newly required manifest validation, concrete native inputs and cache/plan integration without duplicating implementation obligations. Reuse an existing item when it already covers the obligation. Allocate any necessary new implementation item IDs using the current governance counters at synchronization time.

**§ 10(5)** No new MD is introduced. After synchronizing the decided rules and governance obligations, resolve MD-176 according to the existing missing-decisions maintenance procedure. Do not mark the compiler implementation complete solely because the design is decided, renumber other entries or rewind counters.

**§ 10(6)** Run governance validation and applicable project, binding-package, linking, FFI, CLI/LSP, analysis, Semantic IR/MLIR and native-build tests as implementation proceeds. Record only actual verification results.
