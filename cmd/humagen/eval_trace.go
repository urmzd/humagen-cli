package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/eval"
	evaltrace "github.com/urmzd/humagen-sdk/eval/trace"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	orchturn "github.com/urmzd/humagen-sdk/orchestration/turn"
)

// import and fork write the case file, their artifact, as JSON whatever
// --format says, so a pipe or redirect always receives a case. history and
// run write a summary by default and JSON with --format json. Invalid input
// exits 2, a failed check exits 1, and a model that could not be reached
// exits 3. A fork never overwrites the source case.
func newTraceCmd() *cobra.Command {
	root := &cobra.Command{Use: "trace", Short: "Import, inspect, fork, and run recorded eval cases"}
	var run, id, input string
	var importChecks []string
	imp := &cobra.Command{Use: "import JOURNAL", Short: "Convert a JSON array of run events into a case", Long: "Convert a JSON array of run events into a case.\n\nThe case file is written to standard output as JSON whatever --format says.\n" + traceCheckHelp, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		checks, err := parseTraceChecks(importChecks)
		if err != nil {
			return invalidInput(err)
		}
		var events []event.Envelope
		if err := readTraceJSON(args[0], &events); err != nil {
			return invalidInput(err)
		}
		if err := refuseRetrievalJournal(run, events); err != nil {
			return invalidInput(err)
		}
		c, err := evaltrace.Capture(run, id, input, checks, nil, events)
		if err != nil {
			return invalidInput(err)
		}
		if _, err := validateTraceCase(c); err != nil {
			return invalidInput(err)
		}
		return writeTraceCase(cmd, c)
	}}
	imp.Flags().StringVar(&run, "run", "", "Source run ID")
	imp.Flags().StringVar(&id, "case", "", "Case ID")
	imp.Flags().StringVar(&input, "input", "", "Original request")
	imp.Flags().StringArrayVar(&importChecks, "check", nil, "Check on the answer as KIND=VALUE (repeatable)")
	for _, name := range []string{"run", "case", "input"} {
		_ = imp.MarkFlagRequired(name)
	}
	history := &cobra.Command{Use: "history CASE [CALL_COUNT]", Short: "Show ordered tool evidence and state after the selected call", Args: cobra.RangeArgs(1, 2), RunE: func(cmd *cobra.Command, args []string) error {
		c, err := readRecordedCase(args[0])
		if err != nil {
			return invalidInput(err)
		}
		at := len(c.Trace.Tools)
		if len(args) == 2 {
			if at, err = callNumber(args[1]); err != nil {
				return invalidInput(err)
			}
		}
		snapshot, err := c.Trace.History(at)
		if err != nil {
			return invalidInput(err)
		}
		w := cmd.OutOrStdout()
		if persistentFlagVars.isJSON() {
			return json.NewEncoder(w).Encode(snapshot)
		}
		return printTraceHistory(w, at, len(c.Trace.Tools), snapshot)
	}}
	var result, failure string
	var forkChecks []string
	fork := &cobra.Command{Use: "fork CASE CALL", Short: "Emit a separate case with an edited tool outcome", Long: "Emit a separate case with an edited tool outcome. --check adds checks to\nthe ones the case already has.\n\nThe case file is written to standard output as JSON whatever --format says.\n" + traceCheckHelp, Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		checks, err := parseTraceChecks(forkChecks)
		if err != nil {
			return invalidInput(err)
		}
		c, err := readRecordedCase(args[0])
		if err != nil {
			return invalidInput(err)
		}
		at, err := callNumber(args[1])
		if err != nil {
			return invalidInput(err)
		}
		branch, err := c.Fork(at, result, failure)
		if err != nil {
			return invalidInput(err)
		}
		branch.Checks = append(branch.Checks, checks...)
		if _, err := validateTraceCase(branch); err != nil {
			return invalidInput(err)
		}
		return writeTraceCase(cmd, branch)
	}}
	fork.Flags().StringVar(&result, "result", "", "Replacement tool result")
	_ = fork.MarkFlagRequired("result")
	fork.Flags().StringVar(&failure, "error", "", "Replacement tool error")
	fork.Flags().StringArrayVar(&forkChecks, "check", nil, "Check to add, as KIND=VALUE (repeatable)")
	replay := &cobra.Command{Use: "run CASE", Short: "Run a case using the selected model and recorded tools, then apply its checks", Long: "Run a case using the selected model and recorded tools, then apply its checks.\n\nExit status: 0 when every check passes, 1 when a check fails or the run\nfails, 2 when the case is invalid or has no checks, and 3 when the model\ncould not answer because of infrastructure (rerun it).", Args: cobra.ExactArgs(1), RunE: runRecordedCase}
	root.AddCommand(imp, history, fork, replay)
	return root
}

