package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

func TestExpandHome(t *testing.T) {
	home := testutil.FakeHome(t)
	tests := map[string]string{
		"~":                 home,
		"~/.bashrc":         filepath.Join(home, ".bashrc"),
		"~/.config/nvim":    filepath.Join(home, ".config", "nvim"),
		"/etc/os-release":   "/etc/os-release",
		"relative/path":     "relative/path",
		"not~/a/home/path/": "not~/a/home/path/",
	}
	for in, want := range tests {
		if got := expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestContainsNullByte(t *testing.T) {
	tests := []struct {
		data string
		want bool
	}{
		{"", false},
		{"plain text\n", false},
		{"utf-8 ✓ text", false},
		{"\x00", true},
		{"text\x00more", true},
		{"ends with nul\x00", true},
	}
	for _, tt := range tests {
		if got := containsNullByte([]byte(tt.data)); got != tt.want {
			t.Errorf("containsNullByte(%q) = %v, want %v", tt.data, got, tt.want)
		}
	}
}

// isInsideConfig reports whether a home-relative path is below ~/.config.
// Backing those files up is a known bug's fix (see TestScanDotfilesWalksConfig),
// so other tests ignore them instead of requiring them to be absent.
func isInsideConfig(realPath string) bool {
	return strings.HasPrefix(realPath, ".config/")
}

func TestScanDotfiles(t *testing.T) {
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "export EDITOR=vim\n", 0o644)
	testutil.WriteFile(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = Alice\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".zsh_history"), ": 1700000000:0;ls\x00\x01", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".config", "nvim", "init.lua"), "vim.o.number = true\n", 0o600)
	// Not in domain.DotfilePaths, so never scanned.
	testutil.WriteFile(t, filepath.Join(home, ".unlisted"), "x", 0o600)

	got, err := ScanDotfiles()
	if err != nil {
		t.Fatalf("ScanDotfiles: %v", err)
	}
	got = slices.DeleteFunc(got, func(f domain.Dotfile) bool { return isInsideConfig(f.RealPath) })

	configInfo, err := os.Stat(filepath.Join(home, ".config"))
	if err != nil {
		t.Fatal(err)
	}
	// Entries follow the order of domain.DotfilePaths; missing files are left out.
	want := []domain.Dotfile{
		{Path: filepath.Join(home, ".bashrc"), RealPath: ".bashrc", Mode: 0o644, Content: "export EDITOR=vim\n"},
		{Path: filepath.Join(home, ".config"), RealPath: ".config", IsDir: true, Mode: configInfo.Mode()},
		{Path: filepath.Join(home, ".zsh_history"), RealPath: ".zsh_history", IsBinary: true, Mode: 0o600},
		{Path: filepath.Join(home, ".gitconfig"), RealPath: ".gitconfig", Mode: 0o600, Content: "[user]\n\tname = Alice\n"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ScanDotfiles() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestScanDotfilesEmptyHome(t *testing.T) {
	testutil.FakeHome(t)
	got, err := ScanDotfiles()
	if err != nil || len(got) != 0 {
		t.Errorf("ScanDotfiles() = (%+v, %v), want nothing and no error", got, err)
	}
}

func TestScanDotfilesSkipsUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read files with mode 000")
	}
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "readable\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".vimrc"), "unreadable\n", 0o000)

	got, err := ScanDotfiles()
	if err != nil {
		t.Fatalf("ScanDotfiles: %v", err)
	}
	if len(got) != 1 || got[0].RealPath != ".bashrc" {
		t.Errorf("ScanDotfiles() = %+v, want only .bashrc", got)
	}
}

func TestScanDotfilesWalksConfig(t *testing.T) {
	t.Skip("known bug (AGENTS.md §5): ~/.config is listed but skipped because folders are not walked; remove this skip in the PR that fixes it")

	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".config", "nvim", "init.lua"), "vim.o.number = true\n", 0o600)

	got, err := ScanDotfiles()
	if err != nil {
		t.Fatalf("ScanDotfiles: %v", err)
	}
	found := slices.ContainsFunc(got, func(f domain.Dotfile) bool {
		return f.RealPath == filepath.Join(".config", "nvim", "init.lua") && f.Content == "vim.o.number = true\n"
	})
	if !found {
		t.Errorf("~/.config/nvim/init.lua was not backed up: %+v", got)
	}
}
