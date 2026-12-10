package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	"github.com/urmzd/humagen-sdk/agent/types"
	evaltrace "github.com/urmzd/humagen-sdk/eval/trace"
	"github.com/urmzd/humagen-sdk/orchestration/event"
)

const traceToolDone = `{"type":"run.delta.tool.done.v1","run":"r","seq":1,"data":{"id":"c","name":"lookup","arguments":{"query":"x"},"result":"old"}}`

// traceCLI runs the humagen CLI and returns its stdout, stderr and exit code.
func traceCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var errBuf bytes.Buffer
	var code int
	out := captureStdout(t, func() { code = run(context.Background(), args, &errBuf) })
	return out, errBuf.String(), code
}

func traceFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// traceCase writes a recorded case with one lookup call and the given checks.
func traceCase(t *testing.T, edit func(*evaltrace.Case)) string {
	t.Helper()
	c := evaltrace.Case{ID: "q", Input: "question", Trace: &evaltrace.Trace{Run: "r", Tools: []evaltrace.ToolResult{{Name: "lookup", Arguments: json.RawMessage(`{"query":"x"}`), Result: "old"}}}}
	if edit != nil {
		edit(&c)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return traceFile(t, "case.json", raw)
}

// scriptModel makes trace run answer with text after one recorded call. It
// returns a flag that reports whether a model was asked for.
func scriptModel(t *testing.T, answer string) *bool {
	t.Helper()
	called := new(bool)
	orig := recordedCaseProvider
	recordedCaseProvider = func(context.Context) (types.Provider, error) {
		*called = true
		return &agenttest.ScriptedProvider{Responses: [][]types.Delta{
			agenttest.ToolCallResponse("c1", "lookup", map[string]any{"query": "x"}),
			agenttest.TextResponse(answer),
		}}, nil
	}
	t.Cleanup(func() { recordedCaseProvider = orig })
	return called
}

func TestTraceCommandsImportInspectAndFork(t *testing.T) {
	events := traceFile(t, "journal.json", []byte("["+traceToolDone+"]"))
	cli := func(args ...string) string {
		t.Helper()
		out, errOut, code := traceCLI(t, append([]string{"--format", "json", "evals", "trace"}, args...)...)
		if code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errOut)
		}
		return out
	}
	path := traceFile(t, "case.json", []byte(cli("import", events, "--run", "r", "--case", "q", "--input", "question")))
	branch := traceFile(t, "branch.json", []byte(cli("fork", path, "1", "--result", "new")))
	for _, test := range []struct {
		path, result string
		synthetic    bool
	}{{path, "old", false}, {branch, "new", true}} {
		var snapshot evaltrace.Snapshot
		if err := json.Unmarshal([]byte(cli("history", test.path, "1")), &snapshot); err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Calls) != 1 || snapshot.Calls[0].Result != test.result || snapshot.Calls[0].Synthetic != test.synthetic || len(snapshot.Definitions) != 1 || snapshot.Definitions[0].Name != "lookup" {
			t.Fatal(snapshot)
		}
	}
}

// import and fork write the case file as JSON whatever --format says, so a
// redirect always receives a case. history and run write a summary by
// default and JSON with --format json.
func TestTraceCommandsHonorFormat(t *testing.T) {
	events := traceFile(t, "journal.json", []byte("["+traceToolDone+"]"))
	path := traceCase(t, func(c *evaltrace.Case) { c.Checks = []evaltrace.Check{{Kind: evaltrace.Contains, Value: "open"}} })
	scriptModel(t, "It is open.")
	for _, test := range []struct {
		args     []string
		artifact bool
	}{
		{[]string{"import", events, "--run", "r", "--case", "q", "--input", "question"}, true},
		{[]string{"fork", path, "1", "--result", "new"}, true},
		{[]string{"history", path, "1"}, false},
		{[]string{"run", path}, false},
	} {
		for _, format := range []string{formatHuman, formatJSON} {
			out, errOut, code := traceCLI(t, append([]string{"--format", format, "evals", "trace"}, test.args...)...)
			wantJSON := test.artifact || format == formatJSON
			if code != 0 || errOut != "" || json.Valid([]byte(out)) != wantJSON {
				t.Fatalf("%s --format %s: exit %d, stdout %q, stderr %q", test.args[0], format, code, out, errOut)
			}
			if test.artifact {
				var c evaltrace.Case
				if err := json.Unmarshal([]byte(out), &c); err != nil || c.ID != "q" || c.Trace == nil || len(c.Trace.Tools) != 1 {
					t.Fatalf("%s --format %s: not a case file: %v\n%s", test.args[0], format, err, out)
				}
			}
		}
	}
}

