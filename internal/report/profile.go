package report

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Profile identifiers.
const (
	// profileOrigin is the origin of every profile candidate.
	profileOrigin = "profile"
	// ProfileHelperVersion is the frozen go-core parser toolchain, the only
	// helper version a profile report may name.
	ProfileHelperVersion = "go1.27.0"
	// ReasonProfileNotApplicable is why a profile record emits no candidate.
	ReasonProfileNotApplicable = "profile_not_applicable"
	// minimumApplicableProfiles is the frozen number of applicable candidates
	// the adoption study needs before timing can pass.
	minimumApplicableProfiles = 3
	// maxProfileText bounds a record's source URL and expectation text.
	maxProfileText = 2048
)

// Applicability bases: what a rule needs at the resolved commit to apply, and
// what it examines there.
const (
	basisGoMod            = "go_mod"
	basisPackageDirectory = "package_directory"
)

// checkedUnits names, for text, the inputs a rule of each basis examines.
var checkedUnits = map[string]string{
	basisGoMod:            "go_mod_files",
	basisPackageDirectory: "package_directories",
}

// profileRule is one frozen rule and its applicability basis.
type profileRule struct {
	id    string
	basis string
}

// profileTier is one frozen tier: its version, pinned source commit when the
// source is a repository revision, and its rules in rule-ID byte order.
type profileTier struct {
	id           string
	version      string
	sourceCommit string
	rules        []profileRule
}

// profileCatalog is the frozen profiles/v1 catalog in enabled tier order.
var profileCatalog = []profileTier{
	{
		id:      "go-core",
		version: "go-core/v1",
		rules: []profileRule{
			{id: "go-version-floor", basis: basisGoMod},
			{id: "module-topology", basis: basisGoMod},
			{id: "no-local-replace", basis: basisGoMod},
			{id: "semantic-import-version", basis: basisGoMod},
		},
	},
	{
		id:           "spf13-idiomatic",
		version:      "spf13-idiomatic/v1",
		sourceCommit: "e67851cfcca008592c7c4965b8220c7cb37e2f1c",
		rules: []profileRule{
			{id: "domain-over-layers", basis: basisPackageDirectory},
			{id: "max-package-depth", basis: basisPackageDirectory},
			{id: "no-generic-packages", basis: basisPackageDirectory},
			{id: "no-heavy-test-frameworks", basis: basisGoMod},
		},
	},
}

// Profile is one enabled profile rule at the resolved commit: its identity
// and provenance, whether it applies, and, when it does, whether the tree
// complies and the evidence for that.
type Profile struct {
	ID                  string            `json:"id"`
	Origin              string            `json:"origin"`
	Tier                string            `json:"tier"`
	RuleID              string            `json:"rule_id"`
	ProfileVersion      string            `json:"profile_version"`
	SourceURL           string            `json:"source_url"`
	SourceCommit        *string           `json:"source_commit"`
	Expectation         string            `json:"expectation"`
	Applicable          bool              `json:"applicable"`
	NotApplicableReason *string           `json:"not_applicable_reason"`
	Complies            *bool             `json:"complies"`
	Checked             *int              `json:"checked"`
	Evidence            []ProfileEvidence `json:"evidence"`
}

// ProfileEvidence is one evidence fact. Every field but Violation is optional
// and null when the fact does not carry it; a fact carries at least one.
type ProfileEvidence struct {
	ModuleRoot  *Bytes              `json:"module_root"`
	ModulePath  *Bytes              `json:"module_path"`
	GoDirective *Bytes              `json:"go_directive"`
	Directory   *Bytes              `json:"directory"`
	Depth       *int                `json:"depth"`
	Replacement *ProfileReplacement `json:"replacement"`
	Requirement *ProfileRequirement `json:"requirement"`
	Violation   bool                `json:"violation"`
}

// ProfileReplacement is one parsed replace directive. An empty version is the
// directive's own empty version, which is what makes a replacement local.
type ProfileReplacement struct {
	OldPath    Bytes `json:"old_path"`
	OldVersion Bytes `json:"old_version"`
	NewPath    Bytes `json:"new_path"`
	NewVersion Bytes `json:"new_version"`
}

// ProfileRequirement is one parsed module requirement.
type ProfileRequirement struct {
	Path    Bytes `json:"path"`
	Version Bytes `json:"version"`
}

