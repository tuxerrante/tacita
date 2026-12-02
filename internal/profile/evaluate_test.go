package profile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func validInput() Input {
	return Input{
		BundleVersion: BundleVersion,
		Tiers:         []Tier{TierGoCore, TierSpf13Idiomatic},
	}
}

func TestEvaluateRejectsUnknownSelection(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Input)
		want   error
	}{
		{"missing bundle version", func(i *Input) { i.BundleVersion = "" }, ErrUnknownVersion},
		{"other bundle version", func(i *Input) { i.BundleVersion = "profiles/v2" }, ErrUnknownVersion},
		{"profile version as bundle", func(i *Input) { i.BundleVersion = "go-core/v1" }, ErrUnknownVersion},
		{"no tier", func(i *Input) { i.Tiers = nil }, ErrInvalidInput},
		{"unknown tier", func(i *Input) { i.Tiers = []Tier{TierGoCore, "go-extra"} }, ErrUnknownTier},
		{"empty tier", func(i *Input) { i.Tiers = []Tier{""} }, ErrUnknownTier},
		{"repeated tier", func(i *Input) { i.Tiers = []Tier{TierGoCore, TierGoCore} }, ErrInvalidInput},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := validInput()
			tt.mutate(&input)

			result, err := Evaluate(t.Context(), input)
			if !errors.Is(err, tt.want) {
				t.Fatalf("Evaluate() error = %v, want %v", err, tt.want)
			}
			if !reflect.DeepEqual(result, Result{}) {
				t.Errorf("Evaluate() returned %+v alongside an error", result)
			}
		})
	}
}

func TestEvaluateRejectsPathsOutsideTheInputContract(t *testing.T) {
	goPaths := []struct {
		name string
		path string
	}{
		{"empty", ""},
		{"NUL byte", "a\x00b.go"},
		{"absolute", "/a.go"},
		{"empty segment", "a//b.go"},
		{"current-directory segment", "a/./b.go"},
		{"parent segment", "../b.go"},
		{"vendor segment", "vendor/x/y.go"},
		{"nested vendor segment", "tools/vendor/x/y.go"},
		{"vendor file name", "a/vendor"},
		{"testdata segment", "testdata/src/a/a.go"},
		{"nested testdata segment", "internal/lint/testdata/a.go"},
		{"not a .go path", "a/b.txt"},
		{"directory-shaped", "a/b.go/"},
	}
	for _, tt := range goPaths {
		t.Run(".go path "+tt.name, func(t *testing.T) {
			input := validInput()
			input.GoPaths = []string{"ok.go", tt.path}

			_, err := Evaluate(t.Context(), input)
			var invalid *InputError
			if !errors.Is(err, ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Value != tt.path {
				t.Fatalf("Evaluate() error = %v, want an InputError for %q", err, tt.path)
			}
		})
	}

	modPaths := []struct {
		name string
		path string
	}{
		{"empty", ""},
		{"other file name", "a/go.sum"},
		{"suffix only", "a/x-go.mod"},
		{"vendor segment", "vendor/example.com/x/go.mod"},
		{"testdata segment", "lint/testdata/mod/go.mod"},
		{"parent segment", "a/../go.mod"},
		{"trailing separator", "go.mod/"},
	}
	for _, tt := range modPaths {
		t.Run("go.mod path "+tt.name, func(t *testing.T) {
			input := validInput()
			input.ModFiles = []ModFile{{Path: tt.path, Data: []byte("module m\n")}}

			_, err := Evaluate(t.Context(), input)
			var invalid *InputError
			if !errors.Is(err, ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Value != tt.path {
				t.Fatalf("Evaluate() error = %v, want an InputError for %q", err, tt.path)
			}
		})
	}

	t.Run("repeated .go path", func(t *testing.T) {
		input := validInput()
		input.GoPaths = []string{"a/x.go", "b/y.go", "a/x.go"}

		if _, err := Evaluate(t.Context(), input); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("Evaluate() error = %v, want ErrInvalidInput", err)
		}
	})

	t.Run("repeated go.mod path", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{{Path: "a/go.mod"}, {Path: "go.mod"}, {Path: "a/go.mod"}}

		if _, err := Evaluate(t.Context(), input); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("Evaluate() error = %v, want ErrInvalidInput", err)
		}
	})
}

