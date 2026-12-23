package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveHostToolsChangesOnlyTheSandbox(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, serverConfigFile)
	if err := saveHostTools(dir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the default wrote a file")
	}
	if err := saveHostTools(dir, true); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); !strings.Contains(string(raw), "sandbox:\n    kind: local") {
		t.Fatalf("new file: %s", raw)
	}

	mine := "# mine\napi_version: humagen/v1\nkind: System\nmetadata:\n  name: acme # keep\nspec:\n  web:\n    a: 1\n---\nkind: Agent\nmetadata:\n  name: scout\n"
	if err := os.WriteFile(path, []byte(mine), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := saveHostTools(dir, true); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "kind: local") || !strings.Contains(string(raw), "# keep") || !strings.Contains(string(raw), "scout") {
		t.Fatalf("changed file: %s", raw)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", info.Mode())
	}
	if err := saveHostTools(dir, false); err != nil {
		t.Fatal(err)
	}
	if raw, _ = os.ReadFile(path); string(raw) != mine {
		t.Fatalf("not put back:\n%s", raw)
	}
}

func TestSaveHostToolsLeavesADetailedSandboxAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, serverConfigFile)
	for _, text := range []string{
		"kind: System\nspec:\n  sandbox:\n    kind: docker\n    docker:\n      max: 2\n",
		"kind: [\n",
		"kind: System\nspec: 3\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := saveHostTools(dir, true); err == nil {
			t.Errorf("changed %q", text)
		}
		if raw, _ := os.ReadFile(path); string(raw) != text {
			t.Errorf("%q became %q", text, raw)
		}
	}
}

func TestSaveHostToolsAddsASystemToAFileWithoutOne(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, serverConfigFile)
	mine := "api_version: humagen/v1\nkind: Platform\nmetadata:\n  name: acme\nspec: {}\n"
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveHostTools(dir, true); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(raw), mine+"---\n") || !strings.Contains(string(raw), "kind: System") || !strings.Contains(string(raw), "kind: local") {
		t.Fatalf("changed file:\n%s", raw)
	}
}
