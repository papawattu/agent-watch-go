package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func teamFixture() *fake {
	f := fixture()
	f.snap.Personas = []PersonaRow{
		{Name: "builder", Runtime: "claude-code", Model: "sonnet-5-5", Workspace: "worktree", Caps: []string{"task.report"}},
		{Name: "reviewer", Runtime: "pi", Model: "opus-5-5", Workspace: "worktree", Caps: []string{"review"}},
		{Name: "devops", Runtime: "claude-code", Workspace: "main", Caps: []string{"merge"}},
	}
	f.snap.Nudges = []NudgeRow{
		{Agent: "builder-1", Queued: 0, Told: 1, LastWake: "mail: review-request", LastWakeAt: t0.Add(-3 * time.Minute)},
		{Agent: "reviewer", Queued: 2},
	}
	f.snap.Agents[0].Restarts, f.snap.Agents[0].Started = 3, t0.Add(-2*time.Hour)
	return f
}

// U1
func TestPersonasView(t *testing.T) {
	h := newWith(t, teamFixture(), 160, 30)
	h.cmd("personas")
	h.has("PERSONA", "INSTANCES", "CAPS", "builder", "task.report", "devops", "merge")
	v := h.a.top().(*tableView)
	for _, r := range v.rows {
		if want := map[string]string{"builder": "2", "reviewer": "1", "devops": "0"}[r.key]; r.cells[4] != want {
			t.Errorf("%s INSTANCES %q, want %q", r.key, r.cells[4], want)
		}
	}
	h.key(tea.KeyEnter) // builder (first row)
	if got := h.rowKeys(); got != "builder-1,builder-2" {
		t.Fatalf("builder's agents: %s", got)
	}
	h.cmd("pe")
	h.has("Personas(")
}

// U2
func TestTeamView(t *testing.T) {
	h := newWith(t, teamFixture(), 160, 30)
	h.cmd("team")
	h.has("WANT", "RUNNING", "EXITED")
	for _, r := range h.a.top().(*tableView).rows {
		want := map[string]string{"builder": "2 1 1 0", "reviewer": "1 1 0 0"}[r.key]
		if got := r.cells[1] + " " + r.cells[2] + " " + r.cells[3] + " " + r.cells[4]; got != want {
			t.Errorf("%s: %q, want %q", r.key, got, want)
		}
	}
}

// U3
func TestGroupsView(t *testing.T) {
	h := newWith(t, teamFixture(), 160, 30)
	h.cmd("groups")
	h.has("GROUP", "MEMBERS", "@team", "@builder", "builder-1, builder-2")
	if got := h.rowKeys(); got != "@team,@builder,@reviewer" {
		t.Fatalf("groups: %s", got)
	}
	h.keys("j")
	h.keys("m")
	h.has("@builder")
	h.key(tea.KeyEsc)
	h.key(tea.KeyEnter)
	if got := h.rowKeys(); got != "builder-1,builder-2" {
		t.Fatalf("@builder's agents: %s", got)
	}
}

// U4
func TestNudgesView(t *testing.T) {
	h := newWith(t, teamFixture(), 160, 30)
	h.cmd("nudges")
	h.has("QUEUED", "TOLD", "LAST WAKE", "mail: review-request", "3m")
	for _, r := range h.a.top().(*tableView).rows {
		want := map[string]string{"builder-1": "0 1", "reviewer": "2 0", "builder-2": "0 0"}[r.key]
		if got := r.cells[3] + " " + r.cells[4]; got != want {
			t.Errorf("%s QUEUED TOLD %q, want %q", r.key, got, want)
		}
	}
}

// U5
func TestRestartsAndAge(t *testing.T) {
	h := newWith(t, teamFixture(), 190, 30)
	h.has("RESTARTS", "AGE")
	for _, r := range h.a.top().(*tableView).rows {
		want := map[string]string{"builder-1": "3 2h", "builder-2": "- -", "reviewer": "- -"}[r.key]
		if got := r.cells[11] + " " + r.cells[12]; got != want {
			t.Errorf("%s RESTARTS AGE %q, want %q", r.key, got, want)
		}
	}
}

// U6 (D84): space marks rows; r, ctrl-d and m act on all of them.
func TestMarking(t *testing.T) {
	h := newWith(t, teamFixture(), 160, 30)
	h.keys(" ")
	h.keys("k")
	h.keys(" ") // the same row again: unmarked
	h.lacks("✓")
	h.keys("k")
	h.keys(" ") // builder-1, cursor moves to builder-2
	h.keys("j")
	h.keys(" ") // reviewer
	h.has("✓ builder-1", "✓ reviewer")
	h.lacks("✓ builder-2")
	h.keys("r")
	h.has("Restart 2 agents (builder-1, reviewer)?")
	h.keys("n")
	h.none("restart")
	h.keys("r")
	h.keys("y")
	if h.f.count("restart builder-1") != 1 || h.f.count("restart reviewer") != 1 || h.f.count("restart builder-2") != 0 {
		t.Fatalf("calls: %q", h.f.calls)
	}
	h.lacks("✓")
	h.keys("k")
	h.keys("r") // nothing marked: the cursor row
	h.has("Restart builder-2?")
	h.keys("n")
	h.keys(" ")
	h.keys(" ")
	h.send(tea.KeyMsg{Type: tea.KeyCtrlD})
	h.has("Kill 2 agents (builder-2, reviewer)?")
	h.keys("y")
	if h.f.count("kill builder-2") != 1 || h.f.count("kill reviewer") != 1 {
		t.Fatalf("kill calls: %q", h.f.calls)
	}
	h.keys("gg")
	h.keys(" ")
	h.keys(" ")
	h.keys("m")
	h.has("builder-1,builder-2")
	h.key(tea.KeyEsc)
	h.cmd("tasks")
	h.cmd("agents")
	h.lacks("✓") // marks belong to the view
}

// U7
func TestTeamCommandsComplete(t *testing.T) {
	h := newH(t, 100, 30)
	for typed, want := range map[string]string{"pe": "personas", "te": "team", "gr": "groups", "nu": "nudges"} {
		h.keys(":" + typed)
		h.key(tea.KeyTab)
		if got := string(h.a.input); got != want {
			t.Fatalf("%q + tab = %q, want %q", typed, got, want)
		}
		h.key(tea.KeyEsc)
	}
}
