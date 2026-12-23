package backup

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// hashOf returns the integrity.hash entry for a JSON payload.
func hashOf(t *testing.T, payload string) string {
	t.Helper()
	hash, err := HashPayload([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestExtractBackupData(t *testing.T) {
	payload, err := json.Marshal(&UnifiedBackupData{Distro: "manjaro", BaseDistro: "arch"})
	if err != nil {
		t.Fatal(err)
	}
	valid := string(payload)

	tests := []struct {
		name    string
		entries []testutil.TarEntry
		wantErr string
	}{
		{"valid", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, valid)},
			{Name: "unified_backup.json", Body: valid},
			{Name: "dotfiles/.bashrc", Body: "ignored here"},
		}, ""},
		{"hash after the JSON", []testutil.TarEntry{
			{Name: "unified_backup.json", Body: valid},
			{Name: "integrity.hash", Body: hashOf(t, valid)},
		}, ""},
		{"tampered JSON", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, valid)},
			{Name: "unified_backup.json", Body: strings.Replace(valid, "manjaro", "evilos", 1)},
		}, "integrity check failed"},
		{"no JSON", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, valid)},
		}, "backup data not found in tarball"},
		{"keys-only archive", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, valid)},
			{Name: "backup.json", Body: valid},
		}, "backup data not found in tarball"},
		{"JSON that doesn't parse", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, "{not json")},
			{Name: "unified_backup.json", Body: "{not json"},
		}, "failed to parse backup data"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "backup.tar.gz")
			testutil.WriteTarGz(t, path, tt.entries)

			rm := NewRestoreManager()
			err := rm.extractBackupData(path)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("extractBackupData: %v", err)
				}
				if rm.backupData.Distro != "manjaro" || rm.backupData.BaseDistro != "arch" {
					t.Errorf("parsed %+v", rm.backupData)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestExtractBackupDataBadFiles(t *testing.T) {
	dir := t.TempDir()
	notGzip := filepath.Join(dir, "plain.tar.gz")
	testutil.WriteFile(t, notGzip, "this is not gzip", 0o600)

	tests := map[string]struct {
		path    string
		wantErr string
	}{
		"missing file": {filepath.Join(dir, "missing.tar.gz"), "failed to open tarball"},
		"not gzip":     {notGzip, "failed to create gzip reader"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			err := NewRestoreManager().extractBackupData(tt.path)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestRestoreKeysWithoutParams(t *testing.T) {
	rm := &RestoreManager{backupData: &UnifiedBackupData{}}
	err := rm.restoreKeys("passphrase")
	if err == nil || !strings.Contains(err.Error(), "no key derivation parameters") {
		t.Errorf("error = %v, want a missing-parameters error", err)
	}
}
