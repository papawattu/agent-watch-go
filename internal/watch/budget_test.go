package watch

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-watch/internal/mail"
	"agent-watch/internal/task"
	"agent-watch/internal/usage"
)

func (fx *fixture) wakes() []usage.Wake {
	fx.t.Helper()
	ws, err := usage.ReadWakes(fx.w.WakeLog)
	if err != nil {
		fx.t.Fatal(err)
	}
	return ws
}

// W3 (D75): every line the watcher types is logged with what it was about.
func TestWatcherLogsWakes(t *testing.T) {
	fx := setup(t, "[team]\nbuilder = 1\norchestrator = 1\n")
	fx.w.WakeLog = filepath.Join(fx.m.Home, "state", "typed.jsonl")
	fx.spawn("builder", "orchestrator")
	fx.ready("builder", "orchestrator")
	ws := fx.wakes()
	if len(ws) != 2 || ws[0].Kind != "kickoff" || ws[1].Kind != "kickoff" || !ws[0].At.Equal(fx.clk.Now()) {
		t.Fatalf("kickoffs: %+v", ws)
	}
	if _, err := fx.store.Send(&mail.Message{From: "orchestrator", To: []string{"builder"}, Subject: "go", Kind: "status", Task: "T-7", Body: "b\n"}); err != nil {
		t.Fatal(err)
	}
	fx.mail("orchestrator", "builder", "plain")
	fx.status("builder", "idle")
	fx.tick()
	ws = fx.wakes()
	if len(ws) != 3 || ws[2].Agent != "builder" || ws[2].Kind != "mail" || ws[2].Detail != "-,status" || ws[2].Task != "T-7" {
		t.Fatalf("mail wake: %+v", ws[len(ws)-1])
	}
	// Mail about two tasks names neither.
	for _, id := range []string{"T-8", "T-9"} {
		if _, err := fx.store.Send(&mail.Message{From: "orchestrator", To: []string{"builder"}, Subject: id, Kind: "status", Task: id, Body: "b\n"}); err != nil {
			t.Fatal(err)
		}
	}
	fx.status("builder", "idle")
	fx.tick()
	if ws := fx.wakes(); len(ws) != 4 || ws[3].Task != "" || ws[3].Detail != "status" {
		t.Fatalf("two tasks: %+v", ws[len(ws)-1])
	}
	fx.setTasks(fx.task("T-1", task.Assigned, "builder", time.Hour))
	fx.status("builder", "idle") // the turn that read the mail ended
	fx.tick()
	fx.clk.Add(4 * time.Minute) // idle past idle_after
	fx.tick()
	ws = fx.wakes()
	if last := ws[len(ws)-1]; len(ws) != 5 || last.Kind != "work" || last.Detail != task.Assigned || last.Task != "T-1" {
		t.Fatalf("work wake: %+v", ws)
	}
	fx.status("builder", "busy")
	fx.clk.Add(time.Hour)
	fx.tick()
	if n := len(fx.wakes()); n != 5 {
		t.Fatalf("nothing typed, nothing logged: %d wakes", n)
	}
}

func human(fx *fixture, about string) []*mail.Message {
	var out []*mail.Message
	for _, m := range fx.inbox(mail.Human) {
		if strings.Contains(m.Subject, about) {
			out = append(out, m)
		}
	}
	return out
}

// B1 (D77): once a day when today's known cost passes the budget.
func TestDailyBudget(t *testing.T) {
	fx := setup(t, oneAgent)
	var turns []usage.Turn
	fx.w.Usage = func() ([]usage.Turn, error) { return turns, nil }
	fx.w.DailyBudget = 20
	now := fx.clk.Now()
	turns = []usage.Turn{
		{Agent: "architect", Time: now.Add(-time.Hour), Cost: 12, CostKnown: true},
		{Agent: "architect", Time: now.Add(-30 * time.Hour), Cost: 100, CostKnown: true}, // yesterday
		{Agent: "architect", Time: now.Add(-time.Minute)},                                // unknown cost
	}
	fx.tick()
	if n := len(human(fx, "budget")); n != 0 {
		t.Fatalf("$12 of $20: no mail, got %d", n)
	}
	turns = append(turns, usage.Turn{Agent: "architect", Time: now, Cost: 13, CostKnown: true})
	fx.tick()
	fx.tick()
	m := one(t, "budget mail", human(fx, "budget"))
	if !strings.Contains(m.Subject, "$25.00") || !strings.Contains(m.Subject, "$20.00") || !strings.Contains(m.Body, "1 turn") || m.Kind != "status" {
		t.Fatalf("budget mail: %q\n%s", m.Subject, m.Body)
	}
	fx.clk.Add(24 * time.Hour)
	turns = append(turns, usage.Turn{Agent: "architect", Time: fx.clk.Now(), Cost: 21, CostKnown: true})
	fx.tick()
	if n := len(human(fx, "budget")); n != 2 {
		t.Fatalf("a new day over budget mails again: %d", n)
	}
}

// B2 (D77): once per episode when an agent burns faster than burn_alert for burn_for.
func TestBurnAlert(t *testing.T) {
	fx := setup(t, twoAgents)
	var turns []usage.Turn
	fx.w.Usage = func() ([]usage.Turn, error) { return turns, nil }
	fx.w.BurnAlert = 1000
	burn := func(agent string, tokens int64) {
		turns = append(turns, usage.Turn{Agent: agent, Time: fx.clk.Now(), In: tokens})
	}
	burn("architect", 20000) // 2000/min over 10 minutes
	fx.tick()
	if n := len(human(fx, "burning")); n != 0 {
		t.Fatalf("not yet burn_for: %d", n)
	}
	fx.clk.Add(5 * time.Minute)
	burn("architect", 20000)
	fx.tick()
	m := one(t, "burn mail", human(fx, "burning"))
	if !strings.Contains(m.Subject, "architect") || strings.Contains(m.Subject, "orchestrator") {
		t.Fatalf("burn mail: %q", m.Subject)
	}
	fx.clk.Add(time.Minute)
	burn("architect", 20000)
	fx.tick()
	if n := len(human(fx, "burning")); n != 1 {
		t.Fatalf("one mail per episode: %d", n)
	}
	fx.clk.Add(30 * time.Minute) // quiet: the episode ends
	fx.tick()
	burn("architect", 20000)
	fx.tick()
	fx.clk.Add(5 * time.Minute)
	burn("architect", 20000)
	fx.tick()
	if n := len(human(fx, "burning")); n != 2 {
		t.Fatalf("a new episode mails again: %d", n)
	}
}
