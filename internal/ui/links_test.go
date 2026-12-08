package ui

import (
	"testing"
)

func TestOpenURLCommand(t *testing.T) {
	// Linux test host: the opener is xdg-open.
	cmd, err := openURLCommand("https://github.com/shivrajtode")
	if err != nil {
		t.Fatalf("openURLCommand: %v", err)
	}
	if cmd.Args[0] != "xdg-open" {
		t.Errorf("opener = %q, want xdg-open", cmd.Args[0])
	}
	if len(cmd.Args) != 2 || cmd.Args[1] != "https://github.com/shivrajtode" {
		t.Errorf("args = %v, want [xdg-open <url>]", cmd.Args)
	}
	for _, u := range []string{"file:///etc/passwd", "javascript:alert(1)", "", "ftp://example.com/x"} {
		if _, err := openURLCommand(u); err == nil {
			t.Errorf("openURLCommand(%q) accepted a non-http(s) URL", u)
		}
	}
}

func TestCredits(t *testing.T) {
	if len(Credits) == 0 {
		t.Fatal("no credits")
	}
	seen := map[string]bool{}
	for _, c := range Credits {
		if c.Label == "" || c.Text == "" {
			t.Errorf("credit with empty label/text: %+v", c)
		}
		if seen[c.Label] {
			t.Errorf("duplicate credit label %q", c.Label)
		}
		seen[c.Label] = true
		if c.URL != "" && c.URL != c.Text {
			t.Errorf("credit %q: URL %q differs from shown text %q", c.Label, c.URL, c.Text)
		}
	}
}
