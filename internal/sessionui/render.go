package sessionui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// painter draws the terminal's parts at one width.
type painter struct {
	width int
	// height is the window's height. The live part stays within it, so the
	// terminal never scrolls a frame it is redrawing.
	height int
	hues   map[string]float64
	// names are agents' display names, for authors the server sends
	// without one.
	names map[string]string
	// markdown renders agent answers; it is rebuilt when the width changes.
	markdown      *glamour.TermRenderer
	markdownWidth int
	// style is glamour's standard style, "dark" or "light". It is chosen
	// before the program starts: asking the terminal while the program
	// reads its input blocks.
	style string
}

// bodyWidth is the width of indented text.
func (p *painter) bodyWidth() int {
	return max(p.width-4, 20)
}

func (p *painter) agentStyle(name string) lipgloss.Style {
	hue, ok := p.hues[name]
	return lipgloss.NewStyle().Foreground(agentColor(hue, ok)).Bold(true)
}

// welcome is the panel the terminal opens with: the Humagen mark, and which
// server and workspace the session will live on.
func (p *painter) welcome(t Target) string {
	server := t.Context
	if t.Address != "" {
		server += " · " + strings.TrimPrefix(strings.TrimPrefix(t.Address, "http://"), "https://")
	}
	workspace := t.Workspace
	if workspace == "" {
		workspace = "Workspace"
	}
	lines := []string{
		styleBold.Render("Humagen"),
		styleMuted.Render(server),
		styleMuted.Render(workspace + " · " + storageName(t.Storage)),
	}
	if t.Workdir != "" {
		lines = append(lines, styleMuted.Render("Agents work in "+shortPath(t.Workdir)))
	}
	mark := lipgloss.JoinVertical(lipgloss.Left, markLines...)
	body := lipgloss.JoinHorizontal(lipgloss.Top, mark, "   ", lipgloss.JoinVertical(lipgloss.Left, lines...))
	panel := stylePanel.Width(min(p.width-2, 64)).Render("\n" + body + "\n")
	if t.Storage == "memory" {
		note := ansi.Wrap("Sessions are kept in memory and end when the server stops.", max(p.width-4, 20), "")
		panel += "\n" + indent(styleWarning.Render(note), "  ")
	}
	return panel
}

// storageName is how the status line and welcome name a server's storage.
func storageName(s string) string {
	switch s {
	case "postgres":
		return "Postgres"
	case "memory":
		return "Memory"
	case "":
		return "Storage unreported"
	}
	return s
}

// person is a person's message in the scrollback.
func (p *painter) person(m Message) string {
	text := ansi.Wrap(strings.TrimSpace(m.Text), p.bodyWidth(), "")
	return stylePerson.Render("› ") + indent(text, "  ")[2:]
}

// header is the line that names the agent of a message.
func (p *painter) header(name, display, glyph string) string {
	if display == "" {
		display = p.names[name]
	}
	if display == "" {
		display = name
	}
	return p.agentStyle(name).Render(glyph + " " + display)
}

// finished is a finished message in the scrollback.
func (p *painter) finished(m printable) string {
	if m.Author.Kind != "agent" {
		return p.person(m.Message)
	}
	var b strings.Builder
	b.WriteString(p.header(m.Author.Name, m.Author.Display, markCell))
	for _, t := range m.tools {
		b.WriteString("\n" + p.tool(t, 0))
	}
	if text := strings.TrimSpace(m.Text); text != "" {
		b.WriteString("\n" + p.answer(text))
	}
	switch m.Status {
	case statusFailed:
		reason := m.Error
		if reason == "" {
			reason = "The run failed."
		}
		b.WriteString("\n" + styleDanger.Render("  ✗ "+reason))
	case statusStopped:
		b.WriteString("\n" + styleMuted.Render("  ■ Stopped"))
	}
	return b.String()
}

// answer is an agent's finished text, rendered as Markdown.
func (p *painter) answer(text string) string {
	w := p.bodyWidth()
	if p.markdown == nil || p.markdownWidth != w {
		style := p.style
		if style == "" {
			style = "dark"
		}
		r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(w), glamour.WithEmoji())
		if err != nil {
			return indent(ansi.Wrap(text, w, ""), "  ")
		}
		p.markdown, p.markdownWidth = r, w
	}
	out, err := p.markdown.Render(text)
	if err != nil {
		return indent(ansi.Wrap(text, w, ""), "  ")
	}
	return strings.Trim(out, "\n")
}

// tool is one tool call on one line. A call to another agent shows the agent
// in its hue, and while it works, what it is doing.
func (p *painter) tool(t *toolCall, frame int) string {
	return p.toolWith(t, frame, "")
}

