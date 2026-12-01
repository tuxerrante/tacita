package report

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const (
	oneSecond     = int64(1_000_000_000)
	adoptionLimit = int64(AdoptionLimit)
)

// studyReport is the complete two-tier profile report of the frozen adoption
// repository commit, with its canonical bytes.
func studyReport(tb testing.TB) (Report, []byte) {
	tb.Helper()

	report := profileReport()
	report.Repository.ResolvedCommit = Proficiency().Commit
	report.Limitations = studyLimitations()
	encoded, err := Encode(report)
	if err != nil {
		tb.Fatalf("Encode(study report) error = %v", err)
	}
	return report, encoded
}

// studyLimitations are the adoption disclosures and the profile opinion
// disclosure, in canonical order.
func studyLimitations() []string {
	limitations := append(slices.Clone(adoptionLimitations), "profile_policy_opinion")
	slices.Sort(limitations)
	return limitations
}

// decided is one decision and the clock reading it was entered at.
type decided struct {
	decision string
	at       int64
}

func accept(at int64) decided { return decided{decision: DecisionAcceptAtWarn, at: at} }

func reject(at int64) decided { return decided{decision: DecisionReject, at: at} }

// reviewOf records decisions over the first candidates of the study report,
// leaving the rest undecided.
func reviewOf(tb testing.TB, decisions []decided, elapsed int64, outcome string, reason string) ProfileReviewFields {
	tb.Helper()

	report, encoded := studyReport(tb)
	fields := ProfileReviewFields{
		Schema:             ProfileReviewSchema,
		ReportDigest:       Digest(encoded),
		RepositoryObjectID: report.Repository.ResolvedCommit,
		Reviewer:           Reviewer{ID: "tuxerrante", Kind: ReviewerHuman},
		Candidates:         ProfileReviewCandidates(report),
		ElapsedDurationNS:  elapsed,
		Outcome:            outcome,
	}
	if reason != "" {
		fields.Reason = &reason
	}
	for index, entry := range decisions {
		fields.Candidates[index].Decision = &entry.decision
		fields.Candidates[index].DecidedAtNS = &entry.at
	}
	return fields
}

// passingReview accepts the first three candidates within three seconds.
func passingReview(tb testing.TB) ProfileReviewFields {
	tb.Helper()

	return reviewOf(tb, []decided{accept(oneSecond), accept(2 * oneSecond), accept(3 * oneSecond)}, 3*oneSecond, outcomePass, "")
}

// everyDecision decides all eight candidates under the limit with two
// acceptances.
func everyDecision() []decided {
	decisions := []decided{accept(oneSecond), accept(2 * oneSecond)}
	for index := 3; index <= 8; index++ {
		decisions = append(decisions, reject(int64(index)*oneSecond))
	}
	return decisions
}

func TestProfileReviewEncodesCanonically(t *testing.T) {
	fields := reviewOf(t, []decided{reject(oneSecond)}, 2*oneSecond, OutcomeInvalid, ReasonExternalInterruption)
	fields.Candidates = fields.Candidates[:2]
	fields.Reviewer = Reviewer{ID: "claude-agent/1", Kind: ReviewerAutomatedAgent}
	review, err := NewProfileReview(fields)
	if err != nil {
		t.Fatalf("NewProfileReview() error = %v", err)
	}
	encoded, err := EncodeProfileReview(review)
	if err != nil {
		t.Fatalf("EncodeProfileReview() error = %v", err)
	}

	first, last := fields.Candidates[0], fields.Candidates[1]
	want := `{"schema":"tacita.profile-review-result/v1","report_digest":"` + fields.ReportDigest +
		`","repository_object_id":"` + Proficiency().Commit +
		`","reviewer":{"id":"claude-agent/1","kind":"automated_agent"},"candidates":[` +
		`{"id":"` + first.ID + `","origin":"profile","tier":"` + first.Tier + `","rule_id":"` + first.RuleID +
		`","decision":"reject","decided_at_ns":1000000000},` +
		`{"id":"` + last.ID + `","origin":"profile","tier":"` + last.Tier + `","rule_id":"` + last.RuleID +
		`","decision":null,"decided_at_ns":null}],"elapsed_duration_ns":2000000000,"outcome":"invalid",` +
		`"reason":"external_interruption","result_digest":"` + review.ResultDigest + `"}` + "\n"
	if string(encoded) != want {
		t.Errorf("EncodeProfileReview() =\n%s\nwant\n%s", encoded, want)
	}
}

