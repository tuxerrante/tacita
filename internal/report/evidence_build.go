package report

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// RunRecord is one calibration run's artifacts: the report bytes, nil when the
// run wrote none, and its operational sidecar.
type RunRecord struct {
	Repository CorpusRepository
	Run        int
	Report     []byte
	Operation  Operation
}

// ProfileStudy is the recorded profile adoption study: the canonical profile
// report and, when that report is complete, the canonical review result.
type ProfileStudy struct {
	Report []byte
	Review []byte
}

// EvidenceInput is a recorded calibration: every run, the selection when all
// reports existed, the encoded lock when one was written, and the profile
// adoption study when it ran.
type EvidenceInput struct {
	Runs      []RunRecord
	Selection *Selection
	Lock      []byte
	Profile   *ProfileStudy
}

// BuildEvidence assembles the evidence index of a recorded calibration. The
// inferred lane fails without a lock, as the frozen protocol requires, and is
// inconclusive with one until the holdout runs; the profile lane has not run
// without a profile study and otherwise takes the study's outcome.
func BuildEvidence(input EvidenceInput) (EvidenceIndex, error) {
	fields := EvidenceFields{
		Schema:             EvidenceSchema,
		ExperimentID:       ExperimentID,
		Artifacts:          []Artifact{},
		AnalyticalGates:    []AnalyticalGate{},
		OperationalGates:   []OperationalGate{},
		ProductReviewGates: []ProductReviewGate{},
	}
	if input.Lock != nil {
		fields.Artifacts = append(fields.Artifacts, Artifact{Kind: ArtifactDevelopmentLock, Digest: Digest(input.Lock)})
	}

	for _, run := range input.Runs {
		commit, number := run.Repository.Commit, run.Run
		if (run.Report == nil) != (run.Operation.ReportDigest == nil) ||
			(run.Report != nil && *run.Operation.ReportDigest != Digest(run.Report)) {
			return EvidenceIndex{}, invalid("%s run %d sidecar does not describe its report", run.Repository.Name, number)
		}
		sidecar, err := EncodeOperation(run.Operation)
		if err != nil {
			return EvidenceIndex{}, fmt.Errorf("encoding %s run %d sidecar: %w", run.Repository.Name, number, err)
		}
		fields.Artifacts = append(fields.Artifacts, Artifact{
			Kind: ArtifactOperationalSidecar, RepositoryObjectID: &commit, Run: &number, Digest: Digest(sidecar),
		})
		fields.OperationalGates = append(fields.OperationalGates, OperationalGate{
			RepositoryObjectID: commit,
			Run:                number,
			ElapsedOutcome:     passOrFail(run.Operation.WithinElapsedLimit()),
			MemoryOutcome:      passOrFail(run.Operation.WithinMemoryLimit()),
		})
		if run.Report == nil {
			continue
		}
		fields.Artifacts = append(fields.Artifacts, Artifact{
			Kind: ArtifactAnalyticalReport, RepositoryObjectID: &commit, Run: &number, Digest: Digest(run.Report),
		})
		gate, err := analyticalGate(run)
		if err != nil {
			return EvidenceIndex{}, err
		}
		fields.AnalyticalGates = append(fields.AnalyticalGates, gate)
	}
	profile, artifacts, err := profileLane(input.Profile)
	if err != nil {
		return EvidenceIndex{}, err
	}
	fields.Artifacts = append(fields.Artifacts, artifacts...)
	slices.SortFunc(fields.Artifacts, compareArtifacts)

	fields.Lanes = []LaneOutcome{inferredLane(input), profile}
	fields.ExperimentOutcome = conjunction(fields.Lanes)

	return NewEvidenceIndex(fields)
}

// conjunction is the frozen conjunctive outcome: fail if any lane fails,
// otherwise inconclusive if any is inconclusive, otherwise pass.
func conjunction(lanes []LaneOutcome) string {
	outcome := outcomePass
	for _, lane := range lanes {
		switch lane.Outcome {
		case outcomeFail:
			return outcomeFail
		case outcomeInconclusive:
			outcome = outcomeInconclusive
		}
	}

	return outcome
}

