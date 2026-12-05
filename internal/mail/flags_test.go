package mail

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// S1 (cycle 12, D41): flags turn on and off; unread comes back; other flags are kept.
func TestSetFlag(t *testing.T) {
	s := newTestStore(t)
	m := send(t, s, "qa", "builder-1", "hi")
	if _, err := s.Read("builder-1", m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetFlag("builder-1", m.ID, 'F', true); err != nil {
		t.Fatal(err)
	}
	e, err := s.SetFlag("builder-1", m.ID, 'S', false)
	if err != nil {
		t.Fatal(err)
	}
	if e.Seen || !e.Flagged {
		t.Fatalf("entry: seen %v flagged %v", e.Seen, e.Flagged)
	}
	if un, _ := s.List("builder-1", true); len(un) != 1 || un[0].Message.ID != m.ID {
		t.Fatalf("unread again: %d", len(un))
	}
	name := filepath.Base(e.Path())
	if !strings.HasSuffix(name, ":2,F") {
		t.Fatalf("file name flags: %s", name)
	}
	if e, _ = s.SetFlag("builder-1", m.ID, 'F', false); e.Flagged || strings.Contains(filepath.Base(e.Path()), "F") {
		t.Fatalf("flag off: %s", e.Path())
	}
	if _, err := s.SetFlag("builder-1", "nope", 'S', true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
}

// S2 (D41): delete moves to trash/; List and Thread no longer see it.
func TestDelete(t *testing.T) {
	s := newTestStore(t)
	m := send(t, s, "qa", "builder-1", "hi")
	e, _ := s.Get("builder-1", m.ID)
	name := filepath.Base(e.Path())
	if err := s.Delete("builder-1", m.ID); err != nil {
		t.Fatal(err)
	}
	if got := files(t, filepath.Join(s.Root, "builder-1", "trash")); len(got) != 1 || got[0] != name {
		t.Fatalf("trash: %v (want %s)", got, name)
	}
	if es, _ := s.List("builder-1", false); len(es) != 0 {
		t.Fatalf("List still shows it: %d", len(es))
	}
	if _, err := s.Thread("builder-1", m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Thread still finds it: %v", err)
	}
	if err := s.Delete("builder-1", m.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}
