package cli

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent-watch/internal/agent"
	"agent-watch/internal/fsutil"
	"agent-watch/internal/tmux"
	"agent-watch/internal/ui"
)

// projectsFile lists the .aw dirs of projects the user has used, one per line, so the TUI can
// offer them (D134): $XDG_STATE_HOME/agent-watch/projects, else ~/.local/state/agent-watch/projects.
// "" when neither is set, so nothing is written relative to the current directory.
func (d Deps) projectsFile() string {
	if s := d.Getenv("XDG_STATE_HOME"); s != "" {
		return filepath.Join(s, "agent-watch", "projects")
	}
	if h := d.Getenv("HOME"); h != "" {
		return filepath.Join(h, ".local", "state", "agent-watch", "projects")
	}
	return ""
}

func (d Deps) rememberedHomes() []string {
	path := d.projectsFile()
	if path == "" {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// remember records home in the projects file. It is best effort: a project that isn't
// remembered is still found while its team runs.
func (d Deps) remember(home string) {
	path := d.projectsFile()
	if path == "" {
		return
	}
	homes := d.rememberedHomes()
	for _, h := range homes {
		if h == home {
			return
		}
	}
	homes = append(homes, home)
	sort.Strings(homes)
	fsutil.WriteAtomic(path, []byte(strings.Join(homes, "\n")+"\n"), 0o644)
}

// projectHomes are the remembered projects plus every project with an aw process running
// (from AW_HOME), without duplicates, and only those whose aw.toml is still there.
func (d Deps) projectHomes(current string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(h string) {
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		if _, err := os.Stat(filepath.Join(h, configFile)); err == nil {
			out = append(out, h)
		}
	}
	add(current)
	for _, h := range d.rememberedHomes() {
		add(h)
	}
	if d.Procs != nil {
		if ps, err := d.Procs(); err == nil {
			for _, p := range ps {
				if h := p.Env["AW_HOME"]; h != "" && filepath.IsAbs(h) {
					add(filepath.Clean(h))
				}
			}
		}
	}
	return out
}

// projectRows describes each project for the :projects view.
func (d Deps) projectRows(current string) []ui.ProjectRow {
	var rows []ui.ProjectRow
	for _, h := range d.projectHomes(current) {
		r := ui.ProjectRow{Home: h, Root: filepath.Dir(h), Name: filepath.Base(filepath.Dir(h)), Current: h == current}
		p, err := d.loadHome(h)
		if err != nil {
			r.Err = err.Error()
			rows = append(rows, r)
			continue
		}
		if p.Config.Settings.Project != "" {
			r.Name = p.Config.Settings.Project
		}
		r.Agents = len(p.Config.Agents)
		if sts, err := p.Manager.Status(); err == nil {
			for _, st := range sts {
				if st.State == agent.Running {
					r.Running++
				}
			}
		}
		r.WatcherUp = p.Tmux.HasSession(tmux.WatcherSession)
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}
