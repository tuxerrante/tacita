package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tuxerrante/tacita/internal/gitlog"
	"github.com/tuxerrante/tacita/internal/profile"
	"github.com/tuxerrante/tacita/internal/report"
)

const (
	regularMode = "100644"
	linkMode    = "120000"
	gitlinkMode = "160000"

	rootGoMod = "module example.com/root\n\ngo 1.25\n"
	// standInModule answers the version query with the frozen toolchain and
	// parses every go.mod as a module whose path is the blob's first line.
	standInModule = `case "$1" in
env) printf 'go1.27.0\n' ;;
mod) IFS= read -r line < "$4"; printf '{"Module":{"Path":"%s"},"Go":"1.25"}\n' "$line" ;;
esac`
)

var bothTiers = []profile.Tier{profile.TierGoCore, profile.TierSpf13Idiomatic}

// treeFile is one entry of a test commit's tree. A gitlink's content is the
// commit it names.
type treeFile struct {
	mode    string
	path    string
	content string
}

func file(path string, content string) treeFile {
	return treeFile{mode: regularMode, path: path, content: content}
}

// newTree builds a bare repository whose single commit holds files, and
// returns its path and the commit.
func newTree(t *testing.T, files ...treeFile) (string, string) {
	t.Helper()

	repository := filepath.Join(t.TempDir(), "tree")
	runGit(t, "", "init", "--quiet", "--bare", "--object-format=sha1", repository)

	var stream strings.Builder
	stream.WriteString("commit refs/heads/main\n")
	stream.WriteString("committer Tacita Test <tacita@example.invalid> 1700000000 +0000\n")
	stream.WriteString("data 4\ntree\n")
	for _, entry := range files {
		if entry.mode == gitlinkMode {
			fmt.Fprintf(&stream, "M %s %s %s\n", entry.mode, entry.content, entry.path)
			continue
		}
		fmt.Fprintf(&stream, "M %s inline %s\ndata %d\n%s\n", entry.mode, entry.path, len(entry.content), entry.content)
	}
	stream.WriteString("\n")
	runGit(t, stream.String(), "-C", repository, "fast-import", "--quiet")

	return repository, runGit(t, "", "-C", repository, "rev-parse", "refs/heads/main")
}

// requireFrozenGo skips a test that runs the real Go helper unless the Go
// command on PATH is the frozen toolchain: any other one is not the contract's
// parser, so passing against it would prove nothing.
func requireFrozenGo(t *testing.T) {
	t.Helper()

	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("SKIPPED, not passed: no go executable on PATH, so the real `go mod edit -json` helper did not run: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), goPath, "env", "GOVERSION")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("go env GOVERSION: %v", err)
	}
	if observed := strings.TrimSpace(string(output)); observed != profile.HelperVersion {
		t.Skipf("SKIPPED, not passed: the Go helper is %s and the frozen helper is %s, so the real `go mod edit -json` helper did not run",
			observed, profile.HelperVersion)
	}
}

// installStandInGo puts a shell script named go first on PATH, ahead of the
// directories that hold Git. It covers how the command classifies a helper;
// the tests that call requireFrozenGo exercise the real Go command.
func installStandInGo(t *testing.T, script string) {
	t.Helper()

	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("SKIPPED, not passed: no /bin/sh to run a stand-in helper: %v", err)
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "go"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatalf("writing a stand-in helper: %v", err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// removeGoFromPath leaves only Git on PATH, so a run that reaches for the Go
// helper finds none.
func removeGoFromPath(t *testing.T) {
	t.Helper()

	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatalf("locating git: %v", err)
	}
	directory := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(directory, "git")); err != nil {
		t.Fatalf("linking git: %v", err)
	}
	t.Setenv("PATH", directory)
}

func requestFor(repository string, tiers ...profile.Tier) profileRequest {
	return profileRequest{
		path:     repository,
		revision: "refs/heads/main",
		tiers:    tiers,
		limits:   frozenProfileLimits(),
		study:    func(string) bool { return false },
	}
}

// completeProfile runs one request and decodes its complete report.
func completeProfile(t *testing.T, request profileRequest) report.Report {
	t.Helper()

	encoded, err := profileReport(t.Context(), request)
	if err != nil {
		t.Fatalf("profileReport() error = %v", err)
	}
	decoded, err := report.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if decoded.Kind != "profile" || decoded.Status != "complete" || decoded.Failure != nil {
		t.Fatalf("report = %s %s, failure %+v; want a complete profile report", decoded.Kind, decoded.Status, decoded.Failure)
	}

	return decoded
}

// failedProfile runs one request and decodes its failed report, which must
// carry code and the limitations of a run outside the study, and hold no
// profile record, gate, or budget.
func failedProfile(t *testing.T, request profileRequest, code string) report.Failure {
	t.Helper()

	encoded, err := profileReport(t.Context(), request)
	if err != nil {
		t.Fatalf("profileReport() error = %v, want a failed report", err)
	}
	decoded, err := report.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if decoded.Kind != "profile" || decoded.Status != "failed" || decoded.Failure == nil {
		t.Fatalf("report = %s %s, failure %+v; want a failed profile report", decoded.Kind, decoded.Status, decoded.Failure)
	}
	if decoded.Failure.Code != code || decoded.Failure.Operation != "profile" {
		t.Errorf("failure = %+v, want code %s", decoded.Failure, code)
	}
	if len(decoded.Profiles)+len(decoded.Gates)+len(decoded.Budgets) != 0 {
		t.Errorf("failed report holds %d profiles, %d gates, %d budgets",
			len(decoded.Profiles), len(decoded.Gates), len(decoded.Budgets))
	}
	if want := profileLimitations(false); !slices.Equal(decoded.Limitations, want) {
		t.Errorf("failed report limitations = %v, want %v", decoded.Limitations, want)
	}
	if decoded.Tool.GoHelperVersion != nil {
		t.Errorf("failed report names helper %q", *decoded.Tool.GoHelperVersion)
	}

	return *decoded.Failure
}

