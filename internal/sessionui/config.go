package sessionui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Harness is how a person has the terminal run the agents: who leads, who
// decides tool calls, and what the agents may see. The zero value is the
// default for every machine.
type Harness struct {
	// Agent leads new sessions. Empty is the workspace's coordinator.
	Agent string
	// AutoApproval lets the approval agent decide tool calls in new
	// sessions. Off, the person decides.
	AutoApproval bool
	// NoFolder keeps the current directory from agents on a local server.
	NoFolder bool
	// OpenWork shows every step and subagent opened.
	OpenWork bool
}

// Rows of /config, as a menu item's value names them.
const (
	configAgent     = "agent"
	configTeam      = "team"
	configModel     = "model"
	configApprovals = "approvals"
	configFolder    = "folder"
	configTools     = "tools"
	configWork      = "work"
	configServer    = "server"
	configMore      = "more"
)

// lead is the main agent: the open session's, else who leads the next one.
func (m *model) lead() string {
	switch {
	case m.sessionID != "" && m.tr.session.Agent != "":
		return m.tr.session.Agent
	case m.nextAgent != "":
		return m.nextAgent
	}
	return m.coordinator()
}

// coordinator is the workspace's own main agent.
func (m *model) coordinator() string {
	for _, a := range m.agents {
		if a.Coordinator {
			return a.Name
		}
	}
	// A workspace may have agents of its own and no coordinator: the server
	// then has the first of them answer.
	if len(m.agents) > 0 && !slices.ContainsFunc(m.agents, func(a Agent) bool { return a.Name == "humagen" }) {
		return m.agents[0].Name
	}
	return "humagen"
}

// subagents are the agents the main agent may bring in.
func (m *model) subagents() []Agent {
	lead := m.lead()
	out := make([]Agent, 0, len(m.agents))
	for _, a := range m.agents {
		if a.Name != lead && !a.Coordinator {
			out = append(out, a)
		}
	}
	return out
}

// configItems are the rows of /config: what each part of the harness is now.
func (m *model) configItems() []menuItem {
	h, t := m.harness, m.o.Backend.Target()
	lead := h.Agent
	if lead == "" {
		lead = m.coordinator()
	}
	model := "chosen by the server"
	for _, a := range m.agents {
		if a.Name == lead && a.Model != "" {
			model = a.Model
		}
	}
	if t.NoModel {
		model = "none yet"
	}
	main := m.paint.name(lead)
	if t.NoAgent {
		main = "none yet · enter adds the coordinator"
	}
	team := "none yet · enter adds some"
	if t.NoAgent {
		team = "none yet"
	}
	if n := len(m.subagents()); n == 1 {
		team = "1 agent"
	} else if n > 1 {
		team = fmt.Sprintf("%d agents", n)
	}
	approvals := "you decide"
	if h.AutoApproval {
		approvals = "the approval agent decides"
	}
	folder := "none · this server's agents work in its sandbox"
	switch {
	case t.Workdir != "" && h.NoFolder:
		folder = "not shared"
	case t.Workdir != "":
		folder = shortPath(t.Workdir)
	}
	tools := "chosen by the server"
	if t.Local {
		host := t.HostTools
		if m.hostTools != nil {
			host = *m.hostTools
		}
		tools = "in a sandbox, with Docker"
		if host {
			tools = "on this machine, unprotected"
		}
		if host != t.HostTools {
			tools += " · after a restart"
		}
	}
	work := "one line · ctrl+o opens it"
	if h.OpenWork {
		work = "every step"
	}
	return []menuItem{
		{label: "Main agent", does: main, value: configAgent},
		{label: "Subagents", does: team, value: configTeam},
		{label: "Model", does: model, value: configModel},
		{label: "Approvals", does: approvals, value: configApprovals},
		{label: "Folder", does: folder, value: configFolder},
		{label: "Tools run", does: tools, value: configTools},
		{label: "Agents' work", does: work, value: configWork},
		{label: "Server", does: t.Context + " · " + storageName(t.Storage), value: configServer},
		{label: "More", does: "workspace settings in the console", value: configMore},
	}
}

// openConfig opens /config on the row it was left on.
func (m *model) openConfig(row int) {
	m.menu = menu{kind: menuConfig, items: m.configItems(), sel: row}
}

