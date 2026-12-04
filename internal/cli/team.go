package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"agent-watch/internal/agent"
	"agent-watch/internal/tmux"
)

func upCmd(d Deps) *cobra.Command {
	var noWatch bool
	c := &cobra.Command{
		Use:   "up [agent...]",
		Short: "Start the team (or the named agents) and the watcher",
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if err := startAgents(out, p, args); err != nil {
				return err
			}
			if noWatch {
				return nil
			}
			started, err := p.Manager.EnsureWatcher(watcherCommand(d))
			if started {
				fmt.Fprintln(out, "watcher started (aw-watcher)")
			}
			return err
		},
	}
	c.Flags().BoolVar(&noWatch, "no-watch", false, "don't start the watcher")
	return c
}

func startAgents(out io.Writer, p *project, names []string) error {
	if len(names) == 0 {
		started, err := p.Manager.Up()
		if len(started) > 0 {
			fmt.Fprintf(out, "started: %s\n", strings.Join(started, ", "))
		} else if err == nil {
			fmt.Fprintln(out, "all agents already running")
		}
		return err
	}
	for _, a := range names {
		switch err := p.Manager.Spawn(a); {
		case errors.Is(err, agent.ErrRunning):
			fmt.Fprintf(out, "%s already running\n", a)
		case err != nil:
			return err
		default:
			fmt.Fprintf(out, "started: %s\n", a)
		}
	}
	return nil
}

func downCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "down",
		Short: "Stop every agent session",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			if stoppedWatcher, err := p.Manager.StopWatcher(); err != nil {
				return err
			} else if stoppedWatcher {
				fmt.Fprintln(cmd.OutOrStdout(), "watcher stopped")
			}
			stopped, err := p.Manager.Down()
			if len(stopped) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "stopped: %s\n", strings.Join(stopped, ", "))
			}
			return err
		},
	}
}

type whoRow struct {
	Name       string `json:"name"`
	Persona    string `json:"persona"`
	State      string `json:"state"`
	Status     string `json:"status"`
	ExitStatus int    `json:"exit_status"`
	Unread     int    `json:"unread"`
}

func whoCmd(d Deps) *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   "who",
		Short: "List agents with persona, session state, hook status and unread mail",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			sts, err := p.Manager.Status()
			if err != nil {
				return err
			}
			rows := []whoRow{}
			for _, s := range sts {
				unread, _ := p.Store.List(s.Agent, true)
				rows = append(rows, whoRow{Name: s.Agent, Persona: s.Persona, State: string(s.State),
					Status: dash(p.Manager.HookStatus(s.Agent)), ExitStatus: s.ExitStatus, Unread: len(unread)})
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return json.NewEncoder(out).Encode(rows)
			}
			tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tPERSONA\tSTATE\tSTATUS\tUNREAD")
			for _, r := range rows {
				state := r.State
				if r.State == string(agent.Exited) {
					state = fmt.Sprintf("exited(%d)", r.ExitStatus)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\n", r.Name, r.Persona, state, r.Status, r.Unread)
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "JSON output")
	return c
}

func statusCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "status <" + strings.Join(agent.HookStates, "|") + ">",
		Short: "Report this agent's status (called by runtime hooks)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if d.Getenv("AW_AGENT") == "" {
				return errors.New("AW_AGENT is not set: aw status is run from inside an agent session")
			}
			p, err := d.load()
			if err != nil {
				return err
			}
			me, err := d.me(p)
			if err != nil {
				return err
			}
			return p.Manager.SetHookStatus(me, args[0])
		},
	}
}

func attachCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "attach <agent>",
		Short: "Attach your terminal to an agent's tmux session (detach with C-b d)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			argv, err := attachArgv(d, p, args[0])
			if err != nil {
				return err
			}
			return d.Exec(argv)
		},
	}
}

// attachArgv is the command that attaches a terminal to an agent's session. aw attach and the
// TUI's s key share it (D22).
func attachArgv(d Deps, p *project, name string) ([]string, error) {
	if _, ok := p.Config.Agent(name); !ok {
		return nil, fmt.Errorf("no agent %q in config", name)
	}
	argv := []string{"tmux", "-L", p.Socket, "attach-session", "-t", "=" + tmux.SessionName(name)}
	if d.Getenv("TMUX") != "" {
		argv = append([]string{"env", "-u", "TMUX"}, argv...) // nested attach to our private server
	}
	return argv, nil
}
