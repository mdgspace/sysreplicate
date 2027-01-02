package backup

import (
	"archive/tar"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/domain"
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
	payload, err := json.Marshal(&UnifiedBackupData{Distro: domain.Distro{ID: "manjaro", BaseDistro: "arch"}})
	if err != nil {
		t.Fatal(err)
	}
	valid := string(payload)
	// Before #46, system_info had distro fields that were always empty. Before
	// #47, dotfile entries held the file's contents and a binary flag.
	const older = `{"system_info": {"hostname": "old-laptop", "username": "alice", "os": "linux", "distro": "", "base_distro": ""}, "distro": "manjaro", "base_distro": "arch",
		"dotfiles": [{"path": "/home/alice/.bashrc", "real_path": ".bashrc", "is_dir": false, "is_binary": false, "mode": 420, "content": "export EDITOR=vim\n"}]}`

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
		{"older archive", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, older)},
			{Name: "unified_backup.json", Body: older},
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
		{"dotfile outside home", []testutil.TarEntry{
			{Name: "integrity.hash", Body: hashOf(t, valid)},
			{Name: "unified_backup.json", Body: valid},
			{Name: "dotfiles/../.bashrc", Body: "escapes"},
		}, "unsafe archive entry"},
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
				if want := (domain.Distro{ID: "manjaro", BaseDistro: "arch"}); rm.backupData.Distro != want {
					t.Errorf("distro = %#v, want %#v", rm.backupData.Distro, want)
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

func TestCheckEntry(t *testing.T) {
	tests := []struct {
		name     string
		typeflag byte
		wantErr  bool
	}{
		{"dotfiles/.bashrc", tar.TypeReg, false},
		{"dotfiles/.config/nvim/init.lua", tar.TypeReg, false},
		{"dotfiles/a/../.bashrc", tar.TypeReg, false},
		{"dotfiles/../escaped", tar.TypeReg, true},
		{"dotfiles/.config/../../escaped", tar.TypeReg, true},
		{"dotfiles//etc/passwd", tar.TypeReg, true},
		{"dotfiles/", tar.TypeReg, true},
		{"dotfiles/", tar.TypeDir, false},
		{"dotfiles/../escaped", tar.TypeSymlink, false}, // never written, so not checked
		{"unified_backup.json", tar.TypeReg, false},
		{"automation/systemd/backup.service", tar.TypeReg, false},
	}
	for _, tt := range tests {
		err := checkEntry(&tar.Header{Name: tt.name, Typeflag: tt.typeflag})
		if (err != nil) != tt.wantErr {
			t.Errorf("checkEntry(%q, type %q) error = %v, want error %v", tt.name, tt.typeflag, err, tt.wantErr)
		}
	}
}

// encryptedKey encrypts data as backup would store it.
func encryptedKey(t *testing.T, path, data string, config *EncryptionConfig) domain.EncryptedKey {
	t.Helper()
	plain := filepath.Join(t.TempDir(), "plain")
	testutil.WriteFile(t, plain, data, 0o600)
	encoded, err := EncryptFile(plain, config)
	if err != nil {
		t.Fatal(err)
	}
	return domain.EncryptedKey{OriginalPath: path, EncryptedData: encoded, Permissions: 0o4600}
}

func TestWarnAboutTarget(t *testing.T) {
	aur := map[string][]string{"official_packages": {"vim"}, "yay_packages": {"visual-studio-code-bin"}}
	tests := []struct {
		name         string
		source       string
		packages     map[string][]string
		target       string
		wantWarnings int
	}{
		{"same family", "arch", aur, "arch", 0},
		{"another family", "debian", nil, "fedora", 1},
		{"another family with AUR packages", "arch", aur, "debian", 2},
		{"unknown target", "arch", aur, "unknown", 1},
		{"no target family", "arch", aur, "", 1},
		{"older archive without AUR packages", "arch", map[string][]string{"yay_packages": {"", " "}}, "debian", 1},
		// The script leaves these out off Arch, so there is nothing to warn about.
		{"only yay in the AUR list", "arch", map[string][]string{"yay_packages": {"yay-bin"}}, "debian", 1},
		{"snapd for the snaps", "arch", map[string][]string{"yay_packages": {"snapd"}, "snap_packages": {"spotify"}}, "debian", 1},
		// Without a known source family there are no official packages to translate.
		{"unknown source", "unknown", nil, "fedora", 0},
		{"no source family", "", nil, "fedora", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rm := &RestoreManager{backupData: &UnifiedBackupData{
				Packages: tt.packages,
				Distro:   domain.Distro{BaseDistro: tt.source},
			}}
			rm.warnAboutTarget(domain.Distro{BaseDistro: tt.target})
			if rm.warnings != tt.wantWarnings {
				t.Errorf("warnings = %d, want %d", rm.warnings, tt.wantWarnings)
			}
		})
	}
}

