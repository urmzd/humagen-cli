package sessionui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Options start the terminal.
type Options struct {
	Backend Backend
	// Resume is a session to open.
	Resume string
	// Continue opens the person's latest session.
	Continue bool
	// Agent leads new sessions of this terminal, in place of the harness's.
	Agent string
	// Harness is how the person set the terminal up, and SaveHarness keeps
	// a change made in /config. Nil keeps it for this terminal alone.
	Harness     Harness
	SaveHarness func(Harness) error
	// Prompt is the first message of a new session.
	Prompt string
	// OpenURL opens a console address in a browser.
	OpenURL func(string) error
	// Contexts lists the servers /context offers. Nil turns /context off.
	Contexts func() ([]Context, error)
	// Switch connects to the named context's server for this terminal.
	Switch func(ctx context.Context, name string) (Backend, error)
	Input  io.Reader
	Output io.Writer
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// Run opens the terminal and returns when the person leaves it.
func Run(ctx context.Context, o Options) error {
	m := newModel(ctx, o)
	// Ask the terminal for its background once, before the program reads its
	// input: colors and Markdown follow it.
	m.paint.style = "light"
	if lipgloss.HasDarkBackground() {
		m.paint.style = "dark"
	}
	opts := []tea.ProgramOption{tea.WithContext(ctx)}
	if o.Input != nil {
		opts = append(opts, tea.WithInput(o.Input))
	}
	if o.Output != nil {
		opts = append(opts, tea.WithOutput(o.Output))
	}
	final, err := tea.NewProgram(m, opts...).Run()
	if fm, ok := final.(*model); ok {
		fm.closeStream()
		if fm.fatal != nil {
			return fm.fatal
		}
	}
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

// Messages the model sends itself.
type (
	serverReply struct {
		contextGen    int
		sessionGen    int
		sessionScoped bool
		msg           tea.Msg
	}
	loadedMsg struct {
		agents []Agent
		hues   map[string]float64
		err    error
	}
	// openedMsg is a session the server returned: opened, created or posted
	// to.
	openedMsg struct {
		created bool
		// sent is the message this answers, given back when it was refused.
		sent    string
		session Session
		notice  string
		err     error
	}
	// heardMsg is a subagent's session, read for its question.
	heardMsg struct {
		session Session
		err     error
	}
	streamOpenedMsg struct {
		gen    int
		stream Stream
		err    error
	}
	eventMsg struct {
		gen   int
		event Event
	}
	streamEndedMsg struct {
		gen int
		err error
	}
	reconnectMsg struct{ gen int }
	// switchedMsg is the backend of the server /context chose.
	switchedMsg struct {
		selection int
		backend   Backend
		err       error
	}
	// skillsMsg is the skills of one project.
	skillsMsg struct {
		project string
		skills  []Skill
		err     error
	}
	sessionsMsg struct {
		list []Summary
		err  error
	}
	doneMsg struct {
		notice string
		err    error
		reload bool
		// local is a reply no request of the server counted.
		local bool
		// stop is the subagent a stop was asked for.
		stop string
		// stopping says the notice holds only while something works.
		stopping bool
		// agents says the workspace's agents changed.
		agents bool
		// question is the question an answer was for.
		question string
	}
	tickMsg struct{}
)

type model struct {
	ctx    context.Context
	o      Options
	now    func() time.Time
	paint  *painter
	input  textarea.Model
	tr     *transcript
	agents []Agent
	// skills are those of the project skillsOf, "" for the workspace.
	skills   []Skill
	skillsOf string

	// sessionID is the open session, or "" before the first message.
	sessionID string
	// gen counts opened sessions, so events of a stream that belongs to a
	// session the terminal left are dropped.
	gen             int
	contextGen      int
	switchSelection int
	switching       bool
	creating        bool
	stream          Stream

	// sending is the message on its way to the server, shown in its place
	// before the server has it. sentAfter is the last message before it.
	sending   string
	sentAfter string

	harness Harness
	// nextAgent leads the next new session.
	nextAgent string
	// autoApproval is the approval mode for a session not yet created.
	autoApproval bool
	// noFolder is whether the open session, or the next one when none is
	// open, was kept from the current directory.
	noFolder bool
	// hostTools is where tools run from the local server's next start, once
	// the person changed it.
	hostTools *bool

	menu  menu
	later map[string]bool
	// expandAll opens the main agent's work and every subagent's; opened
	// overrides it per line, by its id. focus is the line tab picked.
	expandAll bool
	opened    map[string]bool
	focus     string
	// stopping holds the subagents a stop was asked for.
	stopping map[string]bool
	pending  int
	frame    int
	ticking  bool
	welcomed bool
	notice   string
	// stopNote is the notice of a stop, which goes once nothing works.
	stopNote string
	quitAt   time.Time
	fatal    error
}

func newModel(ctx context.Context, o Options) *model {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	in := textarea.New()
	in.Prompt = "❯ "
	in.ShowLineNumbers = false
	in.CharLimit = 0
	in.SetHeight(1)
	in.FocusedStyle.CursorLine = lipgloss.NewStyle()
	in.FocusedStyle.Prompt = styleAccent
	in.BlurredStyle.Prompt = styleMuted
	in.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	in.Focus()
	agent := o.Agent
	if agent == "" {
		agent = o.Harness.Agent
	}
	return &model{
		ctx: ctx, o: o, now: now, harness: o.Harness, autoApproval: o.Harness.AutoApproval, expandAll: o.Harness.OpenWork, noFolder: o.Harness.NoFolder,
		paint:     &painter{width: 80, hues: map[string]float64{}, names: map[string]string{}},
		input:     in,
		tr:        newTranscript(now),
		nextAgent: agent,
		later:     map[string]bool{},
		opened:    map[string]bool{},
		stopping:  map[string]bool{},
	}
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.begin(), m.readSkills())
}

// begin opens what the command line asked for.
func (m *model) begin() tea.Cmd {
	switch {
	case m.o.Resume != "":
		// The scrollback cannot be drawn again, so agents' names and colors
		// are read before a session's history is printed.
		return tea.Batch(textarea.Blink, tea.Sequence(m.load(), m.open(m.o.Resume)))
	case m.o.Continue:
		return tea.Batch(textarea.Blink, tea.Sequence(m.load(), m.latest()))
	case strings.TrimSpace(m.o.Prompt) != "":
		return tea.Batch(textarea.Blink, m.load(), m.submit(m.o.Prompt), m.tick())
	}
	return tea.Batch(textarea.Blink, m.load())
}

// ── commands to the server ──────────────────────────────────────────

// Capture the destination before Bubble Tea schedules the command.
func (m *model) serverCommand(sessionScoped bool, call func(Backend) tea.Msg) tea.Cmd {
	backend, contextGen, sessionGen := m.o.Backend, m.contextGen, m.gen
	return func() tea.Msg {
		return serverReply{contextGen, sessionGen, sessionScoped, call(backend)}
	}
}

func (m *model) load() tea.Cmd {
	return m.serverCommand(false, func(backend Backend) tea.Msg {
		agents, err := backend.Agents(m.ctx)
		if err != nil {
			return loadedMsg{err: err}
		}
		names := make([]string, 0, len(agents))
		for _, a := range agents {
			names = append(names, a.Name)
		}
		hues, err := backend.Hues(m.ctx, names...)
		return loadedMsg{agents: agents, hues: hues, err: err}
	})
}

func (m *model) open(id string) tea.Cmd {
	m.pending++
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		s, err := backend.Open(m.ctx, id)
		return openedMsg{session: s, err: err}
	})
}

