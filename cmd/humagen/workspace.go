package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/urmzd/humagen-sdk/platformclient"
	"golang.org/x/term"
)

func terminalFile(v any) bool { f, ok := v.(*os.File); return ok && term.IsTerminal(int(f.Fd())) }

// signInStatus is the status of a server that asks for browser sign-in first.
const signInStatus = "sign-in required"

func newServerCmd() *cobra.Command {
	root := &cobra.Command{Use: "server", Short: "Inspect the selected Humagen server", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	root.AddCommand(&cobra.Command{Use: "status", Short: "Show the server address, storage, and workspace", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return workspaceCommand(cmd, "status") }})
	root.AddCommand(&cobra.Command{Use: "stop", Short: "Stop the local server that humagen started", Args: cobra.NoArgs, RunE: stopLocalServer})
	return root
}

// stopLocalServer stops the local context's server when humagen started it.
func stopLocalServer(cmd *cobra.Command, _ []string) error {
	address := localAddress()
	client, err := platformclient.New(address, "")
	if err != nil {
		return err
	}
	stopped, err := client.StopLocal(cmd.Context())
	if err != nil {
		return err
	}
	if stopped {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Stopped local · %s\n", address)
	} else {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No local server that humagen started is running at %s\n", address)
	}
	return nil
}

// harnessFlag names an explicitly set flag that only the terminal workbench
// and the harness commands read, so a bare humagen can refuse it.
func harnessFlag(cmd *cobra.Command) string {
	name := ""
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if name == "" && f.Name != "no-browser" && f.Name != "format" {
			name = f.Name
		}
	})
	return name
}
func newConfigureCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "configure", Short: "Open or update settings for the selected workspace", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return workspaceCommand(cmd, "configure") }}
	cmd.Flags().Bool("show", false, "Write the current settings as JSON")
	cmd.Flags().String("file", "", "Apply a complete workspace settings JSON document")
	cmd.Flags().Bool("no-browser", false, "Print the settings URL")
	cmd.MarkFlagsMutuallyExclusive("show", "file", "no-browser")
	return cmd
}

func selectedServer(cmd *cobra.Command, autoStart bool) (*platformclient.Client, string, serverTarget, platformclient.Status, error) {
	dir, err := contextDirectory()
	if err != nil {
		return nil, "", serverTarget{}, platformclient.Status{}, err
	}
	cfg, err := readContexts(dir)
	if err != nil {
		return nil, "", serverTarget{}, platformclient.Status{}, err
	}
	target := cfg.Servers[cfg.Active]
	token := ""
	if target.TokenEnv != "" {
		token = os.Getenv(target.TokenEnv)
	}
	client, err := platformclient.New(target.URL, token)
	if err != nil {
		return nil, "", serverTarget{}, platformclient.Status{}, err
	}
	var status platformclient.Status
	if cfg.Active == "local" && autoStart {
		opts := platformclient.LocalStart{Directory: dir, Output: cmd.ErrOrStderr()}
		if terminalFile(cmd.InOrStdin()) && terminalFile(cmd.OutOrStdout()) {
			opts.SetupInput = cmd.InOrStdin()
		}
		status, err = client.EnsureLocal(cmd.Context(), opts)
	} else {
		status, err = client.Status(cmd.Context())
	}
	if errors.Is(err, platformclient.ErrSignInRequired) {
		return client, cfg.Active, target, platformclient.Status{Status: signInStatus}, nil
	}
	if err != nil {
		return nil, "", serverTarget{}, status, fmt.Errorf("%s (%s): %w", cfg.Active, target.URL, err)
	}
	return client, cfg.Active, target, status, nil
}
func workspaceCommand(cmd *cobra.Command, action string) error {
	client, nameOfContext, target, status, err := selectedServer(cmd, action != "status")
	if err != nil {
		return err
	}
	if action == "status" {
		name, err := client.Workspace(cmd.Context())
		if err != nil {
			return err
		}
		if name == "" {
			name = "unavailable"
		}
		storage := status.Storage
		if storage == "" {
			storage = "unreported"
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Context     %s\nAddress     %s\nStatus      %s\nStorage     %s\nWorkspace   %s\n", nameOfContext, target.URL, status.Status, storage, name)
		return nil
	}
	if status.Status != "ready" && status.Status != signInStatus {
		return fmt.Errorf("%s (%s): server is %s", nameOfContext, target.URL, status.Status)
	}
	if action == "configure" {
		show, _ := cmd.Flags().GetBool("show")
		file, _ := cmd.Flags().GetString("file")
		if show || file != "" {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Configuring %s · %s\n", nameOfContext, target.URL)
			var data json.RawMessage
			if show {
				data, err = client.Settings(cmd.Context())
			} else {
				data, err = os.ReadFile(file)
				if err == nil {
					data, err = client.ReplaceSettings(cmd.Context(), data)
				}
			}
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(data)
		}
	}
	configuring := action == "configure"
	url := client.Console(configuring)
	label := "Workspace"
	if configuring {
		label = "Configuring"
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s %s · %s\n", label, nameOfContext, url)
	if status.Status == signInStatus {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "This server asks for browser sign-in.")
	}
	if status.Storage == "memory" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Storage is in memory. Runs and settings expire when the server stops.")
	}
	noBrowser, _ := cmd.Flags().GetBool("no-browser")
	if noBrowser || !terminalFile(cmd.OutOrStdout()) {
		return nil
	}
	// The server is up and its address is printed, so a browser that cannot
	// open (over SSH, or with no xdg-open) is only a warning.
	if err := openWorkspaceURL(url); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not open a browser (%v). Open the address above.\n", err)
	}
	return nil
}

func openWorkspaceURL(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", address)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	return cmd.Run()
}
