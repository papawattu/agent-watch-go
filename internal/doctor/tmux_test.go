package doctor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"agent-watch/internal/procs"
	"agent-watch/internal/tmux"
)

// D5 (real tmux): a server whose socket was removed, replaced by a new one on the same name,
// is found as an orphan; Fix stops it and leaves the live server alone.
func TestDoctorTmux(t *testing.T) {
	if testing.Short() {
		t.Skip("tmux integration")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux")
	}
	socket := "aw-doctest-" + strconv.Itoa(os.Getpid())
	home := filepath.Join(t.TempDir(), ".aw")
	c := tmux.New(socket)
	env := map[string]string{"AW_HOME": home, "AW_AGENT": "old"}
	if err := c.NewSession("aw-old", "/", env, "sleep 300"); err != nil {
		t.Fatal(err)
	}
	oldPID, err := c.ServerPID()
	if err != nil || oldPID == 0 {
		t.Fatalf("ServerPID = %d, %v", oldPID, err)
	}
	t.Cleanup(func() { syscall.Kill(oldPID, syscall.SIGKILL) })
	path, err := c.SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	env["AW_AGENT"] = "new"
	if err := c.NewSession("aw-new", "/", env, "sleep 300"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { exec.Command("tmux", "-L", socket, "kill-server").Run() })
	live, err := c.ServerPID()
	if err != nil || live == 0 || live == oldPID {
		t.Fatalf("live ServerPID = %d (old %d), %v", live, oldPID, err)
	}

	in := Input{Socket: socket, LiveServer: live, Home: home, Root: filepath.Dir(home), Self: os.Getpid()}
	if in.Procs, err = procs.List(); err != nil {
		t.Fatal(err)
	}
	fs := Check(in)
	if len(fs) != 1 || fs[0].Kind != OrphanServer || len(fs[0].PIDs) != 1 || fs[0].PIDs[0] != oldPID {
		t.Fatalf("findings = %+v, want the old server %d as an orphan", fs, oldPID)
	}
	if !strings.Contains(fs[0].Text, "old") || strings.Contains(fs[0].Text, "new") {
		t.Errorf("text %q should name agent old only", fs[0].Text)
	}
	if _, err := Fix(in, fs, func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(oldPID, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("old server %d still running after Fix", oldPID)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !c.HasSession("aw-new") {
		t.Error("the live server's session is gone")
	}
}