func TestProfileReviewOutcomes(t *testing.T) {
	two := func(fields ProfileReviewFields) ProfileReviewFields {
		fields.Candidates = fields.Candidates[:2]
		return fields
	}
	none := func(fields ProfileReviewFields) ProfileReviewFields {
		fields.Candidates = nil
		return fields
	}
	agent := passingReview(t)
	agent.Reviewer = Reviewer{ID: "agent:profile-review@1", Kind: ReviewerAutomatedAgent}

	tests := map[string]ProfileReviewFields{
		"three acceptances":  passingReview(t),
		"automated reviewer": agent,
		"third acceptance exactly at the limit": reviewOf(t,
			[]decided{reject(oneSecond), accept(2 * oneSecond), reject(3 * oneSecond), accept(4 * oneSecond), accept(adoptionLimit)},
			adoptionLimit, outcomePass, ""),
		"limit reached before a third acceptance": reviewOf(t,
			[]decided{accept(oneSecond), reject(2 * oneSecond)}, adoptionLimit, outcomeFail, ReasonAdoptionTimeLimit),
		"limit reached before any decision": reviewOf(t, nil, adoptionLimit+oneSecond, outcomeFail, ReasonAdoptionTimeLimit),
		"third acceptance after the limit": reviewOf(t,
			[]decided{accept(oneSecond), accept(2 * oneSecond), accept(adoptionLimit + 1)},
			adoptionLimit+1, outcomeFail, ReasonAdoptionTimeLimit),
		"rejection entered after the limit": reviewOf(t,
			[]decided{accept(oneSecond), reject(adoptionLimit + 1)}, adoptionLimit+2, outcomeFail, ReasonAdoptionTimeLimit),
		"every candidate decided with two acceptances": reviewOf(t,
			everyDecision(), 9*oneSecond, outcomeFail, ReasonTooFewAccepted),
		"two applicable candidates": two(reviewOf(t,
			[]decided{accept(oneSecond), accept(2 * oneSecond)}, 2*oneSecond, outcomeFail, ReasonTooFewApplicable)),
		"two applicable candidates left undecided": two(reviewOf(t, nil, 0, outcomeFail, ReasonTooFewApplicable)),
		"no applicable candidate":                  none(reviewOf(t, nil, oneSecond, outcomeFail, ReasonTooFewApplicable)),
		"interrupted before any decision":          reviewOf(t, nil, oneSecond, OutcomeInvalid, ReasonExternalInterruption),
		"interrupted after two decisions": reviewOf(t,
			[]decided{accept(oneSecond), reject(2 * oneSecond)}, 3*oneSecond, OutcomeInvalid, ReasonExternalInterruption),
		"interrupted after the third acceptance": reviewOf(t,
			[]decided{accept(oneSecond), accept(2 * oneSecond), accept(3 * oneSecond)}, 3*oneSecond, OutcomeInvalid, ReasonExternalInterruption),
	}
	for name, fields := range tests {
		review, err := NewProfileReview(fields)
		if err != nil {
			t.Errorf("%s: NewProfileReview() error = %v", name, err)
			continue
		}
		encoded, err := EncodeProfileReview(review)
		if err != nil {
			t.Errorf("%s: EncodeProfileReview() error = %v", name, err)
			continue
		}
		repeated, err := EncodeProfileReview(review)
		if err != nil || !bytes.Equal(encoded, repeated) {
			t.Errorf("%s: two encodings differ or fail: %v", name, err)
		}
		decoded, err := DecodeProfileReview(encoded)
		if err != nil || !reflect.DeepEqual(decoded, review) {
			t.Errorf("%s: DecodeProfileReview() = %+v, %v, want %+v", name, decoded, err, review)
		}
	}
}

