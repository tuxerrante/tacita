package profile

import (
	"bytes"
	"errors"
	"fmt"
)

var (
	// ErrInvalidInput identifies caller-supplied profile input that breaks the
	// input contract: no enabled tier, a repeated tier, or a path that is not a
	// repository-relative profile path.
	ErrInvalidInput = errors.New("invalid profile input")
	// ErrUnknownTier identifies a tier outside the profile bundle.
	ErrUnknownTier = errors.New("unknown profile tier")
	// ErrUnknownRule identifies a rule outside its tier, or a rule identity
	// that is not `<tier>/<rule-id>`.
	ErrUnknownRule = errors.New("unknown profile rule")
	// ErrUnknownVersion identifies a bundle or profile version outside the
	// profile bundle.
	ErrUnknownVersion = errors.New("unknown profile version")
	// ErrBudgetExceeded identifies input larger than a frozen profile budget.
	ErrBudgetExceeded = errors.New("profile budget exceeded")
	// ErrDuplicateModulePath identifies two go.mod files that declare one
	// module path.
	ErrDuplicateModulePath = errors.New("duplicate module path")
	// ErrMalformedGoMod identifies a go.mod blob the Go helper rejected, or one
	// that declares no module path.
	ErrMalformedGoMod = errors.New("malformed go.mod")
	// ErrHelperUnavailable identifies a missing Go executable.
	ErrHelperUnavailable = errors.New("go profile helper is unavailable")
	// ErrHelperVersion identifies a Go executable that is not the frozen
	// helper toolchain.
	ErrHelperVersion = errors.New("unsupported go profile helper version")
	// ErrHelperFailure identifies a Go helper that could not be prepared or
	// started, was killed, or exited with a status that does not report a
	// rejected go.mod.
	ErrHelperFailure = errors.New("go profile helper failed")
	// ErrHelperLimit identifies a Go helper that exceeded its stdout, stderr,
	// or elapsed-time bound.
	ErrHelperLimit = errors.New("go profile helper limit exceeded")
	// ErrUnexpectedHelperOutput identifies Go helper output outside the
	// documented `go mod edit -json` grammar.
	ErrUnexpectedHelperOutput = errors.New("unexpected go profile helper output")
)

// InputError reports one input value that breaks the input contract. Value is
// the raw offending value and may hold arbitrary repository bytes.
type InputError struct {
	Field  string
	Value  string
	Reason string
}

func (e *InputError) Error() string {
	return fmt.Sprintf("profile input %s %q: %s", e.Field, e.Value, e.Reason)
}

func (e *InputError) Is(target error) bool {
	return target == ErrInvalidInput
}

// UnknownTierError reports a tier outside the profile bundle.
type UnknownTierError struct {
	Tier string
}

func (e *UnknownTierError) Error() string {
	return fmt.Sprintf("unknown profile tier %q", e.Tier)
}

func (e *UnknownTierError) Is(target error) bool {
	return target == ErrUnknownTier
}

// UnknownRuleError reports a rule identity that names no rule of the bundle.
type UnknownRuleError struct {
	Identity string
}

func (e *UnknownRuleError) Error() string {
	return fmt.Sprintf("unknown profile rule %q", e.Identity)
}

func (e *UnknownRuleError) Is(target error) bool {
	return target == ErrUnknownRule
}

// UnknownVersionError reports a bundle or profile version outside the bundle.
type UnknownVersionError struct {
	Version string
}

func (e *UnknownVersionError) Error() string {
	return fmt.Sprintf("unknown profile version %q", e.Version)
}

func (e *UnknownVersionError) Is(target error) bool {
	return target == ErrUnknownVersion
}

// Budget names one frozen profile budget.
type Budget string

const (
	// BudgetModFiles is the number of go.mod files in one evaluation.
	BudgetModFiles Budget = "go_mod_files"
	// BudgetModFileBytes is the size of one go.mod blob.
	BudgetModFileBytes Budget = "go_mod_bytes"
	// BudgetGoPaths is the number of `.go` path entries in one evaluation.
	BudgetGoPaths Budget = "go_paths"
)

// BudgetError reports input larger than a frozen profile budget. Evaluation
// fails rather than evaluating a prefix. Path is the go.mod path for
// [BudgetModFileBytes] and empty otherwise.
type BudgetError struct {
	Budget   Budget
	Observed int
	Limit    int
	Path     string
}

