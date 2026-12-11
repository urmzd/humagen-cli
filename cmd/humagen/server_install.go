package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// serverReleaseAPI is the GitHub endpoint for the latest Humagen server
// release, which carries humagenctl.
const serverReleaseAPI = "https://api.github.com/repos/urmzd/humagen/releases/latest"

// serverBinary is the Humagen server's executable.
const serverBinary = "humagenctl"

// serverArchive is the server release's archive for one platform. The server
// release workflow names them humagen_<goos>_<goarch>.tar.gz.
func serverArchive(goos, goarch string) string {
	return fmt.Sprintf("humagen_%s_%s.tar.gz", goos, goarch)
}

// installServer installs humagenctl from the server release at apiURL into
// dir. The archive is checked against the release's SHA256SUMS before
// anything is written to dir. It returns the release tag.
func (u *updater) installServer(ctx context.Context, apiURL, dir string) (string, error) {
	if u.goos == goosWindows {
		return "", errors.New("the Humagen server runs on macOS and Linux; connect to a hosted server with humagen context add")
	}
	var release releaseInfo
	if err := u.getJSON(ctx, apiURL, &release); err != nil {
		return "", fmt.Errorf("fetching the server release: %w", err)
	}
	name := serverArchive(u.goos, u.goarch)
	archiveURL := release.assetURL(name)
	if archiveURL == "" {
		return "", fmt.Errorf("the server release %s has no %s", release.TagName, name)
	}
	sumsURL := release.assetURL(checksumAsset)
	if sumsURL == "" {
		return "", fmt.Errorf("the server release %s has no %s; refusing to install an unverified server", release.TagName, checksumAsset)
	}
	want, err := u.expectedSum(ctx, sumsURL, name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // a bin directory is world-readable
		return "", err
	}
	archive, err := os.CreateTemp(dir, ".humagenctl-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(archive.Name()) }()
	got, err := u.download(ctx, archiveURL, archive)
	if err == nil {
		_, err = archive.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = archive.Close()
		return "", fmt.Errorf("downloading the server: %w", err)
	}
	if got != want {
		_ = archive.Close()
		return "", fmt.Errorf("checksum mismatch for %s: got %s, want %s", name, got, want)
	}
	err = extractServer(archive, dir)
	if cerr := archive.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return release.TagName, nil
}

// extractServer writes the archive's humagenctl to dir, replacing one that is
// there.
func extractServer(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("reading the server archive: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("the server archive has no %s", serverBinary)
		}
		if err != nil {
			return fmt.Errorf("reading the server archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg || filepath.Base(h.Name) != serverBinary {
			continue
		}
		tmp, err := os.CreateTemp(dir, ".humagenctl-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.Remove(tmp.Name()) }()
		_, err = io.Copy(tmp, io.LimitReader(tr, 512<<20))
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("writing %s: %w", serverBinary, err)
		}
		if err := os.Chmod(tmp.Name(), 0o755); err != nil { //nolint:gosec // an executable needs 0755
			return err
		}
		return os.Rename(tmp.Name(), filepath.Join(dir, serverBinary))
	}
}

// serverInstallDir is where humagen installs humagenctl: next to humagen,
// else ~/.local/bin.
func serverInstallDir() string {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		if writable(dir) {
			return dir
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "bin")
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".humagen-probe-*")
	if err != nil {
		return false
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return true
}

// ensureServerBinary makes humagenctl available before humagen starts the
// local server. When it is missing and a person is at the terminal, humagen
// asks once and installs it; the install directory joins this process's
// PATH so the start that follows finds it.
func ensureServerBinary(ctx context.Context, in io.Reader, out io.Writer, interactive bool, u *updater) error {
	if _, err := exec.LookPath(serverBinary); err == nil {
		return nil
	}
	dir := serverInstallDir()
	if !interactive || dir == "" {
		return fmt.Errorf("humagen starts a local Humagen server, and %s is not installed: run curl -fsSL https://github.com/urmzd/humagen/releases/latest/download/install.sh | sh, or connect to a hosted server with humagen context add", serverBinary)
	}
	fmt.Fprintf(out, "Humagen keeps your sessions on a local server, %s, which is not installed.\nInstall it to %s? [Y/n] ", serverBinary, dir)
	line, _ := bufio.NewReader(in).ReadString('\n')
	if answer := strings.ToLower(strings.TrimSpace(line)); answer != "" && answer != "y" && answer != "yes" {
		return errors.New("the local server is not installed; connect to a hosted server with humagen context add")
	}
	tag, err := u.installServer(ctx, serverReleaseAPI, dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Installed %s %s to %s\n", serverBinary, tag, dir)
	return os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// updateServer replaces an installed humagenctl with the latest server
// release when it is older, so humagen and its local server move together.
func (u *updater) updateServer(ctx context.Context, apiURL string, checkOnly bool) error {
	path, err := exec.LookPath(serverBinary)
	if err != nil {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	var release releaseInfo
	if err := u.getJSON(ctx, apiURL, &release); err != nil {
		return fmt.Errorf("fetching the server release: %w", err)
	}
	current := installedServerVersion(ctx, path)
	if current == release.TagName || "v"+current == release.TagName {
		fmt.Fprintf(u.out, "%s is up to date\n", serverBinary)
		return nil
	}
	if checkOnly {
		fmt.Fprintf(u.out, "%s update available: %s -> %s (run humagen update)\n", serverBinary, current, release.TagName)
		return nil
	}
	tag, err := u.installServer(ctx, apiURL, filepath.Dir(path))
	if err != nil {
		return err
	}
	fmt.Fprintf(u.out, "updated %s: %s -> %s. Stop the local server with humagen server stop so the next start uses it.\n", serverBinary, current, tag)
	return nil
}

// installedServerVersion is what `humagenctl version` prints first, or
// "unknown".
func installedServerVersion(ctx context.Context, path string) string {
	out, err := exec.CommandContext(ctx, path, "version").Output() //nolint:gosec // path is humagenctl from PATH
	if err != nil {
		return "unknown"
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return "unknown"
	}
	return fields[0]
}
