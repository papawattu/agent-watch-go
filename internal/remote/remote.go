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
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"agent-watch/internal/config"
	"agent-watch/internal/coxswain"
	"agent-watch/internal/mail"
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
	Mail                *mail.Store
	ReportTo            []string // who hears that a task is blocked (the task.manage holders)
	Client              *coxswain.Client
	Keep                time.Duration    // how long a finished Loop aw no longer needs is kept (D126); 0 = no cleanup
	Now                 func() time.Time // nil = time.Now
	deleted             map[string]bool  // Loops already deleted, which coxswain may still list
}

// Result is what one Pass did: "T-n loop-name" per dispatch, and problems by task.
type Result struct {
	Dispatched []string
	Moved      []string // "T-n <kind>" per task move sent as its agent (D117-D119)
	Deleted    []string // old Loops deleted (D126)
	Problems   map[string]string
}

func finished(phase string) bool { return phase == "Succeeded" || phase == "Failed" }

// Pass moves remote agents' tasks along with their Loops (D116-D119), then dispatches their
// assigned tasks, in ID order, while each has fewer than max_loops active Loops (D109).
func (d *Dispatcher) Pass(loops []coxswain.Loop) Result {
	res := Result{Problems: map[string]string{}}
	x := d.Config.Coxswain
	if x == nil {
		return res
	}
	active, rounds := map[string]int{}, map[string]int{}
	current := map[string]coxswain.Loop{} // agent/task -> the Loop of its highest round (D116)
	for _, l := range loops {
		a := l.Labels[coxswain.AgentLabel]
		if a == "" {
			continue
		}
		key := a + "/" + l.Labels[TaskLabel]
		rounds[key]++
		if c, ok := current[key]; !ok || round(l.Name) > round(c.Name) {
			current[key] = l
		}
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
		if !ok || !a.Remote() {
			continue
		}
		key := a.Name + "/" + t.ID
		l, has := current[key]
		n := max(rounds[key], d.recorded(a.Name, t.ID)) // D126: deleted rounds still count
		// D126: a task whose rounds were all deleted has a finished previous round.
		prevDone := has && finished(l.Phase) || !has && n > 0
		var kind string
		var err error
		switch {
		case t.State == task.InProgress && has && l.Delivered:
			kind, err = "review-request", d.delivered(*a, t, l)
		case t.State == task.InProgress && has && l.Phase == "Failed" && unblocked(t):
			if active[a.Name] >= x.MaxLoops {
				continue
			}
			name := strings.ToLower(fmt.Sprintf("%s-%s-%d", a.Name, t.ID, round(l.Name)+1)) // D122
			if _, err := d.Tasks.Retry(a.Name, t.ID, func(t *task.Task) error { return d.dispatch(*a, t, name) }); err != nil {
				res.Problems[t.ID] = err.Error()
				continue
			}
			active[a.Name]++
			res.Dispatched = append(res.Dispatched, t.ID+" "+name)
			continue
		case t.State == task.InProgress && has && l.Phase == "Failed":
			kind, err = "blocked", d.failed(*a, t, l)
		case t.State == task.ChangesRequested && prevDone && n-1 >= x.MaxRounds:
			kind, err = "blocked", d.block(*a, t, fmt.Sprintf("changes requested after %d review round(s); max_rounds is %d, so a person should look at it", n-1, x.MaxRounds))
		case (t.State == task.Assigned || t.State == task.ChangesRequested && prevDone) && active[a.Name] < x.MaxLoops:
			name := strings.ToLower(fmt.Sprintf("%s-%s-%d", a.Name, t.ID, n+1))
			if _, err := d.Tasks.Start(a.Name, t.ID, func(t *task.Task) error { return d.dispatch(*a, t, name) }); err != nil {
				res.Problems[t.ID] = err.Error()
				continue
			}
			active[a.Name]++
			res.Dispatched = append(res.Dispatched, t.ID+" "+name)
			continue
		default:
			continue
		}
		if err != nil {
			res.Problems[t.ID] = err.Error()
			continue
		}
		res.Moved = append(res.Moved, t.ID+" "+kind)
	}
	if d.Keep > 0 {
		for _, l := range d.old(loops, tasks, d.Keep, false) {
			if err := d.delete(l); err != nil {
				res.Problems["loop "+l.Name] = err.Error()
				continue
			}
			res.Deleted = append(res.Deleted, l.Name)
		}
	}
	return res
}

