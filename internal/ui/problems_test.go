package ui

import "testing"

// U1: problems mark the header's watcher field and lead the footer, ahead of the loop line.
func TestTUIProblems(t *testing.T) {
	newWith(t, fixture(), 160, 30).has("watcher: ok")
	f := fixture()
	f.snap.WatcherUp = true
	f.snap.Coxswain = "default"
	f.snap.Problems = []string{"orphaned tmux server 100 runs qa", "2 aw watch processes"}
	h := newWith(t, f, 160, 30)
	h.has("watcher: 2!", "orphaned tmux server 100 runs qa")
	h.lacks("Loops: 0", "2 aw watch processes")
}
