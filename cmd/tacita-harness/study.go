package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tuxerrante/tacita/internal/report"
)

// The profile study's answers, artifact name, and report vocabulary.
const (
	answerStart  = "start"
	answerAccept = "accept"
	answerReject = "reject"
	// maxAnswerBytes bounds one answer line; a longer line is not an answer.
	maxAnswerBytes = 256

	// studyName prefixes the study's artifacts, after the corpus identity of
	// the repository it runs on.
	studyName = "proficiency.profile"

	kindProfile    = "profile"
	statusComplete = "complete"
	outcomePass    = "pass"
	outcomeFail    = "fail"
)

// errStudyNotStarted reports a study whose clock never started, so no
// candidate was generated or shown.
var errStudyNotStarted = errors.New(`profile study not started: the input ended or the run was cancelled before "start"`)

// clock is the monotonic clock of one study. After delivers once the duration
// has passed.
type clock interface {
	Now() time.Time
	After(wait time.Duration) <-chan time.Time
}

// systemClock is the process clock; time.Time carries its monotonic reading.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func (systemClock) After(wait time.Duration) <-chan time.Time { return time.After(wait) }

// console is what the study talks through: the reviewer's answers, the
// prompts and candidates the reviewer reads, and the clock.
type console struct {
	in    io.Reader
	out   io.Writer
	clock clock
}

// outputWait bounds one write to the reviewer. It is wall time, not study
// time: the study clock keeps running while a write waits.
const outputWait = 5 * time.Second

// errOutputStalled reports output the reviewer's side stopped reading.
var errOutputStalled = errors.New("profile study output stalled")

// boundedWriter keeps the reviewer's output from holding the study. A write
// that does not finish within wait fails, and so does every write after a
// failure, so a reader that stops reading interrupts the review instead of
// blocking the artifacts that record it. A stalled write is abandoned and ends
// with the process.
type boundedWriter struct {
	out    io.Writer
	wait   time.Duration
	failed error
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	if w.failed != nil {
		return 0, w.failed
	}
	type outcome struct {
		written int
		err     error
	}
	done := make(chan outcome, 1)
	// The caller may reuse data once Write returns, and an abandoned write
	// still holds its argument.
	content := bytes.Clone(data)
	go func() {
		written, err := w.out.Write(content)
		done <- outcome{written, err}
	}()

	timer := time.NewTimer(w.wait)
	defer timer.Stop()
	select {
	case result := <-done:
		w.failed = result.err
		return result.written, result.err
	case <-timer.C:
		w.failed = errOutputStalled
		return 0, w.failed
	}
}

// studyRequest is one timed profile study: the Tacita binary and runner
// description, the output directory and artifact name, the repository and the
// revision whose profile candidates are reviewed, and the reviewer. A non-nil
// accepts holds what the evidence index requires of the report; it is applied
// before any candidate is shown.
type studyRequest struct {
	tacita     string
	runner     string
	out        string
	name       string
	repository string
	revision   string
	reviewer   report.Reviewer
	accepts    func(report.Report) error
}

// validateReviewer applies the review result's own reviewer rule before
// anything runs, by sealing a result that holds only that reviewer: a
// reviewer rejected after the review could not be corrected, because the
// study runs once.
func validateReviewer(reviewer report.Reviewer) error {
	reason := report.ReasonTooFewApplicable
	_, err := report.NewProfileReview(report.ProfileReviewFields{
		Schema:             report.ProfileReviewSchema,
		ReportDigest:       report.Digest(nil),
		RepositoryObjectID: report.Proficiency().Commit,
		Reviewer:           reviewer,
		Outcome:            outcomeFail,
		Reason:             &reason,
	})

	return err
}

