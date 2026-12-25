package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

func testConfig() *EncryptionConfig {
	return &EncryptionConfig{Key: bytes.Repeat([]byte{7}, 32)}
}

func TestEncryptKeyFiles(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "id_ed25519")
	public := filepath.Join(dir, "id_ed25519.pub")
	testutil.WriteFile(t, private, "private", 0o600)
	testutil.WriteFile(t, public, "public", 0o644|os.ModeSetuid)

	locations := []KeyLocation{
		{Path: dir, Type: "ssh", Files: []string{private, public, filepath.Join(dir, "gone")}},
		{Path: private, Type: "custom", Files: []string{private}},
	}
	keys := encryptKeyFiles(locations, testConfig())

	want := map[string]struct {
		content string
		mode    os.FileMode
	}{
		private: {"private", 0o600},
		public:  {"public", 0o644},
	}
	if len(keys) != len(want) {
		t.Fatalf("got %d keys, want %d: %+v", len(keys), len(want), keys)
	}
	rm := &RestoreManager{}
	for path, w := range want {
		encrypted, ok := keys[path]
		if !ok {
			t.Errorf("%s is not keyed by its path", path)
			continue
		}
		plain, err := rm.decryptData(encrypted.EncryptedData, testConfig())
		if err != nil || string(plain) != w.content {
			t.Errorf("%s decrypts to (%q, %v), want %q", path, plain, err, w.content)
		}
		if encrypted.OriginalPath != path || encrypted.KeyType != "ssh" || os.FileMode(encrypted.Permissions) != w.mode {
			t.Errorf("%s recorded as %+v, want type ssh and mode %v", path, encrypted, w.mode)
		}
	}
}

func TestEncryptKeyFilesUniqueKeyIDs(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "x", "a_b", "id_rsa")
	second := filepath.Join(dir, "x", "a", "b", "id_rsa")
	testutil.WriteFile(t, first, "first key", 0o600)
	testutil.WriteFile(t, second, "second key", 0o600)

	location := KeyLocation{Path: filepath.Join(dir, "x"), Type: "custom", Files: []string{first, second}}
	keys := encryptKeyFiles([]KeyLocation{location}, testConfig())
	if len(keys) != 2 {
		t.Errorf("got %d keys for 2 files: %+v", len(keys), keys)
	}
}

func TestEncryptKeyFilesSkipsSpecialAndHugeFiles(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "typed-fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	huge := filepath.Join(dir, "huge")
	testutil.WriteFile(t, huge, "", 0o600)
	if err := os.Truncate(huge, maxKeyFileSize+1); err != nil {
		t.Fatal(err)
	}
	normal := filepath.Join(dir, "id_rsa")
	testutil.WriteFile(t, normal, "key", 0o600)

	locations := []KeyLocation{
		{Path: fifo, Type: "custom", Files: []string{fifo}},
		{Path: dir, Type: "custom", Files: []string{huge, normal}},
	}
	keys := encryptKeyFiles(locations, testConfig())
	if _, ok := keys[normal]; !ok || len(keys) != 1 {
		t.Errorf("keys = %+v, want only %s", keys, normal)
	}
}

func TestEncryptKeyFilesKeepsGoingAfterUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any file")
	}
	dir := t.TempDir()
	unreadable := filepath.Join(dir, "a-unreadable")
	readable := filepath.Join(dir, "b-readable")
	testutil.WriteFile(t, unreadable, "locked", 0o000)
	testutil.WriteFile(t, readable, "fine", 0o600)

	location := KeyLocation{Path: dir, Type: "gpg", Files: []string{unreadable, readable}}
	keys := encryptKeyFiles([]KeyLocation{location}, testConfig())
	if _, ok := keys[readable]; !ok || len(keys) != 1 {
		t.Errorf("keys = %+v, want only %s", keys, readable)
	}
}
