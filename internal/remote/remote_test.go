package remote

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-watch/internal/config"
	"agent-watch/internal/coxswain"
	"agent-watch/internal/persona"
	"agent-watch/internal/task"
)

const team = "[settings]\nproject = \"acme\"\n[team]\norchestrator = 1\nbuilder = 1\n" +
	"[[agent]]\nname = \"cox-builder-1\"\npersona = \"builder\"\nruntime = \"coxswain\"\n" +
	"[coxswain]\ncontext = \"kc\"\nnamespaces = [\"aw-cox\"]\nrepo = \"https://github.com/o/r.git\"\ngit_remote = \"cox\"\ngit_secret = \"git-cred\"\n"

const template = `spec:
  agent:
    model: qwen3.8-27b
    modelEndpoint: 192.168.1.20:8000
    endpointSecretRef: aw-model
  verify:
    preset: go
    acceptanceChecks: ["go test ./..."]
  approval:
    mode: Auto
  delivery:
    mode: None
  goal: not this
`

type fx struct {
	t          *testing.T
	d          *Dispatcher
	root, bare string
	ran        [][]string
	failCreate bool
	clk        time.Time
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fx) Run(argv []string) ([]byte, error) {
	f.ran = append(f.ran, argv)
	if f.failCreate && len(argv) > 5 && argv[5] == "create" {
		return nil, os.ErrPermission
	}
	return []byte("loop.coxswain.wattu.com/x created\n"), nil
}

func setup(t *testing.T, withTemplate bool) *fx {
	t.Helper()
	ps, err := persona.Builtins()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte(team), ps)
	if err != nil {
		t.Fatal(err)
	}
	root, bare := t.TempDir(), t.TempDir()
	git(t, bare, "init", "-q", "--bare")
	git(t, root, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(root, "README.md"), []byte("hi\n"), 0o644)
	git(t, root, "add", ".")
	git(t, root, "commit", "-q", "-m", "init")
	git(t, root, "remote", "add", "cox", bare)
	home := filepath.Join(root, ".aw")
	if withTemplate {
		os.MkdirAll(filepath.Join(home, "loops"), 0o755)
		os.WriteFile(filepath.Join(home, "loops", "builder.yaml"), []byte(template), 0o644)
	}
	f := &fx{t: t, root: root, bare: bare, clk: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	now := func() time.Time { f.clk = f.clk.Add(time.Second); return f.clk }
	x := cfg.Coxswain
	f.d = &Dispatcher{Config: cfg, Root: root, Home: home, Project: "acme",
		Tasks:  &task.Board{Dir: filepath.Join(home, "tasks"), Now: now, Can: func(string, string) bool { return true }},
		Client: &coxswain.Client{Context: x.Context, Namespaces: x.Namespaces, KubectlBin: "kubectl", CoxBin: "kubectl-cox", Run: f}}
	return f
}

func (f *fx) task(title, body, owner string) *task.Task {
	f.t.Helper()
	t, err := f.d.Tasks.New(task.Human, task.Task{Title: title, Body: body})
	if err != nil {
		f.t.Fatal(err)
	}
	if t, err = f.d.Tasks.Assign(task.Human, t.ID, owner, "reviewer"); err != nil {
		f.t.Fatal(err)
	}
	return t
}

func (f *fx) state(id string) *task.Task {
	f.t.Helper()
	t, err := f.d.Tasks.Get(id)
	if err != nil {
		f.t.Fatal(err)
	}
	return t
}

func (f *fx) creates() [][]string {
	var out [][]string
	for _, a := range f.ran {
		if len(a) > 5 && a[5] == "create" {
			out = append(out, a)
		}
	}
	return out
}

func (f *fx) manifest(name string) map[string]any {
	f.t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.d.Home, "state", "loops", name+".json"))
	if err != nil {
		f.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		f.t.Fatal(err)
	}
	return m
}

func dig(m map[string]any, path ...string) any {
	var v any = m
	for _, p := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = mm[p]
	}
	return v
}

