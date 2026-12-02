package report

import (
	"bytes"
	"time"
)

// Profile review result identifiers and frozen limits.
const (
	ProfileReviewSchema = "tacita.profile-review-result/v1"
	// AdoptionLimit is the frozen adoption budget: the third acceptance must
	// come no later than this after the clock starts.
	AdoptionLimit = 10 * time.Minute
	// RequiredAcceptances is how many ratifications at warn pass adoption and
	// stop the clock, and so the fewest applicable candidates a study needs.
	RequiredAcceptances = 3
	// maxProfileReviewBytes bounds a review result, which lists at most the
	// catalog's rules, on encoding and before it is parsed.
	maxProfileReviewBytes = 1 << 20
	// maxReviewerID bounds the free-form reviewer identifier.
	maxReviewerID = 256
)

// Review decisions, reviewer kinds, the interrupted outcome, and the reasons
// a review does not pass.
const (
	DecisionAcceptAtWarn = "accept_at_warn"
	DecisionReject       = "reject"

	ReviewerHuman          = "human"
	ReviewerAutomatedAgent = "automated_agent"

	// OutcomeInvalid is the outcome of a review interrupted from outside; the
	// other outcomes are the gate outcomes pass and fail.
	OutcomeInvalid = "invalid"

	ReasonAdoptionTimeLimit    = "adoption_time_limit"
	ReasonTooFewAccepted       = "too_few_accepted"
	ReasonTooFewApplicable     = "too_few_applicable_candidates"
	ReasonExternalInterruption = "external_interruption"
)

var (
	reviewDecisions = []string{DecisionAcceptAtWarn, DecisionReject}
	reviewerKinds   = []string{ReviewerAutomatedAgent, ReviewerHuman}
)

// ProfileReview is the canonical tacita.profile-review-result/v1 artifact of
// one timed profile adoption study: the embedded fields followed by the
// digest over them.
type ProfileReview struct {
	ProfileReviewFields
	ResultDigest string `json:"result_digest"`
}

// ProfileReviewFields are the review result fields the digest covers, in
// order.
type ProfileReviewFields struct {
	Schema             string                   `json:"schema"`
	ReportDigest       string                   `json:"report_digest"`
	RepositoryObjectID string                   `json:"repository_object_id"`
	Reviewer           Reviewer                 `json:"reviewer"`
	Candidates         []ProfileReviewCandidate `json:"candidates"`
	ElapsedDurationNS  int64                    `json:"elapsed_duration_ns"`
	Outcome            string                   `json:"outcome"`
	Reason             *string                  `json:"reason"`
}

// Reviewer identifies who decided: a free-form identifier and whether that
// reviewer is a person or an automated agent.
type Reviewer struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// ProfileReviewCandidate is one applicable profile candidate in presentation
// order. Decision and DecidedAtNS are null for a candidate the study stopped
// before deciding; DecidedAtNS is the clock reading when the decision was
// entered.
type ProfileReviewCandidate struct {
	ID          string  `json:"id"`
	Origin      string  `json:"origin"`
	Tier        string  `json:"tier"`
	RuleID      string  `json:"rule_id"`
	Decision    *string `json:"decision"`
	DecidedAtNS *int64  `json:"decided_at_ns"`
}

// ProfileReviewCandidates lists a profile report's applicable candidates in
// presentation order, undecided: what a study presents and what its review
// result must hold.
func ProfileReviewCandidates(report Report) []ProfileReviewCandidate {
	candidates := []ProfileReviewCandidate{}
	for _, record := range ApplicableProfiles(report) {
		candidates = append(candidates, ProfileReviewCandidate{
			ID: record.ID, Origin: record.Origin, Tier: record.Tier, RuleID: record.RuleID,
		})
	}

	return candidates
}

// NewProfileReview seals fields with their digest.
func NewProfileReview(fields ProfileReviewFields) (ProfileReview, error) {
	fields.Candidates = nonNil(fields.Candidates)
	if err := validateProfileReview(fields); err != nil {
		return ProfileReview{}, err
	}
	digest, err := fieldsDigest(fields)
	if err != nil {
		return ProfileReview{}, err
	}

	return ProfileReview{ProfileReviewFields: fields, ResultDigest: digest}, nil
}

// EncodeProfileReview renders the canonical review result bytes after
// checking its contents, its digest, and its byte bound.
func EncodeProfileReview(review ProfileReview) ([]byte, error) {
	review.Candidates = nonNil(review.Candidates)
	if err := validateProfileReview(review.ProfileReviewFields); err != nil {
		return nil, err
	}
	digest, err := fieldsDigest(review.ProfileReviewFields)
	if err != nil {
		return nil, err
	}
	if digest != review.ResultDigest {
		return nil, invalid("result_digest does not cover the review result fields")
	}
	encoded, err := canonicalJSON(review)
	if err != nil {
		return nil, &EncodeError{Detail: err.Error()}
	}
	encoded = append(encoded, '\n')
	if len(encoded) > maxProfileReviewBytes {
		return nil, invalid("profile review result holds %d bytes, bound %d", len(encoded), maxProfileReviewBytes)
	}

	return encoded, nil
}

