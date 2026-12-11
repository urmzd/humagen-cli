package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		{"the older name", map[string]string{"HOME": home, envOldHome: "/old"}, "/old"},
		{"HUMAGEN_HOME wins", map[string]string{"HOME": home, envOldHome: "/old", envHome: "/new"}, "/new"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := humagenHome(envMap(c.env)); got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestLoadSettings(t *testing.T) {
	dir := t.TempDir()
	if s, err := loadSettings(dir); err != nil || s != (settings{}) {
		t.Fatalf("no file: got %+v, %v", s, err)
	}
	path := filepath.Join(dir, settingsFile)
	writeFile(t, path, `{"provider":"openai","model":"gpt-5","local_url":"http://127.0.0.1:9000"}`)
	s, err := loadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Provider != "openai" || s.Model != "gpt-5" || s.LocalURL != "http://127.0.0.1:9000" {
		t.Fatalf("got %+v", s)
	}
	writeFile(t, path, `{"provider":"openai","modle":"gpt-5"}`)
	if _, err := loadSettings(dir); err == nil || !strings.Contains(err.Error(), "modle") || !strings.Contains(err.Error(), "fix or delete") {
		t.Fatalf("a misspelt key: got %v", err)
	}
}

func TestRunRefusesBrokenSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv(envHome, home)
	writeFile(t, filepath.Join(home, settingsFile), `{"provider":`)
	var errW bytes.Buffer
	if code := run(context.Background(), []string{"version"}, &errW); code != 1 || !strings.Contains(errW.String(), settingsFile) {
		t.Fatalf("got exit %d, %q", code, errW.String())
	}
}

func TestSettingsAreFlagDefaults(t *testing.T) {
	saved := userSettings
	t.Cleanup(func() { userSettings = saved })
	userSettings = settings{Provider: "openai", Model: "gpt-5", OllamaHost: "http://ollama:11434"}
	t.Setenv("HUMAGEN_PROVIDER", "")
	t.Setenv("OLLAMA_HOST", "")

	root := newRootCmd(context.Background())
	if *persistentFlagVars.provider != "openai" || *persistentFlagVars.model != "gpt-5" || *persistentFlagVars.ollamaHost != "http://ollama:11434" {
		t.Fatalf("settings: got provider %q, model %q, ollama %q", *persistentFlagVars.provider, *persistentFlagVars.model, *persistentFlagVars.ollamaHost)
	}

	t.Setenv("HUMAGEN_PROVIDER", "google")
	root = newRootCmd(context.Background())
	if *persistentFlagVars.provider != "google" {
		t.Fatalf("the variable wins over the file: got %q", *persistentFlagVars.provider)
	}

	if err := root.PersistentFlags().Parse([]string{"--provider", "anthropic"}); err != nil {
		t.Fatal(err)
	}
	if *persistentFlagVars.provider != "anthropic" {
		t.Fatalf("the flag wins over the variable: got %q", *persistentFlagVars.provider)
	}
}

func TestEvalIgnoresTheSettingsModel(t *testing.T) {
	saved := userSettings
	t.Cleanup(func() { userSettings = saved })
	userSettings = settings{Model: "settings-model"}
	root := newRootCmd(context.Background())
	eval, _, err := root.Find([]string{"eval", "run"})
	if err != nil {
		t.Fatal(err)
	}
	var plan evalPlan
	applyEvalFlags(eval, evalRunFlags{}, true, &plan)
	if plan.client.model != "" {
		t.Fatalf("a manifest with no model took %q from settings.json", plan.client.model)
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
	if _, err := os.Stat(old); err != nil || notice.Len() != 0 {
		t.Fatalf("moved into a chosen home: %v %s", err, notice.String())
	}
}
