package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// D93: ":" lists the commands with what each shows, narrowing as you type.
func TestCommandSuggestions(t *testing.T) {
	h := newH(t, 120, 40)
	h.keys(":")
	h.has("Commands", "personas", "persona definitions", "usage", "token use", "quit")
	// every command is offered with a description
	for _, c := range commands {
		if cmdHelp[c] == "" {
			t.Errorf("%s has no description", c)
		}
	}
	h.keys("p")
	h.has("personas", "plans")
	h.lacks("token use", "the task board") // usage and tasks no longer match
	h.key(tea.KeyDown)
	h.has("▸ plans")
	h.key(tea.KeyEnter) // "p" isn't a command: run the highlighted one
	h.has("Plans(")
	h.lacks("Commands")

	h.keys(":t")
	h.key(tea.KeyDown) // t is the tasks alias, but team was chosen
	h.key(tea.KeyEnter)
	h.has("Team(")

	h.keys(":p")
	h.key(tea.KeyDown)
	h.keys("l") // typing resets the choice: pl matches plans only
	h.has("▸ plans")
	h.key(tea.KeyEsc)

	h.keys(":p")
	h.key(tea.KeyTab) // nothing common to add: the highlighted one
	if got := string(h.a.input); got != "personas" {
		t.Fatalf(":p + tab = %q", got)
	}
	h.key(tea.KeyEsc)

	h.keys(":us") // an alias runs as typed even though it highlights nothing else
	h.key(tea.KeyEnter)
	h.has("Usage(")

	h.keys(":mail ")
	h.has("human", "builder-1", "reviewer")
	h.lacks("persona definitions")
	h.keys("rev")
	h.key(tea.KeyEnter)
	h.has("Mail(reviewer)")

	h.keys(":zz")
	h.lacks("Commands")
	h.key(tea.KeyEnter)
	h.has(`unknown command "zz"`)

	h.keys(":") // enter on an empty line with nothing chosen does nothing
	h.key(tea.KeyEnter)
	h.has("Mail(reviewer)")
}

// The list fits a short screen, keeping the highlighted entry in view.
func TestCommandSuggestionsScroll(t *testing.T) {
	h := newH(t, 100, 14)
	h.keys(":")
	for range commands {
		h.key(tea.KeyDown)
	}
	h.has("▸ quit")
	if n := strings.Count(h.view(), "\n") + 1; n > 14 {
		t.Fatalf("view is %d lines", n)
	}
	h.key(tea.KeyUp)
	h.has("▸ " + commands[len(commands)-2])
}

// A burst of keys (tmux send-keys, a paste, a fast typist over ssh) arrives as one KeyRunes
// message; in normal mode each rune is a key.
func TestKeyBurst(t *testing.T) {
	h := newH(t, 120, 30)
	h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":tasks")})
	h.key(tea.KeyEnter)
	h.has("Tasks(all)")
	h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/Sign")})
	h.key(tea.KeyEnter)
	if got := h.rowKeys(); got != "T-2" {
		t.Fatalf("filter from a burst: %s", got)
	}
}
