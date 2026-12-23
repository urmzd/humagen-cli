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
	// lead is the open session's main agent. It speaks as plain text; any
	// other agent is named.
	lead string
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
		words := "Sessions are kept in memory and end when the server stops."
		if t.Local {
			words += " Set HUMAGEN_POSTGRES_URL to keep them."
		}
		note := ansi.Wrap(words, max(p.width-4, 20), "")
		panel += "\n" + indent(styleWarning.Render(note), "  ")
	}
	if t.NotReady != "" {
		panel += "\n" + indent(styleWarning.Render(ansi.Wrap(t.NotReady, max(p.width-4, 20), "")), "  ")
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

// name is what people call an agent: its display name, else its handle as
// words.
func (p *painter) name(agent string) string {
	if n := p.names[agent]; n != "" {
		return n
	}
	words := strings.FieldsFunc(agent, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// header is the line that names an agent other than the main one.
func (p *painter) header(a Author) string {
	name := a.Display
	if name == "" {
		name = p.name(a.Name)
	}
	return p.agentStyle(a.Name).Render(markCell + " " + name)
}

// finished is a finished message in the scrollback. The main agent's work is
// one line, with the subagents it brought in under it, then its answer. open
// shows every step, for a person who opened them.
func (p *painter) finished(m printable, open bool) string {
	if m.Author.Kind != "agent" {
		return p.person(m.Message)
	}
	var rows []string
	if m.Author.Name != p.lead {
		rows = append(rows, p.header(m.Author))
	}
	if own := ownSteps(m.tools); open {
		for _, c := range own {
			rows = append(rows, "  "+p.step(c, 0))
		}
	} else if text, failed := workLine(own); text != "" {
		line := "  " + styleMuted.Render("· "+text)
		if failed > 0 {
			line += "  " + styleDanger.Render(fmt.Sprintf("%d failed", failed))
		}
		rows = append(rows, ansi.Truncate(line, max(p.width-1, 10), "…"))
	}
	rows = append(rows, p.team(m.team, teamView{open: func(string) bool { return open }})...)
	if text := strings.TrimSpace(m.Text); text != "" {
		if len(rows) > 0 && m.Author.Name == p.lead {
			rows = append(rows, "")
		}
		rows = append(rows, p.answer(text))
	}
	switch m.Status {
	case statusFailed:
		reason := m.Error
		if reason == "" {
			reason = "The run failed."
		}
		rows = append(rows, styleDanger.Render("  ✗ "+reason))
	case statusStopped:
		rows = append(rows, styleMuted.Render("  ■ Stopped"))
	}
	return strings.Join(rows, "\n")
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

// writing is what the answer says so far, its latest lines when it is longer
// than room.
func (p *painter) writing(r *liveRun, room int) string {
	text := strings.TrimSpace(r.text.String())
	if text == "" {
		return ""
	}
	lines := strings.Split(ansi.Wrap(text, p.bodyWidth(), ""), "\n")
	if len(lines) > room {
		lines = append([]string{styleMuted.Render("…")}, lines[len(lines)-room+1:]...)
	}
	return indent(strings.Join(lines, "\n"), "  ")
}

// queued is a message that waits for the answer before it.
func (p *painter) queued(text string) string {
	return styleMuted.Render(ansi.Truncate("› "+oneLine(text), max(p.width-1, 10), "…"))
}

// dock is the question a run waits on, with its keys.
func (p *painter) dock(q Question, m Message) string {
	name := m.Author.Name
	if q.Agent != "" {
		name = q.Agent
	}
	who := p.name(name)
	if name == m.Author.Name && m.Author.Display != "" {
		who = m.Author.Display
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
		lines = append(lines, "", keys("n", "Decline")+"   "+keys("y", "Approve")+"   "+keys("esc", "Later"))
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
		if u := s.Usage; u.ContextWindow > 0 && u.ContextTokens > 0 {
			parts = append(parts, fmt.Sprintf("context %d%%", min(100*u.ContextTokens/u.ContextWindow, 100)))
		}
	}
	line := styleMuted.Render(strings.Join(parts, styleMuted.Render(" · ")))
	return "  " + ansi.Truncate(line, p.width-2, "…")
}

// hints is one line of keys, cut to the width.
func (p *painter) hints(pairs ...[2]string) string {
	out := make([]string, 0, len(pairs))
	for _, k := range pairs {
		out = append(out, keys(k[0], k[1]))
	}
	return "  " + ansi.Truncate(strings.Join(out, styleMuted.Render(" · ")), max(p.width-2, 10), "…")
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
