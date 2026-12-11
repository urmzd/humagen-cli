package main

import (
	"os"
	"testing"
)

// TestMain keeps every test away from the person's own files: the CLI's
// home, its settings and the XDG config directory are a fresh directory.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "humagen-cli-test-home-")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{envHome: home, envOldHome: "", "XDG_CONFIG_HOME": home} {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
