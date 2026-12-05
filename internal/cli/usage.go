package cli

import (
	"fmt"
	"path/filepath"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"agent-watch/internal/usage"
)

// claudeHome is where Claude Code keeps its transcripts: $CLAUDE_CONFIG_DIR, else ~/.claude.
func (d Deps) claudeHome() string {
	if h := d.Getenv("CLAUDE_CONFIG_DIR"); h != "" {
		return h
	}
	return filepath.Join(d.Getenv("HOME"), ".claude")
}

// usageSources are the transcripts of every session aw started for the team's agents (D69).
func (p *project) usageSources(claudeHome string) ([]usage.Source, error) {
	var out []usage.Source
	for _, a := range p.Config.Agents {
		recs, err := p.Manager.Sessions(a.Name)
		if err != nil {
			return nil, err
		}
		var ss []usage.Session
		for _, r := range recs {
			ss = append(ss, usage.Session{ID: r.ID, Runtime: r.Runtime})
		}
		out = append(out, usage.Sources(claudeHome, a.Name, ss, p.Manager.SessionDir(a.Name))...)
	}
	return out, nil
}

// usageRow is a usage.Row with its total, for --json.
type usageRow struct {
	usage.Row
	Tokens int64 `json:"tokens"`
}

func usageCmd(d Deps) *cobra.Command {
	var since, by string
	var asJSON bool
	c := &cobra.Command{
		Use: "usage", Short: "Tokens, cost and tool calls per agent or model, from the harness transcripts", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			group := map[string]func(usage.Turn) string{"agent": usage.ByAgent, "model": usage.ByModel}[by]
			if group == nil {
				return fmt.Errorf("--by must be agent or model, not %q", by)
			}
			from, err := usage.Since(since, d.Now())
			if err != nil {
				return err
			}
			p, err := d.load()
			if err != nil {
				return err
			}
			srcs, err := p.usageSources(d.claudeHome())
			if err != nil {
				return err
			}
			r := &usage.Reader{Prices: p.Config.Prices}
			turns, err := r.Read(srcs)
			if err != nil {
				return err
			}
			var rows []usageRow
			for _, row := range usage.Sum(turns, from, group) {
				rows = append(rows, usageRow{row, row.Tokens()})
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if rows == nil {
					rows = []usageRow{}
				}
				return writeJSON(w, rows)
			}
			head := "AGENT"
			if by == "model" {
				head = "MODEL"
			}
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintf(tw, "%s\tTURNS\tIN\tOUT\tCACHE\tTOKENS\tCOST\tTOOLS\tERRS\n", head)
			for _, x := range rows {
				fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%d\t%d\n", x.Key, x.Turns, usage.Human(x.In), usage.Human(x.Out),
					usage.Human(x.CacheWrite+x.CacheRead), usage.Human(x.Tokens), usage.Money(x.Cost, x.CostKnown), x.Tools, x.ToolErrors)
			}
			if r.Skipped > 0 {
				fmt.Fprintf(tw, "(%d transcript lines didn't parse)\n", r.Skipped)
			}
			return tw.Flush()
		},
	}
	c.Flags().StringVar(&since, "since", "all", "hour, today, 7d, all, or a duration such as 24h")
	c.Flags().StringVar(&by, "by", "agent", "agent or model")
	c.Flags().BoolVar(&asJSON, "json", false, "JSON output")
	return c
}
