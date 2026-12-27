package sessionui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// fakeServer is an in-memory Backend that records what the terminal asked.
type fakeServer struct {
	mu        sync.Mutex
	target    Target
	agents    []Agent
	sessions  map[string]Session
	created   []string
	sent      []string
	stopped   []string
	answers   []Answer
	noFolder  []bool
	auto      map[string]bool
	refuse    error
	added     int
	compacted []string
	host      []bool
	// skills are each project's, and asked the projects they were read for.
	skills map[string][]Skill
	asked  []string
}

func newFakeServer() *fakeServer {
	return &fakeServer{
		target:   Target{Context: "local", Address: "http://127.0.0.1:8080", Storage: "postgres", Workspace: "Acme", Local: true},
		agents:   []Agent{{Name: "humagen", Display: "Humagen", Coordinator: true}, {Name: "researcher", Display: "Researcher", Description: "Finds sources."}},
		sessions: map[string]Session{},
		auto:     map[string]bool{},
	}
}

func (f *fakeServer) Target() Target { return f.target }
func (f *fakeServer) Agents(context.Context) ([]Agent, error) {
	return f.agents, nil
}

func (f *fakeServer) Skills(_ context.Context, project string) ([]Skill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, project)
	return f.skills[project], f.refuse
}

func (f *fakeServer) Hues(_ context.Context, names ...string) (map[string]float64, error) {
	out := map[string]float64{}
	for i, n := range names {
		out[n] = float64(40 * i)
	}
	return out, nil
}

func (f *fakeServer) Sessions(_ context.Context, limit int) ([]Summary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Summary
	for _, s := range f.sessions {
		out = append(out, s.Summary)
	}
	return out[:min(limit, len(out))], nil
}

func (f *fakeServer) Create(_ context.Context, n NewSession) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != nil {
		return Session{}, f.refuse
	}
	text := n.Text
	f.created = append(f.created, n.Agent+":"+text)
	f.noFolder = append(f.noFolder, n.NoFolder)
	s := Session{Summary: Summary{ID: "s1", Agent: "humagen", Status: statusWorking}}
	s.Messages = []Message{
		{ID: "m1", Author: Author{Kind: "person", Name: "ada"}, Status: statusDone, Text: text},
		{ID: "r1", Run: "r1", Author: Author{Kind: "agent", Name: "humagen", Display: "Humagen"}, Status: statusWorking},
	}
	f.sessions[s.ID] = s
	return s, nil
}

func (f *fakeServer) Open(_ context.Context, id string) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sessions[id], nil
}

func (f *fakeServer) Send(_ context.Context, id, text, _ string) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, text)
	return f.sessions[id], nil
}

func (f *fakeServer) Watch(context.Context, string, string) (Stream, error) {
	return emptyStream{}, nil
}

func (f *fakeServer) Stop(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	return nil
}

func (f *fakeServer) Answer(_ context.Context, _, _ string, a Answer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, a)
	return nil
}

func (f *fakeServer) SetApproval(_ context.Context, id string, auto bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auto[id] = auto
	return nil
}

func (f *fakeServer) ConsoleURL(id string) string { return f.target.Address + "/sessions/" + id }

func (f *fakeServer) Compact(_ context.Context, id string) (bool, error) {
	if f.refuse != nil {
		return false, f.refuse
	}
	f.compacted = append(f.compacted, id)
	return f.sessions[id].Status == statusWorking, nil
}

func (f *fakeServer) InstallAgents(context.Context) error {
	f.added++
	f.agents = append(f.agents, Agent{Name: "researcher"})
	return nil
}

func (f *fakeServer) SetHostTools(host bool) error {
	f.host = append(f.host, host)
	return nil
}

func (f *fakeServer) ConsolePage(path string) string { return f.target.Address + path }

type emptyStream struct{}

func (emptyStream) Next() (Event, error) { return Event{}, io.EOF }
func (emptyStream) Close() error         { return nil }

func run(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command")
	}
	msg := cmd()
	// Update adds the next frame of the working mark to what a key does.
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if m := c(); m != nil && m != tea.Msg(tickMsg{}) {
				return m
			}
		}
	}
	return msg
}

