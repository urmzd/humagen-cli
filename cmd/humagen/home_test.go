package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/urmzd/humagen-cli/internal/sessionui"
)

func TestHumagenHome(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"default", map[string]string{"HOME": home}, filepath.Join(home, ".config", "humagen")},
		{"XDG_CONFIG_HOME", map[string]string{"HOME": home, "XDG_CONFIG_HOME": xdg}, filepath.Join(xdg, "humagen")},
		{"a relative XDG_CONFIG_HOME is ignored", map[string]string{"HOME": home, "XDG_CONFIG_HOME": "rel"}, filepath.Join(home, ".config", "humagen")},
		{"the older variable moves only contexts", map[string]string{"HOME": home, envOldHome: "/old"}, filepath.Join(home, ".config", "humagen")},
		{"HUMAGEN_HOME", map[string]string{"HOME": home, envHome: "/new"}, "/new"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := humagenHome(envMap(c.env)); got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestContextDirectoryKeepsTheOlderVariable(t *testing.T) {
	old := t.TempDir()
	t.Setenv(envOldHome, old)
	if dir, err := contextDirectory(); err != nil || dir != old {
		t.Fatalf("got %s, %v; want %s", dir, err, old)
	}
}

func TestLoadSettings(t *testing.T) {
	dir := t.TempDir()
	if s, notes := loadSettings(dir); notes != nil || s != (settings{}) {
		t.Fatalf("no file: got %+v, %v", s, notes)
	}
	path := filepath.Join(dir, settingsFile)

	writeFile(t, path, "  \n")
	if s, notes := loadSettings(dir); notes != nil || s != (settings{}) {
		t.Fatalf("an empty file: got %+v, %v", s, notes)
	}

	writeFile(t, path, `{"provider":"openai","model":"gpt-5","local_url":"http://127.0.0.1:9000"}`)
	s, notes := loadSettings(dir)
	if notes != nil || s.Provider != "openai" || s.Model != "gpt-5" || s.LocalURL != "http://127.0.0.1:9000" {
		t.Fatalf("got %+v, %v", s, notes)
	}

	writeFile(t, path, `{"provider":"openai","modle":"gpt-5"}`)
	s, notes = loadSettings(dir)
	if s.Provider != "openai" || len(notes) != 1 || !strings.Contains(notes[0], `unknown key "modle"`) {
		t.Fatalf("an unknown key is skipped with a note: got %+v, %v", s, notes)
	}

	writeFile(t, path, `{"provider":`)
	s, notes = loadSettings(dir)
	if s != (settings{}) || len(notes) != 1 || !strings.Contains(notes[0], "fix or delete the file") {
		t.Fatalf("a broken file is ignored with a note: got %+v, %v", s, notes)
	}

	writeFile(t, path, `{"provider":5}`)
	if s, notes = loadSettings(dir); s != (settings{}) || len(notes) != 1 {
		t.Fatalf("a wrong type is ignored with a note: got %+v, %v", s, notes)
	}
}

func TestBrokenSettingsDoNotStopACommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv(envHome, home)
	writeFile(t, filepath.Join(home, settingsFile), `{"provider":`)
	var errW bytes.Buffer
	if code := run(context.Background(), []string{"version"}, &errW); code != 0 || !strings.Contains(errW.String(), "warning: ignoring") {
		t.Fatalf("got exit %d, %q", code, errW.String())
	}
}

// runWithSettings parses args on a fresh root with s as settings.json and
// runs its pre-run hook, as Execute would.
func runWithSettings(t *testing.T, s settings, args ...string) {
	t.Helper()
	saved := userSettings
	t.Cleanup(func() { userSettings = saved })
	userSettings = s
	root := newRootCmd(context.Background())
	cmd, rest, err := root.Find(args)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(rest); err != nil {
		t.Fatal(err)
	}
	root.PersistentPreRun(cmd, nil)
}

