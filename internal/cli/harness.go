package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"agent-watch/internal/agent"
	"agent-watch/internal/mail"
	"agent-watch/internal/runtime"
	"agent-watch/internal/task"
	"agent-watch/internal/tmux"
)

// switchHarness is aw harness and the TUI's h (D135): o nil clears the override. With handoff a
// running agent is first asked for a hand-off by the watcher (D136). To and from coxswain, its open
// tasks go with it (D137).
func switchHarness(d Deps, p *project, name string, o *agent.Override, handoff bool) (string, error) {
	a, ok := p.Config.Agent(name)
	if !ok {
		return "", fmt.Errorf("no agent %q in config", name)
	}
	if err := p.Manager.ApplyOverrides(); err != nil {
		return "", err
	}
	what := agent.HarnessText(o)
	toRemote := p.Manager.RemoteAfter(name, o)
	if a.Remote() && toRemote {
		return "", fmt.Errorf("%s already runs on coxswain", name)
	}
	tasks, err := p.Tasks.List()
	if err != nil {
		return "", err
	}
	if a.Remote() { // D137: back to local only once no Loop of its is under way
		var busy []string
		for _, t := range tasks {
			if t.Owner == name && t.State == task.InProgress {
				busy = append(busy, t.ID)
			}
		}
		if len(busy) > 0 {
			return "", fmt.Errorf("%s has %s in progress on coxswain: wait until its Loop delivers (or block it), then switch it back",
				name, strings.Join(busy, ", "))
		}
	}
	if handoff {
		if !p.Tmux.HasSession(tmux.WatcherSession) && p.Tmux.HasSession(tmux.SessionName(name)) {
			return "", fmt.Errorf("the watcher isn't running, so nobody would ask %s for its hand-off: start it with aw up, or switch without a hand-off", name)
		}
		pending, err := p.Manager.RequestHarness(name, o, d.Now())
		if err != nil {
			return "", err
		}
		if pending {
			return fmt.Sprintf("%s will be asked for a hand-off, then moved to %s", name, what), nil
		}
		return fmt.Sprintf("%s moved to %s", name, what) + carried(p, tasks, name, toRemote, ""), nil
	}
	sw, err := p.Manager.SetHarness(name, o)
	if err != nil {
		return "", err
	}
	switch {
	case sw.Restarted:
		return fmt.Sprintf("%s restarted on %s", name, what), nil
	case sw.Started:
		return fmt.Sprintf("%s started on %s", name, what), nil
	case toRemote:
		msg := fmt.Sprintf("%s now runs on coxswain", name)
		if sw.Stopped {
			msg += " (its session was stopped)"
		}
		return msg + carried(p, tasks, name, true, sw.Committed), nil
	}
	return fmt.Sprintf("%s will start on %s", name, what), nil
}

// carried says which of an agent's open tasks the dispatcher takes over as Loops (D137).
func carried(p *project, tasks []*task.Task, name string, toRemote bool, committed string) string {
	if !toRemote {
		return ""
	}
	var ts []string
	for _, t := range tasks {
		if t.Owner != name {
			continue
		}
		switch t.State {
		case task.Assigned:
			ts = append(ts, t.ID+" (assigned)")
		case task.InProgress, task.ChangesRequested:
			from := ""
			if t.Branch != "" {
				from = ", from " + t.Branch
			}
			ts = append(ts, fmt.Sprintf("%s (%s%s)", t.ID, t.State, from))
		}
	}
	var b strings.Builder
	if committed != "" {
		fmt.Fprintf(&b, "; its uncommitted work was committed on %s", committed)
	}
	if len(ts) == 0 {
		b.WriteString("; it has no open tasks to carry over")
	} else {
		fmt.Fprintf(&b, "; %s carry over as Loops", strings.Join(ts, ", "))
	}
	if !p.Tmux.HasSession(tmux.WatcherSession) {
		b.WriteString(" once the watcher runs (aw up)")
	}
	return b.String()
}