// profileText renders one record of a decoded report.
func profileText(t *testing.T, decoded report.Report, tier string, ruleID string) string {
	t.Helper()

	for _, record := range decoded.Profiles {
		if record.Tier == tier && record.RuleID == ruleID {
			var text bytes.Buffer
			if err := report.RenderProfileText(&text, record); err != nil {
				t.Fatalf("RenderProfileText() error = %v", err)
			}
			return text.String()
		}
	}
	t.Fatalf("report holds no %s/%s record", tier, ruleID)
	return ""
}

func wantLines(t *testing.T, text string, lines ...string) {
	t.Helper()

	for _, line := range lines {
		if !strings.Contains(text, line+"\n") {
			t.Errorf("text lacks line %q:\n%s", line, text)
		}
	}
}

// observedBudgets returns the counted budget observations by ID and checks
// that the report holds exactly the profile budget table.
func observedBudgets(t *testing.T, decoded report.Report) map[string]int64 {
	t.Helper()

	specs := report.FrozenProfileBudgets()
	if len(decoded.Budgets) != len(specs) {
		t.Fatalf("budgets = %d, want the profile table's %d", len(decoded.Budgets), len(specs))
	}
	observed := make(map[string]int64)
	for _, budget := range decoded.Budgets {
		if budget.Observed != nil {
			observed[budget.ID] = *budget.Observed
		}
	}

	return observed
}

func applicable(decoded report.Report) []string {
	var rules []string
	for _, record := range decoded.Profiles {
		if record.Applicable {
			rules = append(rules, record.Tier+"/"+record.RuleID)
		}
	}
	return rules
}

func wantGate(t *testing.T, decoded report.Report, outcome string, metric float64) {
	t.Helper()

	if len(decoded.Gates) != 1 {
		t.Fatalf("gates = %+v, want the profile-wide gate", decoded.Gates)
	}
	gate := decoded.Gates[0]
	if gate.ID != "applicable_profile_candidates" || gate.Outcome != outcome || gate.Metric.Value == nil ||
		float64(*gate.Metric.Value) != metric || gate.ConfigurationID != nil {
		t.Errorf("gate = %+v, want %s on %v", gate, outcome, metric)
	}
}

func TestProfileEvaluatesARootModule(t *testing.T) {
	requireFrozenGo(t)
	repository, tip := newTree(t,
		file("go.mod", rootGoMod),
		file("main.go", "package main\n"),
		file("cmd/c.go", "package cmd\n"),
		file("internal/a/b/c/c.go", "package c\n"),
		file("utils/u.go", "package utils\n"),
		file("service/s.go", "package service\n"),
		file("docs/only_test.go", "package docs\n"),
		file("README.md", "readme\n"),
	)

	decoded := completeProfile(t, requestFor(repository, bothTiers...))

	if decoded.Repository.ResolvedCommit != tip || decoded.Repository.RootCommit != tip ||
		decoded.Repository.ReachableCommits != 1 || decoded.Repository.FirstParentEvents != 1 {
		t.Errorf("repository = %+v", decoded.Repository)
	}
	if helper := decoded.Tool.GoHelperVersion; helper == nil || *helper != "go1.27.0" {
		t.Errorf("go_helper_version = %v, want go1.27.0", helper)
	}
	if len(decoded.Profiles) != 8 || len(applicable(decoded)) != 8 {
		t.Errorf("profiles = %d, applicable %v; want all eight", len(decoded.Profiles), applicable(decoded))
	}
	wantGate(t, decoded, "pass", 8)
	if want := []string{"linux_amd64_only", "profile_policy_opinion", "sha1_only"}; !slices.Equal(decoded.Limitations, want) {
		t.Errorf("limitations = %v, want %v", decoded.Limitations, want)
	}

	observed := observedBudgets(t, decoded)
	want := map[string]int64{
		"profile_go_mod_bytes": int64(len(rootGoMod)), "profile_go_mod_files": 1, "profile_go_paths": 6,
		"report_rows": 8 + 1 + 3,
	}
	for id, value := range want {
		if observed[id] != value {
			t.Errorf("budget %s observed %d, want %d", id, observed[id], value)
		}
	}
	if len(observed) != len(want) {
		t.Errorf("observed budgets = %v, want exactly %v", observed, want)
	}

	wantLines(t, profileText(t, decoded, "go-core", "module-topology"),
		"  source_url: \"https://go.dev/ref/mod\"", "  source_commit: (none)", "  current_tree: complies", "  evidence: 1",
		`    fact: module_root="." module_path="example.com/root"`)
	wantLines(t, profileText(t, decoded, "go-core", "go-version-floor"),
		"  current_tree: complies", `    fact: module_root="." go_directive="1.25"`)
	wantLines(t, profileText(t, decoded, "go-core", "no-local-replace"),
		"  current_tree: complies", "  checked: 1 go_mod_files", "  evidence: 0")
	wantLines(t, profileText(t, decoded, "go-core", "semantic-import-version"),
		"  current_tree: complies", `    fact: module_root="." module_path="example.com/root"`)
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "max-package-depth"),
		"  source_commit: e67851cfcca008592c7c4965b8220c7cb37e2f1c", "  current_tree: exceptions", "  evidence: 1",
		`    exception: module_root="." directory="internal/a/b/c" depth=3`)
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "domain-over-layers"),
		"  current_tree: exceptions", `    exception: directory="service"`)
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "no-generic-packages"),
		"  current_tree: exceptions", `    exception: directory="utils"`)
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "no-heavy-test-frameworks"), "  current_tree: complies", "  evidence: 0")

	wantDeterministicFormats(t, repository)
}

