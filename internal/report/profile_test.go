package report

import (
	"bytes"
	"cmp"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tuxerrante/tacita/internal/mining"
)

const (
	spf13Commit = "e67851cfcca008592c7c4965b8220c7cb37e2f1c"
	// calibrationFixtureDigest is the SHA-256 of the complete calibration
	// fixture's canonical bytes as the report contract encodes them without
	// any profile record.
	calibrationFixtureDigest = "4e5cfb2e30b28becd86b627ed3843d5a6f4c3b2927c761a9d9e505244f226359"
)

func bytesOf(value string) *Bytes {
	identity := Bytes(value)
	return &identity
}

func flag(value bool) *bool { return &value }

func number(value int) *int { return &value }

// profileRecord is a compliant, applicable record of one frozen rule with no
// evidence.
func profileRecord(tier string, rule string) Profile {
	record := Profile{
		ID:             ProfileCandidateID(tier, rule),
		Origin:         "profile",
		Tier:           tier,
		RuleID:         rule,
		ProfileVersion: tier + "/v1",
		SourceURL:      "https://go.dev/ref/mod",
		Expectation:    "The frozen expectation of " + rule + ".",
		Applicable:     true,
		Complies:       flag(true),
		Checked:        number(2),
	}
	if tier == "spf13-idiomatic" {
		commit := spf13Commit
		record.SourceCommit = &commit
		record.SourceURL = "https://github.com/spf13/go-skills/blob/" + commit + "/go/SKILL.md"
	}
	return record
}

// profileGate is the profile-wide gate decided on applicable records.
func profileGate(applicable int) Gate {
	gate := Gate{
		ID: "applicable_profile_candidates", Outcome: outcomeFail,
		Metric: decimalValue(float64(applicable)), Operator: ">=", Threshold: 3,
	}
	if applicable >= 3 {
		gate.Outcome = outcomePass
	}
	return gate
}

func TestApplicableProfilesGateMatchesTheFrozenRequirement(t *testing.T) {
	for applicable := range 5 {
		records := make([]Profile, 5)
		for index := range applicable {
			records[index].Applicable = true
		}
		if got, want := ApplicableProfilesGate(records), profileGate(applicable); !reflect.DeepEqual(got, want) {
			t.Errorf("ApplicableProfilesGate(%d applicable) = %+v, want %+v", applicable, got, want)
		}
	}
}

// profileBudgetRecords is the profile budget table with a zero observation
// where one is recorded.
func profileBudgetRecords() []Budget {
	var records []Budget
	for _, spec := range FrozenProfileBudgets() {
		record := Budget{ID: spec.ID, Unit: spec.Unit, Limit: spec.Limit}
		if !spec.Unobserved {
			observed, outcome := int64(0), outcomePass
			record.Observed, record.Outcome = &observed, &outcome
		}
		records = append(records, record)
	}
	return records
}

