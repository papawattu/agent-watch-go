package cli

import (
	"strings"
	"testing"
)

// D135: aw harness shows, switches and clears an agent's harness; only the human may switch.
func TestHarnessCmd(t *testing.T) {
	e := harnessProject(t, map[string]string{"pib": piThenClaude})
	e.path = []string{"pi", "claude"}
	e.run("", "up", "--no-watch")
	if out := e.run("", "harness", "pib"); !strings.Contains(out, "pib: pi vllm/qwen3.8-27b") {
		t.Fatalf("show: %s", out)
	}
	e.fails("pib", "only the human", "harness", "pib", "claude-code")
	e.fails("", "unknown runtime", "harness", "pib", "gpt-cli")
	if out := e.run("", "harness", "pib", "claude-code", "claude-opus-5-5"); !strings.Contains(out, "pib restarted on claude-code claude-opus-5-5") {
		t.Fatalf("switch: %s", out)
	}
	if out := e.run("", "harness", "pib"); !strings.Contains(out, "claude-code (switched) claude-opus-5-5") {
		t.Fatalf("show after switch: %s", out)
	}
	if out := e.run("", "who"); !strings.Contains(out, "claude-code (switched)") {
		t.Fatalf("who: %s", out)
	}
	if out := e.run("", "harness", "pib", "--clear"); !strings.Contains(out, "persona's harnesses") {
		t.Fatalf("clear: %s", out)
	}
	if out := e.run("", "harness", "pib"); !strings.Contains(out, "pib: pi vllm/qwen3.8-27b") {
		t.Fatalf("show after clear: %s", out)
	}
}

// D135: the TUI backend parses "<runtime> [model]" and "" (clear).
func TestParseHarness(t *testing.T) {
	for in, want := range map[string]string{"": "<nil>", "persona": "<nil>", "pi": "pi/", " claude-code  claude-opus-5-5 ": "claude-code/claude-opus-5-5"} {
		o, err := parseHarness(in)
		got := "<nil>"
		if o != nil {
			got = o.Runtime + "/" + o.Model
		}
		if err != nil || got != want {
			t.Errorf("%q: %s, %v; want %s", in, got, err, want)
		}
	}
	for _, bad := range []string{"gpt-cli", "pi a b"} {
		if _, err := parseHarness(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}