func (p *painter) toolWith(t *toolCall, frame int, activity string) string {
	icon := styleSuccess.Render("✓")
	switch t.state {
	case toolRunning:
		icon = styleMuted.Render(thinkingFrames[frame%len(thinkingFrames)])
	case toolFailed:
		icon = styleDanger.Render("✗")
	}
	name := t.name
	if name == "" {
		name = "tool"
	}
	line := "  " + icon + " " + name
	detail := t.args
	if t.agent != "" {
		line = "  " + icon + " " + p.agentStyle(t.agent).Render("@"+t.agent)
		detail = t.title
		if t.state == toolRunning && activity != "" {
			detail = activity
		}
	}
	if detail != "" {
		room := p.width - lipgloss.Width(line) - 3
		if room > 8 {
			line += "  " + styleMuted.Render(ansi.Truncate(oneLine(detail), room, "…"))
		}
	}
	return line
}

// live is the message a run is still writing. item draws a call that
// brought in another agent.
func (p *painter) live(m Message, r *liveRun, frame int, item func(*toolCall) string) string {
	var b strings.Builder
	b.WriteString(p.header(m.Author.Name, m.Author.Display, thinkingFrames[frame%len(thinkingFrames)]))
	if r != nil {
		for _, t := range r.tools {
			if t.agent != "" {
				b.WriteString("\n" + item(t))
				continue
			}
			b.WriteString("\n" + p.tool(t, frame))
		}
		if text := strings.TrimSpace(r.text.String()); text != "" {
			lines := strings.Split(ansi.Wrap(text, p.bodyWidth(), ""), "\n")
			if room := p.liveRoom(b.String()); len(lines) > room {
				lines = append([]string{styleMuted.Render("…")}, lines[len(lines)-room+1:]...)
			}
			b.WriteString("\n" + indent(strings.Join(lines, "\n"), "  "))
		}
	}
	return b.String()
}

// liveRoom is how many lines of a streaming answer fit under above, with
// room left for the input, the status line and the keys.
func (p *painter) liveRoom(above string) int {
	if p.height == 0 {
		return 1 << 20
	}
	return max(p.height-lipgloss.Height(above)-10, 4)
}

// itemLines is how many of its latest lines an expanded agent item shows.
const itemLines = 6

// agentItem is an agent a run brought in. Collapsed, it is one line: the
// agent, what it is doing, and for how long. Expanded, its own tool calls
// and its latest lines follow. Every item streams at once.
func (p *painter) agentItem(t *toolCall, run *liveRun, expanded, focused bool, now time.Time, frame int) string {
	caret := "▸"
	if expanded {
		caret = "▾"
	}
	icon := styleSuccess.Render("✓")
	switch t.state {
	case toolRunning:
		icon = styleMuted.Render(thinkingFrames[frame%len(thinkingFrames)])
	case toolFailed:
		icon = styleDanger.Render("✗")
	}
	name := p.agentStyle(t.agent)
	if focused {
		name = name.Underline(true)
	}
	line := "  " + styleMuted.Render(caret) + " " + icon + " " + name.Render("@"+t.agent)
	var stats []string
	if run != nil {
		if t.state == toolRunning {
			stats = append(stats, elapsed(now.Sub(run.started)))
		}
		if n := len(run.tools); n == 1 {
			stats = append(stats, "1 tool")
		} else if n > 1 {
			stats = append(stats, fmt.Sprintf("%d tools", n))
		}
	}
	tail := ""
	if len(stats) > 0 {
		tail = "  " + styleMuted.Render(strings.Join(stats, " · "))
	}
	detail := t.title
	if run != nil && t.state == toolRunning && run.last != "" {
		detail = run.last
	}
	if room := p.width - lipgloss.Width(line) - lipgloss.Width(tail) - 3; detail != "" && room > 8 && !expanded {
		line += "  " + styleMuted.Render(ansi.Truncate(oneLine(detail), room, "…"))
	}
	line += tail
	if !expanded {
		return line
	}
	var b strings.Builder
	b.WriteString(line)
	if run == nil {
		return b.String()
	}
	for _, c := range run.tools {
		b.WriteString("\n    " + p.tool(c, frame))
	}
	if text := strings.TrimSpace(run.text.String()); text != "" {
		lines := strings.Split(ansi.Wrap(text, max(p.width-8, 20), ""), "\n")
		if len(lines) > itemLines {
			lines = lines[len(lines)-itemLines:]
		}
		b.WriteString("\n" + indent(strings.Join(lines, "\n"), "      "))
	}
	return b.String()
}

// working is the line under a running message: what the run is doing, for
// how long, and how to stop it.
func (p *painter) working(r *liveRun, now time.Time, frame int) string {
	verb := "Working"
	since := now
	if r != nil {
		since = r.started
		if r.thinking {
			verb = "Thinking"
		}
	}
	return styleAccent.Render(thinkingFrames[frame%len(thinkingFrames)]+" "+verb+"…") +
		styleMuted.Render(" "+elapsed(now.Sub(since))+" · esc to stop")
}

