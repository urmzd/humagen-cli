package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/spf13/cobra"
	humagenapi "github.com/urmzd/humagen/pkg/client"
)

type serverTarget struct {
	URL      string `json:"url"`
	TokenEnv string `json:"token_env,omitempty"`
}
type contextConfig struct {
	Active  string                  `json:"active"`
	Servers map[string]serverTarget `json:"servers"`
}

// contextDirectory is where contexts.json is kept: $HUMAGEN_CLI_HOME, as in
// earlier releases, else the CLI's home.
func contextDirectory() (string, error) {
	if dir := strings.TrimSpace(os.Getenv(envOldHome)); dir != "" {
		return dir, nil
	}
	if dir := humagenHome(os.Getenv); dir != "" {
		return dir, nil
	}
	return "", fmt.Errorf("no home directory for the CLI's files; set $%s", envHome)
}

// localAddress is the local context's server: HUMAGEN_LOCAL_URL, else
// local_url in settings.json, else port 8080 on loopback.
func localAddress() string {
	if address := os.Getenv("HUMAGEN_LOCAL_URL"); address != "" {
		return address
	}
	if userSettings.LocalURL != "" {
		return userSettings.LocalURL
	}
	return "http://127.0.0.1:8080"
}

// errUnknownActive marks a contexts file whose active context is not saved
// in it. Changing the file is still allowed, so context use can repair it.
var errUnknownActive = errors.New("unknown active context")

func readContexts(dir string) (contextConfig, error) {
	cfg := contextConfig{Active: "local", Servers: map[string]serverTarget{}}
	data, err := os.ReadFile(filepath.Join(dir, "contexts.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return cfg, err
	}
	if err == nil {
		if err = json.Unmarshal(data, &cfg); err != nil {
			return cfg, fmt.Errorf("read %s: %w (fix or delete the file)", filepath.Join(dir, "contexts.json"), err)
		}
	}
	if cfg.Servers == nil {
		cfg.Servers = map[string]serverTarget{}
	}
	cfg.Servers["local"] = serverTarget{URL: localAddress()}
	if _, ok := cfg.Servers[cfg.Active]; !ok {
		return cfg, fmt.Errorf("%w %q: select one with humagen context use", errUnknownActive, cfg.Active)
	}
	return cfg, nil
}

// changeContext applies update to the saved contexts under a lock. A file
// whose active context is gone, and that update does not select another,
// is repaired to local with a note on notice.
func changeContext(ctx context.Context, notice io.Writer, update func(*contextConfig) error) error {
	dir, err := contextDirectory()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, "contexts.lock"))
	ok, err := lock.TryLockContext(ctx, 50*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("could not lock CLI contexts")
	}
	defer func() { _ = lock.Close() }()
	cfg, err := readContexts(dir)
	unknown := errors.Is(err, errUnknownActive)
	if err != nil && !unknown {
		return err
	}
	missing := cfg.Active
	if err = update(&cfg); err != nil {
		return err
	}
	if unknown && cfg.Active == missing {
		cfg.Active = "local"
		_, _ = fmt.Fprintf(notice, "note: the active context %q is not saved, so the active context is now local\n", missing)
	}
	delete(cfg.Servers, "local")
	file, err := os.CreateTemp(dir, ".contexts-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	err = json.NewEncoder(file).Encode(cfg)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "contexts.json"))
}

var contextName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
var tokenVariable = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func newContextCmd() *cobra.Command {
	root := &cobra.Command{Use: "context", Short: "Select the Humagen server for workspace commands", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	var tokenEnv string
	add := &cobra.Command{Use: "add NAME URL", Short: "Save a server address", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		name, address := args[0], args[1]
		if !contextName.MatchString(name) || strings.EqualFold(name, "local") {
			return fmt.Errorf("invalid or reserved context name %q", name)
		}
		if tokenEnv != "" && !tokenVariable.MatchString(tokenEnv) {
			return fmt.Errorf("invalid token environment variable")
		}
		if _, err := humagenapi.New(address, ""); err != nil {
			return err
		}
		return changeContext(cmd.Context(), cmd.ErrOrStderr(), func(c *contextConfig) error {
			if _, exists := c.Servers[name]; exists {
				return fmt.Errorf("context %q already exists", name)
			}
			c.Servers[name] = serverTarget{URL: address, TokenEnv: tokenEnv}
			return nil
		})
	}}
	add.Flags().StringVar(&tokenEnv, "token-env", "", "Environment variable containing this server's API token")
	use := &cobra.Command{Use: "use NAME", Short: "Select a saved server", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		return changeContext(cmd.Context(), cmd.ErrOrStderr(), func(c *contextConfig) error {
			if _, ok := c.Servers[args[0]]; !ok {
				return fmt.Errorf("unknown context %q", args[0])
			}
			c.Active = args[0]
			return nil
		})
	}}
	list := &cobra.Command{Use: "list", Short: "List saved servers", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		dir, err := contextDirectory()
		if err != nil {
			return err
		}
		cfg, err := readContexts(dir)
		if err != nil {
			return err
		}
		var names []string
		for name := range cfg.Servers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			marker := " "
			if name == cfg.Active {
				marker = "*"
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s %s  %s\n", marker, name, cfg.Servers[name].URL)
		}
		return nil
	}}
	root.AddCommand(add, use, list)
	return root
}
