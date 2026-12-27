// Package sessionui is the Humagen terminal: one session with a workspace's
// agents, on a local or hosted server.
//
// The package draws and reads keys. Everything it shows comes from the server
// through a Backend, so a session started here is the same session the
// console shows, stored where the server stores it.
package sessionui

import (
	"context"
	"encoding/json"
	"time"
)

// Backend is what the terminal needs from a Humagen server.
type Backend interface {
	// Target names the server the terminal talks to.
	Target() Target
	// Agents lists the agents the person may talk to.
	Agents(ctx context.Context) ([]Agent, error)
	// Skills lists the skills a message in a project may start with. "" is
	// the workspace. A server too old to list them has none.
	Skills(ctx context.Context, project string) ([]Skill, error)
	// Hues returns each named agent's hue in degrees, as the console draws it.
	Hues(ctx context.Context, names ...string) (map[string]float64, error)
	// Sessions lists the person's recent root sessions, newest first.
	Sessions(ctx context.Context, limit int) ([]Summary, error)
	// Create starts a session with its first message.
	Create(ctx context.Context, n NewSession) (Session, error)
	// Open reads a session.
	Open(ctx context.Context, id string) (Session, error)
	// Send posts a message to a session.
	Send(ctx context.Context, id, text, agent string) (Session, error)
	// Watch streams a session's changes from lastEventID.
	Watch(ctx context.Context, id, lastEventID string) (Stream, error)
	// Stop stops the session's runs and its child sessions' runs. A
	// subagent works in a child session, so stopping that one stops it alone.
	Stop(ctx context.Context, id string) error
	// Answer answers a question a run asked.
	Answer(ctx context.Context, run, question string, a Answer) error
	// SetApproval sets who decides tool calls in the session: the person
	// (false) or the workspace's approval agent (true).
	SetApproval(ctx context.Context, id string, auto bool) error
	// Compact asks for the session's older messages to be summarized. It
	// reports whether the turn at work does it; if not, the next turn does.
	Compact(ctx context.Context, id string) (now bool, err error)
	// ConsoleURL is the console address of a session, or of the workspace
	// when id is empty.
	ConsoleURL(id string) string
	// InstallAgents adds built-in agents: the coordinator and those
	// recommended with it to a workspace with none, else those for everyday
	// work.
	InstallAgents(ctx context.Context) error
	// SetHostTools chooses where the local server runs agents' tools from
	// its next start: on this machine, unprotected, or in its sandbox.
	SetHostTools(host bool) error
	// ConsolePage is the console address of a page, for example "/settings".
	ConsolePage(path string) string
}

// NewSession is a session to start.
type NewSession struct {
	// Text is its first message.
	Text string
	// Agent leads it. Empty is the workspace's coordinator.
	Agent string
	// NoFolder keeps the current directory from its agents.
	NoFolder bool
}

// Stream is a session's server-sent events.
type Stream interface {
	// Next blocks for the next event. It returns io.EOF when the server ends
	// the stream.
	Next() (Event, error)
	Close() error
}

// Target is the server the terminal talks to.
type Target struct {
	// Context is the CLI context name, for example "local".
	Context string
	// Address is the server's base URL.
	Address string
	// Storage is what the server keeps sessions in: "memory" or "postgres".
	Storage string
	// Workspace is the workspace name.
	Workspace string
	// Project is the project a new session goes in, "" for the workspace.
	Project string
	// Local is true for the server this machine started.
	Local bool
	// Workdir is the directory new sessions' agents work in, on this
	// machine. Only a local server takes one.
	Workdir string
	// NotReady says why the workspace's agents cannot answer yet, and what
	// to do. Empty when they can.
	NotReady string
	// NoModel is true when what is missing is a model.
	NoModel bool
	// NoAgent is true when the workspace has no agent to talk to.
	NoAgent bool
	// HostTools is true when the local server runs agents' tools as
	// processes of this machine, outside a sandbox.
	HostTools bool
}

// Context is a server the terminal can switch to.
type Context struct {
	Name    string
	Address string
}

