// Package skill renders the agent-watch skill: the how-to for the aw command, installed per
// agent at launch (D57, D59).
package skill

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"text/template"

	"agent-watch/internal/persona"
)

// Name is the skill's name and directory.
const Name = "agent-watch"

//go:embed agent-watch
var files embed.FS

// Render returns the skill's files (path relative to the skill dir -> content) for one agent.
// can reports the agent's capabilities; references it can't use are left out.
func Render(v persona.Vars, can func(capability string) bool) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := fs.WalkDir(files, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, Name+"/")
		if c, gated := gates[path.Base(rel)]; gated && !can(c) {
			return nil
		}
		src, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		t, err := template.New(rel).Option("missingkey=error").Funcs(template.FuncMap{"can": can}).Parse(string(src))
		if err != nil {
			return fmt.Errorf("skill %s: %w", rel, err)
		}
		var b bytes.Buffer
		if err := t.Execute(&b, v); err != nil {
			return fmt.Errorf("skill %s: %w", rel, err)
		}
		out[rel] = b.Bytes()
		return nil
	})
	return out, err
}

// gates are the references that need a capability (D57).
var gates = map[string]string{
	"review.md": "review", "merge.md": "merge", "qa.md": "qa", "accept.md": "accept",
	"manage.md": "task.manage", "bugs.md": "task.report",
}

// Inline is the rendered skill as one text without frontmatter, for a persona without skills.
func Inline(v persona.Vars, can func(capability string) bool) (string, error) {
	fs, err := Render(v, can)
	if err != nil {
		return "", err
	}
	main := string(fs["SKILL.md"])
	if _, body, ok := strings.Cut(strings.TrimPrefix(main, "---\n"), "\n---\n"); ok {
		main = body
	}
	var refs []string
	for n := range fs {
		if n != "SKILL.md" {
			refs = append(refs, n)
		}
	}
	sort.Strings(refs)
	parts := []string{strings.TrimSpace(main)}
	for _, n := range refs {
		parts = append(parts, strings.TrimSpace(string(fs[n])))
	}
	return strings.Join(parts, "\n\n") + "\n", nil
}
