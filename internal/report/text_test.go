package report

import (
	"bytes"
	"errors"
	stdflag "flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tuxerrante/tacita/internal/mining"
)

var updateGolden = stdflag.Bool("update", false, "rewrite the text rendering golden files")

// decoded encodes and decodes a report, so a test renders what a reader of
// canonical bytes would hold.
func decoded(tb testing.TB, report Report) Report {
	tb.Helper()

	encoded, err := Encode(report)
	if err != nil {
		tb.Fatalf("Encode() error = %v", err)
	}
	model, err := Decode(encoded)
	if err != nil {
		tb.Fatalf("Decode() error = %v", err)
	}
	return model
}

func renderedText(tb testing.TB, report Report) string {
	tb.Helper()

	var buffer bytes.Buffer
	if err := RenderText(&buffer, report); err != nil {
		tb.Fatalf("RenderText() error = %v", err)
	}
	return buffer.String()
}

func renderedProfile(tb testing.TB, record Profile) string {
	tb.Helper()

	var buffer bytes.Buffer
	if err := RenderProfileText(&buffer, record); err != nil {
		tb.Fatalf("RenderProfileText() error = %v", err)
	}
	return buffer.String()
}

// checkGolden compares text with a committed golden file.
func checkGolden(t *testing.T, name string, got string) {
	t.Helper()

	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatalf("WriteFile(%s) error = %v", path, err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	if got != string(want) {
		t.Errorf("rendering differs from %s:\n%s", path, got)
	}
}

// failedProfileReport is a profile report that stopped on its go.mod file
// budget and records the exhausted budget.
func failedProfileReport() Report {
	report := failedReport()
	report.Kind = kindProfile
	limit, observed, outcome := int64(64), int64(65), outcomeFail
	digest := strings.Repeat("d", 64)
	report.Failure = &Failure{
		Code: "budget_profile_go_mod_files", Operation: "profile",
		Observed: &observed, Limit: &limit, DiagnosticDigest: &digest,
	}
	report.Budgets = profileBudgetRecords()
	index := slices.IndexFunc(report.Budgets, func(b Budget) bool { return b.ID == "profile_go_mod_files" })
	report.Budgets[index].Observed, report.Budgets[index].Outcome = &observed, &outcome
	report.Limitations = []string{"profile_policy_opinion"}
	return report
}

// renderedCalibration is a complete calibration below the inference floor
// with one candidate, one control, one preregistered check, and one failing
// gate, so every calibration section renders.
func renderedCalibration() Report {
	report := completeReport()
	candidate := validCandidate()
	candidate.Antecedent, candidate.Consequent = "hub\xff", "charts/kapparmor"
	candidate.ID = CandidateID("inferred", "hub\xff", "charts/kapparmor")
	candidate.WeightedConfidence, candidate.WeightedLift = 0.8, 1.25
	withCandidate(&report, candidate)
	report.Controls = []Control{{ID: "young_repository", RootEventExcluded: true, Outcome: outcomePass}}
	report.PreregisteredChecks = []PreregisteredCheck{{
		ID: "config-to-chart", Antecedent: "config", Consequent: "charts/kapparmor",
		RawOpportunity: 5, RawSupport: 4, WeightedConfidence: 0.8, WeightedLift: 1.25,
		ExcludedBy: []string{"minimum_confidence", "minimum_lift"},
	}}
	first := mining.AllConfigurations()[0].ID()
	index := slices.IndexFunc(report.Gates, func(gate Gate) bool {
		return gate.ID == "coverage" && *gate.ConfigurationID == first
	})
	report.Gates[index].Outcome = outcomeFail
	report.Gates[index].Metric = decimalValue(0.01)
	report.Gates[index].Reason = nil
	report.Limitations = []string{"linux_amd64_only", "sha1_only"}
	return report
}

func TestRenderTextProfileReport(t *testing.T) {
	checkGolden(t, "profile_report.txt", renderedText(t, decoded(t, profileReport())))
}

func TestRenderTextFailedProfileReport(t *testing.T) {
	checkGolden(t, "profile_report_failed.txt", renderedText(t, decoded(t, failedProfileReport())))
}

func TestRenderTextCalibrationReport(t *testing.T) {
	got := renderedText(t, decoded(t, renderedCalibration()))
	checkGolden(t, "calibration_report.txt", got)

	// The grid-sized sections stay bounded: one line per configuration for its
	// parameters and one for its gates, whatever the number of gate records.
	if lines := strings.Count(got, "\n"); lines > 250 {
		t.Errorf("calibration rendering holds %d lines, want a bounded presentation", lines)
	}
}

func TestRenderProfileTextRecords(t *testing.T) {
	report := decoded(t, profileReport())
	record := func(rule string) Profile {
		index := slices.IndexFunc(report.Profiles, func(p Profile) bool { return p.RuleID == rule })
		return report.Profiles[index]
	}

	violating := "profile\n" +
		"  id: " + ProfileCandidateID("go-core", "go-version-floor") + "\n" +
		"  origin: profile\n" +
		"  tier: go-core\n" +
		"  rule_id: go-version-floor\n" +
		"  profile_version: go-core/v1\n" +
		"  source_url: \"https://go.dev/ref/mod\"\n" +
		"  source_commit: (none)\n" +
		"  expectation: \"The frozen expectation of go-version-floor.\"\n" +
		"  applicable: true\n" +
		"  not_applicable_reason: (none)\n" +
		"  current_tree: exceptions\n" +
		"  checked: 2 go_mod_files\n" +
		"  exceptions: 1\n" +
		"  evidence: 2\n" +
		"    fact: module_root=\".\" go_directive=\"1.27\"\n" +
		"    exception: module_root=\"tools\" go_directive=\"1.21\"\n"
	if got := renderedProfile(t, record("go-version-floor")); got != violating {
		t.Errorf("violating record =\n%s\nwant\n%s", got, violating)
	}

	compliant := "profile\n" +
		"  id: " + ProfileCandidateID("spf13-idiomatic", "domain-over-layers") + "\n" +
		"  origin: profile\n" +
		"  tier: spf13-idiomatic\n" +
		"  rule_id: domain-over-layers\n" +
		"  profile_version: spf13-idiomatic/v1\n" +
		"  source_url: \"https://github.com/spf13/go-skills/blob/" + spf13Commit + "/go/SKILL.md\"\n" +
		"  source_commit: " + spf13Commit + "\n" +
		"  expectation: \"The frozen expectation of domain-over-layers.\"\n" +
		"  applicable: true\n" +
		"  not_applicable_reason: (none)\n" +
		"  current_tree: complies\n" +
		"  checked: 2 package_directories\n" +
		"  exceptions: 0\n" +
		"  evidence: 0\n"
	if got := renderedProfile(t, record("domain-over-layers")); got != compliant {
		t.Errorf("compliant record =\n%s\nwant\n%s", got, compliant)
	}

	sparse := profileReport()
	withoutGoMod(&sparse)
	sparse = decoded(t, sparse)
	notApplicable := "profile\n" +
		"  id: " + ProfileCandidateID("go-core", "module-topology") + "\n" +
		"  origin: profile\n" +
		"  tier: go-core\n" +
		"  rule_id: module-topology\n" +
		"  profile_version: go-core/v1\n" +
		"  source_url: \"https://go.dev/ref/mod\"\n" +
		"  source_commit: (none)\n" +
		"  expectation: \"The frozen expectation of module-topology.\"\n" +
		"  applicable: false\n" +
		"  not_applicable_reason: profile_not_applicable\n" +
		"  current_tree: (none)\n" +
		"  checked: (none)\n" +
		"  exceptions: 0\n" +
		"  evidence: 0\n"
	if got := renderedProfile(t, sparse.Profiles[1]); got != notApplicable {
		t.Errorf("not applicable record =\n%s\nwant\n%s", got, notApplicable)
	}
}

func TestRenderProfileTextRendersEveryEvidenceField(t *testing.T) {
	record := profileRecord("go-core", "no-local-replace")
	record.Complies = flag(false)
	record.Evidence = []ProfileEvidence{
		{},
		{
			ModuleRoot: bytesOf("."), ModulePath: bytesOf("example.com/m"), GoDirective: bytesOf("1.27"),
			Directory: bytesOf("internal/a"), Depth: number(2),
			Replacement: &ProfileReplacement{OldPath: "example.com/x", OldVersion: "v1.0.0", NewPath: "../x"},
			Requirement: &ProfileRequirement{Path: "example.com/y", Version: "v2.1.0"},
			Violation:   true,
		},
	}

	want := "    fact: (none)\n" +
		"    exception: module_root=\".\" module_path=\"example.com/m\" go_directive=\"1.27\" " +
		"directory=\"internal/a\" depth=2 " +
		"replacement.old_path=\"example.com/x\" replacement.old_version=\"v1.0.0\" " +
		"replacement.new_path=\"../x\" replacement.new_version=\"\" " +
		"requirement.path=\"example.com/y\" requirement.version=\"v2.1.0\"\n"
	if got := renderedProfile(t, record); !strings.HasSuffix(got, "  evidence: 2\n"+want) {
		t.Errorf("record =\n%s\nwant evidence lines\n%s", got, want)
	}
}

// TestRenderProfileTextBoundsLongEvidence pins the presentation of a record
// holding more facts than text renders: the counts stay exact, exceptions come
// before compliant facts, each group keeps canonical order, and the line that
// ends the list says how many of each were left out.
func TestRenderProfileTextBoundsLongEvidence(t *testing.T) {
	record := func(facts int, violates func(index int) bool) Profile {
		built := profileRecord("spf13-idiomatic", "max-package-depth")
		for index := range facts {
			built.Evidence = append(built.Evidence, ProfileEvidence{
				Directory: bytesOf(fmt.Sprintf("d%02d", index)),
				Violation: violates(index),
			})
			if violates(index) {
				built.Complies = flag(false)
			}
		}
		return built
	}
	rows := func(text string) []string {
		_, list, _ := strings.Cut(text, "  evidence: ")
		return strings.Split(strings.TrimSuffix(list, "\n"), "\n")[1:]
	}

	atTheBound := renderedProfile(t, record(maxRenderedFacts, func(int) bool { return true }))
	if got := rows(atTheBound); len(got) != maxRenderedFacts || strings.Contains(atTheBound, "not_rendered") {
		t.Errorf("a list at the bound renders %d rows, want all %d and no omission line:\n%s",
			len(got), maxRenderedFacts, atTheBound)
	}

	// Two exceptions sit at the end of the canonical order, behind 23 facts.
	lateExceptions := renderedProfile(t, record(25, func(index int) bool { return index >= 23 }))
	got := rows(lateExceptions)
	want := []string{`    exception: directory="d23"`, `    exception: directory="d24"`, `    fact: directory="d00"`}
	if len(got) != maxRenderedFacts+1 || !slices.Equal(got[:3], want) ||
		got[maxRenderedFacts-1] != `    fact: directory="d17"` ||
		got[maxRenderedFacts] != "    not_rendered: exceptions=0 facts=5" {
		t.Errorf("late exceptions render as\n%s", strings.Join(got, "\n"))
	}
	if !strings.Contains(lateExceptions, "  exceptions: 2\n  evidence: 25\n") {
		t.Errorf("counts are not exact:\n%s", lateExceptions)
	}

	manyExceptions := renderedProfile(t, record(30, func(index int) bool { return index < 27 }))
	got = rows(manyExceptions)
	if len(got) != maxRenderedFacts+1 || got[0] != `    exception: directory="d00"` ||
		got[maxRenderedFacts-1] != `    exception: directory="d19"` ||
		got[maxRenderedFacts] != "    not_rendered: exceptions=7 facts=3" {
		t.Errorf("many exceptions render as\n%s", strings.Join(got, "\n"))
	}
}

func TestRenderProfileTextIsTheReportsSlice(t *testing.T) {
	sparse := profileReport()
	withoutGoMod(&sparse)
	for name, report := range map[string]Report{"full": decoded(t, profileReport()), "sparse": decoded(t, sparse)} {
		full := renderedText(t, report)
		position := 0
		for _, record := range report.Profiles {
			single := "\n" + renderedProfile(t, record)
			offset := strings.Index(full[position:], single)
			if offset < 0 {
				t.Fatalf("%s: record %s is not rendered in report order:\n%s", name, record.RuleID, single)
			}
			position += offset + len(single)
		}
		if rest := full[position:]; !strings.HasPrefix(rest, "\ngates: 1\n") {
			t.Errorf("%s: text after the last profile record = %q, want the gates section", name, rest)
		}
	}
}

func TestRenderTextIsDeterministic(t *testing.T) {
	for name, report := range map[string]Report{
		"profile":     decoded(t, profileReport()),
		"failed":      decoded(t, failedProfileReport()),
		"calibration": decoded(t, renderedCalibration()),
	} {
		first, second := renderedText(t, report), renderedText(t, report)
		if first != second {
			t.Errorf("%s: two renderings differ", name)
		}
		if strings.Contains(first, "\r") || !strings.HasSuffix(first, "\n") || strings.Contains(first, "\n\n\n") {
			t.Errorf("%s: rendering does not end each line with one LF", name)
		}
	}
}

// failingWriter accepts a number of bytes, then fails every write.
type failingWriter struct {
	remaining int
	err       error
}

func (w *failingWriter) Write(data []byte) (int, error) {
	if len(data) > w.remaining {
		written := w.remaining
		w.remaining = 0
		return written, w.err
	}
	w.remaining -= len(data)
	return len(data), nil
}

func TestRenderTextReturnsTheWriteError(t *testing.T) {
	report := decoded(t, renderedCalibration())
	total := len(renderedText(t, report))
	errWrite := errors.New("write failed")
	for _, accepted := range []int{0, 1, 4096, total - 1} {
		if err := RenderText(&failingWriter{remaining: accepted, err: errWrite}, report); !errors.Is(err, errWrite) {
			t.Errorf("RenderText(writer failing after %d bytes) error = %v, want the write error", accepted, err)
		}
	}
	if err := RenderText(&failingWriter{remaining: total, err: errWrite}, report); err != nil {
		t.Errorf("RenderText(writer accepting every byte) error = %v", err)
	}

	record := profileReport().Profiles[0]
	if err := RenderProfileText(&failingWriter{err: errWrite}, record); !errors.Is(err, errWrite) {
		t.Errorf("RenderProfileText() error = %v, want the write error", err)
	}
}

// hostileValues are strings a repository can supply and their quoted form.
var hostileValues = []struct {
	name  string
	value string
	want  string
}{
	{"empty", "", `""`},
	{"plain", "internal/report", `"internal/report"`},
	{"quote and backslash", `a"b\c`, `"a\"b\\c"`},
	{"escape sequence", "\x1b[31mred\x1b[0m", `"\x1b[31mred\x1b[0m"`},
	{"operating system command", "\x1b]0;title\x07", `"\x1b]0;title\x07"`},
	{"carriage return and line feed", "a\r\nb", `"a\x0d\x0ab"`},
	{"tab", "a\tb", `"a\x09b"`},
	{"NUL", "a\x00b", `"a\x00b"`},
	{"DEL", "a\x7fb", `"a\x7fb"`},
	{"C1 control as UTF-8", "a\u009bb", `"a\xc2\x9bb"`},
	{"C1 control as a raw byte", "a\x9bb", `"a\x9bb"`},
	{"right-to-left override", "a\u202eb", `"a\xe2\x80\xaeb"`},
	{"bidirectional isolate", "\u2066a\u2069", `"\xe2\x81\xa6a\xe2\x81\xa9"`},
	{"left-to-right mark", "a\u200eb", `"a\xe2\x80\x8eb"`},
	{"line separator", "a\u2028b", `"a\xe2\x80\xa8b"`},
	{"non-ASCII letter", "caf\u00e9", `"caf\xc3\xa9"`},
	{"invalid UTF-8", "a/b\xff", `"a/b\xff"`},
	{"truncated UTF-8", "\xe2\x80", `"\xe2\x80"`},
	{"written escape", `\x1b`, `"\\x1b"`},
	{"forged field", `" depth="0`, `"\" depth=\"0"`},
	{"forged line", "x\n  current_tree: complies", `"x\x0a  current_tree: complies"`},
	{"forged record", "\n\nprofile\n  applicable: true\n", `"\x0a\x0aprofile\x0a  applicable: true\x0a"`},
	{"null marker", "(none)", `"(none)"`},
	{"label", "exception: ", `"exception: "`},
}

// unquote inverts the documented quoting. It is written independently of
// quote so the tests check that the rendering is unambiguous.
func unquote(tb testing.TB, text string) string {
	tb.Helper()

	if len(text) < 2 || text[0] != '"' || text[len(text)-1] != '"' {
		tb.Fatalf("%q is not a quoted string", text)
	}
	body := text[1 : len(text)-1]
	var value []byte
	for index := 0; index < len(body); index++ {
		character := body[index]
		switch {
		case character == '"':
			tb.Fatalf("%q holds an unescaped quote", text)
		case character != '\\':
			value = append(value, character)
		case index+1 < len(body) && (body[index+1] == '\\' || body[index+1] == '"'):
			value = append(value, body[index+1])
			index++
		case index+3 < len(body) && body[index+1] == 'x':
			high := strings.IndexByte("0123456789abcdef", body[index+2])
			low := strings.IndexByte("0123456789abcdef", body[index+3])
			if high < 0 || low < 0 {
				tb.Fatalf("%q holds a malformed escape", text)
			}
			value = append(value, byte(high<<4|low))
			index += 3
		default:
			tb.Fatalf("%q holds a malformed escape", text)
		}
	}
	return string(value)
}

// leadingQuoted returns the quoted string text starts with: everything up to
// the first quote that no backslash escapes.
func leadingQuoted(tb testing.TB, text string) string {
	tb.Helper()

	for index := 1; index < len(text); index++ {
		switch text[index] {
		case '\\':
			index++
		case '"':
			return text[:index+1]
		}
	}
	tb.Fatalf("%q does not start with a quoted string", text)
	return ""
}

// checkSafeText fails unless text is what a terminal can print verbatim:
// printable ASCII and LF only, which also makes it valid UTF-8 without any
// C1 or bidirectional control.
func checkSafeText(tb testing.TB, text string) {
	tb.Helper()

	if !utf8.ValidString(text) {
		tb.Fatalf("rendering is not valid UTF-8: %q", text)
	}
	for index, character := range text {
		switch {
		case character == '\n':
		case character < 0x20 || character == 0x7f:
			tb.Fatalf("rendering holds control byte %#x at %d: %q", character, index, text)
		case character > 0x7e:
			tb.Fatalf("rendering holds non-ASCII code point %U at %d: %q", character, index, text)
		}
	}
}

func TestQuoteEscapesHostileValues(t *testing.T) {
	seen := make(map[string]string)
	for _, test := range hostileValues {
		got := quote(test.value)
		if got != test.want {
			t.Errorf("%s: quote(%q) = %s, want %s", test.name, test.value, got, test.want)
		}
		if back := unquote(t, got); back != test.value {
			t.Errorf("%s: unquote(%s) = %q, want %q", test.name, got, back, test.value)
		}
		if other, duplicate := seen[got]; duplicate {
			t.Errorf("%s and %s render alike: %s", test.name, other, got)
		}
		seen[got] = test.name
		checkSafeText(t, got)
	}

	long := strings.Repeat("\u202e\x1b", 1<<16)
	got := quote(long)
	if len(got) != 2+4*len(long) || unquote(t, got) != long {
		t.Errorf("quote(long value) holds %d bytes, want %d that decode to the value", len(got), 2+4*len(long))
	}
}

func TestWordQuotesWhatIsNotAnIdentifier(t *testing.T) {
	for value, want := range map[string]string{
		"go-core":                  "go-core",
		"go-core/v1":               "go-core/v1",
		"profile_not_applicable":   "profile_not_applicable",
		"2.55.0":                   "2.55.0",
		strings.Repeat("a", 64):    strings.Repeat("a", 64),
		"":                         `""`,
		">=":                       `">="`,
		"weight=unit;lift=1.00":    `"weight=unit;lift=1.00"`,
		"(none)":                   `"(none)"`,
		"a b":                      `"a b"`,
		"a,b":                      `"a,b"`,
		"a:b":                      `"a:b"`,
		"pass\n  status: complete": `"pass\x0a  status: complete"`,
		"caf\u00e9":                `"caf\xc3\xa9"`,
	} {
		if got := word(value); got != want {
			t.Errorf("word(%q) = %s, want %s", value, got, want)
		}
	}
}

func TestRenderTextMarksValuesTheContractForbids(t *testing.T) {
	if got := decimalText(Decimal(math.NaN())); got != "(non-finite)" {
		t.Errorf("decimalText(NaN) = %s, want (non-finite)", got)
	}
	if got := metricText(Metric{}); got != textNone {
		t.Errorf("metricText(empty metric) = %s, want %s", got, textNone)
	}
	if got := metricText(reasonMetric("no_candidates")); got != "undefined:no_candidates" {
		t.Errorf("metricText(undefined metric) = %s, want undefined:no_candidates", got)
	}
	if got := wordList(nil); got != textNone {
		t.Errorf("wordList(nil) = %s, want %s", got, textNone)
	}
}

// hostileReport holds first or second in every string a renderer prints.
// It is not a valid report: rendering must be safe for any model. Its gates
// name two configurations that differ whatever the strings are, so the number
// of rendered lines depends on no value.
func hostileReport(first string, second string, depth int) Report {
	other := first + "\x1b" + second
	identity := bytesOf
	decimal := Decimal(depth)
	observed := int64(depth)
	record := Profile{
		ID: first, Origin: second, Tier: first, RuleID: second, ProfileVersion: first,
		SourceURL: second, SourceCommit: &first, Expectation: first, Applicable: true,
		NotApplicableReason: &second, Complies: flag(false),
		Evidence: []ProfileEvidence{
			{ModuleRoot: identity(first), ModulePath: identity(second), GoDirective: identity(first)},
			{
				Directory: identity(second), Depth: &depth, Violation: true,
				Replacement: &ProfileReplacement{
					OldPath: Bytes(first), OldVersion: Bytes(second), NewPath: Bytes(first), NewVersion: Bytes(second),
				},
				Requirement: &ProfileRequirement{Path: Bytes(first), Version: Bytes(second)},
			},
		},
	}
	return Report{
		Schema: first, Kind: second, Status: first,
		Tool: Tool{TacitaVersion: first, TacitaBinarySHA256: second, GitVersion: first, GoHelperVersion: &second},
		Repository: Repository{
			ObjectFormat: first, RootCommit: second, ResolvedCommit: first, ReachableCommits: depth,
		},
		Configurations: []Configuration{{ConfigurationID: first, DevelopmentLockDigest: &second, SizeWeight: first}},
		Budgets:        []Budget{{ID: first, Unit: second, Observed: &observed, Outcome: &first}},
		Partitions:     []Partition{{Percentile: depth, CutoffCommit: first}},
		Exclusions:     []Exclusion{{Scope: first, Reason: second}},
		Candidates: []Candidate{{
			ID: first, Origin: second, ConfigurationID: first, Antecedent: Bytes(first), Consequent: Bytes(second),
			WeightedLift: decimal,
		}},
		Baselines: []Baseline{{ID: first, Outcome: &second}, {ConfigurationID: &first, ID: second}},
		Controls:  []Control{{ConfigurationID: &first, ID: second, Outcome: first}},
		Profiles:  []Profile{record, record},
		PreregisteredChecks: []PreregisteredCheck{{
			ID: first, Antecedent: Bytes(second), Consequent: Bytes(first), ExcludedBy: []string{first, second},
		}},
		Metrics: []MetricRecord{{ConfigurationID: first}},
		Gates: []Gate{
			{ID: first, Outcome: second, Metric: Metric{Reason: &first}, Operator: second, Reason: &first},
			{ConfigurationID: &first, ID: second, Outcome: first, Metric: Metric{Value: &decimal}},
			{ConfigurationID: &other, ID: first, Outcome: second},
			{ConfigurationID: &first, ID: first, Outcome: first},
		},
		Limitations: []string{first, second},
		Failure:     &Failure{Code: first, Operation: second, Observed: &observed, DiagnosticDigest: &first},
	}
}

func TestRenderTextEscapesHostileValuesEverywhere(t *testing.T) {
	plain := renderedText(t, hostileReport("first", "second", 1))
	for _, test := range hostileValues {
		for _, pair := range [][2]string{{test.value, "second"}, {"first", test.value}, {test.value, test.value}} {
			got := renderedText(t, hostileReport(pair[0], pair[1], 1))
			checkSafeText(t, got)
			if strings.Count(got, "\n") != strings.Count(plain, "\n") {
				t.Errorf("%s: the value changed the number of rendered lines:\n%s", test.name, got)
			}
		}
	}

	// A value that is itself a rendered record stays one quoted field.
	record := profileRecord("go-core", "module-topology")
	forged := renderedProfile(t, record)
	record.Expectation = forged
	got := renderedProfile(t, record)
	if strings.Count(got, "\n") != strings.Count(forged, "\n") || strings.Count(got, "\n  applicable: ") != 1 {
		t.Errorf("a rendered record inside a value forged structure:\n%s", got)
	}
}

// FuzzRenderText asserts the rendering's safety and stability for arbitrary
// strings in every field: the output is printable ASCII and LF only, so it is
// valid UTF-8 without control bytes, terminal escapes, or bidirectional
// controls; a value never adds or removes a line; a quoted value decodes to
// exactly its bytes; a record renders alone as it does inside its report; and
// two renderings are equal.
func FuzzRenderText(f *testing.F) {
	for _, test := range hostileValues {
		f.Add(test.value, "second", 1)
		f.Add("first", test.value, -1)
	}
	f.Add(strings.Repeat("\u202e\x1b[2J", 512), strings.Repeat("\xff", 512), math.MaxInt)
	plain := renderedText(f, hostileReport("first", "second", 1))

	f.Fuzz(func(t *testing.T, first string, second string, depth int) {
		report := hostileReport(first, second, depth)
		got := renderedText(t, report)
		checkSafeText(t, got)
		if again := renderedText(t, report); again != got {
			t.Fatalf("two renderings differ:\n%s\n%s", got, again)
		}
		if strings.Count(got, "\n") != strings.Count(plain, "\n") {
			t.Fatalf("values changed the number of rendered lines:\n%s", got)
		}

		single := renderedProfile(t, report.Profiles[0])
		if strings.Count(got, "\n"+single) != len(report.Profiles) {
			t.Fatalf("report does not hold the record's own rendering:\n%s\n%s", got, single)
		}
		lines := strings.Split(single, "\n")
		for line, want := range map[int]string{6: second, 8: first} {
			_, quoted, _ := strings.Cut(lines[line], ": ")
			if back := unquote(t, quoted); back != want {
				t.Fatalf("line %q decodes to %q, want %q", lines[line], back, want)
			}
		}
		_, fact, _ := strings.Cut(lines[15], "module_root=")
		if back := unquote(t, leadingQuoted(t, fact)); back != first {
			t.Fatalf("evidence line %q decodes its module root to %q, want %q", lines[15], back, first)
		}
	})
}
