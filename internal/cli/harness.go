package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"agent-watch/internal/agent"
	"agent-watch/internal/mail"
	"agent-watch/internal/runtime"
)

// switchHarness is aw harness and the TUI's h (D135): o nil clears the override.
func switchHarness(p *project, name string, o *agent.Override) (string, error) {
	restarted, err := p.Manager.SetHarness(name, o)
	if err != nil {
		return "", err
	}
	what := "its persona's harnesses"
	if o != nil {
		what = o.Runtime
		if o.Model != "" {
			what += " " + o.Model
		}
	}
	if restarted {
		return fmt.Sprintf("%s restarted on %s", name, what), nil
	}
	return fmt.Sprintf("%s will start on %s", name, what), nil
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
	var clear bool
	c := &cobra.Command{
		Use:   "harness <agent> [<runtime> [model]]",
		Short: "Show an agent's harness, or switch it to another runtime and model on the fly",
		Long: "With only an agent, shows the harness it runs on and whether it was switched. With a runtime\n" +
			"(claude-code, pi, shell) and optionally a model, switches it: a running agent is restarted on it\n" +
			"at once and picks up from its notes, worktree, tasks and mail; a stopped one uses it at its next\n" +
			"start. The switch lasts across restarts and aw down/up until --clear puts the agent back on its\n" +
			"persona's harnesses. Only the human can switch (D135).",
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
			msg, err := switchHarness(p, name, o)
			if err != nil {
				return err
			}
			fmt.Fprintln(out, msg)
			return nil
		},
	}
	c.Flags().BoolVar(&clear, "clear", false, "put the agent back on its persona's harnesses")
	return c
}