// hear reads a subagent's session for the question it waits on.
func (m *model) hear(id string) tea.Cmd {
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		s, err := backend.Open(m.ctx, id)
		return heardMsg{session: s, err: err}
	})
}

func (m *model) latest() tea.Cmd {
	m.pending++
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		list, err := backend.Sessions(m.ctx, 1)
		if err != nil {
			return openedMsg{err: err}
		}
		if len(list) == 0 {
			return openedMsg{err: errors.New("there is no session to continue yet")}
		}
		s, err := backend.Open(m.ctx, list[0].ID)
		return openedMsg{session: s, err: err}
	})
}

// submit sends what the person typed: to the open session, or as the first
// message of a new one.
func (m *model) submit(text string) tea.Cmd {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if m.creating {
		m.notice = "Opening session. Press Enter when it opens."
		return nil
	}
	m.creating = m.sessionID == ""
	m.pending++
	m.sending, m.sentAfter = SkillShown(text), ""
	if n := len(m.tr.session.Messages); n > 0 {
		m.sentAfter = m.tr.session.Messages[n-1].ID
	}
	id, auto := m.sessionID, m.autoApproval
	start := NewSession{Text: text, Agent: m.nextAgent, NoFolder: m.noFolder}
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		if id != "" {
			s, err := backend.Send(m.ctx, id, text, "")
			return openedMsg{session: s, err: err, sent: text}
		}
		s, err := backend.Create(m.ctx, start)
		if err == nil && auto {
			if err = backend.SetApproval(m.ctx, s.ID, true); err == nil {
				s.AutoApproval = true
			}
		}
		return openedMsg{session: s, err: err, created: true, sent: text}
	})
}

