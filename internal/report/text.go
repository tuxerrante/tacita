package report

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

// textNone marks a null field. Its parentheses keep it apart from every bare
// word and quoted string, so a value can never render as the marker.
const (
	textNone = "(none)"
	// maxRenderedFacts bounds the evidence facts text renders for one profile
	// record; the canonical JSON holds them all.
	maxRenderedFacts = 20
)

// RenderText writes the text rendering of a decoded tacita.report/v1 model
// and returns the first write error.
//
// The rendering is a pure function of the model: sections follow the
// top-level field order, records keep their canonical array order, and no
// metric, gate, ID, order, or outcome is recomputed. An empty array and a null
// failure render no section. Every line ends with one LF and is never wrapped
// or truncated, and the output is ASCII: each string is rendered through the
// escaping of docs/report-v1.md, so no value can emit a control byte, a
// terminal escape sequence, a bidirectional control, or a line of its own.
//
// Profile records render in full. Sections that grow with the configuration
// grid are bounded: gates decided per configuration render as one line of
// outcomes per configuration, and baseline records of one configuration,
// metric records, and retained candidate evidence events are counted instead
// of rendered. The canonical JSON stays the authority for what text omits.
//
// RenderText does not validate. Pass a model returned by Decode; the escaping
// holds for any model.
func RenderText(w io.Writer, report Report) error {
	printer := &textPrinter{out: bufio.NewWriter(w)}
	printer.line("schema: " + word(report.Schema))
	printer.line("kind: " + word(report.Kind))
	printer.line("status: " + word(report.Status))

	printer.line("")
	printer.line("tool")
	printer.line("  tacita_version: " + quote(report.Tool.TacitaVersion))
	printer.line("  tacita_binary_sha256: " + word(report.Tool.TacitaBinarySHA256))
	printer.line("  git_version: " + quote(report.Tool.GitVersion))
	printer.line("  go_helper_version: " + optional(report.Tool.GoHelperVersion, quote))

	printer.line("")
	printer.line("repository")
	printer.line("  object_format: " + word(report.Repository.ObjectFormat))
	printer.line("  root_commit: " + word(report.Repository.RootCommit))
	printer.line("  resolved_commit: " + word(report.Repository.ResolvedCommit))
	printer.line("  reachable_commits: " + strconv.Itoa(report.Repository.ReachableCommits))
	printer.line("  first_parent_events: " + strconv.Itoa(report.Repository.FirstParentEvents))
	printer.line("  single_parent_events: " + strconv.Itoa(report.Repository.SingleParentEvents))
	printer.line("  merge_result_events: " + strconv.Itoa(report.Repository.MergeResultEvents))

	printer.section("configurations", len(report.Configurations))
	for _, record := range report.Configurations {
		printer.record(
			"configuration_id", word(record.ConfigurationID),
			"development_lock_digest", optional(record.DevelopmentLockDigest, word),
			"size_weight", word(record.SizeWeight),
			"minimum_opportunities", strconv.FormatUint(record.MinimumOpportunities, 10),
			"minimum_confidence", decimalText(record.MinimumConfidence),
			"minimum_lift", decimalText(record.MinimumLift),
		)
	}

	printer.section("budgets", len(report.Budgets))
	for _, record := range report.Budgets {
		printer.record(
			"id", word(record.ID),
			"unit", word(record.Unit),
			"limit", strconv.FormatInt(record.Limit, 10),
			"observed", optional(record.Observed, integerText),
			"outcome", optional(record.Outcome, word),
		)
	}

	printer.section("partitions", len(report.Partitions))
	for _, record := range report.Partitions {
		printer.record(
			"percentile", strconv.Itoa(record.Percentile),
			"cutoff_commit", word(record.CutoffCommit),
			"training_first_event", strconv.Itoa(record.TrainingFirstEvent),
			"training_last_event", strconv.Itoa(record.TrainingLastEvent),
			"evaluation_first_event", strconv.Itoa(record.EvaluationFirstEvent),
			"evaluation_last_event", strconv.Itoa(record.EvaluationLastEvent),
			"eligible_training_transactions", strconv.Itoa(record.EligibleTrainingTransactions),
			"eligible_evaluation_transactions", strconv.Itoa(record.EligibleEvaluationTransactions),
			"displayed_candidates", strconv.Itoa(record.DisplayedCandidates),
		)
	}

	printer.section("exclusions", len(report.Exclusions))
	for _, record := range report.Exclusions {
		printer.record(
			"scope", word(record.Scope),
			"reason", word(record.Reason),
			"count", strconv.FormatUint(record.Count, 10),
		)
	}

	printer.section("candidates", len(report.Candidates))
	for _, record := range report.Candidates {
		printer.record(
			"id", word(record.ID),
			"origin", word(record.Origin),
			"configuration_id", word(record.ConfigurationID),
			"partition", strconv.Itoa(record.Partition),
			"rank", strconv.Itoa(record.Rank),
			"antecedent", quote(string(record.Antecedent)),
			"consequent", quote(string(record.Consequent)),
			"raw_opportunity", strconv.FormatUint(record.RawOpportunity, 10),
			"raw_support", strconv.FormatUint(record.RawSupport, 10),
			"weighted_exposure", decimalText(record.WeightedExposure),
			"weighted_support", decimalText(record.WeightedSupport),
			"weighted_confidence", decimalText(record.WeightedConfidence),
			"weighted_prevalence", decimalText(record.WeightedPrevalence),
			"weighted_lift", decimalText(record.WeightedLift),
			"supporting_evidence.total_events", strconv.FormatUint(record.Supporting.TotalEvents, 10),
			"supporting_evidence.events_not_rendered", strconv.Itoa(len(record.Supporting.Events)),
			"exception_evidence.total_events", strconv.FormatUint(record.Exceptions.TotalEvents, 10),
			"exception_evidence.events_not_rendered", strconv.Itoa(len(record.Exceptions.Events)),
		)
	}

	printer.section("baselines", len(report.Baselines))
	perConfiguration := 0
	for _, record := range report.Baselines {
		if record.ConfigurationID != nil {
			perConfiguration++
			continue
		}
		printer.record(
			"configuration_id", textNone,
			"id", word(record.ID),
			"outcome", optional(record.Outcome, word),
		)
	}
	printer.notRendered(perConfiguration)

	printer.section("controls", len(report.Controls))
	for _, record := range report.Controls {
		printer.record(
			"configuration_id", optional(record.ConfigurationID, word),
			"id", word(record.ID),
			"inferred_candidates", strconv.Itoa(record.InferredCandidates),
			"root_event_excluded", strconv.FormatBool(record.RootEventExcluded),
			"outcome", word(record.Outcome),
		)
	}

	printer.section("profiles", len(report.Profiles))
	for _, record := range report.Profiles {
		printer.line("")
		printer.profile(record)
	}

	printer.section("preregistered_checks", len(report.PreregisteredChecks))
	for _, record := range report.PreregisteredChecks {
		printer.record(
			"id", word(record.ID),
			"antecedent", quote(string(record.Antecedent)),
			"consequent", quote(string(record.Consequent)),
			"raw_opportunity", strconv.FormatUint(record.RawOpportunity, 10),
			"raw_support", strconv.FormatUint(record.RawSupport, 10),
			"weighted_confidence", decimalText(record.WeightedConfidence),
			"weighted_lift", decimalText(record.WeightedLift),
			"eligible", strconv.FormatBool(record.Eligible),
			"excluded_by", wordList(record.ExcludedBy),
		)
	}

	printer.section("metrics", len(report.Metrics))
	printer.notRendered(len(report.Metrics))

	printer.section("gates", len(report.Gates))
	printer.gates(report.Gates)

	printer.section("limitations", len(report.Limitations))
	for _, limitation := range report.Limitations {
		printer.line("  " + word(limitation))
	}

	if failure := report.Failure; failure != nil {
		printer.line("")
		printer.line("failure")
		printer.line("  code: " + word(failure.Code))
		printer.line("  operation: " + quote(failure.Operation))
		printer.line("  observed: " + optional(failure.Observed, integerText))
		printer.line("  limit: " + optional(failure.Limit, integerText))
		printer.line("  diagnostic_digest: " + optional(failure.DiagnosticDigest, word))
	}

	return printer.out.Flush()
}