func TestProfileEvaluatesNestedModules(t *testing.T) {
	requireFrozenGo(t)
	tools := "module example.com/root/tools/v1\n\ngo 1.21\n\n" +
		"require github.com/onsi/ginkgo/v2 v2.1.0\n" +
		"require github.com/onsi/ginkgo/v2 v2.1.0\n" +
		"require github.com/onsi/ginkgonot v1.0.0\n\n" +
		"replace example.com/x => ../x\n" +
		"replace example.com/y v1.0.0 => example.com/z v1.2.0\n"
	repository, _ := newTree(t,
		file("go.mod", rootGoMod),
		file("main.go", "package main\n"),
		file("tools/go.mod", tools),
		file("tools/gen/deep/er/x.go", "package er\n"),
	)

	decoded := completeProfile(t, requestFor(repository, bothTiers...))

	observed := observedBudgets(t, decoded)
	if observed["profile_go_mod_files"] != 2 || observed["profile_go_mod_bytes"] != int64(len(tools)) {
		t.Errorf("go.mod budgets observed %v, want 2 files and the largest of %d bytes", observed, len(tools))
	}
	wantLines(t, profileText(t, decoded, "go-core", "module-topology"),
		"  current_tree: complies", "  evidence: 2",
		`    fact: module_root="." module_path="example.com/root"`,
		`    fact: module_root="tools" module_path="example.com/root/tools/v1"`)
	wantLines(t, profileText(t, decoded, "go-core", "go-version-floor"),
		"  current_tree: exceptions",
		`    fact: module_root="." go_directive="1.25"`,
		`    exception: module_root="tools" go_directive="1.21"`)
	wantLines(t, profileText(t, decoded, "go-core", "no-local-replace"),
		"  current_tree: exceptions", "  evidence: 2",
		`    exception: module_root="tools" replacement.old_path="example.com/x" replacement.old_version="" `+
			`replacement.new_path="../x" replacement.new_version=""`,
		`    fact: module_root="tools" replacement.old_path="example.com/y" replacement.old_version="v1.0.0" `+
			`replacement.new_path="example.com/z" replacement.new_version="v1.2.0"`)
	wantLines(t, profileText(t, decoded, "go-core", "semantic-import-version"),
		"  current_tree: exceptions", `    exception: module_root="tools" module_path="example.com/root/tools/v1"`)
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "max-package-depth"),
		"  current_tree: exceptions", "  evidence: 1", `    exception: module_root="tools" directory="tools/gen/deep/er" depth=3`)
	// The requirement the go.mod repeats verbatim is one fact.
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "no-heavy-test-frameworks"),
		"  current_tree: exceptions", "  evidence: 1",
		`    exception: module_root="tools" requirement.path="github.com/onsi/ginkgo/v2" requirement.version="v2.1.0"`)
}

func TestProfileWithoutGoModNeedsNoHelper(t *testing.T) {
	repository, _ := newTree(t, file("main.go", "package main\n"), file("pkg/x.go", "package pkg\n"))
	removeGoFromPath(t)

	tests := []struct {
		name       string
		tiers      []profile.Tier
		records    int
		applicable []string
		outcome    string
	}{
		{
			name: "both tiers", tiers: bothTiers, records: 8, outcome: "pass",
			applicable: []string{
				"spf13-idiomatic/domain-over-layers", "spf13-idiomatic/max-package-depth",
				"spf13-idiomatic/no-generic-packages",
			},
		},
		{name: "go-core only", tiers: []profile.Tier{profile.TierGoCore}, records: 4, outcome: "fail"},
		{
			name: "spf13-idiomatic only", tiers: []profile.Tier{profile.TierSpf13Idiomatic}, records: 4, outcome: "pass",
			applicable: []string{
				"spf13-idiomatic/domain-over-layers", "spf13-idiomatic/max-package-depth",
				"spf13-idiomatic/no-generic-packages",
			},
		},
		{
			// The order of the flags does not order the report.
			name: "tiers in reverse", tiers: []profile.Tier{profile.TierSpf13Idiomatic, profile.TierGoCore}, records: 8, outcome: "pass",
			applicable: []string{
				"spf13-idiomatic/domain-over-layers", "spf13-idiomatic/max-package-depth",
				"spf13-idiomatic/no-generic-packages",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decoded := completeProfile(t, requestFor(repository, tt.tiers...))

			if len(decoded.Profiles) != tt.records || !slices.Equal(applicable(decoded), tt.applicable) {
				t.Errorf("profiles = %d, applicable %v; want %d and %v",
					len(decoded.Profiles), applicable(decoded), tt.records, tt.applicable)
			}
			if decoded.Tool.GoHelperVersion != nil {
				t.Errorf("go_helper_version = %q without a go.mod", *decoded.Tool.GoHelperVersion)
			}
			wantGate(t, decoded, tt.outcome, float64(len(tt.applicable)))
			for _, record := range decoded.Profiles {
				if record.Applicable {
					continue
				}
				if record.NotApplicableReason == nil || *record.NotApplicableReason != "profile_not_applicable" ||
					record.Complies != nil || record.Checked != nil || len(record.Evidence) != 0 {
					t.Errorf("not applicable record = %+v", record)
				}
			}
			observed := observedBudgets(t, decoded)
			if observed["profile_go_mod_files"] != 0 || observed["profile_go_mod_bytes"] != 0 || observed["profile_go_paths"] != 2 {
				t.Errorf("observed = %v, want no go.mod and two .go paths", observed)
			}
		})
	}

	// A module-less tree's package directories have no module root, so no
	// directory has a depth to violate.
	decoded := completeProfile(t, requestFor(repository, profile.TierSpf13Idiomatic))
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "max-package-depth"), "  current_tree: complies", "  evidence: 0")
}

func TestProfileWithoutGoFiles(t *testing.T) {
	empty, _ := newTree(t, file("README.md", "readme\n"))
	decoded := completeProfile(t, requestFor(empty, bothTiers...))
	if len(decoded.Profiles) != 8 || len(applicable(decoded)) != 0 {
		t.Errorf("profiles = %d, applicable %v; want eight records and none applicable", len(decoded.Profiles), applicable(decoded))
	}
	wantGate(t, decoded, "fail", 0)

	moduleOnly, _ := newTree(t, file("go.mod", "example.com/only\n"), file("docs/only_test.go", "package docs\n"))
	installStandInGo(t, standInModule)
	decoded = completeProfile(t, requestFor(moduleOnly, bothTiers...))
	want := []string{
		"go-core/go-version-floor", "go-core/module-topology", "go-core/no-local-replace",
		"go-core/semantic-import-version", "spf13-idiomatic/no-heavy-test-frameworks",
	}
	if !slices.Equal(applicable(decoded), want) {
		t.Errorf("applicable = %v, want the go.mod rules %v", applicable(decoded), want)
	}
	if helper := decoded.Tool.GoHelperVersion; helper == nil || *helper != report.ProfileHelperVersion {
		t.Errorf("go_helper_version = %v, want the frozen helper", helper)
	}
	wantGate(t, decoded, "pass", 5)
	wantLines(t, profileText(t, decoded, "go-core", "module-topology"),
		`    fact: module_root="." module_path="example.com/only"`)
}

