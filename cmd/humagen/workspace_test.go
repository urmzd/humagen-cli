package main

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func runRoot(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := newRootCmd(t.Context())
	var output bytes.Buffer
	root.SetArgs(args)
	root.SetOut(&output)
	root.SetErr(&output)
	err := root.ExecuteContext(t.Context())
	return output.String(), err
}

func TestWorkspaceCommandsRefuseWhatTheyDoNotRead(t *testing.T) {
	t.Setenv("HUMAGEN_CLI_HOME", t.TempDir())
	for _, args := range [][]string{{"server", "stopp"}, {"context", "us", "team"}} {
		if out, err := runRoot(t, args...); err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	if _, err := runRoot(t, "--agents-dir", "examples/agents"); err == nil || !strings.Contains(err.Error(), "humagen workbench --agents-dir") {
		t.Errorf("bare humagen with --agents-dir: %v", err)
	}
}

func TestServerStopWithNothingStarted(t *testing.T) {
	t.Setenv("HUMAGEN_CLI_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "http://" + ln.Addr().String()
	_ = ln.Close()
	t.Setenv("HUMAGEN_LOCAL_URL", address)
	out, err := runRoot(t, "server", "stop")
	if err != nil || !strings.Contains(out, "No local server that humagen started is running at "+address) {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestAHostedContextBehindSignInOpensItsWorkspace(t *testing.T) {
	t.Setenv("HUMAGEN_CLI_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz", "/api/settings":
			http.Redirect(w, r, "https://idp.example/login", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, args := range [][]string{{"context", "add", "gated", srv.URL}, {"context", "use", "gated"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
	out, err := runRoot(t, "configure", "--no-browser")
	if err != nil || !strings.Contains(out, srv.URL+"/settings/workspace") || !strings.Contains(out, "sign-in") {
		t.Fatalf("configure: %v\n%s", err, out)
	}
	out, err = runRoot(t, "server", "status")
	if err != nil || !strings.Contains(out, "Status      "+signInStatus) {
		t.Fatalf("status: %v\n%s", err, out)
	}
}

func TestSuiteRunAcceptsGlobalFlags(t *testing.T) {
	t.Setenv("HUMAGEN_CLI_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			fmt.Fprint(w, `{"status":"ready","checks":[]}`)
		case "/api/evals/smoke/run":
			fmt.Fprint(w, `{"id":"run-1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("HUMAGEN_LOCAL_URL", srv.URL)
	if out, err := runRoot(t, "evals", "run", "smoke", "--format", "json"); err != nil || !strings.Contains(out, "run-1") {
		t.Fatalf("%v\n%s", err, out)
	}
}
