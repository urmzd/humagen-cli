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
	// eventAction says, among others, which run a call to an agent started.
	eventAction    = "run.action.taken.v1"
	eventParked    = "run.parked.v1"
	eventResumed   = "run.resumed.v1"
	eventCompleted = "run.completed.v1"
	eventFailed    = "run.failed.v1"
	eventStopped   = "run.stopped.v1"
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
	// toolStopped is a called agent a person stopped. Its caller goes on.
	toolStopped
)

// toolCall is one tool call a run made, as the stream showed it.
type toolCall struct {
	id    string
	name  string
	args  string
	state toolState
	// reason is why it failed.
	reason string
	// agent and title are set for a call that brings in another agent.
	agent string
	title string
	// background is a call the main agent does not wait for.
	background bool
	// run is the called agent's own run, once the stream has shown it.
	run     *liveRun
	started time.Time
	took    time.Duration
}

// liveRun is what the stream has shown of a run that has not finished.
type liveRun struct {
	agent   string
	session string
	started time.Time
	// state is how the run ended, toolRunning until it has.
	state    toolState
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
	// asks holds the messages of subagents' sessions that wait on a person,
	// by session. The server keeps a subagent's question in its own session;
	// the person answers it here, where the main agent is.
	asks map[string]Message
	// ask holds the subagents' sessions to read for a question, and looked
	// when each was last changed when it was read.
	ask    map[string]bool
	looked map[string]time.Time
	// answered holds the questions the person has answered.
	answered map[string]bool
	// lastEventID is where a reconnect resumes.
	lastEventID string
	now         func() time.Time
}

func newTranscript(now func() time.Time) *transcript {
	t := &transcript{now: now}
	t.reset()
	return t
}

// reset forgets the session: the next snapshot starts a new transcript.
func (t *transcript) reset() {
	t.session = Session{}
	t.printed = map[string]bool{}
	t.live = map[string]*liveRun{}
	t.asks, t.ask = map[string]Message{}, map[string]bool{}
	t.looked, t.answered = map[string]time.Time{}, map[string]bool{}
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
	// team is the subagents the run brought in, as they stood at its end.
	team []member
}

// snapshot replaces the session and returns its newly finished messages. A
// message waits until every message before it has finished, so the
// scrollback keeps the session's order.
func (t *transcript) snapshot(s Session) []printable {
	t.session = s
	for _, c := range s.Children {
		switch {
		case c.Status != statusWaiting:
			delete(t.asks, c.ID)
		case !c.WaitingOnYou:
			// Someone else's to answer, or a summary behind its question.
		case !t.looked[c.ID].Equal(c.UpdatedAt) || c.UpdatedAt.IsZero():
			t.looked[c.ID] = c.UpdatedAt
			t.ask[c.ID] = true
		}
	}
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
			p.team = t.members(r.tools, nil)
			for i := range p.team {
				// Only background work outlives the run that asked for it.
				if p.team[i].state == toolRunning && !p.team[i].background {
					p.team[i].state = toolStopped
				}
			}
			delete(t.live, m.Run)
		}
		out = append(out, p)
	}
	// A child's run ends without a message in this session: drop it once the
	// child has finished.
	for id, r := range t.live {
		if r.session == s.ID || r.session == "" || r.state == toolRunning {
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
		t.adopt(e.Run, r)
	}
	if r.session == "" {
		r.session = e.Session
	}
	switch e.Type {
	case eventParked:
		if r.session != "" && r.session != t.session.ID {
			t.ask[r.session] = true
		}
	case eventResumed, eventCompleted, eventStopped, eventFailed:
		delete(t.asks, r.session)
	}
	switch e.Type {
	case eventAction:
		t.link(r, e.Data)
	case eventCompleted:
		r.state = toolDone
	case eventStopped:
		r.state = toolStopped
	case eventFailed:
		var body struct {
			Terminal bool `json:"terminal"`
		}
		if json.Unmarshal(e.Data, &body) == nil && body.Terminal {
			r.state = toolFailed
		}
	case eventStarted:
		r.started, r.state = t.now(), toolRunning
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
			c = &toolCall{id: body.ID, started: t.now()}
			r.tools = append(r.tools, c)
		}
		if body.Name != "" {
			c.name = body.Name
		}
		if len(body.Arguments) > 0 {
			c.args = argumentsLine(body.Arguments)
			if c.name == agentTool {
				var call struct {
					Agent      string `json:"agent"`
					Title      string `json:"title"`
					Background bool   `json:"background"`
				}
				if json.Unmarshal(body.Arguments, &call) == nil {
					c.agent, c.title, c.background = call.Agent, call.Title, call.Background
				}
			}
		}
		r.last = runningWords(c)
	case eventToolDone:
		var body struct {
			ID     string   `json:"id"`
			Name   string   `json:"name"`
			Result string   `json:"result"`
			Error  string   `json:"error"`
			Parent []string `json:"parent"`
		}
		if json.Unmarshal(e.Data, &body) != nil || len(body.Parent) > 0 {
			return
		}
		c := r.tool(body.ID)
		if c == nil {
			c = &toolCall{id: body.ID, name: body.Name, started: t.now()}
			r.tools = append(r.tools, c)
		}
		c.state, c.took = toolDone, t.now().Sub(c.started)
		switch {
		case c.agent != "" && (stoppedResult(body.Result) || (body.Error != "" && c.run != nil && c.run.state == toolStopped)):
			c.state = toolStopped
		case body.Error != "":
			c.state, c.reason = toolFailed, oneLine(body.Error)
		}
	}
}