func TestProfileReviewRejectsInvalidContents(t *testing.T) {
	text := func(s string) *string { return &s }
	at := func(value int64) *int64 { return &value }
	tests := map[string]func(*ProfileReviewFields){
		"schema":                 func(f *ProfileReviewFields) { f.Schema = "tacita.review-result/v1" },
		"report digest":          func(f *ProfileReviewFields) { f.ReportDigest = "abc" },
		"repository object ID":   func(f *ProfileReviewFields) { f.RepositoryObjectID = strings.Repeat("G", 40) },
		"empty reviewer":         func(f *ProfileReviewFields) { f.Reviewer.ID = "" },
		"reviewer control byte":  func(f *ProfileReviewFields) { f.Reviewer.ID = "tux\x1b[2J" },
		"reviewer C1 control":    func(f *ProfileReviewFields) { f.Reviewer.ID = "tux\u009b2J" },
		"reviewer not UTF-8":     func(f *ProfileReviewFields) { f.Reviewer.ID = "tux\xff" },
		"unbounded reviewer":     func(f *ProfileReviewFields) { f.Reviewer.ID = strings.Repeat("r", maxReviewerID+1) },
		"reviewer kind":          func(f *ProfileReviewFields) { f.Reviewer.Kind = "maintainer" },
		"negative elapsed time":  func(f *ProfileReviewFields) { f.ElapsedDurationNS = -1 },
		"unknown rule":           func(f *ProfileReviewFields) { f.Candidates[0].RuleID = "no-root-pkg" },
		"candidate origin":       func(f *ProfileReviewFields) { f.Candidates[0].Origin = "inferred" },
		"candidate identity":     func(f *ProfileReviewFields) { f.Candidates[0].ID = strings.Repeat("0", 64) },
		"presentation order":     func(f *ProfileReviewFields) { slices.Reverse(f.Candidates[3:]) },
		"repeated candidate":     func(f *ProfileReviewFields) { f.Candidates[4] = f.Candidates[3] },
		"decision without clock": func(f *ProfileReviewFields) { f.Candidates[0].DecidedAtNS = nil },
		"clock without decision": func(f *ProfileReviewFields) { f.Candidates[3].DecidedAtNS = at(3 * oneSecond) },
		"unknown decision":       func(f *ProfileReviewFields) { f.Candidates[0].Decision = text("accept") },
		"decision after an undecided candidate": func(f *ProfileReviewFields) {
			f.Candidates[0].Decision, f.Candidates[0].DecidedAtNS = nil, nil
		},
		"clock running backwards":         func(f *ProfileReviewFields) { f.Candidates[1].DecidedAtNS = at(oneSecond / 2) },
		"negative clock reading":          func(f *ProfileReviewFields) { f.Candidates[0].DecidedAtNS = at(-1) },
		"decision after the clock":        func(f *ProfileReviewFields) { f.ElapsedDurationNS = 2 * oneSecond },
		"clock past the third acceptance": func(f *ProfileReviewFields) { f.ElapsedDurationNS = 4 * oneSecond },
		"decision after the third acceptance": func(f *ProfileReviewFields) {
			f.Candidates[3].Decision, f.Candidates[3].DecidedAtNS = text(DecisionReject), at(3*oneSecond)
		},
		"fourth acceptance": func(f *ProfileReviewFields) {
			f.Candidates[3].Decision, f.Candidates[3].DecidedAtNS = text(DecisionAcceptAtWarn), at(3*oneSecond)
		},
		"pass reported as a failure": func(f *ProfileReviewFields) {
			f.Outcome, f.Reason = outcomeFail, text(ReasonTooFewAccepted)
		},
		"pass with a reason": func(f *ProfileReviewFields) { f.Reason = text(ReasonAdoptionTimeLimit) },
		"unknown outcome": func(f *ProfileReviewFields) {
			f.Outcome, f.Reason = outcomeInconclusive, text(ReasonExternalInterruption)
		},
		"invalid without a reason": func(f *ProfileReviewFields) { f.Outcome = OutcomeInvalid },
		"invalid with another reason": func(f *ProfileReviewFields) {
			f.Outcome, f.Reason = OutcomeInvalid, text(ReasonAdoptionTimeLimit)
		},
	}
	for name, mutate := range tests {
		fields := passingReview(t)
		mutate(&fields)
		if _, err := NewProfileReview(fields); !errors.Is(err, ErrEncode) {
			t.Errorf("%s: NewProfileReview() error = %v, want ErrEncode", name, err)
		}
	}

	verdicts := map[string]ProfileReviewFields{
		"pass with two acceptances": reviewOf(t, []decided{accept(oneSecond), accept(2 * oneSecond)}, 2*oneSecond, outcomePass, ""),
		"pass after the limit": reviewOf(t,
			[]decided{accept(oneSecond), accept(2 * oneSecond), accept(adoptionLimit + 1)}, adoptionLimit+1, outcomePass, ""),
		"decision following one entered after the limit": reviewOf(t,
			[]decided{reject(adoptionLimit + 1), accept(adoptionLimit + 2)}, adoptionLimit+2, outcomeFail, ReasonAdoptionTimeLimit),
		"stopped under the limit as a failure": reviewOf(t,
			[]decided{accept(oneSecond)}, 2*oneSecond, outcomeFail, ReasonTooFewAccepted),
		"time limit reported as too few accepted": reviewOf(t,
			[]decided{accept(oneSecond)}, adoptionLimit, outcomeFail, ReasonTooFewAccepted),
		"too few accepted reported as the time limit": reviewOf(t,
			everyDecision(), 9*oneSecond, outcomeFail, ReasonAdoptionTimeLimit),
		"failure without a reason": reviewOf(t, everyDecision(), 9*oneSecond, outcomeFail, ""),
	}
	short := reviewOf(t, []decided{accept(oneSecond), accept(2 * oneSecond)}, 2*oneSecond, outcomeFail, ReasonTooFewAccepted)
	short.Candidates = short.Candidates[:2]
	verdicts["two candidates reported as too few accepted"] = short
	for name, fields := range verdicts {
		if _, err := NewProfileReview(fields); !errors.Is(err, ErrEncode) {
			t.Errorf("%s: NewProfileReview() error = %v, want ErrEncode", name, err)
		}
	}
}

