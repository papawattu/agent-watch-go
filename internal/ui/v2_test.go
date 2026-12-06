package ui

import (
	"agent-watch/internal/task"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func (h *harness) rowKeys() string {
	h.t.Helper()
	v, ok := h.a.top().(*tableView)
	if !ok {
		h.t.Fatalf("top view is %T", h.a.top())
	}
	var ks []string
	for _, r := range v.rows {
		ks = append(ks, r.key)
	}
	return strings.Join(ks, ",")
}

// conversation is mail with one two-message thread (one message delivered to two mailboxes)
// and one lone message.
func conversation() *fake {
	f := fixture()
	f.snap.Mail = []MailRow{
		{Box: "orchestrator", ID: "a1", Root: "a1", From: "human", To: []string{"orchestrator"}, Subject: "Plan", Date: t0.Add(-30 * time.Minute)},
		{Box: "human", ID: "a2", Root: "a1", From: "orchestrator", To: []string{"human"}, Subject: "Re: Plan", Date: t0.Add(-20 * time.Minute)},
		{Box: "architect", ID: "a2", Root: "a1", From: "orchestrator", To: []string{"human"}, Subject: "Re: Plan", Date: t0.Add(-20 * time.Minute)},
		{Box: "reviewer", ID: "b1", Root: "b1", From: "builder-2", To: []string{"reviewer"}, Subject: "Review", Date: t0.Add(-5 * time.Minute)},
	}
	return f
}

// U1 (D42): t shows the mailbox's view of the thread.
func TestThreadKey(t *testing.T) {
	h := newH(t, 100, 30)
	h.f.texts["thread human/m2"] = "── reviewer → human: Question about T-1"
	h.cmd("m")
	h.keys("t")
	h.has("Thread(human/m2)", "<thread>", "reviewer → human")
}

// U2 (D41): u toggles read, F toggles the flag; each reloads.
func TestUnreadAndFlag(t *testing.T) {
	h := newH(t, 100, 30)
	h.cmd("m") // m2 (human, unread) then m1 (reviewer, read)
	loads := h.f.count("load")
	h.keys("u")
	if got := h.last("seen"); got != "seen human/m2 true" {
		t.Fatalf("u on unread: %s", got)
	}
	h.keys("ju")
	if got := h.last("seen"); got != "seen reviewer/m1 false" {
		t.Fatalf("u on read: %s", got)
	}
	h.keys("F")
	if got := h.last("flag"); got != "flag reviewer/m1 true" {
		t.Fatalf("F: %s", got)
	}
	if h.f.count("load") != loads+3 {
		t.Fatalf("each action reloads: %d loads after %d", h.f.count("load"), loads)
	}
	h.lacks("↑", "↓") // F flags; it doesn't sort
}

// U3 (D41, rule 25): delete asks first, No is the default.
func TestDeleteAsks(t *testing.T) {
	h := newH(t, 100, 30)
	h.cmd("m")
	h.keys("j")
	for _, k := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("n")}, {Type: tea.KeyEsc}, {Type: tea.KeyEnter}} {
		h.key(tea.KeyCtrlD)
		h.has("Delete reviewer/m1?")
		h.send(k)
	}
	h.none("delete")
	h.key(tea.KeyCtrlD)
	h.keys("y")
	if got := h.last("delete"); got != "delete reviewer/m1" || h.f.count("delete") != 1 {
		t.Fatalf("delete: %q", h.f.calls)
	}
}

// U4 (D42): conversations across mailboxes, deduplicated, newest first.
func TestThreadsView(t *testing.T) {
	h := newWith(t, conversation(), 120, 30)
	h.cmd("th")
	h.has("Threads(all)[2]", "SUBJECT", "PARTICIPANTS", "MSGS", "LAST")
	if got := h.rowKeys(); got != "b1,a1" {
		t.Fatalf("newest thread first: %s", got)
	}
	v := h.a.top().(*tableView)
	if c := strings.Join(v.rows[1].cells, "|"); !strings.HasPrefix(c, "Plan|human, orchestrator|2|orchestrator|") {
		t.Fatalf("a1 row: %s", c)
	}
	if c := v.rows[0].cells[2]; c != "1" {
		t.Fatalf("b1 msgs: %s", c)
	}
	h.key(tea.KeyEnter)
	h.last("thread /b1")
	h.key(tea.KeyEsc)
	h.keys("j")
	h.key(tea.KeyEnter)
	h.last("thread /a1")
}

