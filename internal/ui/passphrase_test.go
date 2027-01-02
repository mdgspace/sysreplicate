package ui

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// terminalUse counts how often typing was hidden and shown again.
type terminalUse struct {
	hidden, shown int
}

// actAsTerminal makes stdin count as a terminal for one test. What is "typed"
// still comes from stdin; the returned counts say how often typing was hidden.
func actAsTerminal(t *testing.T) *terminalUse {
	t.Helper()
	use := &terminalUse{}
	saved := hideTyping
	t.Cleanup(func() { hideTyping = saved })
	hideTyping = func(uintptr) (func(), error) {
		use.hidden++
		return func() { use.shown++ }, nil
	}
	return use
}

func TestReadPassphrase(t *testing.T) {
	tests := []struct {
		name     string
		terminal bool
		input    string
		want     string
		wantOK   bool
		wantOut  string
	}{
		{"piped", false, "  secret  \nnext\n", "secret", true, "Passphrase: "},
		{"piped, nothing left", false, "", "", false, "Passphrase: "},
		// On a terminal the Enter key isn't shown, so a new line is printed.
		{"terminal", true, "  secret  \nnext\n", "secret", true, "Passphrase: \n"},
		{"terminal, Ctrl+D", true, "", "", false, "Passphrase: \n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var use *terminalUse
			if tt.terminal {
				use = actAsTerminal(t)
			}
			var got string
			var ok bool
			stdout, _ := runWithIO(t, tt.input, func() {
				got, ok = readPassphrase(bufio.NewScanner(os.Stdin), "Passphrase: ")
			})
			if got != tt.want || ok != tt.wantOK || stdout != tt.wantOut {
				t.Errorf("readPassphrase = (%q, %v) printing %q, want (%q, %v) printing %q", got, ok, stdout, tt.want, tt.wantOK, tt.wantOut)
			}
			if use != nil && (use.hidden != 1 || use.shown != 1) {
				t.Errorf("typing hidden %d and shown %d times, want once each", use.hidden, use.shown)
			}
		})
	}
}

func TestRunKeysBackupHidesPassphrases(t *testing.T) {
	use := actAsTerminal(t)
	stdout, _ := runWithIO(t, "one\ntwo\n", RunKeysBackup)
	if !strings.Contains(stdout, "Passphrases do not match") {
		t.Errorf("stdout = %q, want the mismatch message", stdout)
	}
	if use.hidden != 2 || use.shown != 2 {
		t.Errorf("typing hidden %d and shown %d times, want twice each", use.hidden, use.shown)
	}
}

func TestRunUnifiedBackupHidesPassphrases(t *testing.T) {
	use := actAsTerminal(t)
	saved, savedImmutable := createUnifiedBackup, isImmutableDistro
	t.Cleanup(func() { createUnifiedBackup, isImmutableDistro = saved, savedImmutable })
	isImmutableDistro = func() bool { return false }
	var gotPassphrase string
	createUnifiedBackup = func(_ []string, passphrase string, _ bool) error {
		gotPassphrase = passphrase
		return nil
	}

	// Passphrase, confirmation, then the history and .npmrc answer, which is shown.
	runWithIO(t, "pass\npass\ny\n", RunUnifiedBackup)
	if gotPassphrase != "pass" {
		t.Errorf("backup got passphrase %q, want \"pass\"", gotPassphrase)
	}
	if use.hidden != 2 || use.shown != 2 {
		t.Errorf("typing hidden %d and shown %d times, want twice each", use.hidden, use.shown)
	}
}