func TestSettingsFillWhatNothingElseChose(t *testing.T) {
	for _, k := range []string{"HUMAGEN_PROVIDER", "HUMAGEN_PRESET", "HUMAGEN_EMBED_PROVIDER", "OLLAMA_HOST", "HUMAGEN_RAG_DB", "HUMAGEN_KG_DB"} {
		t.Setenv(k, "")
	}
	v := persistentFlagVars

	runWithSettings(t, settings{Provider: "openai", Model: "gpt-5", OllamaHost: "http://ollama:11434", RAGDB: "postgres://rag"}, "agent", "run")
	if *v.provider != "openai" || *v.model != "gpt-5" || *v.ollamaHost != "http://ollama:11434" || *v.ragDB != "postgres://rag" {
		t.Fatalf("settings alone: got provider %q, model %q, ollama %q, rag %q", *v.provider, *v.model, *v.ollamaHost, *v.ragDB)
	}

	runWithSettings(t, settings{Preset: "ollama"}, "agent", "run", "--model", "claude-sonnet-5-5")
	if *v.preset != "" || *v.model != "claude-sonnet-5-5" {
		t.Fatalf("a saved preset outranked --model: preset %q, model %q", *v.preset, *v.model)
	}

	runWithSettings(t, settings{Provider: "anthropic", Model: "claude-sonnet-5-5"}, "agent", "run", "--provider", "ollama")
	if *v.provider != "ollama" || *v.model != "" {
		t.Fatalf("a saved model went with --provider ollama: provider %q, model %q", *v.provider, *v.model)
	}

	runWithSettings(t, settings{Provider: "ollama"}, "agent", "run", "--model", "claude-sonnet-5-5")
	if *v.provider != "" {
		t.Fatalf("a saved provider went with --model: provider %q", *v.provider)
	}

	t.Setenv("HUMAGEN_PROVIDER", "google")
	runWithSettings(t, settings{Provider: "openai", Model: "gpt-5"}, "agent", "run")
	if *v.provider != "google" || *v.model != "" {
		t.Fatalf("the variable did not win over the file: provider %q, model %q", *v.provider, *v.model)
	}
	t.Setenv("HUMAGEN_PROVIDER", "")

	runWithSettings(t, settings{EmbedProvider: "openai", EmbedModel: "text-embedding-3-small"}, "agent", "run", "--embed-provider", "ollama")
	if *v.embedProvider != "ollama" || *v.embedModel != "" {
		t.Fatalf("a saved embed model went with --embed-provider: %q, %q", *v.embedProvider, *v.embedModel)
	}

	runWithSettings(t, settings{OllamaHost: "http://saved:11434"}, "agent", "run", "--ollama-host", "http://flag:11434")
	if *v.ollamaHost != "http://flag:11434" {
		t.Fatalf("the flag did not win: %q", *v.ollamaHost)
	}
}

func TestEvalsRunIgnoresSettings(t *testing.T) {
	t.Setenv("HUMAGEN_PROVIDER", "")
	t.Setenv("HUMAGEN_PRESET", "")
	saved := userSettings
	t.Cleanup(func() { userSettings = saved })
	userSettings = settings{Provider: "ollama", Model: "settings-model"}
	root := newRootCmd(context.Background())
	eval, _, err := root.Find([]string{"eval", "run"})
	if err != nil {
		t.Fatal(err)
	}
	root.PersistentPreRun(eval, nil)
	plan := evalPlan{}
	applyEvalFlags(eval, evalRunFlags{}, true, &plan)
	if plan.client.model != "" || plan.client.provider != "" {
		t.Fatalf("a manifest with no model or provider took %q/%q from settings.json", plan.client.provider, plan.client.model)
	}
}

func TestLocalAddressReadsSettings(t *testing.T) {
	saved := userSettings
	t.Cleanup(func() { userSettings = saved })
	t.Setenv("HUMAGEN_LOCAL_URL", "")
	userSettings = settings{LocalURL: "http://127.0.0.1:9000"}
	if got := localAddress(); got != "http://127.0.0.1:9000" {
		t.Fatalf("got %s", got)
	}
	t.Setenv("HUMAGEN_LOCAL_URL", "http://127.0.0.1:9100")
	if got := localAddress(); got != "http://127.0.0.1:9100" {
		t.Fatalf("the variable wins: got %s", got)
	}
}

