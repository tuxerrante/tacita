package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/tuxerrante/tacita/internal/gitlog"
	"github.com/tuxerrante/tacita/internal/profile"
	"github.com/tuxerrante/tacita/internal/report"
)

// Output formats of the profile command.
const (
	formatJSON = "json"
	formatText = "text"
)

// Tree entry names the profile input is selected by.
const (
	modFileName  = "go.mod"
	goPathSuffix = ".go"
)

// tierList collects repeated --tier values in the order given. A value
// outside the profile bundle and a repeated tier are parse errors.
type tierList []profile.Tier

func (l *tierList) String() string {
	names := make([]string, len(*l))
	for index, tier := range *l {
		names[index] = string(tier)
	}
	return strings.Join(names, ",")
}

func (l *tierList) Set(value string) error {
	selected, err := profile.LookupTier(value)
	if err != nil {
		return err
	}
	if slices.Contains(*l, selected.Tier) {
		return fmt.Errorf("tier %q is enabled more than once", value)
	}
	*l = append(*l, selected.Tier)
	return nil
}

// profileLimits are the profile input budgets one run enforces while it reads
// the tree. They are fields so a test can reach each budget with a small
// repository; frozenProfileLimits returns the frozen values.
type profileLimits struct {
	modFiles     int
	modFileBytes int
	goPaths      int
}

func frozenProfileLimits() profileLimits {
	return profileLimits{
		modFiles:     profile.MaxModFiles,
		modFileBytes: profile.MaxModFileBytes,
		goPaths:      profile.MaxGoPaths,
	}
}

// profileRequest is one profile run: the repository, the revision, the enabled
// tiers, the input budgets, and how the run recognizes the adoption study's
// commit.
type profileRequest struct {
	path     string
	revision string
	tiers    []profile.Tier
	limits   profileLimits
	study    func(commit string) bool
}

// isAdoptionStudyCommit reports whether commit is the frozen commit of the
// profile adoption study. It compares object IDs only and reads no repository.
func isAdoptionStudyCommit(commit string) bool {
	return commit == report.Proficiency().Commit
}

func runProfile(ctx context.Context, args []string, stdout io.Writer) error {
	var flagOutput bytes.Buffer
	flags := newFlagSet("profile", profileUsage, &flagOutput)
	revision := flags.String("revision", "", "revision whose commit is evaluated")
	format := flags.String("format", formatJSON, "output format: json or text")
	var tiers tierList
	flags.Var(&tiers, "tier", "profile tier to enable, go-core or spf13-idiomatic; repeat to enable both")
	if handled, err := parseFlags(flags, &flagOutput, args, stdout); handled {
		return err
	}
	switch {
	case flags.NArg() != 1 || *revision == "":
		return &usageError{
			detail: profileUsage,
			cause:  errors.New("expected --revision and exactly one repository path"),
		}
	case len(tiers) == 0:
		return &usageError{detail: profileUsage, cause: errors.New("expected at least one --tier")}
	case *format != formatJSON && *format != formatText:
		return &usageError{detail: profileUsage, cause: fmt.Errorf("unknown format %q", *format)}
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("starting profile evaluation: %w", err)
	}

	encoded, err := profileReport(ctx, profileRequest{
		path:     flags.Arg(0),
		revision: *revision,
		tiers:    tiers,
		limits:   frozenProfileLimits(),
		study:    isAdoptionStudyCommit,
	})
	if err != nil {
		return err
	}

	return writeReport(stdout, encoded, *format)
}

// writeReport writes canonical report bytes, or the text rendering of the
// model they decode to.
func writeReport(stdout io.Writer, encoded []byte, format string) error {
	if format == formatText {
		decoded, err := report.Decode(encoded)
		if err != nil {
			return fmt.Errorf("decoding report: %w", err)
		}
		if err := report.RenderText(stdout, decoded); err != nil {
			return fmt.Errorf("writing report: %w", err)
		}
		return nil
	}
	if _, err := stdout.Write(encoded); err != nil {
		return fmt.Errorf("writing report: %w", err)
	}

	return nil
}

