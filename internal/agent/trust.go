package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"agent-watch/internal/fsutil"
)

// TrustClaude makes Claude Code treat dir as trusted, so an agent started there doesn't stop at
// the "Do you trust the files in this folder?" prompt inside tmux, where nobody answers it (D133).
// It is what pi's --approve does; Claude Code has no flag for it outside -p. Claude Code trusts a
// folder when it or any parent has projects[path].hasTrustDialogAccepted in its global config,
// so a trusted ancestor is left alone, and otherwise entry (the project root) is marked: its
// worktrees and scratch dirs are under it. Every other byte of meaning in the file is kept.
// A missing config means Claude Code has never run; it's left for Claude to create.
func TrustClaude(config, entry, dir string) (changed bool, err error) {
	if config == "" {
		return false, nil
	}
	if real, err := filepath.EvalSymlinks(config); err == nil {
		config = real // write through a dotfiles symlink, not over it
	}
	raw, err := os.ReadFile(config)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return false, fmt.Errorf("%s: %w", config, err)
	}
	projects := map[string]map[string]json.RawMessage{}
	if p, ok := top["projects"]; ok {
		if err := json.Unmarshal(p, &projects); err != nil {
			return false, fmt.Errorf("%s: projects: %w", config, err)
		}
	}
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		var ok bool
		if v, has := projects[p]["hasTrustDialogAccepted"]; has && json.Unmarshal(v, &ok) == nil && ok {
			return false, nil
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	entry = filepath.Clean(entry)
	if rel, err := filepath.Rel(entry, filepath.Clean(dir)); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		entry = filepath.Clean(dir) // a cwd outside the root: trust just that folder
	}
	if projects[entry] == nil {
		projects[entry] = map[string]json.RawMessage{}
	}
	projects[entry]["hasTrustDialogAccepted"] = json.RawMessage("true")
	if top["projects"], err = json.Marshal(projects); err != nil {
		return false, err
	}
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return false, err
	}
	perm := fs.FileMode(0o600)
	if st, err := os.Stat(config); err == nil {
		perm = st.Mode().Perm()
	}
	return true, fsutil.WriteAtomic(config, append(out, '\n'), perm)
}
