# Profile Contract

This document owns the first experiment's profile identifiers, applicability,
parsing, and provenance. Product intent remains in
[`product.md`](product.md); adoption thresholds remain in
[`experiment.md`](experiment.md).

## Common behavior

Profiles are explicitly enabled by tier. Tacita evaluates files from the
resolved Git commit, never from an uncommitted worktree. Profile candidates:

- retain origin `profile`;
- include tier, rule ID, profile version, source URL, and source commit;
- report applicability and evidence independently of current compliance;
- never claim to be inferred from repository history;
- cannot compensate for a failed inferred-candidate lane.

The initial profile bundle version is `profiles/v1`. Rule identity is
`<tier>/<rule-id>`. Unknown tiers, rules, parser output, or profile versions are
typed errors rather than ignored input.

Profile evaluation reads at most 64 `go.mod` files of at most 1 MiB each and
100,000 `.go` path entries. Vendor paths and gitlinks follow the architecture
exclusions. Budget exhaustion makes the profile lane non-passing. The file
budget keeps the worst case of 64 helper runs, 10 seconds each, inside the
elapsed-time budget.

A path with a segment that is exactly `testdata` is not profile input. The Go
command ignores such directories, so a `go.mod` or `.go` file below one is a
fixture, not a module or a package of the repository: it is not read, is not
counted against a budget, and yields no module root or package directory. The
comparison is byte exact, so `mytestdata` and `Testdata` are ordinary names.
This exclusion applies to profile evaluation only; inferred mining keeps the
architecture exclusions unchanged.

## Go metadata parser

The `go-core` tier requires the frozen Go 1.27.0 toolchain as an optional
profile helper; inferred mining still requires only Git. For each `go.mod` blob:

1. write the exact bounded blob bytes to a private temporary file;
2. run `go mod edit -json <file>` with `GOTOOLCHAIN=local`, `GOWORK=off`,
   `GOPROXY=off`, and `GOSUMDB=off`;
3. bound stdout, stderr, and elapsed time under the profile budgets;
4. decode the documented JSON fields needed below;
5. remove the temporary file on every success, error, or cancellation path.

The command is parse-only and must not run module loading, download
dependencies, or modify repository files. Missing Go 1.27.0, malformed `go.mod`,
unexpected JSON, or a helper failure is explicit and non-passing.

Each helper invocation is bounded on its own:

| Helper resource | Bound | Exhaustion behavior |
| --- | ---: | --- |
| Captured stdout | 16 MiB | stop the helper and fail |
| Captured stderr | 1 MiB | stop the helper and fail |
| Elapsed time | 10 seconds | stop the helper and fail |

The stdout bound is sixteen times the `go.mod` blob bound. A caller deadline
that expires first is a cancellation, not a helper bound.

The helper is located and version-checked once per evaluation, and only when
the commit holds a `go.mod`: `go env GOVERSION` must print exactly `go1.27.0`.
The version query runs under the same bounds with 4 KiB of stdout.

The helper inherits no environment. Besides the four settings above it
receives `GOENV=off`, an empty `GOFLAGS`, and `HOME`, `XDG_CONFIG_HOME`,
`GOCACHE`, and `GOPATH` inside the private temporary directory. That directory
holds a Go telemetry mode file set to `off`, so the Go command records no
counters and starts no uploader, and it is the helper's working directory.

A helper that exits with status 1 rejected the blob, which is a malformed
`go.mod`, as is a parsed file that declares no module path. A helper that
cannot start, is killed, reaches a bound, or exits with any other status is a
helper failure. Standard error is retained for diagnostics and never decides
the outcome. The JSON must be one object holding only the fields `go help mod
edit` documents for Go 1.27.0; the rules read `Module.Path`, `Go`,
`Require[].Path`, `Require[].Version`, and both sides of `Replace[]`.

Module roots are the repository-relative parent directories of `go.mod`; the
root module uses `.`. Roots and module paths are byte-sorted. Duplicate module
paths are invalid profile input.

## `go-core`

Provenance:

