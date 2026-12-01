package profile

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// frozenHelper returns a helper bound to the real Go command when it is the
// frozen toolchain, with its private directories under a test directory the
// caller can inspect. Any other toolchain skips: its output is not the
// contract's parser, so passing against it would prove nothing.
func frozenHelper(t *testing.T) (*helper, string) {
	t.Helper()

	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("SKIPPED, not passed: no go executable on PATH, so the real `go mod edit -json` helper did not run: %v", err)
	}

	opened := newHelper(goPath)
	opened.tempRoot = t.TempDir()
	if err := opened.requireVersion(t.Context(), HelperVersion); err != nil {
		var version *HelperVersionError
		if errors.As(err, &version) {
			t.Skipf("SKIPPED, not passed: the Go helper is %s and the frozen helper is %s, so the real `go mod edit -json` helper did not run",
				version.Observed, version.Required)
		}
		t.Fatalf("requireVersion() error = %v", err)
	}
	return opened, opened.tempRoot
}

// standInHelper returns a helper bound to a shell script, for the bounds and
// exit classifications the real Go command cannot be made to produce on
// demand.
func standInHelper(t *testing.T, script string) (*helper, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "go")
	writeScript(t, path, script)

	opened := newHelper(path)
	opened.tempRoot = t.TempDir()
	return opened, opened.tempRoot
}

func requireEmptyDirectory(t *testing.T, directory string) {
	t.Helper()

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("reading %s: %v", directory, err)
	}
	if len(entries) != 0 {
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("temporary root still holds %q", names)
	}
}

func TestHelperBoundsAreTheDocumentedOnes(t *testing.T) {
	opened := newHelper("go")
	if opened.stdoutLimit != 16<<20 || opened.stderrLimit != 1<<20 || opened.elapsed != 10*time.Second {
		t.Errorf("helper bounds = %d, %d, %s, want 16 MiB, 1 MiB, 10s",
			opened.stdoutLimit, opened.stderrLimit, opened.elapsed)
	}
	if HelperVersion != "go1.27.0" {
		t.Errorf("HelperVersion = %q, want go1.27.0", HelperVersion)
	}
}

// TestHelperEnvironmentIsComplete pins the frozen parser settings and that
// every writable location the Go command knows sits inside the private
// directory.
func TestHelperEnvironmentIsComplete(t *testing.T) {
	got := helperEnvironment("/private/dir")
	want := []string{
		"GOTOOLCHAIN=local",
		"GOWORK=off",
		"GOPROXY=off",
		"GOSUMDB=off",
		"GOENV=off",
		"GOFLAGS=",
		"HOME=/private/dir/home",
		"XDG_CONFIG_HOME=/private/dir/home/.config",
		"GOCACHE=/private/dir/cache",
		"GOPATH=/private/dir/gopath",
	}
	if !slices.Equal(got, want) {
		t.Errorf("helperEnvironment() = %q, want %q", got, want)
	}
}

// TestHelperVersionQueryRunsTheRealGoCommand runs on every toolchain: it
// checks the version query, not the frozen parser.
func TestHelperVersionQueryRunsTheRealGoCommand(t *testing.T) {
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("SKIPPED, not passed: no go executable on PATH: %v", err)
	}
	opened := newHelper(goPath)
	opened.tempRoot = t.TempDir()

	if err := opened.requireVersion(t.Context(), runtime.Version()); err != nil {
		t.Fatalf("requireVersion(%s) error = %v", runtime.Version(), err)
	}

	err = opened.requireVersion(t.Context(), "go0.0.0")
	var version *HelperVersionError
	if !errors.Is(err, ErrHelperVersion) || !errors.As(err, &version) {
		t.Fatalf("requireVersion(go0.0.0) error = %v, want a HelperVersionError", err)
	}
	if version.Observed != runtime.Version() || version.Required != "go0.0.0" {
		t.Errorf("version = %+v", version)
	}
	requireEmptyDirectory(t, opened.tempRoot)
}