// TestBudgets pins each frozen budget at its limit and one past it. The limit
// itself is accepted by prepare, which runs before any helper, and one past it
// is a typed failure carrying the observed count.
func TestBudgets(t *testing.T) {
	modFiles := func(count int) []ModFile {
		files := make([]ModFile, count)
		for i := range files {
			files[i] = ModFile{Path: fmt.Sprintf("m%02d/go.mod", i)}
		}
		return files
	}
	goPaths := func(count int) []string {
		paths := make([]string, count)
		for i := range paths {
			paths[i] = fmt.Sprintf("p%06d/f.go", i)
		}
		return paths
	}

	t.Run("go.mod files at the limit", func(t *testing.T) {
		input := validInput()
		input.ModFiles = modFiles(MaxModFiles)

		_, files, _, err := prepare(input)
		if err != nil || len(files) != 32 {
			t.Fatalf("prepare() = %d files, %v, want 32 files", len(files), err)
		}
	})

	t.Run("go.mod files over the limit", func(t *testing.T) {
		input := validInput()
		input.ModFiles = modFiles(MaxModFiles + 1)

		_, err := Evaluate(t.Context(), input)
		var budget *BudgetError
		if !errors.Is(err, ErrBudgetExceeded) || !errors.As(err, &budget) {
			t.Fatalf("Evaluate() error = %v, want a BudgetError", err)
		}
		if *budget != (BudgetError{Budget: BudgetModFiles, Observed: 33, Limit: 32}) {
			t.Errorf("budget = %+v", *budget)
		}
	})

	t.Run("go.mod bytes at the limit", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{{Path: "go.mod", Data: make([]byte, MaxModFileBytes)}}

		if _, _, _, err := prepare(input); err != nil {
			t.Fatalf("prepare() error = %v, want a 1 MiB go.mod accepted", err)
		}
	})

	t.Run("go.mod bytes over the limit", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{
			{Path: "go.mod", Data: []byte("module m\n")},
			{Path: "big/go.mod", Data: make([]byte, MaxModFileBytes+1)},
		}

		_, err := Evaluate(t.Context(), input)
		var budget *BudgetError
		if !errors.Is(err, ErrBudgetExceeded) || !errors.As(err, &budget) {
			t.Fatalf("Evaluate() error = %v, want a BudgetError", err)
		}
		want := BudgetError{Budget: BudgetModFileBytes, Observed: 1<<20 + 1, Limit: 1 << 20, Path: "big/go.mod"}
		if *budget != want {
			t.Errorf("budget = %+v, want %+v", *budget, want)
		}
	})

	t.Run(".go paths at the limit", func(t *testing.T) {
		input := validInput()
		input.GoPaths = goPaths(MaxGoPaths)

		result, err := Evaluate(t.Context(), input)
		if err != nil {
			t.Fatalf("Evaluate() error = %v, want 100,000 .go paths accepted", err)
		}
		if len(result.Candidates) != 3 {
			t.Errorf("Evaluate() emitted %d candidates, want the 3 package-directory rules", len(result.Candidates))
		}
	})

	t.Run(".go paths over the limit", func(t *testing.T) {
		input := validInput()
		input.GoPaths = goPaths(MaxGoPaths + 1)

		_, err := Evaluate(t.Context(), input)
		var budget *BudgetError
		if !errors.Is(err, ErrBudgetExceeded) || !errors.As(err, &budget) {
			t.Fatalf("Evaluate() error = %v, want a BudgetError", err)
		}
		if *budget != (BudgetError{Budget: BudgetGoPaths, Observed: 100_001, Limit: 100_000}) {
			t.Errorf("budget = %+v", *budget)
		}
	})
}

func TestPackageDirectories(t *testing.T) {
	directories, err := packageDirectories([]string{
		"main.go",
		"cmd/tool/main.go",
		"cmd/tool/main_test.go",
		"only_tests/a_test.go",
		"only_tests/b_test.go",
		"mixed/_test.go",
		"mixed/x_test.go",
		"named_test.go/real.go",
		"a b/c\td/\xff\n.go",
		"-dash/.go",
		"deep/a/b/c/d.go",
		"cmd/tool/other.go",
		"docs/example.go.go",
	})
	if err != nil {
		t.Fatalf("packageDirectories() error = %v", err)
	}

	want := []string{"-dash", ".", "a b/c\td", "cmd/tool", "deep/a/b/c", "docs", "named_test.go"}
	if !slices.Equal(directories, want) {
		t.Errorf("packageDirectories() = %q, want %q", directories, want)
	}
}

