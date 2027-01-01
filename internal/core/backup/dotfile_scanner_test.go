package backup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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

// realPaths returns the home-relative paths of files.
func realPaths(files []domain.Dotfile) []string {
	var paths []string
	for _, f := range files {
		paths = append(paths, f.RealPath)
	}
	return paths
}

// errorLines returns the lines of err, or nothing if err is nil.
func errorLines(err error) []string {
	if err == nil {
		return nil
	}
	return strings.Split(err.Error(), "\n")
}

// makeBigFile makes a file one byte over the size limit, without writing the bytes.
func makeBigFile(t *testing.T, path string) {
	t.Helper()
	testutil.WriteFile(t, path, "", 0o600)
	if err := os.Truncate(path, maxDotfileSize+1); err != nil {
		t.Fatal(err)
	}
}

func TestScanDotfiles(t *testing.T) {
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "export EDITOR=vim\n", 0o644)
	testutil.WriteFile(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = Alice\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".config", "nvim", "init.lua"), "vim.o.number = true\n", 0o640)
	// Left out unless the user chooses shell history and .npmrc.
	testutil.WriteFile(t, filepath.Join(home, ".zsh_history"), ": 1700000000:0;ls\x00\x01", 0o600)
	// Not in domain.DotfilePaths, so never scanned.
	testutil.WriteFile(t, filepath.Join(home, ".unlisted"), "x", 0o600)

	got, err := ScanDotfiles(false, nil)
	if err != nil {
		t.Fatalf("ScanDotfiles: %v", err)
	}
	// Entries follow the order of domain.DotfilePaths; missing files are left out.
	want := []domain.Dotfile{
		{Path: filepath.Join(home, ".bashrc"), RealPath: ".bashrc", Mode: 0o644, Size: 18},
		{Path: filepath.Join(home, ".config", "nvim", "init.lua"), RealPath: ".config/nvim/init.lua", Mode: 0o640, Size: 20},
		{Path: filepath.Join(home, ".gitconfig"), RealPath: ".gitconfig", Mode: 0o600, Size: 21},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ScanDotfiles(false) =\n%+v\nwant\n%+v", got, want)
	}
}

func TestScanDotfilesSensitive(t *testing.T) {
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "export EDITOR=vim\n", 0o644)
	testutil.WriteFile(t, filepath.Join(home, ".zsh_history"), ": 1700000000:0;ls\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".local", "share", "fish", "fish_history"), "- cmd: ls\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".npmrc"), "//registry.npmjs.org/:_authToken=npm_token\n", 0o600)

	got, err := ScanDotfiles(true, nil)
	if err != nil {
		t.Fatalf("ScanDotfiles: %v", err)
	}
	// The sensitive files come after the others.
	want := []string{".bashrc", ".zsh_history", ".local/share/fish/fish_history", ".npmrc"}
	if !slices.Equal(realPaths(got), want) {
		t.Errorf("ScanDotfiles(true) found %q, want %q", realPaths(got), want)
	}
}

func TestScanDotfilesEmptyHome(t *testing.T) {
	testutil.FakeHome(t)
	got, err := ScanDotfiles(false, nil)
	if err != nil || len(got) != 0 {
		t.Errorf("ScanDotfiles(false) = (%+v, %v), want nothing and no error", got, err)
	}
}

func TestScanDotfilesNoHome(t *testing.T) {
	t.Setenv("HOME", "")
	got, err := ScanDotfiles(false, nil)
	if err == nil || !strings.Contains(err.Error(), "finding your home folder") || got != nil {
		t.Errorf("ScanDotfiles(false) without $HOME = (%+v, %v), want a home folder error", got, err)
	}
}

func TestScanDotfilesSkipsUnreadableFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read files with mode 000")
	}
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "readable\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".vimrc"), "unreadable\n", 0o000)
	locked := filepath.Join(home, ".config", "locked")
	testutil.WriteFile(t, filepath.Join(locked, "settings"), "x", 0o600)
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // lets t.TempDir clean up the folder

	got, err := ScanDotfiles(false, nil)
	if want := []string{".bashrc"}; !slices.Equal(realPaths(got), want) {
		t.Errorf("ScanDotfiles(false) found %q, want %q", realPaths(got), want)
	}
	wantErr := []string{
		"skipped ~/.vimrc: permission denied",
		"skipped ~/.config/locked: permission denied",
	}
	if !slices.Equal(errorLines(err), wantErr) {
		t.Errorf("ScanDotfiles(false) error = %q, want %q", errorLines(err), wantErr)
	}
}