// ProfileCandidateID is the frozen profile candidate ID: SHA-256 over
// tacita-candidate-v1, the profile origin, the tier, and the rule ID, joined
// by single NUL bytes with no trailing NUL.
func ProfileCandidateID(tier string, ruleID string) string {
	return hashFields("tacita-candidate-v1", profileOrigin, tier, ruleID)
}

// ProfileReviewHash is the frozen product-review hash that orders profile
// candidates for presentation: SHA-256 over tacita-product-review-v1, the
// repository object ID, profile-candidate, the profile origin, the tier, and
// the rule ID, joined by single NUL bytes with no trailing NUL.
func ProfileReviewHash(repositoryObjectID string, tier string, ruleID string) string {
	return hashFields("tacita-product-review-v1", repositoryObjectID, "profile-candidate", profileOrigin, tier, ruleID)
}

// CompareProfileEvidence is the canonical evidence order: field by field in
// record order, a null field before any value, byte strings by bytes.
func CompareProfileEvidence(left, right ProfileEvidence) int {
	return cmp.Or(
		compareOptionalBytes(left.ModuleRoot, right.ModuleRoot),
		compareOptionalBytes(left.ModulePath, right.ModulePath),
		compareOptionalBytes(left.GoDirective, right.GoDirective),
		compareOptionalBytes(left.Directory, right.Directory),
		compareOptionalInt(left.Depth, right.Depth),
		compareReplacements(left.Replacement, right.Replacement),
		compareRequirements(left.Requirement, right.Requirement),
		compareBool(left.Violation, right.Violation),
	)
}

func compareOptionalBytes(left, right *Bytes) int {
	if left == nil || right == nil {
		return compareBool(left != nil, right != nil)
	}
	return cmp.Compare(*left, *right)
}

func compareOptionalInt(left, right *int) int {
	if left == nil || right == nil {
		return compareBool(left != nil, right != nil)
	}
	return cmp.Compare(*left, *right)
}

func compareReplacements(left, right *ProfileReplacement) int {
	if left == nil || right == nil {
		return compareBool(left != nil, right != nil)
	}
	return cmp.Or(
		cmp.Compare(left.OldPath, right.OldPath),
		cmp.Compare(left.OldVersion, right.OldVersion),
		cmp.Compare(left.NewPath, right.NewPath),
		cmp.Compare(left.NewVersion, right.NewVersion),
	)
}

func compareRequirements(left, right *ProfileRequirement) int {
	if left == nil || right == nil {
		return compareBool(left != nil, right != nil)
	}
	return cmp.Or(cmp.Compare(left.Path, right.Path), cmp.Compare(left.Version, right.Version))
}

// compareBool orders false before true.
func compareBool(left, right bool) int {
	switch {
	case left == right:
		return 0
	case right:
		return -1
	default:
		return 1
	}
}

// catalogRules counts the frozen catalog's rules.
func catalogRules() int {
	count := 0
	for _, tier := range profileCatalog {
		count += len(tier.rules)
	}

	return count
}

// catalogRule finds a frozen rule and the position of its tier and of the
// rule within the tier.
func catalogRule(tier string, ruleID string) (profileTier, profileRule, [2]int, bool) {
	for tierIndex, entry := range profileCatalog {
		if entry.id != tier {
			continue
		}
		for ruleIndex, rule := range entry.rules {
			if rule.id == ruleID {
				return entry, rule, [2]int{tierIndex, ruleIndex}, true
			}
		}
	}

	return profileTier{}, profileRule{}, [2]int{}, false
}

// boundedText reports whether text is non-empty, valid UTF-8 without C0, DEL,
// or C1 control characters, and within the profile text bound.
func boundedText(text string, limit int) bool {
	if text == "" || len(text) > limit || !utf8.ValidString(text) {
		return false
	}
	return !strings.ContainsFunc(text, func(character rune) bool {
		return character < 0x20 || (character >= 0x7f && character <= 0x9f)
	})
}

