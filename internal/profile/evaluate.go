package profile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	// MaxModFiles is the frozen cap on go.mod files in one evaluation.
	MaxModFiles = 32
	// MaxModFileBytes is the frozen cap on the size of one go.mod blob.
	MaxModFileBytes = 1 << 20
	// MaxGoPaths is the frozen cap on `.go` path entries in one evaluation.
	MaxGoPaths = 100_000

	// rootDirectory is the module root and package directory of root-level
	// files.
	rootDirectory = "."
	pathSeparator = '/'
	vendorSegment = "vendor"
	// testdataSegment names the directories the Go command ignores, which hold
	// fixtures and no package or module of the repository.
	testdataSegment = "testdata"
	modFileName     = "go.mod"
	goSuffix        = ".go"
	testSuffix      = "_test.go"
)

// ModFile is one go.mod regular-file entry of the resolved commit.
type ModFile struct {
	// Path is the repository-relative path, whose last segment is `go.mod`.
	Path string
	// Data is the exact blob. A caller that bounds its reads passes at most
	// [MaxModFileBytes] plus one byte, which is enough to trip the budget.
	Data []byte
}

// Input is everything one evaluation reads. The caller lists the regular-file
// entries of one resolved commit and has already dropped gitlinks, every path
// with a `vendor` segment, and every path [ExcludedPath] reports.
//
// Paths are raw Git path bytes with `/` separators. Evaluation never cleans,
// case-folds, or normalizes them, and never touches the filesystem. A path
// that is empty, holds a NUL byte, an empty segment, a `.`, `..`, `vendor`, or
// `testdata` segment, or repeats another path is an [InputError], because a tree listing
// that honors the exclusions cannot produce one. Entries may be in any order.
type Input struct {
	// BundleVersion must be [BundleVersion].
	BundleVersion string
	// Tiers are the enabled tiers. At least one is required, none may repeat,
	// and their order does not affect the result.
	Tiers []Tier
	// ModFiles are the go.mod entries, at most [MaxModFiles].
	ModFiles []ModFile
	// GoPaths are the paths ending in `.go`, test files included, at most
	// [MaxGoPaths].
	GoPaths []string
}

// Evidence is one fact a rule observed. Each rule fills a fixed subset of the
// fields, documented on the rule's evaluation; the others stay zero. Strings
// are raw repository or go.mod values and may hold any bytes.
type Evidence struct {
	// ModuleRoot is a module root, `.` for the repository root.
	ModuleRoot string
	// ModulePath is the declared module path.
	ModulePath string
	// GoDirective is the parsed `go` directive, empty when the module has
	// none.
	GoDirective string
	// Directory is a Go package directory, `.` for the repository root.
	Directory string
	// Depth is the number of path segments between Directory and ModuleRoot.
	Depth int
	// Replacement is one parsed `replace` directive.
	Replacement ModuleReplacement
	// Requirement is one parsed `require` directive.
	Requirement ModuleRequirement
	// Violation reports that this fact contradicts the proposed expectation.
	Violation bool
}

// Candidate is the proposal of one enabled, applicable rule.
type Candidate struct {
	// Origin is always [Origin].
	Origin         string
	Tier           Tier
	RuleID         string
	ProfileVersion string
	SourceURL      string
	// SourceCommit is the pinned source revision. It is empty, and
	// SourceCommitPinned is false, when the contract pins none for the tier.
	SourceCommit       string
	SourceCommitPinned bool
	// Expectation is the proposed expectation.
	Expectation string
	// Complies reports whether the commit's evidence meets the expectation.
	Complies bool
	// Checked is the number of inputs the rule examined: parsed go.mod files
	// for a rule that needs one, Go package directories otherwise. It is at
	// least one, and it tells a rule that examined its inputs and recorded no
	// fact from a rule that examined nothing.
	Checked int
	// Evidence is sorted by its fields' bytes in declaration order, which is
	// the order the report's evidence facts use, and holds each fact once.
	Evidence []Evidence
}

// Identity returns the rule identity `<tier>/<rule-id>`.
func (c Candidate) Identity() string {
	return string(c.Tier) + "/" + c.RuleID
}

// Reason names why an enabled rule is not applicable.
type Reason string

