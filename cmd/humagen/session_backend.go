package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	humagenapi "github.com/urmzd/humagen/pkg/client"

	"github.com/urmzd/humagen-cli/internal/sessionui"
)

// sessionBackend is the terminal's view of a Humagen server, through the
// server's own client.
type sessionBackend struct {
	client *humagenapi.Client
	base   string
	// mu guards target, which adding the first agent changes.
	mu     sync.Mutex
	target sessionui.Target
	// workdir is the directory a local server's sessions work in: the
	// current directory, unless it is the root or the home directory.
	workdir string
	// tokenEnv names the variable that holds the server's token, "" for none.
	tokenEnv string
}

func newSessionBackend(ctx context.Context, sel selection) (*sessionBackend, error) {
	workspace, err := sel.client.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	b := &sessionBackend{
		client: sel.client,
		base:   strings.TrimRight(sel.target.URL, "/"),
		target: sessionui.Target{
			Context:   sel.name,
			Address:   sel.target.URL,
			Storage:   sel.status.Storage,
			Workspace: workspace,
			Local:     sel.name == "local",
		},
	}
	b.readReadiness(ctx)
	b.target.HostTools = b.target.Local && sel.status.HostWorkdirs
	b.tokenEnv = sel.target.TokenEnv
	if b.target.Local && sel.status.HostWorkdirs {
		b.workdir = localWorkdir()
		b.target.Workdir = b.workdir
	}
	return b, nil
}

// readReadiness notes whether the workspace's agents can answer, and what is
// missing. A server that does not say is taken to be ready.
func (b *sessionBackend) readReadiness(ctx context.Context) {
	me, err := b.client.Me(ctx)
	if err != nil {
		return
	}
	noAgent := !me.Ready.OK && me.Ready.Cause == "no_agents"
	if !me.Ready.OK && me.Ready.Cause == "no_provider" {
		// The server names the model first. The agent may be missing too.
		agents, err := b.Agents(ctx)
		noAgent = err == nil && len(agents) == 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.target.NotReady, b.target.NoModel, b.target.NoAgent = "", false, noAgent
	b.target.Project = me.PersonalProject
	if !me.Ready.OK {
		b.target.NotReady = notReadyWords(me.Ready.Cause, b.target.Local)
		b.target.NoModel = me.Ready.Cause == "no_provider"
	}
}

// notReadyWords says why agents cannot answer, by the server's cause, and
// what the person can do about it.
func notReadyWords(cause string, local bool) string {
	switch cause {
	case "no_provider":
		if local {
			return "No model yet. Set ANTHROPIC_API_KEY, OPENAI_API_KEY or GOOGLE_API_KEY, run humagen server stop, then humagen. Or add a key with /config, Model."
		}
		return "This workspace has no model yet. An admin can add one with /config, Model."
	case "no_agents":
		return "No agent yet. Type /agents to add the coordinator, or make your own in the console."
	case "key_unreadable":
		return "The model's key cannot be read. Check it with /config, Model."
	case "sandbox_down":
		if local {
			return "Agents answer, but their tools are off until Docker runs. Or have tools run on this machine, unprotected, with /config, Tools."
		}
		return "Agents answer, but this server's tools are off."
	}
	return ""
}

// localWorkdir is the current directory, which a local server's agents work
// in. The filesystem root and the home directory are too broad to hand to an
// agent, so there they work in the server's own sandbox only.
func localWorkdir() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	home, _ := os.UserHomeDir()
	if resolvedHome, err := filepath.EvalSymlinks(home); err == nil {
		home = resolvedHome
	}
	if dir == filepath.Dir(dir) || dir == home {
		return ""
	}
	return dir
}

func (b *sessionBackend) Target() sessionui.Target {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.target
}

// Platform roles take no work from people, so the terminal does not offer
// them as agents to talk to. Servers name them by job or, since jobs became
// coordinator and specialist, by the agent's own name.
var (
	platformJobs   = map[string]bool{"approval": true, "housekeeper": true, "skill_runner": true}
	platformAgents = map[string]bool{"approver": true, "housekeeper": true, "skill-runner": true}
)

