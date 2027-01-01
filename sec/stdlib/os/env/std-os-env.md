# Sec StdLib — os/env

- **Status:** Draft — proposed public API; pending design approval
- **Created:** 2026-10-10
- **Last updated:** 2027-01-01
- **Document revision:** 0.2
- **Language version:** Sec 0.1 (proposed library surface)
- **Canonical path:** `stdlib/os/env/std-os-env.md`
- **Repository path:** `sec/stdlib/os/env/std-os-env.md`
- **Replaces:** Revision 0.1 (scaffold)
- **Repository baseline:** `0d05f8c5e64f02976de556ad656fda432d20e3f1`
- **Implementation status:** Linux: `Env` and the process environment (§§ 4–6) are implemented. Startup arguments (§ 7) return `Unsupported`. No other target is implemented.

## 1. Purpose and ownership

`os/env` exposes the current process environment and startup arguments and provides an independent, owning, mutable environment collection named `Env`. It is not a process-launch API, a shell, a configuration-file reader, an OS settings editor or a native ABI layer.

The module uses the selected target's environment-name comparison and representability rules. `sec/platform` owns native bindings and target-specific service implementations. The module must not expose borrowed pointers into native environment storage. `rules/concurrency/processes.md` retains ownership of `Command` and process creation. `rules/library/stdlib.md` must be synchronized after approval of this book.

The name `Env` is accepted. The remaining signatures and policies below are proposed, not accepted normative changes. Section 10 records design choices still open. No compiler or repository change is implied by this draft.

## 2. Source layout

All files belong to the same module, following the repository's existing module-resolution rules. Each source file must cite this book and the relevant sections in its header. The public surface below is an API declaration inventory; method/function bodies and property getters are to be implemented, not emitted as empty stub definitions.

| File | Ownership | Required public surface |
|---|---|---|
| `error.sec` | §3 | `EnvError` |
| `env.sec` | §§4–5 | `EnvEntry`, `Env`, its constructor/default state, property and methods |
| `current.sec` | §6 | `Get` overloads, `Has`, `Snapshot` |
| `arguments.sec` | §7 | `Arguments`, `Argument`, `ArgumentCount` |
| `env_test.sec` | §§4–5, 9 | Collection and validation tests |
| `current_test.sec` | §§6, 8–9 | Hosted environment integration tests |
| `arguments_test.sec` | §§7, 9 | Startup argument integration tests |

Use the existing test-runner naming/registration rules when implementing the test files. The list of files is proposed. Native implementation details belong outside this directory, e.g. the existing `sec/platform/linux/environment.sec`. No new syscall is assumed to exist.

### 2.1 Documentation contract

Public declarations require structured documentation suitable for Sec LSP. Include a summary, Description when needed, Parameters, Returns, Errors, Ownership, Allocation, Concurrency and Platform where applicable. These sections must describe semantic guarantees, not merely repeat names. Cite the applicable rulebook sections in source headers. Example:

```sec
/**
 * Reads a variable from the current process environment.
 *
 * Parameters:
 *   - name: Valid variable name, borrowed for the duration of the call.
 *
 * Returns:
 *   - Ok(Some(value)) when present, including an empty value.
 *   - Ok(None) when absent.
 *
 * Errors:
 *   - InvalidName, InvalidEncoding, Allocation, TooLarge, NativeFailure,
 *     or Unsupported where applicable.
 *
 * Ownership:
 *   The returned string is independent of native environment storage.
 *
 * Allocation:
 *   May allocate.
 *
 * Concurrency:
 *   Safe under the environment access contract in §8.
 */
fn Get(name: ref string) Result[Option[string], EnvError]
```

## 3. Errors — `error.sec`

Proposed declaration, using the existing Sec error-union model:

```sec
type EnvError union error {
    InvalidName
    InvalidValue
    InvalidEncoding
    MalformedEnvironment
    Allocation(AllocationError)
    TooLarge
    Unsupported
    NativeFailure
}
```

