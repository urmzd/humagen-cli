package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/urmzd/humagen-cli/internal/sessionui"
)

// openTerminal is a bare humagen: the terminal on the selected server's
// sessions. With --web, or when there is no terminal, it opens or prints the
// workspace console instead.
func openTerminal(cmd *cobra.Command, args []string) error {
	if names := localOnlyFlags(cmd); len(names) > 0 {
		return exitError{code: exitInvalid, err: fmt.Errorf("humagen works on the server and does not read %s; those flags belong to the commands that run agents on this machine, such as humagen agent run", strings.Join(names, ", "))}
	}
	if len(args) == 1 && !strings.ContainsAny(args[0], " \t\n") {
		if near := cmd.SuggestionsFor(args[0]); len(near) > 0 {
			return exitError{code: exitInvalid, err: fmt.Errorf("unknown command %q; did you mean %s?", args[0], strings.Join(near, " or "))}
		}
	}
	web, _ := cmd.Flags().GetBool("web")
	interactive := terminalFile(cmd.InOrStdin()) && terminalFile(cmd.OutOrStdout())
	if web || !interactive {
		if len(args) > 0 {
			return exitError{code: exitInvalid, err: fmt.Errorf("a prompt opens the terminal, which needs one; run humagen agent run for a single answer in a script")}
		}
		return workspaceCommand(cmd, "open")
	}
	sel, err := selectedServer(cmd, true)
	if err != nil {
		return err
	}
	if err := requireServing(sel); err != nil {
		return err
	}
	if sel.status.Status == signInStatus {
		return fmt.Errorf("%s asks for browser sign-in, which the terminal cannot do yet; set a token with humagen context add, or run humagen --web", sel.label())
	}
	resume, _ := cmd.Flags().GetString("resume")
	cont, _ := cmd.Flags().GetBool("continue")
	agent, _ := cmd.Flags().GetString("agent")
	backend, err := newSessionBackend(cmd.Context(), sel)
	if err != nil {
		return authError(sel, err)
	}
	backend.startAgents(cmd.Context())
	return sessionui.Run(cmd.Context(), sessionui.Options{
		Backend:  backend,
		Resume:   resume,
		Continue: cont,
		Agent:    agent,
		Harness:  userSettings.Harness.ui(),
		SaveHarness: func(h sessionui.Harness) error {
			return saveHarness(humagenHome(os.Getenv), h)
		},
		Prompt:   strings.Join(args, " "),
		OpenURL:  openWorkspaceURL,
		Input:    cmd.InOrStdin(),
		Output:   cmd.OutOrStdout(),
		Contexts: terminalContexts,
		Switch: func(ctx context.Context, name string) (sessionui.Backend, error) {
			return switchServer(ctx, cmd, name)
		},
	})
}

// terminalContexts lists the saved servers for /context.
func terminalContexts() ([]sessionui.Context, error) {
	dir, err := contextDirectory()
	if err != nil {
		return nil, err
	}
	cfg, err := readContexts(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]sessionui.Context, 0, len(names))
	for _, name := range names {
		out = append(out, sessionui.Context{Name: name, Address: cfg.Servers[name].URL})
	}
	return out, nil
}

// switchServer connects the running terminal to another context's server,
// starting the local one if it must, without asking or printing anything.
func switchServer(ctx context.Context, cmd *cobra.Command, name string) (sessionui.Backend, error) {
	dir, err := contextDirectory()
	if err != nil {
		return nil, err
	}
	cfg, err := readContexts(dir)
	if err != nil {
		return nil, err
	}
	sel, err := serverFor(cmd, cfg, name, true, true)
	if err != nil {
		return nil, err
	}
	if err := requireServing(sel); err != nil {
		return nil, err
	}
	if sel.status.Status == signInStatus {
		return nil, fmt.Errorf("%s asks for browser sign-in, which the terminal cannot do yet", sel.label())
	}
	b, err := newSessionBackend(ctx, sel)
	if err != nil {
		return nil, authError(sel, err)
	}
	b.startAgents(ctx)
	return b, nil
}