func (b *sessionBackend) Agents(ctx context.Context) ([]sessionui.Agent, error) {
	agents, err := b.client.Agents(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sessionui.Agent, 0, len(agents))
	for _, a := range agents {
		if platformJobs[a.Job] || (a.Builtin && platformAgents[a.Spec.Name]) {
			continue
		}
		display := ""
		if a.Look != nil {
			display = a.Look.DisplayName
		}
		model := a.Spec.Model
		if a.Spec.Provider != "" && model != "" {
			model = a.Spec.Provider + "/" + model
		}
		out = append(out, sessionui.Agent{Model: model, Name: a.Spec.Name, Display: display, Description: a.Spec.Description, Coordinator: a.Job == "coordinator"})
	}
	return out, nil
}

func (b *sessionBackend) Skills(ctx context.Context, project string) ([]sessionui.Skill, error) {
	skills, err := b.client.Skills(ctx, project)
	var refused *humagenapi.StatusError
	if errors.As(err, &refused) && refused.Code == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]sessionui.Skill, 0, len(skills))
	for _, s := range skills {
		out = append(out, sessionui.Skill{Name: s.Name, Description: s.Description, Hint: s.ArgumentHint})
	}
	return out, nil
}

func (b *sessionBackend) Hues(ctx context.Context, names ...string) (map[string]float64, error) {
	if len(names) == 0 {
		return map[string]float64{}, nil
	}
	marks, err := b.client.AgentMarks(ctx, names...)
	return marks.Hues, err
}

func (b *sessionBackend) Sessions(ctx context.Context, limit int) ([]sessionui.Summary, error) {
	page, err := b.client.Sessions(ctx, humagenapi.SessionQuery{Roots: true, Mine: true, Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]sessionui.Summary, 0, len(page.Sessions))
	for _, s := range page.Sessions {
		out = append(out, serverSummary(s))
	}
	return out, nil
}

func (b *sessionBackend) Create(ctx context.Context, n sessionui.NewSession) (sessionui.Session, error) {
	in := humagenapi.SessionInput{Text: skillAlias(n.Text), Agent: n.Agent, Workdir: b.workdir}
	if n.NoFolder {
		in.Workdir = ""
	}
	v, err := b.client.CreateSession(ctx, in)
	return serverSession(v), noSkill(err, n.Text)
}

func (b *sessionBackend) Open(ctx context.Context, id string) (sessionui.Session, error) {
	v, err := b.client.Session(ctx, id, humagenapi.SessionRead{})
	return serverSession(v), err
}

func (b *sessionBackend) Send(ctx context.Context, id, text, agent string) (sessionui.Session, error) {
	v, err := b.client.Send(ctx, id, humagenapi.MessageInput{Text: skillAlias(text), Agent: agent})
	return serverSession(v), noSkill(err, text)
}

// skillAlias writes the skill a message starts with as the server's $<name>.
// The server reads /<name> too, but takes one it does not know for plain
// text, so a mistyped skill would go to the agent without its instructions.
// It refuses an unknown $<name> before anything is posted.
func skillAlias(text string) string {
	if _, ok := sessionui.NamesSkill(text); !ok {
		return text
	}
	return "$" + strings.TrimPrefix(strings.TrimSpace(text), "/")
}

// noSkill says that the skill a message starts with is not there, when that
// is why the server refused the message.
func noSkill(err error, text string) error {
	name, ok := sessionui.NamesSkill(text)
	var refused *humagenapi.StatusError
	if !ok || !errors.As(err, &refused) || refused.Code != http.StatusBadRequest {
		return err
	}
	// Servers name an unknown skill as they name an unknown agent, so a
	// message that also tags @<name> keeps the server's words.
	unknown := strings.Contains(refused.Status, "there is no skill called "+name) ||
		strings.Contains(refused.Status, "No agent or person named @"+name) && !strings.Contains(text, "@"+name)
	if !unknown {
		return err
	}
	return errors.New("No skill called /" + name + " here.")
}

