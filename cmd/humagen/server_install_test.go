package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// serverRelease serves a server release whose archive holds humagenctl with
// body, and a SHA256SUMS listing sum for it ("" lists the real digest).
func serverRelease(t *testing.T, body, sum string) *httptest.Server {
	t.Helper()
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for name, content := range map[string]string{"./README.md": "readme", "./humagenctl": body} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if sum == "" {
		d := sha256.Sum256(archive.Bytes())
		sum = hex.EncodeToString(d[:])
	}
	name := serverArchive("linux", "arm64")
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/release", func(w http.ResponseWriter, _ *http.Request) {
		// The newest release is still uploading its files, and a draft is
		// newer still: both are passed over for v9.9.9.
		fmt.Fprintf(w, `[{"tag_name":"v10.0.1","draft":true,"assets":[{"name":%q,"browser_download_url":"x"},{"name":"SHA256SUMS","browser_download_url":"x"}]},`+
			`{"tag_name":"v10.0.0","assets":[]},`+
			`{"tag_name":"v9.9.9","assets":[{"name":%q,"browser_download_url":%q},{"name":"SHA256SUMS","browser_download_url":%q}]}]`,
			name, name, srv.URL+"/archive", srv.URL+"/sums")
	})
	mux.HandleFunc("/archive", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(archive.Bytes()) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprintf(w, "%s  %s\n", sum, name) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallServerWritesAVerifiedHumagenctl(t *testing.T) {
	srv := serverRelease(t, "#!/bin/sh\necho server\n", "")
	dir := t.TempDir()
	var out bytes.Buffer
	u := &updater{client: srv.Client(), goos: "linux", goarch: "arm64", out: &out}
	tag, err := u.installServer(context.Background(), srv.URL+"/release", dir)
	if err != nil {
		t.Fatal(err)
	}
	if tag != "v9.9.9" {
		t.Fatalf("tag %q", tag)
	}
	if want := "note: release v10.0.0 does not have humagen_linux_arm64.tar.gz yet, so it is skipped\n"; out.String() != want {
		t.Fatalf("notes %q, want %q (a draft is skipped without one)", out.String(), want)
	}
	raw, err := os.ReadFile(filepath.Join(dir, serverBinary))
	if err != nil || !strings.Contains(string(raw), "echo server") {
		t.Fatalf("humagenctl %q, %v", raw, err)
	}
	if info, _ := os.Stat(filepath.Join(dir, serverBinary)); info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("humagenctl is not executable: %v", info.Mode())
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); err == nil {
		t.Fatal("installed a file other than humagenctl")
	}
}

func TestInstallServerRefusesAChecksumMismatch(t *testing.T) {
	srv := serverRelease(t, "tampered", strings.Repeat("0", 64))
	dir := t.TempDir()
	u := &updater{client: srv.Client(), goos: "linux", goarch: "arm64", out: io.Discard}
	if _, err := u.installServer(context.Background(), srv.URL+"/release", dir); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want a checksum mismatch", err)
	}
	if _, err := os.Stat(filepath.Join(dir, serverBinary)); err == nil {
		t.Fatal("wrote humagenctl after a checksum mismatch")
	}
}

func TestInstallServerExplainsWindows(t *testing.T) {
	u := &updater{goos: goosWindows, goarch: "amd64", out: io.Discard}
	if _, err := u.installServer(context.Background(), "http://unused", t.TempDir()); err == nil || !strings.Contains(err.Error(), "macOS and Linux") {
		t.Fatalf("err = %v", err)
	}
}

func TestEnsureServerBinaryNeedsAPersonToInstall(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	err := ensureServerBinary(context.Background(), io.Discard, false, &updater{})
	if err == nil || !strings.Contains(err.Error(), "install.sh") {
		t.Fatalf("err = %v, want the install command", err)
	}
}

func TestEnsureServerBinaryInstallsWithoutAsking(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	// Windows has no local server, so the install ends before a download.
	err := ensureServerBinary(context.Background(), &out, true, &updater{goos: goosWindows, out: io.Discard})
	if err == nil || !strings.Contains(out.String(), "Installing the local server, humagenctl, to ") {
		t.Fatalf("err = %v, output %q", err, out.String())
	}
	if strings.Contains(out.String(), "?") {
		t.Fatalf("it asked a question: %q", out.String())
	}
}

func TestTheContextFlagSelectsAServerForOneCommand(t *testing.T) {
	t.Setenv("HUMAGEN_HOME", t.TempDir())
	if _, err := runRoot(t, "server", "status", "--context", "nope"); err == nil || !strings.Contains(err.Error(), `no context named "nope"`) {
		t.Fatalf("err = %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + ln.Addr().String()
	_ = ln.Close()
	if _, err := runRoot(t, "context", "add", "team", dead); err != nil {
		t.Fatal(err)
	}
	if _, err := runRoot(t, "server", "status", "--context", "team"); err == nil || !strings.Contains(err.Error(), "team") {
		t.Fatalf("err = %v, want the team server's failure", err)
	}
}

func TestLocalWorkdirIsTheCurrentDirectoryButNotHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	work := filepath.Join(home, "project")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	want, _ := filepath.EvalSymlinks(work)
	if got := localWorkdir(); got != want {
		t.Fatalf("workdir %q, want %q", got, want)
	}
	t.Chdir(home)
	if got := localWorkdir(); got != "" {
		t.Fatalf("workdir in the home directory = %q, want none", got)
	}
}