func testModel(f *fakeServer) *model {
	m := newModel(context.Background(), Options{Backend: f, Now: func() time.Time { return time.Unix(0, 0) }})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func typeText(m *model, s string) {
	for _, r := range s {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func agentMessage(id, status, text string) Message {
	return Message{ID: id, Run: id, Author: Author{Kind: "agent", Name: "humagen", Display: "Humagen"}, Status: status, Text: text}
}

func TestTranscriptPrintsFinishedMessagesInOrder(t *testing.T) {
	tr := newTranscript(time.Now)
	s := Session{Summary: Summary{ID: "s"}, Messages: []Message{
		{ID: "p1", Author: Author{Kind: "person"}, Status: statusDone, Text: "hi"},
		agentMessage("r1", statusWorking, ""),
		{ID: "p2", Author: Author{Kind: "person"}, Status: statusDone, Text: "and also"},
	}}
	got := tr.apply(Event{Kind: "session", Session: &s})
	if len(got) != 1 || got[0].ID != "p1" {
		t.Fatalf("printed %+v, want only p1: a message waits for the run before it", got)
	}
	s.Messages[1].Status = statusDone
	got = tr.apply(Event{Kind: "session", Session: &s})
	if len(got) != 2 || got[0].ID != "r1" || got[1].ID != "p2" {
		t.Fatalf("printed %+v, want r1 then p2", got)
	}
	if again := tr.apply(Event{Kind: "session", Session: &s}); len(again) != 0 {
		t.Fatalf("printed %d messages twice", len(again))
	}
}

func TestTranscriptKeepsStreamedToolCallsWithTheAnswer(t *testing.T) {
	tr := newTranscript(time.Now)
	s := Session{Summary: Summary{ID: "s"}, Messages: []Message{agentMessage("r1", statusWorking, "")}}
	tr.apply(Event{Kind: "session", Session: &s})
	for _, e := range []RunEvent{
		{Run: "r1", Session: "s", Type: eventToolCall, Data: json.RawMessage(`{"id":"c1","name":"web_search","phase":"executing","arguments":{"query":"humagen pricing"}}`)},
		{Run: "r1", Session: "s", Type: eventToolDone, Data: json.RawMessage(`{"id":"c1"}`)},
		{Run: "r1", Session: "s", Type: eventText, Data: json.RawMessage(`{"text":"Here is "}`)},
		{Run: "r1", Session: "s", Type: eventText, Data: json.RawMessage(`{"text":"the answer."}`)},
		{Run: "r1", Session: "s", Type: eventText, Data: json.RawMessage(`{"text":"inner","parent":["c9"]}`)},
	} {
		tr.apply(Event{Kind: "run", Run: &e})
	}
	live := tr.live["r1"]
	if got := live.text.String(); got != "Here is the answer." {
		t.Fatalf("live text %q: text inside a tool call must not join the answer", got)
	}
	if len(live.tools) != 1 || live.tools[0].args != "humagen pricing" || live.tools[0].state != toolDone {
		t.Fatalf("tools %+v", live.tools[0])
	}
	s.Messages[0] = agentMessage("r1", statusDone, "Here is the answer.")
	got := tr.apply(Event{Kind: "session", Session: &s})
	if len(got) != 1 || len(got[0].tools) != 1 {
		t.Fatalf("printed %+v, want the answer with its tool call", got)
	}
	p := &painter{width: 80, hues: map[string]float64{}, lead: "humagen"}
	out := ansi.Strip(p.finished(got[0], false))
	if !strings.Contains(out, "Ran a search") || !strings.Contains(out, "answer") {
		t.Fatalf("finished message lacks its work line or its answer:\n%s", out)
	}
	if strings.Contains(out, "Humagen") {
		t.Fatalf("the main agent speaks with its name:\n%s", out)
	}
	if out = ansi.Strip(p.finished(got[0], true)); !strings.Contains(out, "humagen pricing") {
		t.Fatalf("opened work lacks the step:\n%s", out)
	}
	p.lead = "researcher"
	if out = ansi.Strip(p.finished(got[0], false)); !strings.Contains(out, "⠶ Humagen") {
		t.Fatalf("an agent that is not the main one has no name:\n%s", out)
	}
}

func TestSubmitCreatesASessionThenPostsToIt(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	m.nextAgent = "researcher"
	m.Update(run(t, m.submit("find the pricing page")))
	if m.sessionID != "s1" || len(f.created) != 1 || f.created[0] != "researcher:find the pricing page" {
		t.Fatalf("session %q created %v", m.sessionID, f.created)
	}
	m.Update(run(t, m.submit("thanks")))
	if len(f.sent) != 1 || f.sent[0] != "thanks" {
		t.Fatalf("sent %v", f.sent)
	}
}

func TestApprovalIsAnsweredWithOneKey(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	msg := agentMessage("r1", statusWaiting, "")
	msg.Questions = []Question{{ID: "q1", Kind: "approval", Yours: true, Tool: &QuestionTool{Name: "github_create_pr", Arguments: json.RawMessage(`{"title":"Fix login"}`)}}}
	s := Session{Summary: Summary{ID: "s1", Status: statusWaiting}, Messages: []Message{msg}}
	m.Update(openedMsg{session: s})
	view := ansi.Strip(m.View())
	for _, want := range []string{"Humagen asks to run github_create_pr", "Fix login", "n Decline", "y Approve"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	run(t, cmd)
	if len(f.answers) != 1 || f.answers[0].Action != "approve" {
		t.Fatalf("answers %+v", f.answers)
	}
	if m.input.Value() != "" {
		t.Fatalf("the y key reached the input: %q", m.input.Value())
	}
}

func TestEscStopsRunningWork(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	m.Update(openedMsg{session: Session{Summary: Summary{ID: "s1", Status: statusWorking}, Messages: []Message{agentMessage("r1", statusWorking, "")}}})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	run(t, cmd)
	if len(f.stopped) != 1 || f.stopped[0] != "s1" {
		t.Fatalf("stopped %v", f.stopped)
	}
}

func TestSlashOpensTheCommandMenu(t *testing.T) {
	m := testModel(newFakeServer())
	typeText(m, "/se")
	if m.menu.kind != menuCommands || len(m.menu.items) != 1 || m.menu.items[0].value != "/sessions" {
		t.Fatalf("menu %+v", m.menu)
	}
}

// send types a line and presses enter, then delivers what the server said.
func send(t *testing.T, m *model, line string) {
	t.Helper()
	typeText(m, line)
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		m.Update(run(t, cmd))
	}
}

func TestASlashSkillGoesToTheServer(t *testing.T) {
	for _, line := range []string{"/review the launch", "/review", "/compare-sources, then pick one", "/var/log/app.log says what?"} {
		f := newFakeServer()
		m := testModel(f)
		send(t, m, line)
		if len(f.created) != 1 || f.created[0] != ":"+line {
			t.Errorf("%q: created %v, notice %q", line, f.created, m.notice)
		}
		send(t, m, line)
		if len(f.sent) != 1 || f.sent[0] != line {
			t.Errorf("%q: sent %v, notice %q", line, f.sent, m.notice)
		}
	}
}

// labels are what the open menu lists.
func labels(m *model) string {
	var out []string
	for _, it := range m.menu.items {
		out = append(out, it.label)
	}
	return strings.Join(out, " ")
}

// withSkills is a terminal that has read its server's skills.
func withSkills(f *fakeServer) *model {
	f.skills = map[string][]Skill{"": {
		{Name: "draft-plan", Description: "Writes a plan\n  with owners and dates.", Hint: "[topic]"},
		{Name: "draft", Description: "Writes a first draft."},
		{Name: "stop", Description: "A skill with a command's name."},
	}}
	m := testModel(f)
	m.Update(m.readSkills()())
	return m
}

func TestTheSlashMenuListsSkillsAfterCommands(t *testing.T) {
	m := withSkills(newFakeServer())
	typeText(m, "/")
	if len(m.menu.items) != len(commands)+2 || !strings.HasSuffix(labels(m), "/quit /draft-plan /draft") {
		t.Fatalf("menu %s", labels(m))
	}
	if view := ansi.Strip(m.menu.view(100)); !strings.HasSuffix(view, "\n  2 more commands, 2 skills") {
		t.Fatalf("a person who types only a slash is not told of the skills:\n%s", view)
	}
	press(m, tea.KeyUp)
	if view := ansi.Strip(m.menu.view(100)); !strings.HasSuffix(view, "› /draft       Writes a first draft") || !strings.Contains(view, "/draft-plan  Writes a plan with owners and dates\n") {
		t.Fatalf("the end of the menu:\n%s", view)
	}
	press(m, tea.KeyUp)
	if view := ansi.Strip(m.menu.view(100)); !strings.HasSuffix(view, "\n  1 more skill") {
		t.Fatalf("one skill below:\n%s", view)
	}
}

func TestAPickedSkillWaitsForWhatItIsFor(t *testing.T) {
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyTab} {
		f := newFakeServer()
		m := withSkills(f)
		typeText(m, "/dr")
		press(m, key)
		if m.input.Value() != "/draft-plan " || m.menu.open() || len(f.created) != 0 {
			t.Fatalf("input %q, menu %s, created %v", m.input.Value(), labels(m), f.created)
		}
		if view := ansi.Strip(m.View()); !strings.HasSuffix(view, "\n  Takes: [topic]") {
			t.Fatalf("the skill does not say what it takes:\n%s", view)
		}
		typeText(m, "t")
		if view := ansi.Strip(m.View()); strings.Contains(view, "Takes:") {
			t.Fatalf("still says what the skill takes:\n%s", view)
		}
		press(m, tea.KeyBackspace)
		send(t, m, "the launch")
		if len(f.created) != 1 || f.created[0] != ":/draft-plan the launch" {
			t.Fatalf("created %v", f.created)
		}
	}
}

func TestASkillTypedInFullIsSent(t *testing.T) {
	f := newFakeServer()
	m := withSkills(f)
	send(t, m, "/draft")
	if len(f.created) != 1 || f.created[0] != ":/draft" || m.menu.open() {
		t.Fatalf("created %v, input %q", f.created, m.input.Value())
	}
}

func TestTheOpenMenuGetsSkillsAddedSince(t *testing.T) {
	f := newFakeServer()
	m := withSkills(f)
	f.skills[""] = append([]Skill{{Name: "cite", Description: "Checks sources."}}, f.skills[""]...)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	press(m, tea.KeyUp)
	if it, _ := m.menu.selected(); it.value != "/draft" {
		t.Fatalf("selected %+v", it)
	}
	for _, c := range cmd().(tea.BatchMsg) {
		if c != nil {
			if reply, ok := c().(serverReply); ok {
				m.Update(reply)
			}
		}
	}
	if it, _ := m.menu.selected(); it.value != "/draft" || !strings.Contains(labels(m), "/quit /cite /draft-plan") {
		t.Fatalf("selected %+v of %s", it, labels(m))
	}
	n := len(f.asked)
	typeText(m, "d")
	if len(f.asked) != n {
		t.Fatal("every letter read the skills again")
	}
}

func TestSkillsAreThoseOfTheSessionsProject(t *testing.T) {
	f := newFakeServer()
	m := withSkills(f)
	f.target.Project = "personal-ada"
	m.Update(m.readSkills()())
	if f.asked[len(f.asked)-1] != "personal-ada" {
		t.Fatalf("a new session's skills were read for %q", f.asked)
	}
	f.skills["team"] = []Skill{{Name: "standup"}}
	late := m.readSkills()()
	m.show(Session{Summary: Summary{ID: "s9"}, Project: "team"})
	m.Update(late)
	typeText(m, "/")
	if strings.Contains(labels(m), "/draft") {
		t.Fatalf("another project's skills: %s", labels(m))
	}
	m.Update(m.readSkills()())
	if !strings.HasSuffix(labels(m), "/quit /standup") || f.asked[len(f.asked)-1] != "team" {
		t.Fatalf("menu %s, asked %q", labels(m), f.asked)
	}
}

func TestAMenuWithoutSkillsStillHasCommands(t *testing.T) {
	f := newFakeServer()
	f.refuse = errors.New("the server is away")
	m := testModel(f)
	m.Update(m.readSkills()())
	typeText(m, "/")
	if len(m.menu.items) != len(commands) || m.notice != "Could not list skills: the server is away" {
		t.Fatalf("menu %s, notice %q", labels(m), m.notice)
	}
}

func TestALongSkillNameLeavesRoomForTheOthers(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	long := "/" + strings.Repeat("a-", 30) + "a"
	m.menu = menu{kind: menuCommands, items: []menuItem{{label: "/new", does: "Start a new session"}, {label: long, does: "Does much", skill: true}}}
	for _, width := range []int{40, 52, 100} {
		view := ansi.Strip(m.menu.view(width))
		if !strings.Contains(view, "/new  Start a new session") {
			t.Errorf("width %d:\n%s", width, view)
		}
		for _, row := range strings.Split(view, "\n") {
			if ansi.StringWidth(row) > width {
				t.Errorf("width %d: a row of %d", width, ansi.StringWidth(row))
			}
		}
	}
}

func TestTheTerminalsCommandsWinOverASkill(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	send(t, m, "/stop now")
	if len(f.created) != 0 || m.notice != "Nothing is running." {
		t.Fatalf("created %v, notice %q", f.created, m.notice)
	}
}

func TestALineTheTerminalCannotReadStaysInTheInput(t *testing.T) {
	for _, line := range []string{"/Review the launch", "/repo:deploy staging"} {
		f := newFakeServer()
		m := testModel(f)
		send(t, m, line)
		if len(f.created) != 0 || m.input.Value() != line || !strings.Contains(m.notice, "Unknown command "+firstWord(line)+".") {
			t.Fatalf("created %v, input %q, notice %q", f.created, m.input.Value(), m.notice)
		}
	}
}

func TestARefusedSkillGoesBackInTheInput(t *testing.T) {
	f := newFakeServer()
	f.refuse = errors.New("No skill called /reveiw here.")
	m := testModel(f)
	send(t, m, "/reveiw the launch")
	if m.input.Value() != "/reveiw the launch" || m.notice != "No skill called /reveiw here." {
		t.Fatalf("input %q, notice %q", m.input.Value(), m.notice)
	}
}

func TestASkillWaitsWhileTheSessionOpens(t *testing.T) {
	m := testModel(newFakeServer())
	m.submit("first")
	typeText(m, "/review the launch")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != "/review the launch" {
		t.Fatalf("input %q, notice %q", m.input.Value(), m.notice)
	}
}

func TestMentionCompletesAnAgent(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	m.Update(run(t, m.load()))
	typeText(m, "ask @res")
	if m.menu.kind != menuMention || len(m.menu.items) != 1 {
		t.Fatalf("menu %+v", m.menu)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := m.input.Value(); got != "ask @researcher " {
		t.Fatalf("input %q", got)
	}
}

func TestShiftTabSwitchesApprovalsBeforeTheSessionExists(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if !m.autoApproval || !strings.Contains(ansi.Strip(m.View()), "approvals: auto") {
		t.Fatal("shift+tab did not switch the new session to auto approvals")
	}
	m.Update(run(t, m.submit("go")))
	if !f.auto["s1"] {
		t.Fatal("the new session was not created with auto approvals")
	}
}

func TestWelcomeNamesTheServerAndWarnsAboutMemory(t *testing.T) {
	p := &painter{width: 80}
	out := ansi.Strip(p.welcome(Target{Context: "local", Address: "http://127.0.0.1:8080", Storage: "memory", Workspace: "Acme"}))
	for _, want := range []string{"██ ██", "Humagen", "local · 127.0.0.1:8080", "Acme · Memory", "end when the server stops"} {
		if !strings.Contains(out, want) {
			t.Fatalf("welcome lacks %q:\n%s", want, out)
		}
	}
}

func TestContextSwitchesTheServerForThisTerminal(t *testing.T) {
	first, second := newFakeServer(), newFakeServer()
	second.target = Target{Context: "team", Address: "https://humagen.example.com", Storage: "postgres", Workspace: "Team"}
	m := testModel(first)
	m.o.Contexts = func() ([]Context, error) {
		return []Context{{Name: "local", Address: "http://127.0.0.1:8080"}, {Name: "team", Address: "https://humagen.example.com"}}, nil
	}
	m.o.Switch = func(context.Context, string) (Backend, error) { return second, nil }
	m.Update(openedMsg{session: Session{Summary: Summary{ID: "s1", Status: statusDone}}})

	m.run("/context")
	if m.menu.kind != menuContexts || len(m.menu.items) != 2 || !strings.Contains(m.menu.items[0].does, "current") {
		t.Fatalf("menu %+v", m.menu)
	}
	m.menu.move(1)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(run(t, cmd))
	if m.o.Backend != Backend(second) || m.sessionID != "" {
		t.Fatalf("after the switch the backend is %v and the session %q", m.o.Backend.Target().Context, m.sessionID)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "team humagen.example.com") {
		t.Fatalf("the status line does not name the new server:\n%s", view)
	}
}

func TestALocalSessionNamesItsDirectory(t *testing.T) {
	f := newFakeServer()
	f.target.Workdir = "/work/acme"
	m := testModel(f)
	if view := ansi.Strip(m.View()); !strings.Contains(view, "local /work/acme") {
		t.Fatalf("the status line does not name the directory:\n%s", view)
	}
	if out := ansi.Strip(m.paint.welcome(f.target)); !strings.Contains(out, "Agents work in /work/acme") {
		t.Fatalf("the welcome does not name the directory:\n%s", out)
	}
}

func TestQueuedPromptAndLateReplyStayWithOriginalContext(t *testing.T) {
	first, second := newFakeServer(), newFakeServer()
	m := testModel(first)
	cmd := m.submit("original context")
	m.Update(switchedMsg{backend: second})
	m.Update(run(t, cmd))
	if len(first.created) != 1 || len(second.created) != 0 || m.sessionID != "" || m.pending != 0 {
		t.Fatalf("created on first %v, second %v; current session %q, pending %d", first.created, second.created, m.sessionID, m.pending)
	}
}

func TestSecondPromptStaysInComposerUntilSessionOpens(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	first := m.submit("first")
	m.input.SetValue("second")
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m.Update(enter)
	if m.pending != 1 || m.input.Value() != "second" {
		t.Fatal("the second prompt should stay in the composer while the session opens")
	}
	m.Update(run(t, first))
	_, second := m.Update(enter)
	m.Update(run(t, second))
	if len(f.created) != 1 || len(f.sent) != 1 || f.sent[0] != "second" {
		t.Fatalf("created %v, sent %v", f.created, f.sent)
	}
}

func TestLatestContextSelectionWins(t *testing.T) {
	for _, latest := range []string{"fast", "local"} {
		t.Run(latest, func(t *testing.T) {
			m := testModel(newFakeServer())
			m.o.Switch = func(_ context.Context, name string) (Backend, error) {
				f := newFakeServer()
				f.target.Context = name
				return f, nil
			}
			first := m.switchTo("slow")
			if last := m.switchTo(latest); last != nil {
				m.Update(run(t, last))
			}
			m.Update(run(t, first))
			if got := m.o.Backend.Target().Context; got != latest || m.pending != 0 {
				t.Fatalf("selected %s, active %s, pending %d", latest, got, m.pending)
			}
		})
	}
}

func TestCompactAsksForThisSessionAndSaysWhen(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	if cmd := m.run("/compact"); cmd != nil || !strings.Contains(m.notice, "nothing to compact") {
		t.Fatalf("before a session: notice %q", m.notice)
	}
	for status, want := range map[string]string{statusWorking: "during this answer", statusDone: "before the next answer"} {
		s := Session{Summary: Summary{ID: "s1", Status: status}}
		f.sessions["s1"] = s
		m.Update(openedMsg{session: s})
		m.Update(run(t, m.run("/compact")))
		if !strings.Contains(m.notice, want) {
			t.Fatalf("%s: notice %q, want %q", status, m.notice, want)
		}
	}
	if len(f.compacted) != 2 || f.compacted[0] != "s1" {
		t.Fatalf("compacted %v", f.compacted)
	}
	f.refuse = errors.New("there is nothing in this session to compact now")
	m.Update(run(t, m.run("/compact")))
	if !strings.Contains(m.notice, "nothing in this session") || m.pending != 0 {
		t.Fatalf("refused: notice %q, pending %d", m.notice, m.pending)
	}
}
