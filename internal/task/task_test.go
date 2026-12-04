package task

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// newBoard uses a clock that advances 1s per call (rule 20).
func newBoard(t *testing.T) *Board {
	t.Helper()
	var mu sync.Mutex
	clk := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	return &Board{Dir: filepath.Join(t.TempDir(), "tasks"), Now: func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		clk = clk.Add(time.Second)
		return clk
	}}
}

func mustNew(t *testing.T, b *Board, title string) *Task {
	t.Helper()
	k, err := b.New("orchestrator", Task{Title: title, Body: "do it\n"})
	if err != nil {
		t.Fatalf("New(%q): %v", title, err)
	}
	return k
}

func wantErr(t *testing.T, err error, mentions ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error mentioning %q, got nil", mentions)
	}
	for _, m := range mentions {
		if !strings.Contains(err.Error(), m) {
			t.Fatalf("error %q does not mention %q", err, m)
		}
	}
}

func deliverOK() error { return nil }

// mail applies a kind through OnMail and fails the test if refused.
func mail(t *testing.T, b *Board, by, id, kind string) {
	t.Helper()
	if err := b.OnMail(by, id, kind, "", deliverOK); err != nil {
		t.Fatalf("%s sends %s about %s: %v", by, kind, id, err)
	}
}

func state(t *testing.T, b *Board, id string) string {
	t.Helper()
	k, err := b.Get(id)
	if err != nil {
		t.Fatalf("Get(%s): %v", id, err)
	}
	return k.State
}

// Round trip: New then Get returns the same fields, and the file is frontmatter + body.
func TestNewAndGet(t *testing.T) {
	b := newBoard(t)
	k, err := b.New("orchestrator", Task{Title: "Login form", Spec: "docs/login.md", Body: "Acceptance: it logs in\n"})
	if err != nil {
		t.Fatal(err)
	}
	if k.ID != "T-1" || k.State != New || k.Type != "task" || k.Created.IsZero() || len(k.History) != 1 {
		t.Fatalf("new task: %+v", k)
	}
	if k.History[0].By != "orchestrator" || k.History[0].To != New {
		t.Fatalf("history: %+v", k.History)
	}
	got, err := b.Get("T-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Login form" || got.Spec != "docs/login.md" || got.Body != "Acceptance: it logs in\n" || !got.Created.Equal(k.Created) {
		t.Fatalf("round trip: %+v", got)
	}
	raw, _ := os.ReadFile(filepath.Join(b.Dir, "T-1.md"))
	if !strings.HasPrefix(string(raw), "---\n") || !strings.Contains(string(raw), "state: new") || !strings.HasSuffix(string(raw), "Acceptance: it logs in\n") {
		t.Fatalf("file:\n%s", raw)
	}
	if _, err := b.Get("T-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing: %v", err)
	}
}

// K0
func TestConcurrentNewGivesUniqueIDs(t *testing.T) {
	b := newBoard(t)
	var wg sync.WaitGroup
	ids := make(chan string, 20)
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			k, err := b.New("orchestrator", Task{Title: fmt.Sprintf("task %d", i)})
			if err != nil {
				errs <- err
				return
			}
			ids <- k.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate %s", id)
		}
		seen[id] = true
	}
	for i := 1; i <= 20; i++ {
		if !seen[fmt.Sprintf("T-%d", i)] {
			t.Fatalf("missing T-%d (got %v)", i, seen)
		}
	}
	all, err := b.List()
	if err != nil || len(all) != 20 || all[0].ID != "T-1" || all[1].ID != "T-2" || all[19].ID != "T-20" {
		t.Fatalf("List: %d tasks, err %v", len(all), err)
	}
}

