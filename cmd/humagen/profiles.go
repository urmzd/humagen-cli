package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/urmzd/humagen-cli/internal/tui"
	"github.com/urmzd/humagen-sdk/agent"
	"github.com/urmzd/humagen-sdk/agent/definition"
	"github.com/urmzd/humagen-sdk/agent/definition/bind"
	"github.com/urmzd/humagen-sdk/agent/mcp"
	"github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/tools"
	"github.com/urmzd/humagen-sdk/tools/exec"
)

func newProfileCmd(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Create, validate and run harness profiles",
	}
	cmd.AddCommand(newProfileInitCmd(), newProfileValidateCmd(ctx), newProfileRunCmd(ctx))
	return cmd
}

func newProfileInitCmd() *cobra.Command {
	var ref, entrypoint string
	cmd := &cobra.Command{
		Use:   "init FILE --agent NAME@VERSION",
		Short: "Create a profile with one agent and entry point",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw := fmt.Appendf(nil, "apiVersion: %s\nkind: %s\nversion: 0.1.0\n"+
				"entrypoints:\n  %q: {agent: primary, activation: explicit}\n"+
				"agents:\n  primary: {ref: %q}\npolicy:\n  workspace: {root: .}\n  sandbox: subprocess\n",
				definition.ProfileAPIVersion, definition.ProfileKind, entrypoint, ref)
			path := args[0]
			if _, err := definition.ParseProfile(raw, path); err != nil {
				return invalidInput(err)
			}
			file, err := os.CreateTemp(filepath.Dir(path), ".humagen-profile-*")
			if err != nil {
				return err
			}
			defer func() { _ = os.Remove(file.Name()) }()
			_, writeErr := file.Write(raw)
			if err := errors.Join(writeErr, file.Close()); err != nil {
				return err
			}
			// Link publishes the complete file and fails if the destination exists.
			if err := os.Link(file.Name(), path); err != nil {
				return err
			}
			if persistentFlagVars.isJSON() {
				return writeJSONTo(cmd.OutOrStdout(), map[string]string{"path": path})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
			return err
		},
	}
	cmd.Flags().StringVar(&ref, "agent", "", "Agent definition reference")
	cmd.Flags().StringVar(&entrypoint, "entrypoint", "run", "Entry point name")
	_ = cmd.MarkFlagRequired("agent")
	return cmd
}

func checkProfileModelFlags(cmd *cobra.Command) error {
	// The profile pins agent model references. Configure the definition or catalog.
	for _, flag := range []string{traceModel, traceProvider, "preset", "base-url"} {
		if cmd.Flags().Changed(flag) {
			return invalidInput(fmt.Errorf("--%s is not supported for harness profiles; configure the agent model instead", flag))
		}
	}
	return nil
}

func bindCLIProfile(ctx context.Context, cmd *cobra.Command, p *definition.Profile, harness tools.HarnessOptions, entrypoint string,
	check func(*definition.ResolvedProfile) error,
) (*agent.Agent, *definition.ResolvedProfile, func(), error) {
	host, err := newAgentHost(ctx, cmd, persistentFlagVars, harness, false)
	if err != nil {
		return nil, nil, nil, err
	}
	var bound *bind.Bound
	var fallback types.Preset
	cleanup := func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if bound != nil {
			_ = bound.Close(closeCtx)
		}
		if fallback != nil {
			_ = types.CloseProvider(closeCtx, fallback.Provider())
		}
		host.cleanup()
	}
	resolved, servers, err := resolveCLIProfile(p, host.reg, host.env.MCPServers)
	if err != nil {
		cleanup()
		return nil, nil, nil, invalidInput(err)
	}
	if check != nil {
		if err := check(resolved); err != nil {
			cleanup()
			return nil, nil, nil, err
		}
	}
	env := host.env
	env.MCPServers = servers
	root := resolved.Agents[p.Entrypoints[entrypoint].Agent]
	if root.Model == nil && env.Preset == nil {
		fallback, err = host.defaultPreset()
		if err != nil {
			cleanup()
			return nil, nil, nil, err
		}
		env.Preset = fallback
	}
	bound, err = host.bindResolved(ctx, root.ID(), root, env)
	if err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	a, err := bound.NewAgent()
	if err != nil {
		cleanup()
		return nil, nil, nil, err
	}
	return a, resolved, cleanup, nil
}

func newProfileValidateCmd(ctx context.Context) *cobra.Command {
	return &cobra.Command{
		Use:   "validate FILE",
		Short: "Check a <profile>.humagen.yml file without starting a run",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, _, err := loadCLIProfile(args[0])
			if err != nil {
				return invalidInput(err)
			}
			cf := persistentFlagVars
			reg, _, err := loadAgents(ctx, cf)
			if err != nil {
				return err
			}
			servers, err := configuredMCPServers()
			if err != nil {
				return invalidInput(err)
			}
			resolved, _, err := resolveCLIProfile(p, reg, servers)
			if err != nil {
				return invalidInput(err)
			}
			return printProfile(cmd.OutOrStdout(), p, resolved, cf.isJSON())
		},
	}
}

