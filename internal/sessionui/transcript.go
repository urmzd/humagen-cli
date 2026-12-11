package sessionui

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Run event types the terminal reads. The server sends others; they change
// nothing the terminal draws.
const (
	eventStarted  = "run.started.v1"
	eventText     = "run.delta.text.v1"
	eventThinking = "run.delta.thinking.v1"
	eventToolCall = "run.delta.tool.call.v1"
	eventToolDone = "run.delta.tool.done.v1"
)

// agentTool is the tool a run calls to bring in another agent, as a mention
// or a delegation does.
const agentTool = "agent"

// Message states the server reports.
const (
	statusWorking = "working"
	statusWaiting = "waiting"
	statusDone    = "done"
	statusFailed  = "failed"
	statusStopped = "stopped"
)

// finished reports whether a message will not change again.
func finished(m Message) bool {
	if m.Author.Kind != "agent" {
		return true
	}
	switch m.Status {
	case statusDone, statusFailed, statusStopped:
		return true
	}
	return false
}

// toolState is how far a tool call has got.
type toolState int

const (
	toolRunning toolState = iota
	toolDone
	toolFailed
)

// toolCall is one tool call a run made, as the stream showed it.
type toolCall struct {
	id    string
	name  string
	args  string
	state toolState
	// agent and title are set for a call that brings in another agent.
	agent string
	title string
}

// liveRun is what the stream has shown of a run that has not finished.
type liveRun struct {
	agent    string
	session  string
	started  time.Time
	text     strings.Builder
	thinking bool
	tools    []*toolCall
	// last is the run's latest activity, one line, for a child session's row.
	last string
}

func (r *liveRun) tool(id string) *toolCall {
	for _, t := range r.tools {
		if t.id == id {
			return t
		}
	}
	return nil
}

// transcript is the session the terminal shows: what the server's snapshots
// say, plus the deltas of runs that are still going.
type transcript struct {
	session Session
	// printed holds the ids of messages already written to the scrollback.
	printed map[string]bool
	// live holds the runs the stream has shown and the server has not
	// finished, by run id.
	live map[string]*liveRun
	// lastEventID is where a reconnect resumes.
	lastEventID string
	now         func() time.Time
}

func newTranscript(now func() time.Time) *transcript {
	return &transcript{printed: map[string]bool{}, live: map[string]*liveRun{}, now: now}
}

// reset forgets the session: the next snapshot starts a new transcript.
func (t *transcript) reset() {
	t.session = Session{}
	t.printed = map[string]bool{}
	t.live = map[string]*liveRun{}
	t.lastEventID = ""
}

// apply takes one stream event. It returns the messages that have finished
// since the last call, in session order, for the scrollback.
func (t *transcript) apply(e Event) []printable {
	if e.ID != "" {
		t.lastEventID = e.ID
	}
	switch e.Kind {
	case "session", "session-reset":
		if e.Session == nil {
			return nil
		}
		if e.Kind == "session-reset" {
			// A reset snapshot replaces the deltas streamed before it.
			for id, r := range t.live {
				r.text.Reset()
				r.thinking = false
				t.live[id] = r
			}
		}
		return t.snapshot(*e.Session)
	case "run":
		if e.Run != nil {
			t.run(*e.Run)
		}
	}
	return nil
}

// printable is a finished message with what the stream showed of its run.
type printable struct {
	Message
	tools []*toolCall
}

// snapshot replaces the session and returns its newly finished messages. A
// message waits until every message before it has finished, so the
// scrollback keeps the session's order.
func (t *transcript) snapshot(s Session) []printable {
	t.session = s
	var out []printable
	for _, m := range s.Messages {
		if t.printed[m.ID] {
			continue
		}
		if !finished(m) {
			break
		}
		t.printed[m.ID] = true
		p := printable{Message: m}
		if r, ok := t.live[m.Run]; ok {
			p.tools = r.tools
			delete(t.live, m.Run)
		}
		out = append(out, p)
	}
	// A child's run ends without a message in this session: drop it once the
	// child has finished.
	for id, r := range t.live {
		if r.session == s.ID || r.session == "" {
			continue
		}
		for _, c := range s.Children {
			if c.ID == r.session && c.Status != statusWorking && c.Status != statusWaiting {
				delete(t.live, id)
			}
		}
	}
	return out
}

