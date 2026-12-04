package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"agent-watch/internal/runtime"
	"agent-watch/internal/watch"
)

func (p *project) watcher(d Deps) *watch.Watcher {
	return &watch.Watcher{
		Manager:    p.Manager,
		Tmux:       p.Tmux,
		Store:      p.Store,
		StateFile:  filepath.Join(p.Home, "state", "watcher.json"),
		Now:        d.Now,
		Nudge:      p.Config.Settings.Nudge,
		Violations: p.Manager.WriteViolations,
		ReportTo:   p.holders("task.manage"),
	}
}

// watcherCommand is what `aw up` runs in the aw-watcher session.
func watcherCommand(d Deps) string {
	return runtime.ShellQuote(d.AwBin) + " watch"
}

func printReport(w io.Writer, r watch.Report) {
	for _, a := range r.Scheduled {
		fmt.Fprintf(w, "crashed: will restart %s after backoff\n", a)
	}
	for _, a := range r.Restarted {
		fmt.Fprintf(w, "restarted %s\n", a)
	}
	for _, a := range r.Failed {
		fmt.Fprintf(w, "FAILED %s: crashed too often, stopped restarting it (human notified)\n", a)
	}
	names := make([]string, 0, len(r.Nudged))
	for a := range r.Nudged {
		names = append(names, a)
	}
	sort.Strings(names)
	for _, a := range names {
		fmt.Fprintf(w, "nudged %s (%d new)\n", a, r.Nudged[a])
	}
}

func watchCmd(d Deps) *cobra.Command {
	var once bool
	var interval time.Duration
	c := &cobra.Command{
		Use:   "watch",
		Short: "Supervise the team: restart crashed agents, nudge idle agents about new mail",
		Long:  "Runs in the aw-watcher tmux session (started by `aw up`). Use --once for a single pass.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			w := p.watcher(d)
			out := cmd.OutOrStdout()
			for {
				r, err := w.Tick()
				printReport(out, r)
				if err != nil {
					if once {
						return err
					}
					fmt.Fprintf(cmd.ErrOrStderr(), "watch: %v\n", err)
				}
				if once {
					return nil
				}
				time.Sleep(interval)
			}
		},
	}
	c.Flags().BoolVar(&once, "once", false, "run one pass and exit")
	c.Flags().DurationVar(&interval, "interval", 2*time.Second, "time between passes")
	return c
}