// itemKeys teaches the keys of agent items while there are some.
func itemKeys() string {
	return "  " + keys("tab", "pick an agent") + styleMuted.Render(" · ") + keys("enter", "open or close it") + styleMuted.Render(" · ") + keys("ctrl+o", "open or close all")
}

// children is one row for each child session that is still going.
func (p *painter) children(tr *transcript, frame int) string {
	var rows []string
	for _, c := range tr.session.Children {
		if c.Status != statusWorking && c.Status != statusWaiting {
			continue
		}
		glyph := thinkingFrames[frame%len(thinkingFrames)]
		if c.Status == statusWaiting {
			glyph = markCell
		}
		label := c.Agent
		row := "  " + p.agentStyle(c.Agent).Render(glyph+" "+label)
		if c.Status == statusWaiting {
			row += " " + pill("waiting", colorWarning)
		}
		activity := tr.childActivity(c.ID)
		if activity == "" {
			activity = c.Title
		}
		if room := p.width - lipgloss.Width(row) - 3; activity != "" && room > 8 {
			row += "  " + styleMuted.Render(ansi.Truncate(oneLine(activity), room, "…"))
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

// dock is the question a run waits on, with its keys.
func (p *painter) dock(q Question, m Message) string {
	name := m.Author.Name
	if q.Agent != "" {
		name = q.Agent
	}
	who := p.names[name]
	if who == "" && name == m.Author.Name {
		who = m.Author.Label()
	}
	if who == "" {
		who = name
	}
	var lines []string
	switch q.Kind {
	case "approval":
		title := who + " asks to run " + styleBold.Render(toolName(q))
		lines = append(lines, title)
		if q.Tool != nil {
			if args := argumentsLine(q.Tool.Arguments); args != "" {
				lines = append(lines, styleMuted.Render(ansi.Truncate(oneLine(args), p.bodyWidth()-4, "…")))
			}
		}
		if q.Prompt != "" && q.Tool == nil {
			lines = append(lines, ansi.Wrap(q.Prompt, p.bodyWidth()-4, ""))
		}
		lines = append(lines, "", keys("y", "Allow")+"   "+keys("n", "Deny")+"   "+keys("esc", "Later"))
	case "choice":
		lines = append(lines, who+" asks", ansi.Wrap(q.Prompt, p.bodyWidth()-4, ""), "")
		var opts []string
		for i, o := range q.Options {
			if i == 9 {
				break
			}
			opts = append(opts, keys(fmt.Sprint(i+1), o))
		}
		lines = append(lines, strings.Join(opts, "   "), keys("esc", "Later"))
	default:
		lines = append(lines, who+" asks", ansi.Wrap(q.Prompt, p.bodyWidth()-4, ""), "", styleMuted.Render("Type your reply and press enter · esc later"))
	}
	return styleDock.Width(min(p.width-2, 80)).Render(strings.Join(lines, "\n"))
}

func toolName(q Question) string {
	if q.Tool != nil && q.Tool.Name != "" {
		return q.Tool.Name
	}
	return "a tool"
}

// keys is a key and what it does, as the footer and the dock print them.
func keys(key, does string) string {
	return styleBold.Render(key) + " " + styleMuted.Render(does)
}

// status is the line under the input: where the session lives, who decides
// tool calls, and what the session used.
func (p *painter) status(t Target, s Session, hasSession bool) string {
	var parts []string
	server := t.Context
	switch {
	case t.Workdir != "":
		server += " " + shortPath(t.Workdir)
	case t.Address != "":
		server += " " + strings.TrimPrefix(strings.TrimPrefix(t.Address, "http://"), "https://")
	}
	parts = append(parts, server)
	if t.Storage == "memory" {
		parts = append(parts, pill("memory", colorWarning))
	} else {
		parts = append(parts, storageName(t.Storage))
	}
	if s.AutoApproval {
		parts = append(parts, "approvals: auto")
	} else {
		parts = append(parts, "approvals: ask")
	}
	if hasSession {
		if u := s.Usage; u.InputTokens+u.OutputTokens > 0 {
			use := tokens(u.InputTokens+u.OutputTokens) + " tokens"
			if u.CostMicroUSD > 0 {
				use += " · " + fmt.Sprintf("$%.2f", float64(u.CostMicroUSD)/1e6)
			}
			parts = append(parts, use)
		}
	}
	line := styleMuted.Render(strings.Join(parts, styleMuted.Render(" · ")))
	return "  " + ansi.Truncate(line, p.width-2, "…")
}

// hints teaches the keys when the input is empty.
func hints() string {
	return "  " + strings.Join([]string{
		keys("/", "commands"), keys("@", "agents"), keys("shift+tab", "approvals"), keys("ctrl+c", "quit"),
	}, styleMuted.Render(" · "))
}

// shortPath writes a path under the home directory with ~.
func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(os.PathSeparator)); ok {
		return "~" + string(os.PathSeparator) + rest
	}
	return p
}

func tokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func elapsed(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