// Purge deletes, now, the finished Loops cleanup would delete once they're old; with all, also
// open tasks' finished latest rounds, which aw then can't retry or redeliver (D126). A running
// Loop is never deleted. With dryRun it only lists them.
func (d *Dispatcher) Purge(loops []coxswain.Loop, all, dryRun bool) ([]string, error) {
	tasks, err := d.Tasks.List()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range d.old(loops, tasks, 0, all) {
		if !dryRun {
			if err := d.delete(l); err != nil {
				return out, fmt.Errorf("deleting Loop %s: %w", l.Name, err)
			}
		}
		out = append(out, l.Name)
	}
	return out, nil
}

// old is this project's finished Loops that aw no longer needs and that have been finished for
// keep (D126): ones a later round of their task replaced, and ones whose task is over or gone.
// An open task's latest round is kept unless all: aw retries, redelivers and forks from it.
func (d *Dispatcher) old(loops []coxswain.Loop, tasks []*task.Task, keep time.Duration, all bool) []coxswain.Loop {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	byID := map[string]*task.Task{}
	for _, t := range tasks {
		byID[t.ID] = t
	}
	latest := map[string]int{}
	for _, l := range loops {
		key := l.Labels[coxswain.AgentLabel] + "/" + l.Labels[TaskLabel]
		latest[key] = max(latest[key], round(l.Name))
	}
	var out []coxswain.Loop
	for _, l := range loops {
		if l.Labels[ProjectLabel] != d.Project || l.Labels[coxswain.AgentLabel] == "" || !finished(l.Phase) ||
			d.deleted[l.Namespace+"/"+l.Name] {
			continue
		}
		end := l.Created
		if l.Active.After(end) {
			end = l.Active
		}
		if now().Sub(end) < keep {
			continue
		}
		t, ok := byID[l.Labels[TaskLabel]]
		replaced := round(l.Name) < latest[l.Labels[coxswain.AgentLabel]+"/"+l.Labels[TaskLabel]]
		if ok && t.Open() && !replaced && !all {
			continue
		}
		out = append(out, l)
	}
	return out
}

func (d *Dispatcher) delete(l coxswain.Loop) error {
	if err := d.Client.Delete(l.Namespace, l.Name); err != nil {
		return err
	}
	if d.deleted == nil {
		d.deleted = map[string]bool{}
	}
	d.deleted[l.Namespace+"/"+l.Name] = true
	return nil
}

// recorded is the highest round aw has dispatched for the agent's task, from the manifests it
// keeps in .aw/state/loops (D126): unlike the cluster's Loops, these aren't cleaned up.
func (d *Dispatcher) recorded(agent, id string) int {
	prefix := strings.ToLower(agent + "-" + id + "-")
	es, _ := os.ReadDir(filepath.Join(d.Home, "state", "loops"))
	n := 0
	for _, e := range es {
		rest, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok {
			continue
		}
		if k, err := strconv.Atoi(strings.TrimSuffix(rest, ".json")); err == nil {
			n = max(n, k)
		}
	}
	return n
}

// unblocked reports whether the human's unblock is the task's latest event: for a task whose
// Loop failed, that asks for another round (D122).
func unblocked(t *task.Task) bool {
	return len(t.History) > 0 && t.History[len(t.History)-1].Note == "unblock"
}

// round is the n of a Loop named <agent>-<task>-<n> (0 if it has none).
func round(name string) int {
	n := 0
	if i := strings.LastIndex(name, "-"); i >= 0 {
		fmt.Sscanf(name[i+1:], "%d", &n)
	}
	return n
}