// profileReport is a complete profile report of both tiers on a tree with one
// module: every rule applies, and four records carry evidence, one of them a
// non-UTF-8 package directory.
func profileReport() Report {
	report := failedReport()
	report.Kind = kindProfile
	report.Status = statusComplete
	report.Failure = nil
	helper := ProfileHelperVersion
	report.Tool.GoHelperVersion = &helper
	for _, tier := range profileCatalog {
		for _, rule := range tier.rules {
			report.Profiles = append(report.Profiles, profileRecord(tier.id, rule.id))
		}
	}
	record := func(rule string) *Profile {
		index := slices.IndexFunc(report.Profiles, func(p Profile) bool { return p.RuleID == rule })
		return &report.Profiles[index]
	}
	record("go-version-floor").Complies = flag(false)
	record("go-version-floor").Evidence = []ProfileEvidence{
		{ModuleRoot: bytesOf("."), GoDirective: bytesOf("1.27")},
		{ModuleRoot: bytesOf("tools"), GoDirective: bytesOf("1.21"), Violation: true},
	}
	record("module-topology").Evidence = []ProfileEvidence{
		{ModuleRoot: bytesOf("."), ModulePath: bytesOf("example.com/m")},
		{ModuleRoot: bytesOf("tools"), ModulePath: bytesOf("example.com/m/tools")},
	}
	record("no-local-replace").Complies = flag(false)
	record("no-local-replace").Evidence = []ProfileEvidence{{
		ModuleRoot:  bytesOf("."),
		Replacement: &ProfileReplacement{OldPath: "example.com/x", NewPath: "../x"},
		Violation:   true,
	}}
	record("max-package-depth").Complies = flag(false)
	record("max-package-depth").Evidence = []ProfileEvidence{
		{ModuleRoot: bytesOf("."), Directory: bytesOf("a/b\xff"), Depth: number(2), Violation: true},
	}
	record("no-heavy-test-frameworks").Complies = flag(false)
	record("no-heavy-test-frameworks").Evidence = []ProfileEvidence{{
		ModuleRoot:  bytesOf("."),
		Requirement: &ProfileRequirement{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
		Violation:   true,
	}}
	report.Budgets = profileBudgetRecords()
	report.Gates = []Gate{profileGate(len(report.Profiles))}
	report.Limitations = []string{"profile_policy_opinion"}
	return report
}

// withoutGoMod turns a profile report into one of a tree without a go.mod:
// the helper never ran and only the package-directory rules apply.
func withoutGoMod(report *Report) {
	report.Tool.GoHelperVersion = nil
	applicable := 0
	for index := range report.Profiles {
		record := &report.Profiles[index]
		if _, rule, _, _ := catalogRule(record.Tier, record.RuleID); rule.basis != basisGoMod {
			applicable++
			continue
		}
		reason := ReasonProfileNotApplicable
		record.Applicable, record.NotApplicableReason, record.Complies, record.Checked, record.Evidence = false, &reason, nil, nil, nil
	}
	report.Gates = []Gate{profileGate(applicable)}
}

func TestProfileIdentitiesMatchTheWorkedVectors(t *testing.T) {
	if got, want := ProfileCandidateID("go-core", "module-topology"),
		"cea6bdcca635504699b3d5f0a75df225967cc7993d22bc9d692f1124b6c2012d"; got != want {
		t.Errorf("ProfileCandidateID() = %s, want %s", got, want)
	}
	if got, want := ProfileReviewHash("0123456789abcdef0123456789abcdef01234567", "go-core", "module-topology"),
		"39fdf3dae940aa7273c04f5897c363885964180eebe32b1fe0ee653e1252d2f2"; got != want {
		t.Errorf("ProfileReviewHash() = %s, want %s", got, want)
	}
}

func TestProfileReportEncodesCanonically(t *testing.T) {
	report := profileReport()
	withoutGoMod(&report)
	encoded, err := Encode(report)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	text := string(encoded)

	for name, want := range map[string]string{
		"header": `{"schema":"tacita.report/v1","kind":"profile","status":"complete",`,
		"empty inferred sections before budgets": `"go_helper_version":null},"repository":{"object_format":"sha1","root_commit":"` +
			strings.Repeat("1", 40) + `","resolved_commit":"` + strings.Repeat("2", 40) +
			`","reachable_commits":4,"first_parent_events":3,"single_parent_events":1,"merge_result_events":1},` +
			`"configurations":[],"budgets":[{"id":"elapsed_time","unit":"nanoseconds","limit":1200000000000,"observed":null,"outcome":null},`,
		"profile budgets": `{"id":"profile_go_mod_bytes","unit":"bytes","limit":1048576,"observed":0,"outcome":"pass"},` +
			`{"id":"profile_go_mod_files","unit":"files","limit":64,"observed":0,"outcome":"pass"},` +
			`{"id":"profile_go_paths","unit":"paths","limit":100000,"observed":0,"outcome":"pass"},` +
			`{"id":"profile_helper_elapsed","unit":"nanoseconds","limit":10000000000,"observed":null,"outcome":null},` +
			`{"id":"profile_helper_stderr","unit":"bytes","limit":1048576,"observed":null,"outcome":null},` +
			`{"id":"profile_helper_stdout","unit":"bytes","limit":16777216,"observed":null,"outcome":null},` +
			`{"id":"report_bytes",`,
		"empty sections around profiles": `"partitions":[],"exclusions":[],"candidates":[],"baselines":[],"controls":[],"profiles":[{`,
		"not-applicable record without a source commit": `{"id":"` + ProfileCandidateID("go-core", "go-version-floor") +
			`","origin":"profile","tier":"go-core","rule_id":"go-version-floor","profile_version":"go-core/v1",` +
			`"source_url":"https://go.dev/ref/mod","source_commit":null,` +
			`"expectation":"The frozen expectation of go-version-floor.","applicable":false,` +
			`"not_applicable_reason":"profile_not_applicable","complies":null,"checked":null,"evidence":[]}`,
		"applicable record with non-UTF-8 evidence": `"rule_id":"max-package-depth","profile_version":"spf13-idiomatic/v1",` +
			`"source_url":"https://github.com/spf13/go-skills/blob/` + spf13Commit + `/go/SKILL.md","source_commit":"` + spf13Commit +
			`","expectation":"The frozen expectation of max-package-depth.","applicable":true,"not_applicable_reason":null,` +
			`"complies":false,"checked":2,"evidence":[{"module_root":{"bytes_b64url":"Lg","display":"."},"module_path":null,` +
			`"go_directive":null,"directory":{"bytes_b64url":"YS9i_w","display":null},"depth":2,"replacement":null,` +
			`"requirement":null,"violation":true}]}`,
		"tail": `"preregistered_checks":[],"metrics":[],"gates":[{"configuration_id":null,"id":"applicable_profile_candidates",` +
			`"outcome":"pass","metric":{"value":"3.000000","reason":null},"operator":">=","threshold":"3.000000","reason":null}],` +
			`"limitations":["profile_policy_opinion"],"failure":null}` + "\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%s: encoded report lacks\n%s\nin\n%s", name, want, text)
		}
	}
}

func TestProfileEvidenceEncodesEveryField(t *testing.T) {
	report := profileReport()
	encoded, err := Encode(report)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	for _, want := range []string{
		`{"module_root":{"bytes_b64url":"dG9vbHM","display":"tools"},"module_path":null,` +
			`"go_directive":{"bytes_b64url":"MS4yMQ","display":"1.21"},"directory":null,"depth":null,` +
			`"replacement":null,"requirement":null,"violation":true}`,
		`"replacement":{"old_path":{"bytes_b64url":"ZXhhbXBsZS5jb20veA","display":"example.com/x"},` +
			`"old_version":{"bytes_b64url":"","display":""},"new_path":{"bytes_b64url":"Li4veA","display":"../x"},` +
			`"new_version":{"bytes_b64url":"","display":""}},"requirement":null,"violation":true}`,
		`"requirement":{"path":{"bytes_b64url":"Z2l0aHViLmNvbS9vbnNpL2dpbmtnby92Mg","display":"github.com/onsi/ginkgo/v2"},` +
			`"version":{"bytes_b64url":"djIuMS4w","display":"v2.1.0"}},"violation":true}`,
	} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("encoded report lacks\n%s\nin\n%s", want, encoded)
		}
	}
}

