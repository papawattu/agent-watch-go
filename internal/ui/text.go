package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// textView shows text: an agent's pane, a describe, a message or the help.
type textView struct {
	name   string // box title
	crumbS string
	keys   []hint
	lines  []string
	offset int
	pane   string // agent name for a pane view
	follow bool
	bottom bool // show the end of the text (panes)
	load   func(a *App, lines int) (string, error)
	after  func(a *App) tea.Cmd // run after the text arrives (e.g. reload after reading mail)
}

// textMsg carries text loaded for v.
type textMsg struct {
	v    *textView
	text string
	err  error
}

var textKeys = []hint{{"esc", "Back"}, {"j/k", "Scroll"}, {"g/G", "Top/Bottom"}}

func newPane(agent string) *textView {
	return &textView{pane: agent, crumbS: agent, follow: true, bottom: true,
		keys: append([]hint{{"f", "Follow"}}, textKeys...),
		load: func(a *App, lines int) (string, error) { return a.b.Capture(agent, lines) }}
}

func newDescribe(kind, id string) *textView {
	return &textView{name: "Describe(" + kind + "/" + id + ")", crumbS: "describe", keys: textKeys,
		load: func(a *App, _ int) (string, error) { return a.b.Describe(kind, id) }}
}

func newMessage(box, id string) *textView {
	return &textView{name: "Message(" + box + "/" + id + ")", crumbS: "message", keys: textKeys,
		load:  func(a *App, _ int) (string, error) { return a.b.Open(box, id) },
		after: func(a *App) tea.Cmd { return a.load() }}
}

func newHelp(of string, view, global []hint) *textView {
	var lines []string
	add := func(hs []hint) {
		for _, h := range hs {
			lines = append(lines, "  "+fit(keyLabel(h.key), 12)+h.label)
		}
	}
	lines = append(lines, of+":")
	add(view)
	lines = append(lines, "", "Global:")
	add(global)
	return &textView{name: "Help(" + of + ")", crumbS: "help", keys: []hint{{"esc", "Back"}}, lines: lines}
}

func (v *textView) title() string {
	if v.pane != "" {
		state := "following"
		if !v.follow {
			state = "paused"
		}
		return "Pane(" + v.pane + ")[" + state + "]"
	}
	return v.name
}

func (v *textView) crumb() string { return v.crumbS }
func (v *textView) hints() []hint { return v.keys }

// fetch loads the text as a command (off the UI goroutine).
func (v *textView) fetch(a *App) tea.Cmd {
	if v.load == nil {
		return nil
	}
	lines := a.bodyHeight()
	return func() tea.Msg {
		text, err := v.load(a, lines)
		return textMsg{v: v, text: text, err: err}
	}
}

func (v *textView) set(text string, err error) {
	if err != nil {
		text = "error: " + err.Error()
	}
	text = strings.NewReplacer("\r\n", "\n", "\t", "    ").Replace(text)
	text = strings.TrimRight(text, "\n ")
	v.lines = strings.Split(text, "\n")
}

func (v *textView) refresh(a *App) tea.Cmd {
	if v.pane != "" && v.follow {
		return v.fetch(a)
	}
	return nil
}

func (v *textView) handle(a *App, k tea.KeyMsg) (tea.Cmd, bool) {
	switch k.String() {
	case "f":
		if v.pane == "" {
			return nil, false
		}
		v.follow = !v.follow
		if v.follow {
			return v.fetch(a), true
		}
	case "j", "down":
		v.offset++
	case "k", "up":
		v.offset--
	case "g":
		v.offset = 0
	case "G":
		v.offset = len(v.lines)
	default:
		return nil, false
	}
	return nil, true
}

func (v *textView) body(a *App, w, h int) []string {
	if h <= 0 {
		return nil
	}
	maxOff := len(v.lines) - h
	if maxOff < 0 {
		maxOff = 0
	}
	if v.bottom && v.follow {
		v.offset = maxOff
	}
	if v.offset > maxOff {
		v.offset = maxOff
	}
	if v.offset < 0 {
		v.offset = 0
	}
	var out []string
	for i := v.offset; i < len(v.lines) && len(out) < h; i++ {
		out = append(out, clip(v.lines[i], w))
	}
	return out
}
