package ui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mdgspace/sysreplicate/internal/core/backup"
	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

const (
	testPassphrase = "correct horse battery staple"
	privateKey     = "-----BEGIN OPENSSH PRIVATE KEY-----\nTOP-SECRET\n"
	bashrc         = "export EDITOR=vim\n"
)

// craftUnifiedBackup builds a full backup by hand from the exported backup
// API: one SSH key at home/.ssh/id_ed25519 and a .bashrc. The key is deleted
// afterwards, as on a fresh install. Returns the archive's path.
func craftUnifiedBackup(t *testing.T, home string) string {
	t.Helper()
	params, err := backup.NewKeyDerivationParams()
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(home, ".ssh", "id_ed25519")
	testutil.WriteFile(t, keyPath, privateKey, 0o600)
	encrypted, err := backup.EncryptFile(keyPath, &backup.EncryptionConfig{Key: backup.DeriveKey(testPassphrase, params)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(home, ".ssh")); err != nil {
		t.Fatal(err)
	}

	data := &backup.UnifiedBackupData{
		Timestamp:  time.Date(2026, 12, 23, 10, 30, 0, 0, time.UTC),
		SystemInfo: domain.SystemInfo{Hostname: "old-laptop", Username: "alice", OS: "linux"},
		EncryptedKeys: map[string]domain.EncryptedKey{
			"id_ed25519": {OriginalPath: keyPath, KeyType: "ssh", EncryptedData: encrypted, Permissions: 0o600},
		},
		Packages:            map[string][]string{"official_packages": {"vim"}},
		Distro:              domain.Distro{ID: "manjaro", BaseDistro: "arch"},
		KeyDerivationParams: params,
	}
	payload, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := backup.HashPayload(payload)
	if err != nil {
		t.Fatal(err)
	}

	archive := filepath.Join(t.TempDir(), "unified-backup.tar.gz")
	testutil.WriteTarGz(t, archive, []testutil.TarEntry{
		{Name: "integrity.hash", Mode: 0o644, Body: hash},
		{Name: "unified_backup.json", Mode: 0o644, Body: string(payload)},
		{Name: "dotfiles/.bashrc", Mode: 0o644, Body: bashrc},
	})
	return archive
}

func TestIntegrationRunRestore(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.Umask(t, 0o022)
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	useDistro(t, domain.Distro{ID: "endeavouros", BaseDistro: "arch"})
	archive := craftUnifiedBackup(t, home)

	// Answers to: tarball path, overwrite confirmation, passphrase.
	stdout, _ := runWithIO(t, archive+"\ny\n"+testPassphrase+"\n", RunRestore)

	for _, want := range []string{
		"This system: endeavouros (arch family)",
		"System restore completed successfully!",
		"2. Log out and back in soon, so running apps load the restored settings",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output has no %q:\n%s", want, stdout)
		}
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".ssh", "id_ed25519")); got != privateKey {
		t.Errorf("key restored as %q", got)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".bashrc")); got != bashrc {
		t.Errorf(".bashrc restored as %q", got)
	}
	if script := testutil.ReadFile(t, domain.RestoreScriptPath); !strings.Contains(script, "sudo pacman -S --needed --noconfirm 'vim' || add_failed 'vim'\n") {
		t.Errorf("install script doesn't install vim:\n%s", script)
	}
}

func TestIntegrationRunRestoreReadsHiddenPassphrase(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	useDistro(t, domain.Distro{ID: "arch", BaseDistro: "arch"})
	archive := craftUnifiedBackup(t, home)
	use := actAsTerminal(t)

	// Path, confirmation and passphrase; only the passphrase is typed hidden.
	stdout, _ := runWithIO(t, archive+"\ny\n"+testPassphrase+"\n", RunRestore)
	if !strings.Contains(stdout, "System restore completed successfully!") {
		t.Errorf("restore didn't finish:\n%s", stdout)
	}
	if use.hidden != 1 || use.shown != 1 {
		t.Errorf("typing hidden %d and shown %d times, want once each", use.hidden, use.shown)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".ssh", "id_ed25519")); got != privateKey {
		t.Errorf("key restored as %q", got)
	}
}

func TestIntegrationRunRestoreBannerDate(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	t.Skip("known bug (AGENTS.md §5): The restore banner's date layout is 2006-01-09, so the day always shows as 09; remove this skip in the PR that fixes it")

	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	useDistro(t, domain.Distro{ID: "arch", BaseDistro: "arch"})
	archive := craftUnifiedBackup(t, home) // made on 2026-12-23 at 10:30:00 UTC

	stdout, _ := runWithIO(t, archive+"\ny\n"+testPassphrase+"\n", RunRestore)
	if !strings.Contains(stdout, "Backup created on: 2026-12-23 10:30:00") {
		t.Errorf("banner doesn't show the backup's date:\n%s", stdout)
	}
}

func TestIntegrationRunRestoreCancelled(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	archive := craftUnifiedBackup(t, home)

	stdout, _ := runWithIO(t, archive+"\nn\n", RunRestore)

	if !strings.Contains(stdout, "Restoration cancelled") {
		t.Errorf("stdout = %q, want the cancellation message", stdout)
	}
	for _, path := range []string{filepath.Join(home, ".bashrc"), filepath.Join(home, ".ssh"), "dist"} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("cancelled restore created %s", path)
		}
	}
}

