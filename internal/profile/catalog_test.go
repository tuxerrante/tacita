package profile

import (
	"errors"
	"slices"
	"testing"
)

// TestProfilesMatchTheFrozenBundle pins every identifier and provenance value
// docs/profiles.md freezes, so an edit to the catalog fails here first.
func TestProfilesMatchTheFrozenBundle(t *testing.T) {
	if BundleVersion != "profiles/v1" {
		t.Errorf("BundleVersion = %q, want profiles/v1", BundleVersion)
	}
	if Origin != "profile" {
		t.Errorf("Origin = %q, want profile", Origin)
	}

	want := []struct {
		tier         Tier
		version      string
		sourceURL    string
		sourceCommit string
		pinned       bool
		rules        []string
		applies      []Applicability
	}{
		{
			tier:      "go-core",
			version:   "go-core/v1",
			sourceURL: "https://go.dev/ref/mod",
			rules:     []string{"go-version-floor", "module-topology", "no-local-replace", "semantic-import-version"},
			applies:   []Applicability{AppliesToGoMod, AppliesToGoMod, AppliesToGoMod, AppliesToGoMod},
		},
		{
			tier:         "spf13-idiomatic",
			version:      "spf13-idiomatic/v1",
			sourceURL:    "https://github.com/spf13/go-skills/blob/e67851cfcca008592c7c4965b8220c7cb37e2f1c/go/SKILL.md",
			sourceCommit: "e67851cfcca008592c7c4965b8220c7cb37e2f1c",
			pinned:       true,
			rules:        []string{"domain-over-layers", "max-package-depth", "no-generic-packages", "no-heavy-test-frameworks"},
			applies: []Applicability{
				AppliesToPackageDirectory, AppliesToPackageDirectory, AppliesToPackageDirectory, AppliesToGoMod,
			},
		},
	}

	got := Profiles()
	if len(got) != len(want) {
		t.Fatalf("Profiles() holds %d tiers, want %d", len(got), len(want))
	}
	for i, tier := range want {
		profile := got[i]
		if profile.Tier != tier.tier || profile.Version != tier.version || profile.SourceURL != tier.sourceURL {
			t.Errorf("profile %d = %q %q %q, want %q %q %q",
				i, profile.Tier, profile.Version, profile.SourceURL, tier.tier, tier.version, tier.sourceURL)
		}
		if profile.SourceCommit != tier.sourceCommit || profile.SourceCommitPinned != tier.pinned {
			t.Errorf("profile %q source commit = %q pinned %t, want %q pinned %t",
				profile.Tier, profile.SourceCommit, profile.SourceCommitPinned, tier.sourceCommit, tier.pinned)
		}

		var ids []string
		for j, rule := range profile.Rules {
			ids = append(ids, rule.ID)
			if rule.Tier != tier.tier {
				t.Errorf("rule %q tier = %q, want %q", rule.ID, rule.Tier, tier.tier)
			}
			if rule.Expectation == "" {
				t.Errorf("rule %q has no expectation", rule.ID)
			}
			if j < len(tier.applies) && rule.Applicability != tier.applies[j] {
				t.Errorf("rule %q applicability = %q, want %q", rule.ID, rule.Applicability, tier.applies[j])
			}
		}
		if !slices.Equal(ids, tier.rules) {
			t.Errorf("profile %q rules = %q, want %q", profile.Tier, ids, tier.rules)
		}
		if !slices.IsSorted(ids) {
			t.Errorf("profile %q rules are not in rule ID byte order: %q", profile.Tier, ids)
		}
	}
}

func TestProfilesReturnsACopy(t *testing.T) {
	first := Profiles()
	first[0].Rules[0].ID = "changed"
	first[1].Tier = "changed"

	second := Profiles()
	if second[0].Rules[0].ID != "go-version-floor" || second[1].Tier != TierSpf13Idiomatic {
		t.Fatalf("Profiles() exposed the bundle to mutation: %+v", second)
	}
}

func TestLookups(t *testing.T) {
	t.Run("tier", func(t *testing.T) {
		profile, err := LookupTier("spf13-idiomatic")
		if err != nil || profile.Version != "spf13-idiomatic/v1" {
			t.Fatalf("LookupTier() = %q, %v", profile.Version, err)
		}

		_, err = LookupTier("go-extra")
		var unknown *UnknownTierError
		if !errors.Is(err, ErrUnknownTier) || !errors.As(err, &unknown) || unknown.Tier != "go-extra" {
			t.Fatalf("LookupTier(go-extra) error = %v, want an UnknownTierError", err)
		}
	})

	t.Run("profile version", func(t *testing.T) {
		profile, err := LookupProfile("go-core/v1")
		if err != nil || profile.Tier != TierGoCore {
			t.Fatalf("LookupProfile() = %q, %v", profile.Tier, err)
		}

		for _, version := range []string{"go-core/v2", "go-core", "profiles/v1", ""} {
			_, err := LookupProfile(version)
			var unknown *UnknownVersionError
			if !errors.Is(err, ErrUnknownVersion) || !errors.As(err, &unknown) || unknown.Version != version {
				t.Errorf("LookupProfile(%q) error = %v, want an UnknownVersionError", version, err)
			}
		}
	})

	t.Run("rule", func(t *testing.T) {
		rule, err := LookupRule("go-core/no-local-replace")
		if err != nil || rule.ID != "no-local-replace" || rule.Identity() != "go-core/no-local-replace" {
			t.Fatalf("LookupRule() = %+v, %v", rule, err)
		}

		for _, identity := range []string{"no-local-replace", "go-core/no-root-pkg", "go-core/max-package-depth", "go-core/"} {
			_, err := LookupRule(identity)
			var unknown *UnknownRuleError
			if !errors.Is(err, ErrUnknownRule) || !errors.As(err, &unknown) || unknown.Identity != identity {
				t.Errorf("LookupRule(%q) error = %v, want an UnknownRuleError", identity, err)
			}
		}

		if _, err := LookupRule("go-extra/module-topology"); !errors.Is(err, ErrUnknownTier) {
			t.Errorf("LookupRule(go-extra/module-topology) error = %v, want ErrUnknownTier", err)
		}
	})
}

// TestEveryCatalogRuleHasEvidence keeps the catalog and the rule logic in
// step: a rule added to one and not the other is an unknown rule.
func TestEveryCatalogRuleHasEvidence(t *testing.T) {
	for _, profile := range Profiles() {
		for _, rule := range profile.Rules {
			if _, err := ruleEvidence(rule, nil, nil); err != nil {
				t.Errorf("ruleEvidence(%q) error = %v", rule.Identity(), err)
			}
		}
	}

	_, err := ruleEvidence(Rule{Tier: TierGoCore, ID: "no-root-pkg"}, nil, nil)
	if !errors.Is(err, ErrUnknownRule) {
		t.Errorf("ruleEvidence(go-core/no-root-pkg) error = %v, want ErrUnknownRule", err)
	}
}
