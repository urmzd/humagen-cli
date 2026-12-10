package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/evaltrace"
)

func TestTraceCommandsImportInspectAndFork(t *testing.T) {
	dir := t.TempDir()
	file := func(name string, data []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(args ...string) []byte {
		t.Helper()
		cmd := newTraceCmd()
		var buf bytes.Buffer
		cmd.SetOut(&buf)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	events := file("journal.json", []byte(`[{"type":"run.delta.tool.done.v1","run":"r","data":{"id":"c","name":"lookup","arguments":{"query":"x"},"result":"old"}}]`))
	original := run("import", events, "--run", "r", "--case", "q", "--input", "question")
	path := file("case.json", original)
	branch := file("branch.json", run("fork", path, "1", "--result", "new"))
	for _, test := range []struct {
		path, result string
		synthetic    bool
	}{{path, "old", false}, {branch, "new", true}} {
		var snapshot evaltrace.Snapshot
		if err := json.Unmarshal(run("history", test.path, "1"), &snapshot); err != nil {
			t.Fatal(err)
		}
		if len(snapshot.Calls) != 1 || snapshot.Calls[0].Result != test.result || snapshot.Calls[0].Synthetic != test.synthetic || len(snapshot.Definitions) != 1 || snapshot.Definitions[0].Name != "lookup" {
			t.Fatal(snapshot)
		}
	}
}