// RenderProfileText writes the text rendering of one profile record, exactly
// the lines RenderText writes for that record inside a report, and returns the
// first write error. The record renders in full: every field in canonical
// order, then every evidence fact on its own line. The record reads as a
// proposal: complies renders as current_tree, holding complies or exceptions,
// and a fact is labelled exception when it is flagged and fact otherwise.
func RenderProfileText(w io.Writer, record Profile) error {
	printer := &textPrinter{out: bufio.NewWriter(w)}
	printer.profile(record)

	return printer.out.Flush()
}

// textPrinter writes lines through a buffered writer, which keeps the first
// write error and returns it from Flush.
type textPrinter struct {
	out *bufio.Writer
}

// line writes one line. Callers pass only renderer labels and escaped values,
// so text never holds a line break.
func (p *textPrinter) line(text string) {
	_, _ = p.out.WriteString(text)
	_ = p.out.WriteByte('\n')
}

// section starts a non-empty array section with its record count.
func (p *textPrinter) section(name string, count int) {
	if count == 0 {
		return
	}
	p.line("")
	p.line(name + ": " + strconv.Itoa(count))
}

// record writes one record as key=value pairs on one line.
func (p *textPrinter) record(pairs ...string) {
	p.line("  " + fields(pairs...))
}

// notRendered counts the records of the current section that text omits.
func (p *textPrinter) notRendered(count int) {
	if count > 0 {
		p.record("not_rendered", strconv.Itoa(count))
	}
}