func TestDecodeProfileReviewRejectsNonCanonicalBytes(t *testing.T) {
	valid, err := NewProfileReview(passingReview(t))
	if err != nil {
		t.Fatal(err)
	}
	forged := valid
	forged.ResultDigest = strings.Repeat("0", 64)
	if _, err := EncodeProfileReview(forged); !errors.Is(err, ErrEncode) {
		t.Errorf("EncodeProfileReview(forged digest) error = %v, want ErrEncode", err)
	}
	oversized := valid
	oversized.Reviewer.ID = strings.Repeat("r", maxProfileReviewBytes)
	if _, err := EncodeProfileReview(oversized); !errors.Is(err, ErrEncode) {
		t.Errorf("EncodeProfileReview(oversized) error = %v, want ErrEncode", err)
	}

	encoded, err := EncodeProfileReview(valid)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	replace := func(old string, replacement string) string {
		if !strings.Contains(text, old) {
			t.Fatalf("fixture lacks %s", old)
		}
		return strings.Replace(text, old, replacement, 1)
	}
	tests := map[string]string{
		"unknown field":           replace(`"schema"`, `"x":1,"schema"`),
		"unknown reviewer field":  replace(`"kind":"human"`, `"kind":"human","relationship":"owner"`),
		"unknown candidate field": replace(`"origin":"profile"`, `"rank":1,"origin":"profile"`),
		"whitespace":              replace(`,"reviewer"`, `, "reviewer"`),
		"changed clock reading":   replace(`"decided_at_ns":1000000000`, `"decided_at_ns":1000000001`),
		"changed decision":        replace(`"decision":"accept_at_warn"`, `"decision":"reject"`),
		"changed outcome":         replace(`"outcome":"pass","reason":null`, `"outcome":"invalid","reason":"external_interruption"`),
		"field order":             replace(`"outcome":"pass","reason":null`, `"reason":null,"outcome":"pass"`),
		"null candidates":         `{"schema":"tacita.profile-review-result/v1"}` + "\n",
		"missing final LF":        strings.TrimSuffix(text, "\n"),
		"trailing value":          text + "{}",
		"oversized":               strings.Repeat(" ", maxProfileReviewBytes+1),
		"fractional clock":        replace(`"elapsed_duration_ns":3000000000`, `"elapsed_duration_ns":3e9`),
	}
	for name, input := range tests {
		if _, err := DecodeProfileReview([]byte(input)); !errors.Is(err, ErrDecode) {
			t.Errorf("%s: DecodeProfileReview() error = %v, want ErrDecode", name, err)
		}
	}
}

// encodedReview seals and encodes a review result.
func encodedReview(tb testing.TB, fields ProfileReviewFields) []byte {
	tb.Helper()

	review, err := NewProfileReview(fields)
	if err != nil {
		tb.Fatalf("NewProfileReview() error = %v", err)
	}
	encoded, err := EncodeProfileReview(review)
	if err != nil {
		tb.Fatalf("EncodeProfileReview() error = %v", err)
	}
	return encoded
}

// failedStudyReport is a profile report of the adoption repository that
// stopped on a malformed go.mod.
func failedStudyReport(tb testing.TB) []byte {
	tb.Helper()

	report := failedReport()
	report.Kind = kindProfile
	report.Repository.ResolvedCommit = Proficiency().Commit
	report.Failure = &Failure{Code: "malformed_profile_input", Operation: "profile"}
	report.Limitations = studyLimitations()
	encoded, err := Encode(report)
	if err != nil {
		tb.Fatalf("Encode(failed study report) error = %v", err)
	}
	return encoded
}

// calibrationEvidence is a recorded calibration without a lock.
func calibrationEvidence(t *testing.T) EvidenceInput {
	t.Helper()

	input := selectionInput(t,
		map[string]keys{unitLoose: {gain: 0.3, coverage: 0.1, jaccard: 0.6}},
		map[string]keys{unitLoose: {fail: true}},
	)
	selection, err := Select(input)
	if err != nil || selection.Lock != nil {
		t.Fatalf("Select() = %+v, %v", selection, err)
	}
	return EvidenceInput{Runs: recordedRuns(t, input), Selection: &selection}
}