func TestFrozenHelperParsesGoMod(t *testing.T) {
	opened, tempRoot := frozenHelper(t)

	blob := []byte(`module example.com/app/v2

go 1.25rc1

toolchain go1.27.0

require (
	example.com/lib v1.2.3
	github.com/onsi/ginkgo/v2 v2.1.0 // indirect
)

exclude example.com/lib v1.0.0

replace example.com/a => ../a

replace example.com/b v1.0.0 => example.com/c v1.2.0

retract v2.0.0 // broken
`)

	got, err := opened.parse(t.Context(), blob)
	if err != nil {
		t.Fatalf("parse() error = %v", err)
	}
	want := goMod{
		modulePath:  "example.com/app/v2",
		goDirective: "1.25rc1",
		requirements: []ModuleRequirement{
			{Path: "example.com/lib", Version: "v1.2.3"},
			{Path: "github.com/onsi/ginkgo/v2", Version: "v2.1.0"},
		},
		replacements: []ModuleReplacement{
			{Old: ModuleVersion{Path: "example.com/a"}, New: ModuleVersion{Path: "../a"}},
			{
				Old: ModuleVersion{Path: "example.com/b", Version: "v1.0.0"},
				New: ModuleVersion{Path: "example.com/c", Version: "v1.2.0"},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parse() = %+v, want %+v", got, want)
	}
	requireEmptyDirectory(t, tempRoot)

	t.Run("no go directive", func(t *testing.T) {
		got, err := opened.parse(t.Context(), []byte("module example.com/bare\n"))
		if err != nil || got.modulePath != "example.com/bare" || got.goDirective != "" {
			t.Errorf("parse() = %+v, %v, want a module without a go directive", got, err)
		}
	})
}

func TestFrozenHelperRejectsMalformedGoMod(t *testing.T) {
	opened, tempRoot := frozenHelper(t)

	tests := []struct {
		name string
		blob string
	}{
		{"unknown directive", "module example.com/m\n\nnonsense here\n"},
		{"binary", "\x00\xff\xfe module"},
		{"invalid go version", "module example.com/m\n\ngo banana\n"},
		{"unterminated block", "module example.com/m\n\nrequire (\n"},
		{"no module directive", "go 1.25\n"},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := opened.parse(t.Context(), []byte(tt.blob))
			if !errors.Is(err, ErrMalformedGoMod) {
				t.Fatalf("parse() = %+v, %v, want ErrMalformedGoMod", got, err)
			}
			requireEmptyDirectory(t, tempRoot)
		})
	}
}

func TestFrozenHelperRemovesItsFilesOnCancellation(t *testing.T) {
	opened, tempRoot := frozenHelper(t)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := opened.parse(ctx, []byte("module example.com/m\n"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("parse() error = %v, want context.Canceled", err)
	}
	requireEmptyDirectory(t, tempRoot)
}

// TestFrozenHelperIsParseOnly gives the Go command every reason to reach for
// the network or the module cache: a newer toolchain line, which would trigger
// a toolchain download without GOTOOLCHAIN=local, and requirements on modules
// that exist nowhere. The parse must succeed, leave the blob byte-identical,
// and create no module cache.
func TestFrozenHelperIsParseOnly(t *testing.T) {
	opened, _ := frozenHelper(t)

	blob := []byte("module example.com/offline\n\ngo 1.99.0\n\ntoolchain go1.99.0\n\n" +
		"require tacita.invalid/never/published v1.2.3\n\n" +
		"replace tacita.invalid/never/published => tacita.invalid/fork v1.2.4\n")
	directory := t.TempDir()

	got, err := opened.parseIn(t.Context(), directory, blob)
	if err != nil {
		t.Fatalf("parseIn() error = %v", err)
	}
	if got.goDirective != "1.99.0" || len(got.requirements) != 1 || len(got.replacements) != 1 {
		t.Errorf("parseIn() = %+v", got)
	}

	after, err := os.ReadFile(filepath.Join(directory, "input.mod"))
	if err != nil || !bytes.Equal(after, blob) {
		t.Errorf("the blob file changed or vanished: %v\n%q", err, after)
	}
	info, err := os.Stat(filepath.Join(directory, "input.mod"))
	if err != nil {
		t.Fatalf("inspecting the blob file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("blob file mode = %v, want 0600", info.Mode().Perm())
	}

	for _, unwanted := range []string{"go.sum", "go.work", "gopath/pkg", "vendor"} {
		if _, err := os.Stat(filepath.Join(directory, unwanted)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the helper created %s (stat error %v)", unwanted, err)
		}
	}
	// The only file under the private home is the telemetry switch: no
	// counter, token, or configuration file was recorded.
	var homeFiles []string
	err = filepath.WalkDir(filepath.Join(directory, "home"), func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			homeFiles = append(homeFiles, entry.Name())
		}
		return err
	})
	if err != nil || !slices.Equal(homeFiles, []string{"mode"}) {
		t.Errorf("files under the private home = %q, %v, want only the telemetry mode file", homeFiles, err)
	}

	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatalf("reading the private directory: %v", err)
	}
	for _, entry := range entries {
		if !slices.Contains([]string{"input.mod", "home", "cache", "gopath"}, entry.Name()) {
			t.Errorf("the helper wrote %q outside its declared locations", entry.Name())
		}
	}
}

