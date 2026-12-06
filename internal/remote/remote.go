// Package remote dispatches tasks to remote team members, which run on coxswain: each task an
// agent is given becomes a Loop (docs/specs/coxswain-remote-agents.md, D109-D111).
package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"agent-watch/internal/config"
	"agent-watch/internal/coxswain"
	"agent-watch/internal/task"
)

// Labels on every Loop aw creates.
const (
	TaskLabel    = "agent-watch/task"
	ProjectLabel = "agent-watch/project"
)

// Dispatcher turns remote agents' assigned tasks into Loops.
type Dispatcher struct {
	Config              *config.Config
	Root, Home, Project string
	Tasks               *task.Board
	Client              *coxswain.Client
}

// Result is what one Pass did: "T-n loop-name" per dispatch, and problems by task.
type Result struct {
	Dispatched []string
	Problems   map[string]string
}

func finished(phase string) bool { return phase == "Succeeded" || phase == "Failed" }

// Pass dispatches each remote agent's assigned tasks, in ID order, while it has fewer than
// max_loops active Loops (D109).
func (d *Dispatcher) Pass(loops []coxswain.Loop) Result {
	res := Result{Problems: map[string]string{}}
	x := d.Config.Coxswain
	if x == nil {
		return res
	}
	active, rounds := map[string]int{}, map[string]int{}
	for _, l := range loops {
		a := l.Labels[coxswain.AgentLabel]
		if a == "" {
			continue
		}
		rounds[a+"/"+l.Labels[TaskLabel]]++
		if !finished(l.Phase) {
			active[a]++
		}
	}
	tasks, err := d.Tasks.List()
	if err != nil {
		res.Problems["tasks"] = err.Error()
		return res
	}
	for _, t := range tasks {
		a, ok := d.Config.Agent(t.Owner)
		if !ok || !a.Remote() || t.State != task.Assigned || active[a.Name] >= x.MaxLoops {
			continue
		}
		name := strings.ToLower(fmt.Sprintf("%s-%s-%d", a.Name, t.ID, rounds[a.Name+"/"+t.ID]+1))
		if _, err := d.Tasks.Start(a.Name, t.ID, func(t *task.Task) error { return d.dispatch(*a, t, name) }); err != nil {
			res.Problems[t.ID] = err.Error()
			continue
		}
		active[a.Name]++
		res.Dispatched = append(res.Dispatched, t.ID+" "+name)
	}
	return res
}

// dispatch pushes the task's base and creates its Loop (D110); any error leaves the task assigned.
func (d *Dispatcher) dispatch(a config.Agent, t *task.Task, name string) error {
	x := d.Config.Coxswain
	if err := coxswain.ValidName(name); err != nil {
		return err
	}
	rel := filepath.Join(".aw", "loops", a.Template+".yaml")
	raw, err := os.ReadFile(filepath.Join(d.Home, "loops", a.Template+".yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no Loop template %s: write one (`aw loop template > %s` prints a starter to edit)", rel, rel)
	} else if err != nil {
		return err
	}
	m := map[string]any{}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	integ := d.Config.Settings.IntegrationBranch
	head, err := runGit(d.Root, "rev-parse", "--verify", integ+"^{commit}")
	if err != nil {
		return err
	}
	base := "aw/" + a.Name + "/" + t.ID + "-base"
	if _, err := runGit(d.Root, "push", "-q", "--force", x.GitRemote, head+":refs/heads/"+base); err != nil {
		return err
	}
	goal, checks := splitChecks(t.Body)
	set(m, "coxswain.wattu.com/v1alpha1", "apiVersion")
	set(m, "Loop", "kind")
	set(m, name, "metadata", "name")
	set(m, x.Namespaces[0], "metadata", "namespace")
	set(m, d.Project, "metadata", "labels", ProjectLabel)
	set(m, t.ID, "metadata", "labels", TaskLabel)
	set(m, a.Name, "metadata", "labels", coxswain.AgentLabel)
	set(m, strings.TrimSpace(t.ID+": "+t.Title+"\n\n"+goal), "spec", "goal")
	set(m, x.Repo, "spec", "workspace", "repo")
	set(m, base, "spec", "workspace", "ref")
	if x.GitSecret != "" {
		set(m, x.GitSecret, "spec", "workspace", "gitCredentialSecret")
	}
	set(m, "PullRequest", "spec", "delivery", "mode")
	set(m, integ, "spec", "delivery", "baseBranch")
	set(m, "aw/"+a.Name+"/", "spec", "delivery", "branchPrefix")
	set(m, "Manual", "spec", "approval", "mode")
	if len(checks) > 0 {
		set(m, checks, "spec", "verify", "acceptanceChecks")
	}
	js, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(d.Home, "state", "loops", name+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, js, 0o644); err != nil {
		return err
	}
	if _, err := d.Client.Create(x.Namespaces[0], path); err != nil {
		return fmt.Errorf("creating Loop %s: %w", name, err)
	}
	t.Branch = "aw/" + a.Name + "/" + name
	return nil
}

// set puts v at path in m, making maps on the way and replacing anything that isn't one.
func set(m map[string]any, v any, path ...string) {
	for _, p := range path[:len(path)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[path[len(path)-1]] = v
}

var checksBlock = regexp.MustCompile("(?s)```checks[ \t]*\n(.*?)```[ \t]*\n?")

// splitChecks takes the ```checks block (one command a line) out of a task body.
func splitChecks(body string) (string, []string) {
	m := checksBlock.FindStringSubmatch(body)
	if m == nil {
		return body, nil
	}
	var checks []string
	for _, l := range strings.Split(m[1], "\n") {
		if l = strings.TrimSpace(l); l != "" {
			checks = append(checks, l)
		}
	}
	return checksBlock.ReplaceAllString(body, ""), checks
}

func runGit(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
