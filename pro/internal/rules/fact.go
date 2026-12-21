package rules

import (
	"encoding/json"

	"github.com/nosaka4i/sentient/pro/internal/store"
)

// Fact is one thing the kernel saw, in the words rules use. Rules see only a
// Fact, so they do not care which table or platform it came from.
type Fact struct {
	EventID  int64
	TS       string
	Resource string // file or command
	Action   string // read, open, create, update, delete, rename (files); execute (commands)
	Path     string // for a command, the program
	Path2    string // a rename's destination
	ExecID   string
	Binary   string   // the process that did it
	Argv     []string // its arguments, without the program name

	SessionID int64 // 0: the process is not attributed to a session (yet)
	PromptID  int64 // 0: none
	Repo      string

	// AgentBinary: the process is the agent's own program, not something it ran.
	AgentBinary bool
}

// Attributed says whether the fact's process belongs to a session.
func (f Fact) Attributed() bool { return f.SessionID != 0 }

// FromKernel turns a kernel event into a Fact; ok is false for event types the
// rules do not look at yet. On Linux an open does not say read or write, so it
// is the action "open".
func FromKernel(k store.KernelFact, isAgent func(string) bool) (Fact, bool) {
	f := Fact{
		EventID: k.EventID, TS: k.TS, Path: k.Path, Path2: k.Path2, ExecID: k.ExecID,
		Binary: k.Binary, SessionID: k.SessionID, PromptID: k.PromptID, Repo: k.Repo,
		Resource: "file",
	}
	switch k.Type {
	case "exec":
		f.Resource, f.Action = "command", "execute"
		f.Path = k.Binary
	case "file_create":
		f.Action = "create"
	case "file_write":
		f.Action = "update"
	case "file_unlink":
		f.Action = "delete"
	case "file_rename":
		f.Action = "rename"
	case "file_open":
		f.Action = "open"
	default:
		return Fact{}, false
	}
	_ = json.Unmarshal([]byte(k.Argv), &f.Argv)
	if isAgent != nil {
		f.AgentBinary = isAgent(k.Binary)
	}
	return f, true
}
