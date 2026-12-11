package main

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/skills"
	"github.com/urmzd/humagen-cli/internal/tui"
)

func TestWorkbenchCommands(t *testing.T) {
	ctx := context.Background()
	catalog, err := skills.NewCatalog(ctx, []skills.SkillSource{
		skills.NewFSSource("test", workbenchSkills, "workbench-skills"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if problems := catalog.Problems(); len(problems) > 0 {
		t.Fatalf("load bundled skills: %v", problems)
	}
	skillList, err := catalog.List(ctx, cliName)
	if err != nil {
		t.Fatal(err)
	}
	menu := terminalWorkbench{root: describeWorkbenchCommand(newRootCmd(ctx)), catalog: catalog, skills: skillList}

	for _, tt := range []struct {
		input string
		want  string
	}{
		{"/", "/evals "},
		{"/ag", "/agents "},
		{"/evals ", "/evals validate "},
		{"/evals run --dr", "/evals run --dry-run "},
		{"/knowledge graph ", "/knowledge graph neighbors "},
	} {
		if !slices.ContainsFunc(menu.suggest(tt.input), func(hint tui.CommandHint) bool {
			return hint.Input == tt.want
		}) {
			t.Errorf("%q did not suggest %q", tt.input, tt.want)
		}
	}

	guide, err := menu.resolve("/evals")
	if err != nil || !strings.Contains(guide.Output, "/evals validate PATH") || guide.Run != nil {
		t.Fatalf("guide = %+v, %v", guide, err)
	}
	ask, err := menu.resolve("/evals ask what's different?")
	if err != nil || !strings.Contains(ask.Prompt, "Use the evals skill. what's different?") || ask.Run != nil {
		t.Fatalf("ask = %+v, %v", ask, err)
	}
	command, err := menu.resolve(`/evals validate "path with spaces"`)
	if err != nil || command.Run == nil || command.Label != "evals validate" {
		t.Fatalf("command = %+v, %v", command, err)
	}
	handoff, err := menu.resolve("/approvals approve token")
	if err != nil || handoff.Terminal == nil {
		t.Fatalf("approval = %+v, %v", handoff, err)
	}
	protocol, err := menu.resolve("/acp")
	if err != nil || protocol.Run != nil || !strings.Contains(protocol.Output, "ACP client") {
		t.Fatalf("protocol = %+v, %v", protocol, err)
	}
	if _, err := menu.resolve("/evals typo"); err == nil {
		t.Error("unknown action resolved")
	}
}

func TestWorkbenchQuotingAndPipedHelp(t *testing.T) {
	got, err := splitCommand(`launch claude -- "a b" '$(version)' "" a\ b`)
	want := []string{"launch", "claude", "--", "a b", "$(version)", "", "a b"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %q, %v", got, err)
	}
	if _, err = splitCommand(`evals validate "unfinished`); err == nil {
		t.Error("unfinished quote accepted")
	}
	code, output := runCLI(t, "workbench")
	if code != 0 || !strings.Contains(output, "Available Commands:") {
		t.Fatalf("non-terminal workbench = %d, %q", code, output)
	}
}

func TestWorkbenchSelectsVersionedHarnessEntryPoints(t *testing.T) {
	ctx := context.Background()
	_, project := agentsSandbox(t)
	t.Chdir(project)
	dir := filepath.Join(project, "agents")
	writeFile(t, filepath.Join(dir, "coordinator.agent.md"), definitionFile("coordinator", "1.0.0", "", "Lead."))
	writeFile(t, filepath.Join(dir, "specialist.agent.md"), definitionFile("specialist", "1.0.0", "", "Review."))
	file := writeFile(t, filepath.Join(project, "review.humagen.yml"),
		strings.Replace(cliProfile, "  review: {agent: lead}", "  review: {agent: lead}\n  inspect: {agent: reviewer}", 1))

	catalog, err := skills.NewCatalog(ctx, []skills.SkillSource{
		skills.NewFSSource("test", workbenchSkills, "workbench-skills"),
	})
	if err != nil {
		t.Fatal(err)
	}

	cmd := newRootCmd(ctx)
	cmd.SetContext(ctx)
	if err := cmd.PersistentFlags().Set("agents-dir", dir); err != nil {
		t.Fatal(err)
	}
	var next workbenchProfile
	menu := terminalWorkbench{
		root: describeWorkbenchCommand(cmd), catalog: catalog, profiles: &workbenchProfiles{cmd: cmd},
		switchProfile: func(selection workbenchProfile) { next = selection },
	}
	for _, tc := range []struct{ input, completion string }{
		{"/profile r", "/profile review "},
		{"/profile review i", "/profile review inspect "},
		{"/profile init --ag", "/profile init --agent "},
	} {
		if !slices.ContainsFunc(menu.suggest(tc.input), func(hint tui.CommandHint) bool {
			return hint.Input == tc.completion
		}) {
			t.Errorf("%q did not suggest %q", tc.input, tc.completion)
		}
	}
	if _, err := menu.resolve("/profile review"); err == nil || !strings.Contains(err.Error(), "inspect, review") {
		t.Fatalf("expected entry point choices, got %v", err)
	}
	if _, err := menu.resolve("/profile review inspect"); err != nil {
		t.Fatal(err)
	}
	if cleanPath(next.path) != cleanPath(file) || next.digest == "" || next.label() != "review@0.1.0/inspect" {
		t.Fatalf("selected %+v", next)
	}
	writeFile(t, file, cliProfile)
	if _, _, err := menu.profiles.open(ctx, next); err == nil || !strings.Contains(err.Error(), "select it again") {
		t.Fatalf("expected a changed harness to require selection, got %v", err)
	}
	menu.active = next
	if command, err := menu.resolve("/profile guide"); err != nil || !strings.Contains(command.Output, "/profile init") {
		t.Fatalf("profile guide = %+v, %v", command, err)
	}
	if command, err := menu.resolve("/profile validate review.humagen.yml"); err != nil || command.Run == nil {
		t.Fatalf("profile validate = %+v, %v", command, err)
	}
	if _, err := menu.resolve("/profile default"); err != nil || next.path != "" {
		t.Fatalf("default profile = %+v, %v", next, err)
	}
}
