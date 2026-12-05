package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-watch/internal/config"
	"agent-watch/internal/persona"
	"agent-watch/internal/tmux/tmuxtest"
)

const piFirst = "harnesses:\n  - runtime: pi\n    model: vllm/qwen3.8-27b\n  - runtime: claude-code\n    model: claude-sonnet-5-5\n"

type notice struct{ agent, subject, body string }

// harnessSetup builds a manager whose team is one agent per persona front matter (workspace main),
// with a fake PATH holding only the given programs.
func harnessSetup(t *testing.T, onPath []string, fronts map[string]string) (*Manager, *tmuxtest.Fake, *[]notice) {
	t.Helper()
	ps, err := persona.Builtins()
	if err != nil {
		t.Fatal(err)
	}
	team := "[team]\n"
	for name, front := range fronts {
		p, err := persona.Parse([]byte("---\nname: " + name + "\nworkspace: main\n" + front + "---\nYou are {{.Agent}}.\n"))
		if err != nil {
			t.Fatalf("persona %s: %v", name, err)
		}
		ps[name] = p
		team += name + " = 1\n"
	}
	cfg, err := config.Parse([]byte(team), ps)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	f := tmuxtest.New()
	have := map[string]bool{}
	for _, p := range onPath {
		have[p] = true
	}
	var sent []notice
	m := &Manager{Root: root, Home: filepath.Join(root, ".aw"), Config: cfg, Tmux: f, AwBin: "/bin/aw",
		LookPath: func(p string) error {
			if have[p] {
				return nil
			}
			return errors.New("not found")
		},
		Notify: func(a, s, b string) error { sent = append(sent, notice{a, s, b}); return nil },
	}
	return m, f, &sent
}

func record(t *testing.T, m *Manager, name string) Effective {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(m.Home, "state", name+".harness.json"))
	if err != nil {
		t.Fatalf("no harness record: %v", err)
	}
	var e Effective
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatalf("record: %v\n%s", err, raw)
	}
	return e
}

// H4 (AC 1): the first usable entry wins.
func TestFirstHarnessUsed(t *testing.T) {
	m, f, sent := harnessSetup(t, []string{"pi", "claude"}, map[string]string{"b": piFirst})
	if err := m.Spawn("b"); err != nil {
		t.Fatal(err)
	}
	if len(f.Created) != 1 || !strings.Contains(f.Created[0].Cmd, "pi --model vllm/qwen3.8-27b ") {
		t.Fatalf("cmd: %+v", f.Created)
	}
	if e := record(t, m, "b"); e.Runtime != "pi" || e.Model != "vllm/qwen3.8-27b" || e.Fallback || len(e.Skipped) != 0 {
		t.Fatalf("record: %+v", e)
	}
	if len(*sent) != 0 {
		t.Fatalf("no fallback, no notice: %v", *sent)
	}
}

// H5 (AC 2, D30, D31): a missing first program falls back, recorded and notified once per start.
func TestFallbackHarness(t *testing.T) {
	m, f, sent := harnessSetup(t, []string{"claude"}, map[string]string{"b": piFirst})
	if err := m.Spawn("b"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.Created[0].Cmd, "claude --model claude-sonnet-5-5 ") {
		t.Fatalf("cmd: %s", f.Created[0].Cmd)
	}
	e := record(t, m, "b")
	if e.Runtime != "claude-code" || e.Model != "claude-sonnet-5-5" || !e.Fallback ||
		len(e.Skipped) != 1 || e.Skipped[0].Runtime != "pi" || e.Skipped[0].Reason != `"pi" not found on PATH` {
		t.Fatalf("record: %+v", e)
	}
	if len(*sent) != 1 || (*sent)[0].agent != "b" || !strings.Contains((*sent)[0].subject, "b") ||
		!strings.Contains((*sent)[0].subject, "claude-code") || !strings.Contains((*sent)[0].body, "pi") {
		t.Fatalf("notices: %+v", *sent)
	}
	f.Sessions["aw-b"].Dead = true
	if err := m.Spawn("b"); err != nil {
		t.Fatal(err)
	}
	if len(*sent) != 2 {
		t.Fatalf("one notice per start: %d", len(*sent))
	}
}