func TestProfileExcludesVendorAndGitlinks(t *testing.T) {
	repository, _ := newTree(t,
		file("main.go", "package main\n"),
		file("vendor/example.com/x/go.mod", "not a go.mod {{{\n"),
		file("vendor/example.com/x/x.go", "package x\n"),
		file("tools/vendor/y/go.mod", "not a go.mod {{{\n"),
		file("tools/vendor/y/utils/y.go", "package utils\n"),
		treeFile{mode: gitlinkMode, path: "modules/sub", content: strings.Repeat("1", 40)},
		treeFile{mode: gitlinkMode, path: "go.mod", content: strings.Repeat("2", 40)},
	)
	removeGoFromPath(t)

	decoded := completeProfile(t, requestFor(repository, bothTiers...))

	observed := observedBudgets(t, decoded)
	if observed["profile_go_mod_files"] != 0 || observed["profile_go_paths"] != 1 {
		t.Errorf("observed = %v, want no go.mod and one .go path", observed)
	}
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "no-generic-packages"), "  current_tree: complies", "  evidence: 0")
	wantLines(t, profileText(t, decoded, "go-core", "module-topology"), "  applicable: false")
}

// TestProfileExcludesTestdata pins that fixtures below a `testdata` directory
// are no profile input: a malformed go.mod there is never parsed, nothing
// there counts against a budget, and its directories are no package
// directories. A name that merely contains `testdata` is ordinary input.
func TestProfileExcludesTestdata(t *testing.T) {
	repository, _ := newTree(t,
		file("main.go", "package main\n"),
		file("testdata/mod/go.mod", "not a go.mod {{{\n"),
		file("testdata/src/a/b/c/d/deep.go", "package d\n"),
		file("lint/testdata/utils/u.go", "package utils\n"),
		file("mytestdata/utils/u.go", "package utils\n"),
	)
	removeGoFromPath(t)

	decoded := completeProfile(t, requestFor(repository, bothTiers...))

	observed := observedBudgets(t, decoded)
	if observed["profile_go_mod_files"] != 0 || observed["profile_go_paths"] != 2 {
		t.Errorf("observed = %v, want no go.mod and two .go paths", observed)
	}
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "no-generic-packages"),
		"  current_tree: exceptions", "  evidence: 1", `    exception: directory="mytestdata/utils"`)
	wantLines(t, profileText(t, decoded, "go-core", "module-topology"), "  applicable: false")
}

func TestProfileDoesNotReadSymbolicLinks(t *testing.T) {
	repository, _ := newTree(t,
		file("real.mod", rootGoMod),
		file("lib/real.go", "package lib\n"),
		treeFile{mode: linkMode, path: "go.mod", content: "real.mod"},
		treeFile{mode: linkMode, path: "utils/link.go", content: "../lib/real.go"},
	)
	removeGoFromPath(t)

	decoded := completeProfile(t, requestFor(repository, bothTiers...))

	observed := observedBudgets(t, decoded)
	if observed["profile_go_mod_files"] != 0 || observed["profile_go_mod_bytes"] != 0 || observed["profile_go_paths"] != 1 {
		t.Errorf("observed = %v, want the links counted as neither a go.mod nor a .go path", observed)
	}
	wantLines(t, profileText(t, decoded, "go-core", "module-topology"), "  applicable: false")
	// The linked `.go` path makes no package directory of `utils`.
	wantLines(t, profileText(t, decoded, "spf13-idiomatic", "no-generic-packages"), "  current_tree: complies", "  evidence: 0")
}

func TestProfileFailsOnInputTheRealHelperRejects(t *testing.T) {
	requireFrozenGo(t)

	malformed, _ := newTree(t, file("go.mod", "not a go.mod {{{\n"), file("main.go", "package main\n"))
	failure := failedProfile(t, requestFor(malformed, bothTiers...), "malformed_profile_input")
	if failure.Observed != nil || failure.Limit != nil || failure.DiagnosticDigest != nil {
		t.Errorf("failure = %+v, want no limit data", failure)
	}

	duplicate, _ := newTree(t, file("a/go.mod", rootGoMod), file("b/go.mod", rootGoMod))
	failedProfile(t, requestFor(duplicate, profile.TierGoCore), "malformed_profile_input")
}

func TestProfileClassifiesHelperFailures(t *testing.T) {
	repository, _ := newTree(t, file("a/go.mod", "example.com/same\n"), file("b/go.mod", "example.com/same\n"))
	single, _ := newTree(t, file("go.mod", "example.com/single\n"))

	tests := []struct {
		name       string
		repository string
		script     string
		code       string
	}{
		{name: "duplicate module paths", repository: repository, script: standInModule, code: "malformed_profile_input"},
		{
			name: "rejected go.mod", repository: single, code: "malformed_profile_input",
			script: `case "$1" in env) printf 'go1.27.0\n' ;; mod) printf 'input.mod:1: secret\n' >&2; exit 1 ;; esac`,
		},
		{
			name: "no module path", repository: single, code: "malformed_profile_input",
			script: `case "$1" in env) printf 'go1.27.0\n' ;; mod) printf '{"Module":{"Path":""}}\n' ;; esac`,
		},
		{name: "another toolchain", repository: single, script: `printf 'go1.26.9\n'`, code: "profile_helper_failure"},
		{
			name: "helper exits unsuccessfully", repository: single, code: "profile_helper_failure",
			script: `case "$1" in env) printf 'go1.27.0\n' ;; mod) exit 2 ;; esac`,
		},
		{
			name: "undocumented JSON", repository: single, code: "profile_helper_failure",
			script: `case "$1" in env) printf 'go1.27.0\n' ;; mod) printf '{"Module":{"Path":"m"},"Surprise":1}\n' ;; esac`,
		},
		{
			name: "version query overflows its bound", repository: single, code: "profile_helper_failure",
			script: `while :; do printf '%04096d' 0; done`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installStandInGo(t, tt.script)

			failure := failedProfile(t, requestFor(tt.repository, bothTiers...), tt.code)

			if failure.Observed != nil || failure.Limit != nil {
				t.Errorf("failure = %+v, want no limit data", failure)
			}
		})
	}

	t.Run("no go executable", func(t *testing.T) {
		removeGoFromPath(t)
		failedProfile(t, requestFor(single, bothTiers...), "profile_helper_failure")
	})
}

