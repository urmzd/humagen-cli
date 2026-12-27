package sessionui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// command is a slash command of the terminal.
type command struct {
	name string
	does string
}

// commands are the terminal's slash commands, in menu order.
var commands = []command{
	{"/new", "Start a new session"},
	{"/sessions", "Resume a session"},
	{"/agents", "See the subagents, and ask for one"},
	{"/config", "Define the harness: main agent, model, approvals, folder"},
	{"/approvals", "Switch who decides tool calls: you or the approval agent"},
	{"/compact", "Summarize this session's older messages"},
	{"/context", "Switch to another server: local or hosted"},
	{"/stop", "Stop the session's work"},
	{"/web", "Open this session in the console"},
	{"/help", "Show keys and commands"},
	{"/quit", "Leave Humagen"},
}

// menuKind is what a menu lists.
type menuKind int

const (
	menuNone menuKind = iota
	// menuCommands completes a slash command.
	menuCommands
	// menuMention completes an @agent mention in the input.
	menuMention
	// menuAgents picks a subagent to ask for.
	menuAgents
	// menuLead picks the main agent of new sessions.
	menuLead
	// menuInstall offers agents to a workspace that has no subagents.
	menuInstall
	// menuConfig lists the parts of the harness.
	menuConfig
	// menuSessions picks a session to resume.
	menuSessions
	// menuContexts picks a server.
	menuContexts
)

// menuItem is one row of a menu.
type menuItem struct {
	label string
	does  string
	value string
	// skill says the item starts a message, where a command runs.
	skill bool
}

// menu is the list under the input.
type menu struct {
	kind  menuKind
	items []menuItem
	sel   int
}

func (m *menu) open() bool { return m.kind != menuNone && len(m.items) > 0 }

func (m *menu) close() { *m = menu{} }

func (m *menu) move(d int) {
	if len(m.items) == 0 {
		return
	}
	m.sel = (m.sel + d + len(m.items)) % len(m.items)
}

func (m *menu) selected() (menuItem, bool) {
	if !m.open() {
		return menuItem{}, false
	}
	return m.items[m.sel], true
}

// menuRows is how many rows a menu shows at most.
const menuRows = 9

// view draws the menu, scrolled so the selection shows.
func (m *menu) view(width int) string {
	if !m.open() {
		return ""
	}
	start := 0
	if m.sel >= menuRows {
		start = m.sel - menuRows + 1
	}
	end := min(start+menuRows, len(m.items))
	// A long name runs past the column, so that it does not take the room of
	// what the other rows say.
	labelWidth := 0
	for _, it := range m.items[start:end] {
		if w := ansi.StringWidth(it.label); w <= width/2 {
			labelWidth = max(labelWidth, w)
		}
	}
	var rows []string
	for i := start; i < end; i++ {
		it := m.items[i]
		label := ansi.Truncate(it.label, max(width-2, 1), "…")
		label += strings.Repeat(" ", max(labelWidth-ansi.StringWidth(label), 0))
		row := "  " + label
		if i == m.sel {
			row = styleSelect.Render("› " + label)
		}
		if it.does != "" {
			room := width - ansi.StringWidth(row) - 4
			if room > 8 {
				row += "  " + styleMuted.Render(ansi.Truncate(it.does, room, "…"))
			}
		}
		rows = append(rows, row)
	}
	if below := m.below(end); below != "" {
		rows = append(rows, "  "+styleMuted.Render(ansi.Truncate(below, max(width-2, 1), "…")))
	}
	return strings.Join(rows, "\n")
}

// below counts the commands and skills after the rows shown, so that a
// person who types only a slash sees that there are skills.
func (m *menu) below(end int) string {
	if m.kind != menuCommands {
		return ""
	}
	skills := 0
	for _, it := range m.items[end:] {
		if it.skill {
			skills++
		}
	}
	var parts []string
	if n := len(m.items) - end - skills; n > 0 {
		parts = append(parts, count(n, "more command"))
	}
	if skills > 0 {
		word := "skill"
		if end > 0 && m.items[end-1].skill {
			word = "more skill"
		}
		parts = append(parts, count(skills, word))
	}
	return strings.Join(parts, ", ")
}

// count is a number of things, for example "2 skills".
func count(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return strconv.Itoa(n) + " " + thing + "s"
}

// commandItems are the commands that start with prefix.
func commandItems(prefix string) []menuItem {
	var out []menuItem
	for _, c := range commands {
		if strings.HasPrefix(c.name, prefix) {
			out = append(out, menuItem{label: c.name, does: c.does, value: c.name})
		}
	}
	return out
}

// agentItems are the agents whose name or display name starts with prefix.
func agentItems(agents []Agent, prefix string) []menuItem {
	prefix = strings.ToLower(prefix)
	var out []menuItem
	for _, a := range agents {
		if !strings.HasPrefix(strings.ToLower(a.Name), prefix) && !strings.HasPrefix(strings.ToLower(a.Display), prefix) {
			continue
		}
		label := "@" + a.Name
		does := a.Description
		if a.Display != "" && a.Display != a.Name {
			does = a.Display + ". " + does
		}
		out = append(out, menuItem{label: label, does: strings.TrimSuffix(strings.TrimSpace(does), "."), value: a.Name})
	}
	return out
}

// mentionAt is the @mention the input ends with, without its @, and where
// it starts.
func mentionAt(text string) (string, int, bool) {
	i := strings.LastIndexAny(text, " \n\t")
	word := text[i+1:]
	if !strings.HasPrefix(word, "@") {
		return "", 0, false
	}
	return word[1:], i + 1, true
}