const (
	// ReasonNoGoMod marks a rule that needs a valid go.mod in a commit that
	// holds none.
	ReasonNoGoMod Reason = "no_go_mod"
	// ReasonNoPackageDirectory marks a rule that needs a Go package directory
	// in a commit that holds none.
	ReasonNoPackageDirectory Reason = "no_go_package_directory"
)

// NotApplicable records an enabled rule that emitted no candidate.
type NotApplicable struct {
	Tier   Tier
	RuleID string
	Reason Reason
}

// Result is one evaluation. Candidates and NotApplicable are each ordered by
// enabled tier order, `go-core` then `spf13-idiomatic`, then rule ID bytes,
// and together hold every rule of every enabled tier exactly once.
type Result struct {
	BundleVersion string
	// HelperVersion is [HelperVersion] when the Go helper ran and empty when
	// the input held no go.mod.
	HelperVersion string
	Candidates    []Candidate
	NotApplicable []NotApplicable
}

// module is one parsed go.mod with its module root.
type module struct {
	root string
	goMod
}

// Evaluate applies the enabled tiers to one commit's profile input.
//
// It validates the input and enforces the frozen budgets before doing any
// work, then parses every go.mod with the Go helper in module-root byte order.
// The helper is located and version-checked only when the input holds a
// go.mod, so an evaluation without one needs no Go toolchain.
//
// Every failure is typed and non-passing; no error leaves a partial Result.
// Identical input yields an identical Result.
func Evaluate(ctx context.Context, input Input) (Result, error) {
	tiers, files, directories, err := prepare(input)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("evaluating profiles: %w", err)
	}

	var (
		modules       []module
		helperVersion string
	)
	if len(files) > 0 {
		opened, err := openHelper(ctx)
		if err != nil {
			return Result{}, err
		}
		modules, err = parseModules(ctx, opened, files)
		if err != nil {
			return Result{}, err
		}
		helperVersion = HelperVersion
	}

	result, err := evaluateRules(ctx, tiers, modules, directories)
	if err != nil {
		return Result{}, err
	}
	result.HelperVersion = helperVersion
	return result, nil
}

// prepare validates the input, enforces the budgets, and returns the enabled
// profiles in tier order, the go.mod files in module-root byte order, and the
// byte-sorted Go package directories. The entry-count budgets are checked
// before any entry is read, so an oversized listing costs nothing beyond its
// count.
func prepare(input Input) ([]Profile, []ModFile, []string, error) {
	if input.BundleVersion != BundleVersion {
		return nil, nil, nil, &UnknownVersionError{Version: input.BundleVersion}
	}
	tiers, err := enabledProfiles(input.Tiers)
	if err != nil {
		return nil, nil, nil, err
	}

	if len(input.ModFiles) > MaxModFiles {
		return nil, nil, nil, &BudgetError{Budget: BudgetModFiles, Observed: len(input.ModFiles), Limit: MaxModFiles}
	}
	if len(input.GoPaths) > MaxGoPaths {
		return nil, nil, nil, &BudgetError{Budget: BudgetGoPaths, Observed: len(input.GoPaths), Limit: MaxGoPaths}
	}

	files := slices.Clone(input.ModFiles)
	slices.SortFunc(files, func(a, b ModFile) int { return strings.Compare(a.Path, b.Path) })
	for i, file := range files {
		if err := validatePath("go.mod path", file.Path); err != nil {
			return nil, nil, nil, err
		}
		if baseName(file.Path) != modFileName {
			return nil, nil, nil, &InputError{Field: "go.mod path", Value: file.Path, Reason: "last segment is not go.mod"}
		}
		if i > 0 && files[i-1].Path == file.Path {
			return nil, nil, nil, &InputError{Field: "go.mod path", Value: file.Path, Reason: "repeated path"}
		}
		if len(file.Data) > MaxModFileBytes {
			return nil, nil, nil, &BudgetError{
				Budget:   BudgetModFileBytes,
				Observed: len(file.Data),
				Limit:    MaxModFileBytes,
				Path:     file.Path,
			}
		}
	}
	// Sorting by path and sorting by parent directory disagree when a
	// directory name sorts between `/` and the end of a sibling's name, and
	// the contract orders module roots.
	slices.SortFunc(files, func(a, b ModFile) int {
		return strings.Compare(parentDirectory(a.Path), parentDirectory(b.Path))
	})

	directories, err := packageDirectories(input.GoPaths)
	if err != nil {
		return nil, nil, nil, err
	}
	return tiers, files, directories, nil
}