func TestProfileFailsAtEachInputBudget(t *testing.T) {
	var manyModules []treeFile
	for index := range profile.MaxModFiles + 3 {
		manyModules = append(manyModules, file(fmt.Sprintf("m%02d/go.mod", index), "not parsed\n"))
	}
	overModFiles, _ := newTree(t, manyModules...)
	overModBytes, _ := newTree(t, file("go.mod", strings.Repeat("x", profile.MaxModFileBytes+1)))
	small, _ := newTree(t,
		file("a/go.mod", "12345\n"), file("b/go.mod", "1\n"),
		file("a.go", "package a\n"), file("b.go", "package a\n"), file("c.go", "package a\n"),
	)
	// A budget is refused before any go.mod is parsed, so no helper is needed.
	removeGoFromPath(t)

	limit := func(change func(*profileLimits)) profileLimits {
		limits := frozenProfileLimits()
		change(&limits)
		return limits
	}
	tests := []struct {
		name       string
		repository string
		limits     profileLimits
		code       string
		limit      int64
		observed   int64
	}{
		{
			name: "frozen go.mod file budget", repository: overModFiles, limits: frozenProfileLimits(),
			code: "budget_profile_go_mod_files", limit: 64, observed: 67,
		},
		{
			name: "frozen go.mod byte budget", repository: overModBytes, limits: frozenProfileLimits(),
			code: "budget_profile_go_mod_bytes", limit: 1 << 20, observed: 1<<20 + 1,
		},
		{
			name: "injected go.mod file budget", repository: small,
			limits: limit(func(l *profileLimits) { l.modFiles = 1 }),
			code:   "budget_profile_go_mod_files", limit: 64,
		},
		{
			name: "injected go.mod byte budget", repository: small,
			limits: limit(func(l *profileLimits) { l.modFileBytes = 5 }),
			code:   "budget_profile_go_mod_bytes", limit: 1 << 20,
		},
		{
			name: "injected .go path budget", repository: small,
			limits: limit(func(l *profileLimits) { l.goPaths = 2 }),
			code:   "budget_profile_go_paths", limit: 100_000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := requestFor(tt.repository, bothTiers...)
			request.limits = tt.limits

			failure := failedProfile(t, request, tt.code)

			if failure.Limit == nil || *failure.Limit != tt.limit {
				t.Errorf("failure limit = %v, want the frozen %d", failure.Limit, tt.limit)
			}
			switch {
			case tt.observed == 0 && failure.Observed != nil:
				t.Errorf("failure observed = %d, want none below the frozen limit", *failure.Observed)
			case tt.observed != 0 && (failure.Observed == nil || *failure.Observed != tt.observed):
				t.Errorf("failure observed = %v, want %d", failure.Observed, tt.observed)
			}
		})
	}

	t.Run("budgets at their limits pass", func(t *testing.T) {
		request := requestFor(small, profile.TierSpf13Idiomatic)
		request.limits = profileLimits{modFiles: 2, modFileBytes: 6, goPaths: 3}
		installStandInGo(t, standInModule)

		decoded := completeProfile(t, request)

		observed := observedBudgets(t, decoded)
		if observed["profile_go_mod_files"] != 2 || observed["profile_go_mod_bytes"] != 6 || observed["profile_go_paths"] != 3 {
			t.Errorf("observed = %v, want 2 files, 6 bytes, and 3 paths", observed)
		}
	})
}

// TestReadProfileInputCountsTheWholeTree pins that an exceeded input budget
// reports what the commit holds and not where reading would have stopped, and
// which budget a commit over several of them names.
func TestReadProfileInputCountsTheWholeTree(t *testing.T) {
	path, commit := newTree(t,
		file("a/go.mod", "12345\n"), file("b/go.mod", "1\n"), file("c/go.mod", "123456789\n"),
		file("a.go", "package a\n"), file("b.go", "package a\n"), file("c.go", "package a\n"),
		file("d.go", "package a\n"), file("testdata/e.go", "package a\n"),
	)
	repository, err := gitlog.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	tests := []struct {
		name   string
		limits profileLimits
		want   profile.BudgetError
	}{
		{
			name:   "go.mod files",
			limits: profileLimits{modFiles: 1, modFileBytes: 100, goPaths: 100},
			want:   profile.BudgetError{Budget: profile.BudgetModFiles, Observed: 3, Limit: 1},
		},
		{
			name:   "largest go.mod",
			limits: profileLimits{modFiles: 100, modFileBytes: 5, goPaths: 100},
			want:   profile.BudgetError{Budget: profile.BudgetModFileBytes, Observed: 10, Limit: 5},
		},
		{
			name:   ".go paths",
			limits: profileLimits{modFiles: 100, modFileBytes: 100, goPaths: 1},
			want:   profile.BudgetError{Budget: profile.BudgetGoPaths, Observed: 4, Limit: 1},
		},
		{
			name:   "every budget names go.mod files",
			limits: profileLimits{modFiles: 2, modFileBytes: 5, goPaths: 1},
			want:   profile.BudgetError{Budget: profile.BudgetModFiles, Observed: 3, Limit: 2},
		},
		{
			name:   "bytes before paths",
			limits: profileLimits{modFiles: 3, modFileBytes: 9, goPaths: 1},
			want:   profile.BudgetError{Budget: profile.BudgetModFileBytes, Observed: 10, Limit: 9},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := readProfileInput(t.Context(), repository, commit, tt.limits)

			var budget *profile.BudgetError
			if !errors.As(err, &budget) {
				t.Fatalf("readProfileInput() error = %v, want a BudgetError", err)
			}
			if *budget != tt.want {
				t.Errorf("budget = %+v, want %+v", *budget, tt.want)
			}
		})
	}

	input, err := readProfileInput(t.Context(), repository, commit, profileLimits{modFiles: 3, modFileBytes: 10, goPaths: 4})
	if err != nil {
		t.Fatalf("readProfileInput() at the limits error = %v", err)
	}
	if len(input.modFiles) != 3 || len(input.goPaths) != 4 || input.largestModFile != 10 {
		t.Errorf("input = %d go.mod, %d .go paths, largest %d, want 3, 4, and 10",
			len(input.modFiles), len(input.goPaths), input.largestModFile)
	}
}