// K1: the transition table, every (state × transition kind) pair.
func TestTransitionTable(t *testing.T) {
	open := []string{New, Assigned, InProgress, InReview, ChangesRequested, Approved, InQA, QAPassed, QAFailed}
	table := map[string]struct {
		from []string
		to   string
	}{
		"review-request":    {[]string{Assigned, InProgress, ChangesRequested}, InReview},
		"changes-requested": {[]string{InReview}, ChangesRequested},
		"approved":          {[]string{InReview}, Approved},
		"merged":            {[]string{Approved}, InQA},
		"qa-passed":         {[]string{InQA}, QAPassed},
		"qa-failed":         {[]string{InQA}, QAFailed},
		"accepted":          {[]string{QAPassed}, Accepted},
		"rejected":          {[]string{QAPassed}, Rejected},
		"blocked":           {open, Blocked},
	}
	for kind, row := range table {
		allowed := map[string]bool{}
		for _, s := range row.from {
			allowed[s] = true
		}
		for _, s := range States {
			to, moves, err := Next(s, kind)
			if allowed[s] {
				if err != nil || !moves || to != row.to {
					t.Errorf("%s in %s: want → %s, got %q moves=%v err=%v", kind, s, row.to, to, moves, err)
				}
				continue
			}
			if err == nil {
				t.Errorf("%s in %s: want refusal, got → %q", kind, s, to)
				continue
			}
			if !strings.Contains(err.Error(), kind) || !strings.Contains(err.Error(), s) {
				t.Errorf("%s in %s: error should name kind and state: %v", kind, s, err)
			}
			if s != Accepted && s != Rejected && s != Closed && !strings.Contains(err.Error(), row.from[0]) {
				t.Errorf("%s in %s: error should say where it is allowed from: %v", kind, s, err)
			}
		}
	}
	// Kinds that don't move a task are fine in any state, terminal ones included.
	for _, kind := range []string{"", "question", "answer", "status", "done", "task", "bug", "request", "spec", "design"} {
		for _, s := range States {
			to, moves, err := Next(s, kind)
			if err != nil || moves || to != s {
				t.Errorf("%q in %s: want no change, got %q moves=%v err=%v", kind, s, to, moves, err)
			}
		}
	}
	// Terminal states say so.
	_, _, err := Next(Accepted, "review-request")
	wantErr(t, err, "accepted", "finished")
}

// K5
func TestHostileIDsAndTitles(t *testing.T) {
	for _, id := range []string{"", "t-1", "T-0", "T-01", "T-1/../x", "../T-1", "T-", "T-1 ", "T-1\n", "T-1234567890"} {
		if err := ValidID(id); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q", id)) {
			t.Errorf("ValidID(%q) = %v, want error quoting the id", id, err)
		}
	}
	for _, id := range []string{"T-1", "T-42", "T-999999999"} {
		if err := ValidID(id); err != nil {
			t.Errorf("ValidID(%q) = %v", id, err)
		}
	}
	for _, title := range []string{"", "   ", "two\nlines", "cr\rhere", strings.Repeat("é", 121)} {
		if err := ValidTitle(title); err == nil || !strings.Contains(err.Error(), "title") {
			t.Errorf("ValidTitle(%q) = %v", title, err)
		}
	}
	if err := ValidTitle(strings.Repeat("é", 120)); err != nil {
		t.Errorf("120 runes should be fine: %v", err)
	}
	b := newBoard(t)
	_, err := b.New("orchestrator", Task{Title: "a\nb"})
	wantErr(t, err, "title")
	_, err = b.Get("../T-1")
	wantErr(t, err, `"../T-1"`)
	err = b.OnMail("builder-1", "T-1/../x", "question", "", deliverOK)
	wantErr(t, err, `"T-1/../x"`)
	if ents, _ := os.ReadDir(b.Dir); len(ents) > 2 { // at most .lock and .next
		t.Fatalf("hostile calls wrote files: %v", ents)
	}
}

// K6 (board side): OnMail moves the task only if delivery succeeds, and refuses before delivering.
func TestOnMailOrdering(t *testing.T) {
	b := newBoard(t)
	k := mustNew(t, b, "x")
	if _, err := b.Assign("orchestrator", k.ID, "builder-1", "reviewer"); err != nil {
		t.Fatal(err)
	}

	delivered := false
	err := b.OnMail("reviewer", k.ID, "approved", "", func() error { delivered = true; return nil })
	wantErr(t, err, "approved", Assigned)
	if delivered {
		t.Fatal("a refused message must not be delivered")
	}

	err = b.OnMail("builder-1", k.ID, "review-request", "", func() error { return errors.New("disk full") })
	wantErr(t, err, "disk full")
	if s := state(t, b, k.ID); s != Assigned {
		t.Fatalf("failed delivery changed state to %s", s)
	}

	err = b.OnMail("builder-1", "T-9", "question", "", func() error { delivered = true; return nil })
	if !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "T-9") || delivered {
		t.Fatalf("missing task: err=%v delivered=%v", err, delivered)
	}

	mail(t, b, "builder-1", k.ID, "review-request")
	got, _ := b.Get(k.ID)
	last := got.History[len(got.History)-1]
	if got.State != InReview || last.By != "builder-1" || last.From != Assigned || last.To != InReview || !strings.Contains(last.Note, "review-request") {
		t.Fatalf("after review-request: state %s, last event %+v", got.State, last)
	}
	// A kind that doesn't move the task still needs it to exist, and adds no history.
	mail(t, b, "reviewer", k.ID, "question")
	if again, _ := b.Get(k.ID); len(again.History) != len(got.History) {
		t.Fatal("a non-moving kind added history")
	}
}