| Variant | Meaning |
|---|---|
| `InvalidName` | Empty name, embedded NUL, `=`, or another target name restriction. |
| `InvalidValue` | Supplied value cannot be represented, including an embedded native NUL terminator. |
| `InvalidEncoding` | Native text cannot be converted losslessly to Sec `string`. |
| `MalformedEnvironment` | Native ordinary-variable enumeration is structurally invalid or ambiguous, including duplicate names under target comparison. |
| `Allocation(AllocationError)` | Allocation failed; retain the underlying allocation error where available. |
| `TooLarge` | A representable-size, capacity or relevant platform limit is exceeded. |
| `Unsupported` | A supported compilation target reports that the operation/service is not available at runtime. |
| `NativeFailure` | Other native service failure without a more specific mapping. |

A missing variable or argument is not an error. No panic is used for ordinary bad input or unsupported runtime conditions. Target-level unavailability is governed separately by the existing compilation profile rules. Native status codes remain platform implementation details in this proposed revision; a common OS diagnostic representation may be integrated later.

## 4. Data model — `env.sec`

### 4.1 `EnvEntry`

```sec
type EnvEntry struct {
    Name: string,
    Value: string,
}
```

An entry owns its two string values. An independently created entry is a data record, not proof of validity. Validation occurs when inserting it into an `Env`. Mutating a detached entry cannot mutate an existing collection. No special constructor or destructor is required.

### 4.2 `Env`

```sec
@noCopy
type Env struct {
    _entries: list[EnvEntry],
}
```

This is the proposed private representation for the first implementation. It may change to another owning representation without changing public semantics. Private state must not be externally mutable. The default initialized `Env` is empty. No explicit empty `init` or custom `free` is needed when ordinary default initialization and field destruction suffice. The collection follows ordinary Sec move and borrow rules; implicit copying is forbidden. `Copy()` below is an ordinary explicit fallible method, not an implicit copy hook (`rules/memory/copy_move.md`, §3.3 and §3.5).

An `Env` is independent of the current native environment and other `Env` values. Its entries are valid ordinary variables for the selected target. It contains at most one entry per name under the target comparison. Ordering is not a semantic guarantee: callers requiring deterministic output must sort their own returned entries. `Count` is the number of unique entries, not byte length or capacity. The initial representation has no promised lookup complexity.

### 4.3 Names, values and comparison

Names must be nonempty and contain neither `=` nor NUL. Values may be empty and may contain `=`, whitespace, newlines or Unicode; an embedded NUL is invalid. No automatic trimming, normalization, case conversion, shell expansion or interpretation occurs. Additional target representability rules apply as defined by the platform and process contracts.

Unix-like targets compare names by exact native byte equality; for valid UTF-8 input this corresponds to exact UTF-8 equality. Windows uses native case-insensitive environment-name comparison, not locale-dependent text comparison or an invented ASCII-only fold. Other targets must specify their comparator. When replacing an existing entry with an equivalent name, retain the existing name spelling and replace only its value. No two equivalent keys may coexist. No special normalization is performed on values.

This initial public API accepts only `string`. Native conversion is strict: no replacement character, lossy conversion, or silently discarded ordinary variable. Windows special environment-block entries beginning with `=` are outside the ordinary public variable namespace; native launch inheritance must preserve any such platform metadata where required, independently of `Env`. This is not a claim that `Env` represents an entire native environment block.

## 5. Collection operations — `env.sec`

### 5.1 Complete proposed public surface

The following inventory uses the public-surface notation employed by the process rulebook. All instance operations are on `Env`; ordinary Sec `fn` syntax is used, not a new `mut fn` declaration form. Mutating operations must obey the existing receiver and borrow rules.

