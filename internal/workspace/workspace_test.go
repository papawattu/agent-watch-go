package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// R2a
func TestMatch(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"**", "a.go", true},
		{"**", "src/deep/a.go", true},
		{"docs/**", "docs/adr/0001.md", true},
		{"docs/**", "docs/x.md", true},
		{"docs/**", "docsx/x.md", false},
		{"docs/**", "src/docs/x.md", false},
		{"tests/e2e/**", "tests/e2e/login_test.go", true},
		{"tests/e2e/**", "tests/unit/a_test.go", false},
		{"**/*.lock", "go.lock", true},
		{"**/*.lock", "web/yarn.lock", true},
		{"**/*.lock", "web/yarn.lock.bak", false},
		{"src/**/gen.go", "src/gen.go", true},
		{"src/**/gen.go", "src/a/b/gen.go", true},
		{"src/**/gen.go", "src/a/b/gen.go.orig", false},
		{"*.md", "README.md", true},
		{"*.md", "docs/README.md", false}, // * stays in one segment
		{"src/*", "src/a.go", true},
		{"src/*", "src/a/b.go", false}, // a whole-segment * is still one segment
		{"*", "a/b", false},
		{"Dockerfile*", "Dockerfile", true},
		{"Dockerfile*", "Dockerfile.dev", true},
		{"Dockerfile*", "build/Dockerfile", false},
		{"Makefile", "Makefile", true},
		{"Makefile", "Makefile2", false},
		{"docker-compose*.yml", "docker-compose.ci.yml", true},
		{"?.go", "a.go", true},
		{"?.go", "ab.go", false},
		{"a.go", "a.go", true},
		{"a.[ch]", "a.c", false}, // brackets are literal, not classes
		{"a.[ch]", "a.[ch]", true},
		// hostile paths never match
		{"**", "../x", false},
		{"**", "/etc/passwd", false},
		{"docs/**", "docs/../src/x.go", false},
		{"**", "", false},
	}
	for _, c := range cases {
		if got := Match(c.glob, c.path); got != c.want {
			t.Errorf("Match(%q, %q) = %v, want %v", c.glob, c.path, got, c.want)
		}
	}
	if !Allowed([]string{"docs/**", "Makefile"}, "Makefile") || Allowed([]string{"docs/**"}, "src/a.go") || Allowed(nil, "a") {
		t.Fatal("Allowed")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, file, content, msg string) {
	t.Helper()
	write(t, filepath.Join(dir, file), content)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
}

// repo makes a main repo with one commit and worktrees for the given agents on aw/<agent>/base.
func repo(t *testing.T, agents ...string) (root string, wt map[string]string) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test (-short)")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Parallel()
	root = t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	commit(t, root, "README.md", "hello\n", "init")
	wt = map[string]string{}
	for _, a := range agents {
		dir := filepath.Join(root, ".aw", "worktrees", a)
		git(t, root, "worktree", "add", "-q", "-B", "aw/"+a+"/base", dir)
		wt[a] = dir
	}
	write(t, filepath.Join(root, ".git", "info", "exclude"), ".aw/\n")
	return root, wt
}

// R0b (git side): Switch creates the branch from the integration branch, and returns to it later.
func TestSwitch(t *testing.T) {
	root, wt := repo(t, "builder")
	b := wt["builder"]
	commit(t, root, "main.txt", "on main\n", "main moves on")

	if err := Switch(b, "aw/builder/T-1", "main"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Branch(b); got != "aw/builder/T-1" {
		t.Fatalf("branch %q", got)
	}
	if _, err := os.Stat(filepath.Join(b, "main.txt")); err != nil {
		t.Fatal("task branch should start from the integration branch, not the base branch")
	}
	commit(t, b, "feature.go", "package x\n", "feature")
	if err := Switch(b, "aw/builder/base", "main"); err != nil {
		t.Fatal(err)
	}
	if err := Switch(b, "aw/builder/T-1", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b, "feature.go")); err != nil {
		t.Fatal("switching back to an existing task branch lost its commits")
	}
	err := Switch(b, "bad name..x", "main")
	if err == nil || !strings.Contains(err.Error(), "bad name..x") {
		t.Fatalf("bad branch name: %v", err)
	}
}

// R1 (git side): Detach puts the reviewer on the builder's commit, which stays the builder's branch.
func TestDetach(t *testing.T) {
	root, wt := repo(t, "builder", "reviewer")
	_ = root
	Switch(wt["builder"], "aw/builder/T-1", "main")
	commit(t, wt["builder"], "feature.go", "package x\n", "feature")
	tip, err := Head(wt["builder"], "HEAD")
	if err != nil || len(tip) != 40 {
		t.Fatalf("Head: %q %v", tip, err)
	}
	if err := Detach(wt["reviewer"], "aw/builder/T-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Head(wt["reviewer"], "HEAD"); got != tip {
		t.Fatalf("reviewer HEAD %s, want %s", got, tip)
	}
	if br, err := Branch(wt["reviewer"]); br != "" || err != nil {
		t.Fatalf("reviewer should be detached, on %q (%v)", br, err)
	}
	if br, _ := Branch(wt["builder"]); br != "aw/builder/T-1" {
		t.Fatalf("builder lost its branch: %q", br)
	}
	// A dirty worktree refuses, with git's reason, and HEAD doesn't move.
	write(t, filepath.Join(wt["reviewer"], "feature.go"), "package y\n")
	commit(t, wt["builder"], "feature.go", "package z\n", "more")
	err = Detach(wt["reviewer"], "aw/builder/T-1")
	if err == nil || !strings.Contains(err.Error(), "feature.go") {
		t.Fatalf("dirty detach: %v", err)
	}
	if got, _ := Head(wt["reviewer"], "HEAD"); got != tip {
		t.Fatal("HEAD moved after a refused detach")
	}
}

