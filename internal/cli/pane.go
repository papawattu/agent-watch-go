package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"agent-watch/internal/agent"
	"agent-watch/internal/tmux"
)

// runningSession returns the tmux session of a configured, running agent.
func runningSession(p *project, name string) (string, error) {
	if _, ok := p.Config.Agent(name); !ok {
		return "", fmt.Errorf("no agent %q in config", name)
	}
	sts, err := p.Manager.Status()
	if err != nil {
		return "", err
	}
	for _, s := range sts {
		if s.Agent == name && s.State == agent.Running {
			return tmux.SessionName(name), nil
		}
	}
	return "", fmt.Errorf("agent %s is not running (start it with `aw up %s`)", name, name)
}

func promptCmd(d Deps) *cobra.Command {
	c := &cobra.Command{
		Use:   "prompt <agent> <text...>",
		Short: "Type a line into an agent's session and press Enter",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			session, err := runningSession(p, args[0])
			if err != nil {
				return err
			}
			if err := p.Tmux.SendText(session, strings.Join(args[1:], " ")); err != nil {
				return err
			}
			p.logPrompt(d, args[0])
			return nil
		},
	}
	c.Flags().SetInterspersed(false) // everything after <agent> is text, even "-la" or "--help"
	return c
}

func peekCmd(d Deps) *cobra.Command {
	var lines int
	c := &cobra.Command{
		Use:   "peek <agent>",
		Short: "Print the last lines of an agent's session",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			session, err := runningSession(p, args[0])
			if err != nil {
				return err
			}
			out, err := p.Tmux.Capture(session, lines, false)
			if err != nil {
				return err
			}
			fmt.Fprint(cmd.OutOrStdout(), out)
			return nil
		},
	}
	c.Flags().IntVarP(&lines, "lines", "n", 50, "number of lines")
	return c
}
