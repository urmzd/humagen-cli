package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemoteContextAndOfflineHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HUMAGEN_CLI_HOME", home)
	settingsCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
			return
		}
		if r.URL.Path == "/api/evals/smoke/run" && r.Method == http.MethodPost && r.Header.Get("Authorization") == "Bearer test-token" {
			_, _ = fmt.Fprint(w, `{"id":"run-1"}`)
			return
		}
		if r.URL.Path == "/api/settings" {
			settingsCalls++
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Error("wrong credential")
			}
			_, _ = fmt.Fprint(w, `{"workspace_name":"Example"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	run := func(args ...string) (string, error) {
		root := newRootCmd(t.Context())
		var output bytes.Buffer
		root.SetArgs(args)
		root.SetOut(&output)
		root.SetErr(&output)
		err := root.ExecuteContext(t.Context())
		return output.String(), err
	}
	if _, err := run("--help"); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(home); len(files) != 0 {
		t.Fatalf("help wrote files: %v", files)
	}
	t.Setenv("TEAM_ACCESS", "test-token")
	for _, args := range [][]string{{"context", "add", "team", srv.URL, "--token-env", "TEAM_ACCESS"}, {"context", "use", "team"}, {"server", "status"}, {"configure", "--show"}, {"evals", "run", "smoke"}} {
		if out, err := run(args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
	if settingsCalls != 2 {
		t.Fatal(settingsCalls)
	}
	data, err := os.ReadFile(filepath.Join(home, "contexts.json"))
	if err != nil || strings.Contains(string(data), "test-token") {
		t.Fatal("context file stored credentials or could not be read")
	}
	srv.Close()
	if _, err := run("configure"); err == nil {
		t.Fatal("unreachable remote succeeded")
	}
	if files, _ := filepath.Glob(filepath.Join(home, "server-*.log")); len(files) != 0 {
		t.Fatal("remote started local server")
	}
}

func TestContextUseRepairsAMissingActiveContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HUMAGEN_CLI_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "contexts.json"), []byte(`{"active":"gone","servers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runRoot(t, "context", "list"); err == nil || !strings.Contains(err.Error(), "humagen context use") {
		t.Fatalf("want a hint to run context use, got %v\n%s", err, out)
	}
	if out, err := runRoot(t, "context", "use", "local"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runRoot(t, "context", "list"); err != nil || !strings.Contains(out, "* local") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestContextAddRefusesLocalInAnyCase(t *testing.T) {
	t.Setenv("HUMAGEN_CLI_HOME", t.TempDir())
	if _, err := runRoot(t, "context", "add", "Local", "http://127.0.0.1:9000"); err == nil {
		t.Fatal("Local was accepted")
	}
}
