package fsutil

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// F1: content, perm, no temp files left, and concurrent writers never mix their bytes.
func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "f.json")
	if err := WriteAtomic(p, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "hello" {
		t.Fatalf("content = %q", b)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %v, want 0600", fi.Mode().Perm())
	}

	long := bytes.Repeat([]byte("L"), 4096)
	short := []byte("S")
	if err := WriteAtomic(p, long, 0o644); err != nil { // readers below accept only long or short
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, content := range [][]byte{long, short} {
		wg.Add(1)
		go func(c []byte) {
			defer wg.Done()
			for range 500 {
				if err := WriteAtomic(p, c, 0o644); err != nil {
					errs <- err
					return
				}
			}
		}(content)
	}
	stop := make(chan struct{})
	bad := make(chan string, 1)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			b, err := os.ReadFile(p)
			if err == nil && !bytes.Equal(b, long) && !bytes.Equal(b, short) {
				select {
				case bad <- string(b[:min(len(b), 20)]):
				default:
				}
			}
		}
	}()
	wg.Wait()
	close(stop)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent write: %v", err)
	}
	select {
	case s := <-bad:
		t.Fatalf("a reader saw mixed content starting %q", s)
	default:
	}
	ents, err := os.ReadDir(filepath.Dir(p))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	if len(names) != 1 || names[0] != "f.json" {
		t.Fatalf("dir holds %s, want only f.json", strings.Join(names, ", "))
	}
}
