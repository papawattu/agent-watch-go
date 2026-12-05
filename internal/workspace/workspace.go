// Package workspace runs the git operations behind the team workflow (task branches,
// review checkouts, merges) and checks changed files against a persona's writes globs.
package workspace

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Match reports whether a slash-separated relative path matches glob.
// `*` and `?` stay within one path segment; `**` matches any number of segments.
// Other characters (brackets included) are literal. Empty, absolute and `..` paths never match.
func Match(glob, path string) bool {
	if path == "" || strings.HasPrefix(path, "/") {
		return false
	}
	segs := strings.Split(path, "/")
	for _, s := range segs {
		if s == ".." || s == "." || s == "" {
			return false
		}
	}
	return matchSegs(strings.Split(glob, "/"), segs)
}

func matchSegs(g, p []string) bool {
	if len(g) == 0 {
		return len(p) == 0
	}
	if g[0] == "**" {
		for i := 0; i <= len(p); i++ {
			if matchSegs(g[1:], p[i:]) {
				return true
			}
		}
		return false
	}
	return len(p) > 0 && matchSeg([]rune(g[0]), []rune(p[0])) && matchSegs(g[1:], p[1:])
}

// matchSeg matches one segment: `*` is any run of characters, `?` is one character.
func matchSeg(g, s []rune) bool {
	if len(g) == 0 {
		return len(s) == 0
	}
	switch g[0] {
	case '*':
		for i := 0; i <= len(s); i++ {
			if matchSeg(g[1:], s[i:]) {
				return true
			}
		}
		return false
	case '?':
		return len(s) > 0 && matchSeg(g[1:], s[1:])
	default:
		return len(s) > 0 && s[0] == g[0] && matchSeg(g[1:], s[1:])
	}
}

// Allowed reports whether path matches any of globs.
func Allowed(globs []string, path string) bool {
	for _, g := range globs {
		if Match(g, path) {
			return true
		}
	}
	return false
}

func run(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// Branch returns the branch checked out in dir, or "" if HEAD is detached.
func Branch(dir string) (string, error) {
	out, err := run(dir, "branch", "--show-current")
	return strings.TrimSpace(out), err
}

// Head returns the commit ref points at in dir.
func Head(dir, ref string) (string, error) {
	out, err := run(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("no commit %q in %s", ref, dir)
	}
	return strings.TrimSpace(out), nil
}

func branchExists(dir, branch string) bool {
	_, err := run(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// Clean returns nil if dir has no uncommitted changes to tracked files, else an error listing them.
// Untracked files don't count (git itself refuses a merge that would overwrite one).
func Clean(dir string) error {
	out, err := run(dir, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}
	if out = strings.TrimSpace(out); out != "" {
		return fmt.Errorf("uncommitted changes in %s:\n%s", dir, out)
	}
	return nil
}

// Switch checks out branch in dir, creating it from `from` if it doesn't exist yet.
func Switch(dir, branch, from string) error {
	args := []string{"switch", "-q", branch}
	if !branchExists(dir, branch) {
		args = []string{"switch", "-q", "-c", branch, from}
	}
	if _, err := run(dir, args...); err != nil {
		return fmt.Errorf("switching %s to branch %s: %w", dir, branch, err)
	}
	return nil
}

// Detach checks out ref in dir with a detached HEAD.
func Detach(dir, ref string) error {
	if _, err := run(dir, "switch", "-q", "--detach", ref); err != nil {
		return fmt.Errorf("checking out %s in %s: %w", ref, dir, err)
	}
	return nil
}

// Changed lists files changed in dir (D15): uncommitted and untracked files always, plus files
// committed since base while HEAD is a branch, unless it is another agent's aw/ branch
// (a detached review checkout or another agent's branch holds their commits, not this agent's).
func Changed(dir, base, own string) ([]string, error) {
	set := map[string]bool{}
	out, err := run(dir, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		set[e[3:]] = true
		if e[0] == 'R' || e[0] == 'C' {
			i++ // the next entry is the rename's source
		}
	}
	br, err := Branch(dir)
	if err != nil {
		return nil, err
	}
	if br != "" && (strings.HasPrefix(br, own) || !strings.HasPrefix(br, "aw/")) {
		out, err := run(dir, "diff", "--name-only", "-z", base+"...HEAD")
		if err != nil {
			return nil, err
		}
		for _, f := range strings.Split(out, "\x00") {
			if f != "" {
				set[f] = true
			}
		}
	}
	files := make([]string, 0, len(set))
	for f := range set {
		files = append(files, f)
	}
	sort.Strings(files)
	return files, nil
}

// Diff is what branch changed since it left base (git diff base...branch).
func Diff(dir, base, branch string) (string, error) {
	return run(dir, "diff", "--no-color", base+"...refs/heads/"+branch, "--")
}

// Merge merges branch into the branch checked out in dir with --no-ff and message msg.
// On a conflict it aborts the merge, leaving dir as it was, and returns the conflicting files.
func Merge(dir, branch, msg string) (conflicts []string, err error) {
	if !branchExists(dir, branch) {
		return nil, fmt.Errorf("no branch %q to merge", branch)
	}
	out, mergeErr := run(dir, "merge", "--no-ff", "--no-edit", "-m", msg, branch)
	if mergeErr == nil {
		return nil, nil
	}
	if u, err := run(dir, "diff", "--name-only", "--diff-filter=U"); err == nil {
		conflicts = strings.Fields(u)
	}
	if gitDir, err := run(dir, "rev-parse", "--git-dir"); err == nil {
		gd := strings.TrimSpace(gitDir)
		if !filepath.IsAbs(gd) {
			gd = filepath.Join(dir, gd)
		}
		if _, err := os.Stat(filepath.Join(gd, "MERGE_HEAD")); err == nil {
			if _, err := run(dir, "merge", "--abort"); err != nil {
				return conflicts, fmt.Errorf("merge of %s failed and couldn't be aborted: %w", branch, err)
			}
		}
	}
	if len(conflicts) == 0 {
		return nil, fmt.Errorf("merging %s: %w\n%s", branch, mergeErr, bytes.TrimSpace([]byte(out)))
	}
	return conflicts, nil
}

// FastForward moves dir, which must be on branch and clean, to ref if that is a fast-forward (D89).
// It returns the new head if it moved, or why it didn't ("" = already up to date or ahead).
func FastForward(dir, branch, ref string) (to, skip string, err error) {
	if br, err := Branch(dir); err != nil {
		return "", "", err
	} else if br != branch {
		if br == "" {
			br = "a detached HEAD"
		}
		return "", fmt.Sprintf("it's on %s, not %s", br, branch), nil
	}
	target, err := Head(dir, ref)
	if err != nil {
		return "", "", err
	}
	head, err := Head(dir, "HEAD")
	if err != nil {
		return "", "", err
	}
	if _, err := run(dir, "merge-base", "--is-ancestor", target, head); err == nil {
		return "", "", nil // already there (or ahead with nothing new to take)
	}
	if _, err := run(dir, "merge-base", "--is-ancestor", head, target); err != nil {
		return "", "it has commits of its own that aren't on " + ref, nil
	}
	if err := Clean(dir); err != nil {
		return "", "it has uncommitted changes", nil
	}
	if _, err := run(dir, "merge", "-q", "--ff-only", target); err != nil {
		return "", "", err
	}
	return target, "", nil
}
