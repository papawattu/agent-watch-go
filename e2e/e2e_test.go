// Package e2e runs the real aw binary against real tmux with shell personas (no LLM calls).
package e2e

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-watch/internal/testenv"
)

var awBin string

func TestMain(m *testing.M) {
	flag.Parse()
	if testing.Short() {
		os.Exit(m.Run()) // every test skips itself
	}
	dir, err := os.MkdirTemp("", "aw-e2e-bin-")
	if err != nil {
		panic(err)
	}
	awBin = filepath.Join(dir, "aw")
	if out, err := exec.Command("go", "build", "-o", awBin, "../cmd/aw").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building aw: %v\n%s", err, out)
		os.Exit(1)
	}
	code := testenv.RunIsolated(m) // private TMUX_TMPDIR + leak check
	os.RemoveAll(dir)
	os.Exit(code)
}

type project struct {
	t   *testing.T
	dir string
}

// e2e marks a test as end-to-end: skipped with -short or without tmux, run in parallel.
// Call it once, first, in every test.
func e2e(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("e2e (-short)")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	t.Parallel()
}

// newProject creates a project whose agents all run bash (shell runtime).
func newProject(t *testing.T, agents ...string) *project {
	t.Helper()
	p := &project{t: t, dir: t.TempDir()}
	p.must("init")
	var cfg strings.Builder
	cfg.WriteString("[settings]\nproject = \"e2e\"\n")
	for _, a := range agents {
		persona := filepath.Join(p.dir, ".aw", "personas", a+".md")
		b, err := os.ReadFile(persona)
		if err != nil {
			t.Fatalf("persona %s: %v", a, err)
		}
		b = []byte(strings.Replace(string(b), "\nname: "+a+"\n", "\nname: "+a+"\nruntime: shell\n", 1))
		if err := os.WriteFile(persona, b, 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&cfg, "[[agent]]\nname = %q\npersona = %q\ncmd = \"bash --norc --noprofile\"\n", a, a)
	}
	if err := os.WriteFile(filepath.Join(p.dir, ".aw", "aw.toml"), []byte(cfg.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.aw("", "down") })
	return p
}

