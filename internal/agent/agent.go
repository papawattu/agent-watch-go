// Package agent starts, stops and reports on the team's agent sessions.
package agent

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent-watch/internal/config"
	"agent-watch/internal/persona"
	"agent-watch/internal/runtime"
	"agent-watch/internal/tmux"
	"agent-watch/internal/workspace"
)

// ErrRunning is returned when spawning an agent whose session is alive.
var ErrRunning = errors.New("already running")

// Tmux is the subset of tmux.Client the manager uses.
type Tmux interface {
	NewSession(name, dir string, env map[string]string, cmd string) error
	HasSession(name string) bool
	ListSessions() ([]tmux.Session, error)
	Kill(name string) error
}

// Manager runs the team described by Config.
type Manager struct {
	Root   string // project root
	Home   string // $AW_HOME (.aw)
	Config *config.Config
	Tmux   Tmux
	AwBin  string // path of the aw binary, used in hooks
}

type State string

const (
	Running State = "running"
	Exited  State = "exited"  // session kept with a dead pane (remain-on-exit)
	Stopped State = "stopped" // in config, no session
	Orphan  State = "orphan"  // aw-* session not in config
)

type Status struct {
	Agent, Persona string
	State          State
	ExitStatus     int
	Activity       time.Time
}

// Spawn starts one agent. A dead session is replaced; a live one gives ErrRunning.
func (m *Manager) Spawn(name string) error {
	a, ok := m.Config.Agent(name)
	if !ok {
		return fmt.Errorf("no agent %q in config", name)
	}
	session := tmux.SessionName(name)
	if m.Tmux.HasSession(session) {
		dead, err := m.isDead(session)
		if err != nil {
			return err
		}
		if !dead {
			return fmt.Errorf("%s: %w", name, ErrRunning)
		}
		if err := m.Tmux.Kill(session); err != nil {
			return err
		}
	}

	ws, err := m.Workspace(a)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	launch, err := m.prepare(a, ws)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	m.clearHookStatus(name)
	return m.Tmux.NewSession(session, ws, launch.Env, launch.Command)
}

// prepare renders the persona prompt, asks the runtime adapter how to start the agent,
// writes the files the launch needs, and returns the launch with the AW_* env merged in.
func (m *Manager) prepare(a *config.Agent, ws string) (runtime.Launch, error) {
	promptFile := filepath.Join(m.Home, "prompts", a.Name+".md")
	prompt, err := a.Persona.Render(persona.Vars{
		Agent:        a.Name,
		Persona:      a.Persona.Name,
		Project:      m.Config.Settings.Project,
		Roster:       m.roster(a.Name),
		MailProtocol: persona.MailProtocol(),
		Workspace:    ws,
		Branch:       m.branch(a),
	})
	if err != nil {
		return runtime.Launch{}, err
	}
	adapter, err := runtime.For(a.Persona.Runtime)
	if err != nil {
		return runtime.Launch{}, err
	}
	launch, err := adapter.Launch(runtime.Spec{
		Agent: a.Name, Persona: a.Persona.Name, Model: a.Model, Cmd: a.Cmd, Readonly: a.Persona.Readonly,
		PromptFile:   promptFile,
		SettingsFile: filepath.Join(m.Home, "state", a.Name+".settings.json"),
		AwBin:        m.AwBin,
	})
	if err != nil {
		return runtime.Launch{}, err
	}
	if err := writeFile(promptFile, []byte(prompt)); err != nil {
		return runtime.Launch{}, err
	}
	for p, b := range launch.Files {
		if err := writeFile(p, b); err != nil {
			return runtime.Launch{}, err
		}
	}
	env := map[string]string{"AW_AGENT": a.Name, "AW_PERSONA": a.Persona.Name, "AW_HOME": m.Home}
	if filepath.IsAbs(m.AwBin) {
		// Personas tell agents to run plain `aw`, so this aw must be first on PATH. It has to be set
		// in the command itself: tmux overrides a session's PATH with the attaching client's PATH.
		launch.Command = "export PATH=" + runtime.ShellQuote(filepath.Dir(m.AwBin)) + `:"$PATH"; ` + launch.Command
	}
	for k, v := range launch.Env {
		env[k] = v
	}
	launch.Env = env
	return launch, nil
}

