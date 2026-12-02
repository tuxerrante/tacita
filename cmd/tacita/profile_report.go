package main

import (
	"fmt"
	"slices"

	"github.com/tuxerrante/tacita/internal/profile"
	"github.com/tuxerrante/tacita/internal/report"
)

// factField names one optional field of a report evidence fact.
type factField uint8

const (
	factModuleRoot factField = 1 << iota
	factModulePath
	factGoDirective
	factDirectory
	factDepth
	factReplacement
	factRequirement
)

// ruleFactFields names, by rule identity, the fields each rule's evidence
// facts carry. An evaluated fact holds a zero value for every field its rule
// does not fill, and a rule may fill a field with an empty value, such as the
// `go` directive of a module that declares none, so the carried fields are the
// rule's and cannot be read from the values.
var ruleFactFields = map[string]factField{
	"go-core/go-version-floor":                 factModuleRoot | factGoDirective,
	"go-core/module-topology":                  factModuleRoot | factModulePath,
	"go-core/no-local-replace":                 factModuleRoot | factReplacement,
	"go-core/semantic-import-version":          factModuleRoot | factModulePath,
	"spf13-idiomatic/domain-over-layers":       factDirectory,
	"spf13-idiomatic/max-package-depth":        factModuleRoot | factDirectory | factDepth,
	"spf13-idiomatic/no-generic-packages":      factDirectory,
	"spf13-idiomatic/no-heavy-test-frameworks": factModuleRoot | factRequirement,
}

// profileRecords maps one evaluation to the report's profile records: one per
// rule the evaluation decided, applicable or not, in tier order and then rule
// ID byte order.
func profileRecords(result profile.Result) ([]report.Profile, error) {
	candidates := make(map[string]profile.Candidate, len(result.Candidates))
	for _, candidate := range result.Candidates {
		candidates[candidate.Identity()] = candidate
	}
	notApplicable := make(map[string]bool, len(result.NotApplicable))
	for _, rule := range result.NotApplicable {
		notApplicable[string(rule.Tier)+"/"+rule.RuleID] = true
	}

	var records []report.Profile
	for _, tier := range profile.Profiles() {
		for _, rule := range tier.Rules {
			record := report.Profile{
				ID:             report.ProfileCandidateID(string(tier.Tier), rule.ID),
				Origin:         profile.Origin,
				Tier:           string(tier.Tier),
				RuleID:         rule.ID,
				ProfileVersion: tier.Version,
				SourceURL:      tier.SourceURL,
				Expectation:    rule.Expectation,
			}
			if tier.SourceCommitPinned {
				record.SourceCommit = &tier.SourceCommit
			}

			candidate, applicable := candidates[rule.Identity()]
			switch {
			case applicable:
				facts, err := evidenceFacts(rule.Identity(), candidate.Evidence)
				if err != nil {
					return nil, err
				}
				record.Applicable = true
				record.Complies = &candidate.Complies
				record.Checked = &candidate.Checked
				record.Evidence = facts
			case notApplicable[rule.Identity()]:
				reason := report.ReasonProfileNotApplicable
				record.NotApplicableReason = &reason
			default:
				// The rule's tier is not enabled.
				continue
			}
			records = append(records, record)
		}
	}
	if len(records) != len(result.Candidates)+len(result.NotApplicable) {
		return nil, fmt.Errorf("profile evaluation decided %d rules, of which %d are in the profile bundle",
			len(result.Candidates)+len(result.NotApplicable), len(records))
	}

	return records, nil
}

// evidenceFacts maps one rule's evaluated evidence to report facts. The
// evaluation already records each fact once in the report's canonical order,
// which the report encoder checks.
func evidenceFacts(identity string, evidence []profile.Evidence) ([]report.ProfileEvidence, error) {
	carried, ok := ruleFactFields[identity]
	if !ok {
		return nil, fmt.Errorf("profile rule %s has no evidence mapping", identity)
	}

	facts := make([]report.ProfileEvidence, len(evidence))
	for index, evaluated := range evidence {
		fact := report.ProfileEvidence{Violation: evaluated.Violation}
		if carried&factModuleRoot != 0 {
			fact.ModuleRoot = byteIdentity(evaluated.ModuleRoot)
		}
		if carried&factModulePath != 0 {
			fact.ModulePath = byteIdentity(evaluated.ModulePath)
		}
		if carried&factGoDirective != 0 {
			fact.GoDirective = byteIdentity(evaluated.GoDirective)
		}
		if carried&factDirectory != 0 {
			fact.Directory = byteIdentity(evaluated.Directory)
		}
		if carried&factDepth != 0 {
			fact.Depth = &evaluated.Depth
		}
		if carried&factReplacement != 0 {
			fact.Replacement = &report.ProfileReplacement{
				OldPath:    report.Bytes(evaluated.Replacement.Old.Path),
				OldVersion: report.Bytes(evaluated.Replacement.Old.Version),
				NewPath:    report.Bytes(evaluated.Replacement.New.Path),
				NewVersion: report.Bytes(evaluated.Replacement.New.Version),
			}
		}
		if carried&factRequirement != 0 {
			fact.Requirement = &report.ProfileRequirement{
				Path:    report.Bytes(evaluated.Requirement.Path),
				Version: report.Bytes(evaluated.Requirement.Version),
			}
		}
		facts[index] = fact
	}

	return facts, nil
}

func byteIdentity(value string) *report.Bytes {
	identity := report.Bytes(value)
	return &identity
}

// profileLimitations returns the limitation codes of a profile report, in
// code order. Every report carries the frozen boundary's platform and object
// format limits and discloses that profile rules are policy opinions. The
// history limitations of the inferred lane are absent, because a profile
// report reads one commit's tree and no history.
//
// The report of the adoption study's commit additionally carries the three
// disclosures every report of the experiment carries and the four an adoption
// report adds. They describe the experiment, not the repository, so no other
// run claims them.
func profileLimitations(study bool) []string {
	limitations := []string{"linux_amd64_only", "profile_policy_opinion", "sha1_only"}
	if study {
		limitations = append(limitations,
			"evidence_metadata_confidential",
			"human_inspected_holdout",
			"self_attested_freeze",
			"single_configuration_holdout",
			"single_reviewer",
			"small_review_sample",
			"timing_label_coupling",
		)
	}
	slices.Sort(limitations)

	return limitations
}
