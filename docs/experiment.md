# Experiment Protocol

This document defines the evidence required before Tacita becomes an
enforcement product. The first experiment's corpus, calibration, gates,
controls, and stop rules are frozen below.

## Freeze record

The initial protocol was frozen on 2026-08-16 before Tacita produced candidate,
metric, rank, or label output for Kapparmor.

Additional adversarial reviews on the same date inspected public Kapparmor
documentation and history. The amendments below correct executable semantics,
artifact contracts, and non-passing outcome classification; they do not change
the corpus, configuration grid, numeric thresholds, selector keys, or product
label gates. Kapparmor is therefore a **configuration holdout** whose outputs
cannot influence selection, not a repository uninspected by humans. Reports
carry `human_inspected_holdout`, `self_attested_freeze`, and
`evidence_metadata_confidential`; adoption reports additionally carry
`single_reviewer`, `single_configuration_holdout`, `small_review_sample`, and
`timing_label_coupling`.

On 2026-08-23 the frozen reference environment and `go-core` toolchain were
amended from Go 1.26.5 to Go 1.27.0. This amendment changes no corpus ID,
configuration grid, numeric threshold, selector key, or product-label
gate. It is safe because no calibration or holdout output has been
produced yet; Milestone 1 is still in progress.

On 2026-11-30 the [`report-v1` contract](report-v1.md) was amended to define
the protocol elements the frozen contract reserved for the profile lane and
left open:

- the profile record of `tacita.report/v1`, its evidence facts, and the shape
  of a `profile` report;
- the profile candidate ID vector and the `profile_report` and
  `profile_review_result` evidence artifact kinds;
- budget records for the frozen profile input budgets and helper bounds, with
  one `budget_profile_*` failure code each;
- the profile-wide gate `applicable_profile_candidates`, whose threshold of 3
  is the count [`profiles.md`](profiles.md) already requires;
- the `tacita.profile-review-result/v1` artifact, its outcome reasons
  `adoption_time_limit`, `too_few_accepted`, `too_few_applicable_candidates`,
  and `external_interruption`, and the profile-lane outcomes the evidence index
  records from it.

This amendment changes no corpus ID, configuration grid, numeric threshold,
selector key, product-label gate, or existing report field, and recorded
calibration reports encode to the same bytes. It was made before Tacita
produced any profile output for the Proficiency study repository.