// stoppedResult reports whether a call's result is what a stopped agent
// handed back: "[writer was stopped: Stopped by ada]", then what it had said.
func stoppedResult(result string) bool {
	first, _, _ := strings.Cut(result, "\n")
	return strings.HasPrefix(first, "[") && strings.Contains(first, " was stopped")
}

// link ties a call of the run caller to the run it started, as the server
// names both.
func (t *transcript) link(caller *liveRun, data json.RawMessage) {
	var body struct {
		Data struct {
			Call  string `json:"tool_call_id"`
			Run   string `json:"run"`
			Agent string `json:"agent"`
			Life  string `json:"lifecycle"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &body) != nil || body.Data.Call == "" || body.Data.Run == "" {
		return
	}
	c := caller.tool(body.Data.Call)
	if c == nil || c.agent == "" {
		return
	}
	r := t.live[body.Data.Run]
	if r == nil {
		r = &liveRun{agent: body.Data.Agent, started: t.now()}
		t.live[body.Data.Run] = r
	}
	// adopt may have guessed another call to the same agent: swap them.
	for _, other := range caller.tools {
		if other != c && other.run == r {
			other.run = c.run
		}
	}
	c.run = r
	c.background = c.background || body.Data.Life == "delegated"
}

// adopt gives a run the stream shows for the first time to the oldest call
// that waits for its agent, until link says which call it was.
func (t *transcript) adopt(id string, r *liveRun) {
	for other, caller := range t.live {
		if other == id {
			continue
		}
		for _, c := range caller.tools {
			if c.agent == r.agent && c.run == nil && c.state == toolRunning {
				c.run = r
				return
			}
		}
	}
}

// after is the messages behind the one being written: they wait for it, so
// the scrollback keeps the session's order.
func (t *transcript) after() []Message {
	var out []Message
	for _, m := range t.session.Messages {
		if !t.printed[m.ID] {
			out = append(out, m)
		}
	}
	return out[min(1, len(out)):]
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
			if q.Yours && !t.answered[q.ID] {
				return q, m, true
			}
		}
	}
	if len(t.asks) == 0 {
		return Question{}, Message{}, false
	}
	for _, a := range t.team() {
		for _, q := range t.asks[a.session].Questions {
			if q.Yours && !t.answered[q.ID] {
				return q, t.asks[a.session], true
			}
		}
	}
	return Question{}, Message{}, false
}

// yours reports whether the subagent's session id waits on the person. A
// question the terminal has read says so before the session's summary does,
// and one just answered no longer waits on them.
func (t *transcript) yours(id string, summary bool) bool {
	ask, ok := t.asks[id]
	if !ok {
		return summary
	}
	for _, q := range ask.Questions {
		if q.Yours && !t.answered[q.ID] {
			return true
		}
	}
	return false
}

// unread are the subagents' sessions that may hold a question the terminal
// has not read, each named once.
func (t *transcript) unread() []string {
	out := make([]string, 0, len(t.ask))
	for id := range t.ask {
		out = append(out, id)
		delete(t.ask, id)
	}
	sort.Strings(out)
	return out
}

// heard takes a subagent's session, read for its question.
func (t *transcript) heard(s Session) {
	delete(t.asks, s.ID)
	for _, m := range s.Messages {
		if m.Status == statusWaiting && len(m.Questions) > 0 {
			t.asks[s.ID] = m
			return
		}
	}
}

// busy reports whether a run of the session or a child is going.
func (t *transcript) busy() bool {
	if t.session.Status == statusWorking {
		return true
	}
	for _, c := range t.session.Children {
		if c.Status == statusWorking {
			return true
		}
	}
	m, ok := t.running()
	return ok && m.Status == statusWorking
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
