package ui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
		Distro:              "manjaro",
		BaseDistro:          "arch",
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
	archive := craftUnifiedBackup(t, home)

	// Answers to: tarball path, overwrite confirmation, passphrase.
	stdout, _ := runWithIO(t, archive+"\ny\n"+testPassphrase+"\n", RunRestore)

	if !strings.Contains(stdout, "System restoration completed!") {
		t.Errorf("restore didn't finish:\n%s", stdout)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".ssh", "id_ed25519")); got != privateKey {
		t.Errorf("key restored as %q", got)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".bashrc")); got != bashrc {
		t.Errorf(".bashrc restored as %q", got)
	}
	if script := testutil.ReadFile(t, domain.RestoreScriptPath); !strings.Contains(script, "sudo pacman -S --noconfirm vim || true\n") {
		t.Errorf("install script doesn't install vim:\n%s", script)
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

	// Passphrase, confirmation, then no extra key folders.
	stdout, _ := runWithIO(t, testPassphrase+"\n"+testPassphrase+"\n\n", RunKeysBackup)

	if !strings.Contains(stdout, "Key backup completed successfully!") {
		t.Errorf("keys backup didn't finish:\n%s", stdout)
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
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), bashrc, 0o644)
	chooseMenuItem(t, 5, nil)

	stdout, _ := runWithIO(t, "", showMenu)

	if !strings.Contains(stdout, "Backup complete!") {
		t.Errorf("dotfiles backup didn't finish:\n%s", stdout)
	}
	entries := testutil.TarEntryMap(t, domain.DotfileOutputPath)
	if entries[".bashrc"].Body != bashrc {
		t.Errorf("archive .bashrc = %q, want %q", entries[".bashrc"].Body, bashrc)
	}
}
