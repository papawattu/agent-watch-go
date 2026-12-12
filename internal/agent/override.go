package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"agent-watch/internal/config"
	"agent-watch/internal/fsutil"
	"agent-watch/internal/runtime"
	"agent-watch/internal/tmux"
)

// Override is a harness the human picked for one agent while the team runs (D135). It takes the
// place of the persona's harness list, with no fallback, until it is cleared, across restarts and
// aw down/up. Model "" is the persona's model for that runtime, else the runtime's own default.
type Override struct {
	Runtime string `json:"runtime"`
	Model   string `json:"model,omitempty"`
}

func (m *Manager) overrideFile(name string) string {
	return filepath.Join(m.Home, "state", name+".harness-override.json")
}

// HarnessOverride is the agent's override, or nil when it runs on its persona's harnesses.
func (m *Manager) HarnessOverride(name string) (*Override, error) {
	raw, err := os.ReadFile(m.overrideFile(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var o Override
	if err := json.Unmarshal(raw, &o); err != nil || o.Runtime == "" {
		return nil, fmt.Errorf("%s: not a harness override", m.overrideFile(name))
	}
	return &o, nil
}

// SetHarness switches an agent to o, or back to its persona's harnesses with o nil (D135). The
// harness is checked first, so a runtime that can't start never replaces one that can. A running
// agent is restarted on it at once: its notes, worktree, tasks and mail carry the work over, as
// on any restart. A stopped agent uses it at its next start.
func (m *Manager) SetHarness(name string, o *Override) (restarted bool, err error) {
	a, ok := m.Config.Agent(name)
	if !ok {
		return false, fmt.Errorf("no agent %q in config", name)
	}
	if a.Remote() {
		return false, fmt.Errorf("%s %w", name, ErrRemote)
	}
	if o != nil {
		if _, _, err := m.resolveOverride(a, o); err != nil {
			return false, err
		}
		b, err := json.MarshalIndent(o, "", "  ")
		if err != nil {
			return false, err
		}
		if err := fsutil.WriteAtomic(m.overrideFile(name), b, 0o644); err != nil {
			return false, err
		}
	} else if err := os.Remove(m.overrideFile(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	} else if _, _, err := m.resolve(a); err != nil {
		return false, err // nothing to restart onto; the override is gone either way
	}
	if !m.Tmux.HasSession(tmux.SessionName(name)) {
		return false, nil
	}
	return true, m.Restart(name)
}

// overrideCmd is whether aw.toml's cmd still applies under o: only on the runtime it was set for.
func overrideCmd(a *config.Agent, o *Override) bool {
	return a.Cmd != "" && len(a.Persona.Harnesses) > 0 && a.Persona.Harnesses[0].Runtime == o.Runtime
}

// resolveOverride is resolve for an agent with an override: that harness or an error.
func (m *Manager) resolveOverride(a *config.Agent, o *Override) (Effective, runtime.Adapter, error) {
	adapter, err := runtime.For(o.Runtime)
	if err != nil {
		return Effective{}, nil, err
	}
	if !overrideCmd(a, o) {
		look := m.LookPath
		if look == nil {
			look = m.lookPath
		}
		if err := look(adapter.Program()); err != nil {
			return Effective{}, nil, fmt.Errorf("%s: %q not found on PATH", o.Runtime, adapter.Program())
		}
	}
	model := o.Model
	if model == "" {
		for _, h := range a.Persona.Harnesses {
			if h.Runtime == o.Runtime {
				model = h.Model
				if len(a.Persona.Harnesses) == 1 {
					model = a.Model // the persona's model, or the aw.toml override
				}
				break
			}
		}
	}
	return Effective{Runtime: o.Runtime, Model: model, Override: true,
		MCP: a.Persona.MCP, Allow: a.Persona.Tools.Allow,
		Deny: runtime.EffectiveDeny(a.Persona.Readonly, a.Persona.Tools.Deny)}, adapter, nil
}
