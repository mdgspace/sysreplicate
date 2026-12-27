package util

import "testing"

func TestShellQuote(t *testing.T) {
	tests := map[string]string{
		"backup.service":    "'backup.service'",
		"":                  "''",
		"it's":              `'it'\''s'`,
		"a b;rm -rf /":      "'a b;rm -rf /'",
		"$(reboot) `id` \\": "'$(reboot) `id` \\'",
	}
	for in, want := range tests {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}
