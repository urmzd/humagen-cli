package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	for _, args := range [][]string{{"server", "stopp"}, {"context", "us", "team"}} {
		if out, err := runRoot(t, args...); err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	_, err := runRoot(t, "--agents-dir", "examples/agents")
	if err == nil || !strings.Contains(err.Error(), "--agents-dir") || !strings.Contains(err.Error(), "humagen agent run") {
		t.Errorf("bare humagen with --agents-dir: %v", err)
	}
	var coded interface{ ExitCode() int }
	if !errors.As(err, &coded) || coded.ExitCode() != exitInvalid {
		t.Errorf("bare humagen with --agents-dir: want exit status %d, got %v", exitInvalid, err)
	}
}

func TestServerStopWithNothingStarted(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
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
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz", "/api/v1/settings", "/api/v1/me":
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
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
		case "/api/v1/evals/smoke/run":
			_, _ = fmt.Fprint(w, `{"id":"run-1"}`)
		case "/api/v1/me":
			w.WriteHeader(http.StatusUnauthorized)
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

func TestSuiteRunRefusesLocalFlags(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	var runs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
		case "/api/v1/evals/smoke/run":
			runs.Add(1)
			_, _ = fmt.Fprint(w, `{"id":"run-1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("HUMAGEN_LOCAL_URL", srv.URL)
	out, err := runRoot(t, "evals", "run", "smoke", "--dry-run", "--count", "1")
	var coded interface{ ExitCode() int }
	if err == nil || !errors.As(err, &coded) || coded.ExitCode() != 2 {
		t.Fatalf("want exit status 2, got %v\n%s", err, out)
	}
	if !strings.Contains(err.Error(), "--dry-run") || !strings.Contains(err.Error(), "--count") {
		t.Fatalf("error should name the flags: %v", err)
	}
	if n := runs.Load(); n != 0 {
		t.Fatalf("the suite was started %d times", n)
	}
}

// suiteServer is a Humagen server whose readiness is ready unless readyz is
// set, and that counts the suite runs it is asked for.
func suiteServer(t *testing.T, readyz func(http.ResponseWriter, *http.Request), suiteRun func(http.ResponseWriter, *http.Request)) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var runs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			if readyz != nil {
				readyz(w, r)
				return
			}
			_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
		case "/api/v1/evals/smoke/run":
			runs.Add(1)
			if suiteRun != nil {
				suiteRun(w, r)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprint(w, `{"id":"run-1","suite":"smoke","subject":"assistant","status":"running"}`)
		case "/api/v1/settings", "/api/v1/me":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &runs
}

func wantExit(t *testing.T, err error, code int) {
	t.Helper()
	var coded interface{ ExitCode() int }
	if err == nil || !errors.As(err, &coded) || coded.ExitCode() != code {
		t.Fatalf("want exit status %d, got %v", code, err)
	}
}

func TestSuiteRunRefusesRootFlags(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv, runs := suiteServer(t, nil, nil)
	t.Setenv("HUMAGEN_LOCAL_URL", srv.URL)
	out, err := runRoot(t, "evals", "run", "smoke", "--provider", "openai", "--agents-dir", "agents", "--rag-db", "postgres://db", "--system", "x", "--format", "json")
	wantExit(t, err, exitInvalid)
	for _, name := range []string{"--provider", "--agents-dir", "--rag-db", "--system"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %s: %v\n%s", name, err, out)
		}
	}
	if strings.Contains(err.Error(), "--format,") || strings.HasSuffix(err.Error(), "--format") {
		t.Errorf("error names --format, which a suite run reads: %v", err)
	}
	_, err = runRoot(t, "evals", "run", "smoke", "--format", "markdown")
	wantExit(t, err, exitInvalid)
	if n := runs.Load(); n != 0 {
		t.Fatalf("the suite was started %d times", n)
	}
}

func TestSuiteRunPrintsAHumanSummary(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv, _ := suiteServer(t, nil, nil)
	t.Setenv("HUMAGEN_LOCAL_URL", srv.URL)
	for _, args := range [][]string{{"evals", "run", "smoke"}, {"evals", "run", "smoke", "--format", "human"}} {
		out, err := runRoot(t, args...)
		if err != nil || !strings.Contains(out, "Run         run-1\n") || !strings.Contains(out, "Status      running\n") || strings.Contains(out, "{") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}

func TestSuiteRunChecksTheServerState(t *testing.T) {
	for _, tt := range []struct{ status, want string }{
		{"starting", "server is starting"},
		{"draining", "server is draining"},
	} {
		t.Run(tt.status, func(t *testing.T) {
			t.Setenv("HUMAGEN_HOME", t.TempDir())
			srv, runs := suiteServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = fmt.Fprintf(w, `{"status":%q,"checks":[]}`, tt.status)
			}, nil)
			for _, args := range [][]string{{"context", "add", "team", srv.URL}, {"context", "use", "team"}} {
				if out, err := runRoot(t, args...); err != nil {
					t.Fatal(args, out, err)
				}
			}
			if _, err := runRoot(t, "evals", "run", "smoke"); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want %q, got %v", tt.want, err)
			}
			if n := runs.Load(); n != 0 {
				t.Fatalf("the suite was started %d times", n)
			}
		})
	}
	t.Run("sign-in without a token", func(t *testing.T) {
		t.Setenv("HUMAGEN_HOME", t.TempDir())
		srv, runs := suiteServer(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://idp.example/login", http.StatusFound)
		}, nil)
		for _, args := range [][]string{{"context", "add", "gated", srv.URL}, {"context", "use", "gated"}} {
			if out, err := runRoot(t, args...); err != nil {
				t.Fatal(args, out, err)
			}
		}
		if _, err := runRoot(t, "evals", "run", "smoke"); err == nil || !strings.Contains(err.Error(), "asks for sign-in") || !strings.Contains(err.Error(), "--token-env") {
			t.Fatalf("got %v", err)
		}
		if n := runs.Load(); n != 0 {
			t.Fatalf("the suite was started %d times", n)
		}
	})
}

func TestAnUnsetTokenVariableIsNamed(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv, _ := suiteServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	t.Setenv("TEAM_TOK", "")
	for _, args := range [][]string{{"context", "add", "team", srv.URL, "--token-env", "TEAM_TOK"}, {"context", "use", "team"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
	warning := "TEAM_TOK is not set, so no token is sent to team"
	out, err := runRoot(t, "server", "status")
	if err != nil || strings.Count(out, warning) != 1 {
		t.Fatalf("server status: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"evals", "run", "smoke"}, {"configure", "--show"}} {
		out, err := runRoot(t, args...)
		if err == nil || !strings.Contains(err.Error(), "TEAM_TOK is not set") || strings.Count(out, warning) != 1 {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	// Opening the workspace does not warn: its one API call, the API v1
	// check, goes out without a token and passes.
	if out, err := runRoot(t); err != nil || strings.Contains(out, warning) {
		t.Fatalf("open: %v\n%s", err, out)
	}
}

func TestARefusedTokenNamesItsVariableAndTheProblemDetail(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv, _ := suiteServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"status":403,"code":"permission_denied","detail":"You may not run suites.","error":"forbidden"}`)
	})
	t.Setenv("TEAM_TOK", "token")
	for _, args := range [][]string{{"context", "add", "team", srv.URL, "--token-env", "TEAM_TOK"}, {"context", "use", "team"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
	_, err := runRoot(t, "evals", "run", "smoke")
	if err == nil || !strings.Contains(err.Error(), "refused the token in TEAM_TOK") || !strings.Contains(err.Error(), "403 Forbidden: You may not run suites.") {
		t.Fatalf("got %v", err)
	}
}

func TestServerStatusExplainsAServerThatIsNotRunning(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + ln.Addr().String()
	_ = ln.Close()
	t.Setenv("HUMAGEN_LOCAL_URL", dead)
	_, err = runRoot(t, "server", "status")
	if err == nil || !strings.Contains(err.Error(), "the local server is not running at "+dead+"; start it with humagen") || strings.Contains(err.Error(), "dial tcp") {
		t.Fatalf("local: %v", err)
	}
	for _, args := range [][]string{{"context", "add", "team", dead}, {"context", "use", "team"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
	if _, err = runRoot(t, "server", "status"); err == nil || !strings.Contains(err.Error(), "cannot reach team at "+dead) {
		t.Fatalf("remote: %v", err)
	}
}

func TestALocalPortTakenByAnotherServiceIsNamed(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	t.Setenv("HUMAGEN_LOCAL_URL", other.URL)
	for _, args := range [][]string{{}, {"server", "status"}, {"evals", "run", "smoke"}} {
		_, err := runRoot(t, args...)
		if err == nil || !strings.Contains(err.Error(), strings.TrimPrefix(other.URL, "http://")+" is taken by something that is not a Humagen server") || !strings.Contains(err.Error(), "HUMAGEN_LOCAL_URL") {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

func TestRotateLocalLog(t *testing.T) {
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := "http://" + ln.Addr().String()
	log := filepath.Join(dir, fmt.Sprintf("server-%d.log", ln.Addr().(*net.TCPAddr).Port))
	if err := os.WriteFile(log, make([]byte, maxLocalLog+1), 0600); err != nil {
		t.Fatal(err)
	}
	rotateLocalLog(dir, address)
	if _, err := os.Stat(log); err != nil {
		t.Fatal("rotated the log of a server that is listening")
	}
	_ = ln.Close()
	rotateLocalLog(dir, address)
	if _, err := os.Stat(log); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the log over the limit was kept: %v", err)
	}
	if info, err := os.Stat(log + ".1"); err != nil || info.Size() != maxLocalLog+1 {
		t.Fatalf("the rotated log is missing: %v", err)
	}
}