```sec
property Count: uint

static fn FromEntries(entries: ref EnvEntry[]) Result[Env, EnvError]
fn Get(name: ref string) Result[Option[string], EnvError]
fn Get(name: ref string, defaultValue: ref string) Result[string, EnvError]
fn Has(name: ref string) Result[bool, EnvError]
fn Set(name: ref string, value: ref string) Result[void, EnvError]
fn Remove(name: ref string) Result[bool, EnvError]
fn Clear() void
fn Entries() Result[EnvEntry[], EnvError]
fn Copy() Result[Env, EnvError]
```

### 5.2 Exact operation contracts

| Member | Description, parameters and result | Error conditions | Allocation and ownership |
|---|---|---|---|
| `Count` | Number of ordinary unique entries. Read-only computed property. | None. | No allocation. |
| `FromEntries` | Constructs an independent `Env` from borrowed entries. Processes them in input order; last equivalent value wins, first spelling retained. | InvalidName, InvalidValue, Allocation, TooLarge, or NativeFailure if target comparison fails. | May allocate; no consumption of input; no partially initialized result escapes. |
| `Get(name)` | Returns `Ok(Some(value))` if present (including empty), otherwise `Ok(None)`. | InvalidName, Allocation, TooLarge, NativeFailure where applicable. | May allocate; returns independent owned text, not a borrow of the collection. |
| `Get(name, defaultValue)` | Same lookup, returns the supplied default only on absence. The default is ordinary text, not validated as an environment value. | Same as Get; never converts an error into a default. | May allocate; returned value is independent of both arguments and collection. |
| `Has(name)` | Returns true exactly when a matching name exists, regardless of its value. | InvalidName, Allocation, TooLarge, NativeFailure where needed by comparison. | No value copy; temporary comparison storage may allocate. |
| `Set(name, value)` | Validates both inputs, inserts or replaces one entry. Does not change the process environment. | InvalidName, InvalidValue, Allocation, TooLarge, NativeFailure where applicable. | May allocate; borrows inputs and retains independent owned values. On failure existing contents are unchanged. |
| `Remove(name)` | Removes a matching entry; returns true if removed and false if absent. | InvalidName, Allocation, TooLarge, NativeFailure where needed by comparison. | No returned entry; destroys removed owned values. On failure existing contents are unchanged. |
| `Clear()` | Removes every entry; already empty is valid. | None. | No new allocation; releases entry-owned values. Retaining capacity is implementation-defined. |
| `Entries()` | Returns an independent owning array of all ordinary entries exactly once; order unspecified. | Allocation, TooLarge. | May allocate; mutations of result do not affect `Env`. |
| `Copy()` | Returns an independent `Env` with equivalent entries and original spelling. | Allocation, TooLarge. | May allocate; no implicit copying of `Env`; source remains usable. |

Allocation independence is semantic: immutable backing storage may be shared if permitted by Sec's existing string ownership rules. No method is allowed to bypass the collection's invariants. All input references are call-scoped, not retained. `Get`, `Has`, `Count`, `Entries` and `Copy` are observational; `Set`, `Remove` and `Clear` require mutation rights. `FromEntries` does not mutate its inputs. Ordinary Sec ownership and concurrency rules apply; the collection has no hidden global lock or implicit concurrent-write guarantee.

A successful `Set` or `Remove` is transactional with respect to the collection; a failure leaves its observable contents unchanged. A successful `Clear` leaves the collection empty. Destruction releases owned storage, including partially prepared state on failure.

## 6. Current process environment — `current.sec`

```sec
fn Get(name: ref string) Result[Option[string], EnvError]
fn Get(name: ref string, defaultValue: ref string) Result[string, EnvError]
fn Has(name: ref string) Result[bool, EnvError]
fn Snapshot() Result[Env, EnvError]
```

