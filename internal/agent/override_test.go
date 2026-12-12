package agent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// D135: a running agent is switched to another runtime: it's restarted on it, the record says
// so, and the switch outlasts a restart until it's cleared.
func TestSetHarnessRestarts(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi", "claude"}, map[string]string{"pib": piFirst})
	if err := m.Spawn("pib"); err != nil {
		t.Fatal(err)
	}
	if !runs(f.Created[0].Cmd, "pi") {
		t.Fatalf("first start: %s", f.Created[0].Cmd)
	}
	sw, err := m.SetHarness("pib", &Override{Runtime: "claude-code", Model: "claude-opus-5-5"})
	if err != nil || !sw.Restarted {
		t.Fatalf("switched=%+v err=%v", sw, err)
	}
	last := f.Created[len(f.Created)-1]
	if !runs(last.Cmd, "claude") || !strings.Contains(last.Cmd, "claude-opus-5-5") {
		t.Fatalf("after switch: %s", last.Cmd)
	}
	if e := record(t, m, "pib"); e.Runtime != "claude-code" || !e.Override || e.Fallback {
		t.Fatalf("record = %+v", e)
	}
	if err := m.Restart("pib"); err != nil {
		t.Fatal(err)
	}
	if last := f.Created[len(f.Created)-1]; !runs(last.Cmd, "claude") {
		t.Fatalf("a restart dropped the switch: %s", last.Cmd)
	}
	if _, err := m.SetHarness("pib", nil); err != nil {
		t.Fatal(err)
	}
	if last := f.Created[len(f.Created)-1]; !runs(last.Cmd, "pi") || !strings.Contains(last.Cmd, "vllm/qwen3.8-27b") {
		t.Fatalf("after clear: %s", last.Cmd)
	}
	if e := record(t, m, "pib"); e.Override {
		t.Fatalf("record = %+v", e)
	}
}