// validateProfiles checks every profile record and what its presence implies
// for the rest of the report: profile records and the profile-wide gate appear
// only in a profile report, which holds no inferred-lane section.
func validateProfiles(report Report) error {
	if report.Kind != kindProfile {
		if len(report.Profiles) > 0 {
			return invalid("%s report holds profile records", report.Kind)
		}
		if slices.ContainsFunc(report.Gates, func(gate Gate) bool { return gate.ID == gateApplicableProfiles }) {
			return invalid("%s report holds the profile-wide gate", report.Kind)
		}
		return nil
	}

	if len(report.Configurations)+len(report.Partitions)+len(report.Exclusions)+len(report.Candidates)+
		len(report.Baselines)+len(report.Controls)+len(report.PreregisteredChecks)+len(report.Metrics) > 0 {
		return invalid("profile report holds an inferred-lane section")
	}
	if helper := report.Tool.GoHelperVersion; helper != nil && *helper != ProfileHelperVersion {
		return invalid("profile go_helper_version %q, want %s", *helper, ProfileHelperVersion)
	}
	for _, gate := range report.Gates {
		if gate.ID != gateApplicableProfiles {
			return invalid("profile report holds gate %q", gate.ID)
		}
	}
	if report.Status == statusFailed && len(report.Profiles)+len(report.Gates) > 0 {
		return invalid("failed profile report holds profile records or gates")
	}

	previous := [2]int{-1, -1}
	for index, record := range report.Profiles {
		position, err := validateProfile(record)
		if err != nil {
			return err
		}
		if cmp.Or(cmp.Compare(previous[0], position[0]), cmp.Compare(previous[1], position[1])) >= 0 {
			return invalid("profile records not in strict tier and rule-ID order at %d", index)
		}
		previous = position
	}
	if report.Status == statusComplete {
		return validateProfileShape(report)
	}

	return nil
}

// validateProfile checks one record against the frozen catalog and returns its
// catalog position.
func validateProfile(record Profile) ([2]int, error) {
	tier, _, position, ok := catalogRule(record.Tier, record.RuleID)
	name := record.Tier + "/" + record.RuleID
	switch {
	case !ok:
		return position, invalid("profile rule %q is not in the frozen catalog", name)
	case record.Origin != profileOrigin:
		return position, invalid("profile %s origin %q", name, record.Origin)
	case record.ID != ProfileCandidateID(record.Tier, record.RuleID):
		return position, invalid("profile %s id does not match its identity", name)
	case record.ProfileVersion != tier.version:
		return position, invalid("profile %s version %q, want %s", name, record.ProfileVersion, tier.version)
	case (tier.sourceCommit == "") != (record.SourceCommit == nil) ||
		(record.SourceCommit != nil && *record.SourceCommit != tier.sourceCommit):
		return position, invalid("profile %s source_commit is not the tier's pinned source", name)
	case !strings.HasPrefix(record.SourceURL, "https://") || !boundedText(record.SourceURL, maxProfileText) ||
		strings.Contains(record.SourceURL, " "):
		return position, invalid("profile %s source_url %q", name, record.SourceURL)
	case !boundedText(record.Expectation, maxProfileText):
		return position, invalid("profile %s expectation is empty, unbounded, or not printable UTF-8", name)
	}

	if !record.Applicable {
		if record.NotApplicableReason == nil || *record.NotApplicableReason != ReasonProfileNotApplicable ||
			record.Complies != nil || record.Checked != nil || len(record.Evidence) > 0 {
			return position, invalid("profile %s is not applicable but holds compliance or lacks its reason", name)
		}
		return position, nil
	}
	if record.NotApplicableReason != nil || record.Complies == nil {
		return position, invalid("profile %s is applicable but holds a reason or lacks compliance", name)
	}
	if record.Checked == nil || *record.Checked < 1 {
		return position, invalid("profile %s is applicable but checked no input", name)
	}
	violated := false
	for index, fact := range record.Evidence {
		if fact.ModuleRoot == nil && fact.ModulePath == nil && fact.GoDirective == nil && fact.Directory == nil &&
			fact.Depth == nil && fact.Replacement == nil && fact.Requirement == nil {
			return position, invalid("profile %s evidence %d carries no field", name, index)
		}
		if fact.Depth != nil && *fact.Depth < 0 {
			return position, invalid("profile %s evidence %d depth %d", name, index, *fact.Depth)
		}
		if index > 0 && CompareProfileEvidence(record.Evidence[index-1], fact) >= 0 {
			return position, invalid("profile %s evidence not in strict canonical order at %d", name, index)
		}
		violated = violated || fact.Violation
	}
	if *record.Complies == violated {
		return position, invalid("profile %s complies %t disagrees with its evidence violations", name, *record.Complies)
	}

	return position, nil
}