func (b *sessionBackend) Compact(ctx context.Context, id string) (bool, error) {
	asked, err := b.client.Compact(ctx, id)
	// A conflict is the server's answer, not a failure: its words, without
	// the status they came with.
	var refused *humagenapi.StatusError
	if errors.As(err, &refused) && refused.Code == http.StatusConflict {
		if _, words, ok := strings.Cut(refused.Status, ": "); ok && words != "" {
			return false, errors.New(strings.ToUpper(words[:1]) + words[1:] + ".")
		}
	}
	return asked.Status == "working", err
}

func (b *sessionBackend) Stop(ctx context.Context, id string) error {
	return b.client.Stop(ctx, id, true)
}

func (b *sessionBackend) Answer(ctx context.Context, run, question string, a sessionui.Answer) error {
	return b.client.Answer(ctx, run, question, humagenapi.Answer{Action: a.Action, Choice: a.Choice, Text: a.Text})
}

func (b *sessionBackend) SetApproval(ctx context.Context, id string, auto bool) error {
	mode := "ask"
	if auto {
		mode = "auto"
	}
	return b.client.SetApproval(ctx, id, mode)
}

func (b *sessionBackend) ConsoleURL(id string) string {
	if id == "" {
		return b.client.Console(false)
	}
	return b.base + "/sessions/" + id
}

// corePackage is the built-in agents for everyday work, by the name every
// server knows them under.
const corePackage = "core"

// InstallAgents adds built-in agents with the server's own command, which is
// their client: pkg/client does not have one. A workspace with no agent gets
// the coordinator and the agents recommended with it. One that has its
// coordinator gets those for everyday work.
func (b *sessionBackend) InstallAgents(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if !b.Target().NoAgent {
		_, err := b.serverCommand(ctx, "store", "install", corePackage)
		return err
	}
	names, err := b.firstAgents(ctx)
	if err != nil {
		return err
	}
	if _, err := b.serverCommand(ctx, append([]string{"builtin", "install"}, names...)...); err != nil {
		return err
	}
	b.readReadiness(ctx)
	return nil
}

// firstAgents names the built-in coordinator and the agents recommended with
// it, as the server lists them.
func (b *sessionBackend) firstAgents(ctx context.Context) ([]string, error) {
	out, err := b.serverCommand(ctx, "builtin", "list", "--json")
	if err != nil {
		return nil, err
	}
	var listed struct {
		Packages []struct {
			Agents []struct{ Name, Part string }
		}
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		return nil, fmt.Errorf("could not read the built-in agents: %w", err)
	}
	var names []string
	for _, p := range listed.Packages {
		for _, a := range p.Agents {
			if a.Part == "coordinator" || a.Part == "recommended" {
				names = append(names, a.Name)
			}
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("this server has no built-in agents; make one at %s", b.ConsolePage("/agents/new"))
	}
	return names, nil
}

// serverCommand runs one of humagenctl's commands on this context's server.
func (b *sessionBackend) serverCommand(ctx context.Context, args ...string) ([]byte, error) {
	binary, err := exec.LookPath(serverBinary)
	if err != nil {
		return nil, fmt.Errorf("%s is not installed here; add agents at %s", serverBinary, b.ConsolePage("/agent-store"))
	}
	token := ""
	if b.tokenEnv != "" {
		token = "env:" + b.tokenEnv
	}
	args = append(args, "--server", b.base, "--token="+token)
	var said bytes.Buffer
	cmd := exec.CommandContext(ctx, binary, args...) //nolint:gosec // fixed executable name and the context's own address
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		words := strings.TrimSpace(said.String())
		if words == "" {
			words = err.Error()
		}
		return nil, fmt.Errorf("could not add agents: %s", words)
	}
	return out, nil
}

// SetHostTools chooses where the local server runs agents' tools from its
// next start.
func (b *sessionBackend) SetHostTools(host bool) error {
	if !b.target.Local {
		return errors.New("a hosted server chooses where its tools run")
	}
	return saveHostTools(humagenHome(os.Getenv), host)
}

func (b *sessionBackend) ConsolePage(path string) string { return b.base + path }

