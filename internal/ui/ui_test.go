package ui

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// runWithIO runs fn with stdin reading input, and returns what fn printed to
// stdout and stderr. fn must not call t methods, since output is redirected.
func runWithIO(t *testing.T, input string, fn func()) (string, string) {
	t.Helper()
	dir := t.TempDir()
	inPath := filepath.Join(dir, "stdin")
	testutil.WriteFile(t, inPath, input, 0o600)

	stdin, err := os.Open(inPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close() }()
	stdout, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatal(err)
	}

	savedIn, savedOut, savedErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr
	func() {
		defer func() { os.Stdin, os.Stdout, os.Stderr = savedIn, savedOut, savedErr }()
		fn()
	}()

	for _, f := range []*os.File{stdout, stderr} {
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return testutil.ReadFile(t, stdout.Name()), testutil.ReadFile(t, stderr.Name())
}

// chooseMenuItem makes the menu return choice and err for one test, and
// records the items it was shown.
func chooseMenuItem(t *testing.T, choice int, err error) *[]string {
	t.Helper()
	var shown []string
	saved := showOptions
	showOptions = func(items []string) (int, error) {
		shown = items
		return choice, err
	}
	t.Cleanup(func() { showOptions = saved })
	return &shown
}

func TestRunShowsMenuOnLinux(t *testing.T) {
	shown := chooseMenuItem(t, 2, nil)
	stdout, _ := runWithIO(t, "", Run)

	if !strings.Contains(stdout, "Detected OS Type: LINUX") {
		t.Errorf("stdout = %q, want the detected OS", stdout)
	}
	// The order matters: choice N runs the Nth entry of the map in showMenu.
	want := []string{
		"Create Complete System Backup (Recommended)",
		"Restore System from Backup",
		"Generate package replication files only",
		"Backup SSH/GPG keys only",
		"Backup dotfiles only",
	}
	if !slices.Equal(*shown, want) {
		t.Errorf("menu items = %q, want %q", *shown, want)
	}
}

func TestShowMenuRunsChosenAction(t *testing.T) {
	// Choices whose action stops at the first prompt when stdin is empty, so
	// they run without touching the host.
	tests := []struct {
		choice     int
		wantBanner string
	}{
		{2, "=== System Restore from Backup ==="},
		{4, "=== Key Backup Process ==="},
	}
	for _, tt := range tests {
		t.Run(tt.wantBanner, func(t *testing.T) {
			testutil.FakeHome(t)
			testutil.WorkDir(t)
			chooseMenuItem(t, tt.choice, nil)
			stdout, stderr := runWithIO(t, "", showMenu)
			if !strings.Contains(stdout, tt.wantBanner) {
				t.Errorf("choice %d printed %q, want %q", tt.choice, stdout, tt.wantBanner)
			}
			if stderr != "" {
				t.Errorf("choice %d printed errors: %q", tt.choice, stderr)
			}
		})
	}
}

func TestShowMenuInvalidChoice(t *testing.T) {
	for _, choice := range []int{0, 7} {
		chooseMenuItem(t, choice, nil)
		stdout, stderr := runWithIO(t, "", showMenu)
		if !strings.Contains(stderr, "Invalid choice. Please select 1-5.") {
			t.Errorf("choice %d: stderr = %q, want the invalid-choice error", choice, stderr)
		}
		if stdout != "" {
			t.Errorf("choice %d ran something: %q", choice, stdout)
		}
	}
}

func TestShowMenuError(t *testing.T) {
	chooseMenuItem(t, 0, errors.New("no terminal"))
	stdout, stderr := runWithIO(t, "", showMenu)
	if !strings.Contains(stderr, "Menu error: no terminal") || stdout != "" {
		t.Errorf("stdout = %q, stderr = %q, want only the menu error", stdout, stderr)
	}
}

func TestShowMenuQuitIsSilent(t *testing.T) {
	t.Skip(`known bug (AGENTS.md §5): Pressing q in the menu prints "Invalid choice. Please select 1-5."; remove this skip in the PR that fixes it`)

	chooseMenuItem(t, 6, nil) // what the menu returns for q and ctrl+c
	stdout, stderr := runWithIO(t, "", showMenu)
	if stdout != "" || stderr != "" {
		t.Errorf("quitting printed stdout %q, stderr %q, want nothing", stdout, stderr)
	}
}

func TestAskSensitiveDotfiles(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"y\n", true},
		{"yes\n", true},
		{" Y \n", true},
		{"YES\n", true},
		{"\n", false},
		{"n\n", false},
		{"yep\n", false},
		{"", false},
	}
	for _, tt := range tests {
		var got bool
		stdout, _ := runWithIO(t, tt.input, func() {
			got = askSensitiveDotfiles(bufio.NewScanner(os.Stdin))
		})
		if got != tt.want {
			t.Errorf("answer %q gave %v, want %v", tt.input, got, tt.want)
		}
		if !strings.Contains(stdout, "Back them up too? (y/N): ") {
			t.Errorf("answer %q: the question wasn't asked:\n%s", tt.input, stdout)
		}
	}
}

func TestRunUnifiedBackupPassesTheAnswer(t *testing.T) {
	saved, savedImmutable := createUnifiedBackup, isImmutableDistro
	t.Cleanup(func() { createUnifiedBackup, isImmutableDistro = saved, savedImmutable })
	isImmutableDistro = func() bool { return false }

	// Passphrase, confirmation, then the history and .npmrc answer. The
	// scanner buffers all of stdin, so GetCustomPaths sees end of input.
	tests := map[string]bool{
		"pass\npass\ny\n": true,
		"pass\npass\nn\n": false,
		"pass\npass\n\n":  false,
		"pass\npass\n":    false,
	}
	for input, want := range tests {
		var got *bool
		var gotPassphrase string
		var gotPaths []string
		createUnifiedBackup = func(customPaths []string, passphrase string, includeSensitive bool) error {
			got, gotPassphrase, gotPaths = &includeSensitive, passphrase, customPaths
			return nil
		}
		stdout, _ := runWithIO(t, input, RunUnifiedBackup)
		if got == nil {
			t.Errorf("input %q: the backup didn't run:\n%s", input, stdout)
			continue
		}
		if *got != want || gotPassphrase != "pass" || len(gotPaths) != 0 {
			t.Errorf("input %q: backup got (%q, %q, %v), want (none, \"pass\", %v)", input, gotPaths, gotPassphrase, *got, want)
		}
		if listed := strings.Contains(stdout, "- Shell history and ~/.npmrc (not encrypted)"); listed != want {
			t.Errorf("input %q: summary lists history and .npmrc: %v, want %v", input, listed, want)
		}
	}
}
