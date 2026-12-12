package ui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func projectsFixture() *fake {
	f := fixture()
	f.snap.Projects = []ProjectRow{
		{Name: "acme", Root: "/p/acme", Home: "/p/acme/.aw", Agents: 3, Running: 2, WatcherUp: true, Current: true},
		{Name: "pixme", Root: "/p/pixme", Home: "/p/pixme/.aw", Agents: 8, Running: 8, WatcherUp: true},
		{Name: "broken", Root: "/p/broken", Home: "/p/broken/.aw", Err: "aw.toml: bad"},
	}
	f.switchTo = &Snapshot{Project: "pixme", Agents: []AgentRow{{Name: "qa", Persona: "qa", State: "running"}},
		Projects: []ProjectRow{{Name: "pixme", Home: "/p/pixme/.aw", Current: true}}}
	return f
}

// D134: :projects lists every project, marks the current one and shows why one can't be read.
func TestProjectsView(t *testing.T) {
	h := newWith(t, projectsFixture(), 120, 30)
	h.cmd("projects")
	if !strings.HasPrefix(h.a.Current(), "Projects") {
		t.Fatalf("view = %s", h.a.Current())
	}
	v := h.a.View()
	for _, want := range []string{"acme *", "2/3", "pixme", "8/8", "/p/pixme", "aw.toml: bad"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q in\n%s", want, v)
		}
	}
}

// D134: enter on another project switches the backend, goes back to the agents view and loads it.
func TestProjectsSwitch(t *testing.T) {
	h := newWith(t, projectsFixture(), 120, 30)
	h.cmd("pj")
	h.keys("j") // pixme (rows are in the backend's order)
	h.key(tea.KeyEnter)
	if h.f.count("switch /p/pixme/.aw") != 1 {
		t.Fatalf("calls = %v", h.f.calls)
	}
	if !strings.HasPrefix(h.a.Current(), "Agents") || h.a.snap.Project != "pixme" {
		t.Fatalf("view = %s, project = %s", h.a.Current(), h.a.snap.Project)
	}
	if v := h.a.View(); !strings.Contains(v, "switched to pixme") || !strings.Contains(v, "qa") {
		t.Fatalf("view:\n%s", v)
	}
}

// D134: a load that started before the switch doesn't put the old project back.
func TestProjectsStaleLoadDropped(t *testing.T) {
	h := newWith(t, projectsFixture(), 120, 30)
	old := h.f.snap
	h.cmd("pj")
	h.keys("j")
	h.key(tea.KeyEnter)
	h.send(loadedMsg{snap: old, gen: 0})
	if h.a.snap.Project != "pixme" {
		t.Fatalf("project = %s after a stale load", h.a.snap.Project)
	}
}

// D134: the current project and an unreadable one aren't switched to; a failed switch stays put.
func TestProjectsNoSwitch(t *testing.T) {
	h := newWith(t, projectsFixture(), 120, 30)
	h.cmd("pj")
	h.key(tea.KeyEnter) // acme, the current one
	h.keys("jj")        // broken
	h.key(tea.KeyEnter)
	if h.f.count("switch") != 0 {
		t.Fatalf("calls = %v", h.f.calls)
	}
	h.f.actErr = errors.New("no such project")
	h.keys("k")
	h.key(tea.KeyEnter)
	if !strings.HasPrefix(h.a.Current(), "Projects") || !strings.Contains(h.a.View(), "switch: no such project") {
		t.Fatalf("view = %s\n%s", h.a.Current(), h.a.View())
	}
}

// D134: a switch whose first load fails still shows the new project, and says why it's empty.
func TestProjectsSwitchLoadFails(t *testing.T) {
	f := projectsFixture()
	h := newWith(t, f, 120, 30)
	h.cmd("pj")
	h.keys("j")
	f.loadErr = errors.New("tasks: bad")
	h.key(tea.KeyEnter)
	if !strings.HasPrefix(h.a.Current(), "Agents") || !strings.Contains(h.a.View(), "loading it failed: tasks: bad") {
		t.Fatalf("view = %s\n%s", h.a.Current(), h.a.View())
	}
}