// TestPrepareOrdersModFilesByModuleRoot covers the case where path order and
// module-root order disagree.
func TestPrepareOrdersModFilesByModuleRoot(t *testing.T) {
	input := validInput()
	input.Tiers = []Tier{TierSpf13Idiomatic, TierGoCore}
	input.ModFiles = []ModFile{{Path: "a/go.mod"}, {Path: "go.mod"}, {Path: "a-b/go.mod"}, {Path: "a/b/go.mod"}}

	tiers, files, _, err := prepare(input)
	if err != nil {
		t.Fatalf("prepare() error = %v", err)
	}

	var roots []string
	for _, file := range files {
		roots = append(roots, parentDirectory(file.Path))
	}
	if want := []string{".", "a", "a-b", "a/b"}; !slices.Equal(roots, want) {
		t.Errorf("module roots = %q, want %q", roots, want)
	}
	if len(tiers) != 2 || tiers[0].Tier != TierGoCore || tiers[1].Tier != TierSpf13Idiomatic {
		t.Errorf("tiers = %+v, want go-core then spf13-idiomatic whatever the input order", tiers)
	}
}

// TestEvaluateWithoutGoModNeedsNoHelper removes every executable from PATH: a
// commit without go.mod must still be evaluated, with the go.mod rules recorded
// as not applicable and no helper version reported.
func TestEvaluateWithoutGoModNeedsNoHelper(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	input := validInput()
	input.GoPaths = []string{"main.go", "internal/store/sql/db.go", "utils/strings.go", "service/api.go", "service/api_test.go"}

	result, err := Evaluate(t.Context(), input)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.HelperVersion != "" || result.BundleVersion != "profiles/v1" {
		t.Errorf("HelperVersion = %q, BundleVersion = %q", result.HelperVersion, result.BundleVersion)
	}

	wantNotApplicable := []NotApplicable{
		{Tier: TierGoCore, RuleID: "go-version-floor", Reason: ReasonNoGoMod},
		{Tier: TierGoCore, RuleID: "module-topology", Reason: ReasonNoGoMod},
		{Tier: TierGoCore, RuleID: "no-local-replace", Reason: ReasonNoGoMod},
		{Tier: TierGoCore, RuleID: "semantic-import-version", Reason: ReasonNoGoMod},
		{Tier: TierSpf13Idiomatic, RuleID: "no-heavy-test-frameworks", Reason: ReasonNoGoMod},
	}
	if !slices.Equal(result.NotApplicable, wantNotApplicable) {
		t.Errorf("NotApplicable = %+v, want %+v", result.NotApplicable, wantNotApplicable)
	}

	wantCandidates := map[string][]Evidence{
		"spf13-idiomatic/domain-over-layers":  {{Directory: "service", Violation: true}},
		"spf13-idiomatic/max-package-depth":   nil,
		"spf13-idiomatic/no-generic-packages": {{Directory: "utils", Violation: true}},
	}
	if len(result.Candidates) != len(wantCandidates) {
		t.Fatalf("Evaluate() emitted %d candidates, want %d", len(result.Candidates), len(wantCandidates))
	}
	for _, candidate := range result.Candidates {
		want, expected := wantCandidates[candidate.Identity()]
		if !expected || !slices.Equal(candidate.Evidence, want) {
			t.Errorf("%s evidence = %+v, want %+v", candidate.Identity(), candidate.Evidence, want)
		}
		if candidate.Complies != (len(want) == 0) {
			t.Errorf("%s Complies = %t", candidate.Identity(), candidate.Complies)
		}
	}
}

func TestEvaluateReportsMissingGo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	input := validInput()
	input.ModFiles = []ModFile{{Path: "go.mod", Data: []byte("module example.com/m\n")}}

	result, err := Evaluate(t.Context(), input)
	if !errors.Is(err, ErrHelperUnavailable) {
		t.Fatalf("Evaluate() error = %v, want ErrHelperUnavailable", err)
	}
	if !reflect.DeepEqual(result, Result{}) {
		t.Errorf("Evaluate() returned %+v alongside an error", result)
	}
}

func TestEvaluateReportsCancellationBeforeTheHelper(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	input := validInput()
	input.GoPaths = []string{"main.go"}

	if _, err := Evaluate(ctx, input); !errors.Is(err, context.Canceled) {
		t.Fatalf("Evaluate() error = %v, want context.Canceled", err)
	}
}

// installStandInGo puts an executable named go first on PATH. The stand-in is
// a shell script, so these tests cover how Evaluate drives and classifies a
// helper; they say nothing about the real Go command, which the helper tests
// exercise against the frozen toolchain.
func installStandInGo(t *testing.T, script string) {
	t.Helper()

	directory := t.TempDir()
	writeScript(t, filepath.Join(directory, "go"), script)
	t.Setenv("PATH", directory)
}

func writeScript(t *testing.T, path, script string) {
	t.Helper()

	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("no /bin/sh to run a stand-in helper: %v", err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatalf("writing a stand-in helper: %v", err)
	}
}