// profileReport produces the canonical profile report of one repository
// revision. The reachable count and the first-parent chain are read first,
// because a report must name both. After that, a failure the frozen
// vocabulary names produces a failed report carrying its failure code; an
// earlier failure, or one the vocabulary does not name, returns only the
// error and writes no report.
func profileReport(ctx context.Context, request profileRequest) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, elapsedBudget)
	defer cancel()

	tool, err := toolRecord()
	if err != nil {
		return nil, err
	}
	repository, err := gitlog.Open(ctx, request.path)
	if err != nil {
		return nil, fmt.Errorf("opening repository: %w", err)
	}
	commit, err := repository.ResolveCommit(ctx, request.revision)
	if err != nil {
		return nil, fmt.Errorf("resolving revision: %w", err)
	}
	tool.GitVersion = repository.GitVersion()

	record, _, err := describeRepository(ctx, repository, commit)
	if err != nil {
		return nil, err
	}

	limitations := profileLimitations(request.study(commit))
	built, err := buildProfile(ctx, repository, commit, request, tool, record, limitations)
	if err != nil {
		return failedProfileReport(err, tool, record, limitations)
	}
	encoded, err := report.Encode(built)
	if err != nil {
		return failedProfileReport(err, tool, record, limitations)
	}

	return encoded, nil
}

// failedProfileReport encodes the failed report of a run whose chain is known,
// or returns err when the frozen vocabulary does not name the failure. A
// failed report discloses the limitations a complete one would, so a failed
// run at the adoption study's commit is still recorded as that study's report.
func failedProfileReport(err error, tool report.Tool, record report.Repository, limitations []string) ([]byte, error) {
	failure, ok := profileFailureFor(err)
	if !ok {
		return nil, err
	}

	return encodeFailed(kindProfile, failure, tool, record, limitations)
}