// delivered fetches the Loop's branch, records it on the task and asks for review as the
// agent (D117).
func (d *Dispatcher) delivered(a config.Agent, t *task.Task, l coxswain.Loop) error {
	if t.Reviewer == "" {
		return fmt.Errorf("Loop %s delivered %s, but %s has no reviewer: assign one (aw task assign %s %s --reviewer <agent>)", l.Name, l.Branch, t.ID, t.ID, a.Name)
	}
	if l.Branch == "" {
		return fmt.Errorf("Loop %s is Delivered but names no branch", l.Name)
	}
	if _, err := runGit(d.Root, "fetch", "-q", d.Config.Coxswain.GitRemote, "+refs/heads/"+l.Branch+":refs/heads/"+l.Branch); err != nil {
		return err
	}
	if err := d.Tasks.SetBranch(a.Name, t.ID, l.Branch); err != nil {
		return err
	}
	body := fmt.Sprintf("%s is ready for review on branch %s (delivered by coxswain Loop %s).\n", t.ID, l.Branch, l.Name)
	if l.PR != "" {
		body += "\nPull request: " + l.PR + "\n"
	}
	if l.Judge != "" {
		body += "\nThe Loop's judge said:\n\n" + l.Judge + "\n"
	}
	body += "\nCheck it out with: aw review checkout " + t.ID + "\n"
	_, err := d.Mail.Send(&mail.Message{From: a.Name, To: []string{t.Reviewer}, Kind: "review-request", Task: t.ID,
		Subject: "Review " + t.ID + ": " + t.Title, Body: body})
	return err
}

// failed blocks the task with the Loop's reason (D118).
func (d *Dispatcher) failed(a config.Agent, t *task.Task, l coxswain.Loop) error {
	why := l.FailedReason
	if why == "" {
		why = "Failed"
	}
	msg := fmt.Sprintf("coxswain Loop %s failed: %s", l.Name, why)
	if l.Blocked != "" {
		msg += " (" + l.Blocked + ")"
	}
	if l.FailedReason == "SandboxFailed" {
		msg += fmt.Sprintf(". It can be retried: the human runs `aw loop retry %s` (or r in :loops), then unblocks %s", l.Name, t.ID)
	}
	return d.block(a, t, msg)
}

// block sends blocked about the task, as its agent, to the task managers.
func (d *Dispatcher) block(a config.Agent, t *task.Task, why string) error {
	to := d.ReportTo
	if len(to) == 0 {
		to = []string{mail.Human}
	}
	_, err := d.Mail.Send(&mail.Message{From: a.Name, To: to, Kind: "blocked", Task: t.ID,
		Subject: t.ID + " blocked: " + t.Title, Body: why + "\n"})
	return err
}

// feedback is the body of the latest changes-requested mail about the task in the agent's box.
func (d *Dispatcher) feedback(agent, id string) string {
	es, err := d.Mail.List(agent, false)
	if err != nil {
		return ""
	}
	var best *mail.Message
	for _, e := range es {
		if m := e.Message; m.Kind == "changes-requested" && m.Task == id && (best == nil || m.Date.After(best.Date)) {
			best = m
		}
	}
	if best == nil {
		return ""
	}
	return strings.TrimSpace(best.Body)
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
	goal, checks := splitChecks(t.Body)
	base := t.Branch // D119: a fork builds on the delivered branch
	if t.State == task.ChangesRequested && base != "" {
		if fb := d.feedback(a.Name, t.ID); fb != "" {
			goal = strings.TrimSpace(goal) + "\n\nReview feedback to address:\n\n" + fb
		}
	} else {
		head, err := runGit(d.Root, "rev-parse", "--verify", integ+"^{commit}")
		if err != nil {
			return err
		}
		base = "aw/" + a.Name + "/" + t.ID + "-base"
		if _, err := runGit(d.Root, "push", "-q", "--force", x.GitRemote, head+":refs/heads/"+base); err != nil {
			return err
		}
	}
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
		os.Remove(path) // D126: the record says a round ran; this one didn't
		return fmt.Errorf("creating Loop %s: %w", name, err)
	}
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
