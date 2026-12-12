// Package testenv isolates tests that start real tmux servers or run git.
package testenv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// RunIsolated runs a test binary with TMUX_TMPDIR pointing at a fresh directory, so tmux
// sockets created by tests never land in the user's /tmp/tmux-<uid>. Afterwards it fails the
// run if any tmux server is still alive (a leak: some test didn't clean up), kills it, and
// removes the directory. Use it from TestMain: os.Exit(testenv.RunIsolated(m)).
//
// It also isolates git (rule 18, D17): the user's global and system git config are not read,
// and a test identity is configured, so tests never depend on or change the user's git setup.
// Claude Code's config dir points into the temp dir too, so tests never touch ~/.claude.json.
func RunIsolated(m *testing.M) int {
	dir, err := os.MkdirTemp("", "awtmux")
	if err != nil {
		fmt.Fprintln(os.Stderr, "testenv:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	os.Setenv("TMUX_TMPDIR", dir)
	os.Unsetenv("TMUX")
	gitconfig := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(gitconfig, []byte("[user]\n\tname = aw-test\n\temail = aw-test@invalid\n[init]\n\tdefaultBranch = main\n"), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "testenv:", err)
		return 1
	}
	os.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// D133: aw marks projects trusted in Claude Code's config; never the user's real one.
	os.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude"))
	// D134: the projects list aw keeps for the TUI goes under the temp dir too.
	os.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"} {
		os.Unsetenv(k)
	}
	code := m.Run()
	if leaks := liveServers(dir); len(leaks) > 0 {
		fmt.Fprintf(os.Stderr, "testenv: %d tmux server(s) still running after tests (leak): %v\n", len(leaks), leaks)
		if code == 0 {
			code = 1
		}
	}
	return code
}

// liveServers kills and returns every tmux server with a socket under dir.
func liveServers(dir string) []string {
	socks, _ := filepath.Glob(filepath.Join(dir, "tmux-*", "*"))
	var live []string
	for _, s := range socks {
		if exec.Command("tmux", "-S", s, "list-sessions").Run() == nil {
			live = append(live, filepath.Base(s))
			exec.Command("tmux", "-S", s, "kill-server").Run()
		}
	}
	return live
}