func readTraceJSON(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func readRecordedCase(path string) (evaltrace.Case, error) {
	var c evaltrace.Case
	if err := readTraceJSON(path, &c); err != nil {
		return c, err
	}
	if c.Trace == nil {
		return c, fmt.Errorf("case has no recorded trace")
	}
	return c, c.Trace.Validate()
}

func callNumber(arg string) (int, error) {
	n, err := strconv.Atoi(arg)
	if err != nil {
		return 0, fmt.Errorf("call %q is not a number", arg)
	}
	return n, nil
}

// refuseRetrievalJournal refuses a run that was given retrieved passages or
// loaded context. A journal records that this happened, not the exact context
// the model saw, so a case built from it would replay without that context.
// The hosted platform refuses the same run.
func refuseRetrievalJournal(run string, events []event.Envelope) error {
	for _, e := range events {
		used := e.Type == event.TypeCitation || e.Type == event.TypeContextLoaded
		if d, ok := e.Data.(event.MessageDelta); ok && d.Kind == types.WireCitation {
			used = true
		}
		if used {
			return fmt.Errorf("run %s used retrieval (a %s event): exact recorded retrieval context is unavailable in a journal, so the case would replay without it", run, e.Type)
		}
	}
	return nil
}

// requireRecordedRetrieval refuses a case that needs retrieval context it
// does not carry, and a carried context that does not belong to the case.
func requireRecordedRetrieval(c evaltrace.Case) error {
	if len(c.Expect) > 0 && c.Trace.Retrieval == nil {
		return fmt.Errorf("case %s expects retrieved documents but carries no recorded retrieval context, so it would run without it", c.ID)
	}
	if _, _, err := c.ReplayRetrieval(nil); err != nil {
		return fmt.Errorf("case %s cannot replay its recorded retrieval context: %w", c.ID, err)
	}
	return nil
}

// writeTraceCase writes the case file as JSON. It is the command's
// artifact, so it ignores --format.
func writeTraceCase(cmd *cobra.Command, c evaltrace.Case) error {
	return json.NewEncoder(cmd.OutOrStdout()).Encode(c)
}

func printTraceHistory(w io.Writer, at, total int, s evaltrace.Snapshot) error {
	fmt.Fprintf(w, "after call %d of %d\n", at, total)
	if err := printTraceCalls(w, s.Calls); err != nil {
		return err
	}
	if len(s.State) > 0 {
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "STATE\tVALUE")
		for _, key := range slices.Sorted(maps.Keys(s.State)) {
			fmt.Fprintf(tw, "%s\t%s\n", key, traceJSON(s.State[key]))
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	names := make([]string, len(s.Definitions))
	for i, d := range s.Definitions {
		names[i] = d.Name
	}
	_, err := fmt.Fprintf(w, "tools: %s\n", strings.Join(names, ", "))
	return err
}

func printTraceCalls(w io.Writer, calls []evaltrace.ToolResult) error {
	if len(calls) == 0 {
		_, err := fmt.Fprintln(w, "no calls")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "CALL\tTOOL\tARGUMENTS\tOUTCOME")
	for i, call := range calls {
		outcome := call.Result
		if call.Error != "" {
			outcome = "error: " + call.Error
		}
		outcome = traceLine(outcome)
		if call.Synthetic {
			outcome += " (edited)"
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\n", i+1, call.Name, traceJSON(call.Arguments), outcome)
	}
	return tw.Flush()
}

// traceJSON shows a JSON value compactly in one table cell.
func traceJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) == nil {
		raw = buf.Bytes()
	}
	return traceLine(string(raw))
}

// traceLine shortens s to one line for a table cell.
func traceLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}

// recordedCaseProvider resolves the model a case runs on. Tests replace it.
var recordedCaseProvider = func(ctx context.Context) (types.Provider, error) {
	return resolveProvider(ctx, persistentFlagVars, false)
}

// traceVerdict is one check's result on the answer.
type traceVerdict struct {
	Kind   evaltrace.CheckKind `json:"kind"`
	Value  string              `json:"value"`
	Passed bool                `json:"passed"`
	Reason string              `json:"reason,omitempty"`
}