func TestScanDotfilesSpecialAndBigListedFiles(t *testing.T) {
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "export EDITOR=vim\n", 0o644)
	// Reading a named pipe would wait forever.
	if err := syscall.Mkfifo(filepath.Join(home, ".profile"), 0o600); err != nil {
		t.Fatal(err)
	}
	makeBigFile(t, filepath.Join(home, ".zshrc"))
	// A listed file can be a link, such as one into a dotfiles repository.
	testutil.WriteFile(t, filepath.Join(home, "dotfiles", "vimrc"), "set number\n", 0o600)
	if err := os.Symlink(filepath.Join(home, "dotfiles", "vimrc"), filepath.Join(home, ".vimrc")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "missing"), filepath.Join(home, ".gitconfig")); err != nil {
		t.Fatal(err)
	}

	got, err := ScanDotfiles(false, nil)
	want := []domain.Dotfile{
		{Path: filepath.Join(home, ".bashrc"), RealPath: ".bashrc", Mode: 0o644, Size: 18},
		{Path: filepath.Join(home, ".vimrc"), RealPath: ".vimrc", Mode: 0o600, Size: 11},
	}
	if !slices.Equal(got, want) {
		t.Errorf("ScanDotfiles(false) =\n%+v\nwant\n%+v", got, want)
	}
	if wantErr := []string{"skipped ~/.zshrc: larger than 16 MiB"}; !slices.Equal(errorLines(err), wantErr) {
		t.Errorf("ScanDotfiles(false) error = %q, want %q", errorLines(err), wantErr)
	}
}