// TestFrozenHelperEvaluatesACommit is the end-to-end path: the real frozen Go
// command parses every go.mod and both tiers are applied.
func TestFrozenHelperEvaluatesACommit(t *testing.T) {
	frozenHelper(t)

	input := Input{
		BundleVersion: BundleVersion,
		Tiers:         []Tier{TierSpf13Idiomatic, TierGoCore},
		ModFiles: []ModFile{
			{Path: "tools/go.mod", Data: []byte("module example.com/app/tools\n\ngo 1.24\n\n" +
				"require go.uber.org/mock v0.5.0\n\nreplace example.com/app => ../\n")},
			{Path: "go.mod", Data: []byte("module example.com/app\n\ngo 1.25.0\n")},
		},
		GoPaths: []string{
			"main.go", "internal/store/db.go", "internal/store/sql/pg/db.go",
			"tools/gen/main.go", "utils/x.go", "docs/only_test.go",
		},
	}

	result, err := Evaluate(t.Context(), input)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if result.HelperVersion != "go1.27.0" || len(result.NotApplicable) != 0 {
		t.Fatalf("HelperVersion = %q, NotApplicable = %+v", result.HelperVersion, result.NotApplicable)
	}

	want := map[string]struct {
		complies bool
		evidence []Evidence
	}{
		"go-core/go-version-floor": {false, []Evidence{
			{ModuleRoot: ".", GoDirective: "1.25.0"},
			{ModuleRoot: "tools", GoDirective: "1.24", Violation: true},
		}},
		"go-core/module-topology": {true, []Evidence{
			{ModuleRoot: ".", ModulePath: "example.com/app"},
			{ModuleRoot: "tools", ModulePath: "example.com/app/tools"},
		}},
		"go-core/no-local-replace": {false, []Evidence{{
			ModuleRoot:  "tools",
			Replacement: ModuleReplacement{Old: ModuleVersion{Path: "example.com/app"}, New: ModuleVersion{Path: "../"}},
			Violation:   true,
		}}},
		"go-core/semantic-import-version": {true, []Evidence{
			{ModuleRoot: ".", ModulePath: "example.com/app"},
			{ModuleRoot: "tools", ModulePath: "example.com/app/tools"},
		}},
		"spf13-idiomatic/domain-over-layers": {true, nil},
		"spf13-idiomatic/max-package-depth": {false, []Evidence{
			{Directory: "internal/store/sql/pg", ModuleRoot: ".", Depth: 3, Violation: true},
		}},
		"spf13-idiomatic/no-generic-packages": {false, []Evidence{{Directory: "utils", Violation: true}}},
		"spf13-idiomatic/no-heavy-test-frameworks": {false, []Evidence{{
			ModuleRoot:  "tools",
			Requirement: ModuleRequirement{Path: "go.uber.org/mock", Version: "v0.5.0"},
			Violation:   true,
		}}},
	}
	if len(result.Candidates) != len(want) {
		t.Fatalf("Evaluate() emitted %d candidates, want %d", len(result.Candidates), len(want))
	}
	for _, candidate := range result.Candidates {
		expected := want[candidate.Identity()]
		if candidate.Complies != expected.complies || !slices.Equal(candidate.Evidence, expected.evidence) {
			t.Errorf("%s = complies %t, %+v\nwant complies %t, %+v",
				candidate.Identity(), candidate.Complies, candidate.Evidence, expected.complies, expected.evidence)
		}
	}

	again, err := Evaluate(t.Context(), input)
	if err != nil || !reflect.DeepEqual(again, result) {
		t.Errorf("a second Evaluate() differs: %v", err)
	}
}

