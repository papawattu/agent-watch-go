package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readProjects(t *testing.T, path string) (map[string]any, map[string]map[string]any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	projects := map[string]map[string]any{}
	if p, ok := top["projects"].(map[string]any); ok {
		for k, v := range p {
			projects[k] = v.(map[string]any)
		}
	}
	return top, projects
}

// D133: an untrusted root is marked trusted; other settings and entries are kept.
func TestTrustClaudeMarksRoot(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".claude.json")
	os.WriteFile(cfg, []byte(`{"numStartups": 12345678901234567, "oauthAccount": {"x": 1},
  "projects": {"/elsewhere": {"hasTrustDialogAccepted": true, "allowedTools": ["Bash"]},
               "/p": {"allowedTools": [], "hasTrustDialogAccepted": false}}}`), 0o600)
	changed, err := TrustClaude(cfg, "/p", "/p/.aw/worktrees/builder-1")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	top, projects := readProjects(t, cfg)
	if projects["/p"]["hasTrustDialogAccepted"] != true || projects["/p"]["allowedTools"] == nil {
		t.Fatalf("/p = %v", projects["/p"])
	}
	if projects["/elsewhere"]["allowedTools"] == nil || top["oauthAccount"] == nil {
		t.Fatalf("lost other settings: %v", top)
	}
	if b, _ := os.ReadFile(cfg); !strings.Contains(string(b), "12345678901234567") {
		t.Fatal("a large number was rounded")
	}
	if st, _ := os.Stat(cfg); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode())
	}
	if changed, err := TrustClaude(cfg, "/p", "/p/.aw/worktrees/builder-1"); err != nil || changed {
		t.Fatalf("second call: changed=%v err=%v", changed, err)
	}
}

// D133: a trusted ancestor is enough, as it is for Claude Code; the file isn't touched.
func TestTrustClaudeTrustedAncestor(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), ".claude.json")
	orig := `{"projects":{"/home/u/projects":{"hasTrustDialogAccepted":true}}}`
	os.WriteFile(cfg, []byte(orig), 0o600)
	if changed, err := TrustClaude(cfg, "/home/u/projects/app", "/home/u/projects/app/.aw/scratch/po"); err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if b, _ := os.ReadFile(cfg); string(b) != orig {
		t.Fatalf("rewritten: %s", b)
	}
}

// D133: no config means Claude Code has never run; nothing is created. "" means leave it.
func TestTrustClaudeNoConfig(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), ".claude.json")
	for _, c := range []string{cfg, ""} {
		if changed, err := TrustClaude(c, "/p", "/p"); err != nil || changed {
			t.Fatalf("%q: changed=%v err=%v", c, changed, err)
		}
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatal("config was created")
	}
}

// D133: a cwd outside the root trusts just that folder; a symlinked config is written through.
func TestTrustClaudeOutsideRootAndSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles.json")
	os.WriteFile(real, []byte(`{}`), 0o600)
	link := filepath.Join(dir, ".claude.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := TrustClaude(link, "/p", "/infra"); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced")
	}
	_, projects := readProjects(t, real)
	if projects["/infra"]["hasTrustDialogAccepted"] != true || projects["/p"] != nil {
		t.Fatalf("projects = %v", projects)
	}
}

// D133: Spawn marks the root trusted for a claude-code agent and tells the human once.
func TestSpawnTrustsRootForClaude(t *testing.T) {
	m, _ := setup(t, mainOnlyTeam)
	m.ClaudeConfig = filepath.Join(t.TempDir(), ".claude.json")
	os.WriteFile(m.ClaudeConfig, []byte(`{}`), 0o600)
	var told []string
	m.Notify = func(_, subject, _ string) error { told = append(told, subject); return nil }
	for _, a := range []string{"orchestrator", "architect"} {
		if err := m.Spawn(a); err != nil {
			t.Fatal(err)
		}
	}
	_, projects := readProjects(t, m.ClaudeConfig)
	if projects[m.Root]["hasTrustDialogAccepted"] != true {
		t.Fatalf("projects = %v", projects)
	}
	if len(told) != 1 || !strings.Contains(told[0], "trusted") {
		t.Fatalf("told = %v", told)
	}
}