// buildProfile reads the commit's profile input, evaluates the enabled tiers,
// and assembles the complete report.
func buildProfile(
	ctx context.Context,
	repository *gitlog.Repository,
	commit string,
	request profileRequest,
	tool report.Tool,
	record report.Repository,
	limitations []string,
) (report.Report, error) {
	input, err := readProfileInput(ctx, repository, commit, request.limits)
	if err != nil {
		return report.Report{}, fmt.Errorf("reading profile input: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return report.Report{}, err
	}

	result, err := profile.Evaluate(ctx, profile.Input{
		BundleVersion: profile.BundleVersion,
		Tiers:         request.tiers,
		ModFiles:      input.modFiles,
		GoPaths:       input.goPaths,
	})
	if err != nil {
		return report.Report{}, withoutRepositoryText(err)
	}
	if err := ctx.Err(); err != nil {
		return report.Report{}, err
	}

	records, err := profileRecords(result)
	if err != nil {
		return report.Report{}, err
	}
	if result.HelperVersion != "" {
		tool.GoHelperVersion = &result.HelperVersion
	}
	built := report.Report{
		Schema:      report.ReportSchema,
		Kind:        kindProfile,
		Status:      "complete",
		Tool:        tool,
		Repository:  record,
		Profiles:    records,
		Gates:       []report.Gate{report.ApplicableProfilesGate(records)},
		Limitations: limitations,
	}
	rows := report.CountRows(built)
	if err := checkRows(rows); err != nil {
		return report.Report{}, err
	}
	built.Budgets = budgetRecords(report.FrozenProfileBudgets(), map[string]int64{
		budgetModFileBytes: input.largestModFile,
		budgetModFiles:     int64(len(input.modFiles)),
		budgetGoPaths:      int64(len(input.goPaths)),
		budgetReportRows:   int64(rows),
	})

	return built, nil
}

// profileInput is what one run read from the commit's tree: the go.mod blobs,
// the `.go` paths, and the size of the largest go.mod.
type profileInput struct {
	modFiles       []profile.ModFile
	goPaths        []string
	largestModFile int64
}

// readProfileInput lists the commit's tree and reads its go.mod blobs under
// the input budgets.
//
// Only a regular file is profile input. A symbolic link named `go.mod`, or
// whose name ends in `.go`, is neither a go.mod file nor a `.go` path: its
// blob holds a link target instead of file contents, and the target is never
// resolved, so the link is not counted against a budget and its blob is never
// read. Vendor paths and gitlinks never reach the visitor, and a path below a
// `testdata` directory is skipped the same way: uncounted and unread.
//
// The whole tree is listed even when an input budget is exceeded, so the
// failure reports what the commit holds: the number of go.mod files, the size
// of its largest go.mod, or the number of `.go` paths. Entries past a budget
// are counted and not kept, and no blob is read once any budget is exceeded.
// When several budgets are exceeded the failure names the first of go.mod
// files, go.mod bytes, and `.go` paths.
func readProfileInput(
	ctx context.Context,
	repository *gitlog.Repository,
	commit string,
	limits profileLimits,
) (profileInput, error) {
	var (
		input      profileInput
		modules    []gitlog.TreeEntry
		modFiles   int
		goPaths    int
		largestMod uint64
	)
	_, err := repository.EachTreeEntry(ctx, commit, func(entry gitlog.TreeEntry) error {
		if entry.Kind != gitlog.RegularFileEntry || profile.ExcludedPath(entry.Path) {
			return nil
		}
		switch {
		case isModFile(entry.Path):
			modFiles++
			largestMod = max(largestMod, entry.Size)
			if modFiles <= limits.modFiles {
				modules = append(modules, entry)
			}
		case strings.HasSuffix(entry.Path, goPathSuffix):
			goPaths++
			if goPaths <= limits.goPaths {
				input.goPaths = append(input.goPaths, entry.Path)
			}
		}
		return nil
	})
	if err != nil {
		return profileInput{}, err
	}
	switch {
	case modFiles > limits.modFiles:
		return profileInput{}, &profile.BudgetError{Budget: profile.BudgetModFiles, Observed: modFiles, Limit: limits.modFiles}
	case largestMod > uint64(max(limits.modFileBytes, 0)):
		return profileInput{}, &profile.BudgetError{
			Budget: profile.BudgetModFileBytes, Observed: clampSize(largestMod), Limit: limits.modFileBytes,
		}
	case goPaths > limits.goPaths:
		return profileInput{}, &profile.BudgetError{Budget: profile.BudgetGoPaths, Observed: goPaths, Limit: limits.goPaths}
	}

	for _, entry := range modules {
		if err := ctx.Err(); err != nil {
			return profileInput{}, err
		}
		data, err := repository.ReadBlob(ctx, entry.Blob, limits.modFileBytes)
		if err != nil {
			return profileInput{}, err
		}
		input.modFiles = append(input.modFiles, profile.ModFile{Path: entry.Path, Data: data})
		input.largestModFile = max(input.largestModFile, int64(len(data)))
	}

	return input, nil
}

// isModFile reports whether the last segment of path is exactly `go.mod`.
func isModFile(path string) bool {
	return path[strings.LastIndexByte(path, '/')+1:] == modFileName
}

// clampSize converts a recorded blob size to an int, saturating at the largest
// one. No object Git can store reaches it.
func clampSize(size uint64) int {
	if size > math.MaxInt {
		return math.MaxInt
	}
	return int(size)
}

// withoutRepositoryText keeps repository-controlled bytes out of an error the
// CLI prints. An input error quotes the offending path, so it is replaced by
// its field and reason, which are fixed text.
func withoutRepositoryText(err error) error {
	if input, ok := errors.AsType[*profile.InputError](err); ok {
		return fmt.Errorf("%w: %s: %s", profile.ErrInvalidInput, input.Field, input.Reason)
	}
	return err
}

// Profile report identifiers the command writes.
const (
	kindProfile        = "profile"
	profileOperation   = "profile"
	budgetModFileBytes = "profile_go_mod_bytes"
	budgetModFiles     = "profile_go_mod_files"
	budgetGoPaths      = "profile_go_paths"
	budgetHelperTime   = "profile_helper_elapsed"
	budgetHelperStderr = "profile_helper_stderr"
	budgetHelperStdout = "profile_helper_stdout"
	codeMalformedInput = "malformed_profile_input"
	codeHelperFailure  = "profile_helper_failure"
)

// profileFailureFor maps a typed profile run failure to its frozen failure
// record. It reports false for a failure the frozen vocabulary does not name.
//
// Cancellation and the elapsed budget are decided first, so a helper that
// failed because the run was stopped is not reported as a helper failure. A
// profile budget names its frozen limit, and the observed count only when
// that count is above the frozen limit. Every Git-side failure keeps the code
// calibration gives it.
func profileFailureFor(err error) (report.Failure, bool) {
	stopped := errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
	if !stopped {
		if failure, ok := profileInputFailure(err); ok {
			return failure, true
		}
	}

	failure, ok := failureFor(err)
	if !ok {
		return report.Failure{}, false
	}
	failure.Operation = profileOperation

	return failure, true
}

// profileInputFailure names the failures of profile input and of the Go
// helper.
func profileInputFailure(err error) (report.Failure, bool) {
	if budget, ok := errors.AsType[*profile.BudgetError](err); ok {
		switch budget.Budget {
		case profile.BudgetModFiles:
			return profileBudgetFailure(budgetModFiles, int64(budget.Observed)), true
		case profile.BudgetModFileBytes:
			return profileBudgetFailure(budgetModFileBytes, int64(budget.Observed)), true
		case profile.BudgetGoPaths:
			return profileBudgetFailure(budgetGoPaths, int64(budget.Observed)), true
		}
		return report.Failure{}, false
	}
	if blob, ok := errors.AsType[*gitlog.BlobSizeLimitError](err); ok {
		return profileBudgetFailure(budgetModFileBytes, int64(clampSize(blob.Size))), true
	}
	if bound, ok := errors.AsType[*profile.HelperLimitError](err); ok {
		return helperBoundFailure(bound), true
	}

	switch {
	case errors.Is(err, profile.ErrMalformedGoMod), errors.Is(err, profile.ErrDuplicateModulePath):
		return report.Failure{Code: codeMalformedInput, Operation: profileOperation}, true
	case errors.Is(err, profile.ErrHelperUnavailable), errors.Is(err, profile.ErrHelperVersion),
		errors.Is(err, profile.ErrHelperFailure), errors.Is(err, profile.ErrUnexpectedHelperOutput):
		return report.Failure{Code: codeHelperFailure, Operation: profileOperation}, true
	default:
		return report.Failure{}, false
	}
}

// helperBoundFailure names the frozen helper budget a stopped helper reached.
// The version query's stdout bound is not a frozen budget, so overflowing it
// is a helper failure.
func helperBoundFailure(bound *profile.HelperLimitError) report.Failure {
	switch bound.Bound {
	case profile.HelperBoundElapsed:
		return profileBudgetFailure(budgetHelperTime, 0)
	case profile.HelperBoundStderr:
		return profileBudgetFailure(budgetHelperStderr, 0)
	case profile.HelperBoundStdout:
		return profileBudgetFailure(budgetHelperStdout, 0)
	case profile.HelperBoundVersionStdout:
		return report.Failure{Code: codeHelperFailure, Operation: profileOperation}
	}

	return report.Failure{Code: codeHelperFailure, Operation: profileOperation}
}

// profileBudgetFailure is the failure of one frozen profile budget. The limit
// is the frozen one; observed is recorded only when it is a count above that
// limit, which is all the contract accepts.
func profileBudgetFailure(id string, observed int64) report.Failure {
	failure := report.Failure{Code: "budget_" + id, Operation: profileOperation}
	for _, spec := range report.FrozenProfileBudgets() {
		if spec.ID != id {
			continue
		}
		failure.Limit = &spec.Limit
		if observed > spec.Limit {
			failure.Observed = &observed
		}
	}

	return failure
}