// validateProfileShape requires a complete profile report to hold every rule
// of each tier it enables, applicability and checked inputs that agree within
// each basis, applicability that agrees with the helper version, the profile budget table with every observed
// budget passing, and exactly the profile-wide gate, decided on the number of
// applicable records.
func validateProfileShape(report Report) error {
	perTier := make(map[string]int)
	applicableByBasis := make(map[string]bool)
	checkedByBasis := make(map[string]int)
	applicable := 0
	for _, record := range report.Profiles {
		_, rule, _, _ := catalogRule(record.Tier, record.RuleID)
		perTier[record.Tier]++
		if seen, ok := applicableByBasis[rule.basis]; ok && seen != record.Applicable {
			return invalid("complete profile report disagrees on %s applicability", rule.basis)
		}
		applicableByBasis[rule.basis] = record.Applicable
		if record.Applicable {
			applicable++
			if seen, ok := checkedByBasis[rule.basis]; ok && seen != *record.Checked {
				return invalid("complete profile report disagrees on the %s inputs checked", rule.basis)
			}
			checkedByBasis[rule.basis] = *record.Checked
		}
	}
	if len(perTier) == 0 {
		return invalid("complete profile report enables no tier")
	}
	for _, tier := range profileCatalog {
		if count, enabled := perTier[tier.id]; enabled && count != len(tier.rules) {
			return invalid("complete profile report holds %d of %d %s rules", count, len(tier.rules), tier.id)
		}
	}
	// Every tier holds a rule that needs a go.mod, so the helper ran exactly
	// when those rules apply.
	if applicableByBasis[basisGoMod] != (report.Tool.GoHelperVersion != nil) {
		return invalid("complete profile report go_helper_version disagrees with go.mod applicability")
	}

	wanted := FrozenProfileBudgets()
	if len(report.Budgets) != len(wanted) {
		return invalid("complete profile report holds %d budgets, want the profile table's %d", len(report.Budgets), len(wanted))
	}
	for index, budget := range report.Budgets {
		if budget.ID != wanted[index].ID {
			return invalid("complete profile report budget %q, want %q", budget.ID, wanted[index].ID)
		}
		if budget.Outcome != nil && *budget.Outcome != outcomePass {
			return invalid("complete profile report exceeds budget %q; exhaustion produces a failed report", budget.ID)
		}
	}

	if len(report.Gates) != 1 {
		return invalid("complete profile report holds %d gates, want the profile-wide gate", len(report.Gates))
	}
	gate := report.Gates[0]
	passes := applicable >= minimumApplicableProfiles
	if gate.Metric.Value == nil || float64(*gate.Metric.Value) != float64(applicable) ||
		(gate.Outcome == outcomePass) != passes {
		return invalid("gate %q does not record the %d applicable profile records", gate.ID, applicable)
	}

	return nil
}

// validateProfileBudgetFailure requires a profile budget failure to name its
// frozen limit and, when Tacita counted the breach, an observation over it.
func validateProfileBudgetFailure(failure Failure) error {
	budget, ok := profileBudgetFailures[failure.Code]
	if !ok {
		return nil
	}
	spec, _ := budgetSpec(budget)
	if failure.Limit == nil || *failure.Limit != spec.Limit || (failure.Observed != nil && *failure.Observed <= spec.Limit) {
		return invalid("failure %q does not report a breach of the frozen %s limit %d", failure.Code, budget, spec.Limit)
	}

	return nil
}

// ApplicableProfilesGate returns the profile-wide gate of a complete profile
// report holding records: its metric is the number of applicable records, and
// it passes at the frozen minimum.
func ApplicableProfilesGate(records []Profile) Gate {
	applicable := 0
	for _, record := range records {
		if record.Applicable {
			applicable++
		}
	}

	metric := Decimal(applicable)
	gate := Gate{
		ID:        gateApplicableProfiles,
		Outcome:   outcomeFail,
		Metric:    Metric{Value: &metric},
		Operator:  gateRequirements[gateApplicableProfiles].operator,
		Threshold: Decimal(minimumApplicableProfiles),
	}
	if applicable >= minimumApplicableProfiles {
		gate.Outcome = outcomePass
	}
	return gate
}

// ApplicableProfiles returns the report's applicable profile records in
// review presentation order: ascending product-review hash.
func ApplicableProfiles(report Report) []Profile {
	var records []Profile
	for _, record := range report.Profiles {
		if record.Applicable {
			records = append(records, record)
		}
	}
	commit := report.Repository.ResolvedCommit
	slices.SortFunc(records, func(left, right Profile) int {
		return cmp.Compare(ProfileReviewHash(commit, left.Tier, left.RuleID), ProfileReviewHash(commit, right.Tier, right.RuleID))
	})

	return records
}