// adoptionLimitations are the disclosures every adoption report carries: the
// three every report of the experiment carries and the four specific to an
// adoption study. A study report without one of them is not evidence.
var adoptionLimitations = []string{
	"evidence_metadata_confidential",
	"human_inspected_holdout",
	"self_attested_freeze",
	"single_configuration_holdout",
	"single_reviewer",
	"small_review_sample",
	"timing_label_coupling",
}

// CheckProfileStudyReport reports whether a decoded report can be recorded as
// the profile study's report: a profile report of the frozen study commit that
// discloses every adoption limitation and, when complete, enables both tiers.
// The harness applies it before it shows a candidate, because a report the
// evidence index rejects after the review cannot be reviewed again.
func CheckProfileStudyReport(report Report) error {
	if report.Kind != kindProfile || report.Repository.ResolvedCommit != proficiency.Commit {
		return invalid("profile study report is not a profile report of the frozen %s commit", proficiency.Name)
	}
	for _, code := range adoptionLimitations {
		if !slices.Contains(report.Limitations, code) {
			return invalid("profile study report does not disclose the %s limitation", code)
		}
	}
	if report.Status == statusComplete && len(report.Profiles) != catalogRules() {
		return invalid("profile study report does not enable both tiers")
	}

	return nil
}

// profileLane decides the profile lane from the recorded study and lists its
// artifacts. Without a study the lane has not run. A study report must carry
// every adoption limitation. A report that is not
// complete fails the lane and has no review result; a complete report needs
// the review result of exactly its applicable candidates, whose outcome the
// lane takes: an interrupted review leaves it inconclusive.
func profileLane(study *ProfileStudy) (LaneOutcome, []Artifact, error) {
	lane := LaneOutcome{Lane: LaneProfile, Outcome: outcomeInconclusive, Reason: text(ReasonLaneNotRun)}
	if study == nil {
		return lane, nil, nil
	}

	report, err := Decode(study.Report)
	if err != nil {
		return lane, nil, fmt.Errorf("decoding the profile study report: %w", err)
	}
	if err := CheckProfileStudyReport(report); err != nil {
		return lane, nil, err
	}
	commit, run := proficiency.Commit, profileStudyRun
	artifacts := []Artifact{{
		Kind: ArtifactProfileReport, RepositoryObjectID: &commit, Run: &run, Digest: Digest(study.Report),
	}}
	if report.Status != statusComplete {
		if study.Review != nil {
			return lane, nil, invalid("profile study holds a review result for a report that is not complete")
		}
		lane.Outcome, lane.Reason = outcomeFail, text(LaneReportNotComplete)
		return lane, artifacts, nil
	}

	if study.Review == nil {
		return lane, nil, invalid("profile study holds a complete report without its review result")
	}
	review, err := DecodeProfileReview(study.Review)
	if err != nil {
		return lane, nil, fmt.Errorf("decoding the profile study review result: %w", err)
	}
	presented := ProfileReviewCandidates(report)
	if review.ReportDigest != Digest(study.Report) || review.RepositoryObjectID != commit ||
		!slices.EqualFunc(review.Candidates, presented, func(decided, shown ProfileReviewCandidate) bool {
			return decided.ID == shown.ID
		}) {
		return lane, nil, invalid("profile study review result does not review its report's applicable candidates")
	}
	artifacts = append(artifacts, Artifact{
		Kind: ArtifactProfileReviewResult, RepositoryObjectID: &commit, Run: &run, Digest: Digest(study.Review),
	})

	switch review.Outcome {
	case outcomePass:
		lane.Outcome, lane.Reason = outcomePass, nil
	case outcomeFail:
		lane.Outcome, lane.Reason = outcomeFail, review.Reason
	default:
		lane.Reason = review.Reason
	}

	return lane, artifacts, nil
}

