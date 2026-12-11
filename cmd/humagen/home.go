package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The CLI keeps its files in one directory, which it shares with the local
// server's humagen.yaml: $HUMAGEN_HOME, else ~/.config/humagen
// ($XDG_CONFIG_HOME/humagen when that is an absolute path).
const (
	envHome = "HUMAGEN_HOME"
	// envOldHome is the name earlier releases read for the contexts
	// directory alone. It still names the whole directory when
	// $HUMAGEN_HOME is unset.
	envOldHome = "HUMAGEN_CLI_HOME"
	// settingsFile holds the defaults a person sets once for every command.
	settingsFile = "settings.json"
)

// humagenHome is the directory the CLI keeps its files in, or "" when there
// is no home directory to put it in.
func humagenHome(getenv func(string) string) string {
	if dir := strings.TrimSpace(getenv(envHome)); dir != "" {
		return dir
	}
	if dir := strings.TrimSpace(getenv(envOldHome)); dir != "" {
		return dir
	}
	base := configBase(getenv)
	if base == "" {
		return ""
	}
	return filepath.Join(base, "humagen")
}

// configBase is $XDG_CONFIG_HOME when that is an absolute path, else
// ~/.config, on every system. "" means there is no home directory.
func configBase(getenv func(string) string) string {
	if xdg := getenv("XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
		return xdg
	}
	home := getenv("HOME")
	if !filepath.IsAbs(home) {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return ""
		}
	}
	return filepath.Join(home, ".config")
}

// settings are the defaults in settings.json. A flag wins over its
// environment variable, and the variable wins over the file. Evals read
// none of them: a run's manifest and flags say what it calls.
type settings struct {
	Provider      string `json:"provider,omitempty"`
	Model         string `json:"model,omitempty"`
	Preset        string `json:"preset,omitempty"`
	OllamaHost    string `json:"ollama_host,omitempty"`
	EmbedProvider string `json:"embed_provider,omitempty"`
	EmbedModel    string `json:"embed_model,omitempty"`
	RAGDB         string `json:"rag_db,omitempty"`
	KGDB          string `json:"kg_db,omitempty"`
	LocalURL      string `json:"local_url,omitempty"`
}

// userSettings is what run read from settings.json for this process.
var userSettings settings

// loadSettings reads settings.json in dir. A missing file is no settings. A
// key the CLI does not know is an error, so a misspelt one is not ignored.
func loadSettings(dir string) (settings, error) {
	var s settings
	if dir == "" {
		return s, nil
	}
	path := filepath.Join(dir, settingsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return settings{}, fmt.Errorf("read %s: %w (fix or delete the file)", path, err)
	}
	return s, nil
}

// legacyFile is a file an earlier release kept outside the shared home, and
// its name in the home.
type legacyFile struct{ from, to string }

// legacyFiles lists them: contexts and sessions sat in the operating
// system's config directory (~/Library/Application Support/humagen-cli on
// macOS), the catalog and agent definitions in ~/.config/humagen-cli.
func legacyFiles(home string, getenv func(string) string, userConfigDir func() (string, error)) []legacyFile {
	var out []legacyFile
	if dir, err := userConfigDir(); err == nil {
		old := filepath.Join(dir, "humagen-cli")
		out = append(out,
			legacyFile{filepath.Join(old, "contexts.json"), filepath.Join(home, "contexts.json")},
			legacyFile{filepath.Join(old, "sessions"), filepath.Join(home, "sessions")})
	}
	if base := configBase(getenv); base != "" {
		old := filepath.Join(base, "humagen-cli")
		out = append(out,
			legacyFile{filepath.Join(old, "catalog.json"), filepath.Join(home, "catalog.json")},
			legacyFile{filepath.Join(old, "agents"), filepath.Join(home, "agents")})
	}
	return out
}

// moveLegacyFiles moves what an earlier release kept elsewhere into the
// default home, each one only when the home has none of its own, and says
// what it moved on notice. A home named by $HUMAGEN_HOME or
// $HUMAGEN_CLI_HOME is the person's own choice, so nothing moves into it.
func moveLegacyFiles(getenv func(string) string, userConfigDir func() (string, error), notice io.Writer) {
	if strings.TrimSpace(getenv(envHome)) != "" || strings.TrimSpace(getenv(envOldHome)) != "" {
		return
	}
	home := humagenHome(getenv)
	if home == "" {
		return
	}
	for _, f := range legacyFiles(home, getenv, userConfigDir) {
		if _, err := os.Lstat(f.to); err == nil || !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if _, err := os.Lstat(f.from); err != nil {
			continue
		}
		if err := os.MkdirAll(home, 0o700); err != nil {
			_, _ = fmt.Fprintf(notice, "note: could not create %s: %v\n", home, err)
			return
		}
		if err := os.Rename(f.from, f.to); err != nil {
			_, _ = fmt.Fprintf(notice, "note: could not move %s to %s (%v); move it by hand\n", f.from, f.to, err)
			continue
		}
		_, _ = fmt.Fprintf(notice, "note: moved %s to %s\n", f.from, f.to)
	}
}
