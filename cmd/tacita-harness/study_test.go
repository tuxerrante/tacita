package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tuxerrante/tacita/internal/report"
)

const minute = time.Minute

// clockBase is where a fake clock starts.
var clockBase = time.Unix(1_700_000_000, 0)

// fakeClock is a clock that moves only when a test moves it. The expireOn-th
// timer it hands out has already fired, after moving the clock to that
// timer's deadline; every other timer never fires.
type fakeClock struct {
	mu       sync.Mutex
	now      time.Duration
	timers   int
	expireOn int
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return clockBase.Add(c.now)
}

func (c *fakeClock) After(wait time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timers++
	if c.timers != c.expireOn {
		return nil
	}
	c.now += wait
	fired := make(chan time.Time, 1)
	fired <- clockBase.Add(c.now)
	return fired
}

func (c *fakeClock) set(reading time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = reading
}

// entry is one answer line and the clock reading it is entered at. An
// unterminated entry has no line terminator.
type entry struct {
	at           time.Duration
	text         string
	unterminated bool
}

func at(reading time.Duration, text string) entry { return entry{at: reading, text: text} }

// script is a reviewer: each Read delivers one entry after moving the clock
// to its reading, so the reading a decision records is the entry's. After the
// last entry the input ends at endAt, or blocks until the test ends when hang
// is set.
type script struct {
	clock   *fakeClock
	entries []entry
	endAt   time.Duration
	hang    chan struct{}
	pending []byte
}

