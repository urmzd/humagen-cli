package sessionui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Options start the terminal.
type Options struct {
	Backend Backend
	// Resume is a session to open.
	Resume string
	// Continue opens the person's latest session.
	Continue bool
	// Agent answers a new session. Empty lets the server choose.
	Agent string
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
		session Session
		notice  string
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
	sessionsMsg struct {
		list []Summary
		err  error
	}
	doneMsg struct {
		notice string
		err    error
		reload bool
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

	// nextAgent answers the next new session.
	nextAgent string
	// autoApproval is the approval mode for a session not yet created.
	autoApproval bool

	menu  menu
	later map[string]bool
	// expandAll opens every agent item; opened overrides it per item, by
	// tool call id. focus is the item tab picked.
	expandAll bool
	opened    map[string]bool
	focus     string
	pending   int
	frame     int
	ticking   bool
	welcomed  bool
	notice    string
	quitAt    time.Time
	fatal     error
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
	return &model{
		ctx: ctx, o: o, now: now,
		paint:     &painter{width: 80, hues: map[string]float64{}, names: map[string]string{}},
		input:     in,
		tr:        newTranscript(now),
		nextAgent: o.Agent,
		later:     map[string]bool{},
		opened:    map[string]bool{},
	}
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{textarea.Blink, m.load()}
	switch {
	case m.o.Resume != "":
		cmds = append(cmds, m.open(m.o.Resume))
	case m.o.Continue:
		cmds = append(cmds, m.latest())
	case strings.TrimSpace(m.o.Prompt) != "":
		cmds = append(cmds, m.submit(m.o.Prompt))
	}
	return tea.Batch(cmds...)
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
	id, agent, auto := m.sessionID, m.nextAgent, m.autoApproval
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		if id != "" {
			s, err := backend.Send(m.ctx, id, text, "")
			return openedMsg{session: s, err: err}
		}
		s, err := backend.Create(m.ctx, text, agent)
		if err == nil && auto {
			if err = backend.SetApproval(m.ctx, s.ID, true); err == nil {
				s.AutoApproval = true
			}
		}
		return openedMsg{session: s, err: err, created: true}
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
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		if err := backend.Answer(m.ctx, msg.Run, q.ID, a); err != nil {
			return doneMsg{err: err}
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
		return doneMsg{notice: "Stopping the session's work.", reload: true}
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

func (m *model) handoff(agent string) tea.Cmd {
	if m.sessionID == "" {
		m.nextAgent = agent
		m.notice = "@" + agent + " answers your first message."
		return nil
	}
	id := m.sessionID
	m.pending++
	return m.serverCommand(true, func(backend Backend) tea.Msg {
		s, err := backend.Handoff(m.ctx, id, agent)
		if err != nil {
			return doneMsg{err: err}
		}
		return openedMsg{session: s, notice: "@" + agent + " answers this session now."}
	})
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
	if m.pending > 0 || m.tr.busy() {
		return true
	}
	for _, c := range m.tr.session.Children {
		if c.Status == statusWorking {
			return true
		}
	}
	return false
}

func (m *model) closeStream() {
	if m.stream != nil {
		_ = m.stream.Close()
		m.stream = nil
	}
}

// ── update ──────────────────────────────────────────────────────────

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if reply, ok := msg.(serverReply); ok {
		if reply.contextGen != m.contextGen {
			return m, nil
		}
		if reply.sessionScoped && reply.sessionGen != m.gen {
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
			return m, tea.Println(m.paint.welcome(m.o.Backend.Target()))
		}
		return m, nil
	case tea.KeyMsg:
		return m.key(msg)
	case loadedMsg:
		if msg.err != nil {
			m.notice = "Could not list agents: " + msg.err.Error()
		}
		m.agents = msg.agents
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
		if msg.err != nil {
			m.notice = msg.err.Error()
			if msg.created && msg.session.ID != "" {
				return m, m.show(msg.session)
			}
			return m, nil
		}
		if msg.notice != "" {
			m.notice = msg.notice
		}
		return m, m.show(msg.session)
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
		cmds := []tea.Cmd{tea.Sequence(m.print(m.tr.apply(msg.event))...), next(msg.gen, m.stream)}
		if m.animating() {
			cmds = append(cmds, m.tick())
		}
		return m, tea.Batch(cmds...)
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
		m.creating = false
		m.contextGen++
		m.pending = 0
		m.o.Backend = msg.backend
		m.agents = nil
		m.paint.hues, m.paint.names = map[string]float64{}, map[string]string{}
		m.opened, m.focus = map[string]bool{}, ""
		m.notice = ""
		return m, tea.Batch(tea.Println(m.paint.welcome(msg.backend.Target())), m.load())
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
		items := make([]menuItem, 0, len(msg.list))
		for _, s := range msg.list {
			title := s.Title
			if title == "" {
				title = "Untitled"
			}
			does := s.Agent + " · " + ago(m.now().Sub(s.UpdatedAt))
			if s.WaitingOnYou {
				does = "waiting on you · " + does
			}
			items = append(items, menuItem{label: title, does: does, value: s.ID})
		}
		m.menu = menu{kind: menuSessions, items: items}
		return m, nil
	case doneMsg:
		m.pending = max(m.pending-1, 0)
		if msg.err != nil {
			m.notice = msg.err.Error()
			return m, nil
		}
		if msg.notice != "" {
			m.notice = msg.notice
		}
		if msg.reload && m.sessionID != "" {
			return m, m.open(m.sessionID)
		}
		return m, nil
	case tickMsg:
		m.ticking = false
		m.frame++
		if m.animating() {
			return m, m.tick()
		}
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
		m.opened, m.focus = map[string]bool{}, ""
		cmds = append(cmds, m.watch(m.gen, s.ID, ""))
	}
	cmds = append(cmds, tea.Sequence(m.print(m.tr.apply(Event{Kind: "session", Session: &s}))...))
	if m.animating() {
		cmds = append(cmds, m.tick())
	}
	return tea.Batch(cmds...)
}

func (m *model) reconnect(gen int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return reconnectMsg{gen: gen} })
}

