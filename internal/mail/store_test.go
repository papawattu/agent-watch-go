package mail

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock returns increasing times one second apart, so ordering is deterministic.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	clk := &fakeClock{t: time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)}
	return &Store{Root: t.TempDir(), Now: clk.Now, MaxHops: 3, Directory: testDirectory()}
}

func send(t *testing.T, s *Store, from, to, subject string) *Message {
	t.Helper()
	m, err := s.Send(&Message{From: from, To: []string{to}, Subject: subject, Body: subject + " body\n"})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return m
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// S1
func TestSendDeliversAtomicallyAndKeepsSentCopy(t *testing.T) {
	s := newTestStore(t)
	send(t, s, "qa", "builder-1", "hi")
	if n := len(files(t, filepath.Join(s.Root, "builder-1", "new"))); n != 1 {
		t.Fatalf("new/ has %d files, want 1", n)
	}
	if n := len(files(t, filepath.Join(s.Root, "builder-1", "tmp"))); n != 0 {
		t.Fatalf("tmp/ has %d files, want 0", n)
	}
	if n := len(files(t, filepath.Join(s.Root, "qa", "sent"))); n != 1 {
		t.Fatalf("sent/ has %d files, want 1", n)
	}
}

// S2
func TestSendAssignsIDAndDate(t *testing.T) {
	s := newTestStore(t)
	m := send(t, s, "qa", "builder-1", "hi")
	if m.ID == "" || m.Date.IsZero() || m.Hops != 0 {
		t.Fatalf("store should assign ID/Date and default hops: %+v", m)
	}
	if _, err := s.Send(&Message{ID: "mine", From: "qa", To: []string{"builder-1"}}); err == nil {
		t.Fatal("caller-supplied ID should be rejected")
	}
}

// S3
func TestConcurrentSends(t *testing.T) {
	s := newTestStore(t)
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.Send(&Message{From: "qa", To: []string{"builder-1"}, Subject: fmt.Sprint(i)})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.List("builder-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 100 {
		t.Fatalf("got %d messages, want 100", len(got))
	}
	ids := map[string]bool{}
	for _, e := range got {
		ids[e.Message.ID] = true
	}
	if len(ids) != 100 {
		t.Fatalf("got %d distinct IDs, want 100", len(ids))
	}
}

// S4 + S5
func TestListOrderingAndRead(t *testing.T) {
	s := newTestStore(t)
	first := send(t, s, "qa", "builder-1", "first")
	send(t, s, "reviewer", "builder-1", "second")

	all, err := s.List("builder-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Message.Subject != "first" || all[1].Message.Subject != "second" || all[0].Seen {
		t.Fatalf("unexpected list: %+v", all)
	}

	e, err := s.Read("builder-1", first.ID)
	if err != nil || !e.Seen || e.Message.Subject != "first" {
		t.Fatalf("Read: %+v %v", e, err)
	}
	if n := len(files(t, filepath.Join(s.Root, "builder-1", "cur"))); n != 1 {
		t.Fatalf("cur/ has %d files, want 1", n)
	}
	if _, err := s.Read("builder-1", first.ID); err != nil {
		t.Fatalf("second Read: %v", err)
	}

	unread, _ := s.List("builder-1", true)
	if len(unread) != 1 || unread[0].Message.Subject != "second" {
		t.Fatalf("unread filter: %+v", unread)
	}
}

// S6 + S10
func TestGetByPrefixAndLatest(t *testing.T) {
	s := newTestStore(t)
	a := send(t, s, "qa", "builder-1", "a")
	b := send(t, s, "qa", "builder-1", "b")

	if e, err := s.Get("builder-1", a.ID[:len(a.ID)-1]); err != nil || e.Message.ID != a.ID {
		t.Fatalf("prefix get: %+v %v", e, err)
	}
	if _, err := s.Get("builder-1", ""); err == nil {
		t.Fatal("empty prefix should be ambiguous")
	}
	if _, err := s.Get("builder-1", "zzzz"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if e, err := s.Get("builder-1", "latest"); err != nil || e.Message.ID != b.ID {
		t.Fatalf("latest: %+v %v", e, err)
	}
}

// S7
func TestReply(t *testing.T) {
	s := newTestStore(t)
	orig := send(t, s, "orchestrator", "builder-1", "Do T-7")
	r, err := s.Reply("builder-1", orig.ID, Message{Body: "on it\n"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Subject != "Re: Do T-7" || r.InReplyTo != orig.ID || r.Hops != 1 ||
		strings.Join(r.To, ",") != "orchestrator" || r.From != "builder-1" {
		t.Fatalf("reply fields: %+v", r)
	}
	r2, err := s.Reply("orchestrator", r.ID, Message{Body: "thanks\n"})
	if err != nil {
		t.Fatal(err)
	}
	if r2.Subject != "Re: Do T-7" || strings.Join(r2.References, ",") != orig.ID+","+r.ID {
		t.Fatalf("second reply: %+v", r2)
	}
	e, _ := s.Get("builder-1", orig.ID)
	if !e.Replied {
		t.Fatal("original should be flagged replied")
	}
}

// S8
func TestReplyOverMaxHopsGoesToHuman(t *testing.T) {
	s := newTestStore(t) // MaxHops 3
	m := send(t, s, "orchestrator", "builder-1", "ping")
	box := []string{"builder-1", "orchestrator"}
	var last *Message
	var err error
	id := m.ID
	for i := 0; i < 4; i++ {
		last, err = s.Reply(box[i%2], id, Message{Body: "pong\n"})
		if err != nil {
			t.Fatal(err)
		}
		id = last.ID
	}
	if last.Hops != 4 || strings.Join(last.To, ",") != "human" || !strings.Contains(last.Body, "max hops") {
		t.Fatalf("4th reply should be rerouted to human: %+v", last)
	}
	if n := len(files(t, filepath.Join(s.Root, "human", "new"))); n != 1 {
		t.Fatalf("human/new has %d, want 1", n)
	}
}

// S9
func TestThread(t *testing.T) {
	s := newTestStore(t)
	root := send(t, s, "orchestrator", "builder-1", "topic")
	send(t, s, "qa", "builder-1", "unrelated")
	r1, err := s.Reply("builder-1", root.ID, Message{Body: "a\n"})
	if err != nil {
		t.Fatal(err)
	}
	r2, err := s.Reply("orchestrator", r1.ID, Message{Body: "b\n"})
	if err != nil {
		t.Fatal(err)
	}

	th, err := s.Thread("builder-1", r2.ID)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range th {
		ids = append(ids, e.Message.ID)
	}
	if strings.Join(ids, ",") != strings.Join([]string{root.ID, r1.ID, r2.ID}, ",") {
		t.Fatalf("thread ids: %v", ids)
	}
}

// S11 (found in cycle 1 refactor): a message sent to yourself lives in inbox and sent/.
func TestThreadWithSelfAddressedMessage(t *testing.T) {
	s := newTestStore(t)
	m := send(t, s, "qa", "qa", "note to self")
	th, err := s.Thread("qa", m.ID)
	if err != nil || len(th) != 1 {
		t.Fatalf("thread of self-mail: %d entries, err %v", len(th), err)
	}
}

// S12 (test-after, cycle 1 coverage review): mailbox names cannot escape Root.
func TestMailboxNamesCannotEscapeRoot(t *testing.T) {
	s := newTestStore(t)
	for _, bad := range []string{"../etc", "a/b", ".hidden", ""} {
		if _, err := s.List(bad, false); err == nil {
			t.Errorf("List(%q) should fail", bad)
		}
		if _, err := s.Send(&Message{From: bad, To: []string{"qa"}}); err == nil {
			t.Errorf("Send from %q should fail", bad)
		}
	}
}
