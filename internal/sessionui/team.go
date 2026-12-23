package sessionui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The main agent answers the session and brings in subagents. The terminal
// draws them as one item: the main agent's line, and its subagents under it
// as a tree, whether the main agent waits for them, handed work to them in
// the background, or they brought in agents of their own.

// mainItem is the main agent's own line, as focus and opened name it.
const mainItem = "main"

// member is one subagent under the main agent.
type member struct {
	// id is the call that brought it in, or its session for work the stream
	// has not shown a call of.
	id      string
	agent   string
	title   string
	reason  string
	session string
	state   toolState
	waiting bool
	// yours is true when it waits on the person at the terminal.
	yours bool
	// background is work the main agent handed over and does not wait for.
	background bool
	run        *liveRun
	took       time.Duration
	// lasts says, for each level down to this one, whether the branch is the
	// last of its siblings.
	lasts []bool
}

// standing is how a call to an agent goes. Work handed over in the
// background goes on after its call has returned.
func (c *toolCall) standing() toolState {
	if c.background && c.run != nil && c.state == toolDone {
		return c.run.state
	}
	return c.state
}

// team is every subagent of the message being written, in the order the main
// agent brought them in, then background work that is still going.
func (t *transcript) team() []member {
	var out []member
	if m, ok := t.running(); ok {
		if r := t.live[m.Run]; r != nil {
			out = t.members(r.tools, nil)
		}
	}
	shown := map[string]bool{}
	for _, m := range out {
		if m.session != "" {
			shown[m.session] = true
		}
	}
	for _, c := range t.session.Children {
		if shown[c.ID] || (c.Status != statusWorking && c.Status != statusWaiting) {
			continue
		}
		out = append(out, member{id: c.ID, agent: c.Agent, title: c.Title, session: c.ID, background: true, waiting: c.Status == statusWaiting, yours: t.yours(c.ID, c.WaitingOnYou), run: t.sessionRun(c.ID), lasts: []bool{true}})
	}
	// Work from an earlier message follows this one's: only the last of the
	// first level closes the tree.
	last := -1
	for i, m := range out {
		if len(m.lasts) == 1 {
			last = i
		}
	}
	for i := range out {
		if len(out[i].lasts) > 0 {
			lasts := append([]bool(nil), out[i].lasts...)
			lasts[0] = i >= last
			out[i].lasts = lasts
		}
	}
	return out
}

// members are the subagents calls brought in, each followed by its own.
func (t *transcript) members(calls []*toolCall, above []bool) []member {
	var agents []*toolCall
	for _, c := range calls {
		if c.agent != "" {
			agents = append(agents, c)
		}
	}
	// A chain of calls is as deep as the server allows; the bound only keeps
	// a stream that names a run as its own caller from recursing.
	if len(above) >= 8 {
		return nil
	}
	var out []member
	for i, c := range agents {
		lasts := append(append([]bool(nil), above...), i == len(agents)-1)
		m := member{id: c.id, agent: c.agent, title: c.title, reason: c.reason, background: c.background, state: c.standing(), run: c.run, took: c.took, lasts: lasts}
		if c.run != nil {
			m.session = c.run.session
			if _, ok := t.asks[m.session]; ok && m.state == toolRunning {
				m.waiting, m.yours = true, t.yours(m.session, false)
			}
			for _, child := range t.session.Children {
				if child.ID == m.session && child.Status == statusWaiting && m.state == toolRunning {
					m.waiting, m.yours = true, t.yours(child.ID, child.WaitingOnYou)
				}
			}
		}
		out = append(out, m)
		if c.run != nil {
			out = append(out, t.members(c.run.tools, lasts)...)
		}
	}
	return out
}

// sessionRun is the latest run of a child session.
func (t *transcript) sessionRun(id string) *liveRun {
	var latest *liveRun
	for _, r := range t.live {
		if r.session == id && (latest == nil || r.started.After(latest.started)) {
			latest = r
		}
	}
	return latest
}

// branch draws the tree's lines before a member, and under it.
func (m member) branch() (at, under string) {
	var b strings.Builder
	for _, last := range m.lasts[:max(len(m.lasts)-1, 0)] {
		if last {
			b.WriteString("  ")
		} else {
			b.WriteString("│ ")
		}
	}
	if len(m.lasts) > 0 && m.lasts[len(m.lasts)-1] {
		return b.String() + "└ ", b.String() + "  "
	}
	return b.String() + "├ ", b.String() + "│ "
}

// teamView is how the item is drawn: what is open, picked and stopping.
type teamView struct {
	open     func(id string) bool
	focus    string
	stopping map[string]bool
	now      time.Time
	frame    int
}

// itemLines is how many of its latest lines an opened subagent shows, and
// itemSteps how many of its latest steps.
const (
	itemLines = 6
	itemSteps = 8
)