func TestMoveLegacyFiles(t *testing.T) {
	home := t.TempDir()
	osConfig := filepath.Join(home, "Library", "Application Support")
	env := map[string]string{"HOME": home}
	userConfigDir := func() (string, error) { return osConfig, nil }
	shared := filepath.Join(home, ".config", "humagen")

	writeFile(t, filepath.Join(osConfig, "humagen-cli", "contexts.json"), `{"active":"team"}`)
	writeFile(t, filepath.Join(osConfig, "humagen-cli", "sessions", "s1.json"), `{}`)
	writeFile(t, filepath.Join(home, ".config", "humagen-cli", "agents", "a.agent.md"), "a")
	writeFile(t, filepath.Join(home, ".config", "humagen-cli", "catalog.json"), "old")
	writeFile(t, filepath.Join(shared, "catalog.json"), "new")

	var notice bytes.Buffer
	moveLegacyFiles(envMap(env), userConfigDir, &notice)

	for _, p := range []string{"contexts.json", filepath.Join("sessions", "s1.json"), filepath.Join("agents", "a.agent.md")} {
		if _, err := os.Stat(filepath.Join(shared, p)); err != nil {
			t.Fatalf("%s was not moved: %v\n%s", p, err, notice.String())
		}
	}
	if data, _ := os.ReadFile(filepath.Join(shared, "catalog.json")); string(data) != "new" {
		t.Fatalf("a file already in the home was replaced: %q", data)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "humagen-cli", "catalog.json")); err != nil {
		t.Fatalf("the older catalog was removed although it was not moved: %v", err)
	}
	if got := strings.Count(notice.String(), "note: moved "); got != 3 {
		t.Fatalf("want 3 moves noted, got %d:\n%s", got, notice.String())
	}

	notice.Reset()
	moveLegacyFiles(envMap(env), userConfigDir, &notice)
	if notice.Len() != 0 {
		t.Fatalf("a second run moved something: %s", notice.String())
	}
}

func TestMoveLegacyFilesLeavesAChosenHomeAlone(t *testing.T) {
	home := t.TempDir()
	osConfig := filepath.Join(home, "Library", "Application Support")
	old := writeFile(t, filepath.Join(osConfig, "humagen-cli", "contexts.json"), `{}`)
	chosen := t.TempDir()
	var notice bytes.Buffer
	moveLegacyFiles(envMap(map[string]string{"HOME": home, envHome: chosen}), func() (string, error) { return osConfig, nil }, &notice)
	dest := filepath.Join(chosen, "contexts.json")
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("lost old contexts: %v", err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatalf("unexpected destination in a chosen home: %v", err)
	}
	for _, want := range []string{old, dest, envHome} {
		if !strings.Contains(notice.String(), want) {
			t.Fatalf("missing %q in migration guidance %q", want, notice.String())
		}
	}

	writeFile(t, dest, "existing")
	notice.Reset()
	moveLegacyFiles(envMap(map[string]string{"HOME": home, envHome: chosen}), func() (string, error) { return osConfig, nil }, &notice)
	if data, _ := os.ReadFile(dest); string(data) != "existing" || notice.Len() != 0 {
		t.Fatalf("existing contexts: %q, notice: %q", data, notice.String())
	}
}