func (s *script) Read(buffer []byte) (int, error) {
	if len(s.pending) == 0 {
		if len(s.entries) == 0 {
			if s.hang != nil {
				<-s.hang
			} else if s.endAt > 0 {
				s.clock.set(s.endAt)
			}
			return 0, io.EOF
		}
		next := s.entries[0]
		s.entries = s.entries[1:]
		s.clock.set(next.at)
		s.pending = []byte(next.text)
		if !next.unterminated {
			s.pending = append(s.pending, '\n')
		}
	}
	n := copy(buffer, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

// reviewer builds a console whose input is the scripted entries.
func reviewer(t *testing.T, clock *fakeClock, entries ...entry) (console, *script, *bytes.Buffer) {
	t.Helper()

	input := &script{clock: clock, entries: entries}
	var shown bytes.Buffer
	return console{in: input, out: &shown, clock: clock}, input, &shown
}

// hangs makes the script block once its entries are read, as a reviewer who
// stops answering does.
func (s *script) hangs(t *testing.T) {
	t.Helper()

	s.hang = make(chan struct{})
	t.Cleanup(func() { close(s.hang) })
}

// profileRule is one frozen rule and whether it needs a go.mod to apply.
type profileRule struct {
	tier  string
	id    string
	goMod bool
}

var frozenRules = []profileRule{
	{"go-core", "go-version-floor", true},
	{"go-core", "module-topology", true},
	{"go-core", "no-local-replace", true},
	{"go-core", "semantic-import-version", true},
	{"spf13-idiomatic", "domain-over-layers", false},
	{"spf13-idiomatic", "max-package-depth", false},
	{"spf13-idiomatic", "no-generic-packages", false},
	{"spf13-idiomatic", "no-heavy-test-frameworks", true},
}

// hostile is evidence text holding terminal control sequences, a line break,
// and bytes that are not UTF-8.
const hostile = "evil\x1b[2J\x1b]0;owned\x07\r\nprofile\n  id: forged\xff\xfe\u202e"

var studyLimitations = []string{
	"evidence_metadata_confidential", "human_inspected_holdout", "linux_amd64_only", "profile_policy_opinion",
	"self_attested_freeze", "sha1_only", "single_configuration_holdout", "single_reviewer", "small_review_sample",
	"timing_label_coupling",
}

func profileTool() report.Tool {
	return report.Tool{TacitaVersion: "test", TacitaBinarySHA256: strings.Repeat("a", 64), GitVersion: report.FrozenGitVersion}
}

func profileRepository(commit string) report.Repository {
	return report.Repository{
		ObjectFormat: "sha1", RootCommit: strings.Repeat("1", 40), ResolvedCommit: commit,
		ReachableCommits: 2, FirstParentEvents: 2, SingleParentEvents: 1,
	}
}

// completeReport is a complete profile report of commit with both tiers
// enabled. The go.mod rules apply when goMod is set and the package-directory
// rules when packages is, so it holds 0, 3, 5, or 8 applicable candidates.
// Every applicable record carries hostile evidence.
func completeReport(t *testing.T, commit string, goMod bool, packages bool) (report.Report, []byte) {
	t.Helper()

	built := report.Report{
		Schema: report.ReportSchema, Kind: kindProfile, Status: statusComplete,
		Tool: profileTool(), Repository: profileRepository(commit), Limitations: studyLimitations,
	}
	if goMod {
		helper := report.ProfileHelperVersion
		built.Tool.GoHelperVersion = &helper
	}
	for _, rule := range frozenRules {
		record := report.Profile{
			ID: report.ProfileCandidateID(rule.tier, rule.id), Origin: "profile", Tier: rule.tier, RuleID: rule.id,
			ProfileVersion: rule.tier + "/v1", SourceURL: "https://go.dev/ref/mod",
			Expectation: "The frozen expectation of " + rule.id + ".",
		}
		if rule.tier == "spf13-idiomatic" {
			source := "e67851cfcca008592c7c4965b8220c7cb37e2f1c"
			record.SourceCommit = &source
		}
		if (rule.goMod && goMod) || (!rule.goMod && packages) {
			complies, checked, directory := false, 1, report.Bytes(hostile)
			record.Applicable, record.Complies, record.Checked = true, &complies, &checked
			record.Evidence = []report.ProfileEvidence{{Directory: &directory, Violation: true}}
		} else {
			reason := report.ReasonProfileNotApplicable
			record.NotApplicableReason = &reason
		}
		built.Profiles = append(built.Profiles, record)
	}
	for _, spec := range report.FrozenProfileBudgets() {
		budget := report.Budget{ID: spec.ID, Unit: spec.Unit, Limit: spec.Limit}
		if !spec.Unobserved {
			observed, outcome := int64(0), outcomePass
			budget.Observed, budget.Outcome = &observed, &outcome
		}
		built.Budgets = append(built.Budgets, budget)
	}
	built.Gates = []report.Gate{report.ApplicableProfilesGate(built.Profiles)}

	return decodedReport(t, built)
}

// failedReport is a profile report of commit that stopped on a malformed
// go.mod.
func failedReport(t *testing.T, commit string) []byte {
	t.Helper()

	_, encoded := decodedReport(t, report.Report{
		Schema: report.ReportSchema, Kind: kindProfile, Status: "failed",
		Tool: profileTool(), Repository: profileRepository(commit), Limitations: studyLimitations,
		Failure: &report.Failure{Code: "malformed_profile_input", Operation: "profile"},
	})
	return encoded
}

func decodedReport(t *testing.T, built report.Report) (report.Report, []byte) {
	t.Helper()

	encoded, err := report.Encode(built)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	decoded, err := report.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	return decoded, encoded
}

// wantTerminalSafe fails unless shown holds only printable ASCII and line
// feeds, so nothing the repository controls can drive the terminal.
func wantTerminalSafe(t *testing.T, shown []byte) {
	t.Helper()

	for index, character := range shown {
		if character != '\n' && (character < 0x20 || character > 0x7e) {
			t.Fatalf("terminal output holds byte %#x at %d: %q", character, index, shown)
		}
	}
}

// decisions renders the recorded decisions as one word per candidate.
func decisions(candidates []report.ProfileReviewCandidate) string {
	words := make([]string, len(candidates))
	for index, candidate := range candidates {
		words[index] = "-"
		if candidate.Decision != nil {
			words[index] = fmt.Sprintf("%s@%s", *candidate.Decision, time.Duration(*candidate.DecidedAtNS))
		}
	}
	return strings.Join(words, " ")
}

func TestReviewOutcomes(t *testing.T) {
	const accept, reject = "accept_at_warn", "reject"
	type want struct {
		outcome   string
		reason    string
		elapsed   time.Duration
		decisions string
		presented int
		reprompts int
	}
	tests := map[string]struct {
		goMod    bool
		packages bool
		entries  []entry
		endAt    time.Duration
		hang     bool
		expireOn int
		cancel   bool
		want     want
	}{
		"pass at the third accept": {
			goMod: true, packages: true,
			entries: []entry{at(1*minute, "accept"), at(2*minute, "accept"), at(3*minute, "accept"), at(4*minute, "accept")},
			want: want{
				outcome: "pass", elapsed: 3 * minute, presented: 3,
				decisions: accept + "@1m0s " + accept + "@2m0s " + accept + "@3m0s - - - - -",
			},
		},
		"rejects then pass": {
			goMod: true, packages: true,
			entries: []entry{
				at(1*minute, "reject"), at(2*minute, "accept"), at(3*minute, "reject"),
				at(4*minute, "accept"), at(5*minute, "reject"), at(6*minute, "accept"),
			},
			want: want{
				outcome: "pass", elapsed: 6 * minute, presented: 6,
				decisions: reject + "@1m0s " + accept + "@2m0s " + reject + "@3m0s " +
					accept + "@4m0s " + reject + "@5m0s " + accept + "@6m0s - -",
			},
		},
		"pass exactly at the limit": {
			packages: true,
			entries:  []entry{at(1*minute, "accept"), at(2*minute, "accept"), at(10*minute, "accept")},
			want: want{
				outcome: "pass", elapsed: 10 * minute, presented: 3,
				decisions: accept + "@1m0s " + accept + "@2m0s " + accept + "@10m0s",
			},
		},
		"an answer after the limit is not recorded": {
			packages: true,
			entries:  []entry{at(1*minute, "accept"), at(2*minute, "accept"), at(10*minute+1, "accept")},
			want: want{
				outcome: "fail", reason: "adoption_time_limit", elapsed: 10*minute + 1, presented: 3,
				decisions: accept + "@1m0s " + accept + "@2m0s -",
			},
		},
		"the limit passes while the reviewer is silent": {
			goMod: true, packages: true,
			entries: []entry{at(1*minute, "accept")}, hang: true, expireOn: 2,
			want: want{
				outcome: "fail", reason: "adoption_time_limit", elapsed: 10 * minute, presented: 2,
				decisions: accept + "@1m0s - - - - - - -",
			},
		},
		"no candidate is presented once the limit has passed": {
			goMod: true, packages: true,
			entries: []entry{at(10*minute, "reject"), at(11*minute, "accept")},
			want: want{
				outcome: "fail", reason: "adoption_time_limit", elapsed: 10 * minute, presented: 1,
				decisions: reject + "@10m0s - - - - - - -",
			},
		},
		"every candidate decided at the limit": {
			packages: true,
			entries:  []entry{at(1*minute, "reject"), at(2*minute, "accept"), at(10*minute, "accept")},
			want: want{
				outcome: "fail", reason: "adoption_time_limit", elapsed: 10 * minute, presented: 3,
				decisions: reject + "@1m0s " + accept + "@2m0s " + accept + "@10m0s",
			},
		},
		"too few accepted": {
			packages: true,
			entries:  []entry{at(1*minute, "accept"), at(2*minute, "reject"), at(3*minute, "accept")},
			want: want{
				outcome: "fail", reason: "too_few_accepted", elapsed: 3 * minute, presented: 3,
				decisions: accept + "@1m0s " + reject + "@2m0s " + accept + "@3m0s",
			},
		},
		"the input ends": {
			goMod:   true,
			entries: []entry{at(2*minute, "accept")}, endAt: 3 * minute,
			want: want{
				outcome: "invalid", reason: "external_interruption", elapsed: 3 * minute, presented: 2,
				decisions: accept + "@2m0s - - - -",
			},
		},
		"an unterminated answer was never entered": {
			packages: true,
			entries:  []entry{at(1*minute, "accept"), at(2*minute, "accept"), {at: 3 * minute, text: "accept", unterminated: true}},
			want: want{
				outcome: "invalid", reason: "external_interruption", elapsed: 3 * minute, presented: 3,
				decisions: accept + "@1m0s " + accept + "@2m0s -",
			},
		},
		"the run is cancelled": {
			goMod: true, packages: true, cancel: true,
			entries: []entry{at(1*minute, "accept")},
			want: want{
				outcome: "invalid", reason: "external_interruption", presented: 1,
				decisions: "- - - - - - - -",
			},
		},
		"malformed answers ask again without consuming the candidate": {
			packages: true,
			entries: []entry{
				at(1*minute, ""), at(2*minute, "yes"), at(3*minute, "accept reject"), at(4*minute, strings.Repeat("accept ", 200)),
				at(5*minute, "a"), at(6*minute, "\x1b[2Jaccept"), at(7*minute, "  ACCEPT\r"), at(8*minute, "Reject"), at(9*minute, "accept"),
			},
			want: want{
				outcome: "fail", reason: "too_few_accepted", elapsed: 9 * minute, presented: 3, reprompts: 6,
				decisions: accept + "@7m0s " + reject + "@8m0s " + accept + "@9m0s",
			},
		},
		"fewer than three applicable candidates": {
			entries: []entry{at(1*minute, "accept")},
			want:    want{outcome: "fail", reason: "too_few_applicable_candidates", decisions: ""},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			commit := report.Proficiency().Commit
			decoded, encoded := completeReport(t, commit, test.goMod, test.packages)
			clock := &fakeClock{expireOn: test.expireOn}
			terminal, input, shown := reviewer(t, clock, test.entries...)
			input.endAt = test.endAt
			if test.hang {
				input.hangs(t)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if test.cancel {
				cancel()
			}
			lines := newLineInput(terminal.in)
			defer lines.close()

			result := review(ctx, terminal, lines, clockBase, decoded)

			fields := result.fields(report.Digest(encoded), commit, report.Reviewer{ID: "tester", Kind: report.ReviewerHuman})
			sealed, err := report.NewProfileReview(fields)
			if err != nil {
				t.Fatalf("NewProfileReview() error = %v for %+v", err, fields)
			}
			reason := ""
			if sealed.Reason != nil {
				reason = *sealed.Reason
			}
			got := want{
				outcome: sealed.Outcome, reason: reason, elapsed: time.Duration(sealed.ElapsedDurationNS),
				decisions: decisions(sealed.Candidates),
				presented: strings.Count(shown.String(), "\ncandidate "),
				reprompts: strings.Count(shown.String(), "unrecognized answer"),
			}
			if got != test.want {
				t.Errorf("review() = %+v, want %+v", got, test.want)
			}
			if !slices.EqualFunc(sealed.Candidates, report.ProfileReviewCandidates(decoded),
				func(decided, shown report.ProfileReviewCandidate) bool { return decided.ID == shown.ID }) {
				t.Errorf("review() candidates are not the report's in presentation order")
			}
			wantTerminalSafe(t, shown.Bytes())
		})
	}
}

func TestReviewPresentsCandidatesInTheFrozenOrderWithEscapedEvidence(t *testing.T) {
	decoded, _ := completeReport(t, report.Proficiency().Commit, true, true)
	var entries []entry
	for index := range 8 {
		entries = append(entries, at(time.Duration(index+1)*time.Second, "reject"))
	}
	terminal, _, shown := reviewer(t, &fakeClock{}, entries...)
	lines := newLineInput(terminal.in)
	defer lines.close()

	result := review(t.Context(), terminal, lines, clockBase, decoded)

	if result.interrupted || result.elapsed != 8*time.Second {
		t.Fatalf("review() = interrupted %t after %s, want eight decisions", result.interrupted, result.elapsed)
	}
	var want bytes.Buffer
	for index, record := range report.ApplicableProfiles(decoded) {
		fmt.Fprintf(&want, "\ncandidate %d of 8\n", index+1)
		if err := report.RenderProfileText(&want, record); err != nil {
			t.Fatal(err)
		}
		want.WriteString("decision: enter \"accept\" to ratify at warn, or \"reject\"\n")
	}
	if shown.String() != want.String() {
		t.Errorf("review() showed\n%s\nwant\n%s", shown.String(), want.String())
	}
	wantTerminalSafe(t, shown.Bytes())
	if !strings.Contains(shown.String(), `\x1b`) || strings.Contains(shown.String(), "\n  id: forged") {
		t.Errorf("hostile evidence is not shown escaped:\n%s", shown.String())
	}
}

// failingWriter accepts limit bytes and then fails.
type failingWriter struct{ limit int }

func (w *failingWriter) Write(data []byte) (int, error) {
	if w.limit -= len(data); w.limit < 0 {
		return 0, errors.New("terminal closed")
	}
	return len(data), nil
}

func TestReviewTreatsAnOutputFailureAsAnInterruption(t *testing.T) {
	decoded, _ := completeReport(t, report.Proficiency().Commit, true, true)
	var candidate bytes.Buffer
	if !present(&candidate, 0, 8, report.ApplicableProfiles(decoded)[0]) {
		t.Fatal("present() failed on a buffer")
	}
	// The output fails at the candidate's heading, inside its record, and at
	// the request to answer again after the candidate was shown whole.
	for _, limit := range []int{0, 30, candidate.Len()} {
		clock := &fakeClock{}
		input := &script{clock: clock, entries: []entry{at(minute, "what"), at(2*minute, "accept")}}
		terminal := console{in: input, out: &failingWriter{limit: limit}, clock: clock}
		lines := newLineInput(terminal.in)

		result := review(t.Context(), terminal, lines, clockBase, decoded)

		lines.close()
		if !result.interrupted || result.candidates[0].Decision != nil {
			t.Errorf("review(output failing after %d bytes) = %+v, want an interruption and no decision", limit, result)
		}
	}
}

// stalledWriter blocks every write until the test ends, as a full pipe whose
// reader stopped reading does.
type stalledWriter struct {
	release chan struct{}
	writes  chan struct{}
}

func (w *stalledWriter) Write(data []byte) (int, error) {
	w.writes <- struct{}{}
	<-w.release
	return len(data), nil
}

func TestBoundedWriterFailsAStalledWriteAndEveryWriteAfterIt(t *testing.T) {
	stalled := &stalledWriter{release: make(chan struct{}), writes: make(chan struct{}, 2)}
	t.Cleanup(func() { close(stalled.release) })
	out := &boundedWriter{out: stalled, wait: 10 * time.Millisecond}

	for range 2 {
		if written, err := out.Write([]byte("candidate")); written != 0 || !errors.Is(err, errOutputStalled) {
			t.Fatalf("Write() = %d, %v; want 0 and the stall", written, err)
		}
	}
	if len(stalled.writes) != 1 {
		t.Errorf("the stalled output received %d writes, want only the first", len(stalled.writes))
	}

	var shown bytes.Buffer
	passing := &boundedWriter{out: &shown, wait: time.Minute}
	if written, err := passing.Write([]byte("candidate")); written != 9 || err != nil || shown.String() != "candidate" {
		t.Errorf("Write() = %d, %v with %q; want the write passed through", written, err, shown.String())
	}
	failing := &boundedWriter{out: &failingWriter{}, wait: time.Minute}
	if _, err := failing.Write([]byte("candidate")); err == nil || errors.Is(err, errOutputStalled) {
		t.Errorf("Write() error = %v, want the output's own error", err)
	}
}

func TestRunStudyRejectsAReportTheEvidenceIndexWouldReject(t *testing.T) {
	commit := report.Proficiency().Commit
	undisclosed, _ := completeReport(t, commit, true, true)
	undisclosed.Limitations = []string{"linux_amd64_only", "profile_policy_opinion", "sha1_only"}
	_, encoded := decodedReport(t, undisclosed)
	out := outputDirectory(t)
	terminal, _, shown := reviewer(t, &fakeClock{}, at(0, "start"), at(minute, "accept"))
	request := studyFor(tacitaPrinting(t, encoded), out, commit)
	request.accepts = report.CheckProfileStudyReport

	study, _, err := runStudy(t.Context(), terminal, request)

	if study != nil || err == nil || !strings.Contains(err.Error(), "does not disclose") {
		t.Errorf("runStudy() = %+v, %v; want an error naming the missing limitation", study, err)
	}
	if strings.Contains(shown.String(), "\ncandidate ") {
		t.Errorf("a candidate was presented: %q", shown.String())
	}
}

func TestReadAnswer(t *testing.T) {
	tests := map[string]struct {
		input string
		lines []string
	}{
		"terminated lines":           {"accept\nreject\n", []string{"accept", "reject"}},
		"an unterminated last line":  {"accept\nrej", []string{"accept"}},
		"an empty line":              {"\n", []string{""}},
		"an overlong line":           {strings.Repeat("x", 3*maxAnswerBytes) + "\naccept\n", []string{"", "accept"}},
		"a line of exactly the size": {strings.Repeat("x", maxAnswerBytes-1) + "\n", []string{strings.Repeat("x", maxAnswerBytes-1)}},
		"an overlong unterminated":   {strings.Repeat("x", 3*maxAnswerBytes), nil},
		"no input":                   {"", nil},
	}
	for name, test := range tests {
		input := newLineInput(strings.NewReader(test.input))
		var lines []string
		for {
			line, event := input.next(t.Context(), nil)
			if event != inputLine {
				break
			}
			lines = append(lines, line)
		}
		if _, event := input.next(t.Context(), nil); event != inputEnded {
			t.Errorf("%s: next() after the end = %v, want the input ended", name, event)
		}
		input.close()
		if !slices.Equal(lines, test.lines) {
			t.Errorf("%s: lines = %q, want %q", name, lines, test.lines)
		}
	}
}

func TestValidateReviewer(t *testing.T) {
	for _, reviewer := range []report.Reviewer{
		{ID: "tuxerrante", Kind: report.ReviewerHuman},
		{ID: "agent 7", Kind: report.ReviewerAutomatedAgent},
	} {
		if err := validateReviewer(reviewer); err != nil {
			t.Errorf("validateReviewer(%+v) error = %v", reviewer, err)
		}
	}
	for _, reviewer := range []report.Reviewer{
		{},
		{ID: "tuxerrante"},
		{Kind: report.ReviewerHuman},
		{ID: "tuxerrante", Kind: "robot"},
		{ID: "a\x1bb", Kind: report.ReviewerHuman},
		{ID: strings.Repeat("a", 257), Kind: report.ReviewerHuman},
	} {
		var invalid *report.EncodeError
		if err := validateReviewer(reviewer); !errors.As(err, &invalid) {
			t.Errorf("validateReviewer(%+v) error = %v, want an encode error", reviewer, err)
		}
	}
}

func TestRunRejectsStudyFlagsThatDoNotDescribeAStudy(t *testing.T) {
	base := harnessArgs("/bin/true", filepath.Join(t.TempDir(), "out"))
	for name, extra := range map[string][]string{
		"no reviewer":             {"--profile-study"},
		"no reviewer kind":        {"--profile-study", "--reviewer-id", "tuxerrante"},
		"no reviewer id":          {"--profile-study", "--reviewer-kind", "human"},
		"unknown reviewer kind":   {"--profile-study", "--reviewer-id", "tuxerrante", "--reviewer-kind", "robot"},
		"reviewer without study":  {"--reviewer-id", "tuxerrante", "--reviewer-kind", "human"},
		"reviewer id alone":       {"--reviewer-id", "tuxerrante"},
		"control bytes in the id": {"--profile-study", "--reviewer-id", "a\x07b", "--reviewer-kind", "human"},
	} {
		_, err := run(t.Context(), append(slices.Clone(base), extra...), console{})
		if err == nil || !strings.Contains(err.Error(), "usage: tacita-harness") {
			t.Errorf("%s: run() error = %v, want usage", name, err)
		}
	}
}

// studyFor is a study request on a prepared tacita.
func studyFor(tacita string, out string, revision string) studyRequest {
	return studyRequest{
		tacita: tacita, runner: "test runner", out: out, name: studyName,
		repository: "/corpus/proficiency.git", revision: revision,
		reviewer: report.Reviewer{ID: "tester", Kind: report.ReviewerAutomatedAgent},
	}
}

// outputDirectory is a new empty directory for one study's artifacts.
func outputDirectory(t *testing.T) string {
	t.Helper()

	out := filepath.Join(t.TempDir(), "out")
	if err := os.Mkdir(out, 0o750); err != nil {
		t.Fatal(err)
	}
	return out
}

func fileNames(t *testing.T, directory string) []string {
	t.Helper()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for index, entry := range entries {
		names[index] = entry.Name()
	}
	return names
}

func readFile(t *testing.T, directory string, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(directory, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// tacitaPrinting is a fake tacita whose profile command prints content.
func tacitaPrinting(t *testing.T, content []byte) string {
	t.Helper()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	return fakeTacita(t, dir, `[ "$1 $2 $4 $5 $6 $7" = "profile --revision --tier go-core --tier spf13-idiomatic" ] || exit 9
cat "`+dir+`/profile.json"`)
}

func TestRunStudyWritesTheReviewedStudy(t *testing.T) {
	commit := report.Proficiency().Commit
	decoded, encoded := completeReport(t, commit, true, true)
	tacita := tacitaPrinting(t, encoded)
	accepts := []entry{
		at(0, "ready?"), at(0, "start"), at(1*minute, "accept"), at(2*minute, "reject"), at(3*minute, "accept"), at(4*minute, "accept"),
	}

	var reviews [][]byte
	for range 2 {
		out := outputDirectory(t)
		terminal, _, shown := reviewer(t, &fakeClock{}, accepts...)

		study, summary, err := runStudy(t.Context(), terminal, studyFor(tacita, out, commit))
		if err != nil {
			t.Fatalf("runStudy() error = %v", err)
		}
		want := []string{"proficiency.profile.operation.json", "proficiency.profile.report.json", "proficiency.profile.review-result.json"}
		if names := fileNames(t, out); !slices.Equal(names, want) {
			t.Errorf("artifacts = %v, want %v", names, want)
		}
		if !bytes.Equal(study.Report, encoded) || !bytes.Equal(readFile(t, out, want[1]), encoded) {
			t.Error("the recorded profile report is not the bytes the profile run wrote")
		}
		if !bytes.Equal(study.Review, readFile(t, out, want[2])) {
			t.Error("the recorded review result is not the written artifact")
		}
		review, err := report.DecodeProfileReview(study.Review)
		if err != nil {
			t.Fatalf("DecodeProfileReview() error = %v", err)
		}
		if review.Outcome != "pass" || review.Reason != nil || review.ElapsedDurationNS != int64(4*minute) ||
			review.ReportDigest != report.Digest(encoded) || review.RepositoryObjectID != commit ||
			review.Reviewer != (report.Reviewer{ID: "tester", Kind: "automated_agent"}) ||
			len(review.Candidates) != len(report.ApplicableProfiles(decoded)) {
			t.Errorf("review result = %+v", review)
		}
		operation, err := report.DecodeOperation(readFile(t, out, want[0]))
		if err != nil || operation.ReportDigest == nil || *operation.ReportDigest != report.Digest(encoded) ||
			operation.ProcessExitStatus != 0 || operation.ReferenceRunner != "test runner" {
			t.Errorf("sidecar = %+v, %v", operation, err)
		}
		if !strings.Contains(summary, "proficiency.profile: exit 0") || !strings.HasSuffix(summary, "profile study pass after 4m0s\n") {
			t.Errorf("summary = %q", summary)
		}
		if strings.Count(shown.String(), "profile study ready") != 2 || !strings.HasSuffix(shown.String(), "profile study pass after 4m0s\n") {
			t.Errorf("terminal output = %q", shown.String())
		}
		wantTerminalSafe(t, shown.Bytes())
		reviews = append(reviews, study.Review)
	}
	if !bytes.Equal(reviews[0], reviews[1]) {
		t.Errorf("two studies with the same report, answers, and clock wrote different review results:\n%s\n%s", reviews[0], reviews[1])
	}
}

func TestRunStudyStopsWithoutAReviewOnAFailedReport(t *testing.T) {
	commit := report.Proficiency().Commit
	encoded := failedReport(t, commit)
	out := outputDirectory(t)
	terminal, input, shown := reviewer(t, &fakeClock{}, at(0, "start"), at(minute, "accept"))

	study, summary, err := runStudy(t.Context(), terminal, studyFor(tacitaPrinting(t, encoded), out, commit))

	if err != nil || study == nil || !bytes.Equal(study.Report, encoded) || study.Review != nil {
		t.Fatalf("runStudy(failed report) = %+v, %v; want the report and no review", study, err)
	}
	want := []string{"proficiency.profile.operation.json", "proficiency.profile.report.json"}
	if names := fileNames(t, out); !slices.Equal(names, want) {
		t.Errorf("artifacts = %v, want %v", names, want)
	}
	if strings.Contains(shown.String(), "\ncandidate ") || len(input.entries) != 1 || !strings.Contains(summary, "not complete") {
		t.Errorf("a failed report was reviewed: output %q, %d answers left, summary %q", shown.String(), len(input.entries), summary)
	}
}

func TestRunStudyRecordsTooFewApplicableCandidatesWithoutPresentingAny(t *testing.T) {
	commit := report.Proficiency().Commit
	_, encoded := completeReport(t, commit, false, false)
	out := outputDirectory(t)
	terminal, _, shown := reviewer(t, &fakeClock{}, at(0, "start"), at(minute, "accept"))

	study, _, err := runStudy(t.Context(), terminal, studyFor(tacitaPrinting(t, encoded), out, commit))
	if err != nil {
		t.Fatalf("runStudy() error = %v", err)
	}
	review, err := report.DecodeProfileReview(study.Review)
	if err != nil {
		t.Fatalf("DecodeProfileReview() error = %v", err)
	}
	if review.Outcome != "fail" || *review.Reason != report.ReasonTooFewApplicable || len(review.Candidates) != 0 {
		t.Errorf("review result = %+v", review)
	}
	if strings.Contains(shown.String(), "\ncandidate ") {
		t.Errorf("a candidate was presented: %q", shown.String())
	}
}

func TestRunStudyFailsWithoutAUsableReport(t *testing.T) {
	commit := report.Proficiency().Commit
	_, other := completeReport(t, report.GoStarter().Commit, true, true)
	dir := t.TempDir()
	failedReports(t, dir)
	calibration, err := os.ReadFile(filepath.Join(dir, commit+".json"))
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		tacita string
		want   string
		files  []string
	}{
		"no report": {
			fakeTacita(t, t.TempDir(), "echo refused >&2; exit 1"), "wrote no report, exit status 1",
			[]string{"proficiency.profile.operation.json", "proficiency.profile.stderr.txt"},
		},
		"bytes that are not a report": {
			tacitaPrinting(t, []byte("{}\n")), "decoding the profile report",
			[]string{"proficiency.profile.operation.json", "proficiency.profile.report.json"},
		},
		"a report of another commit": {
			tacitaPrinting(t, other), "want a profile report of " + commit,
			[]string{"proficiency.profile.operation.json", "proficiency.profile.report.json"},
		},
		"a calibration report": {
			tacitaPrinting(t, calibration), "wrote a calibration report",
			[]string{"proficiency.profile.operation.json", "proficiency.profile.report.json"},
		},
	}
	for name, test := range tests {
		out := outputDirectory(t)
		terminal, _, shown := reviewer(t, &fakeClock{}, at(0, "start"), at(minute, "accept"))

		study, _, err := runStudy(t.Context(), terminal, studyFor(test.tacita, out, commit))

		if study != nil || err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: runStudy() = %+v, %v; want an error holding %q", name, study, err, test.want)
		}
		if names := fileNames(t, out); !slices.Equal(names, test.files) {
			t.Errorf("%s: artifacts = %v, want %v", name, names, test.files)
		}
		if strings.Contains(shown.String(), "\ncandidate ") {
			t.Errorf("%s: a candidate was presented: %q", name, shown.String())
		}
	}

	out := outputDirectory(t)
	terminal, _, _ := reviewer(t, &fakeClock{}, at(0, "start"))
	if _, _, err := runStudy(t.Context(), terminal, studyFor(filepath.Join(t.TempDir(), "missing"), out, commit)); err == nil ||
		!strings.Contains(err.Error(), "starting") {
		t.Errorf("runStudy(missing binary) error = %v", err)
	}
}

func TestRunStudyDoesNotStartWithoutTheReviewer(t *testing.T) {
	commit := report.Proficiency().Commit
	_, encoded := completeReport(t, commit, true, true)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	tests := map[string]struct {
		ctx     context.Context
		entries []entry
		out     io.Writer
	}{
		"the input ends":       {ctx: t.Context(), entries: []entry{at(0, "accept"), at(0, "begin")}},
		"the run is cancelled": {ctx: cancelled, entries: []entry{at(0, "start")}},
		"the output fails":     {ctx: t.Context(), entries: []entry{at(0, "start")}, out: &failingWriter{}},
	}
	for name, test := range tests {
		out := outputDirectory(t)
		terminal, _, _ := reviewer(t, &fakeClock{}, test.entries...)
		if test.out != nil {
			terminal.out = test.out
		}

		study, summary, err := runStudy(test.ctx, terminal, studyFor(tacitaPrinting(t, encoded), out, commit))

		if study != nil || summary != "" || err == nil || !strings.Contains(err.Error(), "profile study not started") {
			t.Errorf("%s: runStudy() = %+v, %q, %v; want the study not started", name, study, summary, err)
		}
		if names := fileNames(t, out); len(names) != 0 {
			t.Errorf("%s: a study that did not start wrote %v", name, names)
		}
	}
}

// studyHarness prepares a fake tacita that answers calibration with failed
// reports and the profile command with profile, and returns the harness
// arguments of a study run and its output directory.
func studyHarness(t *testing.T, profile []byte) ([]string, string) {
	t.Helper()

	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skipf("SKIPPED, not passed: the harness runs only on linux/amd64, not %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	dir := t.TempDir()
	failedReports(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), profile, 0o600); err != nil {
		t.Fatal(err)
	}
	tacita := fakeTacita(t, dir, `if [ "$1" = profile ]; then cat "`+dir+`/profile.json"; else cat "`+dir+`/$3.json"; fi`)
	out := filepath.Join(dir, "out")

	return append(harnessArgs(tacita, out), "--profile-study", "--reviewer-id", "tester", "--reviewer-kind", "human"), out
}

func evidenceIndex(t *testing.T, out string) report.EvidenceIndex {
	t.Helper()

	index, err := report.DecodeEvidenceIndex(readFile(t, out, "evidence.json"))
	if err != nil {
		t.Fatalf("DecodeEvidenceIndex() error = %v", err)
	}
	return index
}

func artifactKinds(index report.EvidenceIndex) map[string]int {
	kinds := make(map[string]int)
	for _, artifact := range index.Artifacts {
		kinds[artifact.Kind]++
	}
	return kinds
}

func TestHarnessRecordsTheProfileStudyInTheEvidenceIndex(t *testing.T) {
	commit := report.Proficiency().Commit
	_, complete := completeReport(t, commit, true, true)
	tests := map[string]struct {
		profile []byte
		answers string
		lane    report.LaneOutcome
		kinds   map[string]int
		code    int
		stderr  string
	}{
		"pass": {
			profile: complete, answers: "start\naccept\nreject\naccept\naccept\n",
			lane:  report.LaneOutcome{Lane: "profile", Outcome: "pass"},
			kinds: map[string]int{"profile_report": 1, "profile_review_result": 1},
		},
		"too few accepted": {
			profile: complete, answers: "start\n" + strings.Repeat("reject\n", 8),
			lane:  report.LaneOutcome{Lane: "profile", Outcome: "fail", Reason: new("too_few_accepted")},
			kinds: map[string]int{"profile_report": 1, "profile_review_result": 1},
		},
		"interrupted": {
			profile: complete, answers: "start\naccept\n",
			lane:  report.LaneOutcome{Lane: "profile", Outcome: "inconclusive", Reason: new("external_interruption")},
			kinds: map[string]int{"profile_report": 1, "profile_review_result": 1},
		},
		"failed report": {
			profile: failedReport(t, commit), answers: "start\naccept\n",
			lane:  report.LaneOutcome{Lane: "profile", Outcome: "fail", Reason: new("report_not_complete")},
			kinds: map[string]int{"profile_report": 1},
		},
		"not started": {
			profile: complete, answers: "",
			lane:  report.LaneOutcome{Lane: "profile", Outcome: "inconclusive", Reason: new("not_run")},
			kinds: map[string]int{}, code: 1, stderr: "profile study not started",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			args, out := studyHarness(t, test.profile)

			var stdout, stderr bytes.Buffer
			code := realMain(args, strings.NewReader(test.answers), &stdout, &stderr)

			if code != test.code || !strings.Contains(stderr.String(), test.stderr) || (test.stderr == "") != (stderr.Len() == 0) {
				t.Fatalf("realMain() = %d, stderr %q; want %d and %q", code, stderr.String(), test.code, test.stderr)
			}
			index := evidenceIndex(t, out)
			lane := index.Lanes[1]
			if lane.Lane != test.lane.Lane || lane.Outcome != test.lane.Outcome || (lane.Reason == nil) != (test.lane.Reason == nil) ||
				(lane.Reason != nil && *lane.Reason != *test.lane.Reason) {
				t.Errorf("profile lane = %+v, want %+v", lane, test.lane)
			}
			kinds := artifactKinds(index)
			if kinds["operational_sidecar"] != 8 || kinds["analytical_report"] != 8 ||
				kinds["profile_report"] != test.kinds["profile_report"] ||
				kinds["profile_review_result"] != test.kinds["profile_review_result"] {
				t.Errorf("artifacts = %v, want eight runs and %v", kinds, test.kinds)
			}
			for _, artifact := range index.Artifacts {
				var written []byte
				switch artifact.Kind {
				case "profile_report":
					written = readFile(t, out, "proficiency.profile.report.json")
				case "profile_review_result":
					written = readFile(t, out, "proficiency.profile.review-result.json")
				default:
					continue
				}
				if artifact.Digest != report.Digest(written) || *artifact.RepositoryObjectID != commit || *artifact.Run != 1 {
					t.Errorf("artifact %+v does not name the written %s", artifact, artifact.Kind)
				}
			}
			wantLane := "profile lane " + test.lane.Outcome
			if !strings.Contains(stdout.String(), wantLane) || !strings.Contains(stdout.String(), "inferred lane fail") {
				t.Errorf("summary = %q, want %q", stdout.String(), wantLane)
			}
			wantTerminalSafe(t, stdout.Bytes())
		})
	}
}

func TestHarnessWithAStudyRefusesANonEmptyOutputDirectory(t *testing.T) {
	_, complete := completeReport(t, report.Proficiency().Commit, true, true)
	args, out := studyHarness(t, complete)
	if err := os.Mkdir(out, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "proficiency.profile.review-result.json"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := realMain(args, strings.NewReader("start\naccept\naccept\naccept\n"), &stdout, &stderr)

	if code != 1 || !strings.Contains(stderr.String(), "not empty") || stdout.Len() != 0 {
		t.Errorf("realMain(non-empty out) = %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if names := fileNames(t, out); !slices.Equal(names, []string{"proficiency.profile.review-result.json"}) {
		t.Errorf("the refused run changed the directory: %v", names)
	}
}

// builtTacita is the directory realTacita built into, removed by TestMain.
var builtTacita string

// realTacita builds the tacita command once per test binary and returns its
// path.
var realTacita = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "tacita-harness-test")
	if err != nil {
		return "", err
	}
	builtTacita = dir
	binary := filepath.Join(dir, "tacita")
	cmd := exec.CommandContext(context.Background(), "go", "build", "-buildvcs=false", "-o", binary, "../tacita")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("building tacita: %w\n%s", err, output)
	}
	return binary, nil
})