- source: [official Go module documentation](https://go.dev/ref/mod);
- profile version: `go-core/v1`;
- parser toolchain: Go 1.27.0.

| Rule ID | Applicability | Proposed expectation | Evidence |
| --- | --- | --- | --- |
| `module-topology` | At least one valid `go.mod` | Preserve the exact set of module roots and declared module paths unless a maintainer edits the ratified rule | Sorted root/path pairs |
| `go-version-floor` | At least one valid `go.mod` | Every module declares `go 1.25` or newer | Module roots and parsed `go` directives |
| `no-local-replace` | At least one valid `go.mod` | No `replace` target is a local filesystem path without a module version | Module root and parsed replacement entries |
| `semantic-import-version` | At least one valid `go.mod` | Module path suffixes use `/vN` with `N >= 2`, except documented `gopkg.in` `.vN` paths | Module roots and declared module paths |

`go-version-floor` and `no-local-replace` are pinned profile opinions for
`profiles/v1`, not claims that older directives or local development replaces
are invalid Go. `semantic-import-version` accepts the documented `gopkg.in`
`.vN` form and otherwise checks `/vN`; release-tag compatibility remains
outside the initial offline diff contract.

A replacement is local when the parsed replacement has an empty version; no
path-prefix heuristic is used. A replacement with a version complies and is
still recorded as evidence.

`module-topology` proposes the set of module roots and module paths found at
the evaluated commit as the set to preserve. Evaluated at one commit it
therefore always complies; it can be contradicted only by a later commit
compared with the ratified set.

`go-version-floor` compares the `go` directive with `1.25` in the Go
toolchain's version order:

| `go` directive | Meets the floor |
| --- | --- |
| `1.25`, `1.25rc1`, `1.25.0`, `1.26` | yes |
| `1.24`, `1.24.9`, `1.24rc3` | no |
| absent | no |

A release candidate of `1.25` meets the floor because that order places it
after the language version `1.25`. The `toolchain` directive is not read. A
`go` directive that is not a Go version never reaches the rule: the helper
rejects that `go.mod` as malformed.

`semantic-import-version` checks the last path segment of a module path only
when it is `v` followed by digits and dots:

| Module path ends in | Complies |
| --- | --- |
| no such segment, as in `/version` or `/v2ray` | yes |
| `/v2` or higher, without a leading zero | yes |
| `/v0`, `/v1`, `/v02`, `/v2.0` | no |

A `gopkg.in/` path that ends in `.vN` complies for any decimal `N` without a
leading zero, `.v0` and `.v1` included. A `gopkg.in/` path without that ending
is checked like any other path, so `gopkg.in/yaml/v2` complies and
`gopkg.in/yaml/v1` does not.

## `spf13-idiomatic`

Provenance:

- source:
  [`spf13/go-skills/go/SKILL.md`](https://github.com/spf13/go-skills/blob/e67851cfcca008592c7c4965b8220c7cb37e2f1c/go/SKILL.md);
- source commit: `e67851cfcca008592c7c4965b8220c7cb37e2f1c`;
- profile version: `spf13-idiomatic/v1`.

A Go package directory is a directory outside `vendor` and `testdata`
containing at least one non-test `.go` path at the resolved commit. Its nearest module root is the
longest path-prefix module root. Tacita does not parse build tags or Go source
contents for these rules.

| Rule ID | Applicability | Proposed expectation | Evidence |
| --- | --- | --- | --- |
| `max-package-depth` | At least one Go package directory | Package directories are at most two segments below their nearest module root, not counting a first segment named `internal`, `cmd`, or `pkg` | Sorted violating package directories and counted depths |
| `domain-over-layers` | At least one Go package directory | No package directory basename is `service`, `repository`, `controller`, or `domain` | Sorted matching directories |
| `no-generic-packages` | At least one Go package directory | No package directory basename is `utils`, `helpers`, or `common` | Sorted matching directories |
| `no-heavy-test-frameworks` | At least one valid `go.mod` | Module requirements exclude Ginkgo and mock-generation frameworks | Module roots and matching requirements |

The frozen heavy-framework module prefixes are:

```text
github.com/onsi/ginkgo
github.com/golang/mock
go.uber.org/mock
```

Matching is exact or prefix followed by `/`; plain string-prefix matches do not
count.

The depth of a package directory is the number of path segments between it and
its nearest module root. A segment named `internal`, `cmd`, or `pkg` is not
counted when it is the first segment below that root, so `internal/store/sql`
has depth 2 and `store/internal/sql` has depth 3. A directory deeper than 2 is
recorded with its counted depth.

The two directory-name lists are the pinned source's own: it names
`service/`, `repository/`, `controller/`, and `domain/` as the layer packages
to reject, and `utils/`, `helpers/`, and `common/` as the packages not to
create. Matching is byte exact against a directory's basename, so `util`,
`commons`, and `services` are not matched. The lists are not extended to such
variants, because a profile rule must not claim more than its declared source
says.

The depth and module-prefix parameters are Tacita-authored operationalizations
of the pinned source's broader guidance. They are not literal identifiers
supplied by the upstream document.

The earlier provisional `no-root-pkg` rule is removed: the pinned source
explicitly recommends a single root package as the default for simple
applications. Profile rules may be opinionated, but they must not invert their
declared provenance.

## Applicability and candidate output

Each enabled, applicable rule emits exactly one candidate even when current
evidence complies. A candidate states how many inputs its rule examined, parsed
`go.mod` files or Go package directories, so that a rule recording no fact is
distinguishable from a rule that examined nothing. Non-applicable rules emit no candidate and record a reason.
Current violations are evidence, not automatic rejection.

Profile candidates are ordered by enabled tier order (`go-core`,
`spf13-idiomatic`) and then rule ID bytes. Human-review presentation applies the
frozen hash order from the product gate. The Proficiency adoption run enables
both tiers and requires at least three applicable candidates before timing can
pass.