func TestEvaluateRejectsAnotherGoVersion(t *testing.T) {
	installStandInGo(t, `printf 'go1.26.9\n'`)

	input := validInput()
	input.ModFiles = []ModFile{{Path: "go.mod", Data: []byte("module example.com/m\n")}}

	_, err := Evaluate(t.Context(), input)
	var version *HelperVersionError
	if !errors.Is(err, ErrHelperVersion) || !errors.As(err, &version) {
		t.Fatalf("Evaluate() error = %v, want a HelperVersionError", err)
	}
	if version.Observed != "go1.26.9" || version.Required != "go1.27.0" {
		t.Errorf("version = %+v, want observed go1.26.9 and required go1.27.0", version)
	}
}

// TestEvaluateDrivesTheHelperPerModFile runs the whole evaluation against a
// stand-in that answers the version query with the frozen version and echoes
// the first line of the blob as the module path.
func TestEvaluateDrivesTheHelperPerModFile(t *testing.T) {
	installStandInGo(t, strings.Join([]string{
		`if [ "$1" = env ]; then printf 'go1.27.0\n'; exit 0; fi`,
		`IFS= read -r line < "$4"`,
		`if [ "$line" = bad ]; then printf 'go: errors parsing go.mod\n' >&2; exit 1; fi`,
		`if [ "$line" = odd ]; then printf '{"Module":{"Path":"m"},"Sum":1}'; exit 0; fi`,
		`printf '{"Module":{"Path":"%s"},"Go":"1.25"}' "$line"`,
	}, "\n"))

	t.Run("candidates", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{
			{Path: "tools/go.mod", Data: []byte("example.com/app/tools\n")},
			{Path: "go.mod", Data: []byte("example.com/app\n")},
		}
		input.GoPaths = []string{"main.go", "tools/gen/main.go"}

		result, err := Evaluate(t.Context(), input)
		if err != nil {
			t.Fatalf("Evaluate() error = %v", err)
		}
		if result.HelperVersion != "go1.27.0" {
			t.Errorf("HelperVersion = %q, want go1.27.0", result.HelperVersion)
		}
		if len(result.Candidates) != 8 || len(result.NotApplicable) != 0 {
			t.Fatalf("Evaluate() = %d candidates and %d not-applicable records, want 8 and 0",
				len(result.Candidates), len(result.NotApplicable))
		}

		topology, _ := findCandidate(result, "go-core/module-topology")
		want := []Evidence{
			{ModuleRoot: ".", ModulePath: "example.com/app"},
			{ModuleRoot: "tools", ModulePath: "example.com/app/tools"},
		}
		if !slices.Equal(topology.Evidence, want) {
			t.Errorf("module-topology evidence = %+v, want %+v", topology.Evidence, want)
		}

		again, err := Evaluate(t.Context(), input)
		if err != nil || !reflect.DeepEqual(again, result) {
			t.Errorf("a second Evaluate() differs: %v\n%+v\n%+v", err, again, result)
		}
	})

	t.Run("duplicate module path", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{
			{Path: "b/go.mod", Data: []byte("example.com/app\n")},
			{Path: "a/go.mod", Data: []byte("example.com/app\n")},
		}

		_, err := Evaluate(t.Context(), input)
		var duplicate *DuplicateModulePathError
		if !errors.As(err, &duplicate) || duplicate.First != "a" || duplicate.Second != "b" {
			t.Fatalf("Evaluate() error = %v, want a DuplicateModulePathError at a and b", err)
		}
	})

	t.Run("malformed go.mod names its path", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{
			{Path: "go.mod", Data: []byte("example.com/app\n")},
			{Path: "x y/go.mod", Data: []byte("bad\n")},
		}

		_, err := Evaluate(t.Context(), input)
		var malformed *MalformedGoModError
		if !errors.Is(err, ErrMalformedGoMod) || !errors.As(err, &malformed) {
			t.Fatalf("Evaluate() error = %v, want a MalformedGoModError", err)
		}
		if malformed.Path != "x y/go.mod" || !strings.Contains(string(malformed.Stderr()), "errors parsing") {
			t.Errorf("malformed = %+v, stderr %q", malformed, malformed.Stderr())
		}
		if strings.Contains(err.Error(), "errors parsing") {
			t.Errorf("error message renders helper stderr: %q", err.Error())
		}
	})

	t.Run("unexpected JSON names its path", func(t *testing.T) {
		input := validInput()
		input.ModFiles = []ModFile{{Path: "sub/go.mod", Data: []byte("odd\n")}}

		_, err := Evaluate(t.Context(), input)
		var unexpected *HelperOutputError
		if !errors.Is(err, ErrUnexpectedHelperOutput) || !errors.As(err, &unexpected) || unexpected.Path != "sub/go.mod" {
			t.Fatalf("Evaluate() error = %v, want a HelperOutputError for sub/go.mod", err)
		}
	})
}