func TestAssignStartBlockClose(t *testing.T) {
	b := newBoard(t)
	k := mustNew(t, b, "x")

	_, err := b.Start("builder-1", k.ID)
	wantErr(t, err, "new") // can't start before assignment

	got, err := b.Assign("orchestrator", k.ID, "builder-1", "reviewer")
	if err != nil || got.State != Assigned || got.Owner != "builder-1" || got.Reviewer != "reviewer" {
		t.Fatalf("assign: %+v %v", got, err)
	}
	_, err = b.Start("builder-2", k.ID)
	wantErr(t, err, "builder-1", "owner")
	if got, err = b.Start("builder-1", k.ID); err != nil || got.State != InProgress {
		t.Fatalf("start: %+v %v", got, err)
	}

	// Reassigning an in-progress task keeps its state and the reviewer.
	if got, err = b.Assign("orchestrator", k.ID, "builder-2", ""); err != nil || got.State != InProgress || got.Owner != "builder-2" || got.Reviewer != "reviewer" {
		t.Fatalf("reassign: %+v %v", got, err)
	}

	if got, err = b.Block("builder-2", k.ID, "waiting for API key"); err != nil || got.State != Blocked || got.BlockedFrom != InProgress {
		t.Fatalf("block: %+v %v", got, err)
	}
	_, err = b.Block("builder-2", k.ID, "again")
	wantErr(t, err, "blocked")
	if got, err = b.Unblock("orchestrator", k.ID); err != nil || got.State != InProgress || got.BlockedFrom != "" {
		t.Fatalf("unblock: %+v %v", got, err)
	}
	_, err = b.Unblock("orchestrator", k.ID)
	wantErr(t, err, "not blocked")

	if got, err = b.Close("orchestrator", k.ID, "duplicate of T-2"); err != nil || got.State != Closed {
		t.Fatalf("close: %+v %v", got, err)
	}
	if !strings.Contains(got.History[len(got.History)-1].Note, "duplicate of T-2") {
		t.Fatalf("close note lost: %+v", got.History)
	}
	_, err = b.Close("orchestrator", k.ID, "")
	wantErr(t, err, "closed")
	_, err = b.Assign("orchestrator", k.ID, "builder-1", "")
	wantErr(t, err, "closed")
}

