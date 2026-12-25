package sessionui

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// teamwork is a session whose main agent called one agent twice and handed
// a third piece of work over in the background, as the server streams it.
func teamwork(t *testing.T, f *fakeServer) *model {
	t.Helper()
	m := testModel(f)
	m.Update(run(t, m.load()))
	m.Update(openedMsg{session: Session{
		Summary:  Summary{ID: "s1", Agent: "humagen", Status: statusWorking},
		Messages: []Message{agentMessage("r1", statusWorking, "")},
		Children: []Summary{
			{ID: "c1", Agent: "researcher", Title: "Find three facts", Status: statusWorking},
			{ID: "c2", Agent: "researcher", Title: "Find prices", Status: statusWorking},
			{ID: "c3", Agent: "writer", Title: "Write one line", Status: statusWorking},
		},
	}})
	stream(m, "r1", "s1", "humagen", eventToolCall, `{"id":"m1","name":"agent","phase":"executing","arguments":{"agent":"researcher","title":"Find three facts"}}`)
	stream(m, "r1", "s1", "humagen", eventToolCall, `{"id":"m2","name":"agent","phase":"executing","arguments":{"agent":"researcher","title":"Find prices"}}`)
	stream(m, "r1", "s1", "humagen", eventToolCall, `{"id":"m3","name":"agent","phase":"executing","arguments":{"agent":"writer","title":"Write one line","background":true}}`)
	// The second call's run starts first: only the link says whose it is.
	stream(m, "r1", "s1", "humagen", eventAction, `{"name":"agent","data":{"tool_call_id":"m2","run":"x2","agent":"researcher","lifecycle":"attached"}}`)
	stream(m, "r1", "s1", "humagen", eventAction, `{"name":"agent","data":{"tool_call_id":"m1","run":"x1","agent":"researcher","lifecycle":"attached"}}`)
	stream(m, "r1", "s1", "humagen", eventAction, `{"name":"agent","data":{"tool_call_id":"m3","run":"x3","agent":"writer","lifecycle":"delegated"}}`)
	stream(m, "x2", "c2", "researcher", eventToolCall, `{"id":"t1","name":"web_search","phase":"executing","arguments":{"query":"vt100 price"}}`)
	stream(m, "x1", "c1", "researcher", eventToolCall, `{"id":"t1","name":"fetch_page","phase":"executing","arguments":{"url":"https://example.com/vt100"}}`)
	stream(m, "x3", "c3", "writer", eventText, `{"text":"Terminals outlived their hardware."}`)
	return m
}

func stream(m *model, run, session, agent, kind, data string) {
	e := RunEvent{Run: run, Session: session, Agent: agent, Type: kind, Data: json.RawMessage(data)}
	m.Update(eventMsg{gen: m.gen, event: Event{Kind: "run", Run: &e}})
}

func press(m *model, k tea.KeyType) tea.Cmd {
	_, cmd := m.Update(tea.KeyMsg{Type: k})
	return cmd
}

func lineWith(t *testing.T, view, part string) string {
	t.Helper()
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, part) {
			return l
		}
	}
	t.Fatalf("no line has %q:\n%s", part, view)
	return ""
}

func TestSubagentsHangUnderTheMainAgentOnce(t *testing.T) {
	m := teamwork(t, newFakeServer())
	view := ansi.Strip(m.View())
	main := lineWith(t, view, "esc to stop")
	if !strings.Contains(main, "Humagen") || !strings.Contains(main, "3 agents are working") {
		t.Fatalf("main line %q", main)
	}
	if n := strings.Count(view, "├ ") + strings.Count(view, "└ "); n != 3 {
		t.Fatalf("%d subagent lines, want 3: a child session and its call are one\n%s", n, view)
	}
	if strings.Index(view, main) > strings.Index(view, "├ ") {
		t.Fatalf("the main agent is not above its subagents:\n%s", view)
	}
	if strings.Count(view, "└ ") != 1 || !strings.Contains(lineWith(t, view, "└ "), "Writer") {
		t.Fatalf("the last subagent does not close the tree:\n%s", view)
	}
}

func TestTwoCallsToOneAgentKeepTheirOwnRuns(t *testing.T) {
	m := teamwork(t, newFakeServer())
	team := m.tr.team()
	if len(team) != 3 || team[0].session != "c1" || team[1].session != "c2" || team[2].session != "c3" {
		t.Fatalf("team %+v", team)
	}
}