func TestDecryptKeys(t *testing.T) {
	params := testParams()
	config := &EncryptionConfig{Key: DeriveKey(passphrase, params)}
	goodKeys := map[string]domain.EncryptedKey{
		"b": encryptedKey(t, "/home/alice/.ssh/id_rsa", "rsa key", config),
		"a": encryptedKey(t, "/home/alice/.gnupg/private-keys-v1.d/x.key", "gpg key", config),
	}
	damaged := map[string]domain.EncryptedKey{
		"good": goodKeys["a"],
		"bad":  {OriginalPath: "/home/alice/.ssh/id_bad", EncryptedData: "bm90IGEgcmVhbCBrZXkgYXQgYWxsIQ=="},
	}

	t.Run("right passphrase", func(t *testing.T) {
		rm := &RestoreManager{backupData: &UnifiedBackupData{EncryptedKeys: goodKeys, KeyDerivationParams: params}}
		keys, err := rm.decryptKeys(passphrase)
		if err != nil {
			t.Fatalf("decryptKeys: %v", err)
		}
		want := []decryptedKey{
			{path: "/home/alice/.gnupg/private-keys-v1.d/x.key", mode: 0o600, data: []byte("gpg key")},
			{path: "/home/alice/.ssh/id_rsa", mode: 0o600, data: []byte("rsa key")},
		}
		if len(keys) != len(want) {
			t.Fatalf("got %d keys, want %d", len(keys), len(want))
		}
		for i := range want {
			if keys[i].path != want[i].path || keys[i].mode != want[i].mode || string(keys[i].data) != string(want[i].data) {
				t.Errorf("key %d = {%s %v %q}, want {%s %v %q}", i, keys[i].path, keys[i].mode, keys[i].data, want[i].path, want[i].mode, want[i].data)
			}
		}
	})

	errorCases := map[string]struct {
		keys       map[string]domain.EncryptedKey
		passphrase string
	}{
		"wrong passphrase": {goodKeys, "not the passphrase"},
		"one damaged key":  {damaged, passphrase},
	}
	for name, tt := range errorCases {
		t.Run(name, func(t *testing.T) {
			rm := &RestoreManager{backupData: &UnifiedBackupData{EncryptedKeys: tt.keys, KeyDerivationParams: params}}
			keys, err := rm.decryptKeys(tt.passphrase)
			if err == nil || !strings.Contains(err.Error(), "wrong passphrase or damaged backup") {
				t.Errorf("decryptKeys error = %v, want a wrong-passphrase error", err)
			}
			if keys != nil {
				t.Errorf("decryptKeys returned %d keys along with the error", len(keys))
			}
		})
	}

	t.Run("damaged key settings", func(t *testing.T) {
		broken := &domain.KeyDerivationParams{Salt: params.Salt}
		rm := &RestoreManager{backupData: &UnifiedBackupData{EncryptedKeys: goodKeys, KeyDerivationParams: broken}}
		if _, err := rm.decryptKeys(passphrase); err == nil || !strings.Contains(err.Error(), "damaged backup") {
			t.Errorf("decryptKeys error = %v, want a damaged-backup error", err)
		}
	})

	skipCases := map[string]struct {
		data         *UnifiedBackupData
		wantWarnings int
	}{
		"no keys":                {&UnifiedBackupData{KeyDerivationParams: params}, 0},
		"old archive, no params": {&UnifiedBackupData{EncryptedKeys: goodKeys}, 1},
		"no keys and no params":  {&UnifiedBackupData{}, 0},
	}
	for name, tt := range skipCases {
		t.Run(name, func(t *testing.T) {
			rm := &RestoreManager{backupData: tt.data}
			keys, err := rm.decryptKeys("anything")
			if err != nil || keys != nil {
				t.Errorf("decryptKeys = %v, %v; want no keys and no error", keys, err)
			}
			if rm.warnings != tt.wantWarnings {
				t.Errorf("warnings = %d, want %d", rm.warnings, tt.wantWarnings)
			}
		})
	}
}