func newProfileRunCmd(ctx context.Context) *cobra.Command {
	var trace bool
	cmd := &cobra.Command{
		Use:   "run FILE ENTRYPOINT [question]",
		Short: "Run a named entry point of a harness profile",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, harness, err := loadCLIProfile(args[0])
			if err != nil {
				return invalidInput(err)
			}
			entry, ok := p.Entrypoints[args[1]]
			if !ok {
				return invalidInput(fmt.Errorf("profile %s has no entry point %q", p.Name, args[1]))
			}
			question := strings.Join(args[2:], " ")
			if question == "" {
				question = readStdin()
			}
			if strings.TrimSpace(question) == "" {
				return invalidInput(fmt.Errorf("provide a question as an argument or on stdin"))
			}
			cf := persistentFlagVars
			if err := checkProfileModelFlags(cmd); err != nil {
				return err
			}
			a, resolved, cleanup, err := bindCLIProfile(ctx, cmd, p, harness, args[1], nil)
			if err != nil {
				return err
			}
			defer cleanup()
			tmpl := tui.TemplateByName("minimal")
			tmpl.ShowMarkers = false
			out := tui.ResolveOutputWriters(cf.isJSON(), tmpl, cmd.OutOrStdout(), cmd.ErrOrStderr())
			opts := agentRunOptions{identity: resolved.Digest, definition: p.Agents[entry.Agent].Ref, trace: trace, diagnostics: cmd.ErrOrStderr()}
			opts.event("profile_loaded", map[string]string{traceName: p.Name, "digest": resolved.Digest, "entrypoint": args[1]})
			if err := runAgentTurn(ctx, a, question, out, false, opts); err != nil {
				return reported(out, err)
			}
			if !cf.isJSON() {
				fmt.Fprintln(cmd.OutOrStdout())
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&trace, "trace", false, "Write profile, provider and tool events as JSON lines to stderr")
	return cmd
}

func loadCLIProfile(path string) (*definition.Profile, tools.HarnessOptions, error) {
	var harness tools.HarnessOptions
	raw, err := os.ReadFile(path) //nolint:gosec // the caller explicitly selects the profile file
	if err != nil {
		return nil, harness, err
	}
	p, err := definition.ParseProfile(raw, path)
	if err != nil {
		return nil, harness, err
	}
	dir := cleanPath(filepath.Dir(path))
	root := p.Policy.Workspace.Root
	if root == "" {
		root = "."
	}
	if !filepath.IsLocal(root) {
		return nil, harness, fmt.Errorf("profile %s: workspace root must be relative to the profile directory", path)
	}
	workspace := cleanPath(filepath.Join(dir, root))
	rel, err := filepath.Rel(dir, workspace)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, harness, fmt.Errorf("profile %s: workspace root leaves the profile directory", path)
	}
	info, err := os.Stat(workspace) //nolint:gosec // the canonical path is confined to the explicit profile directory
	if err != nil || !info.IsDir() {
		return nil, harness, fmt.Errorf("profile %s: workspace directory %q does not exist", path, workspace)
	}
	sandbox := tools.SandboxKind(p.Policy.Sandbox)
	switch sandbox {
	case "":
		sandbox = tools.SandboxSubprocess
	case tools.SandboxSubprocess, tools.SandboxDocker:
	default:
		return nil, harness, fmt.Errorf("profile %s: unknown sandbox %q", path, sandbox)
	}
	harness = tools.HarnessOptions{Root: workspace, SandboxKind: sandbox, Network: exec.NetworkDeny}
	return p, harness, nil
}

func resolveCLIProfile(p *definition.Profile, reg *definition.Registry, allServers map[string]mcp.ServerSpec) (*definition.ResolvedProfile, map[string]mcp.ServerSpec, error) {
	res, err := reg.ResolveProfile(p)
	if err != nil {
		return nil, nil, fmt.Errorf("profile %s: %w", p.Name, err)
	}
	servers := make(map[string]mcp.ServerSpec, len(p.Policy.MCP))
	for _, name := range p.Policy.MCP {
		server, ok := allServers[name]
		if !ok {
			return nil, nil, fmt.Errorf("profile %s: MCP server %q is not configured by the host", p.Name, name)
		}
		servers[name] = server
	}
	for _, alias := range slices.Sorted(maps.Keys(res.Agents)) {
		if err := bind.CheckMCPServers(res.Agents[alias].Definition, servers); err != nil {
			return nil, nil, fmt.Errorf("profile %s policy.mcp: %w", p.Name, err)
		}
	}
	return res, servers, nil
}

func printProfile(w io.Writer, p *definition.Profile, resolved *definition.ResolvedProfile, asJSON bool) error {
	agents := make(map[string]string, len(resolved.Agents))
	for alias, agent := range resolved.Agents {
		ref, _ := definition.ParseRef(p.Agents[alias].Ref) // checked when the profile resolved
		agents[alias] = ref.Name + "@" + agent.Version
	}
	if asJSON {
		return writeJSONTo(w, struct {
			Name        string                                  `json:"name"`
			Version     string                                  `json:"version"`
			Digest      string                                  `json:"digest"`
			Entrypoints map[string]definition.ProfileEntrypoint `json:"entrypoints"`
			Agents      map[string]string                       `json:"agents"`
			Links       []definition.ProfileLink                `json:"links,omitempty"`
		}{p.Name, p.Version, resolved.Digest, p.Entrypoints, agents, p.Links})
	}
	if _, err := fmt.Fprintf(w, "%s@%s %s\n", p.Name, p.Version, resolved.Digest); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(p.Entrypoints)) {
		if _, err := fmt.Fprintf(w, "  %s -> %s\n", name, agents[p.Entrypoints[name].Agent]); err != nil {
			return err
		}
	}
	for _, link := range p.Links {
		if _, err := fmt.Fprintf(w, "  %s delegates to %s (%s)\n", link.From, link.To, agents[link.To]); err != nil {
			return err
		}
	}
	return nil
}
