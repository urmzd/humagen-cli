package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/urmzd/humagen-cli/internal/sessionui"
)

// The CLI keeps its files in one directory, which it shares with the local
// server's humagen.yaml: $HUMAGEN_HOME, else ~/.config/humagen
// ($XDG_CONFIG_HOME/humagen when that is an absolute path).
const (
	envHome = "HUMAGEN_HOME"
	// envOldHome is the variable earlier releases read for the contexts
	// directory. It still moves contexts.json alone, and nothing else.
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

// settings are the defaults in settings.json. applySettings sets each one
// only when neither its flag nor its environment variable chose a value.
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
	// Harness is how the terminal runs agents. /config writes it.
	Harness *harnessSettings `json:"harness,omitempty"`
}

// harnessSettings are the choices of the terminal's /config. A key left out
// is the default.
type harnessSettings struct {
	// Agent leads new sessions. Empty is the workspace's coordinator.
	Agent string `json:"agent,omitempty"`
	// Approvals is "ask", the default, or "auto".
	Approvals string `json:"approvals,omitempty"`
	// Folder is "share", the default, or "none".
	Folder string `json:"folder,omitempty"`
	// Work is "line", the default, or "open".
	Work string `json:"work,omitempty"`
}

// ui is the harness as the terminal takes it. A value it does not know is
// the default, which asks before each tool call.
func (h *harnessSettings) ui() sessionui.Harness {
	if h == nil {
		return sessionui.Harness{}
	}
	return sessionui.Harness{Agent: h.Agent, AutoApproval: h.Approvals == "auto", NoFolder: h.Folder == "none", OpenWork: h.Work == "open"}
}

