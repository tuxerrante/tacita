# Report Contract v1

This document owns the machine-readable experiment report, development lock,
review manifest, review results, canonical encoding, and operational sidecar.

## Canonical JSON

Canonical artifacts use:

- UTF-8 JSON;
- one minified object followed by one LF byte;
- the field order specified below;
- lowercase hexadecimal SHA-1 object IDs and SHA-256 digests;
- base64url without padding for arbitrary path and component bytes;
- decimal metric strings with exactly six digits after the decimal point;
- JSON `null` plus a reason code for undefined metrics;
- no timestamps, runtime durations, process IDs, local paths, hostnames, or
  memory observations unless an artifact schema below explicitly permits the
  field.

Internal comparisons use finite `float64` values before rendering. Negative
zero renders as `"0.000000"`. NaN and infinities are forbidden.

Canonical writers use typed structs rather than maps. Any key/value collection
is rendered as an array sorted by key bytes. Unknown fields or enum values are
decoding errors for v1.

## Byte identities

Every repository byte string is represented as:

```json
{"bytes_b64url":"aW50ZXJuYWwvcmVwb3J0","display":"internal/report"}
```

`display` is the exact UTF-8 string when the bytes are valid UTF-8 and otherwise
is `null`. Consumers compare `bytes_b64url`, never `display`. Text output
renders the bytes themselves through the [text rendering](#text-rendering)
escaping, so it escapes control bytes and terminal escape characters whether or
not the bytes are valid UTF-8.

Candidate IDs are SHA-256 over NUL-joined UTF-8 fields with no trailing NUL:

```text
tacita-candidate-v1, origin, antecedent bytes_b64url, consequent bytes_b64url
```

Profile candidate IDs replace antecedent and consequent with tier and rule ID.
Both are frozen ASCII identifiers and enter the hash as written, not as
`bytes_b64url`:

```text
tacita-candidate-v1, profile, tier, rule ID
```

Worked vectors:

```text
antecedent bytes: config
antecedent bytes_b64url: Y29uZmln
consequent bytes: charts/kapparmor
consequent bytes_b64url: Y2hhcnRzL2thcHBhcm1vcg
candidate ID:
dd2fbb9a369995a25ef008e95a8b6027ebc4b72f44acd0689d933600f1150dbb

tier: go-core
rule ID: module-topology
profile candidate ID:
cea6bdcca635504699b3d5f0a75df225967cc7993d22bc9d692f1124b6c2012d
```

## `tacita.report/v1`

Top-level fields appear in this order:

| Field | Type | Contract |
| --- | --- | --- |
| `schema` | string | Always `tacita.report/v1` |
| `kind` | string | `calibration`, `backtest`, or `profile` |
| `status` | string | `complete`, `failed`, or `inconclusive` |
| `tool` | object | Tacita, Git, and optional Go helper versions |
| `repository` | object | Object format, root, resolved tip, first-parent counts |
| `configurations` | array | Ordered parameter sets and optional lock digest |
| `budgets` | array | Sorted deterministic limits and observed work counts |
| `partitions` | array | `60`, `70`, `80`, `90` cutoff and window records |
| `exclusions` | array | Reason/count pairs sorted by reason |
| `candidates` | array | Origin-specific candidate records |
| `baselines` | array | Frequent, unweighted, shuffled, and no-history records |
| `controls` | array | Young/template control outcomes |
| `profiles` | array | Tier/rule applicability and provenance |
| `preregistered_checks` | array | Positive-control metrics and eligibility |
| `metrics` | array | Per-configuration repository metrics and diagnostics |
| `gates` | array | Deterministic dimensions sorted by gate ID |
| `limitations` | array | Sorted stable limitation codes |
| `failure` | object or null | Typed failure code, bounded detail, and limit data |

`status` describes report production, not experiment acceptance. A complete
report may contain failed gates.

### Repository and partition records

`tool` fields are `tacita_version`, `tacita_binary_sha256`, `git_version`, and
`go_helper_version`, in that order. The optional helper version is `null` when
no profile helper ran. A profile report names only the frozen `go1.27.0`.

`repository` fields are `object_format`, `root_commit`, `resolved_commit`,
`reachable_commits`, `first_parent_events`, `single_parent_events`, and
`merge_result_events`, in that order.

Each `configurations` record contains `configuration_id`,
`development_lock_digest`, `size_weight`, `minimum_opportunities`,
`minimum_confidence`, and `minimum_lift`, in that order. The two minimum ratios
are decimal strings. Calibration reports
contain all 81 records in configuration-ID order; selected backtests contain
one; profile-only reports contain an empty array.

Each budget record contains `id`, `unit`, `limit`, `observed`, and `outcome`.
Runtime and memory budget records contain limits but set canonical `observed`
and `outcome` to `null`; their observations live in the operational sidecar.

The budget IDs, units, and limits are:

| ID | Unit | Limit |
| --- | --- | ---: |
| `distinct_components` | components | 50,000 |
| `distinct_pairs` | pairs | 2,000,000 |
| `distinct_paths` | paths | 2,000,000 |
| `elapsed_time` | nanoseconds | 1,200,000,000,000 |
| `event_components` | components | 100 |
| `event_paths` | paths | 2,000 |
| `first_parent_events` | events | 200,000 |
| `git_stderr` | bytes | 1,048,576 |
| `git_stdout` | bytes | 1,073,741,824 |
| `operational_sidecar_bytes` | bytes | 1,048,576 |
| `pair_observations` | pairs | 20,000,000 |
| `peak_resident_memory` | bytes | 2,147,483,648 |
| `report_bytes` | bytes | 67,108,864 |
| `report_rows` | rows | 100,000 |

`elapsed_time`, `peak_resident_memory`, and `operational_sidecar_bytes` are
observed by the experiment harness, `git_stdout` and `git_stderr` are enforced
by stopping the Git child at the limit rather than counted, and `report_bytes`
cannot hold the size of the report that contains it, so these six records set
`observed` and `outcome` to `null`. A breach of any of them fails the run with
its failure code, and the encoder still enforces the report byte budget.
Every other record's `observed` is non-negative and its `outcome` is `pass`
exactly when `observed` is at most `limit`.

Profile evaluation adds these budget IDs, units, and limits:

| ID | Unit | Limit |
| --- | --- | ---: |
| `profile_go_mod_bytes` | bytes | 1,048,576 |
| `profile_go_mod_files` | files | 64 |
| `profile_go_paths` | paths | 100,000 |
| `profile_helper_elapsed` | nanoseconds | 10,000,000,000 |
| `profile_helper_stderr` | bytes | 1,048,576 |
| `profile_helper_stdout` | bytes | 16,777,216 |

`profile_go_mod_files` observes the `go.mod` files read, `profile_go_mod_bytes`
the largest of them, and `profile_go_paths` the `.go` path entries read. The
three `profile_helper_*` records bound one helper invocation. They are enforced
by stopping the helper at the limit rather than counted, and elapsed time is a
runtime duration, so they set `observed` and `outcome` to `null`.

Each exclusion record contains `scope`, `reason`, and `count`. Only the frozen
scope and reason pairs below are valid. Scope is `event`
or `path`. Records are sorted by scope then reason. A report lists every event
reason (`event_component_limit`, `event_path_limit`, `no_eligible_paths`,
`root_event`) and path reason (`gitlink_path`, `vendor_path`), zero counts
included, so its shape does not depend on which exclusions occurred.

Partition records are ordered `60`, `70`, `80`, `90` and contain percentile,
cutoff object ID, inclusive training event indices, inclusive evaluation event
indices, eligible counts, displayed candidate count, and deterministic work
counts. Indices are one-based. The fields are `percentile`, `cutoff_commit`,
`training_first_event`, `training_last_event`, `evaluation_first_event`,
`evaluation_last_event`, `eligible_training_transactions`,
`eligible_evaluation_transactions`, and `displayed_candidates`, in that order.
The eligible counts are the deterministic work counts. `displayed_candidates`
counts the candidate records at that partition across the report's
configurations.
Training starts at event 1 and holds at least one event, each evaluation
range starts after its training range, consecutive partitions are contiguous,
the `90` partition's evaluation range ends at the last first-parent event, and
each eligible count fits its range.

A `complete` calibration report holds all 81 frozen configurations, each
record matching its frozen grid point, the `60`, `70`, `80`, and `90`
partitions, one metric record per configuration in configuration order, every
frozen budget record, all six exclusion records, the `no_history` baseline and
one record of each other baseline per configuration, and exactly the frozen
development gate set: `no_history_control` for the repository and every other
gate for each configuration, `unweighted_gain` only for non-`unit` weights.
Every candidate, baseline, and gate names a configuration the report holds,
and every observed budget passes, because budget exhaustion produces a `failed`
report instead.

### Candidate records

Candidates are ordered by configuration ID, partition, rank, then candidate ID.
A final full-history proposal uses partition `100`.
Within one configuration and partition, ranks run from 1 without gaps and
never exceed the display limit of 10.

Each inferred candidate contains:

1. `id`, `origin`, `configuration_id`, `partition`, and `rank`;
2. antecedent and consequent byte identities;
3. raw opportunity and support integers;
4. weighted exposure, support, confidence, prevalence, and lift decimal
   strings;
5. bounded supporting and exception evidence arrays ordered by integration
   event index and object ID.

Evidence contains event object ID, event kind, one-based integration index, and
sorted path/status records. Canonical reports never contain blob contents.

A candidate's evidence fields are `supporting_evidence` and
`exception_evidence`, after the weighted decimals. Each holds `total_events`,
the pre-sampling event count, and `events`. An evidence event holds
`object_id`, `kind` (`root`, `single-parent`, or `merge-result`), `index`,
`total_paths`, the pre-sampling path count, and `paths`, whose records hold
`path` as a byte identity and `status` (`A`, `D`, `M`, or `T`), sorted by path
bytes. A training partition's supporting events number its raw support, and
its exception events number its raw opportunity minus its raw support.

Each candidate retains at most 20 supporting and 20 exception events. When
more exist, retain the 10 earliest and 10 latest by integration index, then
render them in ascending index/object-ID order. Within one evidence event,
retain every path mapped to the candidate's antecedent or consequent plus at
most 20 other paths selected by path-byte order. Report total pre-sampling
event and path counts beside the bounded evidence.

Calibration and control reports set candidate evidence arrays empty while
retaining total evidence counts. Full evidence is generated only for the
selected configuration's development diagnostics and holdout backtest.

Every record of `candidates` has origin `inferred`. Profile candidates are the
applicable records of `profiles`.

### Profile records

Profile records use the same ID and provenance fields defined in
[`profiles.md`](profiles.md), plus applicability, compliance evidence, and
optional non-applicability reason. A report holds one record per rule of each
enabled tier, applicable or not, ordered by tier (`go-core`, then
`spf13-idiomatic`) and then by rule ID bytes. Each record contains, in this
order:

| Field | Type | Contract |
| --- | --- | --- |
| `id` | string | The profile candidate ID of `tier` and `rule_id` |
| `origin` | string | Always `profile` |
| `tier` | string | `go-core` or `spf13-idiomatic` |
| `rule_id` | string | A frozen rule ID of that tier |
| `profile_version` | string | `go-core/v1` or `spf13-idiomatic/v1`, matching `tier` |
| `source_url` | string | The rule's source: an `https://` URL of printable characters without spaces, at most 2,048 bytes |
| `source_commit` | string or null | The tier's pinned source commit; `null` for `go-core`, whose source is not a pinned revision |
| `expectation` | string | The rule's frozen expectation text: non-empty UTF-8 without control characters, at most 2,048 bytes |
| `applicable` | boolean | Whether the rule applies at the resolved commit |
| `not_applicable_reason` | string or null | `profile_not_applicable` exactly when `applicable` is `false` |
| `complies` | boolean or null | Whether the tree meets the expectation; `null` exactly when `applicable` is `false` |
| `checked` | integer or null | The number of inputs the rule examined, at least 1; `null` exactly when `applicable` is `false` |
| `evidence` | array | Evidence facts in canonical order; empty when `applicable` is `false` |

Tier, rule ID, version, and source commit outside the frozen catalog of
[`profiles.md`](profiles.md) are encoding and decoding errors. An applicable
record is the profile candidate that review presents; a record that is not
applicable emits no candidate. The reason does not repeat which input was
missing, because each rule's applicability condition is frozen with the rule.

`checked` counts the parsed `go.mod` files for a rule that needs a valid
`go.mod` and the Go package directories for a rule that needs one. It lets a
reader tell a rule that examined its inputs and recorded no fact from a rule
that examined nothing: a compliant record with empty `evidence` still states
how much it checked. Text renders the count with its unit, `go_mod_files` or
`package_directories`.

Each evidence fact contains `module_root`, `module_path`, `go_directive`,
`directory`, `depth`, `replacement`, `requirement`, and `violation`, in that
order. `violation` is a boolean; every other field is `null` when the fact does
not carry it, and a fact carries at least one of them:

- `module_root`, `module_path`, `go_directive`, and `directory` are byte
  identities;
- `depth` is a non-negative integer;
- `replacement` holds `old_path`, `old_version`, `new_path`, and `new_version`,
  and `requirement` holds `path` and `version`, all byte identities. An empty
  version is the directive's own empty version.

Facts are in strictly ascending order, compared field by field in the order
above, a `null` field before any value, byte identities by their bytes, depth
numerically, `replacement` and `requirement` by their fields in order, and
`false` before `true`. `complies` is `false` exactly when at least one fact has
`violation` set. Evidence is not sampled; the report byte budget bounds it.

A `profile` report holds empty `configurations`, `partitions`, `exclusions`,
`candidates`, `baselines`, `controls`, `preregistered_checks`, and `metrics`
arrays, and its only gate is the profile-wide gate below. Profile records and
that gate appear in no other kind of report. `repository`, `limitations`, and
`failure` keep their contracts.

A `complete` profile report additionally holds:

- every rule of at least one tier, and every rule of each tier it holds;
- applicability that agrees across the rules sharing a condition: the five
  rules that need a valid `go.mod` apply together, and so do the three that
  need a Go package directory;
- one `checked` count across the applicable rules sharing a condition;
- `tool.go_helper_version` set exactly when the `go.mod` rules apply;
- exactly the profile budget records, each observed budget passing: the six
  profile budgets, `elapsed_time`, `git_stderr`, `git_stdout`,
  `operational_sidecar_bytes`, `peak_resident_memory`, `report_bytes`, and
  `report_rows`;
- exactly one gate, `applicable_profile_candidates`.

A `failed` profile report holds no profile record and no gate. Malformed
`go.mod` content and duplicate module paths fail with
`malformed_profile_input`. A missing Go 1.27.0 toolchain, a helper that exits
unsuccessfully, and helper output that is not the documented JSON fail with
`profile_helper_failure`. Exhausting a profile budget fails with that budget's
code:

| Budget | Failure code |
| --- | --- |
| `profile_go_mod_bytes` | `budget_profile_go_mod_bytes` |
| `profile_go_mod_files` | `budget_profile_go_mod_files` |
| `profile_go_paths` | `budget_profile_go_paths` |
| `profile_helper_elapsed` | `budget_profile_helper_elapsed` |
| `profile_helper_stderr` | `budget_profile_helper_stderr` |
| `profile_helper_stdout` | `budget_profile_helper_stdout` |

Such a failure sets `limit` to the frozen limit and `observed` either to `null`
or to a count above it. For the three input budgets that count is what the
resolved commit holds, not where reading stopped: every `go.mod` file, the
size of the largest `go.mod`, or every `.go` path entry. A commit over several
input budgets fails with the first of `profile_go_mod_files`,
`profile_go_mod_bytes`, and `profile_go_paths`.

Each preregistered check contains `id`, antecedent and consequent byte
identities, raw opportunity, raw support, weighted confidence, weighted lift,
`eligible`, and `excluded_by`, in that order. `excluded_by` lists every
selected-configuration threshold that rejected the pair. The check is reported
even when the pair is not an eligible or displayed candidate.

### Metrics and gates

Each repository metric record contains `configuration_id`,
`micro_adherence`, `macro_adherence`, `coverage`, `cutoff_abstention`,
`minimum_jaccard`, and `rank_correlation_diagnostics`, in that order. Baseline
and control records contain `configuration_id`, `id`, the same applicable
metric fields, and diagnostic outcome. Baseline and control outcomes do not
enter the conjunctive engineering gate unless a frozen requirement names that
specific baseline or control.

`rank_correlation_diagnostics` holds one metric per adjacent cutoff pair, in
cutoff order. Metric records are sorted by configuration ID.

Baseline IDs are `frequent_consequent`, `hash_shuffled`, `no_history`, and
`unweighted`. Each configuration has one of each but `no_history`, which is a
single record with `null` configuration ID whose metrics report
`below_inference_floor` and whose `outcome` is the control's `pass` or `fail`.
A `unit` configuration's `unweighted` record reports `identical_baseline` for
every metric. The other baselines set `outcome` to `null`: their comparisons
are the gates that name them. Baselines are sorted by configuration ID, `null`
first, then ID.

Control IDs are `template_origin` and `young_repository`. A control record
holds `configuration_id` (`null`), `id`, `inferred_candidates`,
`root_event_excluded`, and `outcome`, sorted by ID. Development repository
reports have no control records.

A metric is:

```json
{"value":"0.812500","reason":null}
```

or:

```json
{"value":null,"reason":"no_opportunities"}
```

Gate records contain `configuration_id`, `id`, `outcome`, `metric`, `operator`,
`threshold`, and `reason`, in that order. Profile-wide gates use `null`
configuration ID. Outcomes are `pass`, `fail`, or `inconclusive`. Operators are
`>=` and `<=`, and `threshold` is a decimal string. Gates are sorted by ID,
then configuration ID with `null` first.
A `pass` or `fail` gate holds a defined metric on the matching side of its
threshold and a `null` reason; an `inconclusive` gate holds an undefined metric
and repeats its reason.

Stable development gate IDs are:

```text
adjacent_jaccard
coverage
cutoff_display
evaluation_windows_covered
frequent_consequent_gain
no_history_control
shuffled_control_gain
unweighted_gain
```

Each names one frozen development engineering requirement decided on one
repository. Its operator and threshold are fixed: `adjacent_jaccard` `>=` 0.50,
`coverage` `>=` 0.05, `cutoff_display` and `evaluation_windows_covered` `>=` 1,
`frequent_consequent_gain` `>=` 0.10, `shuffled_control_gain` `>=` 0.05,
`unweighted_gain` `>=` 0, and `no_history_control` `<=` 0. A `pass` or `fail`
gate holds a defined metric on the matching side of its threshold and a `null`
reason, except that a metric rendering as the threshold's decimal string may
carry either outcome, because the outcome was decided on the unrounded value; an `inconclusive` gate holds an undefined metric and repeats its
reason. `no_history_control` is a repository gate with `null`
configuration ID. `unweighted_gain` is omitted for a `unit` configuration,
whose baseline is itself. A gate over both micro and macro adherence reports
the smaller of the two differences as its metric.

The stable profile-wide gate ID is:

```text
applicable_profile_candidates
```

Its configuration ID is `null`, its operator is `>=`, and its threshold is 3,
the number of applicable candidates the adoption study needs before timing can
pass. Its metric is the number of applicable profile records in the report. It
is `pass` exactly when that number is at least 3 and `fail` otherwise; it is
never `inconclusive`.

Stable undefined-metric reasons are:

```text
no_eligible_evaluation_events
no_opportunities
no_candidates
below_inference_floor
identical_baseline
empty_candidate_sets
insufficient_rank_overlap
profile_not_applicable
```

Stable failure codes are:

```text
unsupported_platform
unsupported_architecture
unsupported_git_version
unsupported_object_format
incomplete_repository
malformed_git_output
malformed_profile_input
profile_helper_failure
budget_events
budget_unique_paths
budget_unique_components
budget_pair_observations
budget_unique_pairs
budget_git_stdout
budget_git_stderr
budget_elapsed
budget_memory
budget_report_rows
budget_report_bytes
budget_profile_go_mod_bytes
budget_profile_go_mod_files
budget_profile_go_paths
budget_profile_helper_elapsed
budget_profile_helper_stderr
budget_profile_helper_stdout
cancelled
internal_invariant
```

Stable exclusion reasons are:

```text
root_event
no_eligible_paths
event_path_limit
event_component_limit
vendor_path
gitlink_path
```

Stable limitation codes are:

```text
merge_policy_sensitive
pull_request_boundaries_unavailable
rename_identity_unavailable
generated_status_not_inferred
sha1_only
linux_amd64_only
profile_policy_opinion
human_inspected_holdout
single_reviewer
single_configuration_holdout
small_review_sample
self_attested_freeze
timing_label_coupling
evidence_metadata_confidential
```

`failure` fields are `code`, `operation`, `observed`, `limit`, and
`diagnostic_digest`. Raw Git stderr and local paths are operational diagnostics,
not canonical failure detail.

For `budget_elapsed` and `budget_memory`, canonical `observed` is `null` unless
Tacita's own accounting observed the limit before external termination.

For the 100,000-row budget, one row is one partition, exclusion, candidate,
candidate-evidence event, baseline, control, profile, preregistered check,
metric diagnostic, gate, limitation, or failure record. Path records retained
inside one candidate-evidence event and evidence facts retained inside one
profile record do not add rows. Top-level scalar objects do not add rows.

## `tacita.grid/v1`

The canonical grid fields are schema, minimum training transactions, minimum
raw support, ordered size weights, ordered opportunity thresholds, ordered
confidence thresholds, ordered lift thresholds, display limit, ordered ranking
keys, and grid digest. Values are exactly those frozen in the candidate
configuration grid. The digest is SHA-256 over the preceding canonical fields.

The fields are `schema`, `minimum_training_transactions`,
`minimum_raw_support`, `size_weights`, `minimum_opportunities`,
`minimum_confidence`, `minimum_lift`, `display_limit`, `ranking_keys`, and
`grid_digest`. Size weights follow the frozen simplicity order; thresholds are
ascending, ratios as decimal strings. The ranking keys are
`weighted_confidence_descending`, `weighted_lift_descending`,
`raw_support_descending`, `raw_opportunity_descending`,
`antecedent_bytes_ascending`, and `consequent_bytes_ascending`.

Every artifact digest over "the preceding canonical fields" hashes the
canonical artifact bytes of an object holding exactly those fields in order:
one minified object followed by one LF byte.

## `tacita.dev-lock/v1`

The canonical development lock fields are:

1. `schema`: `tacita.dev-lock/v1`;
2. `corpus`: ordered development and control repository object IDs;
3. `environment`: Linux architecture, exact Git version, Tacita binary digest,
   and optional Go helper version;
4. `grid_digest`: SHA-256 of canonical grid JSON;
5. `selector`: `development-selector-v1`;
6. `configuration_id`;
7. `parameters`: size weight, opportunity, confidence, and lift thresholds;
8. `development_reports`: ordered repository/report-digest pairs;
9. `selector_metrics`: ordered metric/value pairs;
10. `lock_digest`: SHA-256 of the preceding canonical fields.

The field names are `schema`, `corpus`, `environment`, `grid_digest`,
`selector`, `configuration_id`, `parameters`, `development_reports`,
`selector_metrics`, and `lock_digest`. `corpus` lists the `golang/tools`,
Kubernetes, `go-starter`, and Proficiency commits in corpus-table order; the
configuration holdout is not part of it. `environment` holds `architecture`
(`linux/amd64`), `git_version`, which must be the frozen reference version
`2.55.0`, `tacita_binary_sha256`, and `go_helper_version`. `parameters` holds `size_weight`,
`minimum_opportunities`, `minimum_confidence`, and `minimum_lift`.
`development_reports` holds `repository_object_id` and `report_digest` for
`golang/tools`, then Kubernetes, where the digest is the SHA-256 of the report's
canonical bytes. `selector_metrics` holds `metric` and `value` records for
`worst_case_frequent_consequent_gain`, `worst_case_coverage`, and
`minimum_adjacent_jaccard`, in selector key order, as decimal strings.
A lock is written and decoded only if its corpus, grid digest, selector,
configuration, and parameters are the frozen values and its digest covers its
fields.

The holdout command requires the lock and verifies every embedded digest and
repository object ID before reading holdout history.

## `tacita.review-manifest/v1`

The review manifest contains schema, report digest, repository object ID,
selected candidate IDs, selected deviation identities, evidence references,
selection hashes, and manifest digest. It is written before candidate content
is displayed. Labels and decision durations are written to a separate review
result that references the immutable manifest digest. The manifest digest is
SHA-256 over the preceding canonical fields.

## `tacita.review-result/v1`

The review result contains schema, status (`complete` or `invalid`), manifest
digest, reviewer relationship, ordered candidate and deviation labels, evidence
references inspected, optional rationale, monotonic elapsed decision durations,
optional invalidation reason, and result digest. The frozen invalidation reason
is `external_interruption`. The result digest is SHA-256 over the preceding
canonical fields. The result never modifies the immutable analytical report or
review manifest.

## 🔍 `tacita.profile-review-result/v1`

The profile review result records one timed profile adoption study. The study
has no review manifest: it presents every applicable profile candidate of one
profile report, and the result names that report by digest. Its fields appear
in this order:

1. `schema`: `tacita.profile-review-result/v1`;
2. `report_digest`: SHA-256 of the canonical profile report whose candidates
   were presented;
3. `repository_object_id`: that report's resolved commit;
4. `reviewer`: `id`, a free-form identifier, and `kind`, `human` or
   `automated_agent`;
5. `candidates`: every applicable profile candidate in presentation order;
6. `elapsed_duration_ns`: the monotonic clock reading when the study stopped;
7. `outcome`: `pass`, `fail`, or `invalid`;
8. `reason`: `null` exactly when the outcome is `pass`;
9. `result_digest`: SHA-256 over the preceding canonical fields.

The clock starts immediately before candidate generation, and every clock
reading is nanoseconds since that start. The reviewer `id` is non-empty UTF-8
without control characters, at most 256 bytes.

Each candidate holds `id`, `origin` (`profile`), `tier`, `rule_id`, `decision`,
and `decided_at_ns`, in that order. `id` is the profile candidate ID of `tier`
and `rule_id`. Presentation order is strictly ascending in the frozen
product-review hash of [`experiment.md`](experiment.md#frozen-samples-and-blinding):

```text
tacita-product-review-v1, repository object ID, profile-candidate,
profile, profile tier, rule ID
```

Worked vector:

```text
repository object ID: 0123456789abcdef0123456789abcdef01234567
tier: go-core
rule ID: module-topology
presentation hash:
39fdf3dae940aa7273c04f5897c363885964180eebe32b1fe0ee653e1252d2f2
```

`decision` is `accept_at_warn` or `reject`, and `decided_at_ns` is the clock
reading when it was entered. Both are `null` for a candidate the study stopped
before deciding. Decided candidates form a prefix of the presentation order
with non-decreasing readings no later than `elapsed_duration_ns`. The study
stops at the third `accept_at_warn`, whose reading is then
`elapsed_duration_ns`, and no decision follows one entered after the
10-minute adoption limit of 600,000,000,000 nanoseconds.

The outcome is derived, in this order:

1. `invalid` with reason `external_interruption` when the study was interrupted
   from outside, whatever was decided;
2. `fail` with `too_few_applicable_candidates` when fewer than three candidates
   exist;
3. `pass` when the third `accept_at_warn` was entered no later than the limit;
4. `fail` with `adoption_time_limit` when `elapsed_duration_ns` reached the
   limit;
5. `fail` with `too_few_accepted` when every candidate was decided.

A result that stops under the limit with a candidate left undecided is valid
only as `invalid`. Unknown fields, unknown enum values, and a result over
1,048,576 bytes are decoding errors. The result never modifies the profile
report it names.

## `tacita.evidence/v1`

The evidence index is the final experiment-run envelope. It contains:

1. schema and experiment ID;
2. ordered artifact kind/digest pairs for the development lock, analytical
   reports, review manifest, review result, and operational sidecars;
3. deterministic analytical gate outcomes;
4. operational time and memory gate outcomes;
5. product-review gate outcomes;
6. final lane and experiment outcomes;
7. evidence-index digest.

The field names are `schema`, `experiment_id` (`tacita-experiment-1`),
`artifacts`, `analytical_gates`, `operational_gates`, `product_review_gates`,
`lanes`, `experiment_outcome`, and `evidence_digest`:

- each artifact holds `kind` (`development_lock`, `analytical_report`,
  `review_manifest`, `review_result`, `operational_sidecar`, `profile_report`,
  or `profile_review_result`), `repository_object_id` and `run`, both `null`
  for the lock, and `digest`. Artifacts are ordered by kind as listed, then by
  corpus order, then by run. The two profile kinds reference the profile
  adoption study's canonical profile report and review result; they name the
  Proficiency commit and run 1, because the study runs once;
- each analytical gate holds `repository_object_id`, `run`, `outcome`, and
  `passing_configurations`, one per analytical report artifact in the same
  order. Its outcome is `pass` or `fail`. A development report records how many
  configurations pass every gate there, zero when it is not `complete`, and
  passes exactly when that count is positive. A control report records a
  `null` count and passes when its role's control passes;
- each operational gate holds `repository_object_id`, `run`,
  `elapsed_outcome`, and `memory_outcome`, `pass` or `fail` against the frozen
  20-minute and 2 GiB budgets, one per operational sidecar artifact in the
  same order. Every analytical report has a sidecar for the same run, and runs
  are numbered 1 and 2;
- `product_review_gates` stays empty, and no `review_manifest` or
  `review_result` artifact is recorded, until a blinded review exists;
- `lanes` holds `inferred`, then `profile`, each with `outcome` and a `reason`
  that is `null` only for `pass`. The inferred lane fails without a lock, with
  the first lane failure in repository-then-reason order, the order the
  selection summary prints, or `no_selectable_configuration`, and is
  `inconclusive` with `holdout_not_run` once a lock exists. The profile lane
  follows the profile artifacts the index holds:
  - without any, it is `inconclusive` with `not_run`;
  - with a `profile_report` and no `profile_review_result`, the report is not
    `complete` and the lane fails with `report_not_complete`;
  - with both, it takes the review result's outcome: `pass`, `fail` with that
    result's reason, or `inconclusive` with `external_interruption` when the
    result is `invalid`;
- `experiment_outcome` is the lanes' conjunction.

A `profile_review_result` is recorded only beside its `profile_report`, which
is a `profile` report of the Proficiency commit with both tiers enabled, and
only when its report digest, repository object ID, and candidates are that
report's. A `profile_report` is recorded only when it carries every limitation
[`experiment.md`](experiment.md) requires of an adoption report:
`evidence_metadata_confidential`, `human_inspected_holdout`,
`self_attested_freeze`, `single_configuration_holdout`, `single_reviewer`,
`small_review_sample`, and `timing_label_coupling`. The profile adoption
study's outcome is carried by the profile lane; it adds no
`product_review_gates` record.

Sidecars cover every corpus repository's runs 1 and 2. Until a blinded review
exists, the inferred lane fails, with a lane failure reason, exactly when the
index holds no lock.
A lock is accepted only beside a report for every run, byte-identical reports
for both runs of each repository, and passing analytical, elapsed, and memory
gates, the conditions under which the selector can write one.

The evidence-index digest is SHA-256 over the preceding canonical fields.
The index is canonical for a recorded run, but two executions may have
different sidecar digests and therefore different evidence-index bytes. The
byte-identity engineering gate applies to analytical reports generated with
identical resolved inputs, configurations, and tool versions.

## `tacita.operation/v1`

The operational sidecar is not deterministic experiment evidence. It is
serialized with the canonical JSON rules above and contains these fields in
order:

1. `schema`: `tacita.operation/v1`;
2. `report_digest`;
3. `elapsed_duration_ns`;
4. `peak_resident_bytes`;
5. `process_exit_status`;
6. `reference_runner`;
7. `diagnostic_paths`, which is `null` when absent;
8. `sidecar_digest`, SHA-256 over the preceding canonical fields.

`report_digest` is `null` when the run wrote no report.
`process_exit_status` is the exit code, or 128 plus the signal that killed the
run, and never exceeds 255. `reference_runner` describes the runner and is never empty.

The sidecar is size-bounded, must never contain source blobs or unredacted Git
stderr, and never rewrites canonical report bytes. It records the runtime and
memory gate outcomes used alongside the canonical analytical gates in the
experiment evidence bundle.

## Text rendering

Text is rendered exclusively from a decoded v1 model. It does not recompute
metrics or gates. Sections follow top-level report order; records retain
canonical array order. Arbitrary bytes and control characters are escaped.

The rendering is a pure function of the model. It holds no timestamp, color,
or terminal-width, locale, or environment dependence. Every line ends with one
LF byte and is never wrapped or truncated, so a long value makes a long line.
The output is ASCII: bytes `0x20` through `0x7e` and LF.

### Values

Every string of the model is rendered in one of two forms, and a null field
renders as the marker `(none)`:

- a quoted string, used for every byte identity, `tool` version, `source_url`,
  `expectation`, and failure `operation`;
- a word, used for every enumeration value, identifier, object ID, and digest.
  A non-empty value made only of ASCII letters, digits, and the bytes `.`,
  `_`, `-`, and `/` renders bare; any other value renders as a quoted string.

A quoted string starts and ends with `"` and renders each byte of the value in
turn:

| Byte | Rendering |
| --- | --- |
| `\` | `\\` |
| `"` | `\"` |
| any other byte from `0x20` through `0x7e` | itself |
| every remaining byte | `\x` and its two lowercase hexadecimal digits |

The escaping works on bytes, not code points, so it needs no `display` string
and no Unicode table: a non-ASCII character renders as the escapes of its UTF-8
bytes, U+202E as `\xe2\x80\xae`, and invalid UTF-8 renders the same way. It is
lossless and unambiguous. Distinct values render distinctly, and reversing the
table recovers exactly the bytes of `bytes_b64url`.

No value can therefore emit a control byte, an escape sequence, a
bidirectional control, or a line break, and none can forge renderer structure:
a line is always a renderer label followed by values, a bare word holds no
space, `=`, `,`, `:`, `"`, or parenthesis, and a quote inside a quoted string
is always escaped. Booleans render as `true` and `false`, integers in decimal,
and decimals as their canonical six-digit strings. A metric renders as its
value, or as `undefined:` followed by its reason.

### Layout

The first three lines are `schema`, `kind`, and `status`, each as
`name: value`. Every later section follows one empty line. `tool` and
`repository` render their name on one line, then each field in canonical order
as an indented `name: value` line. `failure` renders the same way and is
omitted when it is `null`.

An array section renders `name: count`, then its records, and is omitted when
the array is empty. Except for profile records, a record is one line indented
by two spaces holding `key=value` pairs in canonical field order, separated by
single spaces. Nested fields use dotted keys, and a list renders its words
separated by commas. A limitation is one indented word.

A profile record follows one empty line and renders every field:

```text
profile
  id: 733197feeaf07a7973b7a9baa33dbe79f9d876e97631a9768fc1203caf38828b
  origin: profile
  tier: go-core
  rule_id: go-version-floor
  profile_version: go-core/v1
  source_url: "https://go.dev/ref/mod"
  source_commit: (none)
  expectation: "The frozen expectation of go-version-floor."
  applicable: true
  not_applicable_reason: (none)
  current_tree: exceptions
  checked: 2 go_mod_files
  exceptions: 1
  evidence: 2
    fact: module_root="." go_directive="1.27"
    exception: module_root="tools" go_directive="1.21"
```

A profile record proposes an expectation for a maintainer to ratify, so text
presents a tree that does not meet it as holding exceptions to the proposal,
not as a failure. `current_tree` renders the `complies` field: `complies` for
`true`, `exceptions` for `false`, and `(none)` for `null`. `exceptions` holds
the number of facts whose `violation` field is set and `evidence` the number of
facts; both are exact whatever text renders below them. Each fact is one line,
labelled `exception` when its `violation` field is set and `fact` otherwise,
holding only the fields the fact carries.

A record holding at most 20 facts renders them all in canonical order. A
longer list renders 20 facts, the exceptions first and then the other facts,
each group in canonical order, and ends with one line that counts what text
left out:

```text
    not_rendered: exceptions=386 facts=0
```

The canonical JSON holds every fact. A single profile record renders alone as
exactly these lines, without the preceding empty line.

Sections that grow with the configuration grid are bounded, and the canonical
JSON remains the authority for what text omits:

- `gates` renders each gate with a `null` configuration ID in full, then one
  line per configuration holding `configuration_id` and one `gate ID=outcome`
  pair per gate of that configuration. Configurations appear in the order the
  array first names them, and gates in array order. Metrics, thresholds, and
  reasons of per-configuration gates are not rendered;
- `baselines` renders `configuration_id`, `id`, and `outcome` of each record
  with a `null` configuration ID, then `not_rendered` with the number of
  per-configuration records;
- `metrics` renders only `not_rendered` with the number of records;
- `candidates` renders one line per record with every scalar field. Each
  evidence field renders `total_events` and `events_not_rendered`, the number
  of retained events that text omits.

A complete calibration report therefore renders one line per configuration,
one per configuration's gates, and one per displayed candidate.