// print writes finished messages to the scrollback, one blank line apart.
func (m *model) print(done []printable) []tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(done))
	for _, p := range done {
		cmds = append(cmds, tea.Println(m.paint.finished(p)+"\n"))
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
		if it, ok := m.menu.selected(); ok {
			return m, m.choose(it)
		}
		text := m.input.Value()
		if text == "" && m.focus != "" {
			m.opened[m.focus] = !m.isOpen(m.focus)
			return m, nil
		}
		if docked && q.Kind == "reply" && strings.TrimSpace(text) != "" {
			m.input.Reset()
			return m, m.answer(qm, q, Answer{Action: "reply", Text: strings.TrimSpace(text)})
		}
		if m.creating && !strings.HasPrefix(strings.TrimSpace(text), "/") {
			return m, m.submit(text)
		}
		m.input.Reset()
		m.input.SetHeight(1)
		m.notice = ""
		if strings.HasPrefix(strings.TrimSpace(text), "/") {
			return m, m.run(strings.TrimSpace(text))
		}
		return m, m.submit(text)
	case tea.KeyRunes:
		if docked && m.input.Value() == "" {
			if cmd, ok := m.dockKey(q, qm, string(k.Runes)); ok {
				return m, cmd
			}
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	m.input.SetHeight(min(max(m.input.LineCount(), 1), 8))
	m.refreshMenu()
	return m, cmd
}

// pick moves the focus to the next agent item. It reports false when there
// is none to pick.
func (m *model) pick() bool {
	calls := m.tr.agentCalls()
	if len(calls) == 0 {
		return false
	}
	next := 0
	for i, c := range calls {
		if c.id == m.focus {
			next = (i + 1) % len(calls)
		}
	}
	m.focus = calls[next].id
	return true
}

// isOpen reports whether the agent item of call id shows its work.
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

// refreshMenu opens the menu the input asks for: commands after a leading
// slash, agents after an @.
func (m *model) refreshMenu() {
	text := m.input.Value()
	if m.menu.kind == menuAgents || m.menu.kind == menuSessions || m.menu.kind == menuContexts {
		if text == "" {
			return
		}
		m.menu.close()
	}
	if strings.HasPrefix(text, "/") && !strings.ContainsAny(text, " \n") {
		m.menu = menu{kind: menuCommands, items: commandItems(text)}
		return
	}
	if word, _, ok := mentionAt(text); ok {
		m.menu = menu{kind: menuMention, items: agentItems(m.agents, word)}
		return
	}
	m.menu.close()
}

// complete fills the input with a menu item.
func (m *model) complete(it menuItem) {
	switch m.menu.kind {
	case menuCommands:
		m.input.SetValue(it.value)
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
	if kind == menuMention {
		m.complete(it)
		return nil
	}
	m.menu.close()
	switch kind {
	case menuCommands:
		m.input.Reset()
		return m.run(it.value)
	case menuAgents:
		return m.handoff(it.value)
	case menuSessions:
		return m.open(it.value)
	case menuContexts:
		return m.switchTo(it.value)
	}
	return nil
}

// run runs a slash command.
func (m *model) run(line string) tea.Cmd {
	name, _, _ := strings.Cut(line, " ")
	switch name {
	case "/new":
		m.closeStream()
		m.tr.reset()
		m.sessionID = ""
		m.gen++
		m.creating = false
		m.nextAgent = m.o.Agent
		return tea.Println(styleMuted.Render("── New session ──") + "\n")
	case "/sessions":
		return m.listSessions()
	case "/agents":
		if len(m.agents) == 0 {
			m.notice = "This workspace lists no agents."
			return nil
		}
		m.menu = menu{kind: menuAgents, items: agentItems(m.agents, "")}
		return nil
	case "/approvals":
		return m.toggleApproval()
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
		url := m.o.Backend.ConsoleURL(m.sessionID)
		if m.o.OpenURL == nil || m.o.OpenURL(url) != nil {
			m.notice = "Open " + url
		}
		return nil
	case "/help":
		return tea.Println(help() + "\n")
	case "/quit", "/exit":
		return tea.Quit
	}
	m.notice = "Unknown command " + name + ". Type / to see the commands."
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
		{"enter", "Send"}, {"alt+enter", "New line"}, {"@", "Ask an agent"}, {"/", "Commands"},
		{"shift+tab", "Switch approvals"}, {"tab", "Pick an agent at work"}, {"ctrl+o", "Open or close every agent's work"},
		{"esc", "Stop the session's work"}, {"ctrl+c twice", "Leave"},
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
	running, hasRunning := m.tr.running()
	var live *liveRun
	if hasRunning && running.Author.Kind == "agent" {
		live = m.tr.live[running.Run]
		now := m.now()
		parts = append(parts, m.paint.live(running, live, m.frame, func(c *toolCall) string {
			return m.paint.agentItem(c, m.tr.agentRun(c.agent, running.Run), m.isOpen(c.id), c.id == m.focus, now, m.frame)
		}))
	}
	if rows := m.paint.children(m.tr, m.frame); rows != "" {
		parts = append(parts, rows)
	}
	if m.tr.busy() {
		parts = append(parts, m.paint.working(live, m.now(), m.frame))
	} else if m.pending > 0 {
		parts = append(parts, styleMuted.Render(thinkingFrames[m.frame%len(thinkingFrames)]+" …"))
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
	parts = append(parts, m.paint.status(m.o.Backend.Target(), session, m.sessionID != ""))
	switch {
	case m.notice != "":
		parts = append(parts, "  "+styleWarning.Render(m.notice))
	case m.input.Value() == "" && !m.menu.open() && len(m.tr.agentCalls()) > 0:
		parts = append(parts, itemKeys())
	case m.input.Value() == "" && !m.menu.open():
		parts = append(parts, hints())
	}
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