func (e *BudgetError) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("profile budget %s reached %d, limit %d, at %q", e.Budget, e.Observed, e.Limit, e.Path)
	}
	return fmt.Sprintf("profile budget %s reached %d, limit %d", e.Budget, e.Observed, e.Limit)
}

func (e *BudgetError) Is(target error) bool {
	return target == ErrBudgetExceeded
}

// DuplicateModulePathError reports one module path declared at two module
// roots. First and Second are in byte order.
type DuplicateModulePathError struct {
	ModulePath string
	First      string
	Second     string
}

func (e *DuplicateModulePathError) Error() string {
	return fmt.Sprintf("module path %q is declared at %q and %q", e.ModulePath, e.First, e.Second)
}

func (e *DuplicateModulePathError) Is(target error) bool {
	return target == ErrDuplicateModulePath
}

// MalformedGoModError reports a go.mod blob that is not valid profile input.
// Path is the go.mod path, and is empty until the evaluation attributes the
// blob. Stderr returns the helper's bounded diagnostic, which is never
// rendered into the message.
type MalformedGoModError struct {
	Path   string
	Reason string
	stderr []byte
}

func (e *MalformedGoModError) Error() string {
	return fmt.Sprintf("malformed go.mod %q: %s", e.Path, e.Reason)
}

func (e *MalformedGoModError) Is(target error) bool {
	return target == ErrMalformedGoMod
}

// Stderr returns a copy of the bounded helper diagnostic.
func (e *MalformedGoModError) Stderr() []byte {
	return bytes.Clone(e.stderr)
}

// HelperVersionError reports a Go executable that is not the frozen helper
// toolchain.
type HelperVersionError struct {
	Observed string
	Required string
}

func (e *HelperVersionError) Error() string {
	return fmt.Sprintf("go profile helper is %q, required %q", e.Observed, e.Required)
}

func (e *HelperVersionError) Is(target error) bool {
	return target == ErrHelperVersion
}

// HelperError reports a failed Go helper operation without rendering its
// stderr. Stderr returns the bounded diagnostic for an operational consumer.
type HelperError struct {
	Operation string
	Err       error
	stderr    []byte
}

func (e *HelperError) Error() string {
	return fmt.Sprintf("%s: %v", e.Operation, e.Err)
}

func (e *HelperError) Unwrap() error {
	return e.Err
}

func (e *HelperError) Is(target error) bool {
	return target == ErrHelperFailure
}

// Stderr returns a copy of the bounded helper diagnostic.
func (e *HelperError) Stderr() []byte {
	return bytes.Clone(e.stderr)
}

// HelperBound names one bound on a Go helper invocation.
type HelperBound string

const (
	// HelperBoundStdout is the captured stdout bound of a go.mod parse, in
	// bytes.
	HelperBoundStdout HelperBound = "stdout_bytes"
	// HelperBoundVersionStdout is the captured stdout bound of the version
	// query, in bytes. It is not one of the frozen helper budgets.
	HelperBoundVersionStdout HelperBound = "version_stdout_bytes"
	// HelperBoundStderr is the captured stderr bound, in bytes.
	HelperBoundStderr HelperBound = "stderr_bytes"
	// HelperBoundElapsed is the elapsed-time bound, in milliseconds.
	HelperBoundElapsed HelperBound = "elapsed_milliseconds"
)

// HelperLimitError reports a Go helper stopped at one of its bounds.
type HelperLimitError struct {
	Operation string
	Bound     HelperBound
	Limit     int
}

func (e *HelperLimitError) Error() string {
	return fmt.Sprintf("%s: %s exceeded %d", e.Operation, e.Bound, e.Limit)
}

func (e *HelperLimitError) Is(target error) bool {
	return target == ErrHelperLimit
}

// HelperOutputError reports Go helper output outside the documented grammar.
// Path is the go.mod path, and is empty for the version query and until the
// evaluation attributes the blob.
type HelperOutputError struct {
	Path   string
	Reason string
}

func (e *HelperOutputError) Error() string {
	return fmt.Sprintf("unexpected go profile helper output for %q: %s", e.Path, e.Reason)
}

func (e *HelperOutputError) Is(target error) bool {
	return target == ErrUnexpectedHelperOutput
}