// writeConfigTree fills ~/.config with settings to keep and files to leave out.
func writeConfigTree(t *testing.T, home string) {
	t.Helper()
	config := filepath.Join(home, ".config")
	for _, rel := range []string{
		// Kept. Lock files with contents pin versions.
		"nvim/init.lua",
		"Code/User/settings.json",
		"Code/Local State",
		"gh/config.yml",
		"git/config",
		"home-manager/flake.lock",
		"i3/scripts/lock",
		// Caches, logs, dependency trees, editor history and unsaved files, and logins and site data.
		"Code/Cache/data_0",
		"Code/logs/20261230/main.log",
		"Code/Local Storage/leveldb/000003.log",
		"Code/Cookies",
		"Code/User/History/1a2b/entries.json",
		"Code/Backups/1700000000/file/1a2b",
		"coc/extensions/node_modules/coc-json/package.json",
		"app/debug.log",
		// Browser profiles, a Chromium-family browser by its layout, and an Electron app that looks like one but isn't.
		"google-chrome/Default/Preferences",
		"opera-beta/Default/Bookmarks",
		"mozilla/firefox/profiles.ini",
		"thorium/Local State",
		"thorium/Default/Login Data For Account",
		// Shell history and npm settings, kept only when the user chooses them.
		"zsh/.zsh_history",
		"zsh/history",
		"npm/npmrc",
	} {
		testutil.WriteFile(t, filepath.Join(config, rel), "data of "+rel, 0o600)
	}
	testutil.WriteFile(t, filepath.Join(config, "dconf", "user"), "GVariant\x00\x01\x02", 0o600)
	// Credentials: left out with a warning.
	for _, rel := range []string{"gh/hosts.yml", "gcloud/credentials.db", "git/credentials", "github-copilot/hosts.json", "kdeconnect/privateKey.pem", "app/server.key"} {
		testutil.WriteFile(t, filepath.Join(config, rel), "TOP-SECRET "+rel, 0o600)
	}
	// Lock files an app holds while it runs: empty, or a link to nothing.
	testutil.WriteFile(t, filepath.Join(config, "app", "state.lock"), "", 0o600)
	testutil.WriteFile(t, filepath.Join(config, "Code", "Local Storage", "leveldb", "LOCK"), "", 0o600)
	for _, rel := range []string{"Code/SingletonLock", "app/instance.lock"} {
		if err := os.Symlink("old-laptop-1234", filepath.Join(config, rel)); err != nil {
			t.Fatal(err)
		}
	}
	if err := syscall.Mkfifo(filepath.Join(config, "app", "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	makeBigFile(t, filepath.Join(config, "big", "blob"))
	testutil.WriteFile(t, filepath.Join(home, "dotfiles", "waybar", "config"), "{}", 0o600)
	if err := os.Symlink(filepath.Join(home, "dotfiles", "waybar"), filepath.Join(config, "waybar")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "dotfiles", "waybar", "config"), filepath.Join(config, "linked-file")); err != nil {
		t.Fatal(err)
	}
}

func TestScanDotfilesWalksConfig(t *testing.T) {
	home := testutil.FakeHome(t)
	writeConfigTree(t, home)

	got, err := ScanDotfiles(false, nil)
	// Walked in name order, capital letters first.
	wantFiles := []string{
		".config/Code/Local State",
		".config/Code/User/settings.json",
		".config/dconf/user",
		".config/gh/config.yml",
		".config/git/config",
		".config/home-manager/flake.lock",
		".config/i3/scripts/lock",
		".config/nvim/init.lua",
	}
	if !slices.Equal(realPaths(got), wantFiles) {
		t.Errorf("ScanDotfiles(false, nil) found\n%q\nwant\n%q", realPaths(got), wantFiles)
	}
	for _, f := range got {
		info, err := os.Stat(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if f.Path != filepath.Join(home, f.RealPath) || f.Mode != 0o600 || f.Size != info.Size() {
			t.Errorf("%s recorded as path %q mode %v size %d", f.RealPath, f.Path, f.Mode, f.Size)
		}
	}
	keyHint := ": " + errCredentials.Error()
	wantErr := []string{
		"skipped ~/.config/app/server.key" + keyHint,
		"skipped ~/.config/big/blob: larger than 16 MiB",
		"skipped ~/.config/gcloud" + keyHint,
		"skipped ~/.config/gh/hosts.yml" + keyHint,
		"skipped ~/.config/git/credentials" + keyHint,
		"skipped ~/.config/github-copilot" + keyHint,
		"skipped ~/.config/kdeconnect/privateKey.pem" + keyHint,
		"skipped ~/.config/linked-file: links inside folders aren't backed up",
		"skipped ~/.config/waybar: links inside folders aren't backed up",
	}
	if !slices.Equal(errorLines(err), wantErr) {
		t.Errorf("ScanDotfiles(false, nil) error =\n%q\nwant\n%q", errorLines(err), wantErr)
	}
}

func TestScanDotfilesWalksConfigSensitive(t *testing.T) {
	home := testutil.FakeHome(t)
	writeConfigTree(t, home)

	got, _ := ScanDotfiles(true, nil)
	for _, want := range []string{".config/zsh/.zsh_history", ".config/zsh/history", ".config/npm/npmrc"} {
		if !slices.Contains(realPaths(got), want) {
			t.Errorf("ScanDotfiles(true, nil) left out %s: %q", want, realPaths(got))
		}
	}
	// Credentials stay out even then.
	for _, f := range got {
		if strings.Contains(testutil.ReadFile(t, f.Path), "TOP-SECRET") {
			t.Errorf("ScanDotfiles(true, nil) backed up %s", f.RealPath)
		}
	}
}

func TestScanDotfilesLeavesOutKeys(t *testing.T) {
	home := testutil.FakeHome(t)
	config := filepath.Join(home, ".config")
	testutil.WriteFile(t, filepath.Join(config, "app", "settings"), "x", 0o600)
	testutil.WriteFile(t, filepath.Join(config, "app", "keys", "id_app"), "TOP-SECRET", 0o600)
	testutil.WriteFile(t, filepath.Join(config, "sops", "age", "keys.txt"), "TOP-SECRET", 0o600)
	testutil.WriteFile(t, filepath.Join(config, "gcloud", "credentials.db"), "TOP-SECRET", 0o600)
	// What the key backup found in the extra key locations the user typed.
	keyPaths := []string{filepath.Join(config, "app", "keys", "id_app"), filepath.Join(config, "sops", "age", "keys.txt")}

	got, err := ScanDotfiles(false, keyPaths)
	if want := []string{".config/app/settings"}; !slices.Equal(realPaths(got), want) {
		t.Errorf("ScanDotfiles found %q, want %q", realPaths(got), want)
	}
	// The credential folder that was added as a key location gets no warning.
	wantErr := []string{"skipped ~/.config/gcloud: it holds credentials; add it as an extra key location to back it up encrypted"}
	if !slices.Equal(errorLines(err), wantErr) {
		t.Errorf("ScanDotfiles error = %q, want %q", errorLines(err), wantErr)
	}
}

func TestDotfileScanSkipIgnoresVanishedFiles(t *testing.T) {
	s := &dotfileScan{home: "/home/alice"}
	s.skip("/home/alice/.config/app/tmp", &fs.PathError{Op: "lstat", Path: "/home/alice/.config/app/tmp", Err: fs.ErrNotExist})
	s.skip("/home/alice/.config/app/locked", &fs.PathError{Op: "open", Path: "/home/alice/.config/app/locked", Err: fs.ErrPermission})
	want := []string{"skipped ~/.config/app/locked: permission denied"}
	if !slices.Equal(errorLines(errors.Join(s.problems...)), want) {
		t.Errorf("problems = %q, want %q", errorLines(errors.Join(s.problems...)), want)
	}
}

func TestScanDotfilesConfigIsALink(t *testing.T) {
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, "dotfiles", "config", "nvim", "init.lua"), "vim.o.number = true\n", 0o600)
	if err := os.Symlink(filepath.Join(home, "dotfiles", "config"), filepath.Join(home, ".config")); err != nil {
		t.Fatal(err)
	}

	got, err := ScanDotfiles(false, nil)
	want := []domain.Dotfile{{Path: filepath.Join(home, ".config", "nvim", "init.lua"), RealPath: ".config/nvim/init.lua", Mode: 0o600, Size: 20}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("ScanDotfiles(false) = (%+v, %v), want %+v", got, err, want)
	}
}

