package runtime

import (
	"strings"
	"testing"
)

// R1 (D69): each agent session gets its own transcript.
func TestSessionFlags(t *testing.T) {
	s := spec()
	s.SessionID = "0b7d4f3a-9c1e-4d2b-8a6f-3e5c7b9d1f20"
	if l := launch(t, "claude-code", s); !strings.Contains(l.Command, " --session-id 0b7d4f3a-9c1e-4d2b-8a6f-3e5c7b9d1f20") {
		t.Fatalf("claude: %s", l.Command)
	}
	p := piSpec()
	p.SessionDir = "/w/my project/.aw/state/builder-1.sessions"
	if l := launch(t, "pi", p); !strings.Contains(l.Command, " --session-dir '/w/my project/.aw/state/builder-1.sessions'") {
		t.Fatalf("pi: %s", l.Command)
	}
	for _, rt := range []string{"claude-code", "pi", "shell"} {
		if l := launch(t, rt, spec()); strings.Contains(l.Command, "--session") {
			t.Fatalf("%s without a session: %s", rt, l.Command)
		}
	}
	s.SessionDir, p.SessionID = "/x", "y"
	if l := launch(t, "claude-code", s); strings.Contains(l.Command, "--session-dir") {
		t.Fatalf("claude takes no session dir: %s", l.Command)
	}
	if l := launch(t, "pi", p); strings.Contains(l.Command, "--session-id") {
		t.Fatalf("pi takes no session id: %s", l.Command)
	}
}