// traceReport is the answer and how it did against the case's checks.
type traceReport struct {
	Case string `json:"case"`
	orchturn.Result
	DurationMs int64          `json:"duration_ms"`
	Passed     bool           `json:"passed"`
	Checks     []traceVerdict `json:"checks"`
}

func runRecordedCase(cmd *cobra.Command, args []string) error {
	c, err := readRecordedCase(args[0])
	if err != nil {
		return invalidInput(err)
	}
	if err := requireRecordedRetrieval(c); err != nil {
		return invalidInput(err)
	}
	scorers, err := validateTraceCase(c)
	if err != nil {
		return invalidInput(err)
	}
	if len(c.Checks) == 0 {
		return invalidInput(fmt.Errorf("case %s has no checks, so it could never fail: add them with --check KIND=VALUE on trace import or trace fork, or as \"checks\" in the case file (kinds: %s)", c.ID, traceCheckKinds))
	}
	provider, err := recordedCaseProvider(cmd.Context())
	if err != nil {
		return traceRunError(err)
	}
	start := time.Now()
	out, err := c.Run(cmd.Context(), provider, *persistentFlagVars.system)
	took := time.Since(start)
	if err != nil {
		if errors.Is(err, evaltrace.ErrInvalid) {
			return invalidInput(err)
		}
		return traceRunError(err)
	}
	rep := traceReport{Case: c.ID, Result: out, DurationMs: took.Milliseconds(), Checks: scoreTraceAnswer(cmd.Context(), c, scorers, out.Text, took)}
	failed := 0
	for _, v := range rep.Checks {
		if !v.Passed {
			failed++
		}
	}
	rep.Passed = failed == 0
	if err := printTraceReport(cmd.OutOrStdout(), rep); err != nil {
		return err
	}
	if failed > 0 {
		return exitError{code: 1, err: fmt.Errorf("case %s: %d of %d checks failed", c.ID, failed, len(rep.Checks))}
	}
	return nil
}

// traceRunError marks an infrastructure failure, such as an unreachable or
// rate-limited model, as inconclusive (exit 3), as evals run does: the model
// never answered, so the case neither passed nor failed.
func traceRunError(err error) error {
	if eval.IsInfra(err) {
		return exitError{code: exitInconclusive, err: fmt.Errorf("inconclusive: %w", err)}
	}
	return err
}

func printTraceReport(w io.Writer, rep traceReport) error {
	if persistentFlagVars.isJSON() {
		return json.NewEncoder(w).Encode(rep)
	}
	status := "passed"
	if !rep.Passed {
		status = "failed"
	}
	fmt.Fprintf(w, "case %s: %s, %d checks, %dms\n\n%s\n\n", rep.Case, status, len(rep.Checks), rep.DurationMs, strings.TrimSpace(rep.Text))
	if len(rep.Checks) == 0 {
		_, err := fmt.Fprintln(w, "the case has no checks")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "RESULT\tCHECK\tREASON")
	for _, v := range rep.Checks {
		result := "pass"
		if !v.Passed {
			result = "FAIL"
		}
		fmt.Fprintf(tw, "%s\t%s: %s\t%s\n", result, v.Kind, traceLine(v.Value), v.Reason)
	}
	return tw.Flush()
}

// maxTraceChecks is the most checks a case may have, as on the hosted platform.
const maxTraceChecks = 10

// traceCheckKinds lists the check kinds a case may use.
const traceCheckKinds = "contains, not_contains, matches, equals, within_ms"

const traceCheckHelp = `
A check is KIND=VALUE, where KIND is one of ` + traceCheckKinds + `:
contains and not_contains ignore case, matches is a regular expression,
equals ignores surrounding space, and within_ms is a time limit in
milliseconds. For example: --check contains=T-2 --check within_ms=30000`

// parseTraceChecks reads --check KIND=VALUE flags. The value may itself hold
// "=". Kinds and values are checked with the case.
func parseTraceChecks(flags []string) ([]evaltrace.Check, error) {
	var out []evaltrace.Check
	for _, f := range flags {
		kind, value, ok := strings.Cut(f, "=")
		if !ok || kind == "" {
			return nil, fmt.Errorf("--check %q is not KIND=VALUE, such as contains=open (kinds: %s)", f, traceCheckKinds)
		}
		out = append(out, evaltrace.Check{Kind: evaltrace.CheckKind(kind), Value: value})
	}
	return out, nil
}