func TestProfileReportRoundTripsDeterministically(t *testing.T) {
	variants := map[string]func(*Report){
		"every rule applicable": func(*Report) {},
		"no go.mod":             withoutGoMod,
		"one tier": func(r *Report) {
			r.Profiles = r.Profiles[:4]
			r.Gates = []Gate{profileGate(4)}
		},
		"nothing applicable": func(r *Report) {
			withoutGoMod(r)
			for index := range r.Profiles {
				reason := ReasonProfileNotApplicable
				r.Profiles[index].Applicable, r.Profiles[index].NotApplicableReason = false, &reason
				r.Profiles[index].Complies, r.Profiles[index].Checked, r.Profiles[index].Evidence = nil, nil, nil
			}
			r.Gates = []Gate{profileGate(0)}
		},
	}
	for name, mutate := range variants {
		first, second := profileReport(), profileReport()
		mutate(&first)
		mutate(&second)
		encoded, err := Encode(first)
		if err != nil {
			t.Fatalf("%s: Encode() error = %v", name, err)
		}
		repeated, err := Encode(second)
		if err != nil || !bytes.Equal(encoded, repeated) {
			t.Errorf("%s: two encodings differ or fail: %v", name, err)
		}
		decoded, err := Decode(encoded)
		if err != nil {
			t.Fatalf("%s: Decode() error = %v", name, err)
		}
		again, err := Encode(decoded)
		if err != nil || !bytes.Equal(again, encoded) {
			t.Errorf("%s: round trip changed bytes or failed: %v", name, err)
		}
		if got := decoded.Profiles[len(decoded.Profiles)-1].Evidence; got == nil {
			t.Errorf("%s: decoded evidence is nil, want an empty array", name)
		}
	}
}