func TestBuildEvidenceRecordsTheProfileLane(t *testing.T) {
	_, report := studyReport(t)
	tests := map[string]struct {
		study     *ProfileStudy
		outcome   string
		reason    string
		artifacts int
	}{
		"no study": {outcome: outcomeInconclusive, reason: ReasonLaneNotRun},
		"passing review": {
			study:   &ProfileStudy{Report: report, Review: encodedReview(t, passingReview(t))},
			outcome: outcomePass, artifacts: 2,
		},
		"time limit": {
			study: &ProfileStudy{Report: report, Review: encodedReview(t,
				reviewOf(t, []decided{accept(oneSecond)}, adoptionLimit, outcomeFail, ReasonAdoptionTimeLimit))},
			outcome: outcomeFail, reason: ReasonAdoptionTimeLimit, artifacts: 2,
		},
		"too few accepted": {
			study: &ProfileStudy{Report: report, Review: encodedReview(t,
				reviewOf(t, everyDecision(), 9*oneSecond, outcomeFail, ReasonTooFewAccepted))},
			outcome: outcomeFail, reason: ReasonTooFewAccepted, artifacts: 2,
		},
		"interrupted review": {
			study: &ProfileStudy{Report: report, Review: encodedReview(t,
				reviewOf(t, []decided{accept(oneSecond)}, 2*oneSecond, OutcomeInvalid, ReasonExternalInterruption))},
			outcome: outcomeInconclusive, reason: ReasonExternalInterruption, artifacts: 2,
		},
		"failed report": {
			study:   &ProfileStudy{Report: failedStudyReport(t)},
			outcome: outcomeFail, reason: LaneReportNotComplete, artifacts: 1,
		},
	}
	for name, tt := range tests {
		input := calibrationEvidence(t)
		input.Profile = tt.study
		index, err := BuildEvidence(input)
		if err != nil {
			t.Errorf("%s: BuildEvidence() error = %v", name, err)
			continue
		}
		lane := index.Lanes[1]
		if lane.Lane != LaneProfile || lane.Outcome != tt.outcome || reasonOf(lane) != tt.reason {
			t.Errorf("%s: profile lane = %s %q, want %s %q", name, lane.Outcome, reasonOf(lane), tt.outcome, tt.reason)
		}
		// The inferred lane fails without a lock, so the conjunction fails.
		if index.ExperimentOutcome != outcomeFail {
			t.Errorf("%s: experiment outcome = %s, want fail", name, index.ExperimentOutcome)
		}
		if got := len(index.Artifacts); got != 16+tt.artifacts {
			t.Errorf("%s: %d artifacts, want %d", name, got, 16+tt.artifacts)
		}
		if tt.artifacts > 0 {
			first := index.Artifacts[16]
			if first.Kind != ArtifactProfileReport || first.Digest != Digest(tt.study.Report) ||
				*first.RepositoryObjectID != Proficiency().Commit || *first.Run != 1 {
				t.Errorf("%s: profile report artifact = %+v", name, first)
			}
		}
		if tt.artifacts == 2 {
			if last := index.Artifacts[17]; last.Kind != ArtifactProfileReviewResult || last.Digest != Digest(tt.study.Review) {
				t.Errorf("%s: profile review artifact = %+v", name, last)
			}
		}
		encoded, err := EncodeEvidenceIndex(index)
		if err != nil {
			t.Errorf("%s: EncodeEvidenceIndex() error = %v", name, err)
			continue
		}
		if decoded, err := DecodeEvidenceIndex(encoded); err != nil || decoded.EvidenceDigest != index.EvidenceDigest {
			t.Errorf("%s: DecodeEvidenceIndex() error = %v", name, err)
		}
	}
}

func TestProfileLaneJoinsTheExperimentConjunction(t *testing.T) {
	passing := map[string]keys{unitLoose: {gain: 0.3, coverage: 0.1, jaccard: 0.6}}
	input := selectionInput(t, passing, passing)
	selection, err := Select(input)
	if err != nil || selection.Lock == nil {
		t.Fatalf("Select() = %+v, %v", selection, err)
	}
	lock, err := EncodeLock(*selection.Lock)
	if err != nil {
		t.Fatal(err)
	}
	_, report := studyReport(t)
	evidence := EvidenceInput{Runs: recordedRuns(t, input), Selection: &selection, Lock: lock}

	// The inferred lane awaits the holdout, so a passing profile lane leaves
	// the experiment inconclusive and a failing one fails it.
	evidence.Profile = &ProfileStudy{Report: report, Review: encodedReview(t, passingReview(t))}
	index, err := BuildEvidence(evidence)
	if err != nil || index.ExperimentOutcome != outcomeInconclusive || index.Lanes[1].Reason != nil {
		t.Errorf("passing profile lane: outcome %s lanes %+v, %v", index.ExperimentOutcome, index.Lanes, err)
	}
	evidence.Profile = &ProfileStudy{Report: failedStudyReport(t)}
	index, err = BuildEvidence(evidence)
	if err != nil || index.ExperimentOutcome != outcomeFail {
		t.Errorf("failing profile lane: outcome %s, %v", index.ExperimentOutcome, err)
	}

	for lanes, want := range map[[2]string]string{
		{outcomePass, outcomePass}:                 outcomePass,
		{outcomePass, outcomeInconclusive}:         outcomeInconclusive,
		{outcomeInconclusive, outcomeFail}:         outcomeFail,
		{outcomeFail, outcomePass}:                 outcomeFail,
		{outcomeInconclusive, outcomeInconclusive}: outcomeInconclusive,
	} {
		if got := conjunction([]LaneOutcome{{Outcome: lanes[0]}, {Outcome: lanes[1]}}); got != want {
			t.Errorf("conjunction(%v) = %s, want %s", lanes, got, want)
		}
	}
}

