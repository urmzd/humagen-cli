package main

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRemoteContextAndOfflineHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HUMAGEN_HOME", home)
	settingsCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" {
			_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
			return
		}
		if r.URL.Path == "/api/v1/me" {
			if r.Header.Get("Authorization") != "Bearer test-token" {
				t.Error("the API v1 check did not send the context's token")
			}
			_, _ = fmt.Fprint(w, `{}`)
			return
		}
		if r.URL.Path == "/api/v1/evals/smoke/run" && r.Method == http.MethodPost && r.Header.Get("Authorization") == "Bearer test-token" {
			_, _ = fmt.Fprint(w, `{"id":"run-1"}`)
			return
		}
		if r.URL.Path == "/api/v1/settings" {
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
}

// fakeServerBinary puts a humagenctl on PATH that records each call in the
// returned file and exits without serving.
func fakeServerBinary(t *testing.T) string {
	t.Helper()
	return fakeServerCommand(t, "exit 1")
}

// fakeServerCommand puts a humagenctl on PATH that notes its arguments in the
// file it returns, then does what body says.
func fakeServerCommand(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake humagenctl is a shell script")
	}
	bin := t.TempDir()
	calls := filepath.Join(t.TempDir(), "calls")
	script := "#!/bin/sh\necho \"$*\" >> '" + calls + "'\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(bin, "humagenctl"), []byte(script), 0700); err != nil { //nolint:gosec // test script in a private temp directory
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

func TestOnlyTheLocalContextStartsALocalServer(t *testing.T) {
	calls := fakeServerBinary(t)
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + ln.Addr().String()
	_ = ln.Close()
	t.Setenv("HUMAGEN_LOCAL_URL", dead)

	for _, args := range [][]string{{"context", "add", "team", dead}, {"context", "use", "team"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
	for _, args := range [][]string{{}, {"configure", "--no-browser"}, {"evals", "run", "smoke"}, {"server", "status"}} {
		if _, err := runRoot(t, args...); err == nil {
			t.Fatalf("%v: a dead remote succeeded", args)
		}
	}
	if data, err := os.ReadFile(calls); err == nil {
		t.Fatalf("a remote context ran humagenctl: %s", data)
	}

	if out, err := runRoot(t, "context", "use", "local"); err != nil {
		t.Fatal(out, err)
	}
	if _, err := runRoot(t); err == nil {
		t.Fatal("the fake server became ready")
	}
	data, err := os.ReadFile(calls)
	if err != nil || !strings.Contains(string(data), "start -yes -addr "+strings.TrimPrefix(dead, "http://")) {
		t.Fatalf("the local context did not start humagenctl: %q, %v", data, err)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cache, "humagen-cli", fmt.Sprintf("server-%d.log", ln.Addr().(*net.TCPAddr).Port))); err != nil {
		t.Fatalf("the local server log is not in the user cache directory: %v", err)
	}
}

func TestContextUseRepairsAMissingActiveContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HUMAGEN_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "contexts.json"), []byte(`{"active":"gone","servers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := runRoot(t, "context", "list"); err == nil || !strings.Contains(err.Error(), "humagen context use") {
		t.Fatalf("want a hint to run context use, got %v\n%s", err, out)
	}
	if out, err := runRoot(t, "context", "use", "local"); err != nil || strings.Contains(out, "note:") {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runRoot(t, "context", "list"); err != nil || !strings.Contains(out, "* local") {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestContextAddRefusesLocalInAnyCase(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	if _, err := runRoot(t, "context", "add", "Local", "http://127.0.0.1:9000"); err == nil {
		t.Fatal("Local was accepted")
	}
}

func TestContextAddNotesTheRepairOfAMissingActiveContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HUMAGEN_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "contexts.json"), []byte(`{"active":"gone","servers":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runRoot(t, "context", "add", "team", "https://humagen.example")
	if err != nil || !strings.Contains(out, `the active context "gone" is not saved, so the active context is now local`) {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runRoot(t, "context", "list"); err != nil || !strings.Contains(out, "* local") {
		t.Fatalf("%v\n%s", err, out)
	}
}