// wantDeterministicFormats runs the command twice in each format and requires
// identical bytes, a canonical report, and its text rendering.
func wantDeterministicFormats(t *testing.T, repository string) {
	t.Helper()

	outputs := make(map[string]string)
	for _, format := range []string{"json", "text"} {
		for range 2 {
			var stdout bytes.Buffer
			args := []string{
				"profile", "--revision", "refs/heads/main", "--tier", "go-core", "--tier", "spf13-idiomatic",
				"--format", format, repository,
			}
			if err := run(t.Context(), args, &stdout); err != nil {
				t.Fatalf("run(%s) error = %v", format, err)
			}
			if previous, seen := outputs[format]; seen && previous != stdout.String() {
				t.Errorf("two %s runs of one commit produced different bytes", format)
			}
			outputs[format] = stdout.String()
		}
	}

	decoded, err := report.Decode([]byte(outputs["json"]))
	if err != nil {
		t.Fatalf("Decode(json output) error = %v", err)
	}
	var text bytes.Buffer
	if err := report.RenderText(&text, decoded); err != nil {
		t.Fatalf("RenderText() error = %v", err)
	}
	if outputs["text"] != text.String() {
		t.Error("text output is not the rendering of the JSON output")
	}
	if !strings.HasPrefix(outputs["text"], "schema: tacita.report/v1\nkind: profile\nstatus: "+decoded.Status+"\n") {
		t.Errorf("text output starts %q", outputs["text"][:min(len(outputs["text"]), 80)])
	}
}

func TestRunProfileWritesBothFormats(t *testing.T) {
	repository, _ := newTree(t, file("main.go", "package main\n"), file("utils/u.go", "package utils\n"))
	wantDeterministicFormats(t, repository)

	// The default format is JSON.
	var defaulted, explicit bytes.Buffer
	args := []string{"profile", "--tier", "spf13-idiomatic", "--revision", "refs/heads/main"}
	if err := run(t.Context(), slices.Concat(args, []string{repository}), &defaulted); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if err := run(t.Context(), slices.Concat(args, []string{"--format", "json", repository}), &explicit); err != nil {
		t.Fatalf("run(--format json) error = %v", err)
	}
	if defaulted.String() != explicit.String() || !strings.HasPrefix(defaulted.String(), `{"schema":"tacita.report/v1","kind":"profile"`) {
		t.Errorf("default output = %q", defaulted.String()[:min(defaulted.Len(), 80)])
	}

	for _, format := range []string{"json", "text"} {
		err := run(t.Context(), slices.Concat(args, []string{"--format", format, repository}), errorWriter{})
		if !errors.Is(err, errWrite) {
			t.Errorf("run(%s) to a failing writer error = %v, want errWrite", format, err)
		}
	}

	// A failed report is written in either format and is not an error.
	failing, _ := newTree(t, file("go.mod", "example.com/failing\n"))
	installStandInGo(t, `printf 'go1.26.9\n'`)
	var text bytes.Buffer
	if err := run(t.Context(), slices.Concat(args, []string{"--format", "text", failing}), &text); err != nil {
		t.Fatalf("run(failing) error = %v", err)
	}
	wantLines(t, text.String(), "status: failed", "failure", "  code: profile_helper_failure", `  operation: "profile"`)
}

func TestProfileDisclosesTheStudyOnlyAtItsCommit(t *testing.T) {
	repository, tip := newTree(t, file("main.go", "package main\n"))
	request := requestFor(repository, bothTiers...)
	request.study = func(commit string) bool { return commit == tip }

	decoded := completeProfile(t, request)

	want := []string{
		"evidence_metadata_confidential", "human_inspected_holdout", "linux_amd64_only", "profile_policy_opinion",
		"self_attested_freeze", "sha1_only", "single_configuration_holdout", "single_reviewer", "small_review_sample",
		"timing_label_coupling",
	}
	if !slices.Equal(decoded.Limitations, want) {
		t.Errorf("study limitations = %v, want %v", decoded.Limitations, want)
	}

	// A failed run at the study's commit discloses the same limitations, so
	// the evidence index records it as the study's report.
	request.limits.goPaths = 0
	encoded, err := profileReport(t.Context(), request)
	if err != nil {
		t.Fatalf("profileReport(over budget) error = %v, want a failed report", err)
	}
	failed, err := report.Decode(encoded)
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if failed.Status != "failed" || failed.Failure == nil || failed.Failure.Code != "budget_profile_go_paths" ||
		!slices.Equal(failed.Limitations, want) {
		t.Errorf("failed study report = %s, failure %+v, limitations %v; want the study limitations",
			failed.Status, failed.Failure, failed.Limitations)
	}

	if !isAdoptionStudyCommit(report.Proficiency().Commit) {
		t.Error("isAdoptionStudyCommit() does not recognize the frozen study commit")
	}
	for _, commit := range []string{tip, report.GolangTools().Commit, ""} {
		if isAdoptionStudyCommit(commit) {
			t.Errorf("isAdoptionStudyCommit(%q) = true", commit)
		}
	}
}