func TestBuildEvidenceRejectsAnInconsistentProfileStudy(t *testing.T) {
	study, report := studyReport(t)
	review := encodedReview(t, passingReview(t))

	calibration := failedReport()
	calibration.Repository.ResolvedCommit = Proficiency().Commit
	calibrationBytes, err := Encode(calibration)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := Encode(profileReport())
	if err != nil {
		t.Fatal(err)
	}
	oneTier := study
	oneTier.Profiles = slices.Clone(study.Profiles[:4])
	oneTier.Gates = []Gate{profileGate(4)}
	oneTierBytes, err := Encode(oneTier)
	if err != nil {
		t.Fatal(err)
	}
	undisclosed := study
	undisclosed.Limitations = []string{"profile_policy_opinion"}
	undisclosedBytes, err := Encode(undisclosed)
	if err != nil {
		t.Fatal(err)
	}
	undisclosedReview := passingReview(t)
	undisclosedReview.ReportDigest = Digest(undisclosedBytes)
	otherReport := passingReview(t)
	otherReport.ReportDigest = strings.Repeat("d", 64)
	fewer := reviewOf(t, nil, 0, outcomeFail, ReasonTooFewApplicable)
	fewer.Candidates = fewer.Candidates[:2]

	tests := map[string]ProfileStudy{
		"malformed report":                      {Report: []byte("{}\n")},
		"calibration report":                    {Report: calibrationBytes},
		"report of another commit":              {Report: elsewhere, Review: review},
		"review of a failed report":             {Report: failedStudyReport(t), Review: review},
		"complete report without its review":    {Report: report},
		"report of one tier":                    {Report: oneTierBytes, Review: review},
		"report without adoption limitations":   {Report: undisclosedBytes, Review: encodedReview(t, undisclosedReview)},
		"malformed review":                      {Report: report, Review: []byte("{}\n")},
		"review of another report":              {Report: report, Review: encodedReview(t, otherReport)},
		"review of fewer candidates":            {Report: report, Review: encodedReview(t, fewer)},
		"review that is not a review at all":    {Report: report, Review: report},
		"report that is a review, not a report": {Report: review, Review: review},
	}
	for name, study := range tests {
		input := calibrationEvidence(t)
		input.Profile = &study
		if _, err := BuildEvidence(input); err == nil {
			t.Errorf("%s: BuildEvidence() succeeded", name)
		}
	}
}

