// Package names validates identifiers used as agent, persona and mailbox names.
// They become directory names, tmux session names and mail addresses, so the rules are strict.
package names

import (
	"fmt"
	"regexp"
)

var pattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Reserved names have a meaning in mail addressing.
var reserved = map[string]bool{"human": true, "team": true, "all": true, "latest": true, "watcher": true}

// Valid reports whether name may be used for an agent or persona.
func Valid(name string) error {
	if !pattern.MatchString(name) {
		return fmt.Errorf("invalid name %q: use 1-32 lowercase letters, digits or '-', starting with a letter", name)
	}
	if reserved[name] {
		return fmt.Errorf("invalid name %q: reserved", name)
	}
	return nil
}
