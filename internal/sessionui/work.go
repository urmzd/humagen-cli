package sessionui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// The words for a run's own tool calls follow the console's work line: one
// line says what runs now, or what was done, and the steps are behind it.

// stepKind groups tool calls that read alike in a work line.
type stepKind int

const (
	stepTool stepKind = iota
	stepRead
	stepLookup
	stepSearch
	stepFetch
	stepMemory
	stepRun
	stepWrite
	stepFile
)

// kindOf is how a tool call reads, by the tool's name.
func kindOf(tool string) stepKind {
	switch tool {
	case "file_write", "write_file", "edit_file":
		return stepFile
	case "file_read", "read_file", "file_list", "list_files":
		return stepRead
	case "shell", "bash", "run_command":
		return stepRun
	}
	first, _, _ := strings.Cut(tool, "_")
	switch {
	case strings.HasPrefix(tool, "memory_"), tool == "search_conversations":
		return stepMemory
	case strings.Contains(tool, "search"):
		return stepSearch
	case strings.Contains(tool, "fetch"):
		return stepFetch
	}
	switch first {
	case "list", "get", "read", "find", "check", "view", "preview":
		return stepLookup
	case "create", "update", "save", "delete", "apply", "set", "publish":
		return stepWrite
	}
	if strings.HasSuffix(tool, "_summary") || strings.HasSuffix(tool, "_list") || strings.HasSuffix(tool, "_read") {
		return stepLookup
	}
	return stepTool
}

// done is what n calls of kind k did, in the middle of a line.
func (k stepKind) done(n int) string {
	one, many := "used a tool", "used %d tools"
	switch k {
	case stepRead:
		one, many = "read a file", "read %d files"
	case stepLookup:
		one, many = "checked a source", "checked %d sources"
	case stepSearch:
		one, many = "ran a search", "ran %d searches"
	case stepFetch:
		one, many = "fetched a page", "fetched %d pages"
	case stepMemory:
		one, many = "checked memory", "checked memory %d times"
	case stepRun:
		one, many = "ran a command", "ran %d commands"
	case stepWrite:
		one, many = "made a change", "made %d changes"
	case stepFile:
		one, many = "wrote a file", "wrote %d files"
	}
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// toolWords is a tool's name as words.
func toolWords(name string) string {
	if name == "" {
		return "a tool"
	}
	return strings.ReplaceAll(name, "_", " ")
}

// runningWords says what a call under way does.
func runningWords(c *toolCall) string {
	if c.args == "" {
		return "Using " + toolWords(c.name)
	}
	switch kindOf(c.name) {
	case stepRun:
		return "Running " + c.args
	case stepFile:
		return "Writing " + c.args
	case stepRead:
		return "Reading " + c.args
	case stepSearch:
		return "Searching " + c.args
	case stepFetch:
		return "Fetching " + c.args
	}
	return "Using " + toolWords(c.name) + " " + c.args
}

// workLine says what calls did in one line: "Read 2 files, ran 5 commands".
// Of more than three kinds it names the files written and what was done most,
// then counts the rest. failed is how many ended in an error. Calls to other
// agents are left out: each has a row of its own.
func workLine(calls []*toolCall) (text string, failed int) {
	var order []stepKind
	count := map[stepKind]int{}
	total := 0
	for _, c := range calls {
		if c.agent != "" {
			continue
		}
		total++
		if c.state == toolFailed {
			failed++
		}
		k := kindOf(c.name)
		if count[k] == 0 {
			order = append(order, k)
		}
		count[k]++
	}
	if total == 0 {
		return "", 0
	}
	if failed == total {
		if total == 1 {
			return "1 step failed", 0
		}
		return fmt.Sprintf("%d steps failed", total), 0
	}
	if len(order) > 3 {
		best := order[0]
		for _, k := range order {
			if k == stepFile || (best != stepFile && count[k] > count[best]) {
				best = k
			}
		}
		second := stepKind(-1)
		for _, k := range order {
			if k != best && (second < 0 || count[k] > count[second]) {
				second = k
			}
		}
		order = []stepKind{best, second}
	}
	var parts []string
	named := 0
	for _, k := range order {
		parts = append(parts, k.done(count[k]))
		named += count[k]
	}
	if more := total - named; more == 1 {
		parts = append(parts, "1 more step")
	} else if more > 1 {
		parts = append(parts, fmt.Sprintf("%d more steps", more))
	}
	line := strings.Join(parts, ", ")
	return strings.ToUpper(line[:1]) + line[1:], failed
}

// ownSteps are the calls that did not bring in an agent.
func ownSteps(calls []*toolCall) []*toolCall {
	var out []*toolCall
	for _, c := range calls {
		if c.agent == "" {
			out = append(out, c)
		}
	}
	return out
}

// activity is what a run does now, in one line.
func (r *liveRun) activity() string {
	if r == nil {
		return ""
	}
	for i := len(r.tools) - 1; i >= 0; i-- {
		if c := r.tools[i]; c.state == toolRunning && c.agent == "" {
			return runningWords(c)
		}
	}
	if r.thinking {
		return "Thinking"
	}
	return r.last
}

// steps is a count of steps, "" for none.
func steps(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 step"
	}
	return fmt.Sprintf("%d steps", n)
}

// step is one tool call on one line.
func (p *painter) step(t *toolCall, frame int) string {
	line := p.stateIcon(t.state, frame) + " " + toolWords(t.name)
	if t.args != "" {
		if room := p.width - ansi.StringWidth(line) - 14; room > 8 {
			line += "  " + styleMuted.Render(ansi.Truncate(oneLine(t.args), room, "…"))
		}
	}
	return line
}

// stateIcon is the shape of a state: each differs without its color.
func (p *painter) stateIcon(s toolState, frame int) string {
	switch s {
	case toolRunning:
		return styleMuted.Render(thinkingFrames[frame%len(thinkingFrames)])
	case toolFailed:
		return styleDanger.Render("✗")
	case toolStopped:
		return styleMuted.Render("■")
	}
	return styleSuccess.Render("✓")
}