// runStudy runs one timed profile study and writes its artifacts under the
// request's name: the profile report, the run's operational sidecar and
// diagnostic output, and the review result. It returns what the evidence
// index records and summary lines.
//
// Nothing is generated until the reviewer answers "start". One clock then
// starts immediately before the profile run and is never paused or restarted:
// generation, rendering, and every decision count. A report that is not
// complete is returned without a review. An error means the study recorded no
// report: it never started, or the profile run wrote no profile report of the
// requested revision.
func runStudy(ctx context.Context, terminal console, request studyRequest) (*report.ProfileStudy, string, error) {
	terminal.out = &boundedWriter{out: terminal.out, wait: outputWait}
	input := newLineInput(terminal.in)
	defer input.close()
	if err := awaitStart(ctx, terminal.out, input); err != nil {
		return nil, "", err
	}

	start := terminal.clock.Now()
	encoded, operation, err := runTacita(ctx, request.tacita, request.runner, request.out, request.name,
		"profile", "--revision", request.revision, "--tier", "go-core", "--tier", "spf13-idiomatic", request.repository)
	if err != nil {
		return nil, "", err
	}
	summary := fmt.Sprintf("%s: exit %d, %s, peak %d bytes, report %t\n", request.name, operation.ProcessExitStatus,
		time.Duration(operation.ElapsedDurationNS), operation.PeakResidentBytes, encoded != nil)
	if encoded == nil {
		return nil, summary, fmt.Errorf("profile study: the profile run wrote no report, exit status %d", operation.ProcessExitStatus)
	}
	decoded, err := report.Decode(encoded)
	if err != nil {
		return nil, summary, fmt.Errorf("profile study: decoding the profile report: %w", err)
	}
	if decoded.Kind != kindProfile || decoded.Repository.ResolvedCommit != request.revision {
		return nil, summary, fmt.Errorf("profile study: the run wrote a %s report of %s, want a %s report of %s",
			decoded.Kind, decoded.Repository.ResolvedCommit, kindProfile, request.revision)
	}
	if request.accepts != nil {
		if err := request.accepts(decoded); err != nil {
			return nil, summary, fmt.Errorf("profile study: %w", err)
		}
	}
	study := &report.ProfileStudy{Report: encoded}
	if decoded.Status != statusComplete {
		summary += "profile study: the profile report is not complete, so nothing was reviewed\n"
		_, _ = io.WriteString(terminal.out, "profile study stopped: the profile report is not complete\n")
		return study, summary, nil
	}

	result := review(ctx, terminal, input, start, decoded)
	sealed, err := report.NewProfileReview(result.fields(report.Digest(encoded), request.revision, request.reviewer))
	if err != nil {
		return nil, summary, fmt.Errorf("profile study: sealing the review result: %w", err)
	}
	study.Review, err = report.EncodeProfileReview(sealed)
	if err != nil {
		return nil, summary, fmt.Errorf("profile study: encoding the review result: %w", err)
	}
	if err := writeFile(request.out, request.name+".review-result.json", study.Review); err != nil {
		return nil, summary, err
	}

	verdict := "profile study " + sealed.Outcome
	if sealed.Reason != nil {
		verdict += " (" + *sealed.Reason + ")"
	}
	verdict += fmt.Sprintf(" after %s\n", time.Duration(sealed.ElapsedDurationNS))
	_, _ = io.WriteString(terminal.out, verdict)

	return study, summary + verdict, nil
}

// awaitStart asks the reviewer to start the clock and waits for "start". Any
// other line asks again. The wait is outside the clock: it is the setup the
// adoption timing excludes.
func awaitStart(ctx context.Context, out io.Writer, input *lineInput) error {
	for {
		if _, err := fmt.Fprintf(out, "profile study ready: enter %q to start the clock and generate the candidates\n", answerStart); err != nil {
			return fmt.Errorf("profile study not started: %w", err)
		}
		text, event := input.next(ctx, nil)
		if event != inputLine {
			return errStudyNotStarted
		}
		if normalize(text) == answerStart {
			return nil
		}
	}
}

// reviewRun is what one review recorded: every applicable candidate in
// presentation order with the decisions entered, the clock reading when the
// review stopped, and whether it was interrupted from outside.
type reviewRun struct {
	candidates  []report.ProfileReviewCandidate
	elapsed     time.Duration
	interrupted bool
}

// review presents the report's applicable profile records one at a time, in
// presentation order, and records one decision for each. It stops at the
// third acceptance, when the adoption limit has elapsed, when every candidate
// is decided, or when the input ends, the run is cancelled, or the output
// fails, which interrupt it. An answer counts only when it is entered no
// later than the limit. With fewer candidates than a pass needs, it presents
// none.
func review(ctx context.Context, terminal console, input *lineInput, start time.Time, decoded report.Report) reviewRun {
	elapsed := func() time.Duration { return terminal.clock.Now().Sub(start) }
	records := report.ApplicableProfiles(decoded)
	run := reviewRun{candidates: report.ProfileReviewCandidates(decoded)}
	if len(records) < report.RequiredAcceptances {
		run.elapsed = elapsed()
		return run
	}

	accepted := 0
	for index, record := range records {
		if run.elapsed = elapsed(); run.elapsed >= report.AdoptionLimit {
			return run
		}
		if !present(terminal.out, index, len(records), record) {
			run.elapsed, run.interrupted = elapsed(), true
			return run
		}

		decision := ""
		for decision == "" {
			text, event := input.next(ctx, terminal.clock.After(report.AdoptionLimit-elapsed()))
			run.elapsed = elapsed()
			switch {
			case event == inputEnded:
				run.interrupted = true
				return run
			case event == inputDeadline:
				// A timer never fires early, but the recorded reading must
				// not contradict the stop it explains.
				run.elapsed = max(run.elapsed, report.AdoptionLimit)
				return run
			case run.elapsed > report.AdoptionLimit:
				return run
			}

			switch normalize(text) {
			case answerAccept:
				decision = report.DecisionAcceptAtWarn
			case answerReject:
				decision = report.DecisionReject
			default:
				if _, err := fmt.Fprintf(terminal.out, "unrecognized answer: enter %q or %q\n", answerAccept, answerReject); err != nil {
					run.interrupted = true
					return run
				}
			}
		}

		at := run.elapsed.Nanoseconds()
		run.candidates[index].Decision, run.candidates[index].DecidedAtNS = &decision, &at
		if decision == report.DecisionAcceptAtWarn {
			accepted++
		}
		if accepted == report.RequiredAcceptances {
			return run
		}
	}

	return run
}

