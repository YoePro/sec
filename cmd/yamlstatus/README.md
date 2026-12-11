# yamlstatus

Run from the repository root with `go run ./cmd/yamlstatus`. Use `-help` for
all options. See [IDEAS.md](IDEAS.md) for the other governance commands and
[RULEBOOK_PUBLICATION.md](RULEBOOK_PUBLICATION.md) for rulebook HTML publishing.

## Per-file checklist statistics

```sh
go run ./cmd/yamlstatus -listfiles
go run ./cmd/yamlstatus -listfiles -json
go run ./cmd/yamlstatus -listfiles -json -dir governance
```

A positional directory also works: `-listfiles -json governance`. The report
includes every YAML input, including empty and metadata-only files, in filename
order. The default output remains the existing table with Implemented,
Remaining and Partial columns and a library marker.

JSON schema version 1 has this shape:

```json
{
  "schema_version": 1,
  "library_files_excluded_from_compiler_totals": true,
  "files": [
    {
      "file": "example.yaml",
      "implementation_scope": "compiler",
      "implemented": {"count": 2, "percentage": 50},
      "remaining": {"count": 1, "percentage": 25},
      "partial": {"count": 1, "percentage": 25}
    }
  ]
}
```

- `file` is relative to the selected directory; nested paths use `/`.
- `implementation_scope` is `compiler` or `library`. Library files are included
  in this report and remain excluded from compiler implementation totals, as
  stated by `library_files_excluded_from_compiler_totals`.
- Counts are integer checklist-item counts, not integration-status counts.
- Percentages are numeric values from 0 to 100, calculated as
  `count / (implemented + remaining + partial) * 100`. JSON retains unrounded
  precision; the text table keeps its existing one-decimal formatting. All
  percentages are zero when the per-file total is zero.
- No YAML inputs produces `"files": []`, not text or `null`.

This mode is read-only. Malformed input or a missing directory fails before
writing a report. Output errors are returned to the caller. `-json` and `-dir`
are supported alongside `-listfiles`; selection, search, HTML and other report
modes cannot be combined with it.

## Index validation

`index.yaml` is the fragment registry of a governance directory. When it exists
it is validated before it is used; a malformed index is never treated as if it
were absent. Without `index.yaml` (a directory without a registry, or `-file`
naming a single fragment) analysis runs standalone as before, and registry
rules are not claimed as checked.

Schema version 1 (the only supported version; contracts are selected by the
declared `schema_version` in `cmd/yamlstatus/index.go`):

| Field | Requirement |
| --- | --- |
| `schema_version` | required integer, a supported version |
| `fragments` | required non-empty list of mappings |
| `fragments[n].path` | required; relative, canonical (`core.yaml`, not `./core.yaml`), `.yaml`/`.yml`, inside the governance directory, not `index.yaml` and not in a non-ledger register such as `licensing/`; registered once |
| `fragments[n].owns` | required non-empty text |
| `fragments[n].implementation_scope` | optional, `compiler` (default) or `library` |
| `purpose` | optional non-empty text |
| `status_values` | optional non-empty mapping from status to non-empty meaning; when present, integration statuses are checked against it |
| `legacy_migration` | optional mapping |

Any other key, at the top level or in a fragments entry, is rejected so a
misspelling cannot be ignored silently. Fragment headers use the same
supported-version rule for their `schema_version`.

Diagnostics name the file, line, field and reason, for example:

```text
governance/index.yaml:101: fragments[30].implementation_scope: the text "libary" is not a valid implementation scope; use compiler or library
governance/index.yaml: fragments: listed fragment gone.yaml does not exist
governance/extra.yaml: (fragment): fragment is not listed in index.yaml
```

- `check` reports every index problem plus registry agreement: unregistered
  YAML fragments (also ones that do not load) and registered fragments that do
  not exist.
- Statistics, selection, search, snapshots, `-listfiles` and path queries stop
  with `invalid governance index (run yamlstatus check)` when the index itself
  is invalid, because an untrusted index would misclassify fragments such as
  library scope. Registry agreement is left to `check`.
- `new` and `set ID status VALUE` refuse to validate a status against an invalid index
  instead of skipping the check.
