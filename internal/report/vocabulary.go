package report

import (
	"cmp"
	"slices"
)

// Enumeration values the package itself produces or branches on.
const (
	kindCalibration        = "calibration"
	kindProfile            = "profile"
	statusComplete         = "complete"
	statusFailed           = "failed"
	outcomePass            = "pass"
	outcomeFail            = "fail"
	outcomeInconclusive    = "inconclusive"
	weightUnit             = "unit"
	weightInverseComponent = "inverse-component"
	weightPairNormalized   = "pair-normalized"
	scopeEvent             = "event"
	scopePath              = "path"
	gateNoHistory          = "no_history_control"
	gateUnweighted         = "unweighted_gain"
	gateFrequentGain       = "frequent_consequent_gain"
	gateShuffledGain       = "shuffled_control_gain"
	gateApplicableProfiles = "applicable_profile_candidates"
	baselineNoHistory      = "no_history"
	baselineUnweighted     = "unweighted"
	codeReportBytes        = "budget_report_bytes"
	controlYoungRepository = "young_repository"
	controlTemplateOrigin  = "template_origin"
)

// Frozen enumerations. A value outside them is an encoding and decoding error.
var (
	kinds        = []string{"backtest", kindCalibration, kindProfile}
	statuses     = []string{statusComplete, statusFailed, outcomeInconclusive}
	gateOutcomes = []string{outcomeFail, outcomeInconclusive, outcomePass}
	eventKinds   = []string{"merge-result", "root", "single-parent"}
	pathStatuses = []string{"A", "D", "M", "T"}
	baselineIDs  = []string{"frequent_consequent", "hash_shuffled", "no_history", "unweighted"}
	controlIDs   = []string{controlTemplateOrigin, controlYoungRepository}

	gateIDs = []string{
		"adjacent_jaccard",
		"coverage",
		"cutoff_display",
		"evaluation_windows_covered",
		"frequent_consequent_gain",
		"no_history_control",
		"shuffled_control_gain",
		"unweighted_gain",
	}

	metricReasons = []string{
		"below_inference_floor",
		"empty_candidate_sets",
		"identical_baseline",
		"insufficient_rank_overlap",
		"no_candidates",
		"no_eligible_evaluation_events",
		"no_opportunities",
		"profile_not_applicable",
	}

	failureCodes = []string{
		"budget_elapsed",
		"budget_events",
		"budget_git_stderr",
		"budget_git_stdout",
		"budget_memory",
		"budget_pair_observations",
		"budget_profile_go_mod_bytes",
		"budget_profile_go_mod_files",
		"budget_profile_go_paths",
		"budget_profile_helper_elapsed",
		"budget_profile_helper_stderr",
		"budget_profile_helper_stdout",
		"budget_report_bytes",
		"budget_report_rows",
		"budget_unique_components",
		"budget_unique_pairs",
		"budget_unique_paths",
		"cancelled",
		"incomplete_repository",
		"internal_invariant",
		"malformed_git_output",
		"malformed_profile_input",
		"profile_helper_failure",
		"unsupported_architecture",
		"unsupported_git_version",
		"unsupported_object_format",
		"unsupported_platform",
	}

	limitationCodes = []string{
		"evidence_metadata_confidential",
		"generated_status_not_inferred",
		"human_inspected_holdout",
		"linux_amd64_only",
		"merge_policy_sensitive",
		"profile_policy_opinion",
		"pull_request_boundaries_unavailable",
		"rename_identity_unavailable",
		"self_attested_freeze",
		"sha1_only",
		"single_configuration_holdout",
		"single_reviewer",
		"small_review_sample",
		"timing_label_coupling",
	}
)

// exclusionPairs are the frozen exclusion scope and reason pairs, in record
// order.
var exclusionPairs = [][2]string{
	{scopeEvent, "event_component_limit"},
	{scopeEvent, "event_path_limit"},
	{scopeEvent, "no_eligible_paths"},
	{scopeEvent, "root_event"},
	{scopePath, "gitlink_path"},
	{scopePath, "vendor_path"},
}

// gateRequirement is a development gate's frozen operator and threshold.
type gateRequirement struct {
	operator  string
	threshold float64
}

// gateRequirements are the frozen development requirements and the
// profile-wide requirement by gate ID.
var gateRequirements = map[string]gateRequirement{
	gateApplicableProfiles:       {operator: ">=", threshold: minimumApplicableProfiles},
	"adjacent_jaccard":           {operator: ">=", threshold: 0.50},
	"coverage":                   {operator: ">=", threshold: 0.05},
	"cutoff_display":             {operator: ">=", threshold: 1},
	"evaluation_windows_covered": {operator: ">=", threshold: 1},
	gateFrequentGain:             {operator: ">=", threshold: 0.10},
	gateNoHistory:                {operator: "<=", threshold: 0},
	gateShuffledGain:             {operator: ">=", threshold: 0.05},
	gateUnweighted:               {operator: ">=", threshold: 0},
}