func (m *model) watch(gen int, id, last string) tea.Cmd {
	backend := m.o.Backend
	return func() tea.Msg {
		s, err := backend.Watch(m.ctx, id, last)
		return streamOpenedMsg{gen: gen, stream: s, err: err}
	}
}

func next(gen int, s Stream) tea.Cmd {
	return func() tea.Msg {
		e, err := s.Next()
		if err != nil {
			return streamEndedMsg{gen: gen, err: err}
		}
		return eventMsg{gen: gen, event: e}
	}
}

func (m *model) answer(msg Message, q Question, a Answer) tea.Cmd {
	m.pending++
	m.tr.answered[q.ID] = true
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		if err := backend.Answer(m.ctx, msg.Run, q.ID, a); err != nil {
			return doneMsg{err: err, question: q.ID}
		}
		return doneMsg{reload: true}
	})
}

func (m *model) stop() tea.Cmd {
	id := m.sessionID
	if id == "" {
		return nil
	}
	m.pending++
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		if err := backend.Stop(m.ctx, id); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{notice: "Stopping the session's work.", reload: true, stopping: true}
	})
}

// compact asks the server to summarize the session's older messages. The
// person keeps every message; only what the agents read gets shorter.
func (m *model) compact() tea.Cmd {
	id := m.sessionID
	if id == "" {
		m.notice = "There is nothing to compact yet."
		return nil
	}
	m.pending++
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		now, err := backend.Compact(m.ctx, id)
		if err != nil {
			return doneMsg{err: err}
		}
		if now {
			return doneMsg{notice: "Compacting during this answer."}
		}
		return doneMsg{notice: "Compacting before the next answer."}
	})
}

func (m *model) toggleApproval() tea.Cmd {
	if m.sessionID == "" {
		m.autoApproval = !m.autoApproval
		m.notice = approvalNotice(m.autoApproval)
		return nil
	}
	id, auto := m.sessionID, !m.tr.session.AutoApproval
	m.pending++
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		if err := backend.SetApproval(m.ctx, id, auto); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{notice: approvalNotice(auto), reload: true}
	})
}

func approvalNotice(auto bool) string {
	if auto {
		return "The approval agent decides tool calls in this session."
	}
	return "You decide tool calls in this session."
}

// stopPicked stops the subagent tab picked, and leaves the main agent and
// the others at work. The main agent hears what the subagent had said.
func (m *model) stopPicked() tea.Cmd {
	if m.focus == mainItem {
		return m.stop()
	}
	for _, a := range m.tr.team() {
		if a.id != m.focus {
			continue
		}
		name := m.paint.name(a.agent)
		if a.state != toolRunning {
			m.notice = name + " has finished."
			return nil
		}
		if a.session == "" || a.session == m.sessionID {
			m.notice = name + " cannot be stopped alone yet. Press esc twice to stop everything."
			return nil
		}
		if m.stopping[a.id] {
			return nil
		}
		m.stopping[a.id] = true
		m.pending++
		return m.serverCommand(true, func(backend Backend) tea.Msg {
			if err := backend.Stop(m.ctx, a.session); err != nil {
				return doneMsg{err: err, stop: a.id}
			}
			return doneMsg{notice: "Stopping " + name + ". The others go on.", stopping: true}
		})
	}
	return nil
}

func (m *model) listSessions() tea.Cmd {
	m.pending++
	return m.serverCommand(false, func(backend Backend) tea.Msg {
		list, err := backend.Sessions(m.ctx, 20)
		return sessionsMsg{list: list, err: err}
	})
}