// validateTraceCase checks a case as the hosted platform does before it
// stores one: an ID, an input, at most maxTraceChecks checks, and checks that
// can be carried out. It returns the checks' scorers. The SDK has no case
// validation to reuse.
func validateTraceCase(c evaltrace.Case) ([]eval.Scorer, error) {
	switch {
	case c.ID == "":
		return nil, errors.New("the case has no id")
	case strings.TrimSpace(c.Input) == "":
		return nil, fmt.Errorf("case %s has no input", c.ID)
	case len(c.Checks) > maxTraceChecks:
		return nil, fmt.Errorf("case %s has %d checks, more than %d", c.ID, len(c.Checks), maxTraceChecks)
	}
	return traceScorers(c.Checks)
}

// traceScorers builds one SDK check scorer per case check, in order. A check
// that cannot be built is invalid input, found before any model call.
func traceScorers(checks []evaltrace.Check) ([]eval.Scorer, error) {
	out := make([]eval.Scorer, len(checks))
	for i, c := range checks {
		s, err := traceScorer(c)
		if err != nil {
			return nil, fmt.Errorf("check %d: %w", i+1, err)
		}
		out[i] = s
	}
	return out, nil
}

// traceScorer carries out one check with the SDK's check scorers, as the
// hosted platform does. Text checks read the answer with eval.OutputText.
func traceScorer(c evaltrace.Check) (eval.Scorer, error) {
	if c.Value == "" {
		return nil, fmt.Errorf("a %q check needs a value", c.Kind)
	}
	name := string(c.Kind) + ": " + c.Value
	text := func(pred func(answer string) (bool, string)) eval.Scorer {
		return eval.NewCheckScorer(name, func(_ context.Context, obs eval.Observation) (bool, string, error) {
			ok, reason := pred(eval.OutputText(obs))
			return ok, reason, nil
		})
	}
	switch c.Kind {
	case evaltrace.Contains:
		want := strings.ToLower(c.Value)
		return text(func(answer string) (bool, string) {
			if strings.Contains(strings.ToLower(answer), want) {
				return true, ""
			}
			return false, "the answer does not contain it"
		}), nil
	case evaltrace.NotContains:
		bad := strings.ToLower(c.Value)
		return text(func(answer string) (bool, string) {
			if strings.Contains(strings.ToLower(answer), bad) {
				return false, "the answer contains it"
			}
			return true, ""
		}), nil
	case evaltrace.Equals:
		return text(func(answer string) (bool, string) {
			if strings.TrimSpace(answer) == strings.TrimSpace(c.Value) {
				return true, ""
			}
			return false, "the answer is different"
		}), nil
	case evaltrace.Matches:
		re, err := regexp.Compile(c.Value)
		if err != nil {
			return nil, fmt.Errorf("%q is not a regular expression: %v", c.Value, err)
		}
		return text(func(answer string) (bool, string) {
			if re.MatchString(answer) {
				return true, ""
			}
			return false, "the answer does not match"
		}), nil
	case evaltrace.Within:
		var ms int64
		if _, err := fmt.Sscan(c.Value, &ms); err != nil || ms <= 0 {
			return nil, fmt.Errorf("a within_ms check needs a number of milliseconds above zero")
		}
		return eval.Named(eval.RespondsWithinScorer(time.Duration(ms)*time.Millisecond), name), nil
	}
	return nil, fmt.Errorf("unknown check %q (kinds: %s)", c.Kind, traceCheckKinds)
}

// scoreTraceAnswer applies every check to the answer. A check that errors or
// declines the answer fails: a check never passes by going missing.
func scoreTraceAnswer(ctx context.Context, c evaltrace.Case, scorers []eval.Scorer, answer string, took time.Duration) []traceVerdict {
	in, _ := json.Marshal(c.Input)
	out, _ := json.Marshal(answer)
	// A run faster than a millisecond is recorded as one, so a time check
	// has a time to judge.
	obs := eval.Observation{ID: c.ID, Input: in, Output: out, Timing: eval.ObservationTiming{TotalMs: max(took.Milliseconds(), 1)}}
	verdicts := make([]traceVerdict, len(scorers))
	for i, s := range scorers {
		v := traceVerdict{Kind: c.Checks[i].Kind, Value: c.Checks[i].Value}
		score, err := s.Score(ctx, obs)
		switch {
		case err != nil:
			v.Reason = err.Error()
		case score.Name == "":
			v.Reason = "the check did not apply to the answer"
		default:
			v.Passed = score.Error == "" && score.Value >= 1
			v.Reason = score.Reason
			if score.Error != "" {
				v.Reason = score.Error
			}
		}
		verdicts[i] = v
	}
	return verdicts
}
