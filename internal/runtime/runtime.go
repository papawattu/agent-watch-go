// Package runtime turns an agent + persona into the command that starts its agent CLI.
package runtime

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Spec is everything an adapter needs to start one agent.
type Spec struct {
	Agent, Persona string
	Model          string
	Cmd            string // optional override of the program (trusted, from aw.toml)
	Readonly       bool
	PromptFile     string
	SettingsFile   string
	AwBin          string // absolute path of the aw binary, used in hooks
}

// Launch is what to run, plus env and files to write first.
type Launch struct {
	Command string            // shell command string for tmux new-session
	Env     map[string]string // extra env
	Files   map[string][]byte // files to write before starting (path -> content)
}

// Adapter knows how to start one kind of agent CLI with a persona applied.
type Adapter interface {
	Launch(s Spec) (Launch, error)
}

// For returns the adapter for a persona's runtime name.
func For(name string) (Adapter, error) {
	switch name {
	case "claude-code":
		return claudeCode{}, nil
	case "shell":
		return shell{}, nil
	}
	return nil, fmt.Errorf("unknown runtime %q (known: claude-code, shell)", name)
}

// ShellQuote quotes s for POSIX sh.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// command joins a trusted program prefix with untrusted, quoted arguments.
// Arguments that are plain words are left unquoted for readability.
func command(program string, args ...string) string {
	parts := []string{program}
	for _, a := range args {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./,=:") == "" {
			parts = append(parts, a)
		} else {
			parts = append(parts, ShellQuote(a))
		}
	}
	return strings.Join(parts, " ")
}

type claudeCode struct{}

// readonlyDenied are the Claude Code tools removed from readonly personas.
const readonlyDenied = "Edit,Write,NotebookEdit"

func (claudeCode) Launch(s Spec) (Launch, error) {
	program := s.Cmd
	if program == "" {
		program = "claude"
	}
	var args []string
	if s.Model != "" {
		args = append(args, "--model", s.Model)
	}
	args = append(args, "--append-system-prompt-file", s.PromptFile, "--settings", s.SettingsFile)
	if s.Readonly {
		args = append(args, "--disallowedTools", readonlyDenied)
	}
	settings, err := hookSettings(s.AwBin)
	if err != nil {
		return Launch{}, err
	}
	return Launch{
		Command: command(program, args...),
		Files:   map[string][]byte{s.SettingsFile: settings},
	}, nil
}

// hookSettings is a Claude Code settings document whose hooks report status to the watcher.
func hookSettings(awBin string) ([]byte, error) {
	if awBin == "" {
		awBin = "aw"
	}
	type hook struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	}
	type group struct {
		Hooks []hook `json:"hooks"`
	}
	status := func(state string) []group {
		return []group{{Hooks: []hook{{Type: "command", Command: command(awBin, "status", state)}}}}
	}
	return json.MarshalIndent(map[string]any{"hooks": map[string][]group{
		// A new session is idle; without this the watcher would never nudge a fresh agent.
		"SessionStart":     status("idle"),
		"UserPromptSubmit": status("busy"),
		"Stop":             status("idle"),
		"Notification":     status("waiting"),
	}}, "", "  ")
}

type shell struct{}

func (shell) Launch(s Spec) (Launch, error) {
	program := s.Cmd
	if program == "" {
		program = "bash"
	}
	return Launch{Command: program, Env: map[string]string{"AW_PERSONA_PROMPT": s.PromptFile}}, nil
}