func TestEncodeRejectsProfileContractViolations(t *testing.T) {
	text := func(s string) *string { return &s }
	record := func(r *Report, rule string) *Profile {
		return &r.Profiles[slices.IndexFunc(r.Profiles, func(p Profile) bool { return p.RuleID == rule })]
	}
	tests := map[string]func(*Report){
		"configuration": func(r *Report) {
			r.Configurations = []Configuration{configurationRecord(mining.AllConfigurations()[0])}
		},
		"exclusion":           func(r *Report) { r.Exclusions = []Exclusion{{Scope: "path", Reason: "vendor_path"}} },
		"control":             func(r *Report) { r.Controls = []Control{{ID: "young_repository", Outcome: outcomePass}} },
		"baseline":            func(r *Report) { r.Baselines = abstainingBaselines(nil) },
		"preregistered check": func(r *Report) { r.PreregisteredChecks = []PreregisteredCheck{{ID: "x"}} },
		"helper version":      func(r *Report) { r.Tool.GoHelperVersion = text("go1.27.4") },
		"development gate": func(r *Report) {
			r.Gates = append(r.Gates, Gate{ID: "no_history_control", Outcome: outcomePass, Metric: decimalValue(0), Operator: "<="})
		},
		"gate with a configuration": func(r *Report) { r.Gates[0].ConfigurationID = text("weight=unit") },
		"failed report with records": func(r *Report) {
			r.Status, r.Failure = statusFailed, &Failure{Code: "cancelled", Operation: "profile"}
		},
		"record order":  func(r *Report) { r.Profiles[0], r.Profiles[1] = r.Profiles[1], r.Profiles[0] },
		"tier order":    func(r *Report) { r.Profiles = append(r.Profiles[4:], r.Profiles[:4]...) },
		"repeated rule": func(r *Report) { r.Profiles[1] = r.Profiles[0] },
		"unknown tier": func(r *Report) {
			r.Profiles[0].Tier, r.Profiles[0].ID = "go-extra", ProfileCandidateID("go-extra", r.Profiles[0].RuleID)
		},
		"unknown rule": func(r *Report) {
			r.Profiles[0].RuleID, r.Profiles[0].ID = "no-root-pkg", ProfileCandidateID("go-core", "no-root-pkg")
		},
		"rule of the other tier": func(r *Report) {
			r.Profiles[0].RuleID, r.Profiles[0].ID = "max-package-depth", ProfileCandidateID("go-core", "max-package-depth")
		},
		"origin":   func(r *Report) { r.Profiles[0].Origin = "inferred" },
		"identity": func(r *Report) { r.Profiles[0].ID = CandidateID("profile", "go-core", r.Profiles[0].RuleID) },
		"version":  func(r *Report) { r.Profiles[0].ProfileVersion = "go-core/v2" },
		"source commit on go-core": func(r *Report) {
			r.Profiles[0].SourceCommit = text(spf13Commit)
		},
		"absent pinned source commit": func(r *Report) { r.Profiles[4].SourceCommit = nil },
		"other source commit":         func(r *Report) { r.Profiles[4].SourceCommit = text(strings.Repeat("a", 40)) },
		"source URL scheme":           func(r *Report) { r.Profiles[0].SourceURL = "http://go.dev/ref/mod" },
		"source URL with a space":     func(r *Report) { r.Profiles[0].SourceURL = "https://go.dev/ref mod" },
		"source URL control byte":     func(r *Report) { r.Profiles[0].SourceURL = "https://go.dev/\x1b[31m" },
		"empty expectation":           func(r *Report) { r.Profiles[0].Expectation = "" },
		"expectation control byte":    func(r *Report) { r.Profiles[0].Expectation = "line\nbreak" },
		"expectation C1 control":      func(r *Report) { r.Profiles[0].Expectation = "next\u0085line" },
		"source URL C1 control":       func(r *Report) { r.Profiles[0].SourceURL = "https://go.dev/\u009b31m" },
		"expectation not UTF-8":       func(r *Report) { r.Profiles[0].Expectation = "caf\xe9" },
		"unbounded expectation":       func(r *Report) { r.Profiles[0].Expectation = strings.Repeat("e", maxProfileText+1) },
		"not applicable without a reason": func(r *Report) {
			withoutGoMod(r)
			r.Profiles[0].NotApplicableReason = nil
		},
		"unknown non-applicability reason": func(r *Report) {
			withoutGoMod(r)
			r.Profiles[0].NotApplicableReason = text("no_go_mod")
		},
		"not applicable with compliance": func(r *Report) {
			withoutGoMod(r)
			r.Profiles[0].Complies = flag(true)
		},
		"not applicable with evidence": func(r *Report) {
			withoutGoMod(r)
			r.Profiles[0].Evidence = []ProfileEvidence{{ModuleRoot: bytesOf(".")}}
		},
		"applicable with a reason":      func(r *Report) { r.Profiles[0].NotApplicableReason = text(ReasonProfileNotApplicable) },
		"applicable without compliance": func(r *Report) { r.Profiles[0].Complies = nil },
		"not applicable with checked inputs": func(r *Report) {
			withoutGoMod(r)
			r.Profiles[0].Checked = number(1)
		},
		"applicable without checked inputs": func(r *Report) { r.Profiles[0].Checked = nil },
		"applicable with no checked input":  func(r *Report) { r.Profiles[0].Checked = number(0) },
		"go.mod rules disagree on checked inputs": func(r *Report) {
			record(r, "no-heavy-test-frameworks").Checked = number(3)
		},
		"package rules disagree on checked inputs": func(r *Report) {
			record(r, "max-package-depth").Checked = number(3)
		},
		"evidence without a field": func(r *Report) {
			record(r, "domain-over-layers").Evidence = []ProfileEvidence{{}}
		},
		"negative depth": func(r *Report) { record(r, "max-package-depth").Evidence[0].Depth = number(-1) },
		"evidence order": func(r *Report) {
			evidence := record(r, "module-topology").Evidence
			evidence[0], evidence[1] = evidence[1], evidence[0]
		},
		"repeated evidence": func(r *Report) {
			evidence := record(r, "module-topology").Evidence
			evidence[1] = evidence[0]
		},
		"compliant with a violation": func(r *Report) { record(r, "go-version-floor").Complies = flag(true) },
		"violating without a violation": func(r *Report) {
			record(r, "module-topology").Complies = flag(false)
		},
		"no tier": func(r *Report) {
			r.Profiles = nil
			r.Gates = []Gate{profileGate(0)}
			r.Tool.GoHelperVersion = nil
		},
		"partial tier": func(r *Report) {
			r.Profiles = r.Profiles[1:]
			r.Gates = []Gate{profileGate(7)}
		},
		"go.mod rules disagree on applicability": func(r *Report) {
			reason := ReasonProfileNotApplicable
			r.Profiles[0].Applicable, r.Profiles[0].NotApplicableReason = false, &reason
			r.Profiles[0].Complies, r.Profiles[0].Checked, r.Profiles[0].Evidence = nil, nil, nil
			r.Gates = []Gate{profileGate(7)}
		},
		"helper absent though go.mod rules apply": func(r *Report) { r.Tool.GoHelperVersion = nil },
		"helper present though no go.mod rule applies": func(r *Report) {
			withoutGoMod(r)
			r.Tool.GoHelperVersion = text(ProfileHelperVersion)
		},
		"missing budget": func(r *Report) { r.Budgets = r.Budgets[1:] },
		"calibration budget": func(r *Report) {
			observed, outcome := int64(0), outcomePass
			r.Budgets[0] = Budget{ID: "distinct_pairs", Unit: "pairs", Limit: 2_000_000, Observed: &observed, Outcome: &outcome}
		},
		"extra calibration budget": func(r *Report) {
			observed, outcome := int64(0), outcomePass
			r.Budgets = append([]Budget{{ID: "distinct_pairs", Unit: "pairs", Limit: 2_000_000, Observed: &observed, Outcome: &outcome}}, r.Budgets...)
		},
		"profile budget limit": func(r *Report) {
			index := slices.IndexFunc(r.Budgets, func(b Budget) bool { return b.ID == "profile_go_mod_files" })
			r.Budgets[index].Limit = 32
		},
		"profile budget unit": func(r *Report) {
			index := slices.IndexFunc(r.Budgets, func(b Budget) bool { return b.ID == "profile_go_paths" })
			r.Budgets[index].Unit = "files"
		},
		"observed helper bound": func(r *Report) {
			index := slices.IndexFunc(r.Budgets, func(b Budget) bool { return b.ID == "profile_helper_elapsed" })
			observed, outcome := int64(1), outcomePass
			r.Budgets[index].Observed, r.Budgets[index].Outcome = &observed, &outcome
		},
		"complete report over a profile budget": func(r *Report) {
			index := slices.IndexFunc(r.Budgets, func(b Budget) bool { return b.ID == "profile_go_mod_files" })
			observed, outcome := int64(65), outcomeFail
			r.Budgets[index].Observed, r.Budgets[index].Outcome = &observed, &outcome
		},
		"missing gate":          func(r *Report) { r.Gates = nil },
		"gate metric":           func(r *Report) { r.Gates = []Gate{profileGate(7)} },
		"gate threshold":        func(r *Report) { r.Gates[0].Threshold = 2 },
		"gate operator":         func(r *Report) { r.Gates[0].Operator = "<=" },
		"gate failing at eight": func(r *Report) { r.Gates[0].Outcome = outcomeFail },
		"gate passing at three as a failure": func(r *Report) {
			withoutGoMod(r)
			r.Gates[0].Outcome = outcomeFail
		},
		"inconclusive gate": func(r *Report) {
			reason := ReasonProfileNotApplicable
			r.Gates[0].Outcome, r.Gates[0].Metric, r.Gates[0].Reason = outcomeInconclusive, reasonMetric(reason), &reason
		},
	}
	for name, mutate := range tests {
		report := profileReport()
		mutate(&report)
		if _, err := Encode(report); !errors.Is(err, ErrEncode) {
			t.Errorf("%s: Encode() error = %v, want ErrEncode", name, err)
		}
	}

	calibration := map[string]func(*Report){
		"profile record in a calibration report": func(r *Report) {
			r.Profiles = []Profile{profileRecord("go-core", "go-version-floor")}
		},
		"profile-wide gate in a calibration report": func(r *Report) {
			r.Gates = append(r.Gates, profileGate(0))
			slices.SortFunc(r.Gates, func(left, right Gate) int {
				return cmp.Or(cmp.Compare(left.ID, right.ID), compareOptional(left.ConfigurationID, right.ConfigurationID))
			})
		},
		"profile candidate among inferred candidates": func(r *Report) {
			candidate := validCandidate()
			candidate.Origin, candidate.ID = "profile", CandidateID("profile", "a", "b")
			withCandidate(r, candidate)
		},
	}
	for name, mutate := range calibration {
		report := completeReport()
		mutate(&report)
		if _, err := Encode(report); !errors.Is(err, ErrEncode) {
			t.Errorf("%s: Encode() error = %v, want ErrEncode", name, err)
		}
	}
}

