package names

import "testing"

func TestValid(t *testing.T) {
	for _, ok := range []string{"builder", "builder-1", "qa", "product-owner", "a1"} {
		if err := Valid(ok); err != nil {
			t.Errorf("Valid(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "a/b", ".x", "../x", "human", "team", "watcher", "@team", "Builder", "1abc", "has space",
		"waaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaay-too-long"} {
		if err := Valid(bad); err == nil {
			t.Errorf("Valid(%q) = nil, want error", bad)
		}
	}
}