// U5 (D43): the log is oldest first and follows the end unless you moved up.
func TestLogFollows(t *testing.T) {
	h := newWith(t, conversation(), 120, 30)
	h.cmd("log")
	h.has("Log(all)[3]", "TIME", "FROM", "TO", "SUBJECT")
	if got := h.rowKeys(); got != "a1,a2,b1" {
		t.Fatalf("order: %s", got)
	}
	if h.a.selected() != "b1" {
		t.Fatalf("cursor starts at the end: %q", h.a.selected())
	}
	h.f.snap.Mail = append(h.f.snap.Mail, MailRow{Box: "human", ID: "c1", Root: "c1", From: "qa", To: []string{"human"}, Subject: "Bug", Date: t0.Add(-time.Minute)})
	h.send(tickMsg{})
	if h.a.selected() != "c1" {
		t.Fatalf("follows the new message: %q", h.a.selected())
	}
	h.keys("k")
	h.f.snap.Mail = append(h.f.snap.Mail, MailRow{Box: "human", ID: "d1", Root: "d1", From: "qa", To: []string{"human"}, Subject: "Bug 2", Date: t0})
	h.send(tickMsg{})
	if h.a.selected() != "b1" {
		t.Fatalf("moved up: stays put, got %q", h.a.selected())
	}
	// rule 24, kept (PLAN §7.2): enter reads the message, t shows its whole thread.
	h.key(tea.KeyEnter)
	h.last("open reviewer b1")
	h.key(tea.KeyEsc)
	h.keys("t")
	h.last("thread /b1")
}

// U6 (D44): shift-letter sorts; again reverses; age by time; the cursor keeps its row.
func TestSort(t *testing.T) {
	h := newH(t, 120, 30)
	h.keys("N")
	h.has("NAME↑")
	h.keys("N")
	h.has("NAME↓")
	if got := h.rowKeys(); got != "reviewer,builder-2,builder-1" || h.a.selected() != "builder-1" {
		t.Fatalf("desc: %s, cursor %q", got, h.a.selected())
	}
	h.keys("U")
	if got := h.rowKeys(); got != "builder-1,reviewer,builder-2" {
		t.Fatalf("unread asc (ties keep the default order): %s", got)
	}
	h.keys("U")
	if got := h.rowKeys(); !strings.HasPrefix(got, "builder-2,") {
		t.Fatalf("unread desc: %s", got)
	}
	h.keys("A")
	if got := h.rowKeys(); got != "builder-2,reviewer,builder-1" {
		t.Fatalf("activity by time, oldest first (as text 2s<4m<5m it would be reversed): %s", got)
	}
	h.has("ACTIVE↑")
	h.lacks("NAME↑", "UNREAD↓")
}

// U7 (D45): ctrl-r reloads now.
func TestCtrlR(t *testing.T) {
	h := newH(t, 100, 30)
	n := h.f.count("load")
	h.key(tea.KeyCtrlR)
	if h.f.count("load") != n+1 {
		t.Fatalf("loads %d -> %d", n, h.f.count("load"))
	}
}

// U8: help lists the new keys.
func TestHelpV2Keys(t *testing.T) {
	h := newH(t, 100, 50)
	h.keys("?")
	h.has("<N>", "Sort name", "<U>", "Sort unread")
	h.cmd("m")
	h.keys("?")
	h.has("<t>", "Thread", "<u>", "Read/Unread", "<F>", "Flag", "<ctrl-d>", "Delete", "<M>", "Sort mailbox")
}

// t on an agent lists the tasks it owns or reviews, by name rather than by a text filter
// (cox-builder-1's task isn't builder-1's); an empty list says so and how to see them all (D115).
func TestAgentTasks(t *testing.T) {
	h := newH(t, 120, 30)
	h.f.snap.Agents = append(h.f.snap.Agents, AgentRow{Name: "cox-builder-1", Persona: "builder", State: "remote", Status: "idle", Runtime: "coxswain"},
		AgentRow{Name: "orchestrator", Persona: "orchestrator", State: "running", Status: "idle"})
	h.f.snap.Tasks = append(h.f.snap.Tasks, &task.Task{ID: "T-3", Title: "Remote work", State: task.InProgress, Owner: "cox-builder-1", Reviewer: "reviewer", Created: t0})
	h.send(tickMsg{})
	h.cmd("agents")
	h.keys("t")
	h.has("Tasks(builder-1)[1]", "Login form")
	h.lacks("Remote work", "Signup")
	h.key(tea.KeyEsc)
	h.keys("jjt")
	h.has("Tasks(reviewer)[3]")
	h.key(tea.KeyEsc)
	h.keys("jt")
	h.has("Tasks(cox-builder-1)[1]", "Remote work")
	h.key(tea.KeyEsc)
	h.keys("jt")
	h.has("Tasks(orchestrator)[0]", "orchestrator has no tasks", "esc goes back")
}

// Confirming a kill or restart shows that it's under way until the result replaces it (D121).
func TestActionInProgress(t *testing.T) {
	h := newH(t, 120, 30)
	h.cmd("agents")
	h.send(tea.KeyMsg{Type: tea.KeyCtrlD})
	h.has("Kill builder-1?")
	_, cmd := h.a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	h.has("Killing builder-1…")
	h.a.opts.Now = func() time.Time { return t0.Add(time.Hour) } // a slow kill outlasts a flash
	h.has("Killing builder-1…")
	h.a.opts.Now = func() time.Time { return t0 }
	h.run(cmd)
	h.has("killed builder-1")
	h.lacks("Killing builder-1…")
	h.keys("r")
	h.keys("y")
	h.has("restarted builder-1")
}