func TestMain(m *testing.M) {
	code := m.Run()
	if builtTacita != "" {
		_ = os.RemoveAll(builtTacita)
	}
	os.Exit(code)
}

func requireRealTacita(t *testing.T) string {
	t.Helper()

	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skipf("SKIPPED, not passed: tacita profile runs only on linux/amd64, not %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	binary, err := realTacita()
	if err != nil {
		t.Fatal(err)
	}
	return binary
}

// requireFrozenGo skips a test whose repository holds a go.mod unless the Go
// command on PATH is the frozen helper toolchain, without which the profile
// run writes a failed report.
func requireFrozenGo(t *testing.T) {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "go", "env", "GOVERSION")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env GOVERSION: %v", err)
	}
	if observed := strings.TrimSpace(string(output)); observed != report.ProfileHelperVersion {
		t.Skipf("SKIPPED, not passed: the Go helper is %s and the frozen helper is %s", observed, report.ProfileHelperVersion)
	}
}

func git(t *testing.T, stdin string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Env = []string{
		"HOME=" + t.TempDir(), "PATH=" + os.Getenv("PATH"), "LC_ALL=C", "TZ=UTC",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
	}
	cmd.Stdin = strings.NewReader(stdin)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// newTree builds a bare repository whose single commit holds files, keyed by
// path, and returns its path and the commit.
func newTree(t *testing.T, files map[string]string) (string, string) {
	t.Helper()

	repository := filepath.Join(t.TempDir(), "tree")
	git(t, "", "init", "--quiet", "--bare", "--object-format=sha1", repository)

	var stream strings.Builder
	stream.WriteString("commit refs/heads/main\n")
	stream.WriteString("committer Tacita Test <tacita@example.invalid> 1700000000 +0000\n")
	stream.WriteString("data 4\ntree\n")
	for _, path := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(&stream, "M 100644 inline %s\ndata %d\n%s\n", path, len(files[path]), files[path])
	}
	stream.WriteString("\n")
	git(t, stream.String(), "-C", repository, "fast-import", "--quiet")

	return repository, git(t, "", "-C", repository, "rev-parse", "refs/heads/main")
}

