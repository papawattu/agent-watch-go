package runtime

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func spec() Spec {
	return Spec{Agent: "builder-1", Persona: "builder", Model: "claude-sonnet-5-5",
		PromptFile: "/w/.aw/prompts/builder-1.md", SettingsFile: "/w/.aw/state/builder-1.settings.json", AwBin: "/usr/local/bin/aw"}
}

func launch(t *testing.T, runtime string, s Spec) Launch {
	t.Helper()
	a, err := For(runtime)
	if err != nil {
		t.Fatal(err)
	}
	l, err := a.Launch(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// R1
func TestClaudeCodeCommand(t *testing.T) {
	l := launch(t, "claude-code", spec())
	want := "claude --model claude-sonnet-5-5 --append-system-prompt-file /w/.aw/prompts/builder-1.md --settings /w/.aw/state/builder-1.settings.json"
	if l.Command != want {
		t.Fatalf("command:\n got %s\nwant %s", l.Command, want)
	}
	s := spec()
	s.Readonly = true
	s.Cmd = "/opt/claude/bin/claude --verbose"
	l = launch(t, "claude-code", s)
	if !strings.HasPrefix(l.Command, "/opt/claude/bin/claude --verbose --model ") ||
		!strings.HasSuffix(l.Command, " --disallowedTools Edit,Write,NotebookEdit") {
		t.Fatalf("override/readonly: %s", l.Command)
	}
}

// R2
func TestClaudeCodeHooks(t *testing.T) {
	l := launch(t, "claude-code", spec())
	raw, ok := l.Files["/w/.aw/state/builder-1.settings.json"]
	if !ok {
		t.Fatalf("settings file not produced: %v", l.Files)
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, raw)
	}
	// W12: SessionStart reports idle, or a fresh agent would never be nudged.
	for event, state := range map[string]string{"SessionStart": "idle", "UserPromptSubmit": "busy", "Stop": "idle", "Notification": "waiting"} {
		h := settings.Hooks[event]
		if len(h) != 1 || len(h[0].Hooks) != 1 || h[0].Hooks[0].Type != "command" ||
			h[0].Hooks[0].Command != "/usr/local/bin/aw status "+state {
			t.Errorf("%s hook: %+v", event, h)
		}
	}
}

// R3
func TestShellAdapter(t *testing.T) {
	l := launch(t, "shell", spec())
	if l.Command != "bash" || l.Env["AW_PERSONA_PROMPT"] != "/w/.aw/prompts/builder-1.md" {
		t.Fatalf("shell launch: %+v", l)
	}
}

// R4
func TestUnknownRuntime(t *testing.T) {
	if _, err := For("gpt-cli"); err == nil || !strings.Contains(err.Error(), "gpt-cli") {
		t.Fatalf("want error naming runtime, got %v", err)
	}
}

// R5 (rule 6): hostile values survive a real shell unchanged.
func TestCommandSurvivesShell(t *testing.T) {
	s := spec()
	s.Model = "x; touch pwned $(id) `id`"
	s.PromptFile = "/tmp/it's a \"prompt\"\n.md"
	s.SettingsFile = "/tmp/set tings.json"
	s.Cmd = `printf '%s\n'` // print each argument on its own line instead of running claude
	l := launch(t, "claude-code", s)
	out, err := exec.Command("sh", "-c", l.Command).Output()
	if err != nil {
		t.Fatalf("sh: %v", err)
	}
	want := strings.Join([]string{"--model", s.Model, "--append-system-prompt-file", s.PromptFile, "--settings", s.SettingsFile}, "\n") + "\n"
	if string(out) != want {
		t.Fatalf("args through sh:\n got %q\nwant %q", out, want)
	}
	if ShellQuote("") != "''" {
		t.Fatal("empty string must quote to ''")
	}
}