// K3: a task that fails QA returns to in-qa once all its bugs are resolved.
func TestBugLifecycle(t *testing.T) {
	b := newBoard(t)
	parent := mustNew(t, b, "feature")
	id := parent.ID
	b.Assign("orchestrator", id, "builder-1", "reviewer")
	for _, k := range []string{"review-request", "approved", "merged"} {
		mail(t, b, "x", id, k)
	}
	if s := state(t, b, id); s != InQA {
		t.Fatalf("want in-qa, got %s", s)
	}

	bug1, err := b.Report("qa", id, Task{Title: "crash on empty input", Body: "steps\n"})
	if err != nil || bug1.Type != "bug" || bug1.Parent != id || bug1.State != New {
		t.Fatalf("report: %+v %v", bug1, err)
	}
	bug2, _ := b.Report("qa", id, Task{Title: "typo"})
	if p, _ := b.Get(id); len(p.Bugs) != 2 || p.Bugs[0] != bug1.ID || p.Bugs[1] != bug2.ID {
		t.Fatalf("parent bugs: %v", p.Bugs)
	}
	_, err = b.Report("qa", "T-99", Task{Title: "x"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("report for missing parent: %v", err)
	}

	mail(t, b, "qa", id, "qa-failed")

	// bug1 goes all the way to merged; the parent waits for bug2.
	b.Assign("orchestrator", bug1.ID, "builder-2", "reviewer")
	for _, k := range []string{"review-request", "approved", "merged"} {
		mail(t, b, "x", bug1.ID, k)
	}
	if s := state(t, b, id); s != QAFailed {
		t.Fatalf("parent moved before all bugs were resolved: %s", s)
	}
	// Closing bug2 resolves it too.
	if _, err := b.Close("orchestrator", bug2.ID, "won't fix"); err != nil {
		t.Fatal(err)
	}
	p, _ := b.Get(id)
	last := p.History[len(p.History)-1]
	if p.State != InQA || last.From != QAFailed || !strings.Contains(last.Note, bug2.ID) {
		t.Fatalf("parent should return to in-qa: %s, %+v", p.State, last)
	}

	mail(t, b, "qa", id, "qa-passed")
	mail(t, b, "product-owner", id, "accepted")
	if s := state(t, b, id); s != Accepted {
		t.Fatalf("want accepted, got %s", s)
	}
}

// A bug resolved while its parent is still in-qa (not yet failed) leaves the parent alone.
func TestBugResolvedBeforeParentFails(t *testing.T) {
	b := newBoard(t)
	p := mustNew(t, b, "feature")
	b.Assign("o", p.ID, "builder-1", "")
	for _, k := range []string{"review-request", "approved", "merged"} {
		mail(t, b, "x", p.ID, k)
	}
	bug, _ := b.Report("qa", p.ID, Task{Title: "bug"})
	b.Close("o", bug.ID, "")
	if s := state(t, b, p.ID); s != InQA {
		t.Fatalf("parent: %s", s)
	}
	// Failing QA with every bug already resolved doesn't bounce back on its own.
	mail(t, b, "qa", p.ID, "qa-failed")
	if s := state(t, b, p.ID); s != QAFailed {
		t.Fatalf("parent: %s", s)
	}
}

// K4: commands and mail on one task at once never corrupt it or lose a history entry.
func TestConcurrentUpdates(t *testing.T) {
	b := newBoard(t)
	k := mustNew(t, b, "x")
	b.Assign("o", k.ID, "builder-1", "")
	b.Start("builder-1", k.ID)
	before, _ := b.Get(k.ID)

	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			switch i % 3 {
			case 0:
				err = b.OnMail("builder-1", k.ID, "review-request", "", deliverOK)
			case 1:
				err = b.OnMail("reviewer", k.ID, "changes-requested", "", deliverOK)
			default:
				_, err = b.Assign("o", k.ID, fmt.Sprintf("builder-%d", i), "")
			}
			if err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	after, err := b.Get(k.ID)
	if err != nil {
		t.Fatalf("task corrupted: %v", err)
	}
	if got := len(after.History) - len(before.History); got != ok {
		t.Fatalf("%d successful changes but %d new history entries", ok, got)
	}
	if after.State != InReview && after.State != ChangesRequested {
		t.Fatalf("final state %s", after.State)
	}
}

// K9: leftovers from crashes don't break anything, and IDs are never reused.
func TestLeftovers(t *testing.T) {
	b := newBoard(t)
	mustNew(t, b, "one")
	mustNew(t, b, "two")
	mustNew(t, b, "three")
	os.WriteFile(filepath.Join(b.Dir, "T-3.md.tmp"), []byte("half a fi"), 0o644)
	os.WriteFile(filepath.Join(b.Dir, ".lock"), []byte("stale"), 0o644)
	os.WriteFile(filepath.Join(b.Dir, "notes.txt"), []byte("hi"), 0o644)
	os.Remove(filepath.Join(b.Dir, "T-3.md"))

	all, err := b.List()
	if err != nil || len(all) != 2 {
		t.Fatalf("List with leftovers: %d %v", len(all), err)
	}
	k := mustNew(t, b, "four")
	if k.ID != "T-4" {
		t.Fatalf("ID reused after delete: %s", k.ID)
	}

	// Losing the counter file still never reuses an existing ID.
	os.Remove(filepath.Join(b.Dir, ".next"))
	if k := mustNew(t, b, "five"); k.ID != "T-5" {
		t.Fatalf("without counter: %s", k.ID)
	}

	for raw, why := range map[string]string{
		"---\nstate: [unclosed\n---\n": "",
		"no frontmatter\n":             "missing frontmatter",
		"---\nid: T-2\nstate: new\n":   "unterminated",
		"---\ntitle: x\n---\n":         "id and state",
	} {
		os.WriteFile(filepath.Join(b.Dir, "T-2.md"), []byte(raw), 0o644)
		_, err = b.List()
		wantErr(t, err, "T-2.md", why)
		_, err = b.Get("T-2")
		wantErr(t, err, "T-2.md", why)
	}
	_, err = b.Report("qa", "T-1", Task{Title: "two\nlines"})
	wantErr(t, err, "title")
}

func TestListOrder(t *testing.T) {
	b := newBoard(t)
	for i := 0; i < 11; i++ {
		mustNew(t, b, fmt.Sprintf("t%d", i))
	}
	all, _ := b.List()
	var ids []string
	for _, k := range all {
		ids = append(ids, k.ID)
	}
	if !sort.SliceIsSorted(all, func(i, j int) bool {
		return len(all[i].ID) < len(all[j].ID) || (len(all[i].ID) == len(all[j].ID) && all[i].ID < all[j].ID)
	}) || ids[10] != "T-11" {
		t.Fatalf("order: %v", ids)
	}
}
