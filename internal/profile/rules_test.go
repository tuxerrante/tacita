package profile

import (
	"context"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func bothTiers(t *testing.T) []Profile {
	t.Helper()

	tiers, err := enabledProfiles([]Tier{TierGoCore, TierSpf13Idiomatic})
	if err != nil {
		t.Fatalf("enabledProfiles() error = %v", err)
	}
	return tiers
}

func testModule(root, modulePath, goDirective string) module {
	return module{root: root, goMod: goMod{modulePath: modulePath, goDirective: goDirective}}
}

func findCandidate(result Result, identity string) (Candidate, bool) {
	for _, candidate := range result.Candidates {
		if candidate.Identity() == identity {
			return candidate, true
		}
	}
	return Candidate{}, false
}

func findNotApplicable(result Result, identity string) (NotApplicable, bool) {
	for _, record := range result.NotApplicable {
		if string(record.Tier)+"/"+record.RuleID == identity {
			return record, true
		}
	}
	return NotApplicable{}, false
}

// TestCatalogMatchesTheContractTables reads the owning document, so a rule
// whose identifier, applicability, or expectation drifts from the frozen
// tables fails without a second copy of the text in this file.
func TestCatalogMatchesTheContractTables(t *testing.T) {
	contract, err := os.ReadFile("../../docs/profiles.md")
	if err != nil {
		t.Fatalf("reading the profile contract: %v", err)
	}

	applicability := map[Applicability]string{
		AppliesToGoMod:            "At least one valid `go.mod`",
		AppliesToPackageDirectory: "At least one Go package directory",
	}
	for _, profile := range Profiles() {
		for _, rule := range profile.Rules {
			row := "| `" + rule.ID + "` | " + applicability[rule.Applicability] + " | " + rule.Expectation + " | "
			if !strings.Contains(string(contract), row) {
				t.Errorf("docs/profiles.md has no row starting %q", row)
			}
		}
		if !strings.Contains(string(contract), "profile version: `"+profile.Version+"`") {
			t.Errorf("docs/profiles.md does not name profile version %q", profile.Version)
		}
		if !strings.Contains(string(contract), "("+profile.SourceURL+")") {
			t.Errorf("docs/profiles.md does not link source %q", profile.SourceURL)
		}
	}
	for _, prefix := range heavyFrameworkPrefixes {
		if !strings.Contains(string(contract), "\n"+prefix+"\n") {
			t.Errorf("docs/profiles.md does not freeze heavy-framework prefix %q", prefix)
		}
	}
}

// TestRules covers every rule applicable and compliant, applicable and
// violating, and not applicable, from plain values and without a Go toolchain.
func TestRules(t *testing.T) {
	compliantModule := testModule(".", "example.com/app", "1.25")
	local := ModuleReplacement{
		Old: ModuleVersion{Path: "example.com/a"},
		New: ModuleVersion{Path: "../a"},
	}
	versioned := ModuleReplacement{
		Old: ModuleVersion{Path: "example.com/b", Version: "v1.0.0"},
		New: ModuleVersion{Path: "example.com/c", Version: "v1.2.0"},
	}
	// A target that looks like a filesystem path still carries a version, and
	// a target that looks like a module path carries none: only the version
	// decides.
	pathLikeVersioned := ModuleReplacement{
		Old: ModuleVersion{Path: "example.com/d"},
		New: ModuleVersion{Path: "./d", Version: "v0.1.0"},
	}
	moduleLikeLocal := ModuleReplacement{
		Old: ModuleVersion{Path: "example.com/e"},
		New: ModuleVersion{Path: "example.com/fork/e"},
	}

	withReplacements := func(replacements ...ModuleReplacement) module {
		m := testModule(".", "example.com/app", "1.25")
		m.replacements = replacements
		return m
	}
	withRequirements := func(root, modulePath string, requirements ...ModuleRequirement) module {
		m := testModule(root, modulePath, "1.25")
		m.requirements = requirements
		return m
	}

	tests := []struct {
		name        string
		rule        string
		modules     []module
		directories []string
		// reason is set when the rule must not be applicable.
		reason   Reason
		complies bool
		evidence []Evidence
	}{
		{
			name:    "module-topology not applicable",
			rule:    "go-core/module-topology",
			reason:  ReasonNoGoMod,
			modules: nil,
		},
		{
			name: "module-topology records sorted root and path pairs",
			rule: "go-core/module-topology",
			modules: []module{
				testModule("tools", "example.com/app/tools", "1.25"),
				testModule(".", "example.com/app", "1.25"),
				testModule("-odd", "example.com/app/odd", "1.25"),
			},
			complies: true,
			evidence: []Evidence{
				{ModuleRoot: "-odd", ModulePath: "example.com/app/odd"},
				{ModuleRoot: ".", ModulePath: "example.com/app"},
				{ModuleRoot: "tools", ModulePath: "example.com/app/tools"},
			},
		},
		{
			name:   "go-version-floor not applicable",
			rule:   "go-core/go-version-floor",
			reason: ReasonNoGoMod,
		},
		{
			name: "go-version-floor compliant",
			rule: "go-core/go-version-floor",
			modules: []module{
				testModule(".", "example.com/a", "1.25"),
				testModule("b", "example.com/b", "1.25rc1"),
				testModule("c", "example.com/c", "1.25.0"),
				testModule("d", "example.com/d", "1.27.0"),
			},
			complies: true,
			evidence: []Evidence{
				{ModuleRoot: ".", GoDirective: "1.25"},
				{ModuleRoot: "b", GoDirective: "1.25rc1"},
				{ModuleRoot: "c", GoDirective: "1.25.0"},
				{ModuleRoot: "d", GoDirective: "1.27.0"},
			},
		},
		{
			name: "go-version-floor violated by an old and a missing directive",
			rule: "go-core/go-version-floor",
			modules: []module{
				testModule(".", "example.com/a", "1.26"),
				testModule("old", "example.com/old", "1.24.9"),
				testModule("none", "example.com/none", ""),
			},
			evidence: []Evidence{
				{ModuleRoot: ".", GoDirective: "1.26"},
				{ModuleRoot: "none", GoDirective: "", Violation: true},
				{ModuleRoot: "old", GoDirective: "1.24.9", Violation: true},
			},
		},
		{
			name:   "no-local-replace not applicable",
			rule:   "go-core/no-local-replace",
			reason: ReasonNoGoMod,
		},
		{
			name:     "no-local-replace compliant without replacements",
			rule:     "go-core/no-local-replace",
			modules:  []module{compliantModule},
			complies: true,
		},
		{
			name:     "no-local-replace compliant with versioned targets",
			rule:     "go-core/no-local-replace",
			modules:  []module{withReplacements(versioned, pathLikeVersioned)},
			complies: true,
			evidence: []Evidence{
				{ModuleRoot: ".", Replacement: versioned},
				{ModuleRoot: ".", Replacement: pathLikeVersioned},
			},
		},
		{
			name:    "no-local-replace violated by a target without a version",
			rule:    "go-core/no-local-replace",
			modules: []module{withReplacements(versioned, moduleLikeLocal, local)},
			evidence: []Evidence{
				{ModuleRoot: ".", Replacement: local, Violation: true},
				{ModuleRoot: ".", Replacement: versioned},
				{ModuleRoot: ".", Replacement: moduleLikeLocal, Violation: true},
			},
		},
		{
			name:   "semantic-import-version not applicable",
			rule:   "go-core/semantic-import-version",
			reason: ReasonNoGoMod,
		},
		{
			name: "semantic-import-version compliant",
			rule: "go-core/semantic-import-version",
			modules: []module{
				testModule(".", "example.com/app", "1.25"),
				testModule("v2", "example.com/app/v2", "1.25"),
				testModule("yaml", "gopkg.in/yaml.v1", "1.25"),
			},
			complies: true,
			evidence: []Evidence{
				{ModuleRoot: ".", ModulePath: "example.com/app"},
				{ModuleRoot: "v2", ModulePath: "example.com/app/v2"},
				{ModuleRoot: "yaml", ModulePath: "gopkg.in/yaml.v1"},
			},
		},
		{
			name: "semantic-import-version violated",
			rule: "go-core/semantic-import-version",
			modules: []module{
				testModule(".", "example.com/app/v1", "1.25"),
				testModule("ok", "example.com/ok/v3", "1.25"),
			},
			evidence: []Evidence{
				{ModuleRoot: ".", ModulePath: "example.com/app/v1", Violation: true},
				{ModuleRoot: "ok", ModulePath: "example.com/ok/v3"},
			},
		},
		{
			name:    "max-package-depth not applicable",
			rule:    "spf13-idiomatic/max-package-depth",
			modules: []module{compliantModule},
			reason:  ReasonNoPackageDirectory,
		},
		{
			name:    "max-package-depth compliant",
			rule:    "spf13-idiomatic/max-package-depth",
			modules: []module{compliantModule, testModule("tools/gen", "example.com/gen", "1.25")},
			directories: []string{
				".", "cmd", "store/sql", "internal/store/sql", "cmd/app/run", "pkg/api/v1",
				"tools/gen", "tools/gen/internal", "tools/gen/internal/a/b",
			},
			complies: true,
		},
		{
			name:    "max-package-depth violated",
			rule:    "spf13-idiomatic/max-package-depth",
			modules: []module{compliantModule, testModule("tools/gen", "example.com/gen", "1.25")},
			directories: []string{
				"internal/store/sql/pg", "internal/store/sql", "store/internal/sql", "internals/a/b",
				"cmd", "tools/gen/a/b/c", "tools/gen/a", "tools/gen/pkg/a/b/c",
			},
			evidence: []Evidence{
				{Directory: "internal/store/sql/pg", ModuleRoot: ".", Depth: 3, Violation: true},
				{Directory: "internals/a/b", ModuleRoot: ".", Depth: 3, Violation: true},
				{Directory: "store/internal/sql", ModuleRoot: ".", Depth: 3, Violation: true},
				{Directory: "tools/gen/a/b/c", ModuleRoot: "tools/gen", Depth: 3, Violation: true},
				{Directory: "tools/gen/pkg/a/b/c", ModuleRoot: "tools/gen", Depth: 3, Violation: true},
			},
		},
		{
			name:        "max-package-depth does not measure a directory outside every module",
			rule:        "spf13-idiomatic/max-package-depth",
			modules:     []module{testModule("mod", "example.com/mod", "1.25")},
			directories: []string{"legacy/a/b/c/d", "mod/a"},
			complies:    true,
		},
		{
			name:    "domain-over-layers not applicable",
			rule:    "spf13-idiomatic/domain-over-layers",
			modules: []module{compliantModule},
			reason:  ReasonNoPackageDirectory,
		},
		{
			name:        "domain-over-layers compliant",
			rule:        "spf13-idiomatic/domain-over-layers",
			directories: []string{".", "services", "service-a", "domain/order", "Service"},
			complies:    true,
		},
		{
			name:        "domain-over-layers violated",
			rule:        "spf13-idiomatic/domain-over-layers",
			directories: []string{"service", "internal/repository", "a/controller", "domain", "order"},
			evidence: []Evidence{
				{Directory: "a/controller", Violation: true},
				{Directory: "domain", Violation: true},
				{Directory: "internal/repository", Violation: true},
				{Directory: "service", Violation: true},
			},
		},
		{
			name:    "no-generic-packages not applicable",
			rule:    "spf13-idiomatic/no-generic-packages",
			modules: []module{compliantModule},
			reason:  ReasonNoPackageDirectory,
		},
		{
			name:        "no-generic-packages compliant",
			rule:        "spf13-idiomatic/no-generic-packages",
			directories: []string{".", "util", "commons", "helpers/text"},
			complies:    true,
		},
		{
			name:        "no-generic-packages violated",
			rule:        "spf13-idiomatic/no-generic-packages",
			directories: []string{"utils", "internal/helpers", "x/common", "text"},
			evidence: []Evidence{
				{Directory: "internal/helpers", Violation: true},
				{Directory: "utils", Violation: true},
				{Directory: "x/common", Violation: true},
			},
		},
		{
			name:        "no-heavy-test-frameworks not applicable",
			rule:        "spf13-idiomatic/no-heavy-test-frameworks",
			directories: []string{"."},
			reason:      ReasonNoGoMod,
		},
		{
			name: "no-heavy-test-frameworks compliant with string-prefix look-alikes",
			rule: "spf13-idiomatic/no-heavy-test-frameworks",
			modules: []module{withRequirements(".", "example.com/app",
				ModuleRequirement{Path: "github.com/onsi/ginkgolinter", Version: "v0.1.0"},
				ModuleRequirement{Path: "github.com/onsi/gomega", Version: "v1.30.0"},
				ModuleRequirement{Path: "go.uber.org/mockery", Version: "v1.0.0"},
				ModuleRequirement{Path: "github.com/golang/mock2", Version: "v1.0.0"},
			)},
			complies: true,
		},
		{
			name: "no-heavy-test-frameworks violated",
			rule: "spf13-idiomatic/no-heavy-test-frameworks",
			modules: []module{
				withRequirements("tools", "example.com/tools",
					ModuleRequirement{Path: "go.uber.org/mock", Version: "v0.5.0"},
					ModuleRequirement{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
				),
				withRequirements(".", "example.com/app",
					ModuleRequirement{Path: "github.com/golang/mock", Version: "v1.6.0"},
					ModuleRequirement{Path: "github.com/onsi/ginkgo", Version: "v1.16.5"},
					ModuleRequirement{Path: "example.com/lib", Version: "v1.0.0"},
				),
			},
			evidence: []Evidence{
				{ModuleRoot: ".", Requirement: ModuleRequirement{Path: "github.com/golang/mock", Version: "v1.6.0"}, Violation: true},
				{ModuleRoot: ".", Requirement: ModuleRequirement{Path: "github.com/onsi/ginkgo", Version: "v1.16.5"}, Violation: true},
				{ModuleRoot: "tools", Requirement: ModuleRequirement{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"}, Violation: true},
				{ModuleRoot: "tools", Requirement: ModuleRequirement{Path: "go.uber.org/mock", Version: "v0.5.0"}, Violation: true},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := evaluateRules(t.Context(), bothTiers(t), tt.modules, tt.directories)
			if err != nil {
				t.Fatalf("evaluateRules() error = %v", err)
			}

			candidate, applicable := findCandidate(result, tt.rule)
			record, recorded := findNotApplicable(result, tt.rule)
			if applicable == recorded {
				t.Fatalf("rule %q emitted a candidate: %t, recorded not applicable: %t; want exactly one", tt.rule, applicable, recorded)
			}

			if tt.reason != "" {
				if !recorded || record.Reason != tt.reason {
					t.Fatalf("rule %q not-applicable record = %+v (present %t), want reason %q", tt.rule, record, recorded, tt.reason)
				}
				return
			}
			if !applicable {
				t.Fatalf("rule %q emitted no candidate, reason %q", tt.rule, record.Reason)
			}
			if candidate.Complies != tt.complies {
				t.Errorf("Complies = %t, want %t", candidate.Complies, tt.complies)
			}
			if !slices.Equal(candidate.Evidence, tt.evidence) {
				t.Errorf("Evidence =\n%+v\nwant\n%+v", candidate.Evidence, tt.evidence)
			}
		})
	}
}

func TestMeetsGoVersionFloor(t *testing.T) {
	tests := []struct {
		directive string
		want      bool
	}{
		{"", false},
		{"1.0", false},
		{"1.24", false},
		{"1.24.9", false},
		{"1.24rc3", false},
		{"1.25", true},
		{"1.25rc1", true},
		{"1.25.0", true},
		{"1.25.7", true},
		{"1.26", true},
		{"1.100", true},
		{"2.0", true},
		// Shapes the Go version ordering does not recognize sort below every
		// version instead of failing the evaluation.
		{"1.25.1rc1", false},
		{"go1.25", false},
		{"1", false},
		{"latest", false},
	}

	for _, tt := range tests {
		if got := meetsGoVersionFloor(tt.directive); got != tt.want {
			t.Errorf("meetsGoVersionFloor(%q) = %t, want %t", tt.directive, got, tt.want)
		}
	}
}

func TestWellFormedMajorSuffix(t *testing.T) {
	tests := []struct {
		modulePath string
		want       bool
	}{
		{"example.com/app", true},
		{"example.com/app/v2", true},
		{"example.com/app/v10", true},
		{"example.com/app/v2/tools", true},
		{"example.com/v2ray", true},
		{"example.com/app/version", true},
		{"example.com/app/v", true},
		{"v2", true},
		{"example.com/app/v0", false},
		{"example.com/app/v1", false},
		{"example.com/app/v02", false},
		{"example.com/app/v00", false},
		{"gopkg.in/yaml.v0", true},
		{"gopkg.in/yaml.v1", true},
		{"gopkg.in/yaml.v3", true},
		{"gopkg.in/user/pkg.v12", true},
		// Without a `.vN` suffix a gopkg.in path is checked like any other.
		{"gopkg.in/yaml", true},
		{"gopkg.in/yaml.v03", false},
		{"gopkg.in/yaml.v00", false},
		{"example.com/app/v2.0", false},
		{"example.com/app/v2.0.1", false},
		{"example.com/app/v.", false},
		{"example.com/app/v2-beta", true},
		{"gopkg.in/yaml/v2", true},
		{"gopkg.in/yaml/v1", false},
		{"example.com/yaml.v1", true},
	}

	for _, tt := range tests {
		if got := wellFormedMajorSuffix(tt.modulePath); got != tt.want {
			t.Errorf("wellFormedMajorSuffix(%q) = %t, want %t", tt.modulePath, got, tt.want)
		}
	}
}

func TestHeavyFrameworkMatchesWholeSegments(t *testing.T) {
	tests := []struct {
		modulePath string
		want       bool
	}{
		{"github.com/onsi/ginkgo", true},
		{"github.com/onsi/ginkgo/v2", true},
		{"github.com/onsi/ginkgo/v2/ginkgo", true},
		{"github.com/golang/mock", true},
		{"github.com/golang/mock/mockgen", true},
		{"go.uber.org/mock", true},
		{"go.uber.org/mock/gomock", true},
		{"github.com/onsi/ginkgolinter", false},
		{"github.com/onsi/ginkgo2", false},
		{"github.com/onsi", false},
		{"go.uber.org/mocks", false},
		{"example.com/github.com/onsi/ginkgo", false},
		{"", false},
	}

	for _, tt := range tests {
		if got := heavyFramework(tt.modulePath); got != tt.want {
			t.Errorf("heavyFramework(%q) = %t, want %t", tt.modulePath, got, tt.want)
		}
	}
}

func TestNearestModuleRootUsesPathSegments(t *testing.T) {
	roots := []string{".", "a", "a/b", "ab", "odd dir/\xff"}
	slices.Sort(roots)

	tests := []struct {
		directory string
		root      string
		depth     int
	}{
		{".", ".", 0},
		{"cmd", ".", 1},
		{"cmd/tool", ".", 2},
		{"a", "a", 0},
		{"a/x", "a", 1},
		{"a/b", "a/b", 0},
		{"a/b/c/d", "a/b", 2},
		// A root that is a string prefix of the directory but not a segment
		// prefix must not capture it.
		{"a/bc", "a", 1},
		{"abc", ".", 1},
		{"ab/c", "ab", 1},
		{"a-b/c", ".", 2},
		{"odd dir/\xff/x y", "odd dir/\xff", 1},
		{"odd dir/\xffz", ".", 2},
	}

	for _, tt := range tests {
		root, found := nearestModuleRoot(roots, tt.directory)
		if !found || root != tt.root {
			t.Errorf("nearestModuleRoot(%q) = %q, %t, want %q", tt.directory, root, found, tt.root)
			continue
		}
		if depth := depthBelow(root, tt.directory); depth != tt.depth {
			t.Errorf("depthBelow(%q, %q) = %d, want %d", root, tt.directory, depth, tt.depth)
		}
	}

	if root, found := nearestModuleRoot([]string{"a", "b/c"}, "b/d"); found {
		t.Errorf("nearestModuleRoot(b/d) = %q without a containing root", root)
	}
	if root, found := nearestModuleRoot(nil, "."); found {
		t.Errorf("nearestModuleRoot(.) = %q without any root", root)
	}
}

func TestEvaluateRulesRejectsDuplicateModulePaths(t *testing.T) {
	modules := []module{
		testModule("z", "example.com/dup", "1.25"),
		testModule(".", "example.com/app", "1.25"),
		testModule("b", "example.com/dup", "1.25"),
		testModule("a", "example.com/dup", "1.25"),
	}

	_, err := evaluateRules(t.Context(), bothTiers(t), modules, nil)

	var duplicate *DuplicateModulePathError
	if !errors.Is(err, ErrDuplicateModulePath) || !errors.As(err, &duplicate) {
		t.Fatalf("evaluateRules() error = %v, want a DuplicateModulePathError", err)
	}
	if duplicate.ModulePath != "example.com/dup" || duplicate.First != "a" || duplicate.Second != "b" {
		t.Errorf("duplicate = %+v, want example.com/dup at a and b", duplicate)
	}
}

// TestEvaluateRulesOrdersAndLabelsCandidates pins the output contract: tier
// order, then rule ID bytes, one record per enabled rule, and the provenance
// every candidate carries.
func TestEvaluateRulesOrdersAndLabelsCandidates(t *testing.T) {
	modules := []module{testModule(".", "example.com/app", "1.25")}
	directories := []string{"."}

	result, err := evaluateRules(t.Context(), bothTiers(t), modules, directories)
	if err != nil {
		t.Fatalf("evaluateRules() error = %v", err)
	}
	if result.BundleVersion != "profiles/v1" {
		t.Errorf("BundleVersion = %q, want profiles/v1", result.BundleVersion)
	}
	if len(result.NotApplicable) != 0 {
		t.Errorf("NotApplicable = %+v, want none", result.NotApplicable)
	}

	want := []string{
		"go-core/go-version-floor",
		"go-core/module-topology",
		"go-core/no-local-replace",
		"go-core/semantic-import-version",
		"spf13-idiomatic/domain-over-layers",
		"spf13-idiomatic/max-package-depth",
		"spf13-idiomatic/no-generic-packages",
		"spf13-idiomatic/no-heavy-test-frameworks",
	}
	var got []string
	for _, candidate := range result.Candidates {
		got = append(got, candidate.Identity())
		if candidate.Origin != "profile" {
			t.Errorf("%s origin = %q, want profile", candidate.Identity(), candidate.Origin)
		}
		if !candidate.Complies {
			t.Errorf("%s does not comply on a compliant commit: %+v", candidate.Identity(), candidate.Evidence)
		}
		if candidate.Expectation == "" || candidate.SourceURL == "" {
			t.Errorf("%s lacks an expectation or a source URL", candidate.Identity())
		}

		switch candidate.Tier {
		case TierGoCore:
			// The contract pins no source revision for go-core, and the
			// candidate says so instead of carrying an invented one.
			if candidate.ProfileVersion != "go-core/v1" || candidate.SourceCommit != "" || candidate.SourceCommitPinned {
				t.Errorf("%s provenance = %q %q pinned %t", candidate.Identity(),
					candidate.ProfileVersion, candidate.SourceCommit, candidate.SourceCommitPinned)
			}
		case TierSpf13Idiomatic:
			if candidate.ProfileVersion != "spf13-idiomatic/v1" ||
				candidate.SourceCommit != "e67851cfcca008592c7c4965b8220c7cb37e2f1c" || !candidate.SourceCommitPinned {
				t.Errorf("%s provenance = %q %q pinned %t", candidate.Identity(),
					candidate.ProfileVersion, candidate.SourceCommit, candidate.SourceCommitPinned)
			}
		default:
			t.Errorf("candidate with tier %q", candidate.Tier)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("candidate order = %q, want %q", got, want)
	}
}

func TestEvaluateRulesHonorsTierSelection(t *testing.T) {
	modules := []module{testModule(".", "example.com/app", "1.25")}

	for _, tier := range []Tier{TierGoCore, TierSpf13Idiomatic} {
		tiers, err := enabledProfiles([]Tier{tier})
		if err != nil {
			t.Fatalf("enabledProfiles(%q) error = %v", tier, err)
		}
		result, err := evaluateRules(t.Context(), tiers, modules, nil)
		if err != nil {
			t.Fatalf("evaluateRules(%q) error = %v", tier, err)
		}
		if len(result.Candidates)+len(result.NotApplicable) != 4 {
			t.Errorf("tier %q produced %d candidates and %d not-applicable records, want 4 rules",
				tier, len(result.Candidates), len(result.NotApplicable))
		}
		for _, candidate := range result.Candidates {
			if candidate.Tier != tier {
				t.Errorf("tier %q emitted a %q candidate", tier, candidate.Tier)
			}
		}
		for _, record := range result.NotApplicable {
			if record.Tier != tier {
				t.Errorf("tier %q recorded a %q rule", tier, record.Tier)
			}
		}
	}
}

// TestEvaluateRulesIsDeterministic feeds the same facts in different orders and
// requires identical results, evidence order included.
func TestEvaluateRulesIsDeterministic(t *testing.T) {
	first := testModule("b", "example.com/b", "1.20")
	first.requirements = []ModuleRequirement{
		{Path: "go.uber.org/mock", Version: "v0.5.0"},
		{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
	}
	first.replacements = []ModuleReplacement{
		{Old: ModuleVersion{Path: "example.com/z"}, New: ModuleVersion{Path: "../z"}},
		{Old: ModuleVersion{Path: "example.com/a"}, New: ModuleVersion{Path: "../a"}},
	}
	second := testModule(".", "example.com/a/v1", "")
	modules := []module{first, second}
	directories := []string{"b/x/y/utils", "service", "b", ".", "a b/\n/common"}

	want, err := evaluateRules(t.Context(), bothTiers(t), modules, directories)
	if err != nil {
		t.Fatalf("evaluateRules() error = %v", err)
	}

	reversedModules := slices.Clone(modules)
	slices.Reverse(reversedModules)
	reversedDirectories := slices.Clone(directories)
	slices.Reverse(reversedDirectories)
	slices.Reverse(reversedModules[1].requirements)
	slices.Reverse(reversedModules[1].replacements)

	got, err := evaluateRules(t.Context(), bothTiers(t), reversedModules, reversedDirectories)
	if err != nil {
		t.Fatalf("evaluateRules() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("results differ for reordered input:\n%+v\n%+v", got, want)
	}

	for _, candidate := range want.Candidates {
		if !slices.IsSortedFunc(candidate.Evidence, compareEvidence) {
			t.Errorf("%s evidence is not sorted: %+v", candidate.Identity(), candidate.Evidence)
		}
	}
}

func TestEvaluateRulesRecordsARepeatedFactOnce(t *testing.T) {
	repeated := testModule(".", "example.com/a", "1.25")
	repeated.requirements = []ModuleRequirement{
		{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
		{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
	}

	result, err := evaluateRules(t.Context(), bothTiers(t), []module{repeated}, nil)
	if err != nil {
		t.Fatalf("evaluateRules() error = %v", err)
	}
	candidate, found := findCandidate(result, "spf13-idiomatic/no-heavy-test-frameworks")
	if !found {
		t.Fatal("no-heavy-test-frameworks emitted no candidate")
	}
	if len(candidate.Evidence) != 1 || candidate.Complies {
		t.Errorf("candidate = %+v, want one violating fact", candidate)
	}
}

func TestEvaluateRulesObservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := evaluateRules(ctx, bothTiers(t), nil, []string{"a"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("evaluateRules() error = %v, want context.Canceled", err)
	}
	if result.BundleVersion != "" || result.Candidates != nil || result.NotApplicable != nil {
		t.Errorf("evaluateRules() = %+v, want a zero Result", result)
	}
}

// TestEvaluateRulesCountsCheckedInputs pins what a candidate without evidence
// still says it examined: every parsed go.mod for a rule that needs one, and
// every package directory otherwise.
func TestEvaluateRulesCountsCheckedInputs(t *testing.T) {
	modules := []module{
		testModule(".", "example.com/app", "1.25"),
		testModule("tools", "example.com/app/tools", "1.25"),
	}
	directories := []string{".", "cmd/app", "internal/store"}

	result, err := evaluateRules(t.Context(), Profiles(), modules, directories)
	if err != nil {
		t.Fatalf("evaluateRules() error = %v", err)
	}
	if len(result.Candidates) != 8 {
		t.Fatalf("evaluateRules() emitted %d candidates, want 8", len(result.Candidates))
	}
	for _, candidate := range result.Candidates {
		rule, err := LookupRule(candidate.Identity())
		if err != nil {
			t.Fatalf("LookupRule(%s) error = %v", candidate.Identity(), err)
		}
		want := len(directories)
		if rule.Applicability == AppliesToGoMod {
			want = len(modules)
		}
		if candidate.Checked != want {
			t.Errorf("%s Checked = %d, want %d", candidate.Identity(), candidate.Checked, want)
		}
	}
}