// profile writes one profile record.
func (p *textPrinter) profile(record Profile) {
	p.line("profile")
	p.line("  id: " + word(record.ID))
	p.line("  origin: " + word(record.Origin))
	p.line("  tier: " + word(record.Tier))
	p.line("  rule_id: " + word(record.RuleID))
	p.line("  profile_version: " + word(record.ProfileVersion))
	p.line("  source_url: " + quote(record.SourceURL))
	p.line("  source_commit: " + optional(record.SourceCommit, word))
	p.line("  expectation: " + quote(record.Expectation))
	p.line("  applicable: " + strconv.FormatBool(record.Applicable))
	p.line("  not_applicable_reason: " + optional(record.NotApplicableReason, word))
	p.line("  current_tree: " + optional(record.Complies, currentTreeText))
	p.line("  checked: " + checkedText(record))
	exceptions := 0
	for _, fact := range record.Evidence {
		if fact.Violation {
			exceptions++
		}
	}
	p.line("  exceptions: " + strconv.Itoa(exceptions))
	p.line("  evidence: " + strconv.Itoa(len(record.Evidence)))

	if len(record.Evidence) <= maxRenderedFacts {
		for _, fact := range record.Evidence {
			p.fact(fact)
		}
		return
	}
	// A longer list is cut to the bound with its exceptions first, because a
	// reader ratifying the rule needs the exceptions before the facts that
	// already meet it.
	rendered := 0
	for _, violation := range []bool{true, false} {
		for _, fact := range record.Evidence {
			if fact.Violation == violation && rendered < maxRenderedFacts {
				p.fact(fact)
				rendered++
			}
		}
	}
	shown := min(exceptions, maxRenderedFacts)
	p.line("    not_rendered: " + fields(
		"exceptions", strconv.Itoa(exceptions-shown),
		"facts", strconv.Itoa(len(record.Evidence)-exceptions-(rendered-shown)),
	))
}

// fact writes one evidence fact of a profile record.
func (p *textPrinter) fact(fact ProfileEvidence) {
	label := "    fact: "
	if fact.Violation {
		label = "    exception: "
	}
	p.line(label + factText(fact))
}

// checkedText renders the number of inputs a record's rule examined with the
// kind of input, which the rule's frozen applicability basis decides.
func checkedText(record Profile) string {
	if record.Checked == nil {
		return textNone
	}
	count := strconv.Itoa(*record.Checked)
	// The renderer also prints records no decoder has validated, whose rule
	// may be outside the catalog and so has no unit.
	if _, rule, _, ok := catalogRule(record.Tier, record.RuleID); ok {
		return count + " " + checkedUnits[rule.basis]
	}

	return count
}

// currentTreeText renders the complies field. A profile record proposes an
// expectation for a maintainer to ratify, so a tree that does not meet it holds
// exceptions to the proposal, not failures.
func currentTreeText(complies bool) string {
	if complies {
		return "complies"
	}

	return "exceptions"
}

// gates writes every repository-wide gate in full, then one line per
// configuration holding that configuration's gate outcomes. Both keep
// canonical order: configurations appear in the order the gate array first
// names them, and each line lists its gates in array order.
func (p *textPrinter) gates(gates []Gate) {
	var configurations []string
	outcomes := make(map[string][]string)
	for _, gate := range gates {
		if gate.ConfigurationID == nil {
			p.record(
				"configuration_id", textNone,
				"id", word(gate.ID),
				"outcome", word(gate.Outcome),
				"metric", metricText(gate.Metric),
				"operator", word(gate.Operator),
				"threshold", decimalText(gate.Threshold),
				"reason", optional(gate.Reason, word),
			)
			continue
		}
		id := *gate.ConfigurationID
		if _, seen := outcomes[id]; !seen {
			configurations = append(configurations, id)
		}
		outcomes[id] = append(outcomes[id], word(gate.ID), word(gate.Outcome))
	}
	for _, id := range configurations {
		p.record(append([]string{"configuration_id", word(id)}, outcomes[id]...)...)
	}
}

