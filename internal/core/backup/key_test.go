package backup

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

func TestProcessLocation(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "id_ed25519")
	public := filepath.Join(dir, "id_ed25519.pub")
	testutil.WriteFile(t, private, "private", 0o600)
	testutil.WriteFile(t, public, "public", 0o644)

	bm := &BackupManager{config: &EncryptionConfig{Key: bytes.Repeat([]byte{7}, 32)}}
	data := &domain.BackupData{EncryptedKeys: make(map[string]domain.EncryptedKey)}
	location := KeyLocation{Path: dir, Type: "ssh", Files: []string{private, public, filepath.Join(dir, "gone")}}
	if err := bm.processLocation(location, data); err != nil {
		t.Fatalf("processLocation: %v", err)
	}

	// The missing file is skipped; the others are encrypted with their modes.
	if len(data.EncryptedKeys) != 2 {
		t.Fatalf("got %d keys, want 2: %+v", len(data.EncryptedKeys), data.EncryptedKeys)
	}
	rm := &RestoreManager{}
	for _, encrypted := range data.EncryptedKeys {
		plain, err := rm.decryptData(encrypted.EncryptedData, bm.config)
		if err != nil {
			t.Fatalf("decrypting %s: %v", encrypted.OriginalPath, err)
		}
		want := map[string]string{private: "private", public: "public"}[encrypted.OriginalPath]
		if string(plain) != want || encrypted.KeyType != "ssh" {
			t.Errorf("%s = %q type %q, want %q type ssh", encrypted.OriginalPath, plain, encrypted.KeyType, want)
		}
	}
}

func TestProcessLocationUniqueKeyIDs(t *testing.T) {
	t.Skip("known bug (AGENTS.md §5): Key IDs are the file name plus the path with / replaced by _, so /a_b/c and /a/b/c collide and one key is silently dropped; remove this skip in the PR that fixes it")

	dir := t.TempDir()
	first := filepath.Join(dir, "x", "a_b", "id_rsa")
	second := filepath.Join(dir, "x", "a", "b", "id_rsa")
	testutil.WriteFile(t, first, "first key", 0o600)
	testutil.WriteFile(t, second, "second key", 0o600)

	bm := &BackupManager{config: &EncryptionConfig{Key: bytes.Repeat([]byte{7}, 32)}}
	data := &domain.BackupData{EncryptedKeys: make(map[string]domain.EncryptedKey)}
	location := KeyLocation{Path: filepath.Join(dir, "x"), Type: "custom", Files: []string{first, second}}
	if err := bm.processLocation(location, data); err != nil {
		t.Fatalf("processLocation: %v", err)
	}
	if len(data.EncryptedKeys) != 2 {
		t.Errorf("got %d keys for 2 files: %+v", len(data.EncryptedKeys), data.EncryptedKeys)
	}
}