// BudgetSpec is one frozen resource budget and the unit it is counted in.
type BudgetSpec struct {
	ID    string
	Unit  string
	Limit int64
	// Unobserved budgets carry a null canonical observation and outcome:
	// runtime, memory, and sidecar size are observed by the experiment
	// harness, Git output is enforced by stopping the child rather than
	// counted, and a report cannot contain its own byte size. The encoder still
	// enforces the report byte budget.
	Unobserved bool
}

// Budget units.
const (
	unitBytes      = "bytes"
	unitNanosecond = "nanoseconds"
	unitComponents = "components"
	unitPairs      = "pairs"
	unitPaths      = "paths"
)

// FrozenBudgets returns a detached copy of the frozen per-run resource budgets
// in budget-ID order.
func FrozenBudgets() []BudgetSpec {
	return slices.Clone(budgetSpecs)
}

// budgetSpecs is the canonical budget table that validation trusts. It is
// never handed out, so no caller can change a frozen limit.
var budgetSpecs = []BudgetSpec{
	{ID: "distinct_components", Unit: unitComponents, Limit: 50_000},
	{ID: "distinct_pairs", Unit: unitPairs, Limit: 2_000_000},
	{ID: "distinct_paths", Unit: unitPaths, Limit: 2_000_000},
	{ID: "elapsed_time", Unit: unitNanosecond, Limit: 20 * 60 * 1_000_000_000, Unobserved: true},
	{ID: "event_components", Unit: unitComponents, Limit: 100},
	{ID: "event_paths", Unit: unitPaths, Limit: 2_000},
	{ID: "first_parent_events", Unit: "events", Limit: 200_000},
	{ID: "git_stderr", Unit: unitBytes, Limit: 1 << 20, Unobserved: true},
	{ID: "git_stdout", Unit: unitBytes, Limit: 1 << 30, Unobserved: true},
	{ID: "operational_sidecar_bytes", Unit: unitBytes, Limit: 1 << 20, Unobserved: true},
	{ID: "pair_observations", Unit: unitPairs, Limit: 20_000_000},
	{ID: "peak_resident_memory", Unit: unitBytes, Limit: 2 << 30, Unobserved: true},
	{ID: "report_bytes", Unit: unitBytes, Limit: maxReportBytes, Unobserved: true},
	{ID: "report_rows", Unit: "rows", Limit: maxReportRows},
}

// FrozenProfileBudgets returns a detached copy of the budget records a profile
// report holds, in budget-ID order: the frozen profile input budgets, the
// per-invocation helper bounds, and the run-wide budgets that apply to any
// repository run.
func FrozenProfileBudgets() []BudgetSpec {
	specs := slices.Clone(profileBudgetSpecs)
	for _, spec := range budgetSpecs {
		if slices.Contains(runWideBudgetIDs, spec.ID) {
			specs = append(specs, spec)
		}
	}
	slices.SortFunc(specs, func(left, right BudgetSpec) int { return cmp.Compare(left.ID, right.ID) })

	return specs
}

// runWideBudgetIDs are the calibration-table budgets that bound any
// repository run, so a profile report holds them too.
var runWideBudgetIDs = []string{
	"elapsed_time", "git_stderr", "git_stdout", "operational_sidecar_bytes",
	"peak_resident_memory", "report_bytes", "report_rows",
}

// profileBudgetSpecs are the frozen profile input budgets and the bounds on
// one helper invocation. The helper bounds are enforced by stopping the child
// and elapsed time is a runtime duration, so those three records carry a null
// canonical observation.
var profileBudgetSpecs = []BudgetSpec{
	{ID: "profile_go_mod_bytes", Unit: unitBytes, Limit: 1 << 20},
	{ID: "profile_go_mod_files", Unit: "files", Limit: 32},
	{ID: "profile_go_paths", Unit: unitPaths, Limit: 100_000},
	{ID: "profile_helper_elapsed", Unit: unitNanosecond, Limit: 10 * 1_000_000_000, Unobserved: true},
	{ID: "profile_helper_stderr", Unit: unitBytes, Limit: 1 << 20, Unobserved: true},
	{ID: "profile_helper_stdout", Unit: unitBytes, Limit: 16 << 20, Unobserved: true},
}

// profileBudgetFailures names the budget each profile budget failure code
// reports.
var profileBudgetFailures = map[string]string{
	"budget_profile_go_mod_bytes":   "profile_go_mod_bytes",
	"budget_profile_go_mod_files":   "profile_go_mod_files",
	"budget_profile_go_paths":       "profile_go_paths",
	"budget_profile_helper_elapsed": "profile_helper_elapsed",
	"budget_profile_helper_stderr":  "profile_helper_stderr",
	"budget_profile_helper_stdout":  "profile_helper_stdout",
}

// budgetSpec finds a frozen budget of either table by ID.
func budgetSpec(id string) (BudgetSpec, bool) {
	for _, table := range [][]BudgetSpec{budgetSpecs, profileBudgetSpecs} {
		for _, spec := range table {
			if spec.ID == id {
				return spec, true
			}
		}
	}

	return BudgetSpec{}, false
}

func oneOf(values []string, value string) bool {
	return slices.Contains(values, value)
}