// analyticalGate summarizes one report: how many configurations pass every
// gate of a development report, zero when the report is not complete, or a
// control report's control outcome with a null count.
func analyticalGate(run RunRecord) (AnalyticalGate, error) {
	report, err := decodeRole(run.Report, run.Repository)
	if err != nil {
		return AnalyticalGate{}, fmt.Errorf("decoding %s run %d report: %w", run.Repository.Name, run.Run, err)
	}
	gate := AnalyticalGate{RepositoryObjectID: run.Repository.Commit, Run: run.Run, Outcome: outcomeFail}
	if run.Repository.Role == RoleDevelopment {
		none := 0
		gate.PassingConfigurations = &none
	}
	if report.Status != statusComplete {
		return gate, nil
	}

	if run.Repository.Role != RoleDevelopment {
		if controlPasses(report, controlIDFor(run.Repository)) {
			gate.Outcome = outcomePass
		}
		return gate, nil
	}

	failing := make(map[string]bool)
	repositoryPasses := true
	for _, record := range report.Gates {
		if record.Outcome == outcomePass {
			continue
		}
		if record.ConfigurationID == nil {
			repositoryPasses = false
			continue
		}
		failing[*record.ConfigurationID] = true
	}
	passing := 0
	if repositoryPasses {
		passing = len(report.Configurations) - len(failing)
	}
	gate.PassingConfigurations = &passing
	if passing > 0 {
		gate.Outcome = outcomePass
	}

	return gate, nil
}

// inferredLane fails without a lock, giving the first lane failure in
// repository order or that no configuration was selectable, and is inconclusive with one until the
// configuration holdout runs.
func inferredLane(input EvidenceInput) LaneOutcome {
	lane := LaneOutcome{Lane: LaneInferred, Outcome: outcomeFail}
	switch {
	case input.Lock != nil:
		lane.Outcome, lane.Reason = outcomeInconclusive, text(ReasonHoldoutNotRun)
	case input.Selection == nil:
		lane.Reason = text(LaneReportNotComplete)
	case len(input.Selection.LaneFailures) > 0:
		lane.Reason = text(sortedLaneFailures(input.Selection.LaneFailures)[0].Reason)
	default:
		lane.Reason = text(ReasonNoSelectableConfiguration)
	}

	return lane
}

// sortedLaneFailures orders lane failures by repository, then reason, the
// order the selection summary prints and the evidence lane takes its first
// failure from.
func sortedLaneFailures(failures []LaneFailure) []LaneFailure {
	sorted := slices.Clone(failures)
	slices.SortFunc(sorted, func(left, right LaneFailure) int {
		return cmp.Or(cmp.Compare(left.Repository, right.Repository), cmp.Compare(left.Reason, right.Reason))
	})
	return sorted
}

func passOrFail(passed bool) string {
	if passed {
		return outcomePass
	}
	return outcomeFail
}

func text(value string) *string {
	return &value
}

// Summary renders why a selection wrote no lock: every lane failure, the
// number of rejected configurations, and the rejections counted by gate and
// outcome, in byte order.
func (s Selection) Summary() string {
	var builder strings.Builder
	builder.WriteString("no selectable configuration\n")

	for _, failure := range sortedLaneFailures(s.LaneFailures) {
		fmt.Fprintf(&builder, "lane_failure %s %s\n", failure.Repository, failure.Reason)
	}

	configurations := make(map[string]bool)
	counts := make(map[string]int)
	for _, rejection := range s.Rejections {
		if rejection.ConfigurationID != "" {
			configurations[rejection.ConfigurationID] = true
		}
		counts[rejection.Gate+" "+rejection.Outcome]++
	}
	fmt.Fprintf(&builder, "rejected_configurations %d\n", len(configurations))
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		fmt.Fprintf(&builder, "rejections %s %d\n", key, counts[key])
	}

	return builder.String()
}