func TestStudyOnTemporaryRepositories(t *testing.T) {
	const module = "module example.com/m\n\ngo 1.27\n"
	tests := map[string]struct {
		files     map[string]string
		frozenGo  bool
		entries   []entry
		outcome   string
		reason    string
		elapsed   time.Duration
		presented int
		// candidates is how many applicable candidates the review lists, or
		// -1 when the report is not complete and nothing is reviewed.
		candidates int
	}{
		"a module passes at the third accept": {
			files:    map[string]string{"go.mod": module, "main.go": "package main\n", "internal/store/store.go": "package store\n"},
			frozenGo: true,
			entries:  []entry{at(0, "start"), at(1*minute, "accept"), at(2*minute, "reject"), at(3*minute, "accept"), at(4*minute, "accept")},
			outcome:  "pass", elapsed: 4 * minute, presented: 4, candidates: 8,
		},
		"packages without a module leave three candidates": {
			files:   map[string]string{"main.go": "package main\n", "ev\x1b[2Jil/utils/helpers.go": "package utils\n"},
			entries: []entry{at(0, "start"), at(1*minute, "accept"), at(2*minute, "nope"), at(3*minute, "reject"), at(4*minute, "accept")},
			outcome: "fail", reason: "too_few_accepted", elapsed: 4 * minute, presented: 3, candidates: 3,
		},
		"the reviewer runs out of time": {
			files:   map[string]string{"main.go": "package main\n"},
			entries: []entry{at(0, "start"), at(9*minute, "accept"), at(11*minute, "accept")},
			outcome: "fail", reason: "adoption_time_limit", elapsed: 11 * minute, presented: 2, candidates: 3,
		},
		"the input ends during the review": {
			files:   map[string]string{"main.go": "package main\n"},
			entries: []entry{at(0, "start"), at(1*minute, "accept")},
			outcome: "invalid", reason: "external_interruption", elapsed: 1 * minute, presented: 2, candidates: 3,
		},
		"no Go input leaves too few candidates": {
			files:   map[string]string{"README.md": "# nothing\n"},
			entries: []entry{at(0, "start"), at(1*minute, "accept")},
			outcome: "fail", reason: "too_few_applicable_candidates",
		},
		"a malformed go.mod fails the report": {
			files:    map[string]string{"go.mod": "module\n", "main.go": "package main\n"},
			frozenGo: true,
			entries:  []entry{at(0, "start"), at(1*minute, "accept")}, candidates: -1,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			tacita := requireRealTacita(t)
			if test.frozenGo {
				requireFrozenGo(t)
			}
			repository, tip := newTree(t, test.files)

			var written [2]map[string][]byte
			for round := range written {
				out := outputDirectory(t)
				terminal, _, shown := reviewer(t, &fakeClock{}, test.entries...)
				request := studyFor(tacita, out, tip)
				request.repository = repository

				study, _, err := runStudy(t.Context(), terminal, request)
				if err != nil {
					t.Fatalf("runStudy() error = %v\n%s", err, shown.String())
				}
				wantTerminalSafe(t, shown.Bytes())
				if got := strings.Count(shown.String(), "\ncandidate "); got != test.presented {
					t.Errorf("%d candidates presented, want %d:\n%s", got, test.presented, shown.String())
				}
				decoded, err := report.Decode(study.Report)
				if err != nil {
					t.Fatalf("Decode() error = %v", err)
				}
				written[round] = map[string][]byte{"report": study.Report, "review": study.Review}
				if !bytes.Equal(readFile(t, out, "proficiency.profile.report.json"), study.Report) {
					t.Error("the written profile report is not the recorded one")
				}
				operation, err := report.DecodeOperation(readFile(t, out, "proficiency.profile.operation.json"))
				if err != nil || operation.ReportDigest == nil || *operation.ReportDigest != report.Digest(study.Report) ||
					operation.ProcessExitStatus != 0 || operation.PeakResidentBytes <= 0 {
					t.Errorf("sidecar = %+v, %v", operation, err)
				}

				if test.candidates < 0 {
					if decoded.Status != "failed" || study.Review != nil {
						t.Errorf("report %s with review %q, want a failed report and no review", decoded.Status, study.Review)
					}
					if _, err := os.Stat(filepath.Join(out, "proficiency.profile.review-result.json")); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("a review result was written for a failed report: %v", err)
					}
					continue
				}
				if !bytes.Equal(readFile(t, out, "proficiency.profile.review-result.json"), study.Review) {
					t.Error("the written review result is not the recorded one")
				}
				review, err := report.DecodeProfileReview(study.Review)
				if err != nil {
					t.Fatalf("DecodeProfileReview() error = %v", err)
				}
				reason := ""
				if review.Reason != nil {
					reason = *review.Reason
				}
				if review.Outcome != test.outcome || reason != test.reason || time.Duration(review.ElapsedDurationNS) != test.elapsed ||
					len(review.Candidates) != test.candidates || review.ReportDigest != report.Digest(study.Report) ||
					review.RepositoryObjectID != tip {
					t.Errorf("review result = %+v, want %s %q after %s with %d candidates",
						review, test.outcome, test.reason, test.elapsed, test.candidates)
				}
				if !slices.EqualFunc(review.Candidates, report.ProfileReviewCandidates(decoded),
					func(decided, shown report.ProfileReviewCandidate) bool { return decided.ID == shown.ID }) {
					t.Error("the review result does not list the report's applicable candidates in presentation order")
				}
			}
			for kind, first := range written[0] {
				if !bytes.Equal(first, written[1][kind]) {
					t.Errorf("two studies of one commit with the same answers and clock wrote different %s bytes", kind)
				}
			}
		})
	}
}

func TestStudyOnAnUnresolvableRevisionRecordsNoReport(t *testing.T) {
	tacita := requireRealTacita(t)
	repository, _ := newTree(t, map[string]string{"main.go": "package main\n"})
	out := outputDirectory(t)
	terminal, _, shown := reviewer(t, &fakeClock{}, at(0, "start"), at(minute, "accept"))
	request := studyFor(tacita, out, strings.Repeat("0", 39)+"1")
	request.repository = repository

	study, _, err := runStudy(t.Context(), terminal, request)

	if study != nil || err == nil || !strings.Contains(err.Error(), "wrote no report, exit status 1") {
		t.Errorf("runStudy(unresolvable revision) = %+v, %v", study, err)
	}
	want := []string{"proficiency.profile.operation.json", "proficiency.profile.stderr.txt"}
	if names := fileNames(t, out); !slices.Equal(names, want) {
		t.Errorf("artifacts = %v, want %v", names, want)
	}
	if strings.Contains(shown.String(), "\ncandidate ") {
		t.Errorf("a candidate was presented: %q", shown.String())
	}
}
