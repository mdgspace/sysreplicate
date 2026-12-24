package generator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

func entryNames(entries []testutil.TarEntry) []string {
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	return names
}

func TestCreateBackupTarball(t *testing.T) {
	want := &domain.BackupData{
		Timestamp:  time.Date(2026, 12, 23, 10, 30, 0, 0, time.UTC),
		SystemInfo: domain.SystemInfo{Hostname: "old-laptop", Username: "alice", OS: "linux"},
		EncryptedKeys: map[string]domain.EncryptedKey{
			"id_ed25519__home_alice_.ssh_id_ed25519": {
				OriginalPath:  "/home/alice/.ssh/id_ed25519",
				KeyType:       "ssh",
				EncryptedData: "bm90IHJlYWxseSBlbmNyeXB0ZWQ=",
				Permissions:   0o600,
			},
		},
		KeyDerivationParams: &domain.KeyDerivationParams{
			Salt: []byte("0123456789abcdef0123456789abcdef"), TimeCost: 3, MemoryCost: 64 * 1024, Threads: 4,
		},
	}
	path := filepath.Join(t.TempDir(), "keys.tar.gz")
	if err := CreateBackupTarball(want, path); err != nil {
		t.Fatalf("CreateBackupTarball: %v", err)
	}

	entries := testutil.ReadTarGz(t, path)
	if got := entryNames(entries); !reflect.DeepEqual(got, []string{"integrity.hash", "backup.json"}) {
		t.Fatalf("entries = %q, want integrity.hash then backup.json", got)
	}
	sum := sha256.Sum256([]byte(entries[1].Body))
	if entries[0].Body != hex.EncodeToString(sum[:]) {
		t.Errorf("integrity.hash = %q, want the SHA-256 of backup.json", entries[0].Body)
	}

	var got domain.BackupData
	if err := json.Unmarshal([]byte(entries[1].Body), &got); err != nil {
		t.Fatalf("backup.json doesn't parse: %v", err)
	}
	if !reflect.DeepEqual(&got, want) {
		t.Errorf("backup.json = %+v\nwant %+v", got, *want)
	}
}

func TestCreateBackupTarballCreateError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "keys.tar.gz")
	if err := CreateBackupTarball(&domain.BackupData{}, path); err == nil {
		t.Error("CreateBackupTarball into a missing folder returned no error")
	}
}

func TestCreateDotfilesBackupTarball(t *testing.T) {
	home := t.TempDir()
	bashrc := filepath.Join(home, ".bashrc")
	testutil.WriteFile(t, bashrc, "export EDITOR=vim\n", 0o644)
	history := filepath.Join(home, ".zsh_history")
	testutil.WriteFile(t, history, "ls\x00binary", 0o600)
	if err := os.Mkdir(filepath.Join(home, ".config"), 0o700); err != nil {
		t.Fatal(err)
	}

	meta := &domain.BackupMetadata{
		Timestamp: time.Date(2026, 12, 23, 10, 30, 0, 0, time.UTC),
		Hostname:  "old-laptop",
		Files: []domain.Dotfile{
			{Path: bashrc, RealPath: ".bashrc", Mode: 0o644, Content: "export EDITOR=vim\n"},
			{Path: history, RealPath: ".zsh_history", Mode: 0o600, IsBinary: true},
			{Path: filepath.Join(home, ".config"), RealPath: ".config", IsDir: true},
			{Path: filepath.Join(home, ".gone"), RealPath: ".gone", Mode: 0o644},
		},
	}
	path := filepath.Join(t.TempDir(), "dotfiles.tar.gz")
	if err := CreateDotfilesBackupTarball(meta, path); err != nil {
		t.Fatalf("CreateDotfilesBackupTarball: %v", err)
	}

	// Folders and unreadable files are left out; binary files are included.
	entries := testutil.ReadTarGz(t, path)
	if got := entryNames(entries); !reflect.DeepEqual(got, []string{"backup.json", ".bashrc", ".zsh_history"}) {
		t.Fatalf("entries = %q", got)
	}
	if entries[1].Body != "export EDITOR=vim\n" || entries[1].Mode != 0o644 {
		t.Errorf(".bashrc = %q mode %o", entries[1].Body, entries[1].Mode)
	}
	if entries[2].Body != "ls\x00binary" || entries[2].Mode != 0o600 {
		t.Errorf(".zsh_history = %q mode %o", entries[2].Body, entries[2].Mode)
	}

	var got domain.BackupMetadata
	if err := json.Unmarshal([]byte(entries[0].Body), &got); err != nil {
		t.Fatalf("backup.json doesn't parse: %v", err)
	}
	if !reflect.DeepEqual(&got, meta) {
		t.Errorf("backup.json = %+v\nwant %+v", got, *meta)
	}
}

func TestCreateDotfilesBackupTarballCreateError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "dotfiles.tar.gz")
	if err := CreateDotfilesBackupTarball(&domain.BackupMetadata{}, path); err == nil {
		t.Error("CreateDotfilesBackupTarball into a missing folder returned no error")
	}
}

func TestGenerateMetadata(t *testing.T) {
	packages := map[string][]string{
		"official_packages": {"base", "vim"},
		"snap_packages":     {"core22"},
	}
	data, err := GenerateMetadata(domain.SystemInfo{
		Hostname: "ignored", Username: "ignored", OS: "linux", Distro: "manjaro", BaseDistro: "arch",
	}, packages)
	if err != nil {
		t.Fatalf("GenerateMetadata: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("output doesn't parse: %v\n%s", err, data)
	}
	want := map[string]any{
		"os":          "linux",
		"distro":      "manjaro",
		"base_distro": "arch",
		"packages": map[string]any{
			"official_packages": []any{"base", "vim"},
			"snap_packages":     []any{"core22"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("metadata = %v\nwant %v", got, want)
	}
	if data[0] != '{' || data[1] != '\n' || string(data[2:4]) != "  " {
		t.Errorf("output is not indented with two spaces:\n%s", data)
	}
}
