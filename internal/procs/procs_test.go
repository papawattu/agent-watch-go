package procs

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// P1: List finds a child process with its args, the kept env keys only, and its start time.
func TestProcsList(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.Env = append(os.Environ(), "AW_HOME=/x/.aw", "AW_AGENT=a1", "TMUX=/tmp/tmux-1/aw-p-abc,42,0", "AW_OTHER=no")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	before := time.Now().Add(-5 * time.Second)

	ps, err := List()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ps, func(p Proc) bool { return p.PID == cmd.Process.Pid })
	if i < 0 {
		t.Fatalf("pid %d not listed (%d procs)", cmd.Process.Pid, len(ps))
	}
	p := ps[i]
	if strings.Join(p.Args, " ") != "sleep 30" {
		t.Errorf("args = %q", p.Args)
	}
	if p.PPID != os.Getpid() {
		t.Errorf("ppid = %d, want %d", p.PPID, os.Getpid())
	}
	want := map[string]string{"AW_HOME": "/x/.aw", "AW_AGENT": "a1", "TMUX": "/tmp/tmux-1/aw-p-abc,42,0"}
	if len(p.Env) != len(want) {
		t.Errorf("env = %v, want only %v", p.Env, want)
	}
	for k, v := range want {
		if p.Env[k] != v {
			t.Errorf("env[%s] = %q, want %q", k, p.Env[k], v)
		}
	}
	if p.ExeGone {
		t.Error("ExeGone for a live sleep")
	}
	if p.Start.Before(before) || p.Start.After(time.Now().Add(5*time.Second)) {
		t.Errorf("start = %v, want about now", p.Start)
	}
}
