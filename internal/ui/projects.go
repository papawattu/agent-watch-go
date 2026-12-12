package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

// The :projects view (D134): every agent-watch project on this machine; enter switches to one.
var projectsRes *resource

func init() {
	projectsRes = &resource{
		name: "Projects", crumb: "projects",
		cols: []string{"NAME", "AGENTS", "WATCHER", "ROOT"},
		wide: 3,
		rows: func(a *App, _ string) []row {
			var out []row
			for _, p := range a.snap.Projects {
				name, style, agents, watcher := p.Name, "stopped", fmt.Sprintf("%d/%d", p.Running, p.Agents), "down"
				if p.WatcherUp {
					watcher = "up"
				}
				if p.Running > 0 || p.WatcherUp {
					style = "idle"
				}
				if p.Current {
					name, style = name+" *", "busy"
				}
				if p.Err != "" {
					agents, watcher, style = "-", p.Err, "error"
				}
				out = append(out, row{key: p.Home, style: style, data: p, cells: []string{name, agents, watcher, p.Root}})
			}
			return out
		},
		bindings: []binding{
			{hint{"enter", "Switch"}, func(a *App, _ *tableView, r row) tea.Cmd {
				p := r.data.(ProjectRow)
				switch {
				case p.Current:
					a.setFlash("already showing "+p.Name, false)
					return nil
				case p.Err != "":
					a.flashError(p.Name + ": " + p.Err)
					return nil
				}
				a.doing = "switching to " + p.Name
				return func() tea.Msg {
					if err := a.b.Switch(p.Home); err != nil {
						return switchedMsg{name: p.Name, err: err}
					}
					snap, err := a.b.Load()
					return switchedMsg{name: p.Name, snap: snap, loadErr: err}
				}
			}},
		},
		sorts: []sortKey{{"N", "name", 0, byCell(0)}},
		empty: func(string) string { return "no projects found: run aw init or aw up in one" },
	}
}