func active(name, agent, id, phase string) coxswain.Loop {
	return coxswain.Loop{Name: name, Namespace: "aw-cox", Phase: phase,
		Labels: map[string]string{coxswain.AgentLabel: agent, TaskLabel: id}}
}

// D1 + D5 (D109, D110)
func TestDispatch(t *testing.T) {
	f := setup(t, true)
	tk := f.task("Add a flag", "Make --x work.\n\n```checks\ngo build ./...\ngo test ./cmd/...\n```\nThanks.\n", "cox-builder-1")
	res := f.d.Pass(nil)
	if len(res.Problems) != 0 || strings.Join(res.Dispatched, ",") != "T-1 cox-builder-1-t-1-1" {
		t.Fatalf("pass: %+v", res)
	}
	head := git(t, f.root, "rev-parse", "HEAD")
	if got := git(t, f.bare, "rev-parse", "refs/heads/aw/cox-builder-1/T-1-base"); got != head {
		t.Fatalf("base ref %s, main %s", got, head)
	}
	cs := f.creates()
	path := filepath.Join(f.d.Home, "state", "loops", "cox-builder-1-t-1-1.json")
	if len(cs) != 1 || strings.Join(cs[0], " ") != "kubectl --context kc -n aw-cox create -f "+path {
		t.Fatalf("creates: %q", cs)
	}
	m := f.manifest("cox-builder-1-t-1-1")
	for want, got := range map[string]any{
		"coxswain.wattu.com/v1alpha1": dig(m, "apiVersion"),
		"Loop":                        dig(m, "kind"),
		"cox-builder-1-t-1-1":         dig(m, "metadata", "name"),
		"aw-cox":                      dig(m, "metadata", "namespace"),
		"T-1":                         dig(m, "metadata", "labels", "agent-watch/task"),
		"cox-builder-1":               dig(m, "metadata", "labels", "agent-watch/agent"),
		"acme":                        dig(m, "metadata", "labels", "agent-watch/project"),
		"https://github.com/o/r.git":  dig(m, "spec", "workspace", "repo"),
		"aw/cox-builder-1/T-1-base":   dig(m, "spec", "workspace", "ref"),
		"git-cred":                    dig(m, "spec", "workspace", "gitCredentialSecret"),
		"PullRequest":                 dig(m, "spec", "delivery", "mode"),
		"main":                        dig(m, "spec", "delivery", "baseBranch"),
		"aw/cox-builder-1/":           dig(m, "spec", "delivery", "branchPrefix"),
		"Manual":                      dig(m, "spec", "approval", "mode"),
		"qwen3.8-27b":                 dig(m, "spec", "agent", "model"),
		"go":                          dig(m, "spec", "verify", "preset"),
	} {
		if got != want {
			t.Errorf("manifest: got %v, want %v", got, want)
		}
	}
	goal, _ := dig(m, "spec", "goal").(string)
	if !strings.HasPrefix(goal, "T-1: Add a flag\n") || !strings.Contains(goal, "Make --x work.") || !strings.Contains(goal, "Thanks.") || strings.Contains(goal, "```") {
		t.Fatalf("goal: %q", goal)
	}
	checks, _ := dig(m, "spec", "verify", "acceptanceChecks").([]any)
	if len(checks) != 2 || checks[0] != "go build ./..." || checks[1] != "go test ./cmd/..." {
		t.Fatalf("checks: %v", checks)
	}
	got := f.state(tk.ID)
	if got.State != task.InProgress || got.Branch != "aw/cox-builder-1/cox-builder-1-t-1-1" || got.History[len(got.History)-1].By != "cox-builder-1" {
		t.Fatalf("task: %s %s %+v", got.State, got.Branch, got.History[len(got.History)-1])
	}
}

