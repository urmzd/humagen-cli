package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/urmzd/humagen-sdk/orchestration/evaltrace"
	"github.com/urmzd/humagen-sdk/orchestration/event"
)

// All commands write JSON to stdout. A fork never overwrites the source case.
func newTraceCmd() *cobra.Command {
	root := &cobra.Command{Use: "trace", Short: "Import, inspect, fork, and run recorded eval cases"}
	var run, id, input string
	imp := &cobra.Command{Use: "import JOURNAL", Short: "Convert a JSON array of run events into a case", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		var events []event.Envelope
		if err := readTraceJSON(args[0], &events); err != nil {
			return err
		}
		c, err := evaltrace.Capture(run, id, input, nil, nil, events)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(c)
	}}
	imp.Flags().StringVar(&run, "run", "", "Source run ID")
	imp.Flags().StringVar(&id, "case", "", "Case ID")
	imp.Flags().StringVar(&input, "input", "", "Original request")
	for _, name := range []string{"run", "case", "input"} {
		_ = imp.MarkFlagRequired(name)
	}
	history := &cobra.Command{Use: "history CASE [CALL_COUNT]", Short: "Show ordered tool evidence and state after the selected call", Args: cobra.RangeArgs(1, 2), RunE: func(cmd *cobra.Command, args []string) error {
		c, err := readRecordedCase(args[0])
		if err != nil {
			return err
		}
		at := len(c.Trace.Tools)
		if len(args) == 2 {
			at, err = strconv.Atoi(args[1])
			if err != nil {
				return err
			}
		}
		snapshot, err := c.Trace.History(at)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(snapshot)
	}}
	var result, failure string
	fork := &cobra.Command{Use: "fork CASE CALL", Short: "Emit a separate case with an edited tool outcome", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		c, err := readRecordedCase(args[0])
		if err != nil {
			return err
		}
		at, err := strconv.Atoi(args[1])
		if err != nil {
			return err
		}
		branch, err := c.Fork(at, result, failure)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(branch)
	}}
	fork.Flags().StringVar(&result, "result", "", "Replacement tool result")
	_ = fork.MarkFlagRequired("result")
	fork.Flags().StringVar(&failure, "error", "", "Replacement tool error")
	replay := &cobra.Command{Use: "run CASE", Short: "Run a case using the selected model and recorded tools", Args: cobra.ExactArgs(1), RunE: runRecordedCase}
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

func runRecordedCase(cmd *cobra.Command, args []string) error {
	c, err := readRecordedCase(args[0])
	if err != nil {
		return err
	}
	provider, err := resolveProvider(cmd.Context(), persistentFlagVars, false)
	if err != nil {
		return err
	}
	out, err := c.Run(cmd.Context(), provider, *persistentFlagVars.system)
	if err != nil {
		return err
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(out)
}
