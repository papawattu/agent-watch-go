package watch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"agent-watch/internal/mail"
)

// W1: two watchers saving one state file concurrently never leave it unreadable.
func TestSaveConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "watcher.json")
	long := &state{Agents: map[string]*agentState{}}
	for i := range 40 {
		long.Agents["agent-"+strconv.Itoa(i)] = &agentState{Status: "busy", Nudged: []string{"aaaaaaaaaa", "bbbbbbbbbb"}}
	}
	short := &state{Agents: map[string]*agentState{"a": {Status: "idle"}}}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for _, st := range []*state{long, short} {
		wg.Add(1)
		go func(st *state) {
			defer wg.Done()
			w := &Watcher{StateFile: path}
			for range 500 {
				if err := w.save(st); err != nil {
					errs <- err
					return
				}
			}
		}(st)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	reads := 0
loop:
	for {
		select {
		case <-done:
			break loop
		default:
		}
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		reads++
		var v state
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatalf("read %d: state file unreadable: %v (tail %q)", reads, err, b[max(0, len(b)-10):])
		}
	}
	close(errs)
	for err := range errs {
		t.Fatalf("save: %v", err)
	}
}

func writeState(t *testing.T, fx *fixture, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(fx.w.StateFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fx.w.StateFile, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// W2: trailing bytes after the state don't stop readers; Tick rewrites the file clean.
func TestLoadTrailing(t *testing.T) {
	fx := setup(t, "[team]\narchitect = 1\n")
	since := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	good := `{"agents":{"architect":{"alert":"stalled","alert_since":"` + since.Format(time.RFC3339) + `","nudged":["m1"]}}}`
	writeState(t, fx, good+"\n}")

	if d, err := StateDamage(fx.w.StateFile); err != nil || !strings.Contains(d, "trailing") {
		t.Errorf("StateDamage = %q, %v; want trailing", d, err)
	}
	al, err := Alerts(fx.w.StateFile)
	if err != nil {
		t.Fatalf("Alerts: %v", err)
	}
	if al["architect"].Kind != "stalled" {
		t.Errorf("Alerts = %+v", al)
	}
	nu, err := Nudged(fx.w.StateFile)
	if err != nil || len(nu["architect"]) != 1 {
		t.Errorf("Nudged = %v, %v", nu, err)
	}

	r := fx.tick()
	if !strings.Contains(r.State, "repaired") {
		t.Errorf("Report.State = %q, want repaired", r.State)
	}
	b, err := os.ReadFile(fx.w.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Errorf("after Tick: %v", err)
	}
	if d, _ := StateDamage(fx.w.StateFile); d != "" {
		t.Errorf("after Tick StateDamage = %q", d)
	}
	if r := fx.tick(); r.State != "" {
		t.Errorf("second Tick State = %q, want none", r.State)
	}
}

// W3: an unreadable state is moved aside; the watcher starts fresh and tells the human once.
func TestLoadUnreadable(t *testing.T) {
	fx := setup(t, "[team]\narchitect = 1\n")
	writeState(t, fx, "garbage")
	if d, err := StateDamage(fx.w.StateFile); err != nil || !strings.Contains(d, "unreadable") {
		t.Errorf("StateDamage = %q, %v; want unreadable", d, err)
	}
	r := fx.tick()
	if !strings.Contains(r.State, "watcher.json.bad-") {
		t.Errorf("Report.State = %q, want the quarantine path", r.State)
	}
	bad, _ := filepath.Glob(fx.w.StateFile + ".bad-*")
	if len(bad) != 1 {
		t.Fatalf("quarantined files = %v", bad)
	}
	if b, _ := os.ReadFile(bad[0]); string(b) != "garbage" {
		t.Errorf("quarantined content = %q", b)
	}
	if d, _ := StateDamage(fx.w.StateFile); d != "" {
		t.Errorf("after Tick StateDamage = %q", d)
	}
	fx.tick()
	es, err := fx.store.List(mail.Human, false)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range es {
		if strings.Contains(e.Message.Subject, "watcher state") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("human got %d watcher-state mails, want 1", n)
	}
}

// W4: one lock holder; the second is refused with the first's pid; Unlock frees it.
func TestWatchLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "watcher.lock")
	l, err := TakeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = TakeLock(path)
	if !errors.Is(err, ErrLocked) || !strings.Contains(err.Error(), strconv.Itoa(os.Getpid())) {
		t.Fatalf("second TakeLock = %v, want ErrLocked naming pid %d", err, os.Getpid())
	}
	if err := l.Unlock(); err != nil {
		t.Fatal(err)
	}
	l2, err := TakeLock(path)
	if err != nil {
		t.Fatalf("after Unlock: %v", err)
	}
	l2.Unlock()
}
