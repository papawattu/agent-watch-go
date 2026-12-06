package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// coxEnv is a project with [coxswain] on context kc, namespace samples, and a fake cluster.
func coxEnv(t *testing.T) *env {
	e := initialised(t)
	cfg := filepath.Join(e.root, ".aw", "aw.toml")
	orig, _ := os.ReadFile(cfg)
	os.WriteFile(cfg, append(orig, []byte("\n[coxswain]\ncontext = \"kc\"\nnamespaces = [\"samples\"]\n")...), 0o644)
	raw, err := os.ReadFile("../coxswain/testdata/states.json")
	if err != nil {
		t.Fatal(err)
	}
	e.cluster = map[string][]byte{"kubectl --context kc get loops.coxswain.wattu.com -n samples -o json": raw}
	return e
}

// C2 (D96)
func TestLoopList(t *testing.T) {
	e := initialised(t)
	e.fails("", "not configured", "loop", "list")
	if len(e.ran) != 0 {
		t.Fatal("no [coxswain]: no kubectl")
	}
	e = coxEnv(t)
	out := e.run("", "loop", "list")
	for _, want := range []string{"NAME", "PHASE", "WAITING", "awaiting", "AwaitingApproval", "approval", "Paused←Implementing", "blocked: token budget", "fresh", "Pending"} {
		if !strings.Contains(out, want) {
			t.Fatalf("list lacks %q:\n%s", want, out)
		}
	}
	if out := e.run("builder-1", "loop", "list"); !strings.Contains(out, "awaiting") {
		t.Fatal("agents may read loops (Q4)")
	}
}

// C3 (D96): acting on a loop is the human's, with exactly one argv and no shell.
func TestLoopActions(t *testing.T) {
	e := coxEnv(t)
	n := len(e.ran)
	e.fails("orchestrator", "for the human", "loop", "approve", "awaiting")
	e.fails("builder-1", "for the human", "loop", "pause", "paused")
	if len(e.ran) != n {
		t.Fatalf("an agent's action ran %q", e.ran[n:])
	}
	e.run("", "loop", "approve", "awaiting")
	if got := strings.Join(e.ran[len(e.ran)-1], " "); got != "kubectl-cox --context kc -n samples approve awaiting" {
		t.Fatalf("approve argv: %s", got)
	}
	e.fails("", "reason", "loop", "reject", "awaiting")
	e.run("", "loop", "reject", "awaiting", "--reason", "too broad; rm -rf /")
	last := e.ran[len(e.ran)-1]
	if last[len(last)-1] != "too broad; rm -rf /" || last[len(last)-2] != "--reason" {
		t.Fatalf("the reason must be one argv element: %q", last)
	}
	n = len(e.ran)
	e.fails("", "not a Loop name", "loop", "approve", "--", "-rf")
	e.fails("", "not a Loop name", "loop", "approve", "a;b")
	e.fails("", "no loop", "loop", "approve", "ghost")
	if len(e.ran) > n+1 { // the ghost lookup lists, and runs nothing else
		t.Fatalf("ran %q", e.ran[n:])
	}
	e.run("", "loop", "show", "samples/paused")
	if got := strings.Join(e.ran[len(e.ran)-1], " "); got != "kubectl-cox --context kc -n samples describe paused" {
		t.Fatalf("show argv: %s", got)
	}
	e.run("builder-1", "loop", "logs", "paused", "--component", "verify")
	if got := strings.Join(e.ran[len(e.ran)-1], " "); got != "kubectl-cox --context kc -n samples logs paused --component verify --tail 500" {
		t.Fatalf("logs argv: %s", got)
	}
}

// C4 (D97)
func TestWhoShowsLoops(t *testing.T) {
	if out := initialised(t).run("", "who"); strings.Contains(out, "coxswain") {
		t.Fatalf("off: %s", out)
	}
	e := coxEnv(t)
	if out := e.run("", "who"); !strings.Contains(out, "coxswain (kc): 5 loops — 1 awaiting approval, 1 paused, 2 running, 1 done") {
		t.Fatalf("who:\n%s", out)
	}
	e.clusterErr = errors.New("error: context \"kc\" does not exist\nmore")
	if out := e.run("", "who"); !strings.Contains(out, `coxswain: unreachable (coxswain (kc): error: context "kc" does not exist)`) {
		t.Fatalf("unreachable:\n%s", out)
	}
}

// C1 (cycle 22, D98): the TUI backend lists Loops at most once per poll, and a cluster error
// never fails Load.
func TestTUIBackendLoops(t *testing.T) {
	e := coxEnv(t)
	b, err := newTUIBackend(e.deps("", &bytes.Buffer{}, &bytes.Buffer{}, ""))
	if err != nil {
		t.Fatal(err)
	}
	lists := func() int {
		n := 0
		for _, a := range e.ran {
			if len(a) > 3 && a[3] == "get" {
				n++
			}
		}
		return n
	}
	s, err := b.Load()
	if err != nil || s.Coxswain != "kc" || len(s.Loops) != 5 || s.LoopsErr != "" {
		t.Fatalf("load: %v %q %d %q", err, s.Coxswain, len(s.Loops), s.LoopsErr)
	}
	s, _ = b.Load() // a second later: the cached list
	if lists() != 1 || len(s.Loops) != 5 {
		t.Fatalf("listed %d times; %d loops", lists(), len(s.Loops))
	}
	e.clk = e.clk.Add(16 * time.Second)
	e.clusterErr = errors.New("connection refused")
	s, err = b.Load()
	if err != nil || lists() != 2 || s.LoopsErr == "" || !strings.Contains(s.LoopsErr, "connection refused") {
		t.Fatalf("after the poll interval, unreachable: %v, %d lists, %q", err, lists(), s.LoopsErr)
	}
	e.clusterErr = nil
	e.cluster["kubectl-cox --context kc -n samples history paused"] = []byte("decisions\n")
	if out, err := b.Loop("samples", "paused", "history"); err != nil || out != "decisions\n" {
		t.Fatalf("Loop: %q %v", out, err)
	}
	if _, err := b.Loop("samples", "-rf", "approve"); err == nil {
		t.Fatal("a bad name reached kubectl-cox")
	}
}

// C1 (cycle 23): aw watch mails the human about a Loop event from the cluster.
func TestWatchLoops(t *testing.T) {
	e := coxEnv(t)
	if out := e.run("", "watch", "--once"); strings.Contains(out, "loop") {
		t.Fatalf("the first pass mails nothing: %s", out)
	}
	raw := e.cluster["kubectl --context kc get loops.coxswain.wattu.com -n samples -o json"]
	e.cluster["kubectl --context kc get loops.coxswain.wattu.com -n samples -o json"] =
		bytes.Replace(raw, []byte(`"planAttempt": 2`), []byte(`"planAttempt": 3`), 1)
	e.clk = e.clk.Add(time.Minute)
	out := e.run("", "watch", "--once")
	if !strings.Contains(out, "mailed human: samples/awaiting approval") {
		t.Fatalf("watch output: %s", out)
	}
	if m := e.run("", "mail", "read", "latest"); !strings.Contains(m, "loop awaiting: awaiting approval") {
		t.Fatalf("human's mail:\n%s", m)
	}
	e.clusterErr = errors.New("connection refused")
	e.clk = e.clk.Add(time.Minute)
	if out := e.run("", "watch", "--once"); !strings.Contains(out, "coxswain unreachable: coxswain (kc): connection refused") {
		t.Fatalf("outage: %s", out)
	}
}