// D135: without a model, the persona's model for that runtime is used.
func TestSetHarnessPersonaModel(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi", "claude"}, map[string]string{"pib": piFirst})
	if _, err := m.SetHarness("pib", &Override{Runtime: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	if len(f.Created) != 0 {
		t.Fatal("a stopped agent was started")
	}
	e, err := m.Resolve("pib")
	if err != nil || e.Runtime != "claude-code" || e.Model != "claude-sonnet-5-5" || !e.Override {
		t.Fatalf("resolve = %+v, %v", e, err)
	}
}

// D135: a harness that can't start is refused and changes nothing; the running agent stays up.
func TestSetHarnessRefused(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi"}, map[string]string{"pib": piFirst})
	if err := m.Spawn("pib"); err != nil {
		t.Fatal(err)
	}
	for _, o := range []*Override{{Runtime: "claude-code"}, {Runtime: "gpt-cli"}} {
		if _, err := m.SetHarness("pib", o); err == nil {
			t.Fatalf("%s: no error", o.Runtime)
		}
	}
	if o, err := m.HarnessOverride("pib"); err != nil || o != nil {
		t.Fatalf("override = %+v, %v", o, err)
	}
	if len(f.Created) != 1 || len(f.Killed) != 0 {
		t.Fatalf("created %d, killed %v", len(f.Created), f.Killed)
	}
}

// D135: aw.toml's cmd is for its own runtime: a switch to another one runs that runtime's program.
func TestSetHarnessDropsCmd(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi"}, map[string]string{"cc": "runtime: claude-code\n"})
	a, _ := m.Config.Agent("cc")
	a.Cmd = "/opt/claude-wrapper"
	if _, err := m.SetHarness("cc", &Override{Runtime: "pi", Model: "vllm/q"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Spawn("cc"); err != nil {
		t.Fatal(err)
	}
	if c := f.Created[0].Cmd; !runs(c, "pi") || strings.Contains(c, "wrapper") {
		t.Fatalf("cmd = %s", c)
	}
}

// runs reports whether a launch command runs program (after its PATH export).
func runs(cmd, program string) bool {
	_, rest, _ := strings.Cut(cmd, "; ")
	return strings.HasPrefix(rest, program+" ")
}

// D136: a hand-off request for a running agent is checked, then kept as pending without a
// restart; a switch now drops it; a stopped agent is switched at once.
func TestRequestHarness(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi"}, map[string]string{"pib": piFirst})
	if err := m.Spawn("pib"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RequestHarness("pib", &Override{Runtime: "claude-code"}, time.Now()); err == nil {
		t.Fatal("claude isn't on PATH, but the request was kept")
	}
	if p, _ := m.PendingHarness("pib"); p != nil {
		t.Fatalf("pending = %+v", p)
	}
	pending, err := m.RequestHarness("pib", nil, time.Now())
	if err != nil || !pending || len(f.Created) != 1 {
		t.Fatalf("pending=%v err=%v created=%d", pending, err, len(f.Created))
	}
	if p, err := m.PendingHarness("pib"); err != nil || p == nil || p.Override != nil || p.At.IsZero() {
		t.Fatalf("pending = %+v, %v", p, err)
	}
	if _, err := m.SetHarness("pib", &Override{Runtime: "pi", Model: "x"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := m.PendingHarness("pib"); p != nil {
		t.Fatalf("a switch now kept the pending one: %+v", p)
	}
	if err := m.Stop("pib"); err != nil {
		t.Fatal(err)
	}
	pending, err = m.RequestHarness("pib", nil, time.Now())
	if err != nil || pending {
		t.Fatalf("stopped: pending=%v err=%v", pending, err)
	}
	if o, _ := m.HarnessOverride("pib"); o != nil {
		t.Fatalf("not switched at once: %+v", o)
	}
}

const coxTeam = "[team]\nbuilder = 1\n[coxswain]\ncontext = \"kc\"\nnamespaces = [\"aw-cox\"]\nrepo = \"https://example.invalid/r.git\"\ngit_remote = \"cox\"\n"

// D137: a running local agent switched to coxswain is stopped, its uncommitted work on its task
// branch is committed, and it's remote for every reader of the config, including another
// process's; back from coxswain, its session starts. Without a Loop template it's refused.
func TestSetHarnessCoxswain(t *testing.T) {
	needGit(t)
	m, f := setup(t, coxTeam)
	gitRepo(t, m.Root)
	if err := m.Spawn("builder"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetHarness("builder", &Override{Runtime: Coxswain}); err == nil || !strings.Contains(err.Error(), "Loop template") {
		t.Fatalf("no template: %v", err)
	}
	os.MkdirAll(filepath.Join(m.Home, "loops"), 0o755)
	os.WriteFile(filepath.Join(m.Home, "loops", "builder.yaml"), []byte("spec: {}\n"), 0o644)
	ws := filepath.Join(m.Home, "worktrees", "builder")
	if out, err := exec.Command("git", "-C", ws, "switch", "-q", "-c", "aw/builder/T-1").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	os.WriteFile(filepath.Join(ws, "half.go"), []byte("package half\n"), 0o644)

	sw, err := m.SetHarness("builder", &Override{Runtime: Coxswain})
	if err != nil || !sw.Stopped || sw.Committed != "aw/builder/T-1" {
		t.Fatalf("switched=%+v err=%v", sw, err)
	}
	if f.HasSession("aw-builder") {
		t.Fatal("session still running")
	}
	if a, _ := m.Config.Agent("builder"); !a.Remote() || a.Template != "builder" {
		t.Fatalf("agent = %+v", a)
	}
	if out, _ := exec.Command("git", "-C", ws, "status", "--porcelain").Output(); len(out) != 0 {
		t.Fatalf("not committed: %s", out)
	}
	if out, _ := exec.Command("git", "-C", ws, "log", "-1", "--format=%s").Output(); !strings.Contains(string(out), "carried over to coxswain") {
		t.Fatalf("last commit: %s", out)
	}
	if err := m.Spawn("builder"); !errors.Is(err, ErrRemote) {
		t.Fatalf("spawned a remote agent: %v", err)
	}
	other, _ := setup(t, coxTeam) // another process: same state, its own config
	other.Home = m.Home
	if err := other.ApplyOverrides(); err != nil {
		t.Fatal(err)
	}
	if a, _ := other.Config.Agent("builder"); !a.Remote() {
		t.Fatal("another process doesn't see the switch")
	}

	sw, err = m.SetHarness("builder", nil)
	if err != nil || !sw.Started || !f.HasSession("aw-builder") {
		t.Fatalf("back: switched=%+v err=%v", sw, err)
	}
	if a, _ := m.Config.Agent("builder"); a.Remote() {
		t.Fatal("still remote")
	}
}

// D137: coxswain needs [coxswain] in aw.toml.
func TestSetHarnessCoxswainUnconfigured(t *testing.T) {
	m, _ := setup(t, mainOnlyTeam)
	if _, err := m.SetHarness("orchestrator", &Override{Runtime: Coxswain}); err == nil || !strings.Contains(err.Error(), "[coxswain]") {
		t.Fatalf("err = %v", err)
	}
}
