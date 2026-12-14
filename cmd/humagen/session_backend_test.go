package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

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
			if _, err := backend.Create(t.Context(), "hello", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}