func TestClean(t *testing.T) {
	root, _ := repo(t)
	if err := Clean(root); err != nil {
		t.Fatalf("fresh repo: %v", err)
	}
	// Untracked files (like a fresh project's uncommitted .aw/aw.toml) don't count.
	write(t, filepath.Join(root, "new.txt"), "x")
	if err := Clean(root); err != nil {
		t.Fatalf("untracked file should not make it dirty: %v", err)
	}
	write(t, filepath.Join(root, "README.md"), "edited\n")
	if err := Clean(root); err == nil || !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("modified tracked file: %v", err)
	}
}

// R2b (D15)
func TestChanged(t *testing.T) {
	root, wt := repo(t, "qa", "reviewer", "builder")
	_ = root
	commit(t, wt["qa"], "tests/e2e/a_test.go", "package e2e\n", "e2e")
	commit(t, wt["qa"], "src/x.go", "package src\n", "sneaky")
	write(t, filepath.Join(wt["qa"], "qa/plan.md"), "plan\n")
	got, err := Changed(wt["qa"], "main", "aw/qa/")
	want := []string{"qa/plan.md", "src/x.go", "tests/e2e/a_test.go"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("qa changed: %v %v, want %v", got, err, want)
	}

	// D15 refined (found by mutation N12): a branch of the agent's own naming doesn't hide commits.
	git(t, wt["qa"], "switch", "-q", "-c", "scratch", "main")
	commit(t, wt["qa"], "src/y.go", "package src\n", "hidden?")
	if got, _ := Changed(wt["qa"], "main", "aw/qa/"); !reflect.DeepEqual(got, []string{"qa/plan.md", "src/y.go"}) {
		t.Fatalf("commits on a non-aw branch must count: %v", got)
	}

	Switch(wt["builder"], "aw/builder/T-1", "main")
	commit(t, wt["builder"], "src/feature.go", "package src\n", "feature")
	Detach(wt["reviewer"], "aw/builder/T-1")
	if got, err := Changed(wt["reviewer"], "main", "aw/reviewer/"); err != nil || len(got) != 0 {
		t.Fatalf("reviewer on the builder's commits should have no changes of its own: %v %v", got, err)
	}
	// On another agent's aw/ branch by name (the builder has moved off it): still not the reviewer's commits.
	Switch(wt["builder"], "aw/builder/base", "main")
	git(t, wt["reviewer"], "switch", "-q", "aw/builder/T-1")
	if got, _ := Changed(wt["reviewer"], "main", "aw/reviewer/"); len(got) != 0 {
		t.Fatalf("reviewer on the builder's named branch: %v", got)
	}
	git(t, wt["reviewer"], "switch", "-q", "--detach", "aw/builder/T-1")
	write(t, filepath.Join(wt["reviewer"], "src", "fix.go"), "package src\n")
	write(t, filepath.Join(wt["reviewer"], "src", "feature.go"), "package changed\n")
	if got, _ := Changed(wt["reviewer"], "main", "aw/reviewer/"); !reflect.DeepEqual(got, []string{"src/feature.go", "src/fix.go"}) {
		t.Fatalf("reviewer's own edits: %v", got)
	}
}

// R3 (git side)
func TestMergeCleanAndConflict(t *testing.T) {
	root, wt := repo(t, "builder", "builder2")
	Switch(wt["builder"], "aw/builder/T-1", "main")
	commit(t, wt["builder"], "feature.go", "package x\n", "feature")
	conflicts, err := Merge(root, "aw/builder/T-1", "Merge T-1: feature")
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("clean merge: %v %v", conflicts, err)
	}
	if _, err := os.Stat(filepath.Join(root, "feature.go")); err != nil {
		t.Fatal("merged file missing on main")
	}
	if msg := git(t, root, "log", "-1", "--format=%s"); msg != "Merge T-1: feature" {
		t.Fatalf("merge commit message %q", msg)
	}
	if parents := git(t, root, "log", "-1", "--format=%P"); len(strings.Fields(parents)) != 2 {
		t.Fatal("want a merge commit (--no-ff)")
	}

	Switch(wt["builder2"], "aw/builder2/T-2", "main")
	commit(t, wt["builder2"], "README.md", "builder2's readme\n", "edit readme")
	commit(t, root, "README.md", "main's readme\n", "main edits readme")
	before := git(t, root, "rev-parse", "HEAD")
	conflicts, err = Merge(root, "aw/builder2/T-2", "Merge T-2")
	if err != nil || !reflect.DeepEqual(conflicts, []string{"README.md"}) {
		t.Fatalf("conflict: %v %v", conflicts, err)
	}
	if after := git(t, root, "rev-parse", "HEAD"); after != before {
		t.Fatal("a conflicting merge moved main")
	}
	if _, err := os.Stat(filepath.Join(root, ".git", "MERGE_HEAD")); err == nil {
		t.Fatal("merge left in progress")
	}
	if err := Clean(root); err != nil {
		t.Fatalf("main not clean after an aborted merge: %v", err)
	}
	if _, err := Merge(root, "no-such-branch", "x"); err == nil || !strings.Contains(err.Error(), "no-such-branch") {
		t.Fatalf("missing branch: %v", err)
	}
}