| Function | Contract | Errors | Allocation/ownership |
|---|---|---|---|
| `Get(name)` | Reads the current process's named ordinary variable. Returns Some for a present empty value; None only for absence. | InvalidName, InvalidEncoding, Allocation, TooLarge, Unsupported, NativeFailure. | May allocate; result owns independent text. |
| `Get(name, defaultValue)` | As above, except absence returns an independent copy/value of the default. No fallback on error. | Same as Get. | May allocate; retains no input borrow. |
| `Has(name)` | Tests presence, without requiring the value to be convertible to UTF-8. | InvalidName, Allocation, TooLarge, Unsupported, NativeFailure. | No returned value; native lookup/transcoding may allocate. |
| `Snapshot()` | Captures all ordinary variables in one coherent independent `Env` under the environment access contract. | InvalidEncoding, MalformedEnvironment, InvalidName, InvalidValue, Allocation, TooLarge, Unsupported, NativeFailure. | May allocate; native buffers must be released on all exit paths. |

`Get` must not implement an absent result by checking for an empty string. `Has` must not implement presence by requiring successful Unicode decoding of the value. `Snapshot` must not return a partial snapshot on error. No operation changes the process environment. Separate calls need not observe identical external state. If a target cannot provide a coherent capture under the supported synchronization contract, it must not claim to implement that contract.

Native strings are copied or converted before their validity can expire. On Unix, `getenv`-style services or the actual native process environment may be used, subject to §8. The initial environment is provided by process startup; it is not a generic Linux kernel syscall service. `/proc/self/environ` must not be substituted for a live mutable environment. On Windows, wide-character APIs and their matching release operations are preferred; distinguish missing from empty and handle buffer-size changes safely.

## 7. Program arguments — `arguments.sec`

```sec
fn Arguments() Result[string[], EnvError]
fn Argument(index: uint) Result[Option[string], EnvError]
fn ArgumentCount() Result[uint, EnvError]
```

Proposed convention: indices start at zero and the vector includes the invocation's `argv[0]` equivalent if the platform startup contract supplies it. Do not synthesize an executable name if absent; an empty vector is permitted. The first element is not a trustworthy executable path. The vector represents startup arguments before application mutation; runtime startup must preserve access to this information, not rely on mutable external storage. Windows must use the selected startup ABI's argument-parsing contract, not invent a universal shell parser.

| Function | Contract | Errors | Allocation/ownership |
|---|---|---|---|
| `Arguments()` | Returns all startup arguments in their original order. | InvalidEncoding, Allocation, TooLarge, Unsupported, NativeFailure. | May allocate; independent owning array. Fails as a whole if any argument cannot be decoded. |
| `Argument(index)` | Returns Some of the selected argument, or None for an out-of-range index. An unrelated undecodable argument must not cause failure. | InvalidEncoding, Allocation, TooLarge, Unsupported, NativeFailure. | May allocate; independent owned value. |
| `ArgumentCount()` | Count of available startup argument slots regardless of their Unicode validity. | TooLarge, Unsupported, NativeFailure. | No new allocation once startup metadata is available. |

The three operations use the same immutable startup argument source and indexing convention. Empty arguments are retained. The API does not parse options, expand wildcards, perform shell expansion or resolve the executable path. Where a target cannot supply the process startup argument service, the target/profile availability rules apply; do not pretend unsupported is an empty vector.

## 8. Global environment concurrency, process creation and capabilities

### 8.1 Global mutation

The proposed initial API exposes **no safe global setters, removers or clear operation**. This is a conservative proposal pending user approval, not a prohibition on all future global mutation. `Env.Set` and `Env.Remove` operate solely on owned collections.

The native current environment is shared state. On Unix, native mutation can invalidate storage used by other readers, including foreign libraries that do not honor a Sec lock. A mutex around only Sec calls is not sufficient to guarantee safety against unsynchronized foreign mutation. Native readers must comply with the selected platform's synchronization requirements. Safe Sec code must not be required to establish foreign-code synchronization; unsafe platform/FFI operations that can invalidate environment access must bear that obligation. Implementations must coordinate their own concurrent reads where required by native APIs. On Windows use the guarantees of the selected wide-character APIs, including snapshot and buffer lifetime rules.