func TestWriteKeys(t *testing.T) {
	testutil.Umask(t, 0o022)
	home := t.TempDir()
	blocker := filepath.Join(home, "not-a-folder")
	testutil.WriteFile(t, blocker, "", 0o600)
	existing := filepath.Join(home, ".ssh", "id_rsa")
	testutil.WriteFile(t, existing, "old key", 0o644)

	rm := &RestoreManager{}
	restored := rm.writeKeys([]decryptedKey{
		{path: filepath.Join(home, ".gnupg", "private-keys-v1.d", "x.key"), mode: 0o600, data: []byte("gpg")},
		{path: filepath.Join(home, ".ssh", "id_ed25519.pub"), mode: 0o644, data: []byte("pub")},
		{path: existing, mode: 0o600, data: []byte("new key")},
		{path: filepath.Join(blocker, "id_rsa"), mode: 0o600, data: []byte("rsa")},
	})
	if restored != 3 || rm.warnings != 1 {
		t.Errorf("writeKeys restored %d with %d warnings, want 3 and 1", restored, rm.warnings)
	}
	if got := testutil.ReadFile(t, existing); got != "new key" {
		t.Errorf("existing key = %q, want it overwritten", got)
	}
	modes := map[string]os.FileMode{
		".gnupg":                         0o700,
		".gnupg/private-keys-v1.d":       0o700,
		".gnupg/private-keys-v1.d/x.key": 0o600,
		".ssh":                           0o700,
		".ssh/id_ed25519.pub":            0o644,
		".ssh/id_rsa":                    0o600,
	}
	for rel, want := range modes {
		info, err := os.Stat(filepath.Join(home, rel))
		if err != nil {
			t.Error(err)
			continue
		}
		if info.Mode().Perm() != want {
			t.Errorf("~/%s mode = %v, want %v", rel, info.Mode().Perm(), want)
		}
	}
}

