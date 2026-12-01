package profile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const (
	// HelperVersion is the frozen Go toolchain of the profile helper, as
	// `go env GOVERSION` reports it.
	HelperVersion = "go1.27.0"

	// maxHelperStdout bounds the captured stdout of one helper invocation. It
	// is sixteen times the go.mod blob bound, which leaves room for the JSON
	// rendering of a blob made of the shortest directives.
	maxHelperStdout = 16 << 20
	// maxHelperStderr bounds the captured stderr of one helper invocation.
	maxHelperStderr = 1 << 20
	// maxHelperElapsed bounds the elapsed time of one helper invocation.
	maxHelperElapsed = 10 * time.Second
	// maxHelperVersionOutput bounds the stdout of the version query, whose
	// grammar is one short line.
	maxHelperVersionOutput = 4 << 10
	// helperWaitDelay bounds how long a killed helper may hold its pipes.
	helperWaitDelay = 2 * time.Second

	// helperMalformedExit is the status `go mod edit` exits with when it
	// rejects its input.
	helperMalformedExit = 1
)

// errHelperOutputLimit stops the copy that feeds a limitedBuffer. It never
// reaches a caller: the helper run classifies an overflow from the buffer.
var errHelperOutputLimit = errors.New("profile: helper output limit exceeded")

// helper runs the Go metadata parser. goPath is the resolved Go executable and
// tempRoot is the directory that receives each invocation's private directory;
// an empty tempRoot selects the default temporary directory.
//
// It exists so rule logic never needs a Go toolchain: evaluation consumes the
// decoded values this type returns.
type helper struct {
	goPath   string
	tempRoot string
	// The bounds are fields so tests can reach them with small inputs; newHelper
	// sets the documented values.
	stdoutLimit int
	stderrLimit int
	elapsed     time.Duration
}

func newHelper(goPath string) *helper {
	return &helper{
		goPath:      goPath,
		stdoutLimit: maxHelperStdout,
		stderrLimit: maxHelperStderr,
		elapsed:     maxHelperElapsed,
	}
}

// openHelper locates the Go executable and requires the frozen toolchain.
func openHelper(ctx context.Context) (*helper, error) {
	goPath, err := exec.LookPath("go")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHelperUnavailable, err)
	}

	opened := newHelper(goPath)
	if err := opened.requireVersion(ctx, HelperVersion); err != nil {
		return nil, err
	}
	return opened, nil
}

// requireVersion fails unless the helper reports exactly the required
// toolchain.
func (h *helper) requireVersion(ctx context.Context, required string) error {
	const operation = "reading the go profile helper version"

	return h.inPrivateDirectory(operation, func(directory string) error {
		stdout, _, err := h.run(ctx, operation, directory, min(h.stdoutLimit, maxHelperVersionOutput), "env", "GOVERSION")
		if err != nil {
			// The version query has its own stdout bound, so an overflow here
			// is never mistaken for the frozen parse budget.
			var limit *HelperLimitError
			if errors.As(err, &limit) && limit.Bound == HelperBoundStdout {
				limit.Bound = HelperBoundVersionStdout
			}
			return err
		}

		observed, found := bytes.CutSuffix(stdout, []byte("\n"))
		if !found || len(observed) == 0 || bytes.ContainsAny(observed, "\r\n") {
			return &HelperOutputError{Reason: "version query is not one line"}
		}
		if string(observed) != required {
			return &HelperVersionError{Observed: string(observed), Required: required}
		}
		return nil
	})
}

// parse runs `go mod edit -json` over the exact blob bytes and decodes the
// documented fields. The blob lives in a private directory that is removed
// before parse returns, whatever the outcome.
func (h *helper) parse(ctx context.Context, blob []byte) (goMod, error) {
	var parsed goMod
	err := h.inPrivateDirectory("parsing go.mod", func(directory string) error {
		var err error
		parsed, err = h.parseIn(ctx, directory, blob)
		return err
	})
	if err != nil {
		return goMod{}, err
	}
	return parsed, nil
}

// parseIn is parse inside a directory the caller owns.
func (h *helper) parseIn(ctx context.Context, directory string, blob []byte) (goMod, error) {
	const operation = "parsing go.mod"

	file := filepath.Join(directory, "input.mod")
	if err := os.WriteFile(file, blob, 0o600); err != nil {
		return goMod{}, &HelperError{Operation: operation, Err: err}
	}

	stdout, stderr, err := h.run(ctx, operation, directory, h.stdoutLimit, "mod", "edit", "-json", file)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == helperMalformedExit {
			return goMod{}, &MalformedGoModError{Reason: "rejected by go mod edit", stderr: stderr}
		}
		return goMod{}, err
	}

	return decodeGoMod(stdout)
}

