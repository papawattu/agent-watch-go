package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"agent-watch/internal/plan"
	"agent-watch/internal/task"
)

// plans scans the project for plan and backlog documents (D64).
func plans(p *project) ([]*plan.Plan, error) {
	s := &plan.Scanner{Root: p.Root, Exclude: p.Config.Settings.PlansExclude}
	return s.Scan()
}

func findPlan(ps []*plan.Plan, name string) (*plan.Plan, error) {
	for _, pl := range ps {
		if strings.EqualFold(pl.Name, name) || pl.Path == name {
			return pl, nil
		}
	}
	return nil, fmt.Errorf("no plan %q (aw plan list shows them)", name)
}

const maxSliceBody = 4000

// planTask makes a task from a slice, for the human or a task.manage holder (D66).
func planTask(p *project, me, name, id string) (*task.Task, error) {
	if err := require(p, me, "task.manage"); err != nil {
		return nil, err
	}
	ps, err := plans(p)
	if err != nil {
		return nil, err
	}
	pl, err := findPlan(ps, name)
	if err != nil {
		return nil, err
	}
	var sl *plan.Slice
	for i := range pl.Slices {
		if strings.EqualFold(pl.Slices[i].ID, id) {
			sl = &pl.Slices[i]
		}
	}
	if sl == nil || strings.Contains(sl.ID, " ") {
		return nil, fmt.Errorf("%s has no slice %s", pl.Name, id)
	}
	all, err := p.Tasks.List()
	if err != nil {
		return nil, err
	}
	if t := pl.Linked(all, sl.ID); t != nil && t.Open() {
		return nil, fmt.Errorf("%s %s already has an open task: %s (%s)", pl.Name, sl.ID, t.ID, t.State)
	}
	body := sl.Text
	if r := []rune(body); len(r) > maxSliceBody {
		body = string(r[:maxSliceBody]) + "\n…(see the plan)"
	}
	return p.Tasks.New(me, task.Task{Title: sl.ID + ". " + sl.Title, Spec: plan.SpecFor(pl.Path, sl.ID), Body: body})
}

func planCmd(d Deps) *cobra.Command {
	c := &cobra.Command{Use: "plan", Short: "Plans found in the project (PLAN*.md and the like) and their slices"}
	c.AddCommand(planListCmd(d), planShowCmd(d), planTaskCmd(d))
	return c
}

type planRow struct {
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	Done          int    `json:"done"`
	Total         int    `json:"total"`
	OpenDecisions int    `json:"open_decisions"`
	Path          string `json:"path"`
}

func planListCmd(d Deps) *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use: "list", Short: "List plans and backlogs", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			ps, err := plans(p)
			if err != nil {
				return err
			}
			all, err := p.Tasks.List()
			if err != nil {
				return err
			}
			var rows []planRow
			for _, pl := range ps {
				done, total := pl.Progress(all)
				rows = append(rows, planRow{pl.Name, pl.Kind, pl.Title, pl.Status, done, total, pl.OpenDecisions(), pl.Path})
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(w, rows)
			}
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "NAME\tKIND\tSTATUS\tSLICES\tDECISIONS\tPATH")
			for _, r := range rows {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%d/%d\t%d\t%s\n", r.Name, r.Kind, dash(r.Status), r.Done, r.Total, r.OpenDecisions, r.Path)
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "JSON output")
	return c
}

func planShowCmd(d Deps) *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use: "show <name>", Short: "Show a plan's slices and their tasks", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := d.load()
			if err != nil {
				return err
			}
			ps, err := plans(p)
			if err != nil {
				return err
			}
			pl, err := findPlan(ps, args[0])
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(w, pl)
			}
			all, err := p.Tasks.List()
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "%s (%s): %s\nStatus: %s\n\n", pl.Name, pl.Path, pl.Title, dash(pl.Status))
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tTITLE\tMARKERS\tTASK")
			for _, s := range pl.Slices {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", s.ID, s.Title, dash(strings.Join(s.Markers, ", ")), linkedText(pl.Linked(all, s.ID)))
			}
			return tw.Flush()
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "JSON output")
	return c
}

func linkedText(t *task.Task) string {
	if t == nil {
		return "-"
	}
	return t.ID + " " + t.State
}

func planTaskCmd(d Deps) *cobra.Command {
	return &cobra.Command{
		Use: "task <plan> <slice>", Short: "Make a task from a slice (task.manage)", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, me, err := d.caller()
			if err != nil {
				return err
			}
			t, err := planTask(p, me, args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "created %s: %s (spec %s)\n", t.ID, t.Title, t.Spec)
			return nil
		},
	}
}

type backlogRow struct {
	plan.Item
	Plan string `json:"plan"`
}

var backlogKinds = []string{"deferred", "decision", "risk", "limitation"}

func backlogCmd(d Deps) *cobra.Command {
	var kind, name string
	var asJSON bool
	c := &cobra.Command{
		Use: "backlog", Short: "Deferred work, open decisions, risks and known limitations from every plan", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if kind != "" && !contains(backlogKinds, kind) {
				return fmt.Errorf("unknown kind %q (one of %s)", kind, strings.Join(backlogKinds, ", "))
			}
			p, err := d.load()
			if err != nil {
				return err
			}
			ps, err := plans(p)
			if err != nil {
				return err
			}
			var rows []backlogRow
			for _, pl := range ps {
				if name != "" && !strings.EqualFold(pl.Name, name) {
					continue
				}
				for _, it := range pl.Backlog {
					if kind == "" || it.Kind == kind {
						rows = append(rows, backlogRow{it, pl.Name})
					}
				}
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return writeJSON(w, rows)
			}
			tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "KIND\tPLAN\tREF\tTEXT")
			for _, r := range rows {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Kind, r.Plan, dash(r.Ref), short(r.Text, 100))
			}
			return tw.Flush()
		},
	}
	c.Flags().StringVar(&kind, "kind", "", "only this kind: "+strings.Join(backlogKinds, ", "))
	c.Flags().StringVar(&name, "plan", "", "only this plan")
	c.Flags().BoolVar(&asJSON, "json", false, "JSON output")
	return c
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// short cuts s to its first line and at most n runes.
func short(s string, n int) string {
	s, _, _ = strings.Cut(s, "\n")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