// saveHarness writes the harness to settings.json in dir and leaves every
// other key as it is. A file that is not a JSON object is a person's to fix:
// it is reported, never replaced.
func saveHarness(dir string, h sessionui.Harness) error {
	if dir == "" {
		return errors.New("there is no home directory to keep settings in")
	}
	path := filepath.Join(dir, settingsFile)
	// Write through a link, so settings kept elsewhere stay linked.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	keys := map[string]json.RawMessage{}
	mode := os.FileMode(0o600)
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return err
	case len(bytes.TrimSpace(data)) > 0:
		if err := json.Unmarshal(data, &keys); err != nil || keys == nil {
			return fmt.Errorf("%s is not a JSON object; fix or delete it", path)
		}
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	s := harnessSettings{Agent: h.Agent}
	if h.AutoApproval {
		s.Approvals = "auto"
	}
	if h.NoFolder {
		s.Folder = "none"
	}
	if h.OpenWork {
		s.Work = "open"
	}
	if s == (harnessSettings{}) {
		delete(keys, "harness")
	} else if keys["harness"], err = json.Marshal(s); err != nil {
		return err
	}
	out, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(append(out, '\n'))
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// userSettings is what run read from settings.json for this process.
var userSettings settings

// loadSettings reads settings.json in dir. It never stops a command: a file
// that does not parse is ignored, and a key this release does not know is
// skipped, each with a note, so `humagen update` still runs.
func loadSettings(dir string) (settings, []string) {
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
		return s, []string{fmt.Sprintf("ignoring %s: %v", path, err)}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return s, nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return s, []string{fmt.Sprintf("ignoring %s: %v (fix or delete the file)", path, err)}
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return settings{}, []string{fmt.Sprintf("ignoring %s: %v (fix or delete the file)", path, err)}
	}
	known := map[string]bool{}
	t := reflect.TypeOf(s)
	for i := range t.NumField() {
		known[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	var unknown []string
	for k := range keys {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	var notes []string
	for _, k := range unknown {
		notes = append(notes, fmt.Sprintf("%s: unknown key %q is ignored", path, k))
	}
	return s, notes
}

// applySettings fills the root's flag values from s once the command line
// is parsed. A model choice (preset, model, provider) is one decision, and
// so is an embedder (embed_provider, embed_model): when a flag or a variable
// chose any part of one, the file sets none of it, so a saved preset never
// outranks a --model given now. It sets values without marking flags as
// given, so a command that reads only given flags, such as evals run,
// reads none of these.
func applySettings(cmd *cobra.Command, s settings, getenv func(string) string) {
	given := func(names ...string) bool {
		for _, name := range names {
			if f := cmd.Flags().Lookup(name); f != nil && f.Changed {
				return true
			}
			if f := cmd.Root().PersistentFlags().Lookup(name); f != nil && f.Changed {
				return true
			}
		}
		return false
	}
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	v := persistentFlagVars
	if !given("preset", "model", "provider") && getenv("HUMAGEN_PRESET") == "" && getenv("HUMAGEN_PROVIDER") == "" {
		set(v.preset, s.Preset)
		set(v.model, s.Model)
		set(v.provider, s.Provider)
	}
	if !given("embed-provider", "embed-model") && getenv("HUMAGEN_EMBED_PROVIDER") == "" {
		set(v.embedProvider, s.EmbedProvider)
		set(v.embedModel, s.EmbedModel)
	}
	if !given("ollama-host") && getenv("OLLAMA_HOST") == "" {
		set(v.ollamaHost, s.OllamaHost)
	}
	if !given("rag-db") && getenv("HUMAGEN_RAG_DB") == "" {
		set(v.ragDB, s.RAGDB)
	}
	if !given("kg-db") && getenv("HUMAGEN_KG_DB") == "" {
		set(v.kgDB, s.KGDB)
	}
}

// legacyFile is a file an earlier release kept outside the shared home, and
// its name in the home.
type legacyFile struct{ from, to string }

// legacyFiles lists them: contexts and sessions sat in the operating
// system's config directory (~/Library/Application Support/humagen-cli on
// macOS), the catalog and agent definitions in ~/.config/humagen-cli.
// Contexts stay where $HUMAGEN_CLI_HOME keeps them.
func legacyFiles(home string, getenv func(string) string, userConfigDir func() (string, error)) []legacyFile {
	var out []legacyFile
	if dir, err := userConfigDir(); err == nil {
		old := filepath.Join(dir, "humagen-cli")
		if strings.TrimSpace(getenv(envOldHome)) == "" {
			out = append(out, legacyFile{filepath.Join(old, "contexts.json"), filepath.Join(home, "contexts.json")})
		}
		out = append(out, legacyFile{filepath.Join(old, "sessions"), filepath.Join(home, "sessions")})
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
// what it moved on notice. A home named by $HUMAGEN_HOME is the person's own
// choice, so nothing moves into it. Leave linked entries and entries in
// linked folders in place. Moving a link can break a relative target.
func moveLegacyFiles(getenv func(string) string, userConfigDir func() (string, error), notice io.Writer) {
	chosen := strings.TrimSpace(getenv(envHome)) != ""
	home := humagenHome(getenv)
	if home == "" {
		return
	}
	for _, f := range legacyFiles(home, getenv, userConfigDir) {
		if _, err := os.Lstat(f.to); err == nil || !errors.Is(err, os.ErrNotExist) {
			continue
		}
		info, err := os.Lstat(f.from)
		if err != nil {
			continue
		}
		if chosen {
			_, _ = fmt.Fprintf(notice, "note: HUMAGEN_HOME is set. To use %s here, copy it or link it at %s.\n", f.from, f.to)
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			_, _ = fmt.Fprintf(notice, "note: kept the link at %s. Create a link at %s to the same target.\n", f.from, f.to)
			continue
		}
		if info, err := os.Lstat(filepath.Dir(f.from)); err == nil && info.Mode()&os.ModeSymlink != 0 {
			_, _ = fmt.Fprintf(notice, "note: %s is in a linked folder, so humagen does not move it; move it to %s\n", f.from, f.to)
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