// gitRepo makes the project dir a git repo with one commit, for worktree personas.
// Identity is passed with -c so no git config is read or written (rule 18).
func (p *project) gitRepo() {
	p.t.Helper()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=e2e", "-c", "user.email=e2e@invalid", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = p.dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			p.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// aw runs the binary in the project dir as agent `as` ("" = human).
func (p *project) aw(as string, args ...string) (string, error) {
	cmd := exec.Command(awBin, args...)
	cmd.Dir = p.dir
	for _, kv := range os.Environ() {
		// Drop our own agent identity and tmux client vars, but keep TMUX_TMPDIR (test isolation).
		if !strings.HasPrefix(kv, "AW_") && !strings.HasPrefix(kv, "TMUX=") && !strings.HasPrefix(kv, "TMUX_PANE=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if as != "" {
		cmd.Env = append(cmd.Env, "AW_AGENT="+as)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (p *project) must(args ...string) string {
	p.t.Helper()
	out, err := p.aw("", args...)
	if err != nil {
		p.t.Fatalf("aw %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (p *project) mustAs(as string, args ...string) string {
	p.t.Helper()
	out, err := p.aw(as, args...)
	if err != nil {
		p.t.Fatalf("[%s] aw %s: %v\n%s", as, strings.Join(args, " "), err, out)
	}
	return out
}

// inPane types a command line into an agent's pane and waits until want appears in the pane.
// Use shell arithmetic in want (e.g. $((40+2)) -> 42) so the typed line itself can't match.
func (p *project) inPane(agent, line, want string) string {
	p.t.Helper()
	p.must("prompt", agent, line)
	var out string
	for i := 0; i < 50; i++ {
		out, _ = p.aw("", "peek", agent, "-n", "40")
		if strings.Contains(out, want) {
			return out
		}
		time.Sleep(100 * time.Millisecond)
	}
	p.t.Fatalf("pane %s never showed %q:\n%s", agent, want, out)
	return ""
}

type who struct {
	Name, Persona, State, Status string
	ExitStatus                   int `json:"exit_status"`
	Unread                       int
}

func (p *project) who() map[string]who {
	p.t.Helper()
	var rows []who
	if err := json.Unmarshal([]byte(p.must("who", "--json")), &rows); err != nil {
		p.t.Fatal(err)
	}
	m := map[string]who{}
	for _, r := range rows {
		m[r.Name] = r
	}
	return m
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 50; i++ {
		if f() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// X1
func TestE2EMailFlowFromInsideSessions(t *testing.T) {
	e2e(t)
	p := newProject(t, "orchestrator", "architect")
	p.must("up", "--no-watch")
	p.must("task", "new", "-s", "Login") // D5: --task must name an existing task

	p.inPane("orchestrator", "aw status busy && aw mail send architect -s 'Design T-1' --kind design --task T-1 -m 'Need an ADR' && echo SENT-$((40+2))", "SENT-42")
	w := p.who()
	if w["architect"].Unread != 1 || w["orchestrator"].Status != "busy" || w["architect"].State != "running" {
		t.Fatalf("who after send: %+v", w)
	}

	p.inPane("architect", "aw mail reply latest --kind design -m 'ADR-0001 ready' && echo REPLIED-$((40+2))", "REPLIED-42")
	th := p.mustAs("orchestrator", "mail", "thread", "latest")
	if !strings.Contains(th, "Need an ADR") || !strings.Contains(th, "ADR-0001 ready") || !strings.Contains(th, "From: architect") {
		t.Fatalf("thread:\n%s", th)
	}

	p.must("down")
	for name, r := range p.who() {
		if r.State != "stopped" || r.Status != "-" {
			t.Errorf("%s after down: %+v", name, r)
		}
	}
}

// X2
func TestE2ETwoProjectsDoNotCollide(t *testing.T) {
	e2e(t)
	a := newProject(t, "architect")
	b := newProject(t, "architect")
	a.must("up", "--no-watch")
	b.must("up", "--no-watch")
	a.inPane("architect", "echo PROJ=A-$((1+1))", "PROJ=A-2")
	b.inPane("architect", "echo PROJ=B-$((1+2))", "PROJ=B-3")
	if out := a.must("peek", "architect"); strings.Contains(out, "PROJ=B-3") {
		t.Fatal("project A sees project B's pane")
	}
	a.must("down")
	if a.who()["architect"].State != "stopped" || b.who()["architect"].State != "running" {
		t.Fatalf("down in A affected B: A=%+v B=%+v", a.who()["architect"], b.who()["architect"])
	}
}

// X3
func TestE2ECrashAndRestart(t *testing.T) {
	e2e(t)
	p := newProject(t, "architect")
	p.must("up", "--no-watch")
	p.must("prompt", "architect", "exit 7")
	eventually(t, "architect exited(7)", func() bool {
		r := p.who()["architect"]
		return r.State == "exited" && r.ExitStatus == 7
	})
	if out := p.must("up", "--no-watch"); !strings.Contains(out, "architect") {
		t.Fatalf("up should restart the dead agent: %s", out)
	}
	out := p.inPane("architect", `echo "A=$AW_AGENT W=$(aw who --json | head -c 1)Z"`, "W=[Z")
	if !strings.Contains(out, "A=architect W=[Z") {
		t.Fatalf("restarted pane env/PATH:\n%s", out)
	}
}

// X4
func TestE2EPromptIsLiteral(t *testing.T) {
	e2e(t)
	p := newProject(t, "architect")
	p.must("up", "--no-watch")
	p.inPane("architect", `printf 'R=%s\n' "$((6*7))" C-c`, "R=C-c")
}

// W9: the nudge is typed into the pane only while the agent reports idle, and only once.
func TestE2ENudgeOnlyWhenIdle(t *testing.T) {
	e2e(t)
	p := newProject(t, "orchestrator", "architect")
	p.must("up", "--no-watch")
	p.inPane("architect", "aw status busy && echo BUSY-$((1+1))", "BUSY-2")
	p.mustAs("orchestrator", "mail", "send", "architect", "-s", "Design T-9", "-m", "please")
	p.must("watch", "--once")
	if out := p.must("peek", "architect"); strings.Contains(out, "new message") {
		t.Fatalf("nudged a busy agent:\n%s", out)
	}
	p.inPane("architect", "aw status idle && echo IDLE-$((1+2))", "IDLE-3")
	if out := p.must("watch", "--once"); !strings.Contains(out, "nudged architect") {
		t.Fatalf("watch output: %s", out)
	}
	eventually(t, "nudge in pane", func() bool {
		return strings.Contains(p.must("peek", "architect"), "Design T-9")
	})
	p.must("watch", "--once")
	time.Sleep(300 * time.Millisecond)
	if n := strings.Count(p.must("peek", "architect", "-n", "100"), "new message"); n != 1 {
		t.Fatalf("want exactly one nudge in the pane, found %d", n)
	}
}

// W10e: a crashed agent is restarted by the watcher after its backoff, with a working env inside.
func TestE2EWatcherRestartsCrashedAgent(t *testing.T) {
	e2e(t)
	p := newProject(t, "architect")
	p.must("up", "--no-watch")
	p.must("prompt", "architect", "exit 3")
	eventually(t, "architect exited", func() bool { return p.who()["architect"].State == "exited" })
	if out := p.must("watch", "--once"); !strings.Contains(out, "restart architect") {
		t.Fatalf("first pass should schedule: %s", out)
	}
	time.Sleep(1100 * time.Millisecond)
	if out := p.must("watch", "--once"); !strings.Contains(out, "restarted architect") {
		t.Fatalf("second pass should restart: %s", out)
	}
	p.inPane("architect", `echo "A=$AW_AGENT W=$(aw who --json | head -c 1)Z"`, "A=architect W=[Z")
}

// X7: a task moves through review by mail sent from inside the agents' sessions.
func TestE2ETaskMovesByMail(t *testing.T) {
	e2e(t)
	p := newProject(t, "orchestrator", "builder", "reviewer")
	p.gitRepo()
	p.must("up", "--no-watch")
	p.must("task", "new", "-s", "Login form")
	p.mustAs("orchestrator", "task", "assign", "T-1", "builder", "--reviewer", "reviewer")

	p.inPane("builder", "aw task start T-1 && aw mail send reviewer -s 'Review T-1' --kind review-request --task T-1 -m 'branch aw/builder/T-1' && echo RR-$((40+2))", "RR-42")
	p.inPane("reviewer", "aw mail reply latest --kind approved -m LGTM && echo AP-$((40+2))", "AP-42")
	out := p.inPane("reviewer", "aw task show T-1 | grep '^State:' | sed 's/^/SEEN-/'", "SEEN-State:")
	if !strings.Contains(out, "SEEN-State: approved") {
		t.Fatalf("reviewer sees:\n%s", out)
	}
	// A refused send is visible to the agent as an error, and nothing is delivered.
	before := p.who()["reviewer"].Unread
	p.inPane("builder", "aw mail send reviewer -s again --kind review-request --task T-1 -m x || echo REFUSED-$((40+2))", "REFUSED-42")
	if n := p.who()["reviewer"].Unread; n != before {
		t.Fatalf("reviewer unread went from %d to %d after a refused send", before, n)
	}
}

// X8: start → branch → commit → review checkout → approve → merge, every agent step typed into its pane.
func TestE2EBranchReviewMerge(t *testing.T) {
	e2e(t)
	p := newProject(t, "builder", "reviewer", "devops")
	p.gitRepo()
	p.must("up", "--no-watch")
	p.must("task", "new", "-s", "Feature")
	p.must("task", "assign", "T-1", "builder", "--reviewer", "reviewer")

	p.inPane("builder", "aw task start T-1 && git branch --show-current | sed 's/^/ON-/'", "ON-aw/builder/T-1")
	p.inPane("builder", "echo 'package f' > feature.go && git add -A && git commit -qm 'feature for T-1' && aw mail send reviewer -s rr --kind review-request --task T-1 -m x && echo RR-$((40+2))", "RR-42")
	p.inPane("reviewer", "aw review checkout T-1 && git log -1 --format=%s | sed 's/^/SEES-/'", "SEES-feature for T-1")
	p.inPane("reviewer", "aw mail reply latest --kind approved -m LGTM && echo AP-$((40+2))", "AP-42")
	p.inPane("devops", "aw merge T-1 && echo MERGED-$((40+2))", "MERGED-42")

	if show := p.must("task", "show", "T-1"); !strings.Contains(show, "State: in-qa") {
		t.Fatalf("after merge:\n%s", show)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "feature.go")); err != nil {
		t.Fatal("feature.go is not on main")
	}
}