func TestIntegrationRunRestoreRejectsBadPaths(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakeHome(t)
	dir := testutil.WorkDir(t)
	tests := map[string]string{
		filepath.Join(dir, "missing.tar.gz"): "Backup file does not exist",
		dir:                                  "Path is a directory, not a file",
		"":                                   "No tarball path provided",
	}
	for path, want := range tests {
		stdout, _ := runWithIO(t, path+"\ny\n"+testPassphrase+"\n", RunRestore)
		if !strings.Contains(stdout, want) {
			t.Errorf("path %q: stdout = %q, want %q", path, stdout, want)
		}
	}
}

func TestIntegrationRunKeysBackup(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	testutil.WriteFile(t, filepath.Join(home, ".ssh", "id_ed25519"), privateKey, 0o600)
	if err := os.Mkdir("dist", 0o700); err != nil {
		t.Fatal(err)
	}

	// Passphrase and confirmation. RunKeysBackup's scanner buffers all of stdin,
	// so GetCustomPaths, which reads stdin with a scanner of its own, sees end
	// of input and adds no extra key folders.
	stdout, _ := runWithIO(t, testPassphrase+"\n"+testPassphrase+"\n", RunKeysBackup)

	for _, want := range []string{"Credentials in ~/.config, such as ~/.config/gcloud", "Key backup completed successfully!"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output has no %q:\n%s", want, stdout)
		}
	}
	matches, err := filepath.Glob("dist/key-backup-*.tar.gz")
	if err != nil || len(matches) != 1 {
		t.Fatalf("key backups = %q (%v), want one", matches, err)
	}
	if strings.Contains(testutil.TarEntryMap(t, matches[0])["backup.json"].Body, "TOP-SECRET") {
		t.Error("the keys-only archive holds the key in plain text")
	}
}

func TestIntegrationRunKeysBackupMismatchedPassphrase(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakeHome(t)
	testutil.WorkDir(t)

	stdout, _ := runWithIO(t, "one\ntwo\n", RunKeysBackup)
	if !strings.Contains(stdout, "Passphrases do not match") {
		t.Errorf("stdout = %q, want the mismatch message", stdout)
	}
	if _, err := os.Lstat("dist"); !errors.Is(err, os.ErrNotExist) {
		t.Error("a failed keys backup created dist/")
	}
}

func TestIntegrationMenuDotfileBackup(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// The answer to the shell history and .npmrc question.
	for input, wantHistory := range map[string]bool{"": false, "n\n": false, "y\n": true} {
		home := testutil.FakeHome(t)
		testutil.WorkDir(t)
		testutil.WriteFile(t, filepath.Join(home, ".bashrc"), bashrc, 0o644)
		testutil.WriteFile(t, filepath.Join(home, ".bash_history"), "ls\n", 0o600)
		chooseMenuItem(t, 5, nil)

		stdout, _ := runWithIO(t, input, showMenu)

		if !strings.Contains(stdout, "Backup complete!") {
			t.Errorf("answer %q: dotfiles backup didn't finish:\n%s", input, stdout)
		}
		entries := testutil.TarEntryMap(t, domain.DotfileOutputPath)
		if entries[".bashrc"].Body != bashrc {
			t.Errorf("answer %q: archive .bashrc = %q, want %q", input, entries[".bashrc"].Body, bashrc)
		}
		if _, gotHistory := entries[".bash_history"]; gotHistory != wantHistory {
			t.Errorf("answer %q: .bash_history in the archive is %v, want %v", input, gotHistory, wantHistory)
		}
	}
}

// useDistro makes detectDistro report distro for one test.
func useDistro(t *testing.T, distro domain.Distro) {
	t.Helper()
	saved := detectDistro
	detectDistro = func() domain.Distro { return distro }
	t.Cleanup(func() { detectDistro = saved })
}

func TestIntegrationRunPackageReplication(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.WorkDir(t)
	useDistro(t, domain.Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "41", VariantID: "workstation"})
	testutil.FakePATH(t, map[string]string{"dnf": "#!/bin/sh\nprintf 'vim\\ngit\\n'\n"})

	stdout, stderr := runWithIO(t, "", RunPackageReplication)

	var info map[string]any
	if err := json.Unmarshal([]byte(testutil.ReadFile(t, domain.JsonOutputPath)), &info); err != nil {
		t.Fatalf("package.json doesn't parse: %v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
	want := map[string]any{
		"os":                "linux",
		"distro":            "fedora",
		"base_distro":       "fedora",
		"distro_version_id": "41",
		"distro_variant_id": "workstation",
		"packages":          map[string]any{"official_packages": []any{"git", "vim"}},
	}
	if !reflect.DeepEqual(info, want) {
		t.Errorf("package.json = %v\nwant %v", info, want)
	}
	if script := testutil.ReadFile(t, domain.ScriptOutputPath); !strings.Contains(script, `if ! sudo dnf install -y "$@"; then`) {
		t.Errorf("setup.sh doesn't install with dnf:\n%s", script)
	}
}