func TestTabOpensOneAgentsWork(t *testing.T) {
	m := teamwork(t, newFakeServer())
	press(m, tea.KeyTab)
	if m.focus != mainItem {
		t.Fatalf("focus %q, want the main agent first", m.focus)
	}
	press(m, tea.KeyTab)
	press(m, tea.KeyTab)
	press(m, tea.KeyEnter)
	view := ansi.Strip(m.View())
	if strings.Count(view, "vt100 price") < 1 || !m.isOpen("m2") || m.isOpen("m1") {
		t.Fatalf("enter did not open the picked agent alone:\n%s", view)
	}
	press(m, tea.KeyCtrlO)
	if view = ansi.Strip(m.View()); !strings.Contains(view, "Terminals outlived their hardware.") {
		t.Fatalf("ctrl+o did not open every agent:\n%s", view)
	}
	press(m, tea.KeyEsc)
	if m.focus != "" {
		t.Fatal("esc kept the pick")
	}
}

func TestXStopsThePickedAgentAlone(t *testing.T) {
	f := newFakeServer()
	m := teamwork(t, f)
	press(m, tea.KeyTab)
	press(m, tea.KeyTab)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	run(t, cmd)
	if len(f.stopped) != 1 || f.stopped[0] != "c1" {
		t.Fatalf("stopped %v, want the researcher's own session", f.stopped)
	}
	if m.input.Value() != "" {
		t.Fatalf("x reached the input: %q", m.input.Value())
	}
	stream(m, "x1", "c1", "researcher", eventStopped, `{}`)
	stream(m, "r1", "s1", "humagen", eventToolDone, `{"id":"m1","name":"agent","result":"[researcher was stopped: Stopped by ada]\nOne fact."}`)
	if team := m.tr.team(); team[0].state != toolStopped || team[1].state != toolRunning {
		t.Fatalf("team %+v", team)
	}
}

func TestTheAnswerKeepsItsTeam(t *testing.T) {
	m := teamwork(t, newFakeServer())
	stream(m, "x1", "c1", "researcher", eventCompleted, `{}`)
	stream(m, "r1", "s1", "humagen", eventToolDone, `{"id":"m1","result":"facts"}`)
	stream(m, "r1", "s1", "humagen", eventToolDone, `{"id":"m2","error":"no such page"}`)
	stream(m, "r1", "s1", "humagen", eventToolDone, `{"id":"m3","result":"delegated"}`)
	s := m.tr.session
	s.Messages = []Message{agentMessage("r1", statusDone, "It shipped in 1978.")}
	s.Children = []Summary{{ID: "c3", Agent: "writer", Title: "Write one line", Status: statusWorking}}
	done := m.tr.apply(Event{Kind: "session", Session: &s})
	if len(done) != 1 || len(done[0].team) != 3 {
		t.Fatalf("printed %+v", done)
	}
	out := ansi.Strip(m.paint.finished(done[0], false))
	if !strings.Contains(lineWith(t, out, "Find prices: no such page"), "failed") || !strings.Contains(lineWith(t, out, "Write one line"), "in the background") {
		t.Fatalf("the scrollback lost how the team stood:\n%s", out)
	}
	// Work the main agent handed over goes on under it after its answer.
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Writer") || strings.Contains(view, "Researcher") {
		t.Fatalf("background work is not under the main agent:\n%s", view)
	}
}

func TestTheItemStaysInsideTheWindow(t *testing.T) {
	m := teamwork(t, newFakeServer())
	press(m, tea.KeyCtrlO)
	for _, size := range [][2]int{{40, 16}, {60, 20}, {120, 40}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		lines := strings.Split(m.View(), "\n")
		if len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: a line is %d wide: %q", size, w, ansi.Strip(l))
			}
		}
	}
}

func TestAMessageShowsBeforeTheServerHasIt(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	cmd := m.submit("find the pricing page")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "› find the pricing page") {
		t.Fatalf("the message waits for the server:\n%s", view)
	}
	m.Update(run(t, cmd))
	if m.sending != "" {
		t.Fatal("the message is still on its way after the server returned it")
	}
}

func TestARefusedMessageGoesBackInTheInput(t *testing.T) {
	f := newFakeServer()
	f.refuse = errors.New("the server is full")
	m := testModel(f)
	m.Update(run(t, m.submit("find the pricing page")))
	if m.input.Value() != "find the pricing page" || !strings.Contains(m.notice, "full") {
		t.Fatalf("input %q notice %q", m.input.Value(), m.notice)
	}
}