// Invalid input exits 2, before any model is asked.
func TestTraceInvalidInputExitsInvalid(t *testing.T) {
	called := scriptModel(t, "unused")
	good := traceCase(t, nil)
	missing := filepath.Join(t.TempDir(), "missing.json")
	notJSON := traceFile(t, "bad.json", []byte("not json"))
	noTrace := traceFile(t, "notrace.json", []byte(`{"id":"q","input":"question"}`))
	for _, args := range [][]string{
		{"import", missing, "--run", "r", "--case", "q", "--input", "question"},
		{"import", notJSON, "--run", "r", "--case", "q", "--input", "question"},
		{"history", missing},
		{"history", notJSON},
		{"history", noTrace},
		{"history", good, "x"},
		{"history", good, "9"},
		{"fork", good, "two", "--result", "new"},
		{"fork", good, "0", "--result", "new"},
		{"fork", noTrace, "1", "--result", "new"},
		{"run", missing},
		{"run", notJSON},
		{"run", noTrace},
	} {
		out, errOut, code := traceCLI(t, append([]string{"evals", "trace"}, args...)...)
		if code != exitInvalid || out != "" || !strings.HasPrefix(errOut, "error: ") {
			t.Fatalf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	if *called {
		t.Fatal("a model was asked for on invalid input")
	}
}

// A journal that shows retrieval cannot become a case: it lacks the context.
func TestTraceImportRefusesRetrievalJournal(t *testing.T) {
	for _, body := range []event.Body{
		event.Citation{Label: "[1]", Text: "T-1 is open", Source: event.Provenance{DocumentTitle: "Runbook"}},
		event.ContextLoaded{Repository: "o/r", Ref: "main", Digest: "d"},
		event.MessageDelta{V: 1, Kind: types.WireCitation, Data: json.RawMessage(`{}`)},
	} {
		raw, err := json.Marshal(event.Envelope{ID: "r:2", Run: "r", Seq: 2, Type: body.Type(), Data: body})
		if err != nil {
			t.Fatal(err)
		}
		journal := traceFile(t, "journal.json", []byte("["+traceToolDone+","+string(raw)+"]"))
		out, errOut, code := traceCLI(t, "--format", "json", "evals", "trace", "import", journal, "--run", "r", "--case", "q", "--input", "question")
		if code != exitInvalid || out != "" || !strings.Contains(errOut, "used retrieval") || !strings.Contains(errOut, body.Type()) {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", body.Type(), code, out, errOut)
		}
	}
}

// A case that needs retrieval context it does not carry is refused before a
// model is asked; one that carries its own context is not.
func TestTraceRunRefusesMissingRetrieval(t *testing.T) {
	called := scriptModel(t, "unused")
	sealed := evaltrace.Retrieval{Input: "question", Query: "question", Sources: []string{"runbook"}, Prompt: "context", Blocks: []evaltrace.ContextBlock{{Text: "T-1 is open", Citation: "[1]"}}}.Seal()
	for _, test := range []struct {
		name string
		edit func(*evaltrace.Case)
		want string
	}{
		{"expects documents", func(c *evaltrace.Case) { c.Expect = []string{"Runbook"} }, "carries no recorded retrieval context"},
		{"context of another input", func(c *evaltrace.Case) {
			r := sealed
			r.Input = "other"
			r = r.Seal()
			c.Trace.Retrieval = &r
		}, "cannot replay its recorded retrieval context"},
	} {
		out, errOut, code := traceCLI(t, "evals", "trace", "run", traceCase(t, test.edit))
		if code != exitInvalid || out != "" || !strings.Contains(errOut, test.want) {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", test.name, code, out, errOut)
		}
	}
	if *called {
		t.Fatal("a model was asked for a case it cannot replay")
	}
	carried := evaltrace.Case{ID: "q", Input: "question", Expect: []string{"Runbook"}, Trace: &evaltrace.Trace{Run: "r", Retrieval: &sealed}}
	if err := requireRecordedRetrieval(carried); err != nil {
		t.Fatalf("a case with its own retrieval context was refused: %v", err)
	}
}

// trace run applies every check, reports each one, and exits 1 on a failure.
func TestTraceRunAppliesChecks(t *testing.T) {
	scriptModel(t, "T-1, T-2 and T-3 are open.")
	checks := []evaltrace.Check{
		{Kind: evaltrace.Contains, Value: "t-2"},
		{Kind: evaltrace.NotContains, Value: "closed"},
		{Kind: evaltrace.Matches, Value: `T-\d`},
		{Kind: evaltrace.Within, Value: "600000"},
		{Kind: evaltrace.Equals, Value: "T-1 is open."},
	}
	var rep traceReport
	decode := func(out string) {
		t.Helper()
		rep = traceReport{}
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	out, errOut, code := traceCLI(t, "--format", "json", "evals", "trace", "run", traceCase(t, func(c *evaltrace.Case) { c.Checks = checks }))
	decode(out)
	if code != 1 || rep.Passed || rep.Case != "q" || rep.Text != "T-1, T-2 and T-3 are open." || len(rep.Checks) != len(checks) || !strings.Contains(errOut, "1 of 5 checks failed") {
		t.Fatalf("exit %d, report %+v, stderr %q", code, rep, errOut)
	}
	for i, v := range rep.Checks {
		if v.Kind != checks[i].Kind || v.Value != checks[i].Value || v.Passed != (i < 4) {
			t.Fatalf("check %d: %+v", i+1, v)
		}
	}
	if rep.Checks[4].Reason != "the answer is different" {
		t.Fatalf("failed check reason: %q", rep.Checks[4].Reason)
	}
	human, _, code := traceCLI(t, "evals", "trace", "run", traceCase(t, func(c *evaltrace.Case) { c.Checks = checks }))
	if code != 1 || !strings.Contains(human, "case q: failed") || !strings.Contains(human, "FAIL    equals: T-1 is open.") {
		t.Fatalf("human: exit %d\n%s", code, human)
	}

	out, errOut, code = traceCLI(t, "--format", "json", "evals", "trace", "run", traceCase(t, func(c *evaltrace.Case) { c.Checks = checks[:4] }))
	decode(out)
	if code != 0 || !rep.Passed || len(rep.Checks) != 4 || errOut != "" {
		t.Fatalf("passing case: exit %d, report %+v, stderr %q", code, rep, errOut)
	}
}

// A check that cannot be carried out is invalid input, found before a model call.
func TestTraceRunRejectsInvalidChecks(t *testing.T) {
	called := scriptModel(t, "unused")
	for _, check := range []evaltrace.Check{
		{Kind: "sounds_right", Value: "x"},
		{Kind: evaltrace.Contains},
		{Kind: evaltrace.Matches, Value: "("},
		{Kind: evaltrace.Within, Value: "soon"},
	} {
		out, errOut, code := traceCLI(t, "evals", "trace", "run", traceCase(t, func(c *evaltrace.Case) { c.Checks = []evaltrace.Check{check} }))
		if code != exitInvalid || out != "" || !strings.Contains(errOut, "check 1:") {
			t.Fatalf("%+v: exit %d, stdout %q, stderr %q", check, code, out, errOut)
		}
	}
	if *called {
		t.Fatal("a model was asked for with an invalid check")
	}
}
