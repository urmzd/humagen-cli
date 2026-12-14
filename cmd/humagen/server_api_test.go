package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Front doors a versionedServer can stand behind. Each lets a request with
// the context's token through to the server.
const (
	// noDoor sends every request to the server.
	noDoor = iota
	// hideAPI answers 404 to an /api request without the token, and lets
	// readiness through.
	hideAPI
	// signIn redirects every request without the token to sign in.
	signIn
)

// doorToken is the token a front door lets through.
const doorToken = "door-token"

// versionedServer is a ready Humagen server that serves API v1 when v1 is
// set, and otherwise only the legacy /api routes, as servers before v0.293.0
// do. notFound writes its 404 for a path it does not serve; door is the
// front door it stands behind. On a v1 server, /api/v1/me answers with me
// (200 when zero), and with hang it answers nothing until the caller gives
// up. It counts the API v1 probes and the legacy calls that reach it.
type versionedServer struct {
	*httptest.Server
	v1       atomic.Bool
	me       atomic.Int32
	hang     atomic.Bool
	probes   atomic.Int32
	legacy   atomic.Int32
	door     int
	notFound func(http.ResponseWriter, *http.Request)
}

func newVersionedServer(t *testing.T, v1 bool, notFound func(http.ResponseWriter, *http.Request)) *versionedServer {
	t.Helper()
	return newDoorServer(t, v1, noDoor, notFound)
}

func newDoorServer(t *testing.T, v1 bool, door int, notFound func(http.ResponseWriter, *http.Request)) *versionedServer {
	t.Helper()
	apiV1Servers.Clear()
	s := &versionedServer{door: door, notFound: notFound}
	if s.notFound == nil {
		s.notFound = http.NotFound
	}
	s.v1.Store(v1)
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *versionedServer) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if r.Header.Get("Authorization") != "Bearer "+doorToken {
		switch {
		case s.door == signIn:
			http.Redirect(w, r, "https://idp.example/login", http.StatusFound)
			return
		case s.door == hideAPI && strings.HasPrefix(path, "/api/"):
			http.NotFound(w, r)
			return
		}
	}
	if path == "/readyz" {
		w.Header().Set("Humagen-Server", "1")
		_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
		return
	}
	if path == "/api/v1/me" {
		s.probes.Add(1)
	}
	if s.v1.Load() {
		path = strings.Replace(path, "/api/v1/", "/api/", 1)
	} else if strings.HasPrefix(path, "/api/v1/") {
		s.notFound(w, r)
		return
	} else {
		s.legacy.Add(1)
	}
	switch path {
	case "/api/me":
		if s.hang.Load() {
			<-r.Context().Done()
			return
		}
		if code := int(s.me.Load()); code != 0 && code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		_, _ = fmt.Fprint(w, `{}`)
	case "/api/settings":
		_, _ = fmt.Fprint(w, `{"workspace_name":"Example"}`)
	case "/api/evals/smoke/run":
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprint(w, `{"id":"run-1","suite":"smoke","status":"running"}`)
	default:
		s.notFound(w, r)
	}
}