func TestProfileFailsBeforeTheChainWithoutAReport(t *testing.T) {
	repository, tip := newTree(t, file("main.go", "package main\n"))

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if encoded, err := profileReport(cancelled, requestFor(repository, bothTiers...)); !errors.Is(err, context.Canceled) || encoded != nil {
		t.Errorf("profileReport(cancelled) = %d bytes, %v; want context.Canceled and no report", len(encoded), err)
	}
	expired, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	if encoded, err := profileReport(expired, requestFor(repository, bothTiers...)); !errors.Is(err, context.DeadlineExceeded) || encoded != nil {
		t.Errorf("profileReport(expired) = %d bytes, %v; want context.DeadlineExceeded and no report", len(encoded), err)
	}

	tests := []struct {
		name     string
		path     string
		revision string
		want     error
	}{
		{name: "missing repository", path: filepath.Join(t.TempDir(), "missing"), revision: "HEAD"},
		{name: "absent revision", path: repository, revision: "refs/heads/absent"},
		{name: "option-like revision", path: repository, revision: "--all"},
		{name: "revision that names a tree", path: repository, revision: tip + "^{tree}"},
		{name: "empty revision", path: repository, revision: "", want: gitlog.ErrInvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := requestFor(tt.path, bothTiers...)
			request.revision = tt.revision

			encoded, err := profileReport(t.Context(), request)

			if err == nil || encoded != nil {
				t.Fatalf("profileReport() = %d bytes, %v; want an error and no report", len(encoded), err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("profileReport() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestProfileFailureFor(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		code     string
		observed int64
		limit    int64
	}{
		{
			name: "go.mod files", err: &profile.BudgetError{Budget: profile.BudgetModFiles, Observed: 65, Limit: 64},
			code: "budget_profile_go_mod_files", observed: 65, limit: 64,
		},
		{
			name: "go.mod bytes", err: fmt.Errorf("reading: %w", &profile.BudgetError{Budget: profile.BudgetModFileBytes, Observed: 1<<20 + 7, Limit: 1 << 20, Path: "go.mod"}),
			code: "budget_profile_go_mod_bytes", observed: 1<<20 + 7, limit: 1 << 20,
		},
		{
			name: ".go paths", err: &profile.BudgetError{Budget: profile.BudgetGoPaths, Observed: 100_001, Limit: 100_000},
			code: "budget_profile_go_paths", observed: 100_001, limit: 100_000,
		},
		{
			name: "a count the frozen limit allows is not recorded",
			err:  &profile.BudgetError{Budget: profile.BudgetGoPaths, Observed: 3, Limit: 2},
			code: "budget_profile_go_paths", limit: 100_000,
		},
		{
			name: "blob over the byte limit", err: &gitlog.BlobSizeLimitError{Size: 1<<20 + 1, Limit: 1 << 20},
			code: "budget_profile_go_mod_bytes", observed: 1<<20 + 1, limit: 1 << 20,
		},
		{
			name: "helper stdout", err: &profile.HelperLimitError{Bound: profile.HelperBoundStdout, Limit: 16 << 20},
			code: "budget_profile_helper_stdout", limit: 16 << 20,
		},
		{
			name: "helper stderr", err: &profile.HelperLimitError{Bound: profile.HelperBoundStderr, Limit: 1 << 20},
			code: "budget_profile_helper_stderr", limit: 1 << 20,
		},
		{
			name: "helper elapsed", err: &profile.HelperLimitError{Bound: profile.HelperBoundElapsed, Limit: 10_000},
			code: "budget_profile_helper_elapsed", limit: 10_000_000_000,
		},
		{
			name: "version query stdout", err: &profile.HelperLimitError{Bound: profile.HelperBoundVersionStdout, Limit: 4 << 10},
			code: "profile_helper_failure",
		},
		{name: "unknown helper bound", err: &profile.HelperLimitError{Bound: "other"}, code: "profile_helper_failure"},
		{name: "malformed go.mod", err: &profile.MalformedGoModError{Path: "go.mod"}, code: "malformed_profile_input"},
		{name: "duplicate module path", err: &profile.DuplicateModulePathError{}, code: "malformed_profile_input"},
		{name: "missing Go", err: fmt.Errorf("%w: not found", profile.ErrHelperUnavailable), code: "profile_helper_failure"},
		{name: "helper version", err: &profile.HelperVersionError{Observed: "go1.26.9"}, code: "profile_helper_failure"},
		{name: "helper failure", err: &profile.HelperError{Operation: "parsing go.mod", Err: errors.New("exit status 2")}, code: "profile_helper_failure"},
		{name: "helper output", err: &profile.HelperOutputError{}, code: "profile_helper_failure"},
		{name: "elapsed budget", err: fmt.Errorf("parsing go.mod: %w", context.DeadlineExceeded), code: "budget_elapsed"},
		{name: "cancelled", err: context.Canceled, code: "cancelled"},
		{
			// A helper that failed because the run was stopped is a stopped run.
			name: "cancelled helper",
			err:  errors.Join(context.Canceled, &profile.HelperError{Operation: "parsing go.mod", Err: errors.New("killed")}),
			code: "cancelled",
		},
		{name: "incomplete repository", err: fmt.Errorf("tree: %w", gitlog.ErrIncompleteRepository), code: "incomplete_repository"},
		{name: "malformed Git output", err: fmt.Errorf("tree: %w", gitlog.ErrMalformedGitOutput), code: "malformed_git_output"},
		{name: "Git stdout", err: &gitlog.OutputLimitError{Stream: "stdout", Limit: 1 << 30}, code: "budget_git_stdout", limit: 1 << 30},
		{name: "report bytes", err: &report.LimitError{Code: "budget_report_bytes", Observed: 9, Limit: 8}, code: "budget_report_bytes", observed: 9, limit: 8},
	}
	tool := report.Tool{TacitaVersion: "test", TacitaBinarySHA256: strings.Repeat("a", 64), GitVersion: "2.55.0"}
	record := report.Repository{
		ObjectFormat: "sha1", RootCommit: strings.Repeat("1", 40), ResolvedCommit: strings.Repeat("2", 40),
		ReachableCommits: 2, FirstParentEvents: 2, SingleParentEvents: 1,
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failure, ok := profileFailureFor(tt.err)
			if !ok || failure.Code != tt.code || failure.Operation != "profile" {
				t.Fatalf("profileFailureFor() = %+v, %t, want %s", failure, ok, tt.code)
			}
			if (tt.observed == 0) != (failure.Observed == nil) || (failure.Observed != nil && *failure.Observed != tt.observed) {
				t.Errorf("observed = %v, want %d", failure.Observed, tt.observed)
			}
			if (tt.limit == 0) != (failure.Limit == nil) || (failure.Limit != nil && *failure.Limit != tt.limit) {
				t.Errorf("limit = %v, want %d", failure.Limit, tt.limit)
			}

			// The report contract accepts every failure the mapping names.
			encoded, err := failedProfileReport(tt.err, tool, record, profileLimitations(true))
			if err != nil {
				t.Fatalf("failedProfileReport() error = %v", err)
			}
			if _, err := report.Decode(encoded); err != nil {
				t.Errorf("Decode() error = %v", err)
			}
		})
	}

	for _, unnamed := range []error{
		errors.New("unexpected"),
		&profile.InputError{Field: ".go path", Value: "a/../b.go", Reason: "relative segment"},
		&profile.BudgetError{Budget: "other"},
		&profile.UnknownVersionError{Version: "profiles/v2"},
		&gitlog.ObjectTypeError{Type: "tree"},
	} {
		if failure, ok := profileFailureFor(unnamed); ok {
			t.Errorf("profileFailureFor(%v) = %+v, want no frozen code", unnamed, failure)
		}
		if encoded, err := failedProfileReport(unnamed, tool, record, nil); !errors.Is(err, unnamed) || encoded != nil {
			t.Errorf("failedProfileReport(%v) = %d bytes, %v; want the error and no report", unnamed, len(encoded), err)
		}
	}
}

func TestProfileErrorsHoldNoRepositoryText(t *testing.T) {
	hostile := "dir\x1b[31m/../secret.go"
	err := withoutRepositoryText(fmt.Errorf("evaluating: %w", &profile.InputError{
		Field: ".go path", Value: hostile, Reason: "relative segment",
	}))

	if !errors.Is(err, profile.ErrInvalidInput) {
		t.Errorf("withoutRepositoryText() error = %v, want profile.ErrInvalidInput", err)
	}
	if message := err.Error(); strings.Contains(message, "secret") || strings.Contains(message, "\x1b") ||
		!strings.Contains(message, ".go path: relative segment") {
		t.Errorf("message = %q, want the field and reason without the path", message)
	}

	other := errors.New("git failed")
	if got := withoutRepositoryText(other); !errors.Is(got, other) || got.Error() != other.Error() {
		t.Errorf("withoutRepositoryText(%v) = %v, want it unchanged", other, got)
	}
}

func TestProfileRecordsMapEveryRule(t *testing.T) {
	var result profile.Result
	for _, tier := range profile.Profiles() {
		for _, rule := range tier.Rules {
			if _, ok := ruleFactFields[rule.Identity()]; !ok {
				t.Errorf("rule %s has no evidence mapping", rule.Identity())
			}
			result.Candidates = append(result.Candidates, profile.Candidate{Tier: rule.Tier, RuleID: rule.ID, Complies: true})
		}
	}
	if len(ruleFactFields) != len(result.Candidates) {
		t.Errorf("evidence mapping names %d rules, the bundle holds %d", len(ruleFactFields), len(result.Candidates))
	}
	records, err := profileRecords(result)
	if err != nil || len(records) != len(result.Candidates) {
		t.Fatalf("profileRecords() = %d records, %v", len(records), err)
	}

	unknown := profile.Result{NotApplicable: []profile.NotApplicable{{Tier: profile.TierGoCore, RuleID: "no-such-rule"}}}
	if records, err := profileRecords(unknown); err == nil {
		t.Errorf("profileRecords(unknown rule) = %+v, want an error", records)
	}
	if facts, err := evidenceFacts("go-core/no-such-rule", nil); err == nil {
		t.Errorf("evidenceFacts(unknown rule) = %+v, want an error", facts)
	}
}

func TestEvidenceFactsCarryTheRulesFields(t *testing.T) {
	// The evaluation's order is kept, and only the rule's fields are carried.
	evaluated := []profile.Evidence{
		{ModuleRoot: "a", Directory: "a/x/y/z", Depth: 3, Violation: true},
		{ModuleRoot: "b", Directory: "b/x/y/z", Depth: 3, Violation: true},
	}

	facts, err := evidenceFacts("spf13-idiomatic/max-package-depth", evaluated)
	if err != nil {
		t.Fatalf("evidenceFacts() error = %v", err)
	}

	if len(facts) != 2 || *facts[0].ModuleRoot != "a" || *facts[1].ModuleRoot != "b" || *facts[0].Depth != 3 ||
		facts[0].ModulePath != nil || facts[0].Requirement != nil || !facts[0].Violation {
		t.Errorf("facts = %+v", facts)
	}

	// A rule's field is carried even when its value is empty.
	facts, err = evidenceFacts("go-core/go-version-floor", []profile.Evidence{{ModuleRoot: ".", Violation: true}})
	if err != nil || len(facts) != 1 || facts[0].GoDirective == nil || *facts[0].GoDirective != "" {
		t.Errorf("facts = %+v, %v; want an empty go directive", facts, err)
	}
}

func TestProfileSmallHelpers(t *testing.T) {
	for path, want := range map[string]bool{
		"go.mod": true, "a/b/go.mod": true, "a/go.mod/x": false, "ago.mod": false, "go.mod.bak": false, "a/xgo.mod": false,
	} {
		if got := isModFile(path); got != want {
			t.Errorf("isModFile(%q) = %t, want %t", path, got, want)
		}
	}
	if clampSize(7) != 7 || clampSize(^uint64(0)) <= 0 {
		t.Errorf("clampSize() = %d, %d", clampSize(7), clampSize(^uint64(0)))
	}

	var tiers tierList
	for _, value := range []string{"spf13-idiomatic", "go-core"} {
		if err := tiers.Set(value); err != nil {
			t.Fatalf("Set(%q) error = %v", value, err)
		}
	}
	if tiers.String() != "spf13-idiomatic,go-core" {
		t.Errorf("String() = %q", tiers.String())
	}
	if err := tiers.Set("go-core"); err == nil {
		t.Error("Set() accepted a repeated tier")
	}
	if err := tiers.Set("go-extra"); !errors.Is(err, profile.ErrUnknownTier) {
		t.Errorf("Set(unknown) error = %v, want profile.ErrUnknownTier", err)
	}

	if err := writeReport(&bytes.Buffer{}, []byte("{}\n"), formatText); !errors.Is(err, report.ErrDecode) {
		t.Errorf("writeReport(malformed, text) error = %v, want report.ErrDecode", err)
	}
}