func (b *sessionBackend) Watch(ctx context.Context, id, lastEventID string) (sessionui.Stream, error) {
	s, err := b.client.Watch(ctx, id, lastEventID)
	if err != nil {
		return nil, err
	}
	return sessionStream{s}, nil
}

// sessionStream reads the server's session events as the terminal's.
type sessionStream struct{ s *humagenapi.SessionStream }

func (s sessionStream) Close() error { return s.s.Close() }

func (s sessionStream) Next() (sessionui.Event, error) {
	for {
		e, err := s.s.Next()
		if err != nil {
			return sessionui.Event{}, err
		}
		out := sessionui.Event{Kind: e.Kind, ID: e.ID}
		switch e.Kind {
		case "session", "session-reset":
			if e.View == nil {
				continue
			}
			v := serverSession(*e.View)
			out.Session = &v
		case "run":
			var run struct {
				Session string          `json:"session"`
				Type    string          `json:"type"`
				Run     string          `json:"run"`
				Agent   string          `json:"agent"`
				Data    json.RawMessage `json:"data"`
			}
			if json.Unmarshal(e.Run, &run) != nil || run.Run == "" {
				continue
			}
			out.Run = &sessionui.RunEvent{Run: run.Run, Agent: run.Agent, Session: run.Session, Type: run.Type, Data: run.Data}
		default:
			continue
		}
		return out, nil
	}
}

func serverSummary(s humagenapi.SessionSummary) sessionui.Summary {
	title := s.Title
	if title == "" {
		title = s.Conversation.Title
	}
	return sessionui.Summary{ID: s.ID, Agent: s.Agent, Title: title, Status: s.Status, UpdatedAt: s.UpdatedAt, WaitingOnYou: s.Conversation.WaitingOnYou}
}

func serverSession(v humagenapi.SessionView) sessionui.Session {
	out := sessionui.Session{Summary: serverSummary(v.SessionSummary), Project: v.Project}
	if a := v.Thread.Approval; a != nil && a.Mode == "auto" {
		out.AutoApproval = true
	}
	if u := v.Usage; u != nil {
		out.Usage = sessionui.Usage{
			InputTokens:  int64(u.Total.PromptTokens),
			OutputTokens: int64(u.Total.CompletionTokens),
		}
		if u.Total.Cost != nil {
			out.Usage.CostMicroUSD = u.Total.Cost.Micros
		}
		if u.Context != nil {
			out.Usage.ContextTokens, out.Usage.ContextWindow = int64(u.Context.Tokens), int64(u.Context.Window)
		}
	}
	for _, c := range v.Children {
		out.Children = append(out.Children, serverSummary(c))
	}
	for _, m := range v.Messages {
		out.Messages = append(out.Messages, serverMessage(m))
	}
	return out
}

func serverMessage(m humagenapi.SessionMessage) sessionui.Message {
	out := sessionui.Message{
		ID:     m.ID,
		Author: sessionui.Author{Kind: m.Author.Kind, Name: m.Author.Name, Display: m.Author.Display},
		Status: m.Status,
		At:     m.At,
	}
	var text []string
	for _, p := range m.Parts {
		if p.Type == "text" && strings.TrimSpace(p.Text) != "" {
			text = append(text, p.Text)
		}
	}
	out.Text = strings.Join(text, "\n\n")
	if out.Author.Kind != "agent" {
		out.Text = sessionui.SkillShown(out.Text)
	}
	if r := m.Run; r != nil {
		out.Run = r.ID
		out.Error = r.Error
		yours := m.Ask == nil || m.Ask.Yours
		for _, q := range r.Waits() {
			uq := sessionui.Question{ID: q.ID, Kind: q.Kind, Agent: q.Agent, Prompt: q.Prompt, Options: q.Options, Yours: yours}
			if q.Tool != nil {
				uq.Tool = &sessionui.QuestionTool{Name: q.Tool.Name, Arguments: q.Tool.Arguments}
			}
			out.Questions = append(out.Questions, uq)
		}
	}
	return out
}
