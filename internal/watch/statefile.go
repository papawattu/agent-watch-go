package watch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"agent-watch/internal/mail"
)

// D132: the state file is read through damage instead of wedging every reader.

// Damage kinds, as StateDamage words them.
const (
	damageTrailing   = "trailing data after the state"
	damageUnreadable = "unreadable"
)

// readState reads the first JSON value of the file and says what's wrong with the rest:
// "" (fine or missing), damageTrailing, or damageUnreadable + ": why" (st is then empty).
// err is only for a file that couldn't be read at all.
func readState(path string) (st *state, damage string, err error) {
	st = &state{Agents: map[string]*agentState{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(st); err != nil {
		return &state{Agents: map[string]*agentState{}}, damageUnreadable + ": " + err.Error(), nil
	}
	if st.Agents == nil {
		st.Agents = map[string]*agentState{}
	}
	if len(bytes.TrimSpace(b[dec.InputOffset():])) > 0 {
		damage = damageTrailing
	}
	return st, damage, nil
}

// StateDamage says what's wrong with a state file: "" if it's fine or missing.
func StateDamage(path string) (string, error) {
	_, d, err := readState(path)
	return d, err
}

// RepairState rewrites a state file with trailing bytes as its first JSON value, or moves an
// unreadable one aside. It returns what it did ("" if nothing was wrong).
func RepairState(path string) (string, error) {
	st, d, err := readState(path)
	switch {
	case err != nil || d == "":
		return "", err
	case d == damageTrailing:
		if err := (&Watcher{StateFile: path}).save(st); err != nil {
			return "", err
		}
		return "repaired " + path + ": dropped " + damageTrailing, nil
	default:
		bad, err := quarantine(path)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("moved %s to %s (%s)", path, bad, d), nil
	}
}

func quarantine(path string) (string, error) {
	bad := path + ".bad-" + strconv.FormatInt(time.Now().Unix(), 10)
	return bad, os.Rename(path, bad)
}

// loadForTick is load for the watcher's own pass: damage is fixed and reported, never fatal.
// Trailing bytes go when the pass saves; an unreadable file is moved aside and the human told.
func (w *Watcher) loadForTick(r *Report) (*state, error) {
	st, d, err := readState(w.StateFile)
	switch {
	case err != nil:
		return nil, err
	case d == damageTrailing:
		r.State = "repaired " + filepath.Base(w.StateFile) + ": dropped " + damageTrailing
	case strings.HasPrefix(d, damageUnreadable):
		bad, err := quarantine(w.StateFile)
		if err != nil {
			return nil, err
		}
		r.State = fmt.Sprintf("moved unreadable %s to %s; starting fresh", filepath.Base(w.StateFile), filepath.Base(bad))
		if w.Store != nil {
			if _, err := w.Store.Send(&mail.Message{From: mail.Watcher, To: []string{mail.Human}, Kind: "status",
				Subject: "The watcher state was unreadable; starting fresh",
				Body: fmt.Sprintf("%s (%s) was moved to %s.\nThe watcher forgot its crash counts, nudges and alerts, "+
					"so some agents may be nudged again. `aw doctor` checks for a second team writing the same state.\n",
					w.StateFile, d, bad)}); err != nil {
				return nil, err
			}
		}
	}
	return st, nil
}

// ErrLocked: another watcher holds the project's lock.
var ErrLocked = errors.New("another aw watch is running for this project")

// Lock is the one-watcher-per-project lock (D132).
type Lock struct{ f *os.File }

// TakeLock takes the lock at path without waiting, recording this pid in it. If another
// process holds it, the error wraps ErrLocked and names that process's pid.
func TakeLock(path string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		holder, _ := os.ReadFile(path)
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w (pid %s holds %s)", ErrLocked, strings.TrimSpace(string(holder)), path)
		}
		return nil, err
	}
	if err := f.Truncate(0); err != nil {
		f.Close()
		return nil, err
	}
	if _, err := f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
		f.Close()
		return nil, err
	}
	return &Lock{f: f}, nil
}

// Unlock releases the lock.
func (l *Lock) Unlock() error {
	if l == nil || l.f == nil {
		return nil
	}
	syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	return l.f.Close()
}