// configure acts on a row of /config. A row with two values changes in place
// and is saved; the others open what they name.
func (m *model) configure(row string) tea.Cmd {
	sel := m.menu.sel
	h := m.harness
	switch row {
	case configAgent:
		if m.o.Backend.Target().NoAgent {
			m.menu.close()
			return m.run("/agents")
		}
		if len(m.agents) == 0 {
			m.notice = "This workspace lists no agents."
			return nil
		}
		m.menu = menu{kind: menuLead, items: agentItems(m.agents, "")}
		return nil
	case configTeam:
		m.menu.close()
		return m.run("/agents")
	case configModel:
		m.menu.close()
		return m.browse(m.o.Backend.ConsolePage("/settings/providers"))
	case configServer:
		m.menu.close()
		return m.run("/context")
	case configMore:
		m.menu.close()
		return m.browse(m.o.Backend.ConsolePage("/settings"))
	case configApprovals:
		h.AutoApproval = !h.AutoApproval
	case configFolder:
		if m.o.Backend.Target().Workdir == "" {
			m.notice = "Agents reach a folder only on a local server whose tools run on this machine."
			return nil
		}
		h.NoFolder = !h.NoFolder
	case configTools:
		m.toggleTools()
		m.openConfig(sel)
		return nil
	case configWork:
		h.OpenWork = !h.OpenWork
	}
	m.save(h)
	m.openConfig(sel)
	return nil
}

// toggleTools moves where the local server runs agents' tools, from its next
// start. It never restarts the server: work and sessions kept in memory
// would go with it.
func (m *model) toggleTools() {
	t := m.o.Backend.Target()
	if !t.Local {
		m.notice = "This server chooses where its tools run."
		return
	}
	host := !t.HostTools
	if m.hostTools != nil {
		host = !*m.hostTools
	}
	if err := m.o.Backend.SetHostTools(host); err != nil {
		m.notice = err.Error()
		return
	}
	m.hostTools = &host
	m.notice = ""
	if host != t.HostTools {
		m.notice = "Holds once the server restarts: humagen server stop, then humagen."
	}
}

// installAgents adds built-in agents and lists the agents again.
func (m *model) installAgents() tea.Cmd {
	m.pending++
	m.notice = "Adding agents."
	added := "Added. The main agent can bring them in from your next message."
	if m.o.Backend.Target().NoAgent {
		added = "Added. The coordinator answers your next message."
	}
	return m.serverCommand(false, func(backend Backend) tea.Msg {
		if err := backend.InstallAgents(m.ctx); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{notice: added, agents: true}
	})
}

// chooseLead makes agent lead new sessions.
func (m *model) chooseLead(agent string) {
	h := m.harness
	h.Agent = agent
	if agent == m.coordinator() {
		h.Agent = ""
	}
	m.save(h)
	m.nextAgent = h.Agent
	if m.sessionID != "" && m.notice == "" {
		m.notice = m.paint.name(agent) + " leads your next session. This one keeps its main agent."
	}
	m.openConfig(0)
}

// save keeps the harness for this terminal and the next ones. One that could
// not be written still holds for this terminal, and the notice says so.
func (m *model) save(h Harness) {
	later := false
	if h.AutoApproval != m.harness.AutoApproval || h.NoFolder != m.harness.NoFolder {
		if later = m.sessionID != ""; !later {
			m.autoApproval, m.noFolder = h.AutoApproval, h.NoFolder
		}
	}
	if h.OpenWork != m.harness.OpenWork {
		m.expandAll, m.opened = h.OpenWork, map[string]bool{}
	}
	m.harness = h
	m.notice = ""
	if later {
		m.notice = "Holds from your next session. This one keeps what it has."
	}
	if m.o.SaveHarness == nil {
		return
	}
	if err := m.o.SaveHarness(h); err != nil {
		m.notice = "Used for this terminal only: " + err.Error()
	}
}

// browse opens a console address, or says it where no browser opens.
func (m *model) browse(url string) tea.Cmd {
	if m.o.OpenURL == nil {
		m.notice = "Open " + url
		return nil
	}
	return func() tea.Msg {
		if m.o.OpenURL(url) != nil {
			return doneMsg{notice: "Open " + url, local: true}
		}
		return doneMsg{notice: "Opened " + strings.TrimPrefix(strings.TrimPrefix(url, "http://"), "https://"), local: true}
	}
}