func TestProfileGateFailsBelowThreeApplicableRecords(t *testing.T) {
	report := profileReport()
	report.Profiles = report.Profiles[4:]
	withoutGoMod(&report)
	reason := ReasonProfileNotApplicable
	last := &report.Profiles[2]
	last.Applicable, last.NotApplicableReason, last.Complies, last.Checked, last.Evidence = false, &reason, nil, nil, nil
	first := &report.Profiles[0]
	first.Applicable, first.NotApplicableReason, first.Complies, first.Checked, first.Evidence = false, &reason, nil, nil, nil
	if _, err := Encode(report); !errors.Is(err, ErrEncode) {
		t.Fatalf("package-directory rules disagreeing: Encode() error = %v, want ErrEncode", err)
	}
	second := &report.Profiles[1]
	second.Applicable, second.NotApplicableReason, second.Complies, second.Checked, second.Evidence = false, &reason, nil, nil, nil
	report.Gates = []Gate{profileGate(0)}

	encoded, err := Encode(report)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	if !strings.Contains(string(encoded), `"outcome":"fail","metric":{"value":"0.000000","reason":null}`) {
		t.Errorf("the gate does not fail on zero applicable records: %s", encoded)
	}
	report.Gates[0].Outcome = outcomePass
	if _, err := Encode(report); !errors.Is(err, ErrEncode) {
		t.Errorf("Encode(passing gate over zero records) error = %v, want ErrEncode", err)
	}
}

