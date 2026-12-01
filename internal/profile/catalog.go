// Package profile evaluates the frozen profile tiers of docs/profiles.md
// against plain values a caller read from one resolved commit.
//
// The package runs no Git command and renders no report. Its only subprocess
// is the Go metadata parser, and only when the input holds a go.mod file.
package profile

import (
	"slices"
	"strings"
)

const (
	// BundleVersion is the profile bundle this package implements.
	BundleVersion = "profiles/v1"
	// Origin is the candidate origin of every profile candidate.
	Origin = "profile"
)

// Tier names one independently enabled profile tier.
type Tier string

const (
	// TierGoCore is the tier grounded in the official Go module documentation.
	TierGoCore Tier = "go-core"
	// TierSpf13Idiomatic is the tier selected from the pinned spf13/go-skills
	// revision.
	TierSpf13Idiomatic Tier = "spf13-idiomatic"
)

// Applicability names the evidence a rule needs before it proposes anything.
type Applicability string

const (
	// AppliesToGoMod applies a rule when the commit holds at least one valid
	// go.mod.
	AppliesToGoMod Applicability = "go_mod"
	// AppliesToPackageDirectory applies a rule when the commit holds at least
	// one Go package directory.
	AppliesToPackageDirectory Applicability = "go_package_directory"
)

// Rule is one frozen profile rule.
type Rule struct {
	Tier Tier
	ID   string
	// Applicability is the evidence the rule needs to be applicable.
	Applicability Applicability
	// Expectation is the proposed expectation, verbatim from the contract.
	Expectation string
}

// Identity returns the rule identity `<tier>/<rule-id>`.
func (r Rule) Identity() string {
	return string(r.Tier) + "/" + r.ID
}

// Profile is one tier with its provenance and its rules in rule ID byte order.
type Profile struct {
	Tier Tier
	// Version is the profile version, such as `go-core/v1`.
	Version string
	// SourceURL is the guidance the tier is grounded in.
	SourceURL string
	// SourceCommit is the pinned source revision. It is empty, and
	// SourceCommitPinned is false, when the contract pins no revision for the
	// tier.
	SourceCommit       string
	SourceCommitPinned bool
	Rules              []Rule
}

const (
	ruleModuleTopology        = "module-topology"
	ruleGoVersionFloor        = "go-version-floor"
	ruleNoLocalReplace        = "no-local-replace"
	ruleSemanticImportVersion = "semantic-import-version"
	ruleMaxPackageDepth       = "max-package-depth"
	ruleDomainOverLayers      = "domain-over-layers"
	ruleNoGenericPackages     = "no-generic-packages"
	ruleNoHeavyTestFrameworks = "no-heavy-test-frameworks"
)

// profiles holds the bundle in enabled tier order.
var profiles = []Profile{
	{
		Tier:      TierGoCore,
		Version:   "go-core/v1",
		SourceURL: "https://go.dev/ref/mod",
		Rules: []Rule{
			{
				Tier:          TierGoCore,
				ID:            ruleGoVersionFloor,
				Applicability: AppliesToGoMod,
				Expectation:   "Every module declares `go 1.25` or newer",
			},
			{
				Tier:          TierGoCore,
				ID:            ruleModuleTopology,
				Applicability: AppliesToGoMod,
				Expectation:   "Preserve the exact set of module roots and declared module paths unless a maintainer edits the ratified rule",
			},
			{
				Tier:          TierGoCore,
				ID:            ruleNoLocalReplace,
				Applicability: AppliesToGoMod,
				Expectation:   "No `replace` target is a local filesystem path without a module version",
			},
			{
				Tier:          TierGoCore,
				ID:            ruleSemanticImportVersion,
				Applicability: AppliesToGoMod,
				Expectation:   "Module path suffixes use `/vN` with `N >= 2`, except documented `gopkg.in` `.vN` paths",
			},
		},
	},
	{
		Tier:               TierSpf13Idiomatic,
		Version:            "spf13-idiomatic/v1",
		SourceURL:          "https://github.com/spf13/go-skills/blob/e67851cfcca008592c7c4965b8220c7cb37e2f1c/go/SKILL.md",
		SourceCommit:       "e67851cfcca008592c7c4965b8220c7cb37e2f1c",
		SourceCommitPinned: true,
		Rules: []Rule{
			{
				Tier:          TierSpf13Idiomatic,
				ID:            ruleDomainOverLayers,
				Applicability: AppliesToPackageDirectory,
				Expectation:   "No package directory basename is `service`, `repository`, `controller`, or `domain`",
			},
			{
				Tier:          TierSpf13Idiomatic,
				ID:            ruleMaxPackageDepth,
				Applicability: AppliesToPackageDirectory,
				Expectation:   "Package directories are at most two segments below their nearest module root, not counting a first segment named `internal`, `cmd`, or `pkg`",
			},
			{
				Tier:          TierSpf13Idiomatic,
				ID:            ruleNoGenericPackages,
				Applicability: AppliesToPackageDirectory,
				Expectation:   "No package directory basename is `utils`, `helpers`, or `common`",
			},
			{
				Tier:          TierSpf13Idiomatic,
				ID:            ruleNoHeavyTestFrameworks,
				Applicability: AppliesToGoMod,
				Expectation:   "Module requirements exclude Ginkgo and mock-generation frameworks",
			},
		},
	},
}

// Profiles returns the profile bundle in enabled tier order, `go-core` then
// `spf13-idiomatic`. The result is a copy the caller may modify.
func Profiles() []Profile {
	bundle := slices.Clone(profiles)
	for i := range bundle {
		bundle[i].Rules = slices.Clone(bundle[i].Rules)
	}
	return bundle
}

// LookupTier returns the profile of a tier, or an [UnknownTierError].
func LookupTier(name string) (Profile, error) {
	for _, candidate := range Profiles() {
		if string(candidate.Tier) == name {
			return candidate, nil
		}
	}
	return Profile{}, &UnknownTierError{Tier: name}
}

// LookupProfile returns the profile with a profile version such as
// `go-core/v1`, or an [UnknownVersionError].
func LookupProfile(version string) (Profile, error) {
	for _, candidate := range Profiles() {
		if candidate.Version == version {
			return candidate, nil
		}
	}
	return Profile{}, &UnknownVersionError{Version: version}
}

// LookupRule returns the rule with the identity `<tier>/<rule-id>`. An
// identity without a separator or outside its tier is an [UnknownRuleError];
// an identity naming a tier outside the bundle is an [UnknownTierError].
func LookupRule(identity string) (Rule, error) {
	tier, id, found := strings.Cut(identity, "/")
	if !found {
		return Rule{}, &UnknownRuleError{Identity: identity}
	}
	selected, err := LookupTier(tier)
	if err != nil {
		return Rule{}, err
	}
	for _, rule := range selected.Rules {
		if rule.ID == id {
			return rule, nil
		}
	}
	return Rule{}, &UnknownRuleError{Identity: identity}
}
