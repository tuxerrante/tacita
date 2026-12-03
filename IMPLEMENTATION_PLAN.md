# Tacita Implementation Plan

Status: Milestone 0 contract re-frozen; Milestones 1 to 3 complete; the
development lane failed, so the inferred lane fails without holdout evaluation;
the Milestone 5 decision on that failure is recorded; Milestone 4 complete, with
the profile lane passing as agent-reviewed; on 2026-12-02 the maintainer decided
that pass is not enough to start the profile-only product

Active milestone: extend the profile evidence beyond the
[profile study result](docs/experiment.md#-profile-adoption-study-result),
with a human review of a repository that has exceptions, the one open item of
the [Milestone 4 delivery sequence](#-milestone-4-delivery-sequence)

Product implementation: limited to the frozen evidence-first experiment

This file is the operational plan. It intentionally does not repeat the product
definition, experimental protocol, or architecture:

- [`docs/product.md`](docs/product.md) defines the product boundary;
- [`docs/experiment.md`](docs/experiment.md) defines what evidence can validate
  or falsify the product hypothesis;
- [`docs/architecture.md`](docs/architecture.md) defines implementation,
  security, and testing contracts.

## 🎯 Goal

Build the smallest evidence-first vertical slice that can answer:

> Can Tacita surface stable, explainable candidate conventions that maintainers
> recognize as intentional and worth checking?

The first slice ends at deterministic proposal reports:

```text
Git history
  -> normalized component transactions
  -> directional candidate conventions
  -> temporal and product-relevance evaluation
  -> deterministic reports
```

Product ratification, product manifests, and enforcement begin only after the
experiment passes its frozen gates. Experiment review manifests are evidence
artifacts, not product policy.

## 🚦 Current implementation

Implemented:

- a Go 1.27 module with zero runtime dependencies;
- `tacita calibrate`, which writes one frozen development or control
  repository's canonical calibration report and refuses every other commit,
  and `tacita select`, which writes the development lock or the lane failure
  summary;
- the reference environment image with Go 1.27.0 and Git 2.55.0, and
  `tacita-harness`, which runs calibration as child processes, records
  operational sidecars from outside Tacita, applies the selector, runs the
  timed profile adoption study on request, and writes the evidence index;
- process-boundary exit codes and signal cancellation;
- in-memory CLI tests;
- supported Linux/amd64, Git 2.43+, and SHA-1 validation;
- bounded, isolated revision resolution to a full commit object ID;
- a run-scoped repository value that fails closed unless its constructor
  validated the environment and classified the repository target;
- rejection of shallow, grafted, alternate-backed, and promisor repositories
  before any history command can run;
- bounded Git output that stops the child at its limit;
- streamed first-parent event metadata, validated as a chain while it is read;
- deterministic classification of unavailable objects found by first-parent
  commit traversal, with conservative fallback for unclassifiable Git failures;
- streamed `diff-tree` records normalized into per-event changed paths, with
  disjoint exclusion counts and no cross-event accumulation;
- lexical path-to-component projection into bounded, deduplicated transactions;
- repository-wide distinct path and component identity budgets enforced before
  transaction visitors observe an over-limit event;
- bounded single-pass descriptive accumulation with interned components, raw
  and weighted state for all three size modes, detached snapshots, and atomic
  invalid-transaction, observation, and pair-budget failures;
- deterministic post-aggregation derivation of finite descriptive candidate
  metrics from one completed aggregate for any of the 81 frozen grid
  configurations supplied to it, with inference abstention below 100 eligible
  transactions, the fixed raw-support floor, and the frozen byte-level ranking
  tie-breakers;
- the four frozen expanding cutoffs over the complete first-parent event
  sequence, chain-order positioning of eligible transactions, one fold with a
  detached training snapshot at each cutoff, and the first 10 ranked
  candidates of every supplied grid configuration at each cutoff;
- indexed evaluation windows with pooled micro and macro adherence, coverage,
  cutoff abstention, adjacent-cutoff Jaccard, and Kendall tau-b diagnostics,
  each undefined value carrying its frozen reason;
- frequent-consequent and unweighted baselines for every configuration, the
  frozen hash-shuffled event order replayed through the same fold and
  evaluation, and the no-history control;
- per-configuration development gate outcomes for every frozen requirement a
  single repository decides, combined conjunctively, and the no-history gate;
- canonical `tacita.report/v1` calibration reports and the `tacita.grid/v1`
  artifact, with validation, strict canonical decoding, and the report row and
  byte budgets;
- the Git version and reachable commit count for the report's tool and
  repository records;
- `development-selector-v1` over the frozen development and control reports,
  with lane failures for non-deterministic, over-budget, incomplete, or
  control-failing runs, and the canonical `tacita.dev-lock/v1` writer;
- real-repository coverage for bare repositories, hostile revisions, unusual
  paths, ambient Git isolation, unsupported formats, and cancellation;
- incremental and full repository quality gates.

Not implemented:

- profile evaluation;
- text rendering;
- proposal, ratification, manifests, or checking.

The current CLI is the experiment's calibration surface. Its shape may change
when the first product command contract is frozen. The implemented Git boundary
is likewise provisional and still under review; each review pass so far has
found and fixed a defect, recorded in
[`docs/architecture.md`](docs/architecture.md#repository-targeting).

## 📊 Frozen Milestone 0 decisions

Milestone 1 must implement these contracts without changing them from
development or holdout results:

| Decision | Required output |
| --- | --- |
| [Evaluation corpus](docs/experiment.md#frozen-evaluation-corpus) | Frozen: repository roles and immutable commit IDs |
| [Product gate](docs/experiment.md#frozen-product-relevance-gate) | Frozen: blinded review protocol and numeric precision thresholds |
| [Integration history](docs/architecture.md#integration-history) | Frozen: first-parent events, net merge diffs, and merge-policy limits |
| [Temporal weighting](docs/experiment.md#descriptive-model) | Frozen: no temporal decay in the first experiment |
| [Temporal backtest](docs/experiment.md#temporal-evaluation) | Frozen: expanding 60/70/80/90 percent cutoffs and non-overlapping 10% windows |
| [Gate outcomes](docs/experiment.md#gate-outcome-semantics) | Frozen: conjunctive pass, fail, inconclusive, and undefined metrics |
| [Candidate calibration](docs/experiment.md#candidate-configuration-grid) | Frozen: 81 configurations, selector, ranking, and development lock |
| [Engineering gate](docs/experiment.md#frozen-engineering-gate) | Frozen: determinism, controls, adherence, coverage, stability, and cost |
| [Report contract](docs/report-v1.md) | Frozen: report, development lock, review manifest, sidecar, encoding, and ordering |
| [Git boundary](docs/architecture.md#supported-experiment-environment) | Frozen: Linux/amd64, Git 2.43+, SHA-1, complete local objects, and no rename inference |
| [Component projection](docs/architecture.md#component-projection) | Frozen: lexical parent directories, root, modules, gitlinks, vendor, and symlinks |
| [Resource budgets](docs/architecture.md#resource-limits) | Frozen: events, paths, components, pairs, configurations, bytes, time, memory, and rows |
| [Profiles](docs/profiles.md) | Frozen: parser, applicability, identifiers, rule semantics, and provenance |
| [Threat model](docs/threat-model.md) | Frozen: assets, trust boundaries, controls, residual risks, and exclusions |

The dated amendment record in
[`docs/experiment.md`](docs/experiment.md#freeze-record) documents corrections
made after human review of public history but before Tacita produced Kapparmor
candidate or metric output. The experiment is re-frozen; later changes require
a newly preregistered run. Kapparmor results cannot modify this table.

## 🚦 Completed Milestone 2 delivery sequence

Milestone 2 was delivered as four dependency-safe pull requests with one
motivation each. They operate on frozen configuration values, synthetic
transaction sequences, or completed aggregates, and none reads the development
or holdout corpus:

1. completed: add the pure `internal/mining` accumulation fold: intern component
   identities, maintain component-keyed opportunity and weighted occurrence
   sums, maintain pair-keyed raw and weighted support, compute all three frozen
   size weights and their run-wide eligible-transaction totals side by side,
   and enforce the directional-observation and distinct-pair budgets with typed
   errors;
2. completed: define and validate the 81 frozen grid configurations and their
   canonical identifiers;
3. completed: derive finite metrics and apply abstention, raw-support,
   opportunity, confidence, and lift eligibility for one supplied
   configuration;
4. completed: assign the frozen total ranking and reject ambiguous component or
   directional-pair identities before returning candidates.

The four pull requests respectively own accumulation and resource exhaustion,
configuration enumeration, candidate eligibility, and canonical candidate
output. None introduces temporal cutoffs, baselines, controls, report encoding,
CLI wiring, concurrency, or runtime dependencies.

Development calibration is not a Milestone 2 shortcut over final-history
aggregates. Its selector requires temporal partitions, baselines, controls, and
canonical reports, so the development lock is produced in Milestone 3 before
any holdout report. Moving that work changes only the operational milestone
boundary; the frozen grid, selector, corpus, report, and holdout rules remain
unchanged.

## 🚦 Completed Milestone 3 delivery sequence

Milestone 3 was built as dependency-safe pull requests with one motivation each.
Each one updates the document that owns its behavior, is tested on synthetic
sequences and real temporary repositories, and records its cost measured on the
development corpus. No step reads the configuration holdout:

1. completed: fold eligible transactions over the frozen expanding cutoffs:
   position each transaction at its first-parent event index, snapshot one
   accumulation at each cutoff boundary, and display the first 10 ranked
   candidates of every grid configuration;
2. completed: evaluate displayed candidates on their fixed evaluation
   partitions: micro and macro adherence, coverage, cutoff abstention,
   adjacent-cutoff Jaccard, and Kendall tau-b diagnostics;
3. completed: compare every configuration with the frequent-consequent and
   unweighted baselines, replay the same fold over the hash-shuffled event
   order, and run the no-history control;
4. completed: decide each frozen engineering dimension as `pass`, `fail`, or
   `inconclusive` with the frozen reasons, and combine them conjunctively per
   configuration;
5. completed: encode the calibration subset of `tacita.report/v1` and
   `tacita.grid/v1` canonically, with the report row and byte budgets;
6. completed: implement `development-selector-v1` and the `tacita.dev-lock/v1`
   writer over two supplied development reports, including the lane failure when
   no configuration is selectable;
7. completed: replace the disposable `backtest` shell with a calibration command
   over one repository, enforcing the elapsed-time budget and writing the
   canonical report, and a selection command over the two development reports;
8. completed: run calibration on the frozen development and control corpus twice
   in the reference environment, apply the selector to the resulting development
   reports to write the lock or record the lane failure, record the operational
   sidecars, and record the development outcome in
   [`docs/experiment.md`](docs/experiment.md).

Holdout tooling, the review manifest, and the blinded review are built only if
step 8 produces a lock. If no configuration is selectable, the frozen protocol
fails the inferred lane without running Tacita on the configuration holdout,
and Milestone 3 exits with that no-go result.

## 🚦 Milestone 4 delivery sequence

Milestone 4 is built as dependency-safe pull requests with one motivation each.
Each one updates the document that owns its behavior and is tested on synthetic
inputs and real temporary repositories. No step reads Proficiency, displays its
profile candidates, or runs Tacita on it before the timed study:

1. read the tree and bounded blobs at a resolved commit in `internal/gitlog`,
   under the frozen profile input budgets and the existing vendor and gitlink
   exclusions;
2. evaluate the `go-core` and `spf13-idiomatic` tiers in a new
   `internal/profile` package: the bounded `go mod edit -json` helper, module
   roots, package directories, the eight frozen rules, applicability with
   reasons, and the frozen candidate order;
3. define the profile record that `tacita.report/v1` reserves, with the
   `profile` candidate origin, profile budgets, profile-wide gates, and the
   profile review result;
4. render a decoded report as text, in canonical order, with control and
   terminal bytes escaped;
5. add a profile command over one repository and its enabled tiers;
6. run the timed profile study from the harness: one monotonic clock started
   before candidate generation, applicable rules presented in the frozen hash
   order, and the review result and evidence index written at the end;
7. record the study procedure and the exact Proficiency command in
   [`docs/experiment.md`](docs/experiment.md), then run the study once and
   record its outcome there.

Steps 3 and 7 define protocol elements the frozen contract left open. Each is
recorded as a dated amendment before any Proficiency profile output exists.

All seven steps are complete. Step 7 recorded a passing, agent-reviewed profile
lane whose stated limits are that every rule already complied and no candidate
with an exception was reviewed. The maintainer decided on 2026-12-02 that this
is not enough to start the profile-only product.

The supplementary check recorded with the result ran the profile command on the
three public corpus repositories and confirmed the reports against the trees.
The work it left, and where each item stands:

| Item | State |
| --- | --- |
| Show how many inputs a rule checked | Done: the profile record's `checked` field |
| State how the `go-core` rules settle their edge cases | Done in [`docs/profiles.md`](docs/profiles.md#go-core) |
| `testdata` directories and their modules | Decided 2026-12-02: they do not count; done |
| What `module-topology` proposes at the first evaluation | Decided: the commit's own set is the proposed baseline, so it complies by definition; documented, no code change |
| The `go.mod` file budget, which Kubernetes exceeded | Decided 2026-12-02: raised to 64; Kubernetes profiles completely |
| Report the true count when an input budget is exceeded | Done: the tree is listed to its end and the failure reports what the commit holds |
| Make a long exception list reviewable | Done: text renders exact counts and at most 20 facts, exceptions first; Kubernetes renders in about 300 lines |
| `no-generic-packages` matches `utils` and not `util` | Decided: the list is the pinned source's own and is not extended; documented |
| Repeat the review with a human reviewer on a repository that has exceptions | Open: needs the maintainer |

The three dated amendments of 2026-12-02 in the
[freeze record](docs/experiment.md#freeze-record) cover the `checked` field,
the `testdata` exclusion, and the budget. The one open item needs the
maintainer and no code. Product commands, the policy manifest, and release packaging stay
unplanned until the maintainer accepts the profile evidence as sufficient.

## 🔍 Design review records

### Milestone 3 design review record

A pre-implementation review against the frozen commits recorded these
outcomes. Event counts come from `git rev-list` (Git 2.54.0) on full bare
clones; retained sizes come from a throwaway first-parent replay of the same
commits, not from Tacita, and are re-measured by Tacita in steps 1 and 8:

| Question | Outcome |
| --- | --- |
| Where do cutoff boundaries fall? | Over all first-parent events, root included: `golang/tools` has 10,693 events and Kubernetes 58,699, so `b(60)` is 6,415 and 35,219. `go-starter` has 428 and Proficiency 46, below the inference floor. |
| Can the fold retain transactions for the shuffled replay? | Yes, as component sets only, with component bytes detached from the path strings they were sliced from. Kubernetes retains 201,336 component entries totalling 5.9 MB of component bytes; paths are not retained. |
| Does the fold stop at `b(90)`? | No. It folds every eligible transaction, so pair-budget observations are those of the full history in both orderings, and the final aggregate is the partition `100` proposal when a backtest needs one. |
| Which object ID keys the hash-shuffled order? | The frozen repository commit, the resolved tip in the corpus table, which is also what the development lock lists as each repository object ID. It is joined with each event's object ID as the protocol specifies. |
| How do excluded events take part in the shuffled order? | Every event is ordered, root and excluded events included, so `b(p)` keeps its meaning; eligible transactions keep the position their event received. |
| Is the unweighted baseline a second pipeline run? | No. It is the `unit` configuration with the same thresholds, already derived from the same fold. |

These outcomes fix composition and resource use. They change no frozen metric,
threshold, configuration, corpus ID, report field, resource budget, or Git or
component semantics. Each one is recorded in the document that owns it by the
pull request that implements it.

### Milestone 1 design review record

A pre-implementation review, repeated with a second independent model, changed
the design. It ran against Git 2.55.0 and recorded these outcomes:

| Question | Outcome |
| --- | --- |
| Does `git -C <path>` confine Git to that path? | No. A non-repository path resolved an ancestor repository's commit, so discovery is removed rather than detected. |
| Are `GIT_CEILING_DIRECTORIES` or `GIT_DISCOVERY_ACROSS_FILESYSTEM` enough? | No. The first cannot express a path containing `:`; the second only stops mount crossings. |
| Can the repository be identified by comparing `--git-dir` to the supplied path? | No. Bare repositories, linked worktrees, submodules, and symlinked paths each report a different directory. Explicit targeting avoids the comparison. |
| Does revision resolution mutate a partial clone? | No. `rev-parse` left the object store unchanged; `diff-tree` fetched and wrote new packs. Preflight must precede traversal, not resolution. |
| Is `rev-list --parents` output bounded per line? | No. An octopus merge printed all five parents on one line under `--first-parent`, so the stream must be parsed incrementally. |
| Is streaming `diff-tree` with an in-memory stdin deadlock-free? | Only on the success path. Early termination must cancel, drain to EOF, then wait. |
| Can preflight prove complete local objects? | No. The frozen flow omits `--root` and never traverses secondary parents, so missing objects are classified during traversal instead. |

These are implementation and safety corrections. They change no corpus ID,
threshold, report field, resource budget, or component or history semantics, so
the Milestone 0 freeze is unaffected.

### Milestone 2 design review record

Two independent pre-implementation reviews found that the original direct path
from aggregation to a development lock omitted required temporal and reporting
work. They recorded these outcomes:

| Question | Outcome |
| --- | --- |
| Can final-history aggregates select the development lock? | No. The frozen selector requires cutoff adherence, frequent-consequent comparison, coverage, adjacent-cutoff Jaccard, controls, and canonical development reports. |
| Does an eligible transaction's stream position equal its integration event index? | No. Cutoffs are defined over every first-parent event before exclusions, so Milestone 3 must map transaction object IDs to the complete event sequence. |
| Should `internal/gitlog.Transaction` gain an event index? | No. Milestone 1 is complete, and the full event sequence already lets `internal/backtest` own that composition without reopening the ingestion boundary. |
| Must Milestone 2 retain and shuffle transactions? | No. Replay over the hash-shuffled order is a Milestone 3 control; the Milestone 2 fold remains a pure function of one supplied sequence. |
| Are component exposure and prevalence separate accumulated values? | No. For each weight mode, one component occurrence sum is used as antecedent exposure and consequent prevalence numerator. |
| Does the raw-support floor reduce pair budget accounting? | No. Observation and distinct-pair budgets apply while folding; raw support of at least three is a later candidate-eligibility filter. |

These findings split independently testable responsibilities and correct the
milestone boundary. They change no frozen metric, threshold, configuration,
corpus ID, report field, resource budget, or Git or component semantics.

## 🚦 Milestones

### 0. Freeze the experiment — complete 2026-08-16

Deliver:

- resolved blocking decisions;
- a threat model and explicit exclusions;
- an experiment another implementer can reproduce without hidden choices.

Exit met: all inputs and acceptance criteria are fixed before holdout results
are observed.

### 1. Safe Git ingestion — complete 2026-08-25

Deliver:

- cancellation-aware Git runner;
- safe revision resolution;
- NUL-delimited history parser;
- normalized transactions and exclusion diagnostics;
- integration and fuzz coverage for adversarial repositories.

Exit: deterministic bounded output, complete child-process cleanup, and explicit
incomplete-history behavior.

Revision resolution, preflight against known incompleteness mechanisms, and
streamed history traversal are complete. Missing objects exposed by
first-parent commit traversal are classified from machine-readable Git output;
unclassifiable traversal failures remain conservative Git failures. Component
projection from normalized event paths into bounded, deduplicated component
transactions is also implemented, and that stream owns the frozen global path
and component identity budgets. Milestone 1 implementation is complete.

### 2. Descriptive miner — complete 2026-08-31

Starting from normalized component transactions, deliver directional pair
aggregation, raw and weighted measures, stable ranking, all 81 frozen
configurations, tests, and benchmarks.

Aggregation follows the single-pass
[aggregation strategy](docs/architecture.md#aggregation-strategy): one ordered
fold with component-keyed and pair-keyed state, three weighted sums, and the
grid derived by post-aggregation filtering. There is no in-process fan-out.

Exit met: the accumulation fold and candidate derivation described above both
produce exact repeated full-history aggregates and ranked candidates for every
supplied configuration, within bounded behavior, and neither reads the
development or holdout corpus. Milestone 2 implementation is complete.

### 3. Temporal calibration and backtest — complete 2026-10-12

Deliver the frozen rolling cutoffs, trivial baselines, negative and stress
controls, canonical analytical reports, development calibration and
configuration lock, blinded human review, and the configuration holdout
evidence bundle.

The four cutoffs are snapshots of the same fold, not four runs. The
hash-shuffled control reuses that fold over its own event ordering.

The development lock must exist before any holdout report is generated. Exit
met on 2026-10-12 with a no-go: no configuration is selectable on the
development corpus, so no lock exists and the holdout path was not built. The
[recorded result](docs/experiment.md#-development-calibration-result) holds the
evidence.

### 4. Cold-start profile evaluation

Deliver independently opt-in `go-core` and `spf13-idiomatic` candidate
evaluation with rule-level provenance and a time-boxed ratification study.

Exit: at least three useful profile-origin expectations can be ratified within
the frozen adoption budget without presenting them as repository-inferred.

### 5. Human product decision — recorded 2026-11-30

The options were:

1. plan proposal, ratification, and diff checking because both required lanes
   passed;
2. preregister and rerun a revised failed lane;
3. run the Milestone 4 profile lane first, to inform whether to revise, split,
   or stop; profile evidence cannot make a failed inferred lane pass;
4. stop or split the product because the evidence does not support one coherent
   workflow.

Decision: option 3 now, with option 4 as the intended outcome. Milestone 4 runs
first. If its profile lane passes, the product splits: a profile-only workflow
of proposal, ratification, and diff checking is planned for profile-origin
expectations, and history mining remains an experiment that ships no policy. The
failed inferred lane stays failed; revising it still requires a newly
preregistered run. If the profile lane fails or is inconclusive, this decision
is reopened.

Enforcement never starts automatically.

## 🧭 Deferred roadmap

After a positive Milestone 5 decision, consider in order:

1. manifest and ratification model;
2. explicit-diff checking and baseline semantics;
3. optional provider-specific CI presentation;
4. additional opt-in profiles;
5. separately specified import-graph rules;
6. TUI over the versioned report model;
7. optional MCP integration isolated from the offline core;
8. generated documentation from ratified policy;
9. release automation and, only if justified, a Git-capable OCI image.

Kubernetes policy, opaque model scoring, network/LLM dependencies in analysis,
and authorship detection are outside the product boundary.

## 🔀 Change discipline

- Update this file when milestone status, blockers, or implementation order
  changes.
- Update `docs/experiment.md` when evidence or acceptance semantics change.
- Update `docs/architecture.md` when an implementation invariant changes.
- Do not copy the same decision into multiple files.
- Repository publication and any remote operation require explicit approval.