Do not infer that every POSIX API is unsafe in every context, or that single-threaded source syntax proves a single-threaded native process. The portable API has no signal-handler-safety or nonblocking guarantee. None of these functions introduces a new cancellation point merely because it reads the environment; any future potentially suspending implementation must follow the existing effects/capabilities rules.

### 8.2 `Command` boundary

The current `Command` public surface is defined in `rules/concurrency/processes.md`, §§10.3, 12–13. Its `SetEnvironment`, `RemoveEnvironment`, `ClearEnvironment` and `InheritEnvironment` configure only the child. No second launch API is introduced here. `Command` observes inherited environment independently at `Validate()` and `Start()`, as specified there.

An inherited native environment must not be reconstructed from the Unicode-only `Snapshot()` API: that would reject or lose native state unnecessarily. Ordinary-name validity and comparison must agree with the owning process rules; preservation of native entries and error translation follow the process/target contracts. This revision proposes no change to `Command`. A future bulk setter taking `Env` or an explicit frozen environment requires separate approval and an amendment to the process book (whose current surface is exact). Do not implement that addition based on this draft.

### 8.3 Target support and implementation

- Hosted Linux, Windows and other OS targets: implement only when the selected profile provides the required service and safety guarantees. No claim is made that these backends are implemented today.
- RTOS: conditional on actual environment and/or startup argument capabilities; their availability is separate.
- Bare-metal/freestanding without a process environment: no synthetic OS environment or startup arguments. A standalone `Env` collection may remain usable if its target comparison semantics and allocation capabilities are defined; decide target availability before normative approval.
- Use existing compiler-resolved profile/target capability evidence. Do not invent capability identifiers or expose raw ABI through the public module. Static unavailability uses the owning target rules; runtime service absence maps to `Unsupported`.
- Use ordinary Sec code for collection operations where possible. Platform-specific service glue, native encoding conversion and ABI details belong to `sec/platform` or established shared infrastructure. Native memory is always freed with its matching native deallocator. Avoid duplicating native text conversion across env, filesystem and process modules.

## 9. Conformance and implementation checklist

| Test category | Required cases |
|---|---|
| Empty and absent | Absent vs present empty; defaults only on absence; empty collection; repeated clear. |
| Name/value validation | Empty name, NUL in either field, `=` in name, `=` and whitespace in value; target restrictions. |
| Comparison | Distinct `PATH`/`Path` on case-sensitive target; one entry and retained original spelling on Windows; Unicode names with target comparison; no locale-dependent behavior. |
| Collection | Insert, replace, remove absent/present, count, FromEntries duplicate policy, independent Entries/Copy, moves and invalidated borrows per language rules. |
| Allocation and failure | Inject failure during insert, replace, conversion, copy and enumeration; no observable partial commit or leak. Size-limit and native-failure mapping. |
| Current environment | Present/absent/empty; snapshot independence; external fixture with invalid native text; Has still true for an undecodable value; no silent substitution. Windows special entries handled outside the ordinary namespace. |
| Arguments | Zero and multiple slots; empty argument; ordering and index zero; out-of-range; invalid native text in one slot; count independent of decoding. |
| Concurrency | Multiple safe readers; owned collection mutation only under valid mutation rights. Foreign global mutation tests must use an appropriately isolated/valid native setup, never deliberately invoke undefined behavior as a required conformance test. |
| Process integration | Existing Command overrides/removals/clear/inheritance unchanged; effective inherited state observed at Start, not construction; no Unicode snapshot substituted for native inheritance. |
| Targets | Capability availability and unsupported paths; no fabricated bare-metal environment; verify allocation and ABI cleanup on each implemented backend. |

Test environment and startup arguments in isolated child fixtures where possible; do not mutate the test runner's global environment to prepare tests. Record implementation evidence under the existing governance scheme only after the actual code and tests exist. No implementation status is upgraded by this book.

