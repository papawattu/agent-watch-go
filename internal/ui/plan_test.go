package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"agent-watch/internal/plan"
	"agent-watch/internal/task"
)

func planFixture() *fake {
	f := fixture()
	f.snap.Plans = []*plan.Plan{
		{Path: "docs/PLAN-BETA.md", Name: "PLAN-BETA", Title: "Next phase: beta", Status: "accepted", Kind: "plan",
			Updated: t0.Add(-3 * time.Hour),
			Slices: []plan.Slice{
				{ID: "B1", Title: "Checkpoints", Markers: []string{"needs D59"}, Text: "### B1. Checkpoints\nTake snapshots of the workspace."},
				{ID: "B2", Title: "Helm chart", Text: "### B2. Helm chart"},
			},
			Backlog: []plan.Item{
				{Kind: "deferred", Text: "Phase 5: shared memory", Full: "- **Phase 5:** shared memory\n  and the curator", Ref: "D58"},
				{Kind: "decision", Text: "D61: prove the gate on a VM?", Full: "- D61: prove the gate on a VM?", Ref: "D61", Open: true},
			}},
		{Path: "PLAN.md", Name: "PLAN", Title: "The big plan", Kind: "plan",
			Slices: []plan.Slice{{ID: "Phase 0", Title: "Foundations", Text: "## Phase 0: Foundations"}}},
	}
	f.snap.Tasks = append(f.snap.Tasks, &task.Task{ID: "T-9", Title: "B1. Checkpoints", State: task.InProgress,
		Owner: "builder-1", Spec: "docs/PLAN-BETA.md#b1", Created: t0})
	return f
}

// U1: :plans lists plans; enter opens slices; n makes a task from a slice after asking.
func TestPlansView(t *testing.T) {
	h := newWith(t, planFixture(), 120, 30)
	h.cmd("plans")
	h.has("NAME", "STATUS", "SLICES", "DECISIONS", "PLAN-BETA", "accepted", "0/2", "The big plan")
	h.cmd("pl")
	h.has("PLAN-BETA")
	h.keys("/BETA")
	h.key(tea.KeyEnter)
	h.keys("d")
	if h.f.count("planfile docs/PLAN-BETA.md") != 1 {
		t.Fatalf("d reads the file: %q", h.f.calls)
	}
	h.has("Plan(PLAN-BETA)")
	h.key(tea.KeyEsc)
	h.key(tea.KeyEnter)
	h.has("Slices(PLAN-BETA)", "B1", "Checkpoints", "needs D59", "T-9 in-progress", "Helm chart")
	h.key(tea.KeyEnter)
	h.has("Take snapshots of the workspace.")
	h.key(tea.KeyEsc)
	h.keys("n")
	h.lacks("Make a task from")
	h.has("B1 already has T-9 (in-progress)")
	h.keys("j")
	h.keys("n")
	h.has("Make a task from PLAN-BETA B2?")
	h.keys("n")
	h.lacks("Make a task from")
	h.none("plantask")
	h.keys("n")
	h.keys("y")
	if h.f.count("plantask PLAN-BETA B2") != 1 {
		t.Fatalf("calls: %q", h.f.calls)
	}
}

// U1: a phase can't be linked, so n refuses it without asking (D65).
func TestPlanPhaseNoTask(t *testing.T) {
	h := newWith(t, planFixture(), 120, 30)
	h.cmd("plans")
	h.keys("/big")
	h.key(tea.KeyEnter)
	h.key(tea.KeyEnter)
	h.has("Slices(PLAN)", "Phase 0")
	h.keys("n")
	h.lacks("Make a task from")
	h.has("phases can't be")
	h.none("plantask")
}

// U2: :backlog lists every plan's items; enter shows the whole item.
func TestBacklogView(t *testing.T) {
	h := newWith(t, planFixture(), 120, 30)
	h.cmd("backlog")
	h.has("KIND", "PLAN", "REF", "TEXT", "deferred", "PLAN-BETA", "D58", "Phase 5: shared memory", "decision", "D61")
	h.cmd("bl")
	h.keys("/decision")
	h.key(tea.KeyEnter)
	h.lacks("deferred")
	h.key(tea.KeyEnter)
	h.has("prove the gate on a VM?")
}

// U3
func TestPlanCommandsComplete(t *testing.T) {
	h := newH(t, 100, 30)
	for typed, want := range map[string]string{"pla": "plans", "ba": "backlog"} {
		h.keys(":" + typed)
		h.key(tea.KeyTab)
		if got := string(h.a.input); got != want {
			t.Fatalf("%q + tab = %q, want %q", typed, got, want)
		}
		h.key(tea.KeyEsc)
	}
}