// H6 (AC 3): with nothing usable, nothing starts and the error explains every entry.
func TestNoUsableHarness(t *testing.T) {
	m, f, sent := harnessSetup(t, []string{"claude"}, map[string]string{
		"b": "harnesses:\n  - runtime: gpt-cli\n  - runtime: pi\n    model: vllm/q\n"})
	err := m.Spawn("b")
	for _, want := range []string{"no usable harness", `gpt-cli: unknown runtime "gpt-cli"`, `pi: "pi" not found on PATH`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error containing %q, got %v", want, err)
		}
	}
	if len(f.Created) != 0 || len(*sent) != 0 {
		t.Fatalf("nothing may start or notify: %d sessions, %d notices", len(f.Created), len(*sent))
	}
}

// H7 (D29): with aw.toml cmd set, the program check is skipped.
func TestCmdOverrideSkipsLookup(t *testing.T) {
	m, f, _ := harnessSetup(t, nil, map[string]string{"b": "runtime: shell\n"})
	m.Config.Agents[0].Cmd = "/opt/sh --norc"
	if err := m.Spawn("b"); err != nil {
		t.Fatal(err)
	}
	if f.Created[0].Cmd != "export PATH='/bin':\"$PATH\"; /opt/sh --norc" {
		t.Fatalf("cmd: %s", f.Created[0].Cmd)
	}
}

// H8 (rule 29): the default lookup searches aw's own directory first, then $PATH.
func TestDefaultLookPath(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "only-here"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(bin, "not-exec"), []byte("x"), 0o644)
	m := &Manager{AwBin: filepath.Join(bin, "aw")}
	t.Setenv("PATH", "/nonexistent")
	if err := m.lookPath("only-here"); err != nil {
		t.Fatalf("aw's dir must be searched: %v", err)
	}
	if err := m.lookPath("not-exec"); err == nil {
		t.Fatal("a non-executable file isn't a program")
	}
	if err := m.lookPath("aw-no-such-program-x"); err == nil {
		t.Fatal("want not found")
	}
	t.Setenv("PATH", bin)
	if err := (&Manager{AwBin: "aw"}).lookPath("only-here"); err != nil {
		t.Fatalf("$PATH must be searched: %v", err)
	}
}

func writeMCP(t *testing.T, m *Manager, names ...string) {
	t.Helper()
	srv := map[string]any{}
	for _, n := range names {
		srv[n] = map[string]string{"command": n + "-mcp"}
	}
	b, _ := json.Marshal(map[string]any{"mcpServers": srv})
	os.MkdirAll(m.Home, 0o755)
	if err := os.WriteFile(filepath.Join(m.Home, "mcp.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// S1 at the manager: only the listed servers from .aw/mcp.json reach the agent.
func TestSpawnMCPFromProject(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"claude"}, map[string]string{"r": "mcp: [honcho]\n"})
	writeMCP(t, m, "honcho", "github")
	if err := m.Spawn("r"); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(m.Home, "state", "r.mcp.json")
	if !strings.Contains(f.Created[0].Cmd, "--mcp-config "+cfg+" --strict-mcp-config") {
		t.Fatalf("cmd: %s", f.Created[0].Cmd)
	}
	raw, _ := os.ReadFile(cfg)
	if !strings.Contains(string(raw), "honcho-mcp") || strings.Contains(string(raw), "github") {
		t.Fatalf("config must hold only honcho: %s", raw)
	}
	if e := record(t, m, "r"); e.MCP == nil || strings.Join(*e.MCP, ",") != "honcho" {
		t.Fatalf("record mcp: %+v", e.MCP)
	}
}

// S2 (AC 9): an unknown server stops that agent only; Up starts the rest and reports it.
func TestUnknownMCPServer(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"claude"}, map[string]string{"bad": "mcp: [nope]\n", "good": ""})
	if err := m.Spawn("bad"); err == nil || !strings.Contains(err.Error(), `"nope"`) || !strings.Contains(err.Error(), "mcp.json") {
		t.Fatalf("no mcp.json: want error naming nope and mcp.json, got %v", err)
	}
	writeMCP(t, m, "honcho")
	if err := m.Spawn("bad"); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("want error naming nope, got %v", err)
	}
	if len(f.Created) != 0 {
		t.Fatal("bad must not start")
	}
	started, err := m.Up()
	if strings.Join(started, ",") != "good" || err == nil || !strings.Contains(err.Error(), "bad") || !strings.Contains(err.Error(), `"nope"`) {
		t.Fatalf("Up: started %v, err %v", started, err)
	}
	if len(f.Created) != 1 || f.Created[0].Name != "aw-good" {
		t.Fatalf("created: %+v", f.Created)
	}
}