// team draws the subagents as a tree, one line each. An opened one is
// followed by its steps and its latest lines.
func (p *painter) team(members []member, v teamView) []string {
	var rows []string
	for _, m := range members {
		at, under := m.branch()
		icon := p.stateIcon(m.state, v.frame)
		if m.waiting {
			icon = styleWarning.Render(markCell)
		}
		name := p.agentStyle(m.agent)
		if v.focus == m.id {
			name = name.Reverse(true)
		}
		line := "  " + styleRule.Render(at) + icon + " " + name.Render(p.name(m.agent))
		var stats []string
		detail := m.title
		switch {
		case v.stopping[m.id] && m.state == toolRunning:
			detail = "Stopping"
		case m.waiting && m.yours:
			line += " " + pill("needs you", colorWarning)
		case m.waiting:
			line += " " + pill("waiting", colorWarning)
		case m.state == toolRunning:
			if a := m.run.activity(); a != "" {
				detail = a
			}
		case m.state == toolStopped:
			stats = append(stats, "stopped")
		case m.state == toolFailed:
			stats = append(stats, "failed")
			if m.reason != "" {
				detail = strings.TrimPrefix(m.title+": "+m.reason, ": ")
			}
		}
		if v.now.IsZero() && m.state == toolRunning {
			// In the scrollback, work that goes on after its answer.
			icon = styleMuted.Render(markCell)
			line = "  " + styleRule.Render(at) + icon + " " + name.Render(p.name(m.agent))
			detail, stats = m.title, []string{"in the background"}
		} else if m.run != nil {
			took := m.took
			if m.state == toolRunning {
				took = v.now.Sub(m.run.started)
			}
			stats = append(stats, elapsed(took))
			if n := steps(len(ownSteps(m.run.tools))); n != "" && p.width >= 60 {
				stats = append(stats, n)
			}
		}
		rows = append(rows, p.row(line, detail, strings.Join(stats, " · ")))
		if !v.open(m.id) || m.run == nil {
			continue
		}
		pad := "  " + styleRule.Render(under) + "  "
		own := ownSteps(m.run.tools)
		if skip := len(own) - itemSteps; skip > 0 {
			rows = append(rows, pad+styleMuted.Render(fmt.Sprintf("… %s before", steps(skip))))
			own = own[skip:]
		}
		for _, c := range own {
			rows = append(rows, pad+p.step(c, v.frame))
		}
		if text := strings.TrimSpace(m.run.text.String()); text != "" {
			lines := strings.Split(ansi.Wrap(text, max(p.width-lipgloss.Width(pad)-2, 16), ""), "\n")
			if len(lines) > itemLines {
				lines = lines[len(lines)-itemLines:]
			}
			for _, l := range lines {
				rows = append(rows, pad+l)
			}
		}
	}
	return rows
}

// row is one line: what it names, muted detail cut to the room left, and its
// numbers.
func (p *painter) row(line, detail, stats string) string {
	tail := ""
	if stats != "" {
		tail = "  " + styleMuted.Render(stats)
	}
	if room := p.width - lipgloss.Width(line) - lipgloss.Width(tail) - 3; detail != "" && room > 8 {
		line += "  " + styleMuted.Render(ansi.Truncate(oneLine(detail), room, "…"))
	}
	return ansi.Truncate(line+tail, max(p.width-1, 10), "…")
}

// main is the main agent's line while anything of the session works: what it
// does now, for how long, and how to stop it. Its subagents hang under it.
func (p *painter) main(name string, r *liveRun, members []member, v teamView) []string {
	working, waiting, yours := 0, "", false
	var at string
	for _, m := range members {
		if m.waiting && (waiting == "" || (m.yours && !yours)) {
			waiting, yours = m.agent, m.yours
		}
		if m.state == toolRunning && !m.waiting {
			working++
			at = m.agent
		}
	}
	detail := "Working"
	switch {
	case r != nil && r.busyStep():
		detail = r.activity()
	case working == 1:
		detail = p.name(at) + " is working"
	case working > 1:
		detail = fmt.Sprintf("%d agents are working", working)
	case waiting != "" && yours:
		detail = p.name(waiting) + " needs you"
	case waiting != "":
		detail = "Waiting for " + p.name(waiting)
	case r != nil && r.thinking:
		detail = "Thinking"
	case r != nil && strings.TrimSpace(r.text.String()) != "":
		detail = "Writing"
	}
	style := styleBold
	if v.focus == mainItem {
		style = style.Reverse(true)
	}
	line := styleAccent.Render(thinkingFrames[v.frame%len(thinkingFrames)]) + " " + style.Render(p.name(name))
	var stats []string
	var own []*toolCall
	if r != nil {
		stats = append(stats, elapsed(v.now.Sub(r.started)))
		own = ownSteps(r.tools)
		if n := steps(len(own)); n != "" && p.width >= 60 {
			stats = append(stats, n)
		}
	}
	stats = append(stats, "esc to stop")
	rows := []string{p.row(line, detail, strings.Join(stats, " · "))}
	if v.open(mainItem) {
		if skip := len(own) - itemSteps; skip > 0 {
			own = own[skip:]
		}
		for _, c := range own {
			rows = append(rows, "    "+p.step(c, v.frame))
		}
	}
	return rows
}

// busyStep reports whether the run has a step of its own under way.
func (r *liveRun) busyStep() bool {
	for _, c := range r.tools {
		if c.state == toolRunning && c.agent == "" {
			return true
		}
	}
	return false
}

// fit cuts rows to n, saying how many are left out.
func fit(rows []string, n int) []string {
	if n < 2 || len(rows) <= n {
		return rows
	}
	return append(rows[:n-1:n-1], styleMuted.Render(fmt.Sprintf("  … %d more lines", len(rows)-n+1)))
}
