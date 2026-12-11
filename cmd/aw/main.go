// Command aw is agent-watch: a tmux harness for a team of coding agents that talk by mail.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"

	"agent-watch/internal/cli"
	"agent-watch/internal/procs"
	"agent-watch/internal/tmux"
)

func main() {
	awBin, err := os.Executable()
	if err != nil {
		awBin = "aw"
	}
	root := cli.NewRoot(cli.Deps{
		Stdout: os.Stdout, Stderr: os.Stderr, Stdin: os.Stdin,
		Getenv: os.Getenv,
		Getwd:  os.Getwd,
		Tmux:   func(socket string) cli.Tmux { return tmux.New(socket) },
		Exec: func(argv []string) error {
			bin, err := exec.LookPath(argv[0])
			if err != nil {
				return err
			}
			return syscall.Exec(bin, argv, os.Environ())
		},
		Now:    time.Now,
		AwBin:  awBin,
		Procs:  procs.List,
		Signal: syscall.Kill,
	})
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "aw:", err)
		os.Exit(1)
	}
}
