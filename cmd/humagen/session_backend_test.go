package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urmzd/humagen-cli/internal/sessionui"
	humagenapi "github.com/urmzd/humagen/pkg/client"
)

func TestCreateSessionSendsWorkdirOnlyToACapableLocalServer(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for _, tc := range []struct {
		name         string
		context      string
		hostWorkdirs bool
		wantWorkdir  string
	}{
		{name: "local with host workdirs", context: "local", hostWorkdirs: true, wantWorkdir: dir},
		{name: "local without host workdirs", context: "local"},
		{name: "remote even with host workdirs", context: "remote", hostWorkdirs: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet && r.URL.Path == "/api/v1/settings" {
					_, _ = io.WriteString(w, `{"workspace_name":"example"}`)
					return
				}
				if r.Method == http.MethodGet && r.URL.Path == "/api/v1/me" {
					_, _ = io.WriteString(w, `{"ready":{"ok":false,"cause":"no_provider"}}`)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/sessions" {
					t.Errorf("request = %s %s, want POST /api/v1/sessions", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				var in struct {
					Workdir json.RawMessage `json:"workdir"`
				}
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Errorf("decode session request: %v", err)
					http.Error(w, "invalid request", http.StatusBadRequest)
					return
				}
				if tc.wantWorkdir == "" {
					if in.Workdir != nil {
						t.Errorf("unexpected workdir field: %s", in.Workdir)
					}
				} else {
					var workdir string
					if err := json.Unmarshal(in.Workdir, &workdir); err != nil || workdir != tc.wantWorkdir {
						t.Errorf("request workdir = %s, want %q", in.Workdir, tc.wantWorkdir)
					}
				}
				_, _ = io.WriteString(w, "{}")
			}))
			t.Cleanup(server.Close)

			client, err := humagenapi.New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			backend, err := newSessionBackend(t.Context(), selection{
				client: client,
				name:   tc.context,
				target: serverTarget{URL: server.URL},
				status: humagenapi.Status{HostWorkdirs: tc.hostWorkdirs},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := backend.Target().Workdir; got != tc.wantWorkdir {
				t.Errorf("displayed workdir = %q, want %q", got, tc.wantWorkdir)
			}
			if got := backend.Target().NotReady; !strings.Contains(got, "no model yet") && !strings.Contains(got, "No model yet") {
				t.Errorf("not ready = %q, want what is missing", got)
			}
			if _, err := backend.Create(t.Context(), sessionui.NewSession{Text: "hello"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAgentsLeaveOutPlatformHelpers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/agents" {
			_, _ = io.WriteString(w, "{}")
			return
		}
		_, _ = io.WriteString(w, `{"agents":[
			{"spec":{"name":"humagen","provider":"anthropic","model":"m1"}},
			{"spec":{"name":"approver"}}, {"spec":{"name":"skill-runner"}}, {"spec":{"name":"scout"}}],
			"builtin":["humagen","approver","skill-runner"],
			"jobs":{"humagen":"coordinator","approver":"specialist","skill-runner":"specialist","scout":"specialist"}}`)
	}))
	t.Cleanup(server.Close)
	client, err := humagenapi.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	backend, err := newSessionBackend(t.Context(), selection{client: client, name: "team", target: serverTarget{URL: server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	agents, err := backend.Agents(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 2 || agents[0].Name != "humagen" || agents[0].Model != "anthropic/m1" || agents[1].Name != "scout" {
		t.Fatalf("agents %+v", agents)
	}
}

func TestOnlyANewLocalWorkspaceGetsTheCoreAgents(t *testing.T) {
	for _, tc := range []struct {
		name, context, agents, sessions string
		want                            bool
	}{
		{"new local", "local", "", "", true},
		{"hosted", "team", "", "", false},
		{"has an agent", "local", `,{"spec":{"name":"scout"}}`, "", false},
		{"has a session", "local", "", `{"id":"s1"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := fakeServerBinary(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/agents":
					_, _ = io.WriteString(w, `{"agents":[{"spec":{"name":"humagen"}}`+tc.agents+`],"builtin":["humagen"],"jobs":{"humagen":"coordinator"}}`)
				case "/api/v1/sessions":
					_, _ = io.WriteString(w, `{"sessions":[`+tc.sessions+`]}`)
				default:
					_, _ = io.WriteString(w, "{}")
				}
			}))
			t.Cleanup(server.Close)
			client, err := humagenapi.New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			backend, err := newSessionBackend(t.Context(), selection{client: client, name: tc.context, target: serverTarget{URL: server.URL}})
			if err != nil {
				t.Fatal(err)
			}
			backend.startAgents(t.Context())
			raw, _ := os.ReadFile(calls)
			if got := strings.Contains(string(raw), "store install core --server "+server.URL); got != tc.want {
				t.Fatalf("installed = %v, want %v; humagenctl calls: %q", got, tc.want, raw)
			}
		})
	}
}

func TestCompactSaysWhenOrWhyNotInTheServersWords(t *testing.T) {
	code, body := http.StatusOK, `{"status":"working"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/sessions/s1/compact" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	client, err := humagenapi.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	b := &sessionBackend{client: client}
	if now, err := b.Compact(t.Context(), "s1"); err != nil || !now {
		t.Fatalf("a working turn: %v, %v", now, err)
	}
	body = `{"status":"next"}`
	if now, err := b.Compact(t.Context(), "s1"); err != nil || now {
		t.Fatalf("no turn at work: %v, %v", now, err)
	}
	code, body = http.StatusConflict, `{"detail":"there is nothing in this session to compact now"}`
	if _, err := b.Compact(t.Context(), "s1"); err == nil || err.Error() != "There is nothing in this session to compact now." {
		t.Fatalf("refused: %v", err)
	}
}