// enabledProfiles returns the profiles of the enabled tiers in tier order.
func enabledProfiles(tiers []Tier) ([]Profile, error) {
	if len(tiers) == 0 {
		return nil, &InputError{Field: "tiers", Reason: "no tier is enabled"}
	}

	enabled := make(map[Tier]bool, len(tiers))
	for _, tier := range tiers {
		if _, err := LookupTier(string(tier)); err != nil {
			return nil, err
		}
		if enabled[tier] {
			return nil, &InputError{Field: "tier", Value: string(tier), Reason: "enabled more than once"}
		}
		enabled[tier] = true
	}

	var selected []Profile
	for _, candidate := range Profiles() {
		if enabled[candidate.Tier] {
			selected = append(selected, candidate)
		}
	}
	return selected, nil
}

// ExcludedPath reports whether a repository-relative path is outside profile
// input because one of its `/` separated segments is exactly `testdata`. The
// Go command ignores such directories, so a `go.mod` or `.go` file below one
// is a fixture: it is not read, not counted against a budget, and is neither a
// module nor part of a package directory. The comparison is byte exact.
func ExcludedPath(path string) bool {
	for segment := range strings.SplitSeq(path, string(pathSeparator)) {
		if segment == testdataSegment {
			return true
		}
	}
	return false
}

// validatePath rejects a path no exclusion-honoring tree listing produces.
func validatePath(field, path string) error {
	if path == "" {
		return &InputError{Field: field, Value: path, Reason: "empty path"}
	}
	if strings.IndexByte(path, 0) >= 0 {
		return &InputError{Field: field, Value: path, Reason: "NUL byte"}
	}
	for segment := range strings.SplitSeq(path, string(pathSeparator)) {
		switch segment {
		case "":
			return &InputError{Field: field, Value: path, Reason: "empty segment"}
		case ".", "..":
			return &InputError{Field: field, Value: path, Reason: "relative segment"}
		case vendorSegment:
			return &InputError{Field: field, Value: path, Reason: "vendor segment"}
		case testdataSegment:
			return &InputError{Field: field, Value: path, Reason: "testdata segment"}
		}
	}
	return nil
}

// packageDirectories validates the `.go` paths and returns the byte-sorted
// directories holding at least one non-test `.go` path.
func packageDirectories(goPaths []string) ([]string, error) {
	sorted := slices.Clone(goPaths)
	slices.Sort(sorted)

	var directories []string
	for i, path := range sorted {
		if err := validatePath(".go path", path); err != nil {
			return nil, err
		}
		if !strings.HasSuffix(path, goSuffix) {
			return nil, &InputError{Field: ".go path", Value: path, Reason: "does not end in .go"}
		}
		if i > 0 && sorted[i-1] == path {
			return nil, &InputError{Field: ".go path", Value: path, Reason: "repeated path"}
		}
		if strings.HasSuffix(path, testSuffix) {
			continue
		}
		directories = append(directories, parentDirectory(path))
	}

	slices.Sort(directories)
	return slices.Compact(directories), nil
}

// parentDirectory returns the directory of a validated path, `.` for a
// root-level entry.
func parentDirectory(path string) string {
	separator := strings.LastIndexByte(path, pathSeparator)
	if separator < 0 {
		return rootDirectory
	}
	return path[:separator]
}

// baseName returns the last segment of a path or directory.
func baseName(path string) string {
	return path[strings.LastIndexByte(path, pathSeparator)+1:]
}

// parseModules parses each go.mod, in the order given, and attributes every
// input failure to its path.
func parseModules(ctx context.Context, parser *helper, files []ModFile) ([]module, error) {
	modules := make([]module, 0, len(files))
	for _, file := range files {
		parsed, err := parser.parse(ctx, file.Data)
		if err != nil {
			var (
				malformed  *MalformedGoModError
				unexpected *HelperOutputError
			)
			switch {
			case errors.As(err, &malformed):
				malformed.Path = file.Path
			case errors.As(err, &unexpected):
				unexpected.Path = file.Path
			}
			return nil, err
		}
		modules = append(modules, module{root: parentDirectory(file.Path), goMod: parsed})
	}
	return modules, nil
}

