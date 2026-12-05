package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"

	"github.com/charmbracelet/lipgloss"
	"gopkg.in/yaml.v3"
)

// Skin maps k9s-like colour keys to colours: 0-255 or #rrggbb (D85).
type Skin map[string]string

// skinKeys are the keys a skin may set, and the style each one changes.
var skinKeys = map[string]func(c lipgloss.Color){
	"body":               func(c lipgloss.Color) { styles[""] = styles[""].Foreground(c) },
	"frame.border":       func(c lipgloss.Color) { frameStyle = frameStyle.Foreground(c) },
	"frame.title":        func(c lipgloss.Color) { titleStyle = titleStyle.Foreground(c) },
	"frame.crumbs":       func(c lipgloss.Color) { crumbStyle = crumbStyle.Background(c) },
	"views.table.header": func(c lipgloss.Color) { headerStyle = headerStyle.Foreground(c) },
	"key":                func(c lipgloss.Color) { keyStyle = keyStyle.Foreground(c) },
	"label":              func(c lipgloss.Color) { labelStyle = labelStyle.Foreground(c) },
	"logo":               func(c lipgloss.Color) { logoStyle = logoStyle.Foreground(c) },
	"dialog":             func(c lipgloss.Color) { dialogStyle = dialogStyle.Foreground(c) },
	"flash.ok":           func(c lipgloss.Color) { flashStyle = flashStyle.Foreground(c) },
	"flash.error":        func(c lipgloss.Color) { flashErr = flashErr.Foreground(c) },
	"status.idle":        func(c lipgloss.Color) { styles["idle"] = styles["idle"].Foreground(c) },
	"status.busy":        func(c lipgloss.Color) { styles["busy"] = styles["busy"].Foreground(c) },
	"status.waiting":     func(c lipgloss.Color) { styles["waiting"] = styles["waiting"].Foreground(c) },
	"status.error":       func(c lipgloss.Color) { styles["error"] = styles["error"].Foreground(c) },
	"status.stopped":     func(c lipgloss.Color) { styles["stopped"] = styles["stopped"].Foreground(c) },
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// ParseSkin reads a skin file, refusing unknown keys and colours that aren't 0-255 or #rrggbb.
func ParseSkin(raw []byte) (Skin, error) {
	s := Skin{}
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	var keys []string
	for k := range s {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if skinKeys[k] == nil {
			return nil, fmt.Errorf("unknown skin key %q", k)
		}
		v := s[k]
		if n, err := strconv.Atoi(v); (err != nil || n < 0 || n > 255) && !hexColour.MatchString(v) {
			return nil, fmt.Errorf("%s: colour %q must be 0-255 or #rrggbb", k, v)
		}
	}
	return s, nil
}

// LoadSkin reads <projectHome>/skin.yaml, else <userConfig>/aw/skin.yaml; neither gives an empty
// skin (the built-in defaults).
func LoadSkin(projectHome, userConfig string) (Skin, error) {
	paths := []string{filepath.Join(projectHome, "skin.yaml")}
	if userConfig != "" {
		paths = append(paths, filepath.Join(userConfig, "aw", "skin.yaml"))
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s, err := ParseSkin(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		return s, nil
	}
	return Skin{}, nil
}

// ApplySkin sets the TUI's styles from s and returns a function that puts them back.
func ApplySkin(s Skin) func() {
	saved := map[string]lipgloss.Style{}
	for k, v := range styles {
		saved[k] = v
	}
	frame, title, crumb, header, key, label, logo, dialog, ok, bad :=
		frameStyle, titleStyle, crumbStyle, headerStyle, keyStyle, labelStyle, logoStyle, dialogStyle, flashStyle, flashErr
	for k, v := range s {
		if f := skinKeys[k]; f != nil {
			f(lipgloss.Color(v))
		}
	}
	return func() {
		styles = saved
		frameStyle, titleStyle, crumbStyle, headerStyle, keyStyle, labelStyle, logoStyle, dialogStyle, flashStyle, flashErr =
			frame, title, crumb, header, key, label, logo, dialog, ok, bad
	}
}

// ValidView reports whether name is a view command (for [ui] default_view).
func ValidView(name string) bool {
	if name == "quit" {
		return false
	}
	for _, c := range commands {
		if c == name {
			return true
		}
	}
	return false
}

// Current is the title of the view on top (for tests and the CLI).
func (a *App) Current() string { return a.top().title() }
