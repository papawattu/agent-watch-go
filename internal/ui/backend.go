// Package ui is the k9s-style terminal UI (aw tui). It holds no state of its own: everything
// comes from a Backend, which the CLI builds on top of tmux and .aw/ (D21).
package ui

import (
	"os/exec"
	"time"

	"agent-watch/internal/plan"
	"agent-watch/internal/task"
	"agent-watch/internal/usage"
)

// AgentRow is one agent as the agents view shows it.
type AgentRow struct {
	Name, Persona string
	State         string // running | exited | stopped | orphan
	Status        string // hook status: busy | idle | waiting | error, or ""
	Alert         string // the watcher's alert, e.g. "stalled 25m", or "" (D53)
	Task          string // the agent's current task, or ""
	Model         string
	Runtime       string // effective runtime, "claude-code (fallback)" when it fell back
	Unread        int
	ExitStatus    int
	Activity      time.Time
	// Tokens, Cost and CostKnown are today's usage; the agents view fills them from Snapshot.Turns.
	Tokens    int64
	Cost      float64
	CostKnown bool
}

// MailRow is one message in one mailbox.
type MailRow struct {
	Box, ID, From, Subject, Kind, Task string
	Root                               string // the thread's first message ID (D42)
	To                                 []string
	Date                               time.Time
	Seen, Flagged                      bool
}

// Snapshot is everything the views show, loaded in one go.
type Snapshot struct {
	Project   string
	Agents    []AgentRow
	Tasks     []*task.Task
	Mail      []MailRow
	WatcherUp bool
	Plans     []*plan.Plan // plan and backlog documents (D64)
	Turns     []usage.Turn // model turns of the sessions aw started (D70)
	BurnAlert int          // tokens per minute per agent; above it a row shows burning (D78); 0 = off
}

// Backend is the TUI's only way to read or change anything.
type Backend interface {
	Load() (Snapshot, error)
	Capture(agent string, lines int) (string, error)
	Prompt(agent, text string) error
	Kill(agent string) error
	Restart(agent string) error
	Attach(agent string) (*exec.Cmd, error)
	// Describe returns a kubectl-describe style text. kind is agent, task or mail;
	// for mail the id is "<box>/<message id>".
	Describe(kind, id string) (string, error)
	// Open returns a message's text. It marks the message read only in the human's mailbox (D26).
	Open(box, id string) (string, error)
	// Send sends mail from the human (D35).
	Send(m Outgoing) error
	// Reply replies from the human's mailbox to message id in box (D36: box must be human).
	Reply(box, id, kind, body string) error
	// Assign, Block, Unblock and Diff act on a task as the human (D37).
	Assign(id, owner, reviewer string) error
	Block(id, note string) error
	Unblock(id string) error
	Diff(id string) (string, error)
	// SetSeen, SetFlagged and Delete change one message in any mailbox (D41).
	SetSeen(box, id string, seen bool) error
	SetFlagged(box, id string, flagged bool) error
	Delete(box, id string) error
	// Thread is the conversation of message id: box's view (inbox and sent), or with box ""
	// the whole conversation across every mailbox (D42).
	Thread(box, id string) (string, error)
	// PlanTask makes a task from a plan's slice, as the human (D66). PlanFile is a plan's text.
	PlanTask(plan, slice string) error
	PlanFile(path string) (string, error)
}

// Outgoing is a new message from the human.
type Outgoing struct {
	To                        []string
	Subject, Kind, Task, Body string
}