func TestFailedProfileReports(t *testing.T) {
	limit := func(value int64) *int64 { return &value }
	failed := func(failure Failure) Report {
		report := failedReport()
		report.Kind = kindProfile
		report.Failure = &failure
		return report
	}
	accepted := map[string]Failure{
		"malformed input":    {Code: "malformed_profile_input", Operation: "profile"},
		"helper failure":     {Code: "profile_helper_failure", Operation: "profile"},
		"cancelled":          {Code: "cancelled", Operation: "profile"},
		"too many go.mod":    {Code: "budget_profile_go_mod_files", Operation: "profile", Observed: limit(65), Limit: limit(64)},
		"oversized go.mod":   {Code: "budget_profile_go_mod_bytes", Operation: "profile", Observed: limit(1<<20 + 1), Limit: limit(1 << 20)},
		"too many .go paths": {Code: "budget_profile_go_paths", Operation: "profile", Observed: limit(100_001), Limit: limit(100_000)},
		"helper stdout":      {Code: "budget_profile_helper_stdout", Operation: "profile", Limit: limit(16 << 20)},
		"helper stderr":      {Code: "budget_profile_helper_stderr", Operation: "profile", Limit: limit(1 << 20)},
		"helper elapsed":     {Code: "budget_profile_helper_elapsed", Operation: "profile", Limit: limit(10_000_000_000)},
	}
	for name, failure := range accepted {
		report := failed(failure)
		report.Budgets = profileBudgetRecords()
		encoded, err := Encode(report)
		if err != nil {
			t.Errorf("%s: Encode() error = %v", name, err)
			continue
		}
		if _, err := Decode(encoded); err != nil {
			t.Errorf("%s: Decode() error = %v", name, err)
		}
		if !strings.Contains(string(encoded), `"profiles":[]`) || !strings.Contains(string(encoded), `"gates":[]`) {
			t.Errorf("%s: failed report holds records: %s", name, encoded)
		}
	}

	rejected := map[string]Failure{
		"budget failure without its limit": {Code: "budget_profile_go_mod_files", Operation: "profile", Observed: limit(65)},
		"budget failure with another limit": {
			Code: "budget_profile_go_paths", Operation: "profile", Observed: limit(100_001), Limit: limit(200_000),
		},
		"budget failure within its limit": {
			Code: "budget_profile_helper_stdout", Operation: "profile", Observed: limit(16 << 20), Limit: limit(16 << 20),
		},
		"unknown budget code": {Code: "budget_profile_go_files", Operation: "profile"},
	}
	for name, failure := range rejected {
		if _, err := Encode(failed(failure)); !errors.Is(err, ErrEncode) {
			t.Errorf("%s: Encode() error = %v, want ErrEncode", name, err)
		}
	}

	exhausted := failed(accepted["too many go.mod"])
	exhausted.Budgets = profileBudgetRecords()
	index := slices.IndexFunc(exhausted.Budgets, func(b Budget) bool { return b.ID == "profile_go_mod_files" })
	observed, outcome := int64(65), outcomeFail
	exhausted.Budgets[index].Observed, exhausted.Budgets[index].Outcome = &observed, &outcome
	if _, err := Encode(exhausted); err != nil {
		t.Errorf("Encode(failed report recording the exhausted budget) error = %v", err)
	}
}

func TestProfileRecordsCountOneRowEach(t *testing.T) {
	report := profileReport()
	// Eight profile records, one gate, and one limitation.
	if got := CountRows(report); got != 10 {
		t.Fatalf("CountRows() = %d, want 10", got)
	}

	topology := slices.IndexFunc(report.Profiles, func(p Profile) bool { return p.RuleID == "module-topology" })
	var evidence []ProfileEvidence
	for index := range 500 {
		root := strings.Repeat("m", index+1)
		evidence = append(evidence, ProfileEvidence{ModuleRoot: bytesOf(root), ModulePath: bytesOf("example.com/" + root)})
	}
	report.Profiles[topology].Evidence = evidence
	if got := CountRows(report); got != 10 {
		t.Errorf("CountRows() with 500 evidence facts = %d, want 10: evidence facts add no rows", got)
	}
	encoded, err := Encode(report)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}

	var limit *LimitError
	if _, err := encode(report, 10, len(encoded)); err != nil {
		t.Errorf("encode(at both budgets) error = %v", err)
	}
	_, err = encode(report, 9, maxReportBytes)
	if !errors.As(err, &limit) || limit.Code != "budget_report_rows" || limit.Observed != 10 || limit.Limit != 9 {
		t.Errorf("encode(row limit 9) error = %v, want budget_report_rows 10 of 9", err)
	}
	// The row budget does not bound evidence, so the byte budget does.
	_, err = encode(report, 10, len(encoded)-1)
	if !errors.As(err, &limit) || limit.Code != "budget_report_bytes" || limit.Observed != int64(len(encoded)) {
		t.Errorf("encode(byte limit one short) error = %v, want budget_report_bytes", err)
	}
	// Rows are checked first, as for every report.
	_, err = encode(report, 9, 1)
	if !errors.As(err, &limit) || limit.Code != "budget_report_rows" {
		t.Errorf("encode(both budgets short) error = %v, want budget_report_rows", err)
	}
}

