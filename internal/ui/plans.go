package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"agent-watch/internal/plan"
)

// The plan views (cycle 15): :plans, a plan's slices, and :backlog (D62-D67).
var plansRes, slicesRes, backlogRes *resource

func newStatic(name, crumb, text string) *textView {
	return &textView{name: name, crumbS: crumb, keys: textKeys,
		load: func(*App, int) (string, error) { return text, nil }}
}

func (a *App) planByName(name string) *plan.Plan {
	for _, p := range a.snap.Plans {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// planStyle colours a plan by its status phrase.
func planStyle(status string) string {
	s := strings.ToLower(status)
	switch {
	case strings.Contains(s, "progress"):
		return "busy"
	case strings.Contains(s, "accepted"), strings.Contains(s, "approved"), strings.Contains(s, "settled"):
		return "waiting"
	case strings.Contains(s, "done"), strings.Contains(s, "released"), strings.Contains(s, "complete"):
		return "stopped"
	}
	return "idle"
}

func init() {
	plansRes = &resource{
		name: "Plans", crumb: "plans",
		cols: []string{"NAME", "TITLE", "STATUS", "SLICES", "DECISIONS", "UPDATED"},
		wide: 1,
		rows: func(a *App, _ string) []row {
			var out []row
			for _, p := range a.snap.Plans {
				done, total := p.Progress(a.snap.Tasks)
				out = append(out, row{key: p.Name, style: planStyle(p.Status), data: p, cells: []string{
					p.Name, p.Title, dash(p.Status), fmt.Sprintf("%d/%d", done, total),
					fmt.Sprint(p.OpenDecisions()), age(a.now(), p.Updated)}})
			}
			return out
		},
		bindings: []binding{
			{hint{"enter", "Slices"}, func(a *App, _ *tableView, r row) tea.Cmd {
				return a.push(newTable(slicesRes, r.key, ""))
			}},
			{hint{"d", "Text"}, func(a *App, _ *tableView, r row) tea.Cmd {
				p := r.data.(*plan.Plan)
				return a.push(&textView{name: "Plan(" + p.Name + ")", crumbS: "plan", keys: textKeys,
					load: func(a *App, _ int) (string, error) { return a.b.PlanFile(p.Path) }})
			}},
		},
		sorts: []sortKey{
			{"S", "status", 2, byCell(2)},
			{"U", "updated", 5, func(x, y row) bool { return x.data.(*plan.Plan).Updated.Before(y.data.(*plan.Plan).Updated) }},
		},
	}
	slicesRes = &resource{
		name: "Slices", crumb: "slices",
		cols: []string{"ID", "TITLE", "MARKERS", "TASK"},
		wide: 1,
		rows: func(a *App, scope string) []row {
			p := a.planByName(scope)
			if p == nil {
				return nil
			}
			var out []row
			for _, s := range p.Slices {
				tk, style := "-", "idle"
				if t := p.Linked(a.snap.Tasks, s.ID); t != nil {
					tk, style = t.ID+" "+t.State, taskStyle(t.State)
				}
				if contains(s.Markers, "dropped") {
					style = "stopped"
				}
				out = append(out, row{key: s.ID, style: style, data: s, cells: []string{
					s.ID, s.Title, dash(strings.Join(s.Markers, ", ")), tk}})
			}
			return out
		},
		bindings: []binding{
			{hint{"enter", "Text"}, func(a *App, v *tableView, r row) tea.Cmd {
				return a.push(newStatic("Slice("+v.scope+" "+r.key+")", "slice", r.data.(plan.Slice).Text))
			}},
			{hint{"n", "New task"}, func(a *App, v *tableView, r row) tea.Cmd {
				name, id := v.scope, r.key
				if strings.Contains(id, " ") {
					a.flashError("phases can't be linked to a task; make one with :tasks")
					return nil
				}
				if p := a.planByName(name); p != nil {
					if t := p.Linked(a.snap.Tasks, id); t != nil && t.Open() {
						a.flashError(id + " already has " + t.ID + " (" + t.State + ")")
						return nil
					}
				}
				a.ask("Make a task from "+name+" "+id+"?", func() error { return a.b.PlanTask(name, id) },
					"made a task from "+name+" "+id)
				return nil
			}},
		},
	}
	backlogRes = &resource{
		name: "Backlog", crumb: "backlog",
		cols: []string{"KIND", "PLAN", "REF", "TEXT"},
		wide: 3,
		rows: func(a *App, _ string) []row {
			var out []row
			for _, p := range a.snap.Plans {
				for i, it := range p.Backlog {
					style := "idle"
					if it.Open {
						style = "waiting"
					}
					out = append(out, row{key: fmt.Sprintf("%s#%d", p.Name, i), style: style, data: it, cells: []string{
						it.Kind, p.Name, dash(it.Ref), it.Text}})
				}
			}
			return out
		},
		bindings: []binding{
			{hint{"enter", "Text"}, func(a *App, _ *tableView, r row) tea.Cmd {
				it := r.data.(plan.Item)
				return a.push(newStatic("Item("+r.cells[1]+" "+it.Kind+")", "item", it.Full))
			}},
		},
		sorts: []sortKey{
			{"K", "kind", 0, byCell(0)},
			{"P", "plan", 1, byCell(1)},
		},
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
