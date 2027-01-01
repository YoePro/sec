# Sec StdLib — os/dirs

- **Status:** Draft — proposed API, awaiting owner approval
- **Created:** 2026-10-10
- **Updated:** 2027-01-01
- **Revision:** 0.2 (draft)
- **Sec version:** 0.1
- **Canonical path:** `stdlib/os/dirs/std-os-dirs.md`
- **Replaces:** None

## 1. Purpose

Standard OS-defined locations used by applications.

## 2. Scope

Home, configuration, cache, data, and temporary directory locations.

## 3. Exclusions and ownership boundaries

Filesystem I/O, path parsing, directory creation and traversal (stdlib/fs).

`sec/platform` owns native OS bindings, system-call/ABI details and
platform-specific implementations. This module owns its public Sec-facing API.
The governing `rules/library/stdlib.md` must be synchronized to the finished
module rulebook, not treated as the source of new API decisions.

## 4. Proposed API

Nothing in this section is normative before the owner approves it.

### 4.1 Errors — `error.sec`

```sec
type DirectoryError union error {
    NotAvailable,
    Environment(env.EnvError),
    Allocation(StringError),
}
```

| Variant | Meaning |
|---|---|
| `NotAvailable` | The system does not define the location for this process. |
| `Environment` | The environment could not be read; the cause is retained. |
| `Allocation` | The path could not be allocated. |

### 4.2 Functions — `dirs.sec`

```sec
fn Home() Result[string, DirectoryError]
fn Home(environment: ref env.Env) Result[string, DirectoryError]
fn Config() Result[string, DirectoryError]
fn Config(environment: ref env.Env) Result[string, DirectoryError]
fn Cache() Result[string, DirectoryError]
fn Cache(environment: ref env.Env) Result[string, DirectoryError]
fn Data() Result[string, DirectoryError]
fn Data(environment: ref env.Env) Result[string, DirectoryError]
fn Temporary() Result[string, DirectoryError]
fn Temporary(environment: ref env.Env) Result[string, DirectoryError]
```

1. Every function returns an absolute path that the caller owns.
2. No function creates a directory or checks that it exists.
3. `Config`, `Cache` and `Data` return the base directory of the user. The
   application appends its own directory name.
4. The form without a parameter reads the current process through `os/env`. The
   form with `environment` reads only that collection. This serves tests and
   child processes with their own environment.
5. A function may allocate. It performs no filesystem I/O and retains no borrow.
6. The result is not evidence of trust. A process that runs with more rights
   than its caller must not use paths from the caller's environment.

## 5. Target support

### 5.1 Linux — `directories.linux.any.sec`

The functions follow the
[XDG Base Directory Specification 0.8](https://specifications.freedesktop.org/basedir-spec/0.8/)
and [POSIX.1-2024 § 8.3](https://pubs.opengroup.org/onlinepubs/9799919799/basedefs/V1_chap08.html).

| Function | Variable | Otherwise |
|---|---|---|
| `Home` | `HOME` | `NotAvailable` |
| `Config` | `XDG_CONFIG_HOME` | `$HOME/.config` |
| `Cache` | `XDG_CACHE_HOME` | `$HOME/.cache` |
| `Data` | `XDG_DATA_HOME` | `$HOME/.local/share` |
| `Temporary` | `TMPDIR` | `/tmp` |

A variable that is empty or holds a relative path counts as absent. `Home` does
not read the user database; that lookup belongs to `os/identity`.

### 5.2 Other targets

No other target is implemented. A program that uses the module there does not
compile.

### 5.3 Implementation status

Both forms of every function are implemented and tested on Linux.

## 5A. Decisions for the owner

1. Approve the names and the two forms of each function.
2. Decide whether `State` (`XDG_STATE_HOME`) and `Runtime` (`XDG_RUNTIME_DIR`)
   belong in the first version.

## 6. Required synchronization

When the API is completed, synchronize `rules/library/stdlib.md`, other owning
module rulebooks and their implementation-governance fragments. Do not edit
those files automatically from this scaffold.