func TestDecodeRejectsNonCanonicalProfileBytes(t *testing.T) {
	encoded, err := Encode(profileReport())
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	text := string(encoded)
	replace := func(old string, replacement string) string {
		if !strings.Contains(text, old) {
			t.Fatalf("fixture lacks %s", old)
		}
		return strings.Replace(text, old, replacement, 1)
	}

	tests := map[string]string{
		"unknown record field":      replace(`"origin":"profile"`, `"x":1,"origin":"profile"`),
		"unknown evidence field":    replace(`"violation":false`, `"extra":1,"violation":false`),
		"unknown replacement field": replace(`"old_path"`, `"x":1,"old_path"`),
		"unknown requirement field": replace(`"requirement":{"path"`, `"requirement":{"x":1,"path"`),
		"missing field":             replace(`"applicable":true,`, ``),
		"field order":               replace(`"tier":"go-core","rule_id":"go-version-floor"`, `"rule_id":"go-version-floor","tier":"go-core"`),
		"null evidence":             replace(`"evidence":[]`, `"evidence":null`),
		"null expectation":          replace(`"expectation":"The frozen expectation of go-version-floor."`, `"expectation":null`),
		"fractional depth":          replace(`"depth":2`, `"depth":2.0`),
		"padded bytes":              replace(`"bytes_b64url":"Lg"`, `"bytes_b64url":"Lg=="`),
		"display without UTF-8":     replace(`{"bytes_b64url":"YS9i_w","display":null}`, `{"bytes_b64url":"YS9i_w","display":"a/b"}`),
		"missing display":           replace(`{"bytes_b64url":"Lg","display":"."}`, `{"bytes_b64url":"Lg","display":null}`),
		"unknown reason":            replace(`"not_applicable_reason":null`, `"not_applicable_reason":"no_go_mod"`),
		"unknown origin":            replace(`"origin":"profile"`, `"origin":"curated"`),
		"violation as a string":     replace(`"violation":true`, `"violation":"true"`),
		"whitespace":                replace(`"profiles":[{`, `"profiles":[ {`),
		"helper version":            replace(`"go_helper_version":"go1.27.0"`, `"go_helper_version":"go1.27.4"`),
		"duplicate key":             replace(`"complies":false`, `"complies":true,"complies":false`),
	}
	for name, input := range tests {
		if _, err := Decode([]byte(input)); !errors.Is(err, ErrDecode) {
			t.Errorf("%s: Decode() error = %v, want ErrDecode", name, err)
		}
	}
}

func TestCompareProfileEvidenceOrdersFieldByField(t *testing.T) {
	ordered := []ProfileEvidence{
		{Requirement: &ProfileRequirement{Path: "a", Version: "v1"}},
		{Requirement: &ProfileRequirement{Path: "a", Version: "v2"}},
		{Requirement: &ProfileRequirement{Path: "b"}},
		{Replacement: &ProfileReplacement{OldPath: "a"}},
		{Replacement: &ProfileReplacement{OldPath: "a", NewVersion: "v1"}},
		{Replacement: &ProfileReplacement{OldPath: "a", NewPath: "b"}},
		{Replacement: &ProfileReplacement{OldPath: "a", OldVersion: "v1"}},
		{Replacement: &ProfileReplacement{OldPath: "b"}},
		{Depth: number(0)},
		{Depth: number(2)},
		{Directory: bytesOf("")},
		{Directory: bytesOf("a")},
		{Directory: bytesOf("a"), Violation: true},
		{Directory: bytesOf("a\xff")},
		{GoDirective: bytesOf("1.21")},
		{ModulePath: bytesOf("example.com/m")},
		{ModuleRoot: bytesOf(".")},
		{ModuleRoot: bytesOf("."), ModulePath: bytesOf("example.com/m")},
		{ModuleRoot: bytesOf("tools")},
	}
	for left := range ordered {
		for right := range ordered {
			got := CompareProfileEvidence(ordered[left], ordered[right])
			if want := compareInts(left, right); got != want {
				t.Errorf("CompareProfileEvidence(%d, %d) = %d, want %d", left, right, got, want)
			}
		}
	}

	shuffled := slices.Clone(ordered)
	slices.Reverse(shuffled)
	slices.SortFunc(shuffled, CompareProfileEvidence)
	if !reflect.DeepEqual(shuffled, ordered) {
		t.Error("sorting by CompareProfileEvidence does not restore the canonical order")
	}
}

func compareInts(left, right int) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	default:
		return 0
	}
}

func TestFrozenProfileBudgets(t *testing.T) {
	budgets := FrozenProfileBudgets()
	var ids []string
	for _, budget := range budgets {
		ids = append(ids, budget.ID)
	}
	want := []string{
		"elapsed_time", "git_stderr", "git_stdout", "operational_sidecar_bytes", "peak_resident_memory",
		"profile_go_mod_bytes", "profile_go_mod_files", "profile_go_paths", "profile_helper_elapsed",
		"profile_helper_stderr", "profile_helper_stdout", "report_bytes", "report_rows",
	}
	if !slices.Equal(ids, want) {
		t.Errorf("FrozenProfileBudgets() IDs = %v, want %v", ids, want)
	}

	budgets[0].Limit = 1
	if FrozenProfileBudgets()[0].Limit == 1 {
		t.Error("changing the returned budgets changed the frozen table")
	}
	if got := len(FrozenBudgets()); got != 14 {
		t.Errorf("FrozenBudgets() holds %d records, want the 14 calibration budgets", got)
	}
}

func TestApplicableProfilesFollowTheReviewHashOrder(t *testing.T) {
	report := profileReport()
	withoutGoMod(&report)
	commit := report.Repository.ResolvedCommit

	applicable := ApplicableProfiles(report)
	if len(applicable) != 3 {
		t.Fatalf("ApplicableProfiles() holds %d records, want 3", len(applicable))
	}
	for index, record := range applicable {
		if !record.Applicable {
			t.Errorf("record %d is not applicable", index)
		}
		if index > 0 && ProfileReviewHash(commit, applicable[index-1].Tier, applicable[index-1].RuleID) >=
			ProfileReviewHash(commit, record.Tier, record.RuleID) {
			t.Errorf("record %d is not after record %d in review hash order", index, index-1)
		}
	}

	full := profileReport()
	other := profileReport()
	other.Repository.ResolvedCommit = strings.Repeat("7", 40)
	var first, second []string
	for _, record := range ApplicableProfiles(full) {
		first = append(first, record.RuleID)
	}
	for _, record := range ApplicableProfiles(other) {
		second = append(second, record.RuleID)
	}
	if slices.Equal(first, second) {
		t.Errorf("presentation order %v does not depend on the repository object ID", first)
	}
}