// S3 at the manager: pi's own agent dir gets a real symlink to the user's models.json.
func TestSpawnPiAgentDir(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi"}, map[string]string{"q": "runtime: pi\nmcp: [honcho]\n"})
	writeMCP(t, m, "honcho")
	m.PiHome = t.TempDir()
	os.WriteFile(filepath.Join(m.PiHome, "models.json"), []byte(`{"providers":{}}`), 0o600)
	if err := m.Spawn("q"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(m.Home, "state", "q.pi")
	if !strings.Contains(f.Created[0].Cmd, "--agent-dir "+dir) {
		t.Fatalf("cmd: %s", f.Created[0].Cmd)
	}
	if target, err := os.Readlink(filepath.Join(dir, "models.json")); err != nil || target != filepath.Join(m.PiHome, "models.json") {
		t.Fatalf("models.json link: %q %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mcp.json")); err != nil {
		t.Fatal(err)
	}
	// A restart replaces the link instead of failing on it.
	f.Sessions["aw-q"].Dead = true
	if err := m.Spawn("q"); err != nil {
		t.Fatalf("restart: %v", err)
	}
}

// T4 through Spawn: a tool the adapter can't map starts nothing.
func TestSpawnBadTool(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"pi"}, map[string]string{"q": "runtime: pi\ntools:\n  allow: [web]\n"})
	if err := m.Spawn("q"); err == nil || !strings.Contains(err.Error(), `"web"`) {
		t.Fatalf("want error naming web, got %v", err)
	}
	if len(f.Created) != 0 {
		t.Fatal("nothing may start")
	}
}

// D31: Effective reads the record of a running agent and resolves a stopped one now.
func TestEffective(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"claude"}, map[string]string{"b": piFirst + "readonly: true\n"})
	if e, err := m.Effective("b"); err != nil || e.Runtime != "claude-code" || !e.Fallback ||
		strings.Join(e.Deny, ",") != "edit,write,notebook" || e.MCP != nil {
		t.Fatalf("stopped: %+v %v", e, err)
	}
	if err := m.Spawn("b"); err != nil {
		t.Fatal(err)
	}
	m.LookPath = func(string) error { return nil } // pi installed after the start
	if e, _ := m.Effective("b"); e.Runtime != "claude-code" {
		t.Fatalf("running must show what started: %+v", e)
	}
	os.Remove(filepath.Join(m.Home, "state", "b.harness.json")) // started by an older aw: no record
	if e, err := m.Effective("b"); err != nil || e.Runtime != "pi" {
		t.Fatalf("running without a record resolves now: %+v %v", e, err)
	}
	delete(f.Sessions, "aw-b")
	if e, _ := m.Effective("b"); e.Runtime != "pi" {
		t.Fatalf("stopped must show what would start now: %+v", e)
	}
}

// D30 (rule 24, kept): a failed notice is an error, but the agent stays started.
func TestNotifyFailure(t *testing.T) {
	m, f, _ := harnessSetup(t, []string{"claude"}, map[string]string{"b": piFirst})
	m.Notify = func(string, string, string) error { return errors.New("mailbox full") }
	if err := m.Spawn("b"); err == nil || !strings.Contains(err.Error(), "telling the human failed") || !strings.Contains(err.Error(), "mailbox full") {
		t.Fatalf("want the notice failure reported, got %v", err)
	}
	if !f.HasSession("aw-b") {
		t.Fatal("the session must stay up")
	}
}

// failNew is a tmux whose sessions never start.
type failNew struct{ *tmuxtest.Fake }

func (failNew) NewSession(string, string, map[string]string, string) error {
	return errors.New("server exited")
}

// D30 (mutant M3): a fallback whose session fails to start tells nobody about a fallback.
func TestNoNoticeWhenStartFails(t *testing.T) {
	m, f, sent := harnessSetup(t, []string{"claude"}, map[string]string{"b": piFirst})
	m.Tmux = failNew{f}
	if err := m.Spawn("b"); err == nil || !strings.Contains(err.Error(), "server exited") {
		t.Fatalf("want the tmux error, got %v", err)
	}
	if len(*sent) != 0 {
		t.Fatalf("no notice for a start that failed: %+v", *sent)
	}
}
