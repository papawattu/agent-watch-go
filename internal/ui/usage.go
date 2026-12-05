package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"agent-watch/internal/usage"
)

// Token and cost views (cycle 16, D73-D74).
var usageRes, usageModelRes, turnsRes *resource

// usageToday is today's usage per agent.
func (a *App) usageToday() map[string]usage.Row {
	since, _ := usage.Since("today", a.now())
	out := map[string]usage.Row{}
	for _, r := range usage.Sum(a.snap.Turns, since, usage.ByAgent) {
		out[r.Key] = r
	}
	return out
}

// tokenLine is the crumbs line's "115.3k today · $3.41 · 5.13k/min" (D73).
func (a *App) tokenLine() string {
	since, _ := usage.Since("today", a.now())
	rows := usage.Sum(a.snap.Turns, since, func(usage.Turn) string { return "" })
	if len(rows) == 0 {
		if len(a.snap.Turns) == 0 {
			return "" // no harness transcripts yet: say nothing
		}
		return "0 today"
	}
	r := rows[0]
	return fmt.Sprintf("%s today · %s · %s/min", usage.Human(r.Tokens()), usage.Money(r.Cost, r.CostKnown),
		usage.Human(int64(usage.Rate(a.snap.Turns, a.now()))))
}

// usageScope is "<period>" or "<period>, by model"; turnsScope is "<agent>, <period>" or
// "model <name>, <period>".
func splitUsageScope(scope string) (period string, byModel bool) {
	period, rest, _ := strings.Cut(scope, ", ")
	return period, rest == "by model"
}

func perTurn(r usage.Row) string {
	if r.Turns == 0 {
		return "0"
	}
	return usage.Human(r.Tokens() / int64(r.Turns))
}

func setPeriod(p string) func(a *App, v *tableView, r row) tea.Cmd {
	return func(a *App, v *tableView, _ row) tea.Cmd {
		_, byModel := splitUsageScope(v.scope)
		v.scope = p
		if byModel {
			v.scope += ", by model"
		}
		v.recompute(a)
		return nil
	}
}

func init() {
	usageRes = &resource{
		name: "Usage", crumb: "usage",
		cols: []string{"AGENT", "TURNS", "IN", "OUT", "CACHE", "COST", "TOK/TURN", "TOOLS", "ERRS", "LAST"},
		wide: 0,
		rows: func(a *App, scope string) []row {
			period, byModel := splitUsageScope(scope)
			since, _ := usage.Since(period, a.now())
			by := usage.ByAgent
			if byModel {
				by = usage.ByModel
			}
			var out []row
			for _, r := range usage.Sum(a.snap.Turns, since, by) {
				style := "idle"
				if r.ToolErrors > 0 {
					style = "waiting"
				}
				out = append(out, row{key: r.Key, style: style, data: r, cells: []string{
					r.Key, fmt.Sprint(r.Turns), usage.Human(r.In), usage.Human(r.Out), usage.Human(r.CacheWrite + r.CacheRead),
					usage.Money(r.Cost, r.CostKnown), perTurn(r), fmt.Sprint(r.Tools), fmt.Sprint(r.ToolErrors), age(a.now(), r.Last)}})
			}
			return out
		},
		bindings: []binding{
			{hint{"enter", "Turns"}, func(a *App, v *tableView, r row) tea.Cmd {
				period, byModel := splitUsageScope(v.scope)
				who := r.key
				if byModel {
					who = "model " + r.key
				}
				return a.push(newTable(turnsRes, who+", "+period, ""))
			}},
			{hint{"1", "Hour"}, setPeriod("hour")},
			{hint{"2", "Today"}, setPeriod("today")},
			{hint{"3", "7 days"}, setPeriod("7d")},
			{hint{"4", "All"}, setPeriod("all")},
			{hint{"m", "By model/agent"}, func(a *App, v *tableView, _ row) tea.Cmd {
				period, byModel := splitUsageScope(v.scope)
				v.scope, v.res = period, usageRes
				if !byModel {
					v.scope, v.res = period+", by model", usageModelRes
				}
				v.sortBy = nil
				v.recompute(a)
				return nil
			}},
		},
		sorts: []sortKey{
			{"T", "tokens", 1, func(x, y row) bool { return x.data.(usage.Row).Tokens() < y.data.(usage.Row).Tokens() }},
			{"C", "cost", 5, func(x, y row) bool { return x.data.(usage.Row).Cost < y.data.(usage.Row).Cost }},
		},
	}
	byModel := *usageRes
	byModel.cols = append([]string{"MODEL"}, usageRes.cols[1:]...)
	usageModelRes = &byModel
	turnsRes = &resource{
		name: "Turns", crumb: "turns",
		cols: []string{"TIME", "AGENT", "MODEL", "IN", "OUT", "CACHE", "COST", "TOOLS"},
		wide: 7,
		tail: true,
		rows: func(a *App, scope string) []row {
			who, period, _ := strings.Cut(scope, ", ")
			since, _ := usage.Since(period, a.now())
			model, isModel := strings.CutPrefix(who, "model ")
			var out []row
			for i, t := range a.snap.Turns {
				if t.Time.Before(since) || (isModel && t.Model != model) || (!isModel && t.Agent != who) {
					continue
				}
				tools := strings.Join(t.Tools, ", ")
				if t.ToolErrors > 0 {
					tools += fmt.Sprintf(" (%d err)", t.ToolErrors)
				}
				out = append(out, row{key: fmt.Sprint(i), data: t, cells: []string{
					t.Time.Local().Format("01-02 15:04:05"), t.Agent, dash(t.Model), usage.Human(t.In), usage.Human(t.Out),
					usage.Human(t.CacheWrite + t.CacheRead), usage.Money(t.Cost, t.CostKnown), dash(tools)}})
			}
			return out
		},
	}
}