func (m *model) tick() tea.Cmd {
	if m.ticking {
		return nil
	}
	m.ticking = true
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

// animating reports whether anything on screen moves.
func (m *model) animating() bool {
	return m.pending > 0 || m.tr.busy()
}

func (m *model) closeStream() {
	if m.stream != nil {
		_ = m.stream.Close()
		m.stream = nil
	}
}

// ── update ──────────────────────────────────────────────────────────

// Update takes one message, and keeps the marks moving while anything works.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	for _, id := range m.tr.unread() {
		cmd = tea.Batch(cmd, m.hear(id))
	}
	if m.stopNote != "" && !m.animating() {
		// What was stopping has stopped.
		if m.notice == m.stopNote {
			m.notice = ""
		}
		m.stopNote = ""
	}
	if m.animating() {
		if tick := m.tick(); tick != nil {
			cmd = tea.Batch(cmd, tick)
		}
	}
	return next, cmd
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if reply, ok := msg.(serverReply); ok {
		if reply.contextGen != m.contextGen {
			return m, nil
		}
		if reply.sessionScoped && reply.sessionGen != m.gen {
			if _, ok := reply.msg.(heardMsg); ok {
				return m, nil
			}
			m.pending = max(m.pending-1, 0)
			return m, nil
		}
		msg = reply.msg
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.paint.width, m.paint.height = msg.Width, msg.Height
		m.input.SetWidth(max(msg.Width-2, 10))
		if !m.welcomed {
			m.welcomed = true
			return m, tea.Println(m.paint.welcome(m.target()) + "\n")
		}
		return m, nil
	case tea.KeyMsg:
		return m.key(msg)
	case loadedMsg:
		if msg.err != nil {
			m.notice = "Could not list agents: " + msg.err.Error()
		}
		m.agents = msg.agents
		m.checkLead()
		for _, a := range msg.agents {
			switch {
			case a.Display != "":
				m.paint.names[a.Name] = a.Display
			case a.Coordinator:
				m.paint.names[a.Name] = "Humagen"
			}
		}
		for k, v := range msg.hues {
			m.paint.hues[k] = v
		}
		return m, nil
	case openedMsg:
		if msg.created {
			m.creating = false
		}
		m.pending = max(m.pending-1, 0)
		if msg.sent != "" {
			m.sending = ""
		}
		if msg.err != nil {
			m.notice = msg.err.Error()
			if msg.sent != "" && msg.session.ID == "" && m.input.Value() == "" {
				// The words go back where they were written.
				m.input.SetValue(msg.sent)
				m.resizeInput()
			}
			if msg.created && msg.session.ID != "" {
				return m, m.show(msg.session)
			}
			return m, nil
		}
		if msg.notice != "" {
			m.notice = msg.notice
		}
		return m, m.show(msg.session)
	case skillsMsg:
		m.showSkills(msg)
		return m, nil
	case heardMsg:
		if msg.err != nil {
			m.notice = "Could not read an agent's question: " + msg.err.Error()
			return m, nil
		}
		m.tr.heard(msg.session)
		return m, nil
	case streamOpenedMsg:
		if msg.gen != m.gen {
			if msg.stream != nil {
				_ = msg.stream.Close()
			}
			return m, nil
		}
		if msg.err != nil {
			return m, m.reconnect(msg.gen)
		}
		m.closeStream()
		m.stream = msg.stream
		return m, next(msg.gen, msg.stream)
	case eventMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		done := m.tr.apply(msg.event)
		m.settleSent()
		return m, tea.Batch(tea.Sequence(m.print(done)...), next(msg.gen, m.stream))
	case streamEndedMsg:
		if msg.gen != m.gen || m.ctx.Err() != nil {
			return m, nil
		}
		return m, m.reconnect(msg.gen)
	case reconnectMsg:
		if msg.gen != m.gen || m.sessionID == "" {
			return m, nil
		}
		return m, m.watch(msg.gen, m.sessionID, m.tr.lastEventID)
	case switchedMsg:
		if msg.selection != m.switchSelection {
			return m, nil
		}
		m.switching = false
		m.pending = max(m.pending-1, 0)
		if msg.err != nil {
			m.notice = msg.err.Error()
			return m, nil
		}
		m.closeStream()
		m.tr.reset()
		m.sessionID = ""
		m.gen++
		m.creating, m.sending = false, ""
		m.contextGen++
		m.pending = 0
		m.o.Backend, m.hostTools = msg.backend, nil
		m.agents, m.skills, m.skillsOf = nil, nil, ""
		m.paint.hues, m.paint.names = map[string]float64{}, map[string]string{}
		m.opened, m.focus, m.stopping = map[string]bool{}, "", map[string]bool{}
		m.nextAgent, m.autoApproval, m.noFolder = m.startAgent(), m.harness.AutoApproval, m.harness.NoFolder
		m.notice = ""
		return m, tea.Batch(tea.Println(m.paint.welcome(m.target())+"\n"), m.load(), m.readSkills())
	case sessionsMsg:
		m.pending = max(m.pending-1, 0)
		if msg.err != nil {
			m.notice = msg.err.Error()
			return m, nil
		}
		if len(msg.list) == 0 {
			m.notice = "There are no sessions yet."
			return m, nil
		}
		sort.SliceStable(msg.list, func(i, j int) bool { return msg.list[i].urgency() < msg.list[j].urgency() })
		items := make([]menuItem, 0, len(msg.list))
		for _, s := range msg.list {
			title := s.Title
			if title == "" {
				title = "Untitled"
			}
			does := ago(m.now().Sub(s.UpdatedAt))
			if s.Agent != "" && s.Agent != m.coordinator() {
				does = m.paint.name(s.Agent) + " · " + does
			}
			if w := s.word(); w != "" {
				does = w + " · " + does
			}
			items = append(items, menuItem{label: title, does: does, value: s.ID})
		}
		m.menu = menu{kind: menuSessions, items: items}
		return m, nil
	case doneMsg:
		if !msg.local {
			m.pending = max(m.pending-1, 0)
		}
		if msg.err != nil {
			delete(m.stopping, msg.stop)
			delete(m.tr.answered, msg.question)
			m.notice = msg.err.Error()
			return m, nil
		}
		if msg.notice != "" {
			m.notice = msg.notice
			if msg.stopping {
				m.stopNote = msg.notice
			}
		}
		if msg.agents {
			return m, m.load()
		}
		if msg.reload && m.sessionID != "" {
			return m, m.open(m.sessionID)
		}
		return m, nil
	case tickMsg:
		m.ticking = false
		m.frame++
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// show takes a session the server returned. A different session replaces the
// transcript and gets its own stream.
func (m *model) show(s Session) tea.Cmd {
	var cmds []tea.Cmd
	if s.ID != m.sessionID {
		m.closeStream()
		m.tr.reset()
		m.sessionID = s.ID
		m.gen++
		m.creating = false
		m.later = map[string]bool{}
		m.opened, m.focus, m.stopping = map[string]bool{}, "", map[string]bool{}
		cmds = append(cmds, m.watch(m.gen, s.ID, ""))
	}
	m.paint.lead = s.Agent
	cmds = append(cmds, tea.Sequence(m.print(m.tr.apply(Event{Kind: "session", Session: &s}))...))
	return tea.Batch(cmds...)
}

func (m *model) reconnect(gen int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return reconnectMsg{gen: gen} })
}