func TestIsSensitiveName(t *testing.T) {
	for _, name := range []string{".bash_history", ".zsh_history", "fish_history", "history", ".history", ".zhistory", ".histfile", "npmrc", ".npmrc"} {
		if !isSensitiveName(name) {
			t.Errorf("isSensitiveName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"history.conf", "History", "historyrc", "config", "npmrc.bak"} {
		if isSensitiveName(name) {
			t.Errorf("isSensitiveName(%q) = true, want false", name)
		}
	}
}

func TestPrintDotfiles(t *testing.T) {
	files := []domain.Dotfile{
		{RealPath: ".bashrc", Size: 100},
		{RealPath: ".config/nvim/init.lua", Size: 2 << 20},
		{RealPath: ".config/dconf/user", Size: 1 << 19},
		{RealPath: ".gitconfig", Size: 50},
		{RealPath: ".local/share/fish/fish_history", Size: 1025},
	}
	got := captureStdout(t, func() { printDotfiles(files) })
	want := "  - ~/.bashrc\n  - ~/.gitconfig\n  - ~/.config: 2 file(s), 2.5 MiB\n  - ~/.local: 1 file(s), 2 KiB\n" +
		"  Total dotfiles backed up: 5 (2.5 MiB)\n"
	if got != want {
		t.Errorf("printDotfiles printed\n%s\nwant\n%s", got, want)
	}
	if got := captureStdout(t, func() { printDotfiles(nil) }); got != "  No dotfiles found\n" {
		t.Errorf("printDotfiles(nil) printed %q", got)
	}
}

func TestFormatSize(t *testing.T) {
	tests := map[int64]string{0: "0 KiB", 1: "1 KiB", 1024: "1 KiB", 1025: "2 KiB", 1<<20 - 1: "1024 KiB", 1 << 20: "1.0 MiB", 3<<20 + 1<<19: "3.5 MiB"}
	for bytes, want := range tests {
		if got := formatSize(bytes); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", bytes, got, want)
		}
	}
}
