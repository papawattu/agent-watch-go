package mail

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent-watch/internal/names"
)

// ErrNotFound is returned when no message matches an ID.
var ErrNotFound = errors.New("message not found")

// Store is a set of Maildir-style mailboxes under Root:
//
//	<Root>/<mailbox>/{tmp,new,cur,sent}/<unixnano>.<id>[:2,<flags>]
type Store struct {
	Root      string
	Now       func() time.Time // defaults to time.Now
	MaxHops   int              // 0 = unlimited; replies past it go to human
	Directory Directory
}

// Entry is a stored message plus its Maildir state.
type Entry struct {
	Message *Message
	Seen    bool
	Replied bool
	Flagged bool
	path    string
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func newID() (string, error) {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func validBox(box string) error {
	if box == Human {
		return nil
	}
	return names.Valid(box)
}

// Send resolves recipients, assigns ID and Date, and delivers the message.
// The returned message is what was delivered.
func (s *Store) Send(in *Message) (*Message, error) {
	if in.ID != "" {
		return nil, fmt.Errorf("message ID is assigned by the store")
	}
	if err := validBox(in.From); err != nil {
		return nil, fmt.Errorf("from: %w", err)
	}
	m := *in
	var err error
	if m.To, err = s.Directory.Resolve(m.From, m.To); err != nil {
		return nil, err
	}
	if len(m.Cc) > 0 {
		if m.Cc, err = s.Directory.Resolve(m.From, m.Cc); err != nil {
			return nil, err
		}
	}
	if s.MaxHops > 0 && m.Hops > s.MaxHops {
		m.Body = fmt.Sprintf("[aw] rerouted to human: max hops (%d) exceeded. Original recipients: %s\n\n%s",
			s.MaxHops, strings.Join(append(m.To, m.Cc...), ", "), m.Body)
		m.To, m.Cc = []string{Human}, nil
	}
	if m.ID, err = newID(); err != nil {
		return nil, err
	}
	m.Date = s.now()
	raw, err := m.Format()
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("%d.%s", m.Date.UnixNano(), m.ID)
	for _, box := range append(append([]string{}, m.To...), m.Cc...) {
		if err := s.deliver(box, "new", name, raw); err != nil {
			return nil, err
		}
	}
	if err := s.deliver(m.From, "sent", name, raw); err != nil {
		return nil, err
	}
	return &m, nil
}

// deliver writes to tmp/, fsyncs, then renames into dir/ so readers never see partial files.
func (s *Store) deliver(box, dir, name string, raw []byte) error {
	if err := validBox(box); err != nil {
		return err
	}
	for _, d := range []string{"tmp", "new", "cur", "sent"} {
		if err := os.MkdirAll(filepath.Join(s.Root, box, d), 0o755); err != nil {
			return err
		}
	}
	tmp := filepath.Join(s.Root, box, "tmp", name+"."+dir)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, filepath.Join(s.Root, box, dir, name))
}

// List returns the inbox (new + cur) of box, oldest first.
func (s *Store) List(box string, unreadOnly bool) ([]Entry, error) {
	es, err := s.scan(box, "new", "cur")
	if err != nil || !unreadOnly {
		return es, err
	}
	out := es[:0]
	for _, e := range es {
		if !e.Seen {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Store) scan(box string, dirs ...string) ([]Entry, error) {
	if err := validBox(box); err != nil {
		return nil, err
	}
	var out []Entry
	for _, d := range dirs {
		dir := filepath.Join(s.Root, box, d)
		ents, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, de := range ents {
			p := filepath.Join(dir, de.Name())
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			m, err := Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", p, err)
			}
			flags := ""
			if _, f, ok := strings.Cut(de.Name(), ":2,"); ok {
				flags = f
			}
			out = append(out, Entry{Message: m, path: p,
				Seen:    strings.Contains(flags, "S"),
				Replied: strings.Contains(flags, "R"),
				Flagged: strings.Contains(flags, "F"),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Message, out[j].Message
		if !a.Date.Equal(b.Date) {
			return a.Date.Before(b.Date)
		}
		return a.ID < b.ID
	})
	return out, nil
}

// Get finds an inbox message by unique ID prefix, or "latest".
func (s *Store) Get(box, ref string) (Entry, error) {
	es, err := s.List(box, false)
	if err != nil {
		return Entry{}, err
	}
	return pick(es, ref)
}

func pick(es []Entry, ref string) (Entry, error) {
	if ref == "latest" {
		if len(es) == 0 {
			return Entry{}, ErrNotFound
		}
		return es[len(es)-1], nil
	}
	if ref == "" {
		return Entry{}, fmt.Errorf("empty message id")
	}
	var found []Entry
	for _, e := range es {
		// The same message can appear twice (inbox + sent when mailing yourself).
		if strings.HasPrefix(e.Message.ID, ref) && (len(found) == 0 || found[0].Message.ID != e.Message.ID) {
			found = append(found, e)
		}
	}
	switch len(found) {
	case 0:
		return Entry{}, ErrNotFound
	case 1:
		return found[0], nil
	default:
		return Entry{}, fmt.Errorf("id %q is ambiguous (%d matches)", ref, len(found))
	}
}

// Read returns the message and marks it seen (moving it to cur/).
func (s *Store) Read(box, ref string) (Entry, error) {
	e, err := s.Get(box, ref)
	if err != nil {
		return e, err
	}
	return s.addFlag(e, 'S')
}

func (s *Store) addFlag(e Entry, flag byte) (Entry, error) {
	dir, name := filepath.Split(e.path)
	base, flags, _ := strings.Cut(name, ":2,")
	if !strings.ContainsRune(flags, rune(flag)) {
		b := []byte(flags + string(flag))
		sort.Slice(b, func(i, j int) bool { return b[i] < b[j] })
		flags = string(b)
	}
	newPath := filepath.Join(filepath.Dir(filepath.Clean(dir)), "cur", base+":2,"+flags)
	if newPath != e.path {
		if err := os.Rename(e.path, newPath); err != nil {
			return e, err
		}
		e.path = newPath
	}
	e.Seen = e.Seen || flag == 'S'
	e.Replied = e.Replied || flag == 'R'
	e.Flagged = e.Flagged || flag == 'F'
	return e, nil
}

// Reply answers an inbox message of box, sending it back to the original sender.
// From r it uses Body, Kind and Priority; threading fields are filled in by the store.
func (s *Store) Reply(box, ref string, r Message) (*Message, error) {
	e, err := s.Get(box, ref)
	if err != nil {
		return nil, err
	}
	orig := e.Message
	sent, err := s.Send(&Message{
		From:       box,
		To:         []string{orig.From},
		Subject:    "Re: " + strings.TrimPrefix(orig.Subject, "Re: "),
		InReplyTo:  orig.ID,
		References: append(append([]string{}, orig.References...), orig.ID),
		Hops:       orig.Hops + 1,
		Task:       orig.Task,
		Kind:       r.Kind,
		Priority:   r.Priority,
		Body:       r.Body,
	})
	if err != nil {
		return nil, err
	}
	if _, err := s.addFlag(e, 'R'); err != nil {
		return nil, err
	}
	return sent, nil
}

// Thread returns every message in box (inbox and sent) in the same conversation as ref.
func (s *Store) Thread(box, ref string) ([]Entry, error) {
	all, err := s.scan(box, "new", "cur", "sent")
	if err != nil {
		return nil, err
	}
	e, err := pick(all, ref)
	if err != nil {
		return nil, err
	}
	root := e.Message.ID
	if len(e.Message.References) > 0 {
		root = e.Message.References[0]
	}
	seen := map[string]bool{}
	var out []Entry
	for _, x := range all {
		m := x.Message
		inThread := m.ID == root || (len(m.References) > 0 && m.References[0] == root)
		if inThread && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, x)
		}
	}
	return out, nil
}
