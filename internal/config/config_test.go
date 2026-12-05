package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-watch/internal/persona"
)

func personas(t *testing.T) map[string]*persona.Persona {
	t.Helper()
	ps, err := persona.Builtins()
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func parse(t *testing.T, doc string) *Config {
	t.Helper()
	c, err := Parse([]byte(doc), personas(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return c
}

func agentNames(c *Config) string {
	var n []string
	for _, a := range c.Agents {
		n = append(n, a.Name)
	}
	return strings.Join(n, ",")
}

// C1
func TestDefaults(t *testing.T) {
	c := parse(t, "")
	if c.Settings.PollMS != 500 || c.Settings.Nudge != "idle" || c.Settings.MaxHops != 10 || c.Settings.IntegrationBranch != "main" ||
		c.Settings.RateLimit != 20 {
		t.Fatalf("defaults: %+v", c.Settings)
	}
}

// C2
func TestTeamExpansion(t *testing.T) {
	c := parse(t, `
[team]
orchestrator = 1
builder = 2
qa = 0
reviewer = 1
`)
	if got := agentNames(c); got != "builder-1,builder-2,orchestrator,reviewer" {
		t.Fatalf("agents = %s", got)
	}
	a, ok := c.Agent("builder-2")
	if !ok || a.Persona.Name != "builder" {
		t.Fatalf("builder-2: %+v", a)
	}
}

// C3 + C6 + C9
func TestAgentOverridesAndAdditions(t *testing.T) {
	c := parse(t, `
[team]
builder = 2

[[agent]]
name = "builder-1"
cwd = "./web"
model = "claude-opus-5-5"

[[agent]]
name = "builder-ui"
persona = "builder"
`)
	if got := agentNames(c); got != "builder-1,builder-2,builder-ui" {
		t.Fatalf("agents = %s", got)
	}
	b1, _ := c.Agent("builder-1")
	if b1.Cwd != "./web" || b1.Model != "claude-opus-5-5" || b1.Persona.Name != "builder" {
		t.Fatalf("override: %+v", b1)
	}
	b2, _ := c.Agent("builder-2")
	if b2.Model != b2.Persona.Model || b2.Cwd != "." {
		t.Fatalf("defaults from persona: model=%q cwd=%q", b2.Model, b2.Cwd)
	}
}

// C3b, C4, C5, C8
func TestConfigErrors(t *testing.T) {
	cases := map[string]struct{ doc, mention string }{
		"new agent without persona": {"[[agent]]\nname = \"x\"\n", "persona"},
		"unknown persona in team":   {"[team]\nwizard = 1\n", "wizard"},
		"unknown persona in agent":  {"[[agent]]\nname = \"x\"\npersona = \"wizard\"\n", "wizard"},
		"duplicate agent":           {"[[agent]]\nname = \"x\"\npersona = \"qa\"\n[[agent]]\nname = \"x\"\npersona = \"qa\"\n", "duplicate"},
		"reserved name":             {"[[agent]]\nname = \"human\"\npersona = \"qa\"\n", "human"},
		"path name":                 {"[[agent]]\nname = \"a/b\"\npersona = \"qa\"\n", "a/b"},
		"unknown key":               {"[teams]\nqa = 1\n", "teams"},
		"negative count":            {"[team]\nqa = -1\n", "qa"},
		"persona conflicts w/ team": {"[team]\nqa = 1\n[[agent]]\nname = \"qa\"\npersona = \"builder\"\n", "conflicts"},
	}
	for name, tc := range cases {
		_, err := Parse([]byte(tc.doc), personas(t))
		if err == nil || !strings.Contains(err.Error(), tc.mention) {
			t.Errorf("%s: want error mentioning %q, got %v", name, tc.mention, err)
		}
	}
}

// C7
func TestDirectory(t *testing.T) {
	c := parse(t, "[team]\nbuilder = 2\nreviewer = 1\n")
	got, err := c.Directory().Resolve("reviewer", []string{"@builder"})
	if err != nil || strings.Join(got, ",") != "builder-1,builder-2" {
		t.Fatalf("directory: %v %v", got, err)
	}
}

func TestLoadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aw.toml")
	os.WriteFile(p, []byte("[settings]\nproject = \"acme\"\n[team]\nqa = 1\n"), 0o644)
	c, err := Load(p, personas(t))
	if err != nil || c.Settings.Project != "acme" || agentNames(c) != "qa" {
		t.Fatalf("Load: %+v %v", c, err)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "nope.toml"), personas(t)); err == nil {
		t.Fatal("missing file should error")
	}
}

// W7 + W7c: allow_from matches agent name, persona, or *; human and watcher always send; human always receives.
func TestPolicy(t *testing.T) {
	c := parse(t, "[team]\nbuilder = 2\nreviewer = 1\nqa = 1\ndevops = 1\narchitect = 1\norchestrator = 1\nproduct-owner = 1\n")
	allowed := [][2]string{
		{"orchestrator", "builder-1"}, // builder allow_from lists orchestrator (agent name == persona name)
		{"qa", "builder-2"},           // by persona
		{"builder-2", "reviewer"},     // reviewer allows persona "builder"
		{"devops", "architect"},       // architect allows *
		{"human", "product-owner"},    // human always sends
		{"watcher", "reviewer"},       // watcher always sends
		{"builder-1", "human"},        // human always receives
	}
	for _, p := range allowed {
		if err := c.Policy(p[0], p[1]); err != nil {
			t.Errorf("%s -> %s should be allowed: %v", p[0], p[1], err)
		}
	}
	refused := [][2]string{
		{"devops", "reviewer"},         // not in reviewer allow_from (devops -> builder is allowed since D19)
		{"builder-1", "product-owner"}, // product-owner: human, orchestrator, architect, qa
		{"ghost", "architect"},         // unknown sender, even with *
	}
	for _, p := range refused {
		err := c.Policy(p[0], p[1])
		if err == nil || !strings.Contains(err.Error(), p[0]) || !strings.Contains(err.Error(), p[1]) {
			t.Errorf("%s -> %s should be refused with both names in the error, got %v", p[0], p[1], err)
		}
	}
}

// H3 (D29): aw.toml model/cmd can't override a persona with several harnesses.
func TestOverrideNeedsSingleHarness(t *testing.T) {
	ps, err := persona.Builtins()
	if err != nil {
		t.Fatal(err)
	}
	two, err := persona.Parse([]byte("---\nname: picky\nharnesses:\n  - runtime: pi\n    model: vllm/q\n  - runtime: claude-code\n---\nb\n"))
	if err != nil {
		t.Fatal(err)
	}
	ps["picky"] = two
	for _, key := range []string{"model", "cmd"} {
		_, err := Parse([]byte("[[agent]]\nname = \"p\"\npersona = \"picky\"\n"+key+" = \"x\"\n"), ps)
		if err == nil || !strings.Contains(err.Error(), "agent p") || !strings.Contains(err.Error(), key+" needs a single harness") {
			t.Errorf("%s: want refusal naming agent p and %s, got %v", key, key, err)
		}
	}
	if _, err := Parse([]byte("[[agent]]\nname = \"p\"\npersona = \"picky\"\ncwd = \"web\"\n"), ps); err != nil {
		t.Fatalf("other overrides still work: %v", err)
	}
}
