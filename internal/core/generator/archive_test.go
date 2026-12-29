package generator

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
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

func TestWriteTarGzRemovesArchiveWhenWriteFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.tar.gz")
	writeErr := errors.New("disk on fire")

	err := WriteTarGz(path, func(*tar.Writer) error { return writeErr })
	if !errors.Is(err, writeErr) {
		t.Fatalf("WriteTarGz error = %v, want %v", err, writeErr)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed archive %s was left behind (Lstat error %v)", path, err)
	}
}

func TestWriteTarGzReportsCloseErrors(t *testing.T) {
	// Nothing reaches the disk until Close writes the tar trailer and gzip footer.
	path := testutil.FullDiskPath(t, "backup.tar.gz")

	err := WriteTarGz(path, func(*tar.Writer) error { return nil })
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("WriteTarGz error = %v, want ENOSPC", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed archive %s was left behind (Lstat error %v)", path, err)
	}
}

func TestAddFileToTarMissingFile(t *testing.T) {
	dir := t.TempDir()
	present := filepath.Join(dir, "present.txt")
	testutil.WriteFile(t, present, "kept", 0o600)
	path := filepath.Join(dir, "backup.tar.gz")

	err := WriteTarGz(path, func(tw *tar.Writer) error {
		if err := AddFileToTar(tw, filepath.Join(dir, "missing.txt"), "missing.txt"); err == nil {
			t.Error("AddFileToTar on a missing file returned no error")
		}
		return AddFileToTar(tw, present, "present.txt")
	})
	if err != nil {
		t.Fatalf("WriteTarGz: %v", err)
	}
	entries := testutil.ReadTarGz(t, path)
	if len(entries) != 1 || entries[0].Name != "present.txt" || entries[0].Body != "kept" {
		t.Errorf("archive entries = %+v, want only present.txt", entries)
	}
}

func TestAddFileToTarSizeChangesAfterStat(t *testing.T) {
	// /proc files report size 0 but have content, like a file that grows during the backup.
	const procFile = "/proc/self/status"
	if _, err := os.Stat(procFile); err != nil {
		t.Skipf("%s is not available: %v", procFile, err)
	}
	path := filepath.Join(t.TempDir(), "backup.tar.gz")

	err := WriteTarGz(path, func(tw *tar.Writer) error {
		if err := AddFileToTar(tw, procFile, "status"); err != nil {
			return err
		}
		return AddFileToTar(tw, procFile, "status-again")
	})
	if err != nil {
		t.Fatalf("WriteTarGz: %v", err)
	}
	entries := testutil.ReadTarGz(t, path)
	if len(entries) != 2 || !strings.Contains(entries[0].Body, "Name:") || !strings.Contains(entries[1].Body, "Name:") {
		t.Errorf("archive entries = %+v, want two copies of %s", entryNames(entries), procFile)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("archive mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestAddFileToTarRejectsFolders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "backup.tar.gz")
	err := WriteTarGz(path, func(tw *tar.Writer) error {
		if err := AddFileToTar(tw, t.TempDir(), "folder"); err == nil {
			t.Error("AddFileToTar on a folder returned no error")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WriteTarGz: %v", err)
	}
}

func TestCreateDotfilesBackupTarballDiskFull(t *testing.T) {
	path := testutil.FullDiskPath(t, "dotfiles.tar.gz")
	err := CreateDotfilesBackupTarball(&domain.BackupMetadata{Hostname: "box"}, path)
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("CreateDotfilesBackupTarball error = %v, want ENOSPC", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed archive %s was left behind (Lstat error %v)", path, err)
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
	data, err := GenerateMetadata(domain.Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "41", VariantID: "workstation"}, packages)
	if err != nil {
		t.Fatalf("GenerateMetadata: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("output doesn't parse: %v\n%s", err, data)
	}
	want := map[string]any{
		"os":                "linux",
		"distro":            "fedora",
		"base_distro":       "fedora",
		"distro_version_id": "41",
		"distro_variant_id": "workstation",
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