// TestCalibrationBytesAreUnchanged pins the canonical bytes of the complete
// calibration fixture, so defining the profile record changes no existing
// report.
func TestCalibrationBytesAreUnchanged(t *testing.T) {
	complete := completeReport()
	complete.Limitations = []string{"self_attested_freeze", "sha1_only"}
	withCandidate(&complete, validCandidate())
	encoded, err := Encode(complete)
	if err != nil {
		t.Fatalf("Encode() error = %v", err)
	}
	if got, want := Digest(encoded), calibrationFixtureDigest; got != want {
		t.Errorf("complete calibration fixture digest = %s, want %s", got, want)
	}
}

// FuzzDecodeProfileReport asserts that every accepted report is canonical and
// stable: it re-encodes to exactly the decoded bytes, and those bytes decode
// to the same model.
func FuzzDecodeProfileReport(f *testing.F) {
	full := profileReport()
	fullBytes, err := Encode(full)
	if err != nil {
		f.Fatal(err)
	}
	sparse := profileReport()
	withoutGoMod(&sparse)
	sparseBytes, err := Encode(sparse)
	if err != nil {
		f.Fatal(err)
	}
	failed := failedReport()
	failed.Kind = kindProfile
	limit, observed := int64(64), int64(65)
	failed.Failure = &Failure{Code: "budget_profile_go_mod_files", Operation: "profile", Observed: &observed, Limit: &limit}
	failedBytes, err := Encode(failed)
	if err != nil {
		f.Fatal(err)
	}
	text, sparseText, failedText := string(fullBytes), string(sparseBytes), string(failedBytes)
	for _, seed := range []string{
		text,
		sparseText,
		failedText,
		strings.Replace(text, `"origin":"profile"`, `"origin":"inferred"`, 1),
		strings.Replace(text, `"origin":"profile"`, `"x":1,"origin":"profile"`, 1),
		strings.Replace(text, `"rule_id":"go-version-floor"`, `"rule_id":"no-root-pkg"`, 1),
		strings.Replace(text, `"profile_version":"go-core/v1"`, `"profile_version":"go-core/v2"`, 1),
		strings.Replace(text, `"source_commit":null`, `"source_commit":"`+spf13Commit+`"`, 1),
		strings.Replace(text, `"source_url":"https://`, `"source_url":"http://`, 1),
		strings.Replace(text, `"complies":false`, `"complies":true`, 1),
		strings.Replace(text, `"complies":true`, `"complies":null`, 1),
		strings.Replace(text, `"violation":true`, `"violation":false`, 1),
		strings.Replace(text, `"depth":2`, `"depth":-2`, 1),
		strings.Replace(text, `"bytes_b64url":"YS9i_w","display":null`, `"bytes_b64url":"YS9i_w","display":"a/b"`, 1),
		strings.Replace(text, `"evidence":[]`, `"evidence":null`, 1),
		strings.Replace(text, `"evidence":[]`, `"evidence":[{"module_root":null,"module_path":null,"go_directive":null,`+
			`"directory":null,"depth":null,"replacement":null,"requirement":null,"violation":false}]`, 1),
		strings.Replace(text, `"value":"8.000000"`, `"value":"7.000000"`, 1),
		strings.Replace(text, `"threshold":"3.000000"`, `"threshold":"2.000000"`, 1),
		strings.Replace(text, `"go_helper_version":"go1.27.0"`, `"go_helper_version":null`, 1),
		strings.Replace(text, `"id":"profile_go_mod_files","unit":"files","limit":64`, `"id":"profile_go_mod_files","unit":"files","limit":32`, 1),
		strings.Replace(text, `"configurations":[]`, `"configurations":[{}]`, 1),
		strings.Replace(sparseText, `"not_applicable_reason":"profile_not_applicable"`, `"not_applicable_reason":"no_go_mod"`, 1),
		strings.Replace(sparseText, `"applicable":false`, `"applicable":true`, 1),
		strings.Replace(sparseText, `"outcome":"pass","metric":{"value":"3.000000"`, `"outcome":"fail","metric":{"value":"3.000000"`, 1),
		strings.Replace(failedText, `"limit":64`, `"limit":63`, 1),
		strings.Replace(failedText, `"observed":65`, `"observed":64`, 1),
		strings.Replace(failedText, `"kind":"profile"`, `"kind":"calibration"`, 1),
		strings.TrimSuffix(text, "\n"),
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		report, err := Decode(data)
		if err != nil {
			return
		}
		again, err := Encode(report)
		if err != nil {
			t.Fatalf("Encode(decoded) error = %v", err)
		}
		if !bytes.Equal(again, data) {
			t.Fatalf("accepted input is not canonical:\n%q\n%q", data, again)
		}
		second, err := Decode(again)
		if err != nil {
			t.Fatalf("Decode(Encode(decoded)) error = %v", err)
		}
		if !reflect.DeepEqual(second, report) {
			t.Fatalf("decoding the re-encoded report changed the model:\n%+v\n%+v", report, second)
		}
	})
}