// inPrivateDirectory runs work with a directory only the current user can
// read, and removes it on every path. A removal failure is reported, because
// a leftover copy of a repository blob is not a successful run.
func (h *helper) inPrivateDirectory(operation string, work func(directory string) error) (err error) {
	directory, err := os.MkdirTemp(h.tempRoot, "tacita-profile-")
	if err != nil {
		return &HelperError{Operation: operation, Err: err}
	}
	defer func() {
		if removeErr := os.RemoveAll(directory); removeErr != nil {
			err = errors.Join(err, &HelperError{Operation: operation, Err: removeErr})
		}
	}()

	return work(directory)
}

// run executes the helper with bounded stdout, stderr, and elapsed time. The
// returned stderr is set only alongside a [HelperError].
func (h *helper) run(
	ctx context.Context,
	operation string,
	directory string,
	stdoutLimit int,
	args ...string,
) (stdoutData, stderrData []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", operation, err)
	}

	if err := disableTelemetry(directory); err != nil {
		return nil, nil, &HelperError{Operation: operation, Err: err}
	}

	// The child is stopped through a context this function owns, so an
	// overflow or the elapsed bound never looks like the caller's cancellation.
	runCtx, stop := context.WithTimeout(ctx, h.elapsed)
	defer stop()

	stdout := newLimitedBuffer(stdoutLimit, stop)
	stderr := newLimitedBuffer(h.stderrLimit, stop)

	cmd := exec.CommandContext(runCtx, h.goPath, args...) //nolint:gosec // G204: resolved Go executable and argument slice, never a shell
	cmd.Env = helperEnvironment(directory)
	cmd.Dir = directory
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = helperWaitDelay

	runErr := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, nil, fmt.Errorf("%s: %w", operation, ctxErr)
	}
	if stdout.exceeded {
		return nil, nil, &HelperLimitError{Operation: operation, Bound: HelperBoundStdout, Limit: stdoutLimit}
	}
	if stderr.exceeded {
		return nil, nil, &HelperLimitError{Operation: operation, Bound: HelperBoundStderr, Limit: h.stderrLimit}
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return nil, nil, &HelperLimitError{
			Operation: operation,
			Bound:     HelperBoundElapsed,
			Limit:     int(h.elapsed / time.Millisecond),
		}
	}
	if runErr != nil {
		diagnostic := stderr.bytes()
		return nil, diagnostic, &HelperError{Operation: operation, Err: runErr, stderr: diagnostic}
	}

	return stdout.bytes(), nil, nil
}

// helperEnvironment is the complete child environment. Nothing is inherited.
// The first four variables are the frozen parser settings; the rest keep every
// file the Go command may read or write, including its configuration
// directory, inside the private directory.
func helperEnvironment(directory string) []string {
	home := filepath.Join(directory, "home")
	return []string{
		"GOTOOLCHAIN=local",
		"GOWORK=off",
		"GOPROXY=off",
		"GOSUMDB=off",
		"GOENV=off",
		"GOFLAGS=",
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"GOCACHE=" + filepath.Join(directory, "cache"),
		"GOPATH=" + filepath.Join(directory, "gopath"),
	}
}

// disableTelemetry writes the Go telemetry mode file the child will read, set
// to off. Without it the Go command records counters under its configuration
// directory and may start a detached uploader that outlives the helper, which
// would write into the private directory after it is removed and reach for the
// network.
func disableTelemetry(directory string) error {
	configuration := filepath.Join(directory, "home", ".config")
	if runtime.GOOS == "darwin" {
		// The Go command ignores XDG_CONFIG_HOME there.
		configuration = filepath.Join(directory, "home", "Library", "Application Support")
	}

	telemetry := filepath.Join(configuration, "go", "telemetry")
	if err := os.MkdirAll(telemetry, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(telemetry, "mode"), []byte("off"), 0o600)
}

// limitedBuffer captures at most limit bytes of a stream and then fails the
// write, which makes os/exec close its end of the pipe while stop tears the
// child down. The run therefore pays for the copy buffer that crossed the
// limit rather than for the whole overflow.
type limitedBuffer struct {
	data     []byte
	limit    int
	exceeded bool
	stop     func()
}

func newLimitedBuffer(limit int, stop func()) *limitedBuffer {
	return &limitedBuffer{
		data:  make([]byte, 0, min(limit, 1024)),
		limit: limit,
		stop:  stop,
	}
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - len(b.data)
	if len(p) <= remaining {
		b.data = append(b.data, p...)
		return len(p), nil
	}

	if remaining > 0 {
		b.data = append(b.data, p[:remaining]...)
	}
	b.exceeded = true
	b.stop()

	return remaining, errHelperOutputLimit
}

func (b *limitedBuffer) bytes() []byte {
	return bytes.Clone(b.data)
}