// present writes one candidate and its decision prompt, and reports whether
// the reviewer could have read them. The record is rendered by the report
// package, which escapes every value, so repository text never reaches the
// terminal unescaped.
func present(out io.Writer, index int, total int, record report.Profile) bool {
	if _, err := fmt.Fprintf(out, "\ncandidate %d of %d\n", index+1, total); err != nil {
		return false
	}
	if err := report.RenderProfileText(out, record); err != nil {
		return false
	}
	_, err := fmt.Fprintf(out, "decision: enter %q to ratify at warn, or %q\n", answerAccept, answerReject)

	return err == nil
}

// fields derives the review result from what the review recorded, in the
// order the report contract derives an outcome.
func (r reviewRun) fields(reportDigest string, commit string, reviewer report.Reviewer) report.ProfileReviewFields {
	decided, accepted := 0, 0
	for _, candidate := range r.candidates {
		if candidate.Decision == nil {
			continue
		}
		decided++
		if *candidate.Decision == report.DecisionAcceptAtWarn {
			accepted++
		}
	}

	outcome, reason := outcomeFail, report.ReasonTooFewAccepted
	switch {
	case r.interrupted:
		outcome, reason = report.OutcomeInvalid, report.ReasonExternalInterruption
	case len(r.candidates) < report.RequiredAcceptances:
		reason = report.ReasonTooFewApplicable
	case accepted == report.RequiredAcceptances:
		outcome, reason = outcomePass, ""
	case r.elapsed >= report.AdoptionLimit:
		reason = report.ReasonAdoptionTimeLimit
	}
	fields := report.ProfileReviewFields{
		Schema:             report.ProfileReviewSchema,
		ReportDigest:       reportDigest,
		RepositoryObjectID: commit,
		Reviewer:           reviewer,
		Candidates:         r.candidates,
		ElapsedDurationNS:  r.elapsed.Nanoseconds(),
		Outcome:            outcome,
	}
	if reason != "" {
		fields.Reason = &reason
	}

	return fields
}

// normalize reduces an answer line to the word compared with the protocol's
// answers: surrounding white space and letter case do not matter.
func normalize(text string) string {
	return strings.ToLower(strings.TrimSpace(text))
}

// inputEvent is why a wait for an answer returned.
type inputEvent uint8

const (
	// inputLine is one complete answer line.
	inputLine inputEvent = iota
	// inputEnded is the end of the input, a read error, or cancellation.
	inputEnded
	// inputDeadline is the deadline passing before an answer.
	inputDeadline
)

// lineInput reads answer lines on request. One goroutine reads; it reads a
// line only after one is asked for, so no answer is consumed before its
// prompt is written, and it ends when the input ends or the input is closed.
// A read already in flight when the study stops ends with the process.
type lineInput struct {
	requests chan struct{}
	lines    chan string
	ended    chan struct{}
	done     chan struct{}
	waiting  bool
}

func newLineInput(in io.Reader) *lineInput {
	input := &lineInput{
		requests: make(chan struct{}),
		lines:    make(chan string),
		ended:    make(chan struct{}),
		done:     make(chan struct{}),
	}
	go func() {
		defer close(input.ended)
		reader := bufio.NewReaderSize(in, maxAnswerBytes)
		for {
			select {
			case <-input.requests:
			case <-input.done:
				return
			}
			line, ok := readAnswer(reader)
			if !ok {
				return
			}
			select {
			case input.lines <- line:
			case <-input.done:
				return
			}
		}
	}()

	return input
}

// close releases the reading goroutine once it is not inside a read.
func (l *lineInput) close() { close(l.done) }

// next asks for one answer line and waits for it, for the deadline, or for
// cancellation, which wins over an answer that arrives with it. A nil
// deadline never passes.
func (l *lineInput) next(ctx context.Context, deadline <-chan time.Time) (string, inputEvent) {
	if ctx.Err() != nil {
		return "", inputEnded
	}
	if !l.waiting {
		select {
		case l.requests <- struct{}{}:
			l.waiting = true
		case <-l.ended:
			return "", inputEnded
		case <-ctx.Done():
			return "", inputEnded
		}
	}

	select {
	case line := <-l.lines:
		l.waiting = false
		if ctx.Err() != nil {
			return "", inputEnded
		}
		return line, inputLine
	case <-l.ended:
		return "", inputEnded
	case <-ctx.Done():
		return "", inputEnded
	case <-deadline:
		return "", inputDeadline
	}
}

// readAnswer reads one LF-terminated line without its terminator. It reports
// false when the input ends or fails; an unterminated last line was never
// entered and is dropped. A line over the answer bound is consumed whole and
// returned empty, which no answer matches.
func readAnswer(reader *bufio.Reader) (string, bool) {
	line, err := reader.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		for errors.Is(err, bufio.ErrBufferFull) {
			_, err = reader.ReadSlice('\n')
		}
		return "", err == nil
	}
	if err != nil {
		return "", false
	}

	return string(line[:len(line)-1]), true
}