// evaluateRules applies the enabled profiles to parsed modules and package
// directories. It runs no subprocess, so every rule is testable from plain
// values. modules must hold distinct roots and directories must be distinct.
// Cancellation is observed before every rule and before the result is
// returned, so a cancelled evaluation never yields a Result.
func evaluateRules(ctx context.Context, tiers []Profile, modules []module, directories []string) (Result, error) {
	modules = slices.Clone(modules)
	slices.SortFunc(modules, func(a, b module) int { return strings.Compare(a.root, b.root) })
	if err := rejectDuplicateModulePaths(modules); err != nil {
		return Result{}, err
	}

	directories = slices.Clone(directories)
	slices.Sort(directories)

	result := Result{BundleVersion: BundleVersion}
	for _, tier := range tiers {
		for _, rule := range tier.Rules {
			if err := ctx.Err(); err != nil {
				return Result{}, fmt.Errorf("evaluating profiles: %w", err)
			}
			reason, checked := applicability(rule, modules, directories)
			if checked == 0 {
				result.NotApplicable = append(result.NotApplicable, NotApplicable{
					Tier:   rule.Tier,
					RuleID: rule.ID,
					Reason: reason,
				})
				continue
			}

			evidence, err := ruleEvidence(rule, modules, directories)
			if err != nil {
				return Result{}, err
			}
			slices.SortFunc(evidence, compareEvidence)
			// A go.mod may repeat a directive verbatim; a fact is recorded once.
			evidence = slices.Compact(evidence)
			result.Candidates = append(result.Candidates, Candidate{
				Origin:             Origin,
				Tier:               rule.Tier,
				RuleID:             rule.ID,
				ProfileVersion:     tier.Version,
				SourceURL:          tier.SourceURL,
				SourceCommit:       tier.SourceCommit,
				SourceCommitPinned: tier.SourceCommitPinned,
				Expectation:        rule.Expectation,
				Complies:           !slices.ContainsFunc(evidence, func(e Evidence) bool { return e.Violation }),
				Checked:            checked,
				Evidence:           evidence,
			})
		}
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("evaluating profiles: %w", err)
	}
	return result, nil
}

// rejectDuplicateModulePaths requires root-sorted modules, so the reported
// roots are the two smallest that share the smallest duplicated path.
func rejectDuplicateModulePaths(modules []module) error {
	byPath := slices.Clone(modules)
	slices.SortStableFunc(byPath, func(a, b module) int { return strings.Compare(a.modulePath, b.modulePath) })
	for i := 1; i < len(byPath); i++ {
		if byPath[i-1].modulePath == byPath[i].modulePath {
			return &DuplicateModulePathError{
				ModulePath: byPath[i].modulePath,
				First:      byPath[i-1].root,
				Second:     byPath[i].root,
			}
		}
	}
	return nil
}

// applicability returns the number of inputs a rule examines and, for a rule
// with none, why it is not applicable.
func applicability(rule Rule, modules []module, directories []string) (Reason, int) {
	switch rule.Applicability {
	case AppliesToGoMod:
		return ReasonNoGoMod, len(modules)
	case AppliesToPackageDirectory:
		return ReasonNoPackageDirectory, len(directories)
	default:
		return "", 0
	}
}

func compareEvidence(a, b Evidence) int {
	violation := func(e Evidence) int {
		if e.Violation {
			return 1
		}
		return 0
	}
	return cmp.Or(
		strings.Compare(a.ModuleRoot, b.ModuleRoot),
		strings.Compare(a.ModulePath, b.ModulePath),
		strings.Compare(a.GoDirective, b.GoDirective),
		strings.Compare(a.Directory, b.Directory),
		cmp.Compare(a.Depth, b.Depth),
		strings.Compare(a.Replacement.Old.Path, b.Replacement.Old.Path),
		strings.Compare(a.Replacement.Old.Version, b.Replacement.Old.Version),
		strings.Compare(a.Replacement.New.Path, b.Replacement.New.Path),
		strings.Compare(a.Replacement.New.Version, b.Replacement.New.Version),
		strings.Compare(a.Requirement.Path, b.Requirement.Path),
		strings.Compare(a.Requirement.Version, b.Requirement.Version),
		cmp.Compare(violation(a), violation(b)),
	)
}