// useContext saves address as the context named team and selects it.
// extra adds flags to context add, such as --token-env.
func useContext(t *testing.T, address string, extra ...string) {
	t.Helper()
	add := append([]string{"context", "add", "team", address}, extra...)
	for _, args := range [][]string{add, {"context", "use", "team"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
}

// hostedRefusal is the message for a hosted server at address that does not
// serve API v1, to a context with a token.
func hostedRefusal(address string) string {
	return "team (" + address + ") does not serve API v1 (Humagen server v0.293.0 or newer), which this humagen needs; ask its admin to upgrade it"
}

// noTokenHint ends the refusal to a context saved without a token variable.
const noTokenHint = " (or save the context with --token-env: the server may need a token)"

func TestAHostedServerBeforeAPIv1IsRefused(t *testing.T) {
	problem := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"type":"about:blank","title":"Not Found","status":404,"code":"no_such_route","detail":"No route serves this path.","error":"No route serves this path."}`)
	}
	for _, tt := range []struct {
		name     string
		notFound func(http.ResponseWriter, *http.Request)
	}{
		{"plain 404", nil},
		{"no_such_route problem", problem},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HUMAGEN_HOME", t.TempDir())
			srv := newVersionedServer(t, false, tt.notFound)
			useContext(t, srv.URL)
			want := hostedRefusal(srv.URL) + noTokenHint
			for _, args := range [][]string{{"server", "status"}, {"configure", "--show"}, {"evals", "run", "smoke"}} {
				if _, err := runRoot(t, args...); err == nil || err.Error() != want {
					t.Fatalf("%v: got %v\nwant %s", args, err, want)
				}
			}
			if n := srv.legacy.Load(); n != 0 {
				t.Fatalf("humagen fell back to the legacy API %d times", n)
			}
		})
	}
}

func TestAServerWithAPIv1PassesOncePerProcess(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	srv := newVersionedServer(t, true, nil)
	useContext(t, srv.URL)
	for range 2 {
		out, err := runRoot(t, "server", "status")
		if err != nil || !strings.Contains(out, "Workspace   Example") {
			t.Fatalf("server status: %v\n%s", err, out)
		}
	}
	if n := srv.probes.Load(); n != 1 {
		t.Fatalf("the server was probed %d times, want once", n)
	}
}

func TestOnlyAnAnswerThatProvesAPIv1IsKept(t *testing.T) {
	for _, tt := range []struct {
		me     int
		probes int32
	}{
		{http.StatusOK, 1},
		{http.StatusForbidden, 1},
		// The client reports 401 and a sign-in redirect as one error.
		{http.StatusUnauthorized, 2},
		{http.StatusServiceUnavailable, 2},
		{http.StatusInternalServerError, 2},
	} {
		t.Run(fmt.Sprint(tt.me), func(t *testing.T) {
			t.Setenv("HUMAGEN_HOME", t.TempDir())
			srv := newVersionedServer(t, true, nil)
			srv.me.Store(int32(tt.me))
			useContext(t, srv.URL)
			for range 2 {
				if out, err := runRoot(t, "server", "status"); err != nil {
					t.Fatalf("server status: %v\n%s", err, out)
				}
			}
			if n := srv.probes.Load(); n != tt.probes {
				t.Fatalf("the server was probed %d times, want %d", n, tt.probes)
			}
		})
	}
}

func TestA404WithAnotherProblemCodePasses(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	apiV1Servers.Clear()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz":
			_, _ = fmt.Fprint(w, `{"status":"ready","checks":[]}`)
		case "/api/v1/settings":
			_, _ = fmt.Fprint(w, `{"workspace_name":"Example"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"status":404,"code":"no_such_person","detail":"No person has this ID."}`)
		}
	}))
	t.Cleanup(srv.Close)
	useContext(t, srv.URL)
	if out, err := runRoot(t, "server", "status"); err != nil {
		t.Fatalf("server status: %v\n%s", err, out)
	}
}

// A front door that hides the API from callers without a token, and lets
// readiness through, does not make a v1 server look old: the check sends
// the context's token, as the calls after it do.
func TestAV1ServerBehindAFrontDoorThatHidesTheAPIPasses(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("TEAM_TOK", doorToken)
	srv := newDoorServer(t, true, hideAPI, nil)
	useContext(t, srv.URL, "--token-env", "TEAM_TOK")
	if out, err := runRoot(t, "server", "status"); err != nil || !strings.Contains(out, "Workspace   Example") {
		t.Fatalf("server status: %v\n%s", err, out)
	}
}

// A sign-in proxy that redirects callers without a token does not let an
// old server pass: with the context's token, the check reaches the server.
func TestAnOldServerBehindASignInProxyIsRefused(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("TEAM_TOK", doorToken)
	srv := newDoorServer(t, false, signIn, nil)
	useContext(t, srv.URL, "--token-env", "TEAM_TOK")
	want := hostedRefusal(srv.URL)
	if _, err := runRoot(t, "server", "status"); err == nil || err.Error() != want {
		t.Fatalf("got %v\nwant %s", err, want)
	}
}

// A context whose token variable is unset sends no token, so a front door
// that hides the API from callers without one looks like an old server. The
// refusal names the unset variable as the other cause.
func TestARefusalToAContextWithoutATokenNamesTheToken(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("TEAM_TOK", "")
	srv := newDoorServer(t, true, hideAPI, nil)
	useContext(t, srv.URL, "--token-env", "TEAM_TOK")
	want := hostedRefusal(srv.URL) + " (or set TEAM_TOK: the server may need a token)"
	if _, err := runRoot(t, "server", "status"); err == nil || err.Error() != want {
		t.Fatalf("got %v\nwant %s", err, want)
	}
	// With the token set, the same server passes.
	t.Setenv("TEAM_TOK", doorToken)
	if out, err := runRoot(t, "server", "status"); err != nil || !strings.Contains(out, "Workspace   Example") {
		t.Fatalf("with the token: %v\n%s", err, out)
	}
}

func TestAServerThatDoesNotAnswerTheCheckIsNotCalledOld(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	timeout := apiProbeTimeout
	apiProbeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { apiProbeTimeout = timeout })
	srv := newVersionedServer(t, true, nil)
	srv.hang.Store(true)
	useContext(t, srv.URL)
	want := "team (" + srv.URL + ") did not answer within 200ms when asked for API v1; check that the server is running, then try again"
	for range 2 {
		start := time.Now()
		_, err := runRoot(t, "server", "status")
		if err == nil || err.Error() != want {
			t.Fatalf("got %v\nwant %s", err, want)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Fatalf("the check took %s", took)
		}
	}
	if n := srv.probes.Load(); n != 2 {
		t.Fatalf("the server was probed %d times, want 2: a timeout is not kept", n)
	}
}

func TestALocalServerBeforeAPIv1AsksForAnUpdate(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srv := newVersionedServer(t, false, nil)
	t.Setenv("HUMAGEN_LOCAL_URL", srv.URL)
	want := "the local server at " + srv.URL + " does not serve API v1 (Humagen server v0.293.0 or newer), which this humagen needs; run humagen update, then humagen server stop, or upgrade and restart the server you run at " + srv.URL
	// server status probes the running server; a suite run starts it first.
	for _, args := range [][]string{{"server", "status"}, {"evals", "run", "smoke"}} {
		if _, err := runRoot(t, args...); err == nil || err.Error() != want {
			t.Fatalf("%v: got %v\nwant %s", args, err, want)
		}
	}
	if n := srv.legacy.Load(); n != 0 {
		t.Fatalf("humagen fell back to the legacy API %d times", n)
	}
	// A refusal is not kept: once the server is upgraded, the next command
	// in the same process reaches it.
	srv.v1.Store(true)
	if out, err := runRoot(t, "server", "status"); err != nil || !strings.Contains(out, "Workspace   Example") {
		t.Fatalf("after the upgrade: %v\n%s", err, out)
	}
}
