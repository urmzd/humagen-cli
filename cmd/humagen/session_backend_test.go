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
					_, _ = io.WriteString(w, `{"personal_project":"personal-ada","ready":{"ok":false,"cause":"no_provider"}}`)
					return
				}
				if r.Method == http.MethodGet && r.URL.Path == "/api/v1/agents" {
					_, _ = io.WriteString(w, `{"agents":[{"spec":{"name":"humagen"}}]}`)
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
			if got := backend.Target().Project; got != "personal-ada" {
				t.Errorf("a new session's project = %q", got)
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

// A workspace has the agents someone chose: opening it adds none, and asking
// for some in one with none adds the coordinator and those recommended with
// it, whatever the server calls them.
func TestAWorkspaceWithNoAgentGetsItsCoordinatorWhenAsked(t *testing.T) {
	for _, tc := range []struct {
		name, cause, agents, want string
	}{
		{"none yet", "no_agents", "", "builtin install acme-bot approver"},
		{"no model either", "no_provider", "", "builtin install acme-bot approver"},
		{"has its coordinator", "", `{"spec":{"name":"humagen"}}`, "store install core"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := fakeServerCommand(t, `[ "$2" = list ] && echo '{"packages":[{"agents":[{"name":"acme-bot","part":"coordinator"},{"name":"writer","part":"optional"},{"name":"approver","part":"recommended"}]}]}'
exit 0`)
			ready := tc.cause == ""
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/me":
					raw, _ := os.ReadFile(calls)
					if ready || strings.Contains(string(raw), " install ") {
						_, _ = io.WriteString(w, `{"ready":{"ok":true}}`)
						return
					}
					_, _ = io.WriteString(w, `{"ready":{"ok":false,"cause":"`+tc.cause+`"}}`)
				case "/api/v1/agents":
					_, _ = io.WriteString(w, `{"agents":[`+tc.agents+`]}`)
				default:
					_, _ = io.WriteString(w, "{}")
				}
			}))
			t.Cleanup(server.Close)
			client, err := humagenapi.New(server.URL, "")
			if err != nil {
				t.Fatal(err)
			}
			backend, err := newSessionBackend(t.Context(), selection{client: client, name: "local", target: serverTarget{URL: server.URL}})
			if err != nil {
				t.Fatal(err)
			}
			if got := backend.Target(); got.NoAgent == ready || (got.NotReady == "") != ready {
				t.Fatalf("target before = %+v", got)
			}
			if raw, _ := os.ReadFile(calls); len(raw) > 0 {
				t.Fatalf("agents were added before anyone asked: %q", raw)
			}
			if err := backend.InstallAgents(t.Context()); err != nil {
				t.Fatal(err)
			}
			raw, _ := os.ReadFile(calls)
			if !strings.Contains(string(raw), tc.want+" --server "+server.URL) {
				t.Fatalf("humagenctl calls = %q, want %q", raw, tc.want)
			}
			if got := backend.Target(); got.NoAgent || got.NotReady != "" {
				t.Fatalf("target after = %+v", got)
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

func TestSkillsAreReadForAProject(t *testing.T) {
	code, asked := http.StatusOK, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RequestURI()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, `{"skills":[{"name":"draft-plan","description":"Writes a plan.","argument_hint":"[topic]","from":"team"}]}`)
	}))
	t.Cleanup(server.Close)
	client, err := humagenapi.New(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	b := &sessionBackend{client: client}
	want := sessionui.Skill{Name: "draft-plan", Description: "Writes a plan.", Hint: "[topic]"}
	for project, uri := range map[string]string{"": "/api/v1/skills", "team": "/api/v1/skills?project=team"} {
		if got, err := b.Skills(t.Context(), project); err != nil || len(got) != 1 || got[0] != want || asked != uri {
			t.Errorf("Skills(%q) asked %s: %+v, %v", project, asked, got, err)
		}
	}
	// A server from before skills could be listed has none to offer.
	code = http.StatusNotFound
	if got, err := b.Skills(t.Context(), ""); err != nil || len(got) != 0 {
		t.Errorf("an older server: %+v, %v", got, err)
	}
	code = http.StatusForbidden
	if _, err := b.Skills(t.Context(), ""); err == nil {
		t.Error("a refusal was taken for no skills")
	}
}

// The server reads a mistyped /<name> as plain text and refuses a mistyped
// $<name>, so a skill is sent as $<name> and shown as /<name>.
func TestASkillIsSentSoThatATypoIsRefused(t *testing.T) {
	code, body, sent := http.StatusOK, `{"id":"s1","messages":[
		{"id":"m1","author":{"kind":"person","name":"ada"},"parts":[{"type":"text","text":"$review the launch"}]},
		{"id":"m2","author":{"kind":"agent","name":"humagen"},"parts":[{"type":"text","text":"$review is a skill"}]}]}`, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		sent = in.Text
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
	for in, want := range map[string]string{
		"/review the launch":    "$review the launch",
		"/tmp/x is full":        "/tmp/x is full",
		"please /review this":   "please /review this",
		"$review the launch":    "$review the launch",
		"what does /review do?": "what does /review do?",
		"/review\nthe launch":   "$review\nthe launch",
	} {
		s, err := b.Send(t.Context(), "s1", in, "")
		if err != nil || sent != want {
			t.Errorf("Send(%q) sent %q, %v; want %q", in, sent, err, want)
		}
		if s.Messages[0].Text != "/review the launch" || s.Messages[1].Text != "$review is a skill" {
			t.Errorf("shown %q and %q", s.Messages[0].Text, s.Messages[1].Text)
		}
		if _, err := b.Create(t.Context(), sessionui.NewSession{Text: in}); err != nil || sent != want {
			t.Errorf("Create(%q) sent %q, %v; want %q", in, sent, err, want)
		}
	}
	code = http.StatusBadRequest
	for _, detail := range []string{"threads: invalid: No agent or person named @reveiw", "threads: invalid: there is no skill called reveiw"} {
		body = `{"detail":"` + detail + `"}`
		if _, err := b.Send(t.Context(), "s1", "/reveiw the launch", ""); err == nil || err.Error() != "No skill called /reveiw here." {
			t.Errorf("%s: %v", detail, err)
		}
	}
	body = `{"detail":"threads: invalid: No agent or person named @review"}`
	if _, err := b.Send(t.Context(), "s1", "/review with @review", ""); err == nil || !strings.Contains(err.Error(), "No agent or person named @review") {
		t.Errorf("an unknown agent was reported as a skill: %v", err)
	}
}