func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func (m *Manager) isDead(session string) (bool, error) {
	ss, err := m.Tmux.ListSessions()
	if err != nil {
		return false, err
	}
	for _, s := range ss {
		if s.Name == session {
			return s.Dead, nil
		}
	}
	return false, nil
}

// roster lists every agent with its persona and description, marking self.
func (m *Manager) roster(self string) string {
	var b strings.Builder
	for _, a := range m.Config.Agents {
		you := ""
		if a.Name == self {
			you = ", you"
		}
		fmt.Fprintf(&b, "- %s (%s%s): %s\n", a.Name, a.Persona.Name, you, a.Persona.Description)
	}
	b.WriteString("- human: the operator. Mail them only for decisions the team can't make.\n")
	return b.String()
}

func (m *Manager) branch(a *config.Agent) string {
	if a.Persona.Workspace == "worktree" {
		return "aw/" + a.Name + "/base"
	}
	return m.Config.Settings.IntegrationBranch
}

// Workspace returns (and for worktrees, creates) the directory the agent works in.
func (m *Manager) Workspace(a *config.Agent) (string, error) {
	switch a.Persona.Workspace {
	case "worktree":
		return m.ensureWorktree(a)
	case "none":
		dir := filepath.Join(m.Home, "scratch", a.Name)
		return dir, os.MkdirAll(dir, 0o755)
	default:
		dir := filepath.Join(m.Root, a.Cwd)
		if _, err := os.Stat(dir); err != nil {
			return "", fmt.Errorf("workspace: %w", err)
		}
		return filepath.Clean(dir), nil
	}
}

func (m *Manager) ensureWorktree(a *config.Agent) (string, error) {
	dir := filepath.Join(m.Home, "worktrees", a.Name)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
		return dir, nil
	}
	if out, err := git(m.Root, "rev-parse", "--verify", "HEAD"); err != nil {
		return "", fmt.Errorf("persona %s needs a git repository with at least one commit at %s: %s",
			a.Persona.Name, m.Root, strings.TrimSpace(out))
	}
	if out, err := git(m.Root, "worktree", "add", "-q", "-B", m.branch(a), dir); err != nil {
		return "", fmt.Errorf("git worktree add: %v: %s", err, strings.TrimSpace(out))
	}
	return dir, nil
}

// WriteViolations returns, for each worktree agent whose worktree exists, the changed files that
// its persona's writes globs don't allow (D15). Agents in the main checkout aren't checked:
// their changes can't be told apart.
func (m *Manager) WriteViolations() (map[string][]string, error) {
	out := map[string][]string{}
	for i := range m.Config.Agents {
		a := &m.Config.Agents[i]
		if a.Persona.Workspace != "worktree" {
			continue
		}
		dir := filepath.Join(m.Home, "worktrees", a.Name)
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			continue
		}
		changed, err := workspace.Changed(dir, m.Config.Settings.IntegrationBranch, "aw/"+a.Name+"/")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.Name, err)
		}
		for _, f := range changed {
			if !workspace.Allowed(a.Persona.Writes, f) {
				out[a.Name] = append(out[a.Name], f)
			}
		}
	}
	return out, nil
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return string(out), err
}

// Up starts every configured agent that isn't running, returning the names started.
func (m *Manager) Up() ([]string, error) {
	started := []string{}
	for _, a := range m.Config.Agents {
		err := m.Spawn(a.Name)
		switch {
		case errors.Is(err, ErrRunning):
		case err != nil:
			return started, err
		default:
			started = append(started, a.Name)
		}
	}
	return started, nil
}