func TestConfigChangesAndKeepsTheHarness(t *testing.T) {
	f := newFakeServer()
	f.target.Workdir = "/work/acme"
	m := testModel(f)
	var saved Harness
	m.o.SaveHarness = func(h Harness) error { saved = h; return nil }
	m.Update(run(t, m.load()))
	m.run("/config")
	for _, row := range []string{configApprovals, configFolder, configWork} {
		m.configure(row)
	}
	if want := (Harness{AutoApproval: true, NoFolder: true, OpenWork: true}); saved != want || m.harness != want {
		t.Fatalf("saved %+v, using %+v", saved, m.harness)
	}
	if m.menu.kind != menuConfig {
		t.Fatal("a change closed /config")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "approvals: auto") || strings.Contains(lineWith(t, view, "approvals: auto"), "/work/acme") {
		t.Fatalf("the status line does not follow the harness:\n%s", view)
	}
	m.configure(configAgent)
	m.choose(menuItem{value: "researcher"})
	if saved.Agent != "researcher" {
		t.Fatalf("saved %+v", saved)
	}
	m.menu.close()
	m.Update(run(t, m.submit("go")))
	if f.created[0] != "researcher:go" || !f.noFolder[0] || !f.auto["s1"] {
		t.Fatalf("created %v noFolder %v auto %v", f.created, f.noFolder, f.auto)
	}
	// An open session keeps the approvals it began with.
	m.configure(configApprovals)
	if saved.AutoApproval || !strings.Contains(m.notice, "next session") {
		t.Fatalf("saved %+v notice %q", saved, m.notice)
	}
}

func TestAHarnessThatCannotBeSavedSaysSo(t *testing.T) {
	m := testModel(newFakeServer())
	m.o.SaveHarness = func(Harness) error { return errors.New("read-only") }
	m.configure(configWork)
	if !m.harness.OpenWork || !strings.Contains(m.notice, "this terminal only") {
		t.Fatalf("harness %+v notice %q", m.harness, m.notice)
	}
}

func TestAnUnknownMainAgentFallsBackToTheCoordinator(t *testing.T) {
	f := newFakeServer()
	m := newModel(t.Context(), Options{Backend: f, Harness: Harness{Agent: "gone"}})
	m.Update(run(t, m.load()))
	if m.nextAgent != "" || !strings.Contains(m.notice, "@gone") {
		t.Fatalf("next %q notice %q", m.nextAgent, m.notice)
	}
}

func TestAgentsAsksTheMainAgentForASubagent(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	m.Update(run(t, m.load()))
	m.run("/agents")
	if len(m.menu.items) != 1 || m.menu.items[0].value != "researcher" {
		t.Fatalf("menu %+v", m.menu.items)
	}
	press(m, tea.KeyEnter)
	if m.input.Value() != "@researcher " || m.nextAgent != "" {
		t.Fatalf("input %q next %q", m.input.Value(), m.nextAgent)
	}
}

func TestSessionsThatNeedYouComeFirst(t *testing.T) {
	m := testModel(newFakeServer())
	m.Update(sessionsMsg{list: []Summary{
		{ID: "a", Title: "Done", Status: statusDone},
		{ID: "b", Title: "Going", Status: statusWorking},
		{ID: "c", Title: "Asks", Status: statusWaiting, WaitingOnYou: true},
	}})
	if got := m.menu.items; got[0].value != "c" || got[1].value != "b" || got[2].value != "a" {
		t.Fatalf("order %+v", got)
	}
}