// factText renders the fields an evidence fact carries, in record order.
func factText(fact ProfileEvidence) string {
	var pairs []string
	identity := func(key string, value *Bytes) {
		if value != nil {
			pairs = append(pairs, key, quote(string(*value)))
		}
	}
	identity("module_root", fact.ModuleRoot)
	identity("module_path", fact.ModulePath)
	identity("go_directive", fact.GoDirective)
	identity("directory", fact.Directory)
	if fact.Depth != nil {
		pairs = append(pairs, "depth", strconv.Itoa(*fact.Depth))
	}
	if replacement := fact.Replacement; replacement != nil {
		identity("replacement.old_path", &replacement.OldPath)
		identity("replacement.old_version", &replacement.OldVersion)
		identity("replacement.new_path", &replacement.NewPath)
		identity("replacement.new_version", &replacement.NewVersion)
	}
	if requirement := fact.Requirement; requirement != nil {
		identity("requirement.path", &requirement.Path)
		identity("requirement.version", &requirement.Version)
	}
	if len(pairs) == 0 {
		return textNone
	}

	return fields(pairs...)
}

// fields joins key and value pairs as key=value separated by single spaces.
func fields(pairs ...string) string {
	var text strings.Builder
	for index := 0; index+1 < len(pairs); index += 2 {
		if index > 0 {
			text.WriteByte(' ')
		}
		text.WriteString(pairs[index])
		text.WriteByte('=')
		text.WriteString(pairs[index+1])
	}

	return text.String()
}

// optional renders a nullable field: the null marker, or the value's text.
func optional[T any](value *T, render func(T) string) string {
	if value == nil {
		return textNone
	}

	return render(*value)
}

func integerText(value int64) string {
	return strconv.FormatInt(value, 10)
}

// decimalText renders the canonical decimal string. A non-finite value, which
// no decoded report holds, renders as a marker instead of a number.
func decimalText(value Decimal) string {
	text, err := formatDecimal(float64(value))
	if err != nil {
		return "(non-finite)"
	}

	return text
}

// metricText renders a metric's value, or its reason when it is undefined.
func metricText(metric Metric) string {
	switch {
	case metric.Value != nil:
		return decimalText(*metric.Value)
	case metric.Reason != nil:
		return "undefined:" + word(*metric.Reason)
	default:
		return textNone
	}
}

// wordList renders vocabulary values separated by commas.
func wordList(values []string) string {
	if len(values) == 0 {
		return textNone
	}
	words := make([]string, len(values))
	for index, value := range values {
		words[index] = word(value)
	}

	return strings.Join(words, ",")
}

// word renders a vocabulary value, identifier, or digest. A non-empty value
// made only of ASCII letters, digits, and the bytes . _ - / renders bare;
// any other value renders quoted, so a bare word never holds a space, an
// equals sign, a comma, a colon, a quote, or a parenthesis.
func word(value string) string {
	if value == "" {
		return quote(value)
	}
	for index := range len(value) {
		if !isWordByte(value[index]) {
			return quote(value)
		}
	}

	return value
}

func isWordByte(character byte) bool {
	switch {
	case character >= 'a' && character <= 'z', character >= 'A' && character <= 'Z', character >= '0' && character <= '9':
		return true
	default:
		return character == '.' || character == '_' || character == '-' || character == '/'
	}
}

// quote renders a byte string between double quotes. A backslash renders as
// two backslashes, a double quote as a backslash and a double quote, every
// other byte from 0x20 through 0x7e as itself, and every remaining byte as
// \x and its two lowercase hexadecimal digits. The result is ASCII without
// control bytes and decodes to exactly the input bytes.
func quote(value string) string {
	const digits = "0123456789abcdef"
	var text strings.Builder
	text.Grow(len(value) + 2)
	text.WriteByte('"')
	for index := range len(value) {
		character := value[index]
		switch {
		case character == '\\' || character == '"':
			text.WriteByte('\\')
			text.WriteByte(character)
		case character >= 0x20 && character <= 0x7e:
			text.WriteByte(character)
		default:
			text.WriteString(`\x`)
			text.WriteByte(digits[character>>4])
			text.WriteByte(digits[character&0x0f])
		}
	}
	text.WriteByte('"')

	return text.String()
}