// run takes one run event.
func (t *transcript) run(e RunEvent) {
	r := t.live[e.Run]
	if r == nil {
		r = &liveRun{agent: e.Agent, session: e.Session, started: t.now()}
		t.live[e.Run] = r
	}
	switch e.Type {
	case eventStarted:
		r.started = t.now()
	case eventThinking:
		var body struct {
			Parent []string `json:"parent"`
		}
		if json.Unmarshal(e.Data, &body) == nil && len(body.Parent) == 0 {
			r.thinking = true
		}
	case eventText:
		var body struct {
			Text   string   `json:"text"`
			Parent []string `json:"parent"`
		}
		if json.Unmarshal(e.Data, &body) != nil {
			return
		}
		if len(body.Parent) > 0 {
			// Text from inside a tool call (an agent the run called) is
			// activity, not the run's answer.
			r.last = lastLine(body.Text, r.last)
			return
		}
		r.thinking = false
		r.text.WriteString(body.Text)
		r.last = lastLine(r.text.String(), r.last)
	case eventToolCall:
		var body struct {
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Phase     string          `json:"phase"`
			Arguments json.RawMessage `json:"arguments"`
			Parent    []string        `json:"parent"`
		}
		if json.Unmarshal(e.Data, &body) != nil || len(body.Parent) > 0 || body.ID == "" {
			return
		}
		r.thinking = false
		c := r.tool(body.ID)
		if c == nil {
			c = &toolCall{id: body.ID}
			r.tools = append(r.tools, c)
		}
		if body.Name != "" {
			c.name = body.Name
		}
		if len(body.Arguments) > 0 {
			c.args = argumentsLine(body.Arguments)
			if c.name == agentTool {
				var call struct {
					Agent string `json:"agent"`
					Title string `json:"title"`
				}
				if json.Unmarshal(body.Arguments, &call) == nil {
					c.agent, c.title = call.Agent, call.Title
				}
			}
		}
		r.last = c.name
	case eventToolDone:
		var body struct {
			ID     string   `json:"id"`
			Name   string   `json:"name"`
			Error  string   `json:"error"`
			Parent []string `json:"parent"`
		}
		if json.Unmarshal(e.Data, &body) != nil || len(body.Parent) > 0 {
			return
		}
		c := r.tool(body.ID)
		if c == nil {
			c = &toolCall{id: body.ID, name: body.Name}
			r.tools = append(r.tools, c)
		}
		c.state = toolDone
		if body.Error != "" {
			c.state = toolFailed
		}
	}
}

// agentRun is the latest run of agent other than the run except: the run of
// an agent another run brought in.
func (t *transcript) agentRun(agent, except string) *liveRun {
	var latest *liveRun
	for id, r := range t.live {
		if id == except || r.agent != agent {
			continue
		}
		if latest == nil || r.started.After(latest.started) {
			latest = r
		}
	}
	return latest
}

// agentActivity is the latest activity of agentRun.
func (t *transcript) agentActivity(agent, except string) string {
	if r := t.agentRun(agent, except); r != nil {
		return r.last
	}
	return ""
}

// agentCalls are the calls the running message made to bring in other
// agents, in the order it made them.
func (t *transcript) agentCalls() []*toolCall {
	m, ok := t.running()
	if !ok {
		return nil
	}
	r := t.live[m.Run]
	if r == nil {
		return nil
	}
	var out []*toolCall
	for _, c := range r.tools {
		if c.agent != "" {
			out = append(out, c)
		}
	}
	return out
}

// running is the message the terminal is drawing live: the first message
// that has not finished.
func (t *transcript) running() (Message, bool) {
	for _, m := range t.session.Messages {
		if t.printed[m.ID] {
			continue
		}
		return m, true
	}
	return Message{}, false
}

// question is the first question the person may answer, and the message it
// belongs to.
func (t *transcript) question() (Question, Message, bool) {
	for _, m := range t.session.Messages {
		if m.Status != statusWaiting {
			continue
		}
		for _, q := range m.Questions {
			if q.Yours {
				return q, m, true
			}
		}
	}
	return Question{}, Message{}, false
}

// busy reports whether a run of the session or a child is going.
func (t *transcript) busy() bool {
	if t.session.Status == statusWorking {
		return true
	}
	m, ok := t.running()
	return ok && m.Status == statusWorking
}

// childActivity is a child session's latest activity.
func (t *transcript) childActivity(id string) string {
	var latest *liveRun
	for _, r := range t.live {
		if r.session == id && (latest == nil || r.started.After(latest.started)) {
			latest = r
		}
	}
	if latest == nil {
		return ""
	}
	return latest.last
}

// lastLine is the last non-empty line of s, else fallback.
func lastLine(s, fallback string) string {
	s = strings.TrimRight(s, "\n ")
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	return s
}

// argumentsLine is a tool call's arguments on one line: its first string
// argument when it has one, else the compact JSON.
func argumentsLine(raw json.RawMessage) string {
	var args map[string]any
	if json.Unmarshal(raw, &args) == nil {
		for _, key := range []string{"query", "command", "path", "url", "title", "text"} {
			if v, ok := args[key].(string); ok && v != "" {
				return v
			}
		}
		names := make([]string, 0, len(args))
		for k := range args {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			if s, ok := args[k].(string); ok && s != "" {
				return s
			}
		}
	}
	s := strings.TrimSpace(string(raw))
	if s == "{}" || s == "null" {
		return ""
	}
	return s
}