func TestASubagentsQuestionIsAnsweredFromTheMainAgent(t *testing.T) {
	f := newFakeServer()
	m := teamwork(t, f)
	ask := Message{ID: "x1", Run: "x1", Author: Author{Kind: "agent", Name: "researcher"}, Status: statusWaiting, Questions: []Question{
		{ID: "q1", Kind: "approval", Agent: "researcher", Yours: true, Tool: &QuestionTool{Name: "file_write", Arguments: json.RawMessage(`{"path":"notes.md"}`)}},
	}}
	f.sessions["c1"] = Session{Summary: Summary{ID: "c1", Agent: "researcher", Status: statusWaiting, WaitingOnYou: true}, Messages: []Message{ask}}
	s := m.tr.session
	s.Children = append([]Summary(nil), s.Children...)
	s.Children[0].Status, s.Children[0].WaitingOnYou = statusWaiting, true
	m.tr.apply(Event{Kind: "session", Session: &s})
	unread := m.tr.unread()
	if len(unread) != 1 || unread[0] != "c1" {
		t.Fatalf("sessions to read: %v", unread)
	}
	m.Update(run(t, m.hear("c1")))
	// The session's summary may still say nobody has to answer.
	s.Children = append([]Summary(nil), s.Children...)
	s.Children[0].WaitingOnYou = false
	m.tr.apply(Event{Kind: "session", Session: &s})
	view := ansi.Strip(m.View())
	for _, want := range []string{"Researcher asks to run file_write", "notes.md", "needs you"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view lacks %q:\n%s", want, view)
		}
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	run(t, cmd)
	if len(f.answers) != 1 || f.answers[0].Action != "approve" {
		t.Fatalf("answers %+v", f.answers)
	}
	if _, _, asked := m.tr.question(); asked {
		t.Fatal("the answered question is still docked")
	}
}

func TestAParkedRunBringsItsQuestionUp(t *testing.T) {
	m := teamwork(t, newFakeServer())
	e := RunEvent{Run: "x2", Session: "c2", Agent: "researcher", Type: eventParked, Data: json.RawMessage(`{}`)}
	m.tr.apply(Event{Kind: "run", Run: &e})
	if got := m.tr.unread(); len(got) != 1 || got[0] != "c2" {
		t.Fatalf("sessions to read: %v", got)
	}
	if got := m.tr.unread(); len(got) != 0 {
		t.Fatalf("read twice: %v", got)
	}
}

func TestAWorkspaceWithNoSubagentsOffersThem(t *testing.T) {
	f := newFakeServer()
	f.agents = f.agents[:1]
	m := testModel(f)
	m.Update(run(t, m.load()))
	m.run("/agents")
	if m.menu.kind != menuInstall {
		t.Fatalf("menu %+v", m.menu)
	}
	_, reload := m.Update(run(t, press(m, tea.KeyEnter)))
	m.Update(run(t, reload))
	if f.added != 1 || len(m.subagents()) != 1 {
		t.Fatalf("added %d, subagents %v", f.added, m.subagents())
	}
}

// A workspace with no agent says so, in /config and in /agents, and offers
// the coordinator from both.
func TestAWorkspaceWithNoAgentOffersTheCoordinator(t *testing.T) {
	f := newFakeServer()
	f.agents, f.target.NoAgent, f.target.NotReady = nil, true, "No agent yet."
	m := testModel(f)
	m.Update(run(t, m.load()))
	m.openConfig(0)
	if got := m.menu.items[0].does; got != "none yet · enter adds the coordinator" {
		t.Fatalf("main agent row = %q", got)
	}
	m.configure(configAgent)
	if m.menu.kind != menuInstall || m.menu.items[0].label != "Add the coordinator" || m.notice != "No agent yet." {
		t.Fatalf("menu = %+v, notice = %q", m.menu, m.notice)
	}
}

// With agents of its own and no coordinator, the first of them leads.
func TestAnAgentOfTheWorkspacesOwnLeadsWithNoCoordinator(t *testing.T) {
	f := newFakeServer()
	f.agents = []Agent{{Name: "scout", Display: "Scout"}, {Name: "scribe", Display: "Scribe"}}
	m := testModel(f)
	m.Update(run(t, m.load()))
	if got := m.lead(); got != "scout" {
		t.Fatalf("lead = %q", got)
	}
}

func TestToolsMoveOnlyOnALocalServerAndAfterARestart(t *testing.T) {
	f := newFakeServer()
	m := testModel(f)
	m.configure(configTools)
	if len(f.host) != 1 || !f.host[0] || !strings.Contains(m.notice, "restarts") {
		t.Fatalf("asked %v, notice %q", f.host, m.notice)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "unprotected · after a restart") {
		t.Fatalf("/config does not say when it holds:\n%s", view)
	}
	m.configure(configTools)
	if len(f.host) != 2 || f.host[1] || m.notice != "" {
		t.Fatalf("asked %v, notice %q", f.host, m.notice)
	}
	f.target.Local = false
	m.configure(configTools)
	if len(f.host) != 2 {
		t.Fatal("it changed a hosted server's tools")
	}
}