// print writes finished messages to the scrollback, one blank line apart.
func (m *model) print(done []printable) []tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(done))
	for _, p := range done {
		cmds = append(cmds, tea.Println(m.paint.finished(p, m.expandAll)+"\n"))
	}
	return cmds
}

// key handles one key press.
func (m *model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.Type != tea.KeyCtrlC {
		m.quitAt = time.Time{}
	}
	q, qm, asked := m.tr.question()
	docked := asked && !m.later[q.ID]
	switch k.Type {
	case tea.KeyCtrlC:
		if m.input.Value() != "" {
			m.input.Reset()
			m.menu.close()
			return m, nil
		}
		if !m.quitAt.IsZero() && m.now().Sub(m.quitAt) < 2*time.Second {
			return m, tea.Quit
		}
		m.quitAt = m.now()
		m.notice = "Press ctrl+c again to leave."
		return m, nil
	case tea.KeyCtrlD:
		if m.input.Value() == "" {
			return m, tea.Quit
		}
	case tea.KeyCtrlO:
		m.expandAll = !m.expandAll
		m.opened = map[string]bool{}
		return m, nil
	case tea.KeyEsc:
		switch {
		case m.menu.open():
			m.menu.close()
		case m.focus != "":
			m.focus = ""
		case docked:
			m.later[q.ID] = true
		case m.tr.busy():
			return m, m.stop()
		}
		return m, nil
	case tea.KeyShiftTab:
		return m, m.toggleApproval()
	case tea.KeyUp, tea.KeyDown:
		if m.menu.open() {
			if k.Type == tea.KeyUp {
				m.menu.move(-1)
			} else {
				m.menu.move(1)
			}
			return m, nil
		}
	case tea.KeyTab:
		if it, ok := m.menu.selected(); ok {
			m.complete(it)
			return m, nil
		}
		if m.input.Value() == "" && m.pick() {
			return m, nil
		}
	case tea.KeyEnter:
		text := m.input.Value()
		// A skill typed in full is a message, and is sent.
		if it, ok := m.menu.selected(); ok && (!it.skill || text != it.value) {
			return m, m.choose(it)
		}
		m.menu.close()
		if text == "" && m.focus != "" {
			m.opened[m.focus] = !m.isOpen(m.focus)
			return m, nil
		}
		if docked && q.Kind == "reply" && strings.TrimSpace(text) != "" {
			m.input.Reset()
			return m, m.answer(qm, q, Answer{Action: "reply", Text: strings.TrimSpace(text)})
		}
		if unknownCommand(text) {
			// The words stay in the input, to be put right.
			m.notice = "Unknown command " + firstWord(text) + ". Type / to see the commands and skills."
			return m, nil
		}
		command := isCommand(firstWord(text))
		if m.creating && !command {
			return m, m.submit(text)
		}
		m.input.Reset()
		m.input.SetHeight(1)
		m.notice = ""
		if command {
			return m, m.run(strings.TrimSpace(text))
		}
		return m, m.submit(text)
	case tea.KeyRunes:
		if m.focus != "" && m.input.Value() == "" && string(k.Runes) == "x" {
			return m, m.stopPicked()
		}
		m.focus = ""
		if docked && m.input.Value() == "" {
			if cmd, ok := m.dockKey(q, qm, string(k.Runes)); ok {
				return m, cmd
			}
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	m.resizeInput()
	wasSlash := m.menu.kind == menuCommands
	m.refreshMenu()
	if m.menu.kind == menuCommands && !wasSlash {
		// Skills change while the terminal is open: the menu shows those it
		// has, then the server's.
		cmd = tea.Batch(cmd, m.readSkills())
	}
	return m, cmd
}

// resizeInput makes the input as tall as what is written in it.
func (m *model) resizeInput() {
	m.input.SetHeight(min(max(m.input.LineCount(), 1), 8))
}

// startAgent leads a new session: the command line's agent, else the
// harness's, else the server's own coordinator ("").
func (m *model) startAgent() string {
	if m.o.Agent != "" {
		return m.o.Agent
	}
	return m.harness.Agent
}

// target is the server, naming the current directory only while the session's
// agents work in it.
func (m *model) target() Target {
	t := m.o.Backend.Target()
	if m.noFolder {
		t.Workdir = ""
	}
	return t
}

// checkLead falls back to the coordinator when the harness names a main
// agent this server does not have: a harness is one person's, and servers
// have agents of their own.
func (m *model) checkLead() {
	if m.o.Agent != "" || m.nextAgent == "" || len(m.agents) == 0 {
		return
	}
	for _, a := range m.agents {
		if a.Name == m.nextAgent {
			return
		}
	}
	m.notice = "This server has no @" + m.nextAgent + ", so its coordinator leads."
	m.nextAgent = ""
}

// settleSent stops showing the message on its way once the session has it.
func (m *model) settleSent() {
	if m.sending == "" {
		return
	}
	for i := len(m.tr.session.Messages) - 1; i >= 0; i-- {
		msg := m.tr.session.Messages[i]
		if msg.ID == m.sentAfter {
			return
		}
		if msg.Author.Kind != "agent" && strings.TrimSpace(msg.Text) == m.sending {
			m.sending = ""
			return
		}
	}
}

// pick moves the focus down the item: the main agent, then each subagent. It
// reports false when nothing works.
func (m *model) pick() bool {
	if !m.tr.busy() {
		return false
	}
	ids := []string{mainItem}
	for _, a := range m.tr.team() {
		ids = append(ids, a.id)
	}
	next := 0
	for i, id := range ids {
		if id == m.focus {
			next = (i + 1) % len(ids)
		}
	}
	m.focus = ids[next]
	return true
}

// isOpen reports whether the line id shows its work.
func (m *model) isOpen(id string) bool {
	if open, ok := m.opened[id]; ok {
		return open
	}
	return m.expandAll
}

// dockKey answers the docked question with one key.
func (m *model) dockKey(q Question, msg Message, key string) (tea.Cmd, bool) {
	switch q.Kind {
	case "approval":
		switch strings.ToLower(key) {
		case "y":
			return m.answer(msg, q, Answer{Action: "approve"}), true
		case "n":
			return m.answer(msg, q, Answer{Action: "deny"}), true
		}
	case "choice":
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			i := int(key[0] - '1')
			if i < len(q.Options) {
				return m.answer(msg, q, Answer{Action: "choose", Choice: q.Options[i]}), true
			}
		}
	}
	return nil, false
}

// refreshMenu opens the menu the input asks for: commands and skills after a
// leading slash, agents after an @.
func (m *model) refreshMenu() {
	text := m.input.Value()
	if m.menu.kind == menuAgents || m.menu.kind == menuInstall || m.menu.kind == menuLead || m.menu.kind == menuConfig || m.menu.kind == menuSessions || m.menu.kind == menuContexts {
		if text == "" {
			return
		}
		m.menu.close()
	}
	if strings.HasPrefix(text, "/") && !strings.ContainsAny(text, " \n") {
		m.menu = menu{kind: menuCommands, items: m.slashItems(text)}
		return
	}
	if word, _, ok := mentionAt(text); ok {
		m.menu = menu{kind: menuMention, items: agentItems(m.subagents(), word)}
		return
	}
	m.menu.close()
}

// complete fills the input with a menu item.
func (m *model) complete(it menuItem) {
	switch m.menu.kind {
	case menuCommands:
		m.input.SetValue(it.value)
		if it.skill {
			// What the skill is for comes after its name.
			m.input.SetValue(it.value + " ")
		}
	case menuMention:
		text := m.input.Value()
		if _, at, ok := mentionAt(text); ok {
			m.input.SetValue(text[:at] + "@" + it.value + " ")
		}
	}
	m.input.CursorEnd()
	m.menu.close()
}

// choose acts on the selected menu item.
func (m *model) choose(it menuItem) tea.Cmd {
	kind := m.menu.kind
	if kind == menuMention || it.skill {
		m.complete(it)
		return nil
	}
	if kind == menuConfig {
		return m.configure(it.value)
	}
	m.menu.close()
	switch kind {
	case menuCommands:
		m.input.Reset()
		return m.run(it.value)
	case menuAgents:
		// The person asks for a subagent; the main agent brings it in.
		m.input.SetValue("@" + it.value + " ")
		m.input.CursorEnd()
	case menuInstall:
		return m.installAgents()
	case menuLead:
		m.chooseLead(it.value)
	case menuSessions:
		return m.open(it.value)
	case menuContexts:
		return m.switchTo(it.value)
	}
	return nil
}

// run runs a slash command.
func (m *model) run(line string) tea.Cmd {
	switch firstWord(line) {
	case "/new":
		m.closeStream()
		m.tr.reset()
		m.sessionID = ""
		m.gen++
		m.creating, m.sending = false, ""
		m.focus = ""
		m.nextAgent, m.autoApproval, m.noFolder = m.startAgent(), m.harness.AutoApproval, m.harness.NoFolder
		m.checkLead()
		return tea.Println(styleMuted.Render("── New session ──") + "\n")
	case "/sessions":
		return m.listSessions()
	case "/agents":
		team := m.subagents()
		if len(team) == 0 {
			m.notice = m.paint.name(m.lead()) + " works alone here."
			item := menuItem{label: "Add built-in agents", does: "writing, analysis, code and reviews", value: "core"}
			if m.o.Backend.Target().NoAgent {
				m.notice = "No agent yet."
				item = menuItem{label: "Add the coordinator", does: "answers you, and helps set up the rest", value: "coordinator"}
			}
			m.menu = menu{kind: menuInstall, items: []menuItem{item}}
			return nil
		}
		m.menu = menu{kind: menuAgents, items: agentItems(team, "")}
		return nil
	case "/config":
		m.openConfig(0)
		return nil
	case "/approvals":
		return m.toggleApproval()
	case "/compact":
		return m.compact()
	case "/context":
		if m.o.Contexts == nil || m.o.Switch == nil {
			m.notice = "This terminal cannot switch servers."
			return nil
		}
		list, err := m.o.Contexts()
		if err != nil {
			m.notice = err.Error()
			return nil
		}
		items := make([]menuItem, 0, len(list))
		current := m.o.Backend.Target().Context
		for _, c := range list {
			does := c.Address
			if c.Name == current {
				does += " · current"
			}
			items = append(items, menuItem{label: c.Name, does: does, value: c.Name})
		}
		m.menu = menu{kind: menuContexts, items: items}
		return nil
	case "/stop":
		if !m.tr.busy() {
			m.notice = "Nothing is running."
			return nil
		}
		return m.stop()
	case "/web":
		return m.browse(m.o.Backend.ConsoleURL(m.sessionID))
	case "/help":
		return tea.Println(help() + "\n")
	case "/quit", "/exit":
		return tea.Quit
	}
	return nil
}

// switchTo connects the terminal to another context's server. The session
// on the old server keeps going there.
func (m *model) switchTo(name string) tea.Cmd {
	m.switchSelection++
	selection := m.switchSelection
	if name == m.o.Backend.Target().Context {
		if m.switching {
			m.pending--
			m.switching = false
		}
		return nil
	}
	if !m.switching {
		m.pending++
		m.switching = true
	}
	return func() tea.Msg {
		b, err := m.o.Switch(m.ctx, name)
		return switchedMsg{selection: selection, backend: b, err: err}
	}
}

func help() string {
	var b strings.Builder
	b.WriteString(styleBold.Render("Keys") + "\n")
	for _, k := range [][2]string{
		{"enter", "Send"}, {"alt+enter", "New line"}, {"@", "Ask for a subagent"}, {"/", "Commands and skills"},
		{"shift+tab", "Switch approvals"}, {"tab", "Pick an agent at work"}, {"enter", "Open or close the picked agent's work"},
		{"x", "Stop the picked agent alone"}, {"ctrl+o", "Open or close all work"},
		{"esc", "Stop all work"}, {"ctrl+c twice", "Leave"},
	} {
		b.WriteString("  " + keys(fmt.Sprintf("%-12s", k[0]), k[1]) + "\n")
	}
	b.WriteString(styleBold.Render("Commands") + "\n")
	for _, c := range commands {
		b.WriteString("  " + keys(fmt.Sprintf("%-12s", c.name), c.does) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// ── view ────────────────────────────────────────────────────────────

func (m *model) View() string {
	if m.fatal != nil {
		return ""
	}
	var parts []string
	if rows := m.working(); rows != "" {
		parts = append(parts, rows)
	}
	if q, qm, ok := m.tr.question(); ok && !m.later[q.ID] {
		parts = append(parts, m.paint.dock(q, qm))
	}
	width := m.paint.width
	parts = append(parts, rule(width), m.input.View(), rule(width))
	if v := m.menu.view(width); v != "" {
		parts = append(parts, v)
	}
	session := m.tr.session
	if m.sessionID == "" {
		session.AutoApproval = m.autoApproval
	}
	parts = append(parts, m.paint.status(m.target(), session, m.sessionID != ""))
	switch {
	case m.notice != "":
		parts = append(parts, "  "+styleWarning.Render(m.notice))
	case m.menu.kind == menuConfig:
		parts = append(parts, m.paint.hints([2]string{"↑↓", "move"}, [2]string{"enter", "change"}, [2]string{"esc", "close"}))
	case m.takes() != "":
		parts = append(parts, "  "+styleMuted.Render(ansi.Truncate("Takes: "+m.takes(), max(width-2, 10), "…")))
	case m.input.Value() != "" || m.menu.open():
	case m.focus == mainItem:
		parts = append(parts, m.paint.hints([2]string{"tab", "next agent"}, [2]string{"enter", "open or close"}, [2]string{"x", "stop everything"}, [2]string{"esc", "back"}))
	case m.focus != "":
		parts = append(parts, m.paint.hints([2]string{"tab", "next agent"}, [2]string{"enter", "open or close"}, [2]string{"x", "stop it alone"}, [2]string{"esc", "back"}))
	case m.tr.busy():
		parts = append(parts, m.paint.hints([2]string{"tab", "pick an agent"}, [2]string{"ctrl+o", "open or close all"}, [2]string{"esc", "stop"}))
	default:
		parts = append(parts, m.paint.hints([2]string{"/", "commands"}, [2]string{"@", "subagents"}, [2]string{"/config", "harness"}, [2]string{"shift+tab", "approvals"}, [2]string{"ctrl+c", "quit"}))
	}
	return strings.Join(parts, "\n")
}

// working is what goes on above the input: the answer so far, messages that
// wait for it, and the one item that holds the main agent and its subagents.
func (m *model) working() string {
	view := teamView{open: m.isOpen, focus: m.focus, stopping: m.stopping, now: m.now(), frame: m.frame}
	var live *liveRun
	author := m.lead()
	if running, ok := m.tr.running(); ok && running.Author.Kind == "agent" {
		live, author = m.tr.live[running.Run], running.Author.Name
	}
	var item []string
	switch {
	case m.tr.busy():
		team := m.tr.team()
		item = append(m.paint.main(author, live, team, view), m.paint.team(team, view)...)
	case m.sending != "":
		item = m.paint.main(author, nil, nil, view)
	case m.pending > 0:
		item = []string{styleMuted.Render(thinkingFrames[m.frame%len(thinkingFrames)] + " …")}
	default:
		// The main agent waits on the person: what it did stays in view.
		item = m.paint.team(m.tr.team(), view)
	}
	var waits []string
	for _, w := range m.tr.after() {
		if w.Author.Kind != "agent" {
			waits = append(waits, m.paint.queued(w.Text))
		}
	}
	if m.sending != "" {
		if m.tr.busy() {
			waits = append(waits, m.paint.queued(m.sending))
		} else {
			waits = append(waits, m.paint.person(Message{Text: m.sending}))
		}
	}
	room := 1 << 20
	if h := m.paint.height; h > 0 {
		// The input, its rules, the status line and the keys stay in view.
		room = max(h-8-m.input.Height(), 6)
		item = fit(item, max(room*2/3, 4))
		waits = fit(waits, 4)
		room = max(room-len(item)-len(waits), 3)
	}
	var parts []string
	if live != nil {
		if text := m.paint.writing(live, room); text != "" {
			parts = append(parts, text, "")
		}
	}
	parts = append(append(parts, waits...), item...)
	return strings.Join(parts, "\n")
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
