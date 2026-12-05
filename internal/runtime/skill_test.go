package runtime

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// Cycle 14: the agent-watch skill installed per agent (D59).

func withSkill(s Spec) Spec {
	s.Skill = map[string][]byte{"SKILL.md": []byte("---\nname: agent-watch\n---\nhi\n"), "references/mail.md": []byte("mail\n")}
	return s
}

// S3: claude-code gets a plugin dir holding the skill.
func TestClaudeCodeSkill(t *testing.T) {
	l := launch(t, "claude-code", withSkill(spec()))
	dir := "/w/.aw/state/builder-1.plugin"
	if !strings.HasSuffix(l.Command, " --plugin-dir "+dir) {
		t.Fatalf("command: %s", l.Command)
	}
	var manifest struct{ Name, Description string }
	if err := json.Unmarshal(l.Files[dir+"/.claude-plugin/plugin.json"], &manifest); err != nil || manifest.Name != "agent-watch" || manifest.Description == "" {
		t.Fatalf("plugin.json: %+v, %v", manifest, err)
	}
	if string(l.Files[dir+"/skills/agent-watch/SKILL.md"]) == "" || string(l.Files[dir+"/skills/agent-watch/references/mail.md"]) != "mail\n" {
		t.Fatalf("skill files: %v", keys(l.Files))
	}
	if len(l.Clean) != 1 || l.Clean[0] != dir {
		t.Fatalf("clean: %v", l.Clean)
	}
	if l := launch(t, "claude-code", spec()); strings.Contains(l.Command, "--plugin-dir") || len(l.Clean) != 0 {
		t.Fatalf("no skill: %s %v", l.Command, l.Clean)
	}
}

// S4: pi gets --skill pointing at the skill's own dir; shell gets AW_SKILL_DIR.
func TestPiAndShellSkill(t *testing.T) {
	l := launch(t, "pi", withSkill(piSpec()))
	dir := "/w/.aw/state/builder-1.skills"
	if !strings.HasSuffix(l.Command, " --skill "+dir+"/agent-watch") || string(l.Files[dir+"/agent-watch/references/mail.md"]) != "mail\n" ||
		len(l.Clean) != 1 || l.Clean[0] != dir {
		t.Fatalf("pi: %s files %v clean %v", l.Command, keys(l.Files), l.Clean)
	}
	if l := launch(t, "pi", piSpec()); strings.Contains(l.Command, "--skill") {
		t.Fatalf("pi without skill: %s", l.Command)
	}
	sh := launch(t, "shell", withSkill(spec()))
	if sh.Env["AW_SKILL_DIR"] != dir+"/agent-watch" || sh.Files[dir+"/agent-watch/SKILL.md"] == nil || len(sh.Clean) != 1 {
		t.Fatalf("shell: env %v files %v", sh.Env, keys(sh.Files))
	}
}

// S5 (R5): a hostile state dir reaches the program as one argument.
func TestSkillPathSurvivesShell(t *testing.T) {
	hostile := "/tmp/it's a \"dir\" $(id) `id`;\n"
	for _, rt := range []string{"claude-code", "pi"} {
		s := withSkill(spec())
		s.SettingsFile = hostile + "/state/builder-1.settings.json"
		s.Cmd = `printf '%s\0'`
		out, err := exec.Command("sh", "-c", launch(t, rt, s).Command).Output()
		if err != nil {
			t.Fatalf("%s: sh: %v", rt, err)
		}
		args := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		want := map[string]string{"claude-code": hostile + "/state/builder-1.plugin", "pi": hostile + "/state/builder-1.skills/agent-watch"}[rt]
		if args[len(args)-1] != want {
			t.Fatalf("%s: last arg %q, want %q", rt, args[len(args)-1], want)
		}
	}
}
