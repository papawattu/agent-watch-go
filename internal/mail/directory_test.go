package mail

import (
	"strings"
	"testing"
)

func testDirectory() Directory {
	return Directory{Agents: []AgentInfo{
		{Name: "orchestrator", Persona: "orchestrator"},
		{Name: "builder-1", Persona: "builder"},
		{Name: "builder-2", Persona: "builder"},
		{Name: "reviewer", Persona: "reviewer"},
		{Name: "qa", Persona: "qa"},
	}}
}

func resolve(t *testing.T, sender string, addrs ...string) []string {
	t.Helper()
	got, err := testDirectory().Resolve(sender, addrs)
	if err != nil {
		t.Fatalf("Resolve(%v): %v", addrs, err)
	}
	return got
}

// A1
func TestResolveNamesAndHuman(t *testing.T) {
	if got := strings.Join(resolve(t, "qa", "builder-1", "human"), ","); got != "builder-1,human" {
		t.Fatalf("got %s", got)
	}
}

// A2
func TestResolveGroups(t *testing.T) {
	if got := strings.Join(resolve(t, "orchestrator", "@builder"), ","); got != "builder-1,builder-2" {
		t.Fatalf("@builder: got %s", got)
	}
	if got := strings.Join(resolve(t, "qa", "@team"), ","); got != "builder-1,builder-2,orchestrator,reviewer" {
		t.Fatalf("@team: got %s", got)
	}
}

// A3
func TestResolvePersonaAlias(t *testing.T) {
	d := Directory{Agents: []AgentInfo{{Name: "rev-a", Persona: "reviewer"}, {Name: "b1", Persona: "builder"}, {Name: "b2", Persona: "builder"}}}
	got, err := d.Resolve("b1", []string{"reviewer"})
	if err != nil || strings.Join(got, ",") != "rev-a" {
		t.Fatalf("alias: got %v, %v", got, err)
	}
	_, err = d.Resolve("rev-a", []string{"builder"})
	if err == nil || !strings.Contains(err.Error(), "@builder") {
		t.Fatalf("ambiguous persona should suggest @builder, got %v", err)
	}
}

// A4
func TestResolveUnknownAndDedupe(t *testing.T) {
	_, err := testDirectory().Resolve("qa", []string{"nobody"})
	if err == nil || !strings.Contains(err.Error(), "nobody") {
		t.Fatalf("expected unknown-recipient error naming it, got %v", err)
	}
	if got := strings.Join(resolve(t, "orchestrator", "builder-2", "@builder", "builder-2"), ","); got != "builder-1,builder-2" {
		t.Fatalf("dedupe/order: got %s", got)
	}
}