// TestHelperChildSeesOnlyTheDeclaredEnvironment proves nothing is inherited:
// a variable set in this process must not reach the child, and the frozen
// settings must.
func TestHelperChildSeesOnlyTheDeclaredEnvironment(t *testing.T) {
	t.Setenv("TACITA_PROFILE_LEAK", "leaked")
	t.Setenv("GOFLAGS", "-mod=mod")

	opened, tempRoot := standInHelper(t, strings.Join([]string{
		`IFS= read -r line < "$4"`,
		`printf '{"Module":{"Path":"%s|%s|%s|%s|%s|%s|%s|%s %s %s|%s"}}' \`,
		`  "$GOTOOLCHAIN" "$GOWORK" "$GOPROXY" "$GOSUMDB" "$GOENV" "$GOFLAGS" "${TACITA_PROFILE_LEAK-unset}" "$1" "$2" "$3" "$line"`,
	}, "\n"))

	got, err := opened.parse(t.Context(), []byte("first line of the blob\nsecond\n"))
	if err != nil {
		t.Fatalf("parse() error = %v", err)
	}
	if want := "local|off|off|off|off||unset|mod edit -json|first line of the blob"; got.modulePath != want {
		t.Errorf("child observed %q, want %q", got.modulePath, want)
	}
	requireEmptyDirectory(t, tempRoot)
}

func TestHelperClassifiesExitStatus(t *testing.T) {
	t.Run("status 1 is a malformed go.mod", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, `printf 'input.mod:1: unknown directive\n' >&2; exit 1`)

		_, err := opened.parse(t.Context(), []byte("x"))
		var malformed *MalformedGoModError
		if !errors.Is(err, ErrMalformedGoMod) || !errors.As(err, &malformed) {
			t.Fatalf("parse() error = %v, want a MalformedGoModError", err)
		}
		if got := string(malformed.Stderr()); got != "input.mod:1: unknown directive\n" {
			t.Errorf("Stderr() = %q", got)
		}
		requireEmptyDirectory(t, tempRoot)
	})

	t.Run("another status is a helper failure", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, `printf 'usage\n' >&2; exit 2`)

		_, err := opened.parse(t.Context(), []byte("x"))
		var failure *HelperError
		if !errors.Is(err, ErrHelperFailure) || errors.Is(err, ErrMalformedGoMod) || !errors.As(err, &failure) {
			t.Fatalf("parse() error = %v, want only a HelperError", err)
		}
		if got := string(failure.Stderr()); got != "usage\n" {
			t.Errorf("Stderr() = %q", got)
		}
		if strings.Contains(err.Error(), "usage") {
			t.Errorf("error message renders helper stderr: %q", err.Error())
		}
		requireEmptyDirectory(t, tempRoot)
	})

	t.Run("a signal is a helper failure", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, `kill -KILL $$`)

		if _, err := opened.parse(t.Context(), []byte("x")); !errors.Is(err, ErrHelperFailure) {
			t.Fatalf("parse() error = %v, want ErrHelperFailure", err)
		}
		requireEmptyDirectory(t, tempRoot)
	})

	t.Run("an executable that cannot start is a helper failure", func(t *testing.T) {
		opened := newHelper(filepath.Join(t.TempDir(), "absent"))
		opened.tempRoot = t.TempDir()

		if _, err := opened.parse(t.Context(), []byte("x")); !errors.Is(err, ErrHelperFailure) {
			t.Fatalf("parse() error = %v, want ErrHelperFailure", err)
		}
		if err := opened.requireVersion(t.Context(), HelperVersion); !errors.Is(err, ErrHelperFailure) {
			t.Fatalf("requireVersion() error = %v, want ErrHelperFailure", err)
		}
		requireEmptyDirectory(t, opened.tempRoot)
	})

	t.Run("an unusable temporary root is a helper failure", func(t *testing.T) {
		opened := newHelper("go")
		opened.tempRoot = filepath.Join(t.TempDir(), "absent")

		if _, err := opened.parse(t.Context(), []byte("x")); !errors.Is(err, ErrHelperFailure) {
			t.Fatalf("parse() error = %v, want ErrHelperFailure", err)
		}
	})

	t.Run("unexpected output", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, `printf 'ok'`)

		if _, err := opened.parse(t.Context(), []byte("x")); !errors.Is(err, ErrUnexpectedHelperOutput) {
			t.Fatalf("parse() error = %v, want ErrUnexpectedHelperOutput", err)
		}
		requireEmptyDirectory(t, tempRoot)
	})
}

func TestHelperVersionOutputGrammar(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   error
	}{
		{"no newline", `printf 'go1.27.0'`, ErrUnexpectedHelperOutput},
		{"empty line", `printf '\n'`, ErrUnexpectedHelperOutput},
		{"two lines", `printf 'go1.27.0\ngo1.27.0\n'`, ErrUnexpectedHelperOutput},
		{"carriage return", `printf 'go1.27.0\r\n'`, ErrUnexpectedHelperOutput},
		{"no output", `:`, ErrUnexpectedHelperOutput},
		{"other version", `printf 'go1.27.4\n'`, ErrHelperVersion},
		{"suffixed version", `printf 'go1.27.0-custom\n'`, ErrHelperVersion},
		{"failure", `exit 1`, ErrHelperFailure},
		{"frozen version", `printf 'go1.27.0\n'`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opened, tempRoot := standInHelper(t, tt.script)

			err := opened.requireVersion(t.Context(), HelperVersion)
			if !errors.Is(err, tt.want) {
				t.Fatalf("requireVersion() error = %v, want %v", err, tt.want)
			}
			requireEmptyDirectory(t, tempRoot)
		})
	}
}

func TestHelperStopsAtItsBounds(t *testing.T) {
	const flood = `while :; do printf '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'; done`

	t.Run("stdout", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, flood)
		opened.stdoutLimit = 1000

		_, err := opened.parse(t.Context(), []byte("x"))
		var limit *HelperLimitError
		if !errors.Is(err, ErrHelperLimit) || !errors.As(err, &limit) {
			t.Fatalf("parse() error = %v, want a HelperLimitError", err)
		}
		if limit.Bound != HelperBoundStdout || limit.Limit != 1000 {
			t.Errorf("limit = %+v, want stdout at 1000", limit)
		}
		requireEmptyDirectory(t, tempRoot)
	})

	t.Run("version query stdout", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, flood)

		err := opened.requireVersion(t.Context(), HelperVersion)
		var limit *HelperLimitError
		if !errors.Is(err, ErrHelperLimit) || !errors.As(err, &limit) {
			t.Fatalf("requireVersion() error = %v, want a HelperLimitError", err)
		}
		if limit.Bound != HelperBoundVersionStdout || limit.Limit != maxHelperVersionOutput {
			t.Errorf("limit = %+v, want the version query stdout bound", limit)
		}
		requireEmptyDirectory(t, tempRoot)
	})

	t.Run("stdout exactly at the bound", func(t *testing.T) {
		const document = `{"Module":{"Path":"m"}}`
		opened, _ := standInHelper(t, `printf '%s' '`+document+`'`)
		opened.stdoutLimit = len(document)

		if got, err := opened.parse(t.Context(), []byte("x")); err != nil || got.modulePath != "m" {
			t.Fatalf("parse() = %+v, %v, want output of exactly the bound accepted", got, err)
		}

		opened.stdoutLimit = len(document) - 1
		if _, err := opened.parse(t.Context(), []byte("x")); !errors.Is(err, ErrHelperLimit) {
			t.Fatalf("parse() error = %v, want ErrHelperLimit one byte under", err)
		}
	})

	t.Run("stderr", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, flood+` >&2`)
		opened.stderrLimit = 1000

		_, err := opened.parse(t.Context(), []byte("x"))
		var limit *HelperLimitError
		if !errors.As(err, &limit) || limit.Bound != HelperBoundStderr || limit.Limit != 1000 {
			t.Fatalf("parse() error = %v, want a stderr HelperLimitError at 1000", err)
		}
		requireEmptyDirectory(t, tempRoot)
	})

	t.Run("elapsed time", func(t *testing.T) {
		opened, tempRoot := standInHelper(t, `while :; do :; done`)
		opened.elapsed = 200 * time.Millisecond

		_, err := opened.parse(t.Context(), []byte("x"))
		var limit *HelperLimitError
		if !errors.As(err, &limit) || limit.Bound != HelperBoundElapsed || limit.Limit != 200 {
			t.Fatalf("parse() error = %v, want an elapsed HelperLimitError at 200 ms", err)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the helper's own bound is reported as the caller's deadline: %v", err)
		}
		requireEmptyDirectory(t, tempRoot)
	})
}

// TestHelperRemovesItsFilesWhenCancelledMidRun cancels while the child is
// running, waits for it, and requires the caller's cancellation to be the
// reported cause.
func TestHelperRemovesItsFilesWhenCancelledMidRun(t *testing.T) {
	opened, tempRoot := standInHelper(t, `while :; do :; done`)

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	_, err := opened.parse(ctx, []byte("module example.com/m\n"))
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrHelperLimit) {
		t.Fatalf("parse() error = %v, want the caller's deadline", err)
	}
	requireEmptyDirectory(t, tempRoot)
}

func TestLimitedBufferKeepsPrefixAndFailsOnOverflow(t *testing.T) {
	stopped := 0
	buffer := newLimitedBuffer(4, func() { stopped++ })

	if n, err := buffer.Write([]byte("abc")); err != nil || n != 3 {
		t.Fatalf("Write(abc) = (%d, %v), want (3, nil)", n, err)
	}
	if n, err := buffer.Write([]byte("def")); !errors.Is(err, errHelperOutputLimit) || n != 1 {
		t.Fatalf("Write(def) = (%d, %v), want (1, errHelperOutputLimit)", n, err)
	}
	if stopped != 1 || !buffer.exceeded || string(buffer.bytes()) != "abcd" {
		t.Errorf("stopped = %d, exceeded = %t, buffer = %q", stopped, buffer.exceeded, buffer.bytes())
	}
}