// Agent is an agent a person may talk to.
type Agent struct {
	Name        string
	Display     string
	Description string
	// Coordinator marks the workspace's entry agent, Humagen.
	Coordinator bool
	// Model is what the agent runs on, as "provider/model".
	Model string
}

// Skill is a skill a message may start with, as /<name>.
type Skill struct {
	Name        string
	Description string
	// Hint is what the skill takes after its name, for example "[topic]".
	Hint string
}

// Label is the agent's display name, else its name.
func (a Agent) Label() string {
	if a.Display != "" {
		return a.Display
	}
	return a.Name
}

// Summary is one row of the session list.
type Summary struct {
	ID           string
	Agent        string
	Title        string
	Status       string
	UpdatedAt    time.Time
	WaitingOnYou bool
}

// urgency orders the session list: what needs the person, what works, then
// the rest.
func (s Summary) urgency() int {
	switch {
	case s.WaitingOnYou:
		return 0
	case s.Status == statusWorking:
		return 1
	}
	return 2
}

// word is a session's state in the list. One that is done says nothing.
func (s Summary) word() string {
	switch {
	case s.WaitingOnYou:
		return "needs you"
	case s.Status == statusWorking:
		return "working"
	case s.Status == statusWaiting:
		return "waiting"
	case s.Status == statusFailed:
		return "failed"
	}
	return ""
}

// Session is a session as the server shows it.
type Session struct {
	Summary
	// Project is the project it belongs to, "" for the workspace.
	Project  string
	Messages []Message
	// Children are the session's child sessions: the agents it brought in.
	Children []Summary
	Usage    Usage
	// AutoApproval is true when the approval agent decides tool calls.
	AutoApproval bool
}

// Author is who wrote a message.
type Author struct {
	// Kind is "person" or "agent".
	Kind    string
	Name    string
	Display string
}

// Label is the author's display name, else its name.
func (a Author) Label() string {
	if a.Display != "" {
		return a.Display
	}
	return a.Name
}

// Message is one entry of a session. An agent's message is one run.
type Message struct {
	ID     string
	Author Author
	// Status is the run's state for an agent message: "running", "waiting",
	// "done", "failed" or "stopped".
	Status string
	Text   string
	At     time.Time
	// Run is the run id of an agent message.
	Run string
	// Questions are the run's open questions.
	Questions []Question
	// Error is why a failed run failed.
	Error string
}

// Question is a run waiting on a person: an approval, a choice or a reply.
type Question struct {
	ID string
	// Kind is "approval", "choice" or "reply".
	Kind    string
	Agent   string
	Prompt  string
	Options []string
	// Tool is the tool call an approval decides.
	Tool *QuestionTool
	// Yours is true when the person may answer it.
	Yours bool
}

// QuestionTool is the tool call behind an approval.
type QuestionTool struct {
	Name      string
	Arguments json.RawMessage
}

// Answer is a person's answer to a question.
type Answer struct {
	// Action is "approve", "deny", "choose" or "reply".
	Action string
	Choice string
	Text   string
}

// Usage is what a session's runs used.
type Usage struct {
	InputTokens  int64
	OutputTokens int64
	// ContextTokens and ContextWindow describe the latest call's context.
	ContextTokens int64
	ContextWindow int64
	// CostMicroUSD is the cost in millionths of a dollar.
	CostMicroUSD int64
}

// Event is one server-sent event of a session stream.
type Event struct {
	// Kind is "session" (a snapshot), "session-reset" (a snapshot that
	// replaces streamed deltas) or "run" (one run event).
	Kind string
	// ID is the event id a reconnect resumes from.
	ID      string
	Session *Session
	Run     *RunEvent
}

// RunEvent is one event of a run in the session or one of its children.
type RunEvent struct {
	Run   string
	Agent string
	// Session is the session the run belongs to: the watched session or a
	// child.
	Session string
	// Type is the event type, for example "run.delta.text.v1".
	Type string
	Data json.RawMessage
}