// D2 (max_loops) + D3 (rule 37)
func TestDispatchWaitsAndSkips(t *testing.T) {
	f := setup(t, true)
	f.task("one", "", "cox-builder-1")
	f.task("local", "", "builder")
	f.task("two", "", "cox-builder-1")
	if res := f.d.Pass(nil); strings.Join(res.Dispatched, ",") != "T-1 cox-builder-1-t-1-1" || len(res.Problems) != 0 {
		t.Fatalf("first: %+v", res)
	}
	loops := []coxswain.Loop{active("cox-builder-1-t-1-1", "cox-builder-1", "T-1", "Planning")}
	if res := f.d.Pass(loops); len(res.Dispatched) != 0 || len(f.creates()) != 1 {
		t.Fatalf("while T-1's loop is active: %+v", res)
	}
	if s := f.state("T-2").State; s != task.Assigned {
		t.Fatalf("the local builder's task: %s", s)
	}
	loops[0].Phase = "Succeeded"
	if res := f.d.Pass(loops); strings.Join(res.Dispatched, ",") != "T-3 cox-builder-1-t-3-1" {
		t.Fatalf("after: %+v", res)
	}
	if res := f.d.Pass(append(loops, active("cox-builder-1-t-3-1", "cox-builder-1", "T-3", "Implementing"))); len(res.Dispatched) != 0 {
		t.Fatalf("in-progress tasks aren't dispatched again: %+v", res)
	}
}

// D4 (D111)
func TestDispatchProblems(t *testing.T) {
	f := setup(t, false)
	f.task("one", "", "cox-builder-1")
	res := f.d.Pass(nil)
	p := res.Problems["T-1"]
	if !strings.Contains(p, filepath.Join(".aw", "loops", "builder.yaml")) || !strings.Contains(p, "aw loop template") {
		t.Fatalf("no template: %+v", res)
	}
	if len(f.ran) != 0 || f.state("T-1").State != task.Assigned {
		t.Fatalf("ran %q; state %s", f.ran, f.state("T-1").State)
	}
	if out, _ := exec.Command("git", "-C", f.bare, "for-each-ref").CombinedOutput(); len(out) != 0 {
		t.Fatalf("pushed: %s", out)
	}
	g := setup(t, true)
	g.task("one", "", "cox-builder-1")
	g.failCreate = true
	res = g.d.Pass(nil)
	if !strings.Contains(res.Problems["T-1"], "permission denied") || g.state("T-1").State != task.Assigned || len(res.Dispatched) != 0 {
		t.Fatalf("create failed: %+v, %s", res, g.state("T-1").State)
	}
}

// A task's next round gets the next Loop name, and its base is moved to main's head even if
// an old base ref is in the way; a remote agent's task that is already in progress is left alone.
func TestDispatchNextRound(t *testing.T) {
	f := setup(t, true)
	git(t, f.root, "checkout", "-q", "-b", "side")
	os.WriteFile(filepath.Join(f.root, "side.txt"), []byte("x\n"), 0o644)
	git(t, f.root, "add", "side.txt")
	git(t, f.root, "commit", "-q", "-m", "side")
	git(t, f.root, "push", "-q", "cox", "side:refs/heads/aw/cox-builder-1/T-1-base")
	git(t, f.root, "checkout", "-q", "main")
	f.task("again", "", "cox-builder-1")
	res := f.d.Pass([]coxswain.Loop{active("cox-builder-1-t-1-1", "cox-builder-1", "T-1", "Failed")})
	if strings.Join(res.Dispatched, ",") != "T-1 cox-builder-1-t-1-2" {
		t.Fatalf("round 2: %+v", res)
	}
	if got, head := git(t, f.bare, "rev-parse", "refs/heads/aw/cox-builder-1/T-1-base"), git(t, f.root, "rev-parse", "main"); got != head {
		t.Fatalf("base %s, main %s", got, head)
	}

	g := setup(t, true)
	g.task("started by hand", "", "cox-builder-1")
	if _, err := g.d.Tasks.Start(task.Human, "T-1", nil); err != nil {
		t.Fatal(err)
	}
	if res := g.d.Pass(nil); len(res.Dispatched)+len(res.Problems) != 0 || len(g.ran) != 0 {
		t.Fatalf("in progress: %+v %q", res, g.ran)
	}
}