func TestEvidenceIndexRejectsUnsupportedProfileLanes(t *testing.T) {
	_, report := studyReport(t)
	input := calibrationEvidence(t)
	input.Profile = &ProfileStudy{Report: report, Review: encodedReview(t, passingReview(t))}
	reviewed, err := BuildEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Profile = &ProfileStudy{Report: failedStudyReport(t)}
	unreviewed, err := BuildEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Profile = nil
	notRun, err := BuildEvidence(input)
	if err != nil {
		t.Fatal(err)
	}

	lane := func(outcome string, reason string) func(*EvidenceFields) {
		return func(f *EvidenceFields) {
			f.Lanes[1] = LaneOutcome{Lane: LaneProfile, Outcome: outcome}
			if reason != "" {
				f.Lanes[1].Reason = &reason
			}
		}
	}
	other, secondRun := GolangTools().Commit, 2
	tests := map[string]struct {
		base   EvidenceIndex
		mutate func(*EvidenceFields)
	}{
		"pass without artifacts":                     {notRun, lane(outcomePass, "")},
		"review failure without artifacts":           {notRun, lane(outcomeFail, ReasonTooFewAccepted)},
		"interruption without artifacts":             {notRun, lane(outcomeInconclusive, ReasonExternalInterruption)},
		"not run beside a report":                    {unreviewed, lane(outcomeInconclusive, ReasonLaneNotRun)},
		"pass beside an unreviewed report":           {unreviewed, lane(outcomePass, "")},
		"review failure beside an unreviewed report": {unreviewed, lane(outcomeFail, ReasonAdoptionTimeLimit)},
		"not run beside a review":                    {reviewed, lane(outcomeInconclusive, ReasonLaneNotRun)},
		"report failure beside a review":             {reviewed, lane(outcomeFail, LaneReportNotComplete)},
		"inferred reason beside a review":            {reviewed, lane(outcomeFail, ReasonNoSelectableConfiguration)},
		"holdout reason beside a review":             {reviewed, lane(outcomeInconclusive, ReasonHoldoutNotRun)},
		"review result without its report": {reviewed, func(f *EvidenceFields) {
			f.Artifacts = slices.DeleteFunc(f.Artifacts, func(a Artifact) bool { return a.Kind == ArtifactProfileReport })
		}},
		"profile report of another repository": {reviewed, func(f *EvidenceFields) {
			f.Artifacts[16].RepositoryObjectID = &other
		}},
		"second profile run":   {reviewed, func(f *EvidenceFields) { f.Artifacts[16].Run = &secondRun }},
		"profile report twice": {reviewed, func(f *EvidenceFields) { f.Artifacts[17] = f.Artifacts[16] }},
		"profile artifacts before the sidecars": {reviewed, func(f *EvidenceFields) {
			f.Artifacts = append(slices.Clone(f.Artifacts[16:]), f.Artifacts[:16]...)
		}},
		"profile artifact digest": {reviewed, func(f *EvidenceFields) { f.Artifacts[17].Digest = "x" }},
		"passing lanes beside a failed inferred lane": {reviewed, func(f *EvidenceFields) {
			f.ExperimentOutcome = outcomePass
		}},
	}
	for name, tt := range tests {
		fields := tt.base.EvidenceFields
		fields.Artifacts = slices.Clone(fields.Artifacts)
		fields.Lanes = slices.Clone(fields.Lanes)
		tt.mutate(&fields)
		if _, err := NewEvidenceIndex(fields); !errors.Is(err, ErrEncode) {
			t.Errorf("%s: NewEvidenceIndex() error = %v, want ErrEncode", name, err)
		}
	}

	// A reviewed lane may record any review outcome: the index holds digests,
	// not the review result.
	for name, mutate := range map[string]func(*EvidenceFields){
		"time limit":   lane(outcomeFail, ReasonAdoptionTimeLimit),
		"interruption": lane(outcomeInconclusive, ReasonExternalInterruption),
		"too few":      lane(outcomeFail, ReasonTooFewApplicable),
	} {
		fields := reviewed.EvidenceFields
		fields.Lanes = slices.Clone(fields.Lanes)
		mutate(&fields)
		if _, err := NewEvidenceIndex(fields); err != nil {
			t.Errorf("%s: NewEvidenceIndex() error = %v", name, err)
		}
	}
}

// FuzzDecodeProfileReview asserts that every accepted review result is
// canonical and stable: it re-encodes to exactly the decoded bytes, and those
// bytes decode to the same model.
func FuzzDecodeProfileReview(f *testing.F) {
	interrupted := reviewOf(f, []decided{reject(oneSecond)}, 2*oneSecond, OutcomeInvalid, ReasonExternalInterruption)
	interrupted.Reviewer = Reviewer{ID: "agent", Kind: ReviewerAutomatedAgent}
	fewer := reviewOf(f, nil, 0, outcomeFail, ReasonTooFewApplicable)
	fewer.Candidates = fewer.Candidates[:2]
	for _, fields := range []ProfileReviewFields{
		passingReview(f),
		interrupted,
		fewer,
		reviewOf(f, everyDecision(), 9*oneSecond, outcomeFail, ReasonTooFewAccepted),
		reviewOf(f, []decided{accept(oneSecond)}, adoptionLimit, outcomeFail, ReasonAdoptionTimeLimit),
	} {
		text := string(encodedReview(f, fields))
		for _, seed := range []string{
			text,
			strings.Replace(text, `"schema"`, `"x":1,"schema"`, 1),
			strings.Replace(text, `"kind":"human"`, `"kind":"maintainer"`, 1),
			strings.Replace(text, `"id":"tuxerrante"`, `"id":""`, 1),
			strings.Replace(text, `"origin":"profile"`, `"origin":"inferred"`, 1),
			strings.Replace(text, `"decision":"accept_at_warn"`, `"decision":"reject"`, 1),
			strings.Replace(text, `"decision":"accept_at_warn"`, `"decision":"accept"`, 1),
			strings.Replace(text, `"decision":null,"decided_at_ns":null`, `"decision":"reject","decided_at_ns":null`, 1),
			strings.Replace(text, `"decided_at_ns":1000000000`, `"decided_at_ns":-1`, 1),
			strings.Replace(text, `"elapsed_duration_ns":3000000000`, `"elapsed_duration_ns":4000000000`, 1),
			strings.Replace(text, `"outcome":"pass","reason":null`, `"outcome":"fail","reason":"too_few_accepted"`, 1),
			strings.Replace(text, `"reason":"external_interruption"`, `"reason":null`, 1),
			strings.Replace(text, `"reason":"too_few_accepted"`, `"reason":"adoption_time_limit"`, 1),
			strings.Replace(text, `"result_digest":"`, `"result_digest":"0`, 1),
			strings.Replace(text, `,"reviewer"`, `, "reviewer"`, 1),
			strings.TrimSuffix(text, "\n"),
		} {
			f.Add([]byte(seed))
		}
	}
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, data []byte) {
		review, err := DecodeProfileReview(data)
		if err != nil {
			return
		}
		again, err := EncodeProfileReview(review)
		if err != nil {
			t.Fatalf("EncodeProfileReview(decoded) error = %v", err)
		}
		if !bytes.Equal(again, data) {
			t.Fatalf("accepted review result is not canonical:\n%q\n%q", data, again)
		}
		second, err := DecodeProfileReview(again)
		if err != nil || !reflect.DeepEqual(second, review) {
			t.Fatalf("decoding the re-encoded review result changed it: %v\n%+v\n%+v", err, review, second)
		}
	})
}