// parseHarness reads "<runtime> [model]"; "" or "persona" clears the override.
func parseHarness(s string) (*agent.Override, error) {
	f := strings.Fields(s)
	switch {
	case len(f) == 0 || (len(f) == 1 && f[0] == "persona"):
		return nil, nil
	case len(f) > 2:
		return nil, fmt.Errorf("want <runtime> [model], got %q", s)
	}
	if f[0] == agent.Coxswain { // D137
		if len(f) > 1 {
			return nil, fmt.Errorf("coxswain takes no model: its Loop template sets the agent")
		}
		return &agent.Override{Runtime: agent.Coxswain}, nil
	}
	if _, err := runtime.For(f[0]); err != nil {
		return nil, err
	}
	o := &agent.Override{Runtime: f[0]}
	if len(f) == 2 {
		o.Model = f[1]
	}
	return o, nil
}

func harnessCmd(d Deps) *cobra.Command {
	var clear, handoff bool
	c := &cobra.Command{
		Use:   "harness <agent> [<runtime> [model]]",
		Short: "Show an agent's harness, or switch it to another runtime and model on the fly",
		Long: "With only an agent, shows the harness it runs on and whether it was switched. With a runtime\n" +
			"(claude-code, pi, shell) and optionally a model, switches it: a running agent is restarted on it\n" +
			"at once and picks up from its notes, worktree, tasks and mail; a stopped one uses it at its next\n" +
			"start. The switch lasts across restarts and aw down/up until --clear puts the agent back on its\n" +
			"persona's harnesses. --handoff first has the watcher ask a running agent to write a hand-off in\n" +
			"its notes, and switches it once it has, as for a full context (D136). Only the human can switch (D135).",
		Args: cobra.RangeArgs(1, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			name := args[0]
			if _, ok := p.Config.Agent(name); !ok {
				return fmt.Errorf("no agent %q in config", name)
			}
			out := cmd.OutOrStdout()
			if len(args) == 1 && !clear {
				if a, _ := p.Config.Agent(name); a.Remote() { // D137
					o, err := p.Manager.HarnessOverride(name)
					if err != nil {
						return err
					}
					sw := ""
					if o != nil {
						sw = " (switched)"
					}
					fmt.Fprintf(out, "%s: coxswain%s: its tasks run as Loops\n", name, sw)
					return nil
				}
				e, err := p.Manager.Effective(name)
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "%s: %s %s\n", name, runtimeText(e), e.Model)
				if o, err := p.Manager.HarnessOverride(name); err != nil {
					return err
				} else if o != nil && (o.Runtime != e.Runtime || (o.Model != "" && o.Model != e.Model)) {
					fmt.Fprintf(out, "switched to %s %s; that applies at its next start\n", o.Runtime, o.Model)
				}
				if pd, err := p.Manager.PendingHarness(name); err != nil {
					return err
				} else if pd != nil {
					fmt.Fprintf(out, "waiting for its hand-off to move it to %s (asked for %s)\n", agent.HarnessText(pd.Override),
						pd.At.Local().Format("15:04"))
				}
				return nil
			}
			if me, err := d.me(p); err != nil {
				return err
			} else if me != mail.Human {
				return fmt.Errorf("only the human can switch an agent's harness (you are %s)", me)
			}
			var o *agent.Override
			if !clear {
				if o, err = parseHarness(strings.Join(args[1:], " ")); err != nil {
					return err
				}
			} else if len(args) > 1 {
				return fmt.Errorf("--clear takes no runtime")
			}
			msg, err := switchHarness(d, p, name, o, handoff)
			if err != nil {
				return err
			}
			fmt.Fprintln(out, msg)
			return nil
		},
	}
	c.Flags().BoolVar(&clear, "clear", false, "put the agent back on its persona's harnesses")
	c.Flags().BoolVar(&handoff, "handoff", false, "ask a running agent for a hand-off in its notes first; the watcher switches it once written")
	return c
}