// DecodeProfileReview parses canonical review result bytes and verifies the
// digest.
func DecodeProfileReview(data []byte) (ProfileReview, error) {
	if len(data) > maxProfileReviewBytes {
		return ProfileReview{}, &DecodeError{Detail: "profile review result exceeds its byte bound"}
	}
	var review ProfileReview
	if err := strictUnmarshal(data, &review); err != nil {
		return ProfileReview{}, err
	}
	canonical, err := EncodeProfileReview(review)
	if err != nil {
		return ProfileReview{}, asDecodeError(err)
	}
	if !bytes.Equal(canonical, data) {
		return ProfileReview{}, &DecodeError{Detail: "profile review result bytes are not canonical"}
	}

	return review, nil
}

// validateProfileReview requires the frozen schema, well-formed references, a
// described reviewer, candidates in presentation order whose decisions the
// study could have recorded, and the outcome and reason those decisions and
// the clock imply.
func validateProfileReview(fields ProfileReviewFields) error {
	switch {
	case fields.Schema != ProfileReviewSchema:
		return invalid("profile review schema %q", fields.Schema)
	case !isDigest(fields.ReportDigest) || !isObjectID(fields.RepositoryObjectID):
		return invalid("profile review report_digest or repository_object_id is malformed")
	case !boundedText(fields.Reviewer.ID, maxReviewerID) || !oneOf(reviewerKinds, fields.Reviewer.Kind):
		return invalid("profile reviewer id %q kind %q", fields.Reviewer.ID, fields.Reviewer.Kind)
	case fields.ElapsedDurationNS < 0:
		return invalid("profile review elapsed_duration_ns %d", fields.ElapsedDurationNS)
	}

	state, err := reviewProgress(fields)
	if err != nil {
		return err
	}
	outcome, reason := state.verdict(len(fields.Candidates), fields.ElapsedDurationNS)
	switch {
	case fields.Outcome == OutcomeInvalid:
		if fields.Reason == nil || *fields.Reason != ReasonExternalInterruption {
			return invalid("invalid profile review must give the reason %s", ReasonExternalInterruption)
		}
	case outcome == "":
		return invalid("profile review stopped under the limit with undecided candidates and is not %s", OutcomeInvalid)
	case fields.Outcome != outcome || (reason == "") != (fields.Reason == nil) ||
		(fields.Reason != nil && *fields.Reason != reason):
		return invalid("profile review outcome %q is not the %s its decisions and clock imply", fields.Outcome, outcome)
	}

	return nil
}

// reviewState is what a review's decisions amount to.
type reviewState struct {
	decided     int
	acceptances int
	// last is the clock reading of the last decision, zero when none exists.
	last int64
}

// reviewProgress checks the candidates' identities, presentation order, and
// decisions: decided candidates form a prefix with non-decreasing clock
// readings within the elapsed time, and none follows the third acceptance or a
// decision entered after the adoption limit, where the study stops.
func reviewProgress(fields ProfileReviewFields) (reviewState, error) {
	var state reviewState
	stopped := false
	for index, candidate := range fields.Candidates {
		_, _, _, known := catalogRule(candidate.Tier, candidate.RuleID)
		if !known || candidate.Origin != profileOrigin || candidate.ID != ProfileCandidateID(candidate.Tier, candidate.RuleID) {
			return state, invalid("profile review candidate %d is not a frozen profile candidate", index)
		}
		if index > 0 {
			previous := fields.Candidates[index-1]
			if ProfileReviewHash(fields.RepositoryObjectID, previous.Tier, previous.RuleID) >=
				ProfileReviewHash(fields.RepositoryObjectID, candidate.Tier, candidate.RuleID) {
				return state, invalid("profile review candidates not in strict presentation hash order at %d", index)
			}
		}

		if (candidate.Decision == nil) != (candidate.DecidedAtNS == nil) {
			return state, invalid("profile review candidate %d holds a decision without its clock reading or the reverse", index)
		}
		if candidate.Decision == nil {
			stopped = true
			continue
		}
		at := *candidate.DecidedAtNS
		if stopped || !oneOf(reviewDecisions, *candidate.Decision) || at < state.last || at > fields.ElapsedDurationNS {
			return state, invalid("profile review candidate %d decision is out of order, unknown, or off the clock", index)
		}
		state.decided++
		state.last = at
		if *candidate.Decision == DecisionAcceptAtWarn {
			state.acceptances++
		}
		stopped = state.acceptances == RequiredAcceptances || at > int64(AdoptionLimit)
	}
	if state.acceptances == RequiredAcceptances && fields.ElapsedDurationNS != state.last {
		return state, invalid("profile review clock must stop at the third acceptance")
	}

	return state, nil
}

// verdict derives the outcome and reason of an uninterrupted review. It
// returns no outcome when the study stopped under the limit with candidates
// left to decide, which only an interruption explains.
func (s reviewState) verdict(candidates int, elapsed int64) (string, string) {
	switch {
	case candidates < RequiredAcceptances:
		return outcomeFail, ReasonTooFewApplicable
	case s.acceptances == RequiredAcceptances && s.last <= int64(AdoptionLimit):
		return outcomePass, ""
	case elapsed >= int64(AdoptionLimit):
		return outcomeFail, ReasonAdoptionTimeLimit
	case s.decided == candidates:
		return outcomeFail, ReasonTooFewAccepted
	default:
		return "", ""
	}
}