// Down kills every agent session (aw-*) on the server, returning the agent names.
func (m *Manager) Down() ([]string, error) {
	ss, err := m.Tmux.ListSessions()
	if err != nil {
		return nil, err
	}
	stopped := []string{}
	for _, s := range ss {
		if a := tmux.AgentName(s.Name); a != "" {
			if err := m.Tmux.Kill(s.Name); err != nil {
				return stopped, err
			}
			m.clearHookStatus(a)
			stopped = append(stopped, a)
		}
	}
	sort.Strings(stopped)
	return stopped, nil
}

// Status merges the configured team with the sessions tmux reports.
func (m *Manager) Status() ([]Status, error) {
	ss, err := m.Tmux.ListSessions()
	if err != nil {
		return nil, err
	}
	bySession := map[string]tmux.Session{}
	for _, s := range ss {
		bySession[s.Name] = s
	}
	out := []Status{}
	for _, a := range m.Config.Agents {
		st := Status{Agent: a.Name, Persona: a.Persona.Name, State: Stopped}
		if s, ok := bySession[tmux.SessionName(a.Name)]; ok {
			st.State, st.ExitStatus, st.Activity = Running, s.ExitStatus, s.Activity
			if s.Dead {
				st.State = Exited
			}
			delete(bySession, s.Name)
		}
		out = append(out, st)
	}
	for _, s := range bySession {
		if a := tmux.AgentName(s.Name); a != "" {
			out = append(out, Status{Agent: a, State: Orphan, ExitStatus: s.ExitStatus, Activity: s.Activity})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out, nil
}

// HookStates are the statuses a runtime hook may report.
var HookStates = []string{"busy", "idle", "waiting", "error"}

func (m *Manager) statusFile(name string) string {
	return filepath.Join(m.Home, "state", name+".status")
}

// SetHookStatus records the status a runtime hook reported for an agent.
func (m *Manager) SetHookStatus(name, status string) error {
	valid := false
	for _, s := range HookStates {
		valid = valid || s == status
	}
	if !valid {
		return fmt.Errorf("invalid status %q: want one of %s", status, strings.Join(HookStates, ", "))
	}
	if _, ok := m.Config.Agent(name); !ok {
		return fmt.Errorf("no agent %q in config", name)
	}
	path := m.statusFile(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(status+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// HookStatus returns the last status reported for the current session, or "".
func (m *Manager) HookStatus(name string) string {
	b, err := os.ReadFile(m.statusFile(name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Stop kills one agent's session, alive or exited, and clears its hook status.
func (m *Manager) Stop(name string) error {
	s := tmux.SessionName(name)
	if !m.Tmux.HasSession(s) {
		return fmt.Errorf("agent %s is not running", name)
	}
	if err := m.Tmux.Kill(s); err != nil {
		return err
	}
	m.clearHookStatus(name)
	return nil
}

func (m *Manager) clearHookStatus(name string) {
	os.Remove(m.statusFile(name))
}

// EnsureWatcher starts the watcher session running cmd unless a live one exists.
// It reports whether it started one.
func (m *Manager) EnsureWatcher(cmd string) (bool, error) {
	if m.Tmux.HasSession(tmux.WatcherSession) {
		dead, err := m.isDead(tmux.WatcherSession)
		if err != nil || !dead {
			return false, err
		}
		if err := m.Tmux.Kill(tmux.WatcherSession); err != nil {
			return false, err
		}
	}
	return true, m.Tmux.NewSession(tmux.WatcherSession, m.Root, map[string]string{"AW_HOME": m.Home}, cmd)
}

// StopWatcher kills the watcher session if there is one, reporting whether it did.
func (m *Manager) StopWatcher() (bool, error) {
	if !m.Tmux.HasSession(tmux.WatcherSession) {
		return false, nil
	}
	return true, m.Tmux.Kill(tmux.WatcherSession)
}