On 2026-12-01 the `max-package-depth` rule of the
[`spf13-idiomatic` profile](profiles.md#spf13-idiomatic) was amended. It
allowed one segment below the nearest module root; it now allows two and does
not count a first segment named `internal`, `cmd`, or `pkg`. The change follows
informal runs on three repositories outside the corpus, where the standard
`internal/<package>/<subpackage>` layout alone violated the rule. Those runs
are not evidence, and this is a change to a profile rule made after seeing
output, which is a reported limitation of the profile lane. It changes no
corpus ID, configuration grid, numeric threshold of a gate, selector key, or
report field, and it was made before Tacita produced any profile output for the
Proficiency study repository.

On 2026-12-02, after the Proficiency profile study ran, the profile record of
the [`report-v1` contract](report-v1.md#profile-records) gained the `checked`
field. In the study two of the three accepted candidates showed no evidence
row, and neither the reviewer nor the agent that checked the run could tell
whether those rules had examined anything. The field changes no rule, corpus
ID, numeric threshold, or gate, and it does not change the study's recorded
outcome. It does change the bytes of every profile report: the study's profile
report was written before the field existed, so a later Tacita build does not
decode it, and its digest stays tied to the recorded binary.

On 2026-12-02, after the Proficiency profile study ran, profile evaluation
stopped reading paths below a `testdata` directory, as
[`profiles.md`](profiles.md#common-behavior) now states. On `golang/tools`, 292
of 406 `max-package-depth` exceptions and the only `go-version-floor`
exception were test fixtures, which the Go command itself ignores. This is a
change to profile input made after seeing output on corpus repositories, which
is a reported limitation of the profile lane. It changes no rule text, numeric
threshold, budget, or report field, and it does not apply to inferred mining.
Evaluated again with the change alone, the Proficiency commit of the study
yields the same applicability, compliance, and evidence for every rule.

On 2026-12-02, after the Proficiency profile study ran, the profile budget
`profile_go_mod_files` was raised from 32 to 64 `go.mod` files. The Kubernetes
corpus repository holds 39 at its frozen commit, 35 of them its published
staging modules, so the frozen budget made an ordinary multi-module repository
impossible to profile. Each `go.mod` costs one helper run bounded at 10
seconds, so 64 files bound the helpers at 640 seconds, inside the 1,200-second
elapsed budget; the next power of two would not fit. With the new budget the
Kubernetes commit profiles completely in about 5 seconds with a sampled peak
of 53 MiB resident. This is a change to a frozen budget made after seeing
output on a corpus repository, which is a reported limitation of the profile
lane. It changes no rule, gate threshold, or inferred-lane budget. It changes
the budget record of every profile report, so the study's profile report,
which records the limit 32, is not decoded by a later Tacita build.

On 2026-12-02 the reviewer of the Proficiency profile adoption study was
amended. The protocol named the repository's maintainer, `tuxerrante`, for both
adoption studies. The profile study is instead reviewed once by an automated
agent, a Claude Sonnet language model started in a new context, and its review
result records reviewer kind `automated_agent`.

The reason is reviewer bias. Between the freeze and this study the maintainer
directed the implementation of the profile rules, read their output on three
repositories outside the corpus, and changed one rule after seeing that output,
as the amendment of 2026-12-01 records. A reviewer who shaped the rules and has
already seen how they read on real code cannot give the unprimed first
judgement the timed run is meant to capture, and cannot show that the judgement
was unprimed. An agent's context can be controlled and inspected: it holds the
[study procedure](#profile-study-procedure) and nothing else about Tacita, its
development, or Proficiency, so first exposure holds by construction instead of
by self-attestation.

This changes what the gate measures, which is a reported limitation of the
profile lane. The frozen gate measured the adoption cost of a human maintainer
with decision history in the repository. An agent has no such history and does
not read at a human's pace, so a pass shows that the proposals can be judged
and ratified from their rendered evidence within the limit; it is not evidence
that the maintainer would ratify the same rules in 10 minutes. The lane's
outcome is reported as agent-reviewed wherever it is cited. The maintainer's
judgement enters afterwards, outside the gate, when reviewing the changes the
accepted ratifications lead to.

This amendment changes no corpus ID, numeric threshold, time limit, required
acceptance count, presentation order, restart rule, or report field. The
inferred-lane reviewer is unchanged. It was made before Tacita produced any
profile output for the Proficiency study repository.

## Hypotheses

### Repository-inferred candidates

For repositories with sufficient coherent history, Tacita can surface a small
set of stable, sparse, deterministic, and explainable candidate expectations
that:

1. remain regularities on unseen history rather than frequency artifacts; and
2. maintainers recognize as repository decisions whose deviations merit
   review.

The second condition is the product hypothesis. Predictive co-change behavior
tests only the first.

### Profile candidates

For repositories without useful history, independently selected profiles can
propose at least three applicable expectations that a maintainer chooses to
ratify within the same adoption budget.

Profile evidence is curated guidance, not repository inference. Profile success
cannot compensate for a failed history-mining hypothesis.

## Candidate origins

Every candidate retains one origin through proposal, review, and reporting:

- `inferred`: a directional relationship between repository components,
  supported by historical commits and file changes;
- `profile`: a deterministic rule from an explicitly selected, versioned
  profile.

The initial profile catalog is:

| Tier | Rule IDs |
| --- | --- |
| `go-core` | `module-topology`, `go-version-floor`, `no-local-replace`, `semantic-import-version` |
| `spf13-idiomatic` | `max-package-depth`, `domain-over-layers`, `no-generic-packages`, `no-heavy-test-frameworks` |

`go-core` is grounded in official
[Go module documentation](https://go.dev/doc/modules/).
`spf13-idiomatic` is selected from the pinned
[`spf13/go-skills`](https://github.com/spf13/go-skills/tree/e67851cfcca008592c7c4965b8220c7cb37e2f1c)
revision.

The tiers are enabled independently. Applicable profile rules are proposed even
when the repository currently complies, because ratification establishes a
future contract. [`profiles.md`](profiles.md) freezes parser, applicability,
identifier, and provenance semantics.

## Historical transaction model

Each eligible
[first-parent integration event](architecture.md#integration-history) becomes
a transaction. Single-parent commits, including squash results, contribute
their parent diff and merge commits contribute their net first-parent diff.
The root event is recorded but excluded from mining:

1. retain normalized path changes as evidence;
2. apply explicit path and integration-event exclusions;
3. map each path to a stable repository-relative component;
4. deduplicate components within the integration event;
5. emit directional component pairs only when at least two components remain.

Files are evidence, not rule identifiers. The frozen
[component projection](architecture.md#component-projection) uses parent
directories, excludes vendor paths and gitlinks, never follows symlinks, and
does not treat nested modules as implicit boundaries.

## Descriptive model

For transaction `t`:

```text
P(t) = deduplicated eligible path evidence
C(t) = deduplicated projected components
s(t) = selected size-weight mode
w(t) = s(t)
```

The first experiment uses no temporal decay: every training transaction has
temporal weight `1`, regardless of age. Recency weighting would introduce an
unvalidated time basis and half-life, so it requires a separately
preregistered experiment if development evidence later justifies it.

For directional candidate `A -> B`:

```text
raw_support     = count(t where A and B are in C(t))
raw_opportunity = count(t where A is in C(t))

weighted_support    = sum(w(t) where A and B are in C(t))
weighted_exposure   = sum(w(t) where A is in C(t))
weighted_confidence = weighted_support / weighted_exposure

weighted_prevalence(B) =
  sum(w(t) where B is in C(t)) / sum(w(t) over eligible transactions)

weighted_lift = weighted_confidence / weighted_prevalence(B)
```

Candidates require a minimum raw opportunity count. Every report keeps raw
counts beside weighted values and defines zero denominators, float formatting,
and byte-level tie-breakers.

The experiment compares:

1. unit weight after the hard integration-event-size filter;
2. inverse component size: `1 / max(1, |C(t)| - 1)`;
3. pair-normalized weight:
   `1 / max(1, |C(t)| * (|C(t)| - 1))`.

These are descriptive weighted sums. Wilson intervals, Fisher tests,
Benjamini-Hochberg corrections, statistical significance, and FDR claims are
invalid over the fractional observations and are excluded.

## Candidate configuration grid

Inference abstains until a training partition contains at least 100 eligible
transactions. Each directional pair must have at least 3 raw supporting
transactions. The frozen grid is the Cartesian product:

| Parameter | Values |
| --- | --- |
| Size weight | `unit`, `inverse-component`, `pair-normalized` |
| Minimum raw opportunities | `5`, `10`, `20` |
| Minimum weighted confidence | `0.70`, `0.80`, `0.90` |
| Minimum weighted lift | `1.25`, `1.50`, `2.00` |

The grid contains exactly 81 configurations. A pair is eligible only when it
meets every threshold in its configuration. All metrics must be finite; a zero
or invalid denominator makes the pair ineligible.

Eligible candidates are ranked by:

1. weighted confidence, descending;
2. weighted lift, descending;
3. raw support, descending;
4. raw opportunity, descending;
5. antecedent component bytes, ascending;
6. consequent component bytes, ascending.

Each cutoff and final proposal displays the first 10 candidates, or every
eligible candidate when fewer than 10 exist. Candidate identity is the ordered
tuple `(origin, antecedent, consequent)`.

## Temporal evaluation

Use expanding-history rolling evaluation over the immutable first-parent
integration history ending at the frozen repository revision. Let `E1 ... EN`
be all integration events from root to tip before path, size, or other
eligibility exclusions. For `p` in `60, 70, 80, 90`, define:

```text
b(p) = floor(p * N / 100)
C(p) = object ID of event E[b(p)]
```

Each cutoff uses the following fixed partition:

| Cutoff | Training events | Evaluation events |
| --- | --- | --- |
| `C(60)` | `E1 ... E[b(60)]` | `E[b(60)+1] ... E[b(70)]` |
| `C(70)` | `E1 ... E[b(70)]` | `E[b(70)+1] ... E[b(80)]` |
| `C(80)` | `E1 ... E[b(80)]` | `E[b(80)+1] ... E[b(90)]` |
| `C(90)` | `E1 ... E[b(90)]` | `E[b(90)+1] ... EN` |

Only eligible transactions within each fixed partition contribute to mining
or evaluation. Defining boundaries before exclusions prevents a filter or
weighting variant from changing the periods being compared. Evaluation windows
do not overlap.

At each cutoff:

1. train on eligible transactions in its training partition;
2. freeze candidates and ranks;
3. evaluate them on eligible transactions in its evaluation partition.

Training membership is cumulative:

```text
train(C(60)) is a subset of train(C(70))
train(C(70)) is a subset of train(C(80))
train(C(80)) is a subset of train(C(90))
```

No earlier transaction leaves training as the cutoff advances. An eligible
revert is a new integration event; it does not remove the event it reverts.
All retained transactions keep the same temporal weight as the cutoff
advances; the machine clock never affects mining.

A holdout opportunity for `A -> B` is an eligible evaluation transaction
containing `A`; it adheres when the same transaction contains `B`.

Adjacent-cutoff stability compares candidate sets, not transaction sets. For
displayed top-`k` candidate identity sets at consecutive cutoffs:

```text
Jaccard = |K(C(p)) intersect K(C(p+10))|
          / |K(C(p)) union K(C(p+10))|

p in {60, 70, 80}
```

Jaccard measures membership churn; rank correlation separately measures order
changes among candidates present at both cutoffs.

Report:

- micro- and macro-averaged adherence and deviation;
- coverage and abstention;
- candidate count and display count;
- lift over each baseline;
- adjacent-cutoff top-k Jaccard stability;
- rank correlation for surviving rules;
- exclusion counts and bounded-work diagnostics;
- human labels separately from computed metrics.

Do not collapse regularity, relevance, coverage, stability, and cost into one
score.

## Evaluation metrics

For displayed candidate `r = A -> B` in evaluation partition `W`:

```text
opportunities(r, W) = count(t in W where A is in C(t))
adherences(r, W)    = count(t in W where A and B are in C(t))
adherence(r, W)     = adherences(r, W) / opportunities(r, W)
```

Candidate-cutoff adherence is `null` when its opportunity count is zero.

For one repository:

- **micro adherence** pools adherence and opportunity counts over all displayed
  candidate-cutoff pairs with opportunities;
- **macro adherence** is the arithmetic mean of their individual adherence
  values, giving each candidate-cutoff pair equal weight;
- **coverage** is the fraction of eligible evaluation transactions containing
  the antecedent of at least one displayed candidate;
- **cutoff abstention** is the fraction of the four cutoffs that display no
  candidate;
- **minimum stability** is the minimum of the three adjacent-cutoff Jaccard
  values;
- **rank correlation** is Kendall's tau-b over candidates present in both
  adjacent rankings and is diagnostic rather than a gate.

Micro, macro, and coverage pool the four non-overlapping evaluation
partitions. A repository metric is `null` when its denominator is zero.

## Baselines and controls

Every inferred experiment uses the same partitions, display limit, and metric
aggregation for:

1. **Frequent consequent:** for each displayed candidate slot with antecedent
   `A`, replace its consequent with the component having the greatest raw
   training-transaction prevalence other than `A`; break prevalence ties by
   component bytes. This preserves the model's antecedent opportunities while
   ignoring association with `A`.
2. **Unweighted co-change:** for each evaluated configuration, rerun the
   complete candidate pipeline with that configuration's thresholds but force
   `unit` size weight. For a `unit` configuration the baseline is identical,
   the comparison is omitted, and the metric reason is `identical_baseline`.
3. **Hash-shuffled control:** sort integration events by ascending SHA-256 of
   `tacita-shuffle-v1`, the frozen repository object ID, and the event object
   ID, encoded as UTF-8 fields joined by single NUL bytes with no trailing NUL;
   then apply the same percentile partitions. This destroys chronology without
   a runtime-dependent PRNG.
4. **No-history control:** use an empty training partition and require zero
   inferred candidates.

The Proficiency repository, with profiles disabled, is the young-repository
negative control and must abstain because it has fewer than 100 integration
events. `go-starter` is a template-origin control: its root event must be
excluded, but later history may produce candidates and is reported
diagnostically. Enabled profiles remain a separate lane.

## Development calibration

Milestone 0 freezes a finite candidate-model configuration grid and one
deterministic selection rule, not a parameter winner chosen without evidence.
It also freezes all development acceptance metrics and tie-breakers used by the
selector.

After implementation, calibration:

1. produces one calibration report per development repository, evaluating all
   81 frozen configurations with the same temporal partitions, baselines,
   controls, and budgets;
2. verifies the no-history and Proficiency negative controls and records the
   `go-starter` template-origin control;
3. selects one configuration using only the frozen rule;
4. writes the selected parameters, development metrics, canonical
   configuration bytes, and SHA-256 digest to a configuration lock;
5. prevents holdout report generation until that lock exists.

A configuration remains selectable only if every frozen development
engineering dimension and required negative control passes on both development
repositories. Configuration-holdout candidate-count and predictive
requirements are not calibration inputs. Among selectable configurations,
compare these keys in order:

1. greatest worst-case adherence gain over frequent consequent, taking the
   minimum across micro and macro metrics and both development repositories;
2. greatest worst-case coverage across the two development repositories;
3. greatest minimum adjacent-cutoff Jaccard across both repositories;
4. simplest size weight in the order `unit`, `inverse-component`,
   `pair-normalized`;
5. lowest numeric minimum-opportunity, confidence, and lift tuple;
6. ascending canonical configuration ID.

The canonical configuration ID is:

```text
weight=<name>;opportunities=<integer>;confidence=<two decimals>;lift=<two decimals>
```

The configuration lock schema is `tacita.dev-lock/v1` and contains the corpus
object IDs, grid digest, selector version `development-selector-v1`, selected
configuration ID and parameters, development report digests, selector metric
values, and canonical lock digest. It contains no timestamps or machine-local
paths.

Calibration must not read or report Kapparmor candidates, ranks, metrics, or
labels. After the configuration lock is written, filters, weights, thresholds,
ranking, budgets, and report semantics cannot change before configuration
holdout evaluation.

If no grid configuration passes the frozen development requirements, the lane
fails without running Tacita on the configuration holdout. Changing the grid or
selector requires a new preregistered experiment; the original run cannot call
later evidence its configuration holdout.

## 📊 Development calibration result

The development lane was run as frozen on 2026-10-12. Fixes to the harness and
to evidence validation required reruns; every rerun produced the same reports
apart from the `tacita` binary digest, and the figures below are from the
recorded run of 2026-10-13. The inferred lane **fails**: no configuration is selectable, so no configuration lock exists and
Tacita was not run on the configuration holdout. No Kapparmor candidate, rank,
metric, or label was produced, and the holdout remains unseen.

The run used `make reference-run` from source commit
`157be9d108177869a00542a2a6bb793c3c4d4066` in the reference image (Go 1.27.0,
Git 2.55.0). It ran in a linux/amd64 container with 4 CPUs, 8 GiB, and no
network, emulated on Apple silicon rather than on a native runner. The static
`tacita` binary's SHA-256 was
`2c12a7ecbd53dc866ab6d7439172180ae83f865c3ae399e690f29e8f6c458634`. Both runs of
every corpus repository produced byte-identical reports:

| Repository | Report SHA-256 | First-parent events | Reachable commits |
| --- | --- | ---: | ---: |
| `golang/tools` | `66a782200d144ff88ae34718e5fe171f191cd7dc79a49948abc5462108486016` | 10,693 | 10,693 |
| `kubernetes/kubernetes` | `b052779e296a6cee8a9e2ce0aad38babb1043313929ad1ead8ae7d0e4cc455c5` | 58,699 | 140,375 |
| `allaboutapps/go-starter` | `a40325acfca515922dedf73255a0cf9d6822793e530d7edaad1ec7c64192eb05` | 428 | 1,062 |
| `tuxerrante/proficiency` | `ae940359aa50af4d9aa40c3e585bf97867960f302bf67033e4b690611e85ace7` | 46 | 51 |

The evidence index digest is
`aa25a155840edc05ef859ab17e1aaaa8a408072177a23e458f5f2187ca1b7ea1`.

Development gates passed, out of 81 configurations on each repository:

| Gate | `golang/tools` | Kubernetes |
| --- | ---: | ---: |
| `cutoff_display` | 81 | 81 |
| `coverage` | 0 | 0 |
| `evaluation_windows_covered` | 72 | 27 |
| `frequent_consequent_gain` | 81 | 27 |
| `shuffled_control_gain` | 0 | 0 |
| `adjacent_jaccard` | 57 | 27 |
| `unweighted_gain`, of 54 non-`unit` | 42 | 0 |
| Every gate | 0 | 0 |

Two requirements never pass on any configuration of either repository:

- `coverage` fails all 162 configuration cells: the greatest pooled coverage is
  0.045359 on `golang/tools` and 0.004445 on Kubernetes, against 0.05. Ten
  displayed rules ranked by confidence first cannot cover 5% of evaluation
  transactions in a repository with 9,505 components;
- `shuffled_control_gain` fails 108 cells and is `inconclusive` in the other
  54. Wherever the comparison is defined, the hash-shuffled order matches or
  beats the chronological order. A random split trains and evaluates on one
  distribution, so it removes drift, while chronological evaluation with
  expanding windows and no decay meets dead directories in later windows.

The 54 `inconclusive` cells are Kubernetes configurations that display only
rules whose antecedents never recur in any evaluation window, so their
comparison gates report `no_opportunities`; each of them fails `coverage`.

The no-history control, the `go-starter` template-origin control (root event
excluded), and the Proficiency young-repository control (zero inferred
candidates) pass. Every run stayed within its operational budgets:
Kubernetes took 32 and 31 seconds and peaked at 979 MB, the resident set of
its largest Git subprocess; Tacita's own process, measured alone, peaked at
about 0.51 GB. `golang/tools` peaked at 95 MB in
about 2 seconds. Kubernetes used 1,254,836 of the 2,000,000
distinct-pair budget.

Under the rules above, the original run cannot change its grid, selector, or
thresholds, and cannot call later evidence its configuration holdout. The
next step is the Milestone 5 decision: preregister and rerun a revised
inferred lane, run the Milestone 4 profile lane first to inform that choice,
or stop or split the product.

## 📊 Profile adoption study result

The profile study ran once on 2026-12-02 under the
[study procedure](#profile-study-procedure). The profile lane **passes,
agent-reviewed**: the reviewer was the automated agent the freeze record names,
not the maintainer, so this is not evidence of a human maintainer's adoption
cost. The inferred lane still fails, so the experiment's overall outcome is
`fail`.

The run used `make reference-run` from a clean checkout of source commit
`908787d92877d8e5745a7807e481338577cee9d2` in the reference image, with
reviewer `claude-sonnet-isolated-agent`. The static `tacita` binary's SHA-256
was `eacd68d30d3f32e575420862729a3e8476ccbed9d18b91c80305edce82e258df`.

| Artifact | SHA-256 |
| --- | --- |
| Profile report | `8cab3875dcc92722fd237d59f8006e2c4627864e00eb5bf95172ac71e22eb1de` |
| Review result | `05f2750647f86be221cf7c3f6a38897c0419d0e75109b0de64f936197c5a878e` |
| Evidence index digest | `36c66a8373ac0d073d5cb4c1aaf444383da38dcf563999cc0dc90565b4e8a2d5` |

The black-box check before the run produced a profile report with the same
digest; nobody read it.

The report is complete. All eight rules of both tiers are applicable and the
tree at the frozen commit complies with every one, with no exception. The
reviewer was shown three candidates and accepted each at `warn`; the review
stopped at the third acceptance, 8.98 seconds after the clock started, of which
0.47 seconds were candidate generation. Five candidates were never shown.

| Order | Rule | Decision | Decided at |
| ---: | --- | --- | ---: |
| 1 | `domain-over-layers` | `accept_at_warn` | 3.31 s |
| 2 | `semantic-import-version` | `accept_at_warn` | 5.97 s |
| 3 | `no-local-replace` | `accept_at_warn` | 8.98 s |

No invalidating condition of the procedure was observed: the reviewer's context
held the procedure only, it alone supplied the four answers, and the harness
was started once.

The second agent's check derived applicability and compliance of all eight
rules from the tree and the rule text and found no disagreement with the
report. It reported these limits on what the pass shows:

- The reviewer decided from the rendered candidates alone and opened neither
  the rule text nor the repository. Two of the three accepted records carry no
  evidence row, because those rules list only matches and there were none, so
  a reviewer cannot tell "checked and found nothing" from "checked nothing".
- `semantic-import-version` and `no-local-replace` could not have failed at
  this commit: no module path has a version suffix and no `go.mod` has a
  `replace` directive.
- `module-topology` complies at any single commit, because nothing names the
  ratified set it would be compared with.
- No rule has an exception, so the study leads to no change in Proficiency.

The pass therefore shows that the profile proposals are generated, rendered,
and ratifiable well inside the limit on a small compliant repository. It does
not show that the rules discriminate, and it does not test a candidate with
exceptions. On 2026-12-02 the maintainer decided that this pass is not enough
to start the profile-only product.

### Supplementary check on repositories with exceptions

This check is not part of the frozen gate and changes no lane outcome. It asks
what the study could not: whether the rules report exceptions correctly, and
whether a reviewer can decide on a candidate that has them. It ran on
2026-12-02 with the study's binary on the three public corpus repositories at
their [frozen commits](#frozen-evaluation-corpus), both tiers enabled.

| Repository | Report SHA-256 | Outcome |
| --- | --- | --- |
| `golang/tools` | `b36bfc5dc9cb8dc3f778a6ff2f5f7c45bf3fff0167aecedb2a8069bab574562d` | complete; 3 of 8 rules have exceptions |
| `allaboutapps/go-starter` | `a69a38fa6442ace43ac99d527d710a9793c1605923f4527b89a27008f6b68bda` | complete; 3 of 8 rules have exceptions |
| `kubernetes/kubernetes` | `814f1895cd268c629248d29d8a344896a01a3bc7e48962bedba35fab38294fce` | failed, `budget_profile_go_mod_files` |

Two agents, each in a new context and one per complete report, derived all
eight rules from a plain listing of the tree and the `go.mod` blobs before
opening the report. Both found the report's applicability, compliance, and
exact exception sets equal to their own, in both directions:

| Rule | `golang/tools` | `go-starter` |
| --- | --- | --- |
| `go-version-floor` | 1 exception of 4 modules | 1 exception of 1 module |
| `no-local-replace` | 1 exception | complies |
| `max-package-depth` | 406 exceptions of 609 package directories | 9 exceptions of 52 |
| `no-generic-packages` | complies | 2 exceptions |
| the other four rules | comply | comply |

Neither agent ran `go mod edit`; both read the `go.mod` files directly. The
Kubernetes failure is correct: 39 `go.mod` files survive the exclusions,
against a budget of 32.

A third agent in a new context then reviewed the 16 candidates of the two
complete reports under the study's decision rule, untimed and outside the
harness. It accepted 13 and rejected 3: `go-version-floor` and
`max-package-depth` on `go-starter`, and `max-package-depth` on
`golang/tools`. It decided 9 candidates from the rendering alone and had to
open the tree or a `go.mod` for the other 7. This is again an agent's review,
not a maintainer's.

The check found these defects and open questions:

- Six of the 16 candidates showed no evidence row, and the reviewer could not
  tell what those rules had examined without opening the tree.
- 292 of the 406 `max-package-depth` exceptions on `golang/tools` are under a
  `testdata` directory, and its only `go-version-floor` exception is a module
  inside one. The contract does not exclude `testdata`, so the report is
  correct and the list is not reviewable.
- `module-topology` reports `complies` although no ratified set exists to
  compare with.
- The budget failure reports 33 observed `go.mod` files where the tree holds
  39, because reading stops one past the limit. `profile_go_mod_bytes` is the
  size of the largest file, which its name does not say.
- `no-generic-packages` matches `utils` and not `util`, and `go-starter` has
  a `util` package directory.
- The Kubernetes repository cannot be profiled at all under the frozen
  `go.mod` budget.

`report_rows`, which the check of the study could not reproduce, is correct
under the [row contract](report-v1.md): 8 profile records, 1 gate, and the
report's limitations, with evidence facts adding no row.

## Frozen product-relevance gate

The following protocol and thresholds were frozen on 2026-08-16 before Tacita
mined the Kapparmor configuration holdout.

### Preregistered Kapparmor contract

The only contract counted for preregistered rediscovery is release-version
synchronization:

- a change to `APP_VERSION` or `CHART_VERSION` in `config/config` requires the
  corresponding `appVersion` or `version` change in
  `charts/kapparmor/Chart.yaml`.

Kapparmor documents this release step in its README and enforces the checked
tree relationship in `build/check_versions.sh` at the frozen commit. Because
the initial miner observes components rather than fields, successful
rediscovery means that the final displayed inferred proposal contains the
directional component candidate `config -> charts/kapparmor` and its supporting
evidence contains at least one transaction that changes the corresponding
version fields in both files. Presence of the component pair without that
evidence does not count. This check occurs only after the blinded labels are
locked. The reverse direction and conditional application, integration-test,
documentation, and changelog relationships are exploratory; they cannot
satisfy the preregistered-rediscovery condition.

The holdout analytical report records this pair's raw opportunity, raw support,
weighted confidence, weighted lift, eligibility, and every rejecting
configuration threshold even when the pair is not eligible or displayed. These
diagnostics explain a failure but cannot change its outcome or the locked
configuration.

### Frozen samples and blinding

After all development-corpus choices are fixed, the timed inferred run performs
these steps before the reviewer sees any holdout candidate or deviation:

1. start the uninterrupted adoption clock;
2. produce the canonical Kapparmor report at the frozen revision;
3. select the eight lowest-hash distinct candidates from the final displayed
   inferred proposal;
4. select ten distinct holdout deviations linked to those candidates,
   selecting the lowest-hash deviation for each candidate with deviations
   before filling the remaining places by hash order;
5. write the immutable review manifest and its SHA-256 digest;
6. display the first candidate to the reviewer.

The clock includes report and manifest generation. The timed run cannot reuse
candidate or manifest output cached by determinism or engineering checks.

The generated manifest contains:

1. the canonical report digest;
2. eligible and selected unit identities;
3. evidence references and selection hashes;
4. the manifest's SHA-256 digest.

Selection and presentation order use ascending SHA-256 over UTF-8 fields joined
by single NUL bytes, with no trailing NUL:

```text
inferred candidate =
  tacita-product-review-v1, repository object ID, inferred-candidate,
  inferred, antecedent bytes_b64url, consequent bytes_b64url

deviation =
  tacita-product-review-v1, repository object ID, deviation,
  inferred, antecedent bytes_b64url, consequent bytes_b64url,
  training-cutoff object ID, violating-commit object ID

profile candidate =
  tacita-product-review-v1, repository object ID, profile-candidate,
  profile, profile tier, rule ID
```

Object IDs are lowercase hexadecimal and component, tier, and rule identifiers
are their canonical report values. Selection hashes and original rank are
hidden during review.

If fewer than eight displayed candidates or ten eligible deviations exist, the
inferred product gate is `inconclusive`; a smaller sample cannot pass. No unit
may be substituted after the reviewer sees the manifest. Evidence-generation
failure invalidates the review rather than silently shrinking the sample.
The later report and engineering decisions must therefore permit at least
eight displayed inferred candidates in the experiment configuration; freezing
a lower limit would require reopening this gate before holdout inspection.

The reviewer sees the directional candidate, supporting changes, and
historical exceptions, but not its rank, weighting mode, selection hash, gate
totals, or other labels. A deviation review additionally shows the violating
transaction and the candidate evidence available at its cutoff. Evidence is
ordered canonically rather than by a relevance score.

### Labels and thresholds

Each candidate receives exactly one label:

- `decision`: an intentional repository convention that is suitable for
  ratification at `warn`;
- `accident`: a historical pattern that should not become policy;
- `unclear`: the supplied evidence is insufficient to decide.

Each sampled deviation receives exactly one label:

- `review-worthy`: the change merits maintainer attention under the candidate;
- `benign`: the change is an acceptable exception that should not alert;
- `unclear`: the supplied evidence is insufficient to decide.

The review record includes the evidence inspected, monotonic elapsed
decision time, optional rationale, and reviewer relationship to the repository.
Labels are locked before aggregate results are shown. `unclear` counts as an
unsuccessful label in both denominators; it is never discarded.

The inferred precision gates are exact counts:

- candidate precision passes with at least 6 `decision` labels among the 8
  frozen candidates;
- deviation precision passes with at least 6 `review-worthy` labels among the
  10 frozen deviations.

These are pilot screening gates, not population precision estimates. Assuming
independent labels with the same true positive rate in both samples, the joint
pass probability is approximately `0.054` at `p=0.50`, `0.20` at `p=0.60`,
`0.47` at `p=0.70`, and `0.77` at `p=0.80`. A pass or fail therefore does not
estimate inter-maintainer agreement.

### Adoption timing

Adoption timing is run separately for the Kapparmor inferred lane and the
Proficiency profile lane. The repository is already cloned at its frozen
object and the frozen binary and command configuration are ready before timing;
installation, cloning, and experiment setup are excluded.

For each lane, one uninterrupted monotonic clock starts immediately before
candidate generation and stops when the reviewer accepts a third candidate for
ratification at `warn`. Candidate generation, applicability evaluation,
rendering, evidence inspection, and decision entry all count. The clock cannot
be paused. A useful inferred ratification must also be labelled `decision`; a
useful profile ratification must be applicable and retain its `profile` origin.

Timing and candidate labeling occur in the same session because the product
task being measured is the decision itself. This coupling can encourage faster
or more favorable labels and is a reported limitation.

The timed inferred run is the reviewer's first exposure to Kapparmor candidate
content. It presents the eight frozen candidate units in hash order, records
their labels during the same session, and continues after the timer stops until
all eight are labelled. The timed profile run is likewise the first exposure to
the Proficiency profile proposals and presents applicable rules in hash order.

The lane passes adoption with at least three useful ratifications no later than
10 minutes after the clock starts. Fewer than three eligible proposals is a
failure, not abstention. An external interruption produces an `invalid` review
result and an `inconclusive` non-passing lane. The run may not be restarted
after candidate content has been seen.

The inferred product lane passes only if candidate precision, deviation
precision, adoption timing, and preregistered rediscovery all pass. The profile
lane passes only if its adoption timing passes. The overall product gate
requires both lanes; success in one cannot compensate for failure or an
inconclusive result in the other.

### Profile study procedure

The profile study runs once, as part of a full harness run, under the
[reviewer amendment](#freeze-record) of 2026-12-02.

Before the run:

1. The source is a clean checkout of a commit on `main` that contains this
   procedure, and the reference image is built from it with
   `make reference-image`.
2. `CORPUS` holds the four bare clones at their frozen commits and `OUT` is an
   empty directory that outlives the session.
3. The command may be checked once as a black box: `tacita profile` runs on the
   frozen Proficiency commit in the reference image with its output written to
   a file nobody opens, and only the exit status, elapsed time, peak memory,
   and SHA-256 of the output are read.
4. The reviewer is a new agent context that receives this procedure, the
   command below, and the decision rule, and no Tacita output of any kind.

The run:

```sh
make reference-run CORPUS=<dir> OUT=<dir> \
  REVIEWER_ID=<id> REVIEWER_KIND=automated_agent
```

The harness calibrates the corpus, then asks for `start`. Everything before
`start` is setup and outside the clock. From `start` on, the harness owns the
clock, the candidate order, and the review result, as
[`architecture.md`](architecture.md#resource-limits)
describes. The agent has no terminal, so its answers reach the container's
standard input through a named pipe and it reads the harness's standard output
from a file; nothing else writes to that pipe.

The decision rule is the one the gate names: the reviewer enters `accept` only
for a candidate it would ratify at `warn` for this repository, judged from the
rendered rule, its evidence, and its exceptions, and `reject` otherwise. While
the clock runs the reviewer may read [`profiles.md`](profiles.md) and the
Proficiency tree at the frozen commit, read-only; that time counts.

The run is invalid, and the lane is `inconclusive`, if any of these holds:

- the reviewer's context held Proficiency profile output, or any Tacita output,
  before `start`;
- anything other than the reviewer supplied an answer;
- the harness was started again after `start` was entered;
- the source was not the recorded commit, or the checkout was not clean.

The review result can only record an invalid run as an external interruption,
so a run invalidated for one of these reasons may still hold an artifact that
says `pass`. The procedural assessment is therefore recorded separately beside
the lane outcome, and its `inconclusive` verdict takes precedence over the
artifact's outcome wherever the lane is cited.

After the run the evidence bundle is kept unchanged. A second agent, also in a
new context, checks each accepted ratification against the Proficiency tree and
the rule's text in [`profiles.md`](profiles.md). That check is not part of the
gate and cannot change the review result; a ratification it finds wrong is
reported beside the lane outcome.

## Gate outcome semantics

Every required engineering dimension is evaluated independently. A composite
score or strength in one dimension cannot compensate for failure in another.

Each dimension has one outcome:

- `pass`: the metric exists and satisfies its frozen requirement;
- `fail`: valid evidence contradicts the requirement;
- `inconclusive`: the frozen corpus or partition does not provide enough
  evidence to calculate the required metric.

Both `fail` and `inconclusive` are non-passing. The overall conjunctive gate is
`fail` if any dimension fails; otherwise it is `inconclusive` if any dimension
is inconclusive; it passes only when every required dimension passes.

Examples of failure include missing a numeric threshold, exhausting a resource
budget, emitting any inferred candidate on the negative control, or emitting no
candidate after a positive lane reaches the 100-transaction inference floor.
Zero candidates is a pass only where the frozen negative-control contract
requires zero.

A training partition below the inference floor is `inconclusive` with reason
`below_inference_floor`; it is not evidence that the candidate hypothesis
failed.

An undefined denominator is never replaced by a success-shaped number. The
metric is `null` with an explicit reason when, for example:

- a fixed evaluation partition contains no eligible events;
- no required future opportunity exists;
- both adjacent top-`k` candidate sets are empty;
- too few candidates survive in both cutoffs for rank correlation.

If one adjacent candidate set is empty and the other is not, Jaccard is the
defined value `0`. If both are empty, Jaccard is undefined; the positive lane
either fails for emitting no candidates after reaching the inference floor or
is inconclusive below the floor. Exact reason identifiers belong to the report
contract.

## Frozen engineering gate

The following requirements were frozen on 2026-08-16 before development
calibration or holdout inspection.

### Determinism and completeness

- Two independent runs with identical resolved inputs, configuration lock, and
  tool versions must produce byte-identical canonical reports.
- Every integration event is either included once or reported under exactly one
  exclusion reason.
- Budget exhaustion, missing objects, unsupported environments, and undefined
  required metrics are non-passing; they cannot produce a complete report.

### Controls and candidate emission

- Empty training and profile-disabled Proficiency emit zero inferred
  candidates.
- The `go-starter` root event never contributes evidence; later candidates are
  diagnostic and do not fail the control.
- Each development and configuration-holdout cutoff whose training partition
  reaches 100 eligible transactions displays between 1 and 10 inferred
  candidates. A cutoff below the floor is inconclusive.

### Coverage and predictive behavior

- Pooled future-transaction coverage is at least 5% on each development
  repository and the configuration holdout.
- Every evaluation partition contains at least one covered transaction.
- On each development repository, both micro and macro adherence improve by at
  least 10 percentage points over frequent consequent and are not lower than
  the unweighted co-change baseline when the evaluated weight is non-unit.
- On the configuration holdout, both micro and macro adherence improve by at
  least 5 percentage points over frequent consequent and are not lower than the
  unweighted co-change baseline when the selected weight is non-unit.
- On each development repository and the configuration holdout, chronological
  micro and macro adherence exceed the hash-shuffled control by at least 5
  percentage points.

Development requires a larger gain because it is the selection surface; the
single-shot configuration holdout tests transfer with a smaller positive
minimum while still forbidding regression against unweighted co-change.

### Stability and cost

- For the selected chronological model on each development repository and the
  configuration holdout, every adjacent-cutoff top-10 Jaccard value is at least
  `0.50`. Baseline and control stability is diagnostic. The first experiment
  has no epoch-boundary exception.
- Kendall tau-b is reported when at least two candidates survive in both
  adjacent rankings but is diagnostic rather than gating.
- Every repository run completes within all frozen resource limits.

The frozen product-relevance thresholds above cannot be replaced by these
regularity metrics.

## Frozen evaluation corpus

The first experiment uses the following corpus, frozen on 2026-08-16 before
Tacita candidate mining or metric inspection:

| Repository | Frozen commit | Roles |
| --- | --- | --- |
| [`golang/tools`](https://github.com/golang/tools) | `d68c5293798322055c6b3ec11cf34d1e8705438f` | Development and tuning |
| [`kubernetes/kubernetes`](https://github.com/kubernetes/kubernetes) | `a231bf3f37761e8955eefba61855da1a526a3eb9` | Development, tuning, and scale/stress |
| [`allaboutapps/go-starter`](https://github.com/allaboutapps/go-starter) | `9f7a54cca5cf7b68657e6d5242bab3fcef81ae2d` | Template-origin control |
| [`tuxerrante/proficiency`](https://github.com/tuxerrante/proficiency) | `f0a8a795013de170318e6a6b879fdcd0e45cd50e` | Young-repository negative control and profile adoption timing |
| [`tuxerrante/kapparmor`](https://github.com/tuxerrante/kapparmor) | `5f9694c42c06e63bb825536486bea93b36418c5d` | Configuration holdout and inferred-candidate adoption timing |

All five repositories are anonymously available over HTTPS at the frozen
commits. The qualified reviewer for the adoption studies is `tuxerrante`, the
owner and maintainer of both adoption repositories before the freeze date; the
[freeze record](#freeze-record) replaces the reviewer of the profile study.
In the inferred study, review is limited to areas where the reviewer has direct
decision history, and a passing review shows that this repository's own
maintainer recognizes the sampled candidates; it is not evidence of agreement
among maintainers in general. Neither claim holds for the profile study, whose
limitation the freeze record states.

The selection deliberately separates tuning from configuration-holdout
evaluation.
`golang/tools` provides a medium, mostly linear history; Kubernetes supplies a
large merge-heavy history and the stress case; `go-starter` is explicitly
marked as a GitHub template and tests root-event exclusion without requiring
later abstention; Proficiency supplies a public repository below the
100-transaction inference floor; and Kapparmor supplies a multi-year repository
whose maintainer can assess intent. No result from Kapparmor may change
filters, weights, thresholds, budgets, or report semantics.

Selection-time metadata recorded from the GitHub repository and commits APIs at
the freeze:

| Repository | License | GitHub size (KiB) | Commits | Merge-history sample |
| --- | --- | ---: | ---: | --- |
| `golang/tools` | BSD-3-Clause | 58,727 | 10,693 | 0 merges in latest 100 commits |
| `kubernetes/kubernetes` | Apache-2.0 | 1,510,679 | 140,375 | 42 merges in latest 100 commits |
| `allaboutapps/go-starter` | MIT | 7,416 | 1,062 | 32 merges in latest 100 commits |
| `tuxerrante/proficiency` | Apache-2.0 | 16,455 | 51 | 1 merge in all 51 commits |
| `tuxerrante/kapparmor` | Apache-2.0 | 3,206 | 277 | 12 merges in latest 100 commits |

The API commit counts include merges, and merge-history values are descriptive
samples rather than ingestion results. GitHub-reported size is a selection-time
proxy, not a measured clone budget. Before mining, the reproducibility record
must capture the Git version, cold full-clone transferred bytes, resulting
`.git` bytes, shallow status, reachable commit count, first-parent event count,
single-parent event count, and merge-result event count for each frozen object.
Git-derived values replace API metadata in experiment reports but cannot change
corpus membership after results are seen.

The local Tacita repository at
`0174fabc9f091c6c9bfcb95f3c279d789b34c654` may be used only as an
implementation sanity fixture. It is excluded from tuning, acceptance gates,
and reported corpus results because the object was not publicly available at
the freeze. Publishing it later does not add it to this experiment; inclusion
would require a separately preregistered rerun.

## Report evidence

The frozen [`report-v1` contract](report-v1.md) separates:

- deterministic analytical reports;
- the development configuration lock;
- immutable review manifests and review results;
- nondeterministic operational sidecars;
- a final evidence index that references every artifact by digest.

Text is rendered from the analytical model without recomputing metrics.
Runtime, memory, process-local values, and human review records never mutate
canonical analytical report bytes.

## Stop conditions

Stop, revise, or split the product if:

- maintainers mostly label candidates accidental or unclear;
- sampled deviations are usually benign;
- ratification costs about as much as manually writing contracts;
- results do not rediscover any preregistered repository decision;
- performance disappears against trivial baselines;
- useful adherence depends on negligible coverage or one repository;
- small cutoff/filter changes destabilize the rules;
- resource use exceeds the frozen budget;
- the configuration holdout fails.

Thresholds must not be weakened after holdout results are known.

## Strongest opposing argument

Co-change may reveal commit habits and obvious implementation/test pairs rather
than architecture. High holdout adherence can validate a predictor without
creating a useful review product, while abstention can make a weak tool appear
precise. Human ratification does not turn correlation into causality.

Tacita may also be combining two products: a history miner and a conventional
Go policy pack. The shared workflow is coherent only if maintainers experience
both origins as inputs to the same ratification job and gain distinct value
from each. Otherwise the correct result is to remove or split a lane, not hide
the difference behind one manifest.

The pilot also has weak external validity: one self-interested reviewer labels
small samples on one configuration holdout, the 81-cell selector is calibrated
on two development repositories, and the freeze is self-attested. Human review
of public Kapparmor history has occurred even though no Tacita holdout output
has been produced. A pass supports only this preregistered single-maintainer
case study; it does not estimate population precision, inter-rater agreement,
or transfer beyond similar repositories.