func TestMoveLegacyFilesWithTheOlderVariable(t *testing.T) {
	home := t.TempDir()
	osConfig := filepath.Join(home, "Library", "Application Support")
	contexts := writeFile(t, filepath.Join(osConfig, "humagen-cli", "contexts.json"), `{}`)
	writeFile(t, filepath.Join(home, ".config", "humagen-cli", "agents", "a.agent.md"), "a")
	env := map[string]string{"HOME": home, envOldHome: t.TempDir()}
	var notice bytes.Buffer
	moveLegacyFiles(envMap(env), func() (string, error) { return osConfig, nil }, &notice)
	if _, err := os.Stat(contexts); err != nil {
		t.Fatalf("contexts moved although HUMAGEN_CLI_HOME names their folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "humagen", "agents", "a.agent.md")); err != nil {
		t.Fatalf("agents were not moved: %v\n%s", err, notice.String())
	}
}

func TestMoveLegacyFilesLeavesALinkedFolder(t *testing.T) {
	home := t.TempDir()
	target := t.TempDir()
	agent := writeFile(t, filepath.Join(target, "agents", "a.agent.md"), "a")
	if err := os.MkdirAll(filepath.Join(home, ".config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".config", "humagen-cli")); err != nil {
		t.Fatal(err)
	}
	var notice bytes.Buffer
	moveLegacyFiles(envMap(map[string]string{"HOME": home}), func() (string, error) { return filepath.Join(home, "none"), nil }, &notice)
	if _, err := os.Stat(agent); err != nil {
		t.Fatalf("an agent was moved out of the link's target: %v", err)
	}
	if !strings.Contains(notice.String(), "linked folder") {
		t.Fatalf("no note: %q", notice.String())
	}
}

func TestMoveLegacyFilesPreservesRelativeLinks(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, ".config")
	old := filepath.Join(base, "humagen-cli")
	shared := filepath.Join(base, "humagen")
	writeFile(t, filepath.Join(old, "saved.json"), "saved")
	writeFile(t, filepath.Join(old, "my-agents", "a.agent.md"), "a")
	for name, target := range map[string]string{"contexts.json": "saved.json", "agents": "my-agents"} {
		if err := os.Symlink(target, filepath.Join(old, name)); err != nil {
			t.Fatal(err)
		}
	}
	var notice bytes.Buffer
	moveLegacyFiles(envMap(map[string]string{"HOME": home}), func() (string, error) { return base, nil }, &notice)
	for _, name := range []string{"contexts.json", "agents"} {
		from, to := filepath.Join(old, name), filepath.Join(shared, name)
		if _, err := os.Stat(from); err != nil {
			t.Fatalf("lost link target at %s: %v", from, err)
		}
		if _, err := os.Lstat(to); !os.IsNotExist(err) {
			t.Fatalf("unexpected link at %s: %v", to, err)
		}
		if !strings.Contains(notice.String(), from) || !strings.Contains(notice.String(), to) {
			t.Fatalf("missing link guidance: %q", notice.String())
		}
	}
}

func TestSaveHarnessKeepsEveryOtherSetting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, settingsFile)
	if err := os.WriteFile(path, []byte(`{"local_url":"http://127.0.0.1:9","later":{"a":1}}`), 0o640); err != nil {
		t.Fatal(err)
	}
	want := sessionui.Harness{Agent: "scout", AutoApproval: true, NoFolder: true, OpenWork: true}
	if err := saveHarness(dir, want); err != nil {
		t.Fatal(err)
	}
	s, _ := loadSettings(dir)
	if s.Harness.ui() != want {
		t.Fatalf("harness %+v", s.Harness)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"local_url": "http://127.0.0.1:9"`) || !strings.Contains(string(raw), `"later"`) {
		t.Fatalf("lost a setting: %s", raw)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", info.Mode())
	}
	// Defaults leave no key behind.
	if err := saveHarness(dir, sessionui.Harness{}); err != nil {
		t.Fatal(err)
	}
	if raw, _ = os.ReadFile(path); strings.Contains(string(raw), "harness") {
		t.Fatalf("defaults were written: %s", raw)
	}
}

func TestSaveHarnessLeavesABrokenFileAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, settingsFile)
	for _, broken := range []string{`{"context":`, `[]`, `null`} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := saveHarness(dir, sessionui.Harness{NoFolder: true}); err == nil {
			t.Errorf("%s: replaced a file it could not read", broken)
		}
		if raw, _ := os.ReadFile(path); string(raw) != broken {
			t.Errorf("%s became %s", broken, raw)
		}
	}
}
