package agent

import (
	"strings"
	"testing"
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
	restarted, err := m.SetHarness("pib", &Override{Runtime: "claude-code", Model: "claude-opus-5-5"})
	if err != nil || !restarted {
		t.Fatalf("restarted=%v err=%v", restarted, err)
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