func TestRestoreDotfiles(t *testing.T) {
	testutil.Umask(t, 0o022)
	home := testutil.FakeHome(t)
	tarball := filepath.Join(t.TempDir(), "backup.tar.gz")
	testutil.WriteTarGz(t, tarball, []testutil.TarEntry{
		{Name: "unified_backup.json", Body: "{}"},
		{Name: "dotfiles/", Typeflag: tar.TypeDir},
		{Name: "dotfiles/.bashrc", Mode: 0o644, Body: "bashrc"},
		{Name: "dotfiles/.config/app/settings", Mode: 0o4755, Body: "settings"},
		{Name: "dotfiles/.evil", Typeflag: tar.TypeSymlink, Body: "/etc/passwd"},
		{Name: "automation/cron/root", Mode: 0o600, Body: "not a dotfile"},
	})

	rm := &RestoreManager{}
	restored, err := rm.restoreDotfiles(tarball)
	if err != nil {
		t.Fatalf("restoreDotfiles: %v", err)
	}
	if restored != 2 || rm.warnings != 0 {
		t.Errorf("restoreDotfiles restored %d with %d warnings, want 2 and 0", restored, rm.warnings)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".config", "app", "settings")); got != "settings" {
		t.Errorf("settings = %q", got)
	}
	info, err := os.Stat(filepath.Join(home, ".config", "app", "settings"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != 0o755 {
		t.Errorf("settings mode = %v, want 0755 without the setuid bit", info.Mode())
	}
	assertMissing(t,
		filepath.Join(home, ".evil"),
		filepath.Join(home, "unified_backup.json"),
		filepath.Join(home, "automation", "cron", "root"),
	)
}

func TestRestoreDotfilesReplacesFiles(t *testing.T) {
	home := testutil.FakeHome(t)
	// A second name for the old file, like a program that has it open or mapped.
	testutil.WriteFile(t, filepath.Join(home, ".bashrc"), "old bashrc", 0o644)
	opened := filepath.Join(t.TempDir(), "opened")
	if err := os.Link(filepath.Join(home, ".bashrc"), opened); err != nil {
		t.Fatal(err)
	}
	// A link into a dotfiles repository stays a link.
	repoFile := filepath.Join(home, "dotfiles", "vimrc")
	testutil.WriteFile(t, repoFile, "old vimrc", 0o600)
	if err := os.Symlink(repoFile, filepath.Join(home, ".vimrc")); err != nil {
		t.Fatal(err)
	}
	// A folder where the backup has a file can't be replaced.
	if err := os.MkdirAll(filepath.Join(home, ".profile", "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A name near the 255-byte limit.
	longName := ".config/app/" + strings.Repeat("n", 250)
	tarball := filepath.Join(t.TempDir(), "backup.tar.gz")
	testutil.WriteTarGz(t, tarball, []testutil.TarEntry{
		{Name: "dotfiles/.bashrc", Mode: 0o600, Body: "new bashrc"},
		{Name: "dotfiles/.vimrc", Mode: 0o644, Body: "new vimrc"},
		{Name: "dotfiles/.profile", Mode: 0o644, Body: "new profile"},
		{Name: "dotfiles/" + longName, Mode: 0o600, Body: "long"},
	})

	rm := &RestoreManager{}
	restored, err := rm.restoreDotfiles(tarball)
	if err != nil {
		t.Fatalf("restoreDotfiles: %v", err)
	}
	if restored != 3 || rm.warnings != 1 {
		t.Errorf("restoreDotfiles restored %d with %d warnings, want 3 and 1", restored, rm.warnings)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, longName)); got != "long" {
		t.Errorf("file with a long name = %q", got)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".bashrc")); got != "new bashrc" {
		t.Errorf(".bashrc = %q, want the restored one", got)
	}
	if got := testutil.ReadFile(t, opened); got != "old bashrc" {
		t.Errorf("the old .bashrc changed to %q; it should have been replaced, not written into", got)
	}
	if target, err := os.Readlink(filepath.Join(home, ".vimrc")); err != nil || target != repoFile {
		t.Errorf(".vimrc links to (%q, %v), want %q", target, err, repoFile)
	}
	info, err := os.Stat(repoFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ReadFile(t, repoFile); got != "new vimrc" || info.Mode() != 0o644 {
		t.Errorf("the linked vimrc = %q mode %v, want the restored one with mode 0644", got, info.Mode())
	}
	// No temporary files are left behind, even for the file that failed.
	for _, dir := range []string{home, filepath.Join(home, "dotfiles")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.Contains(entry.Name(), ".sysreplicate-") {
				t.Errorf("temporary file %s left in %s", entry.Name(), dir)
			}
		}
	}
}

func TestRestoreDotfilesRejectsPathsOutsideHome(t *testing.T) {
	home := testutil.FakeHome(t)
	tarball := filepath.Join(t.TempDir(), "backup.tar.gz")
	testutil.WriteTarGz(t, tarball, []testutil.TarEntry{
		{Name: "dotfiles/../escaped.txt", Mode: 0o644, Body: "outside"},
		{Name: "dotfiles/.bashrc", Mode: 0o644, Body: "after the bad entry"},
	})

	restored, err := (&RestoreManager{}).restoreDotfiles(tarball)
	if err == nil || !strings.Contains(err.Error(), "unsafe archive entry") {
		t.Errorf("restoreDotfiles error = %v, want an unsafe-entry error", err)
	}
	if restored != 0 {
		t.Errorf("restoreDotfiles restored %d files, want 0", restored)
	}
	assertMissing(t, filepath.Join(filepath.Dir(home), "escaped.txt"), filepath.Join(home, ".bashrc"))
}

func TestRestoreDotfilesWithoutHome(t *testing.T) {
	t.Setenv("HOME", "")
	tarball := filepath.Join(t.TempDir(), "backup.tar.gz")
	testutil.WriteTarGz(t, tarball, []testutil.TarEntry{{Name: "dotfiles/.bashrc", Mode: 0o644, Body: "x"}})
	testutil.WorkDir(t)

	if _, err := (&RestoreManager{}).restoreDotfiles(tarball); err == nil {
		t.Error("restoreDotfiles without $HOME returned no error")
	}
	assertMissing(t, ".bashrc")
}