## 10. Decisions pending approval

1. **Global mutation:** initial safe API is read-only. Decide whether to add explicit unsafe setters/removers later, or a separately proven safe mutation mechanism. No such signatures are reserved yet.
2. **Native text:** strict Unicode-only first revision is proposed. A common lossless OS-native representation (e.g. `OsString`, name not locked) should be designed jointly with filesystem and process APIs; Unix bytes and Windows native code units must both round-trip. No lossy fallback is allowed.
3. **Arguments:** confirm inclusion of the startup `argv[0]` equivalent as proposed, and coordinate with core startup rules. Any existing startup contract takes precedence until explicitly amended.
4. **Expansion:** defer `Expand` and environment-file loading. They require separate syntax, missing-variable policy, escaping, security and ownership decisions. No shell expansion is implied by lookup.
5. **Command integration:** decide whether a bulk child environment setter is useful; the current exact `Command` surface remains unchanged.
6. **Target and errors:** confirm standalone `Env` availability on non-hosted targets, common OS-native diagnostic payload policy, and target comparison implementation details. Confirm receiver/property declarations and module-resolution/test naming against compiler before marking this normative.

## 11. References and synchronization

### Sec sources (baseline above)

- [Existing os/env scaffold](https://github.com/YoePro/sec/blob/0d05f8c5e64f02976de556ad656fda432d20e3f1/sec/stdlib/os/env/std-os-env.md)
- [OS parent book](https://github.com/YoePro/sec/blob/0d05f8c5e64f02976de556ad656fda432d20e3f1/sec/stdlib/os/std-os.md)
- [Processes](https://github.com/YoePro/sec/blob/0d05f8c5e64f02976de556ad656fda432d20e3f1/rules/concurrency/processes.md), §§10.3, 12–13
- [Copy and move](https://github.com/YoePro/sec/blob/0d05f8c5e64f02976de556ad656fda432d20e3f1/rules/memory/copy_move.md), §§3.3, 3.5
- `rules/memory/ownership.md`, `rules/memory/allocation.md`, `rules/collections/collections.md`, `rules/platform/platform_model.md`, `rules/platform/target_profiles.md`, `rules/projects/modules.md`, `rules/library/stdlib.md`
- [Linux environment platform skeleton](https://github.com/YoePro/sec/blob/0d05f8c5e64f02976de556ad656fda432d20e3f1/sec/platform/linux/environment.sec)

### External platform and API references

- POSIX environment and native interfaces: https://pubs.opengroup.org/onlinepubs/9799919799/basedefs/V1_chap08.html ; https://pubs.opengroup.org/onlinepubs/9799919799/functions/getenv.html
- Linux libc mutation safety: https://man7.org/linux/man-pages/man3/setenv.3.html
- Microsoft environment variables: https://learn.microsoft.com/en-us/windows/win32/procthread/environment-variables
- Microsoft GetEnvironmentVariableW: https://learn.microsoft.com/en-us/windows/win32/api/processenv/nf-processenv-getenvironmentvariablew
- Microsoft GetEnvironmentStringsW: https://learn.microsoft.com/en-us/windows/win32/api/processenv/nf-processenv-getenvironmentstringsw
- Microsoft environment-block construction: https://learn.microsoft.com/en-us/windows/win32/procthread/changing-environment-variables
- Rust environment API and native text/safety precedent: https://doc.rust-lang.org/src/std/env.rs.html
- Go lookup, enumeration and expansion precedent: https://pkg.go.dev/os

External sources inform the design but do not override the Sec language or API rules. This draft has not been compiled or run with the Sec compiler. Before approval, check the exact declarations and startup/target integration, resolve §10, then synchronize the parent `std-os.md`, `rules/library/stdlib.md` and the relevant governance records. No existing source files or repository records were changed by preparing this draft.