// FuzzDecodeProfileEvidenceIndex asserts that every accepted evidence index
// is canonical and stable, from seeds that record each profile-lane state.
func FuzzDecodeProfileEvidenceIndex(f *testing.F) {
	var runs []RunRecord
	for _, repository := range CalibrationCorpus() {
		for number := 1; number <= runsPerRepository; number++ {
			operation, err := NewOperation(OperationFields{
				Schema: OperationSchema, ElapsedDurationNS: 1, PeakResidentBytes: 1, ProcessExitStatus: 1, ReferenceRunner: "fuzz",
			})
			if err != nil {
				f.Fatal(err)
			}
			runs = append(runs, RunRecord{Repository: repository, Run: number, Operation: operation})
		}
	}
	_, report := studyReport(f)
	for _, study := range []*ProfileStudy{
		nil,
		{Report: failedStudyReport(f)},
		{Report: report, Review: encodedReview(f, passingReview(f))},
		{Report: report, Review: encodedReview(f, reviewOf(f, everyDecision(), 9*oneSecond, outcomeFail, ReasonTooFewAccepted))},
		{Report: report, Review: encodedReview(f,
			reviewOf(f, []decided{accept(oneSecond)}, 2*oneSecond, OutcomeInvalid, ReasonExternalInterruption))},
	} {
		index, err := BuildEvidence(EvidenceInput{Runs: runs, Profile: study})
		if err != nil {
			f.Fatal(err)
		}
		encoded, err := EncodeEvidenceIndex(index)
		if err != nil {
			f.Fatal(err)
		}
		text := string(encoded)
		for _, seed := range []string{
			text,
			strings.Replace(text, `"kind":"profile_report"`, `"kind":"profile_review_result"`, 1),
			strings.Replace(text, `"kind":"profile_review_result"`, `"kind":"review_result"`, 1),
			strings.Replace(text, `{"lane":"profile","outcome":"pass","reason":null}`,
				`{"lane":"profile","outcome":"inconclusive","reason":"not_run"}`, 1),
			strings.Replace(text, `{"lane":"profile","outcome":"inconclusive","reason":"not_run"}`,
				`{"lane":"profile","outcome":"pass","reason":null}`, 1),
			strings.Replace(text, `"reason":"too_few_accepted"`, `"reason":"report_not_complete"`, 1),
			strings.Replace(text, `{"lane":"profile","outcome":"fail","reason":"report_not_complete"}`,
				`{"lane":"profile","outcome":"fail","reason":"adoption_time_limit"}`, 1),
			strings.Replace(text, `"reason":"external_interruption"`, `"reason":"holdout_not_run"`, 1),
		} {
			f.Add([]byte(seed))
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		index, err := DecodeEvidenceIndex(data)
		if err != nil {
			return
		}
		again, err := EncodeEvidenceIndex(index)
		if err != nil {
			t.Fatalf("EncodeEvidenceIndex(decoded) error = %v", err)
		}
		if !bytes.Equal(again, data) {
			t.Fatalf("accepted index is not canonical:\n%q\n%q", data, again)
		}
		second, err := DecodeEvidenceIndex(again)
		if err != nil || !reflect.DeepEqual(second, index) {
			t.Fatalf("decoding the re-encoded index changed it: %v", err)
		}
	})
}
