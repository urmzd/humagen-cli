package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/urmzd/humagen-cli/internal/tui"
	"github.com/urmzd/humagen-sdk/agent"
	"github.com/urmzd/humagen-sdk/agent/definition"
)

type workbenchProfile struct {
	path, name, version, entrypoint, digest, workspace string
}

func (p workbenchProfile) label() string {
	if p.path == "" {
		return "default"
	}
	return p.name + "@" + p.version + "/" + p.entrypoint
}

func (p workbenchProfile) title() string { return "Humagen · " + p.label() }

type workbenchProfiles struct{ cmd *cobra.Command }

func (w workbenchProfiles) selectProfile(path, entrypoint string) (workbenchProfile, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return workbenchProfile{}, err
	}
	p, harness, err := loadCLIProfile(path)
	if err != nil {
		return workbenchProfile{}, err
	}
	if entrypoint == "" && len(p.Entrypoints) == 1 {
		for name := range p.Entrypoints {
			entrypoint = name
		}
	}
	if _, ok := p.Entrypoints[entrypoint]; !ok {
		names := strings.Join(slices.Sorted(maps.Keys(p.Entrypoints)), ", ")
		return workbenchProfile{}, fmt.Errorf("choose an entry point for %s: %s", p.Name, names)
	}
	if err := checkProfileModelFlags(w.cmd); err != nil {
		return workbenchProfile{}, err
	}
	reg, _, err := loadAgents(w.cmd.Context(), persistentFlagVars)
	if err != nil {
		return workbenchProfile{}, err
	}
	servers, err := configuredMCPServers()
	if err != nil {
		return workbenchProfile{}, err
	}
	resolved, _, err := resolveCLIProfile(p, reg, servers)
	if err != nil {
		return workbenchProfile{}, err
	}
	return workbenchProfile{
		path: path, name: p.Name, version: p.Version, entrypoint: entrypoint,
		digest: resolved.Digest, workspace: harness.Root,
	}, nil
}

func (w workbenchProfiles) open(ctx context.Context, selection workbenchProfile) (*agent.Agent, func(), error) {
	p, harness, err := loadCLIProfile(selection.path)
	if err != nil {
		return nil, nil, err
	}
	a, _, closeAgent, err := bindCLIProfile(ctx, w.cmd, p, harness, selection.entrypoint, func(resolved *definition.ResolvedProfile) error {
		if resolved.Digest != selection.digest || harness.Root != selection.workspace {
			return fmt.Errorf("profile %s changed; select it again with /profile", selection.name)
		}
		return nil
	})
	return a, closeAgent, err
}

func (w *terminalWorkbench) resolveProfile(args []string) (tui.CommandAction, error) {
	action := tui.CommandAction{Label: "profile"}
	if len(args) == 0 {
		var output strings.Builder
		fmt.Fprintf(&output, "Active profile: %s\n", w.active.label())
		names := localProfileNames()
		if len(names) > 0 {
			fmt.Fprintf(&output, "Available: %s\n", strings.Join(names, ", "))
		}
		output.WriteString("Type /profile NAME [ENTRYPOINT] to switch, or /profile guide to manage profiles.")
		action.Output = output.String()
		return action, nil
	}
	if len(args) == 1 && args[0] == "guide" {
		skill, err := w.catalog.Load(w.profiles.cmd.Context(), cliName, "profile")
		if err != nil {
			return action, err
		}
		action.Label, action.Output = "profile guide", skill.Body
		return action, nil
	}
	if len(args) > 2 || args[0] == "default" && len(args) > 1 {
		return action, fmt.Errorf("usage: /profile NAME [ENTRYPOINT]")
	}
	var next workbenchProfile
	if args[0] != "default" {
		var entrypoint string
		if len(args) == 2 {
			entrypoint = args[1]
		}
		var err error
		next, err = w.profiles.selectProfile(profilePath(args[0]), entrypoint)
		if err != nil {
			return action, err
		}
	}
	if next == w.active {
		action.Output = "Active profile: " + next.label()
		return action, nil
	}
	w.switchProfile(next)
	return action, nil
}

func (w *terminalWorkbench) suggestProfiles(node *workbenchCommand, args []string, prefix string) []tui.CommandHint {
	var hints []tui.CommandHint
	add := func(base, value, description string) {
		if strings.HasPrefix(value, prefix) {
			hints = append(hints, tui.CommandHint{
				Input: base + quoteProfileArg(value) + " ", Label: value, Description: description,
			})
		}
	}
	switch len(args) {
	case 0:
		for _, name := range localProfileNames() {
			add("/profile ", name, "Switch harness")
		}
		add("/profile ", "default", "Workbench assistant")
		add("/profile ", "guide", "Create and manage profiles")
		for _, child := range node.children {
			add("/profile ", child.name, child.description)
		}
	case 1:
		if args[0] == "default" || args[0] == "guide" || args[0] == "ask" {
			break
		}
		path := profilePath(args[0])
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			break
		}
		p, _, err := loadCLIProfile(path)
		if err == nil {
			for _, name := range slices.Sorted(maps.Keys(p.Entrypoints)) {
				add("/profile "+quoteProfileArg(args[0])+" ", name, "Start "+p.Entrypoints[name].Agent)
			}
		}
	}
	return hints
}

func localProfileNames() []string {
	files, err := os.ReadDir(".")
	if err != nil {
		return nil
	}
	var names []string
	for _, file := range files {
		name, ok := strings.CutSuffix(file.Name(), definition.ProfileSuffix)
		if !ok || !file.Type().IsRegular() || strings.ContainsFunc(name, unicode.IsControl) {
			continue
		}
		switch name {
		case "ask", "default", "guide", "init", "run", "validate":
			name = "./" + file.Name()
		}
		names = append(names, name)
	}
	return names
}

func profilePath(name string) string {
	if strings.HasSuffix(name, definition.ProfileSuffix) {
		return name
	}
	return name + definition.ProfileSuffix
}

func quoteProfileArg(value string) string {
	if strings.ContainsAny(value, " \t\r\n\\\"'") {
		return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
	}
	return value
}
