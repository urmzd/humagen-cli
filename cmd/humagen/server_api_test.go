package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// versionedServer is a ready Humagen server that serves API v1 when v1 is
// set, and otherwise only the legacy /api routes, as servers before v0.293.0
// do. notFound writes its 404 for a path it does not serve. It counts the
// API v1 probes and the legacy calls it is sent.
type versionedServer struct {
	*httptest.Server
	v1       atomic.Bool
	probes   atomic.Int32
	legacy   atomic.Int32
	notFound func(http.ResponseWriter, *http.Request)
}

func newVersionedServer(t *testing.T, v1 bool, notFound func(http.ResponseWriter, *http.Request)) *versionedServer {
	t.Helper()
	apiV1Servers.Clear()
	s := &versionedServer{notFound: notFound}
	if s.notFound == nil {
		s.notFound = http.NotFound
	}
	s.v1.Store(v1)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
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
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/settings":
			_, _ = fmt.Fprint(w, `{"workspace_name":"Example"}`)
		case "/api/evals/smoke/run":
			w.WriteHeader(http.StatusAccepted)
			_, _ = fmt.Fprint(w, `{"id":"run-1","suite":"smoke","status":"running"}`)
		default:
			s.notFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// useContext saves address as the context named team and selects it.
func useContext(t *testing.T, address string) {
	t.Helper()
	for _, args := range [][]string{{"context", "add", "team", address}, {"context", "use", "team"}} {
		if out, err := runRoot(t, args...); err != nil {
			t.Fatal(args, out, err)
		}
	}
}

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
			want := "team (" + srv.URL + ") runs a Humagen server older than v0.293.0, which this humagen needs; ask its admin to upgrade it"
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

func TestALocalServerBeforeAPIv1AsksForAnUpdate(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	srv := newVersionedServer(t, false, nil)
	t.Setenv("HUMAGEN_LOCAL_URL", srv.URL)
	want := "the local server at " + srv.URL + " is older than Humagen server v0.293.0, which this humagen needs; run humagen update, then humagen server stop"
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
