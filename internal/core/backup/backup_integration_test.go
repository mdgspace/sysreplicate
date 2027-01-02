package backup

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/core/automation"
	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

const passphrase = "correct horse battery staple"

// homeFile is a file in the fake home that a backup must bring back unchanged.
type homeFile struct {
	rel     string
	content string
	mode    os.FileMode
	keyType string // for keys: "ssh", "gpg" or "custom"
}

// The secrets all contain TOP-SECRET, so a test can check none leaks in plain text.
var (
	fixtureKeys = []homeFile{
		{".ssh/id_ed25519", "-----BEGIN OPENSSH PRIVATE KEY-----\nTOP-SECRET-SSH\n-----END OPENSSH PRIVATE KEY-----\n", 0o600, "ssh"},
		{".ssh/id_ed25519.pub", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5 alice@old-laptop\n", 0o644, "ssh"},
		{".ssh/config", "Host github.com\n  IdentityFile ~/.ssh/id_ed25519\n", 0o600, "ssh"},
		{".ssh/known_hosts", "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5\n", 0o644, "ssh"},
		{".ssh/work", "-----BEGIN OPENSSH PRIVATE KEY-----\nTOP-SECRET-WORK\n-----END OPENSSH PRIVATE KEY-----\n", 0o600, "ssh"},
		{".ssh/config.d/work.conf", "Host work\n  IdentityFile ~/.ssh/work\n", 0o600, "ssh"},
		{".ssh/notes.txt", "rotate the work key in March\n", 0o600, "ssh"},
		{".gnupg/gpg.conf", "use-agent\n", 0o600, "gpg"},
		{".gnupg/private-keys-v1.d/0123456789ABCDEF.key", "TOP-SECRET-GPG\x00\x01\x02", 0o600, "gpg"},
		{".gnupg/public-keys.d/pubring.db", "SQLite format 3\x00public keys", 0o600, "gpg"},
		{".gnupg/trustdb.gpg", "\x01gpg\x03trust", 0o600, "gpg"},
		{".gnupg/openpgp-revocs.d/0123456789ABCDEF.rev", "-----BEGIN PGP PUBLIC KEY BLOCK-----\n", 0o600, "gpg"},
		{"work-keys/server.pem", "-----BEGIN PRIVATE KEY-----\nTOP-SECRET-PEM\n", 0o600, "custom"},
	}
	fixtureDotfiles = []homeFile{
		{".bashrc", "export EDITOR=vim\nalias ll='ls -l'\n", 0o644, ""},
		{".gitconfig", "[user]\n\tname = Alice\n", 0o644, ""},
		{".vimrc", "set number\n", 0o600, ""},
		{".config/nvim/init.lua", "vim.o.number = true\n", 0o640, ""},
		{".config/dconf/user", "GVariant\x00\x01\x02", 0o600, ""},
	}
	// Left out of every backup: a cache and a browser's logins.
	fixtureExcluded = []homeFile{
		{".config/Code/Cache/data_0", "cached", 0o600, ""},
		{".config/google-chrome/Default/Cookies", "SQLite format 3\x00cookies", 0o600, ""},
	}
	// Backed up only when the user says yes. The zsh history is binary, to
	// check those are backed up like any other file.
	fixtureSensitive = []homeFile{
		{".zsh_history", ": 1700000000:0;ls\x00", 0o600, ""},
		{".local/share/fish/fish_history", "- cmd: ls\n  when: 1700000000\n", 0o600, ""},
		{".npmrc", "//registry.npmjs.org/:_authToken=npm_token\n", 0o600, ""},
	}
)

// customKeyPaths is what the user types at the "extra key locations" prompt.
var customKeyPaths = []string{"~/work-keys"}

func fixtureAutomation() *domain.AutomationData {
	return &domain.AutomationData{
		SystemDServices: []domain.SystemDUnit{{
			Name: "backup.service", Path: "/etc/systemd/system/backup.service",
			Content: "[Service]\nExecStart=/usr/local/bin/backup\n", UnitType: "service", IsEnabled: true,
		}},
		SystemDTimers: []domain.SystemDUnit{},
		UserCronjobs: []domain.Cronjob{{
			Content: "0 * * * * echo hi\n", Type: "user",
		}},
		SystemCronjobs: []domain.Cronjob{},
	}
}

// Fake package managers for an Arch host with Flatpak and Snap installed.
var fakePackageManagers = map[string]string{
	"pacman": `#!/bin/sh
case "$1" in
  -Qqen) printf 'base\nvim\n' ;;
  -Qqem) printf 'visual-studio-code-bin\n' ;;
esac
`,
	"flatpak": "#!/bin/sh\nprintf 'flathub\\torg.mozilla.firefox\\n'\n",
	"snap":    "#!/bin/sh\nprintf 'Name Version Rev Tracking Publisher Notes\\nfirefox 129.0 4650 latest/stable mozilla -\\n'\n",
}

var wantPackages = map[string][]string{
	"official_packages": {"base", "vim"},
	"yay_packages":      {"visual-studio-code-bin"},
	"flatpak_packages":  {"flathub\torg.mozilla.firefox"},
	"snap_packages":     {"firefox"},
}

// backupHostDistro is the distro the fake backup host reports.
var backupHostDistro = domain.Distro{ID: "manjaro", BaseDistro: "arch", VersionID: "25.0.1"}

// stubHostSteps replaces the backup steps that read the host: distro detection
// reports backupHostDistro, and automation detection returns data.
func stubHostSteps(t *testing.T, data *domain.AutomationData) {
	t.Helper()
	savedDetect, savedAutomation := detectDistro, runAutomationBackup
	detectDistro = func() domain.Distro { return backupHostDistro }
	runAutomationBackup = func(_ *UnifiedBackupManager, backupData *UnifiedBackupData) error {
		if err := automation.NewAutomationManager().ValidateAutomationData(data); err != nil {
			return err
		}
		backupData.Automation = data
		return nil
	}
	t.Cleanup(func() { detectDistro, runAutomationBackup = savedDetect, savedAutomation })
}

func writeHomeFiles(t *testing.T, home string, files []homeFile) {
	t.Helper()
	for _, f := range files {
		testutil.WriteFile(t, filepath.Join(home, f.rel), f.content, f.mode)
	}
}

// writeFixtureHome fills home with keys and dotfiles, plus GnuPG runtime files
// and files under ~/.config that a backup must leave out.
func writeFixtureHome(t *testing.T, home string) {
	t.Helper()
	writeHomeFiles(t, home, fixtureKeys)
	writeHomeFiles(t, home, fixtureDotfiles)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "random_seed"), "seed", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "public-keys.d", "pubring.db.lock"), "", 0o600)
	if err := syscall.Mkfifo(filepath.Join(home, ".gnupg", "S.gpg-agent"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeHomeFiles(t, home, fixtureSensitive)
	writeHomeFiles(t, home, fixtureExcluded)
}

// setupBackupHost makes a hermetic machine for a unified backup: a fake home
// and working folder, a fixed umask, fake package managers and stubbed host
// steps. It returns the home folder.
func setupBackupHost(t *testing.T) string {
	t.Helper()
	testutil.Umask(t, 0o022)
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	t.Setenv("USER", "alice")
	testutil.FakePATH(t, fakePackageManagers)
	stubHostSteps(t, fixtureAutomation())
	writeFixtureHome(t, home)
	return home
}

// onlyFile returns the one file matching pattern, failing if there are more or none.
func onlyFile(t *testing.T, pattern string) string {
	t.Helper()
	matches, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("want exactly one %s, found %q", pattern, matches)
	}
	abs, err := filepath.Abs(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// createUnifiedBackup runs a full backup and returns the tarball's path.
func createUnifiedBackup(t *testing.T) string {
	t.Helper()
	if err := NewUnifiedBackupManager().CreateUnifiedBackup(customKeyPaths, passphrase, false); err != nil {
		t.Fatalf("CreateUnifiedBackup: %v", err)
	}
	return onlyFile(t, "dist/unified-backup-*.tar.gz")
}

// wipeHome deletes everything a restore should bring back, like a fresh install.
func wipeHome(t *testing.T, home string) {
	t.Helper()
	for _, rel := range []string{".ssh", ".gnupg", "work-keys", ".bashrc", ".gitconfig", ".vimrc", ".zsh_history", ".local", ".npmrc", ".config"} {
		if err := os.RemoveAll(filepath.Join(home, rel)); err != nil {
			t.Fatal(err)
		}
	}
}

func assertRestored(t *testing.T, home string, files []homeFile) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(home, f.rel)
		info, err := os.Lstat(path)
		if err != nil {
			t.Errorf("%s not restored: %v", f.rel, err)
			continue
		}
		if got := testutil.ReadFile(t, path); got != f.content {
			t.Errorf("%s restored as %q, want %q", f.rel, got, f.content)
		}
		if info.Mode() != f.mode {
			t.Errorf("%s restored with mode %v, want %v", f.rel, info.Mode(), f.mode)
		}
	}
}

func assertMissing(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists (err %v), want it missing", path, err)
		}
	}
}

func TestIntegrationUnifiedBackupRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupBackupHost(t)
	tarball := createUnifiedBackup(t)

	entries := testutil.TarEntryMap(t, tarball)
	jsonBody := entries["unified_backup.json"].Body
	if entries["integrity.hash"].Body != hashOf(t, jsonBody) {
		t.Errorf("integrity.hash = %q, want the SHA-256 of unified_backup.json", entries["integrity.hash"].Body)
	}
	if strings.Contains(jsonBody, "TOP-SECRET") {
		t.Error("unified_backup.json holds a key in plain text")
	}
	// Dotfiles are only files in the archive, not text in the JSON as well.
	if strings.Contains(jsonBody, "alias ll=") {
		t.Error("unified_backup.json holds the contents of .bashrc")
	}

	var data UnifiedBackupData
	if err := json.Unmarshal([]byte(jsonBody), &data); err != nil {
		t.Fatalf("unified_backup.json doesn't parse: %v", err)
	}
	t.Run("archive contents", func(t *testing.T) {
		if data.Distro != backupHostDistro {
			t.Errorf("distro = %#v, want %#v", data.Distro, backupHostDistro)
		}
		// Older versions read the distro and family from the top level.
		var fields map[string]any
		if err := json.Unmarshal([]byte(jsonBody), &fields); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{"distro": "manjaro", "base_distro": "arch", "distro_version_id": "25.0.1"} {
			if fields[key] != want {
				t.Errorf("%s = %v, want %q", key, fields[key], want)
			}
		}
		if data.SystemInfo.Username != "alice" || data.SystemInfo.OS != "linux" {
			t.Errorf("system info = %+v", data.SystemInfo)
		}
		if !reflect.DeepEqual(data.Packages, wantPackages) {
			t.Errorf("packages = %q, want %q", data.Packages, wantPackages)
		}
		if !reflect.DeepEqual(data.Automation, fixtureAutomation()) {
			t.Errorf("automation = %+v, want %+v", data.Automation, fixtureAutomation())
		}

		key := DeriveKey(passphrase, data.KeyDerivationParams)
		byPath := make(map[string]domain.EncryptedKey)
		for _, encrypted := range data.EncryptedKeys {
			byPath[encrypted.OriginalPath] = encrypted
		}
		if len(byPath) != len(fixtureKeys) {
			t.Errorf("archive holds %d keys, want %d", len(byPath), len(fixtureKeys))
		}
		for _, f := range fixtureKeys {
			encrypted, ok := byPath[filepath.Join(home, f.rel)]
			if !ok {
				t.Errorf("%s not in the archive", f.rel)
				continue
			}
			plain, err := (&RestoreManager{}).decryptData(encrypted.EncryptedData, &EncryptionConfig{Key: key})
			if err != nil || string(plain) != f.content {
				t.Errorf("%s decrypts to (%q, %v), want %q", f.rel, plain, err, f.content)
			}
			if encrypted.KeyType != f.keyType || os.FileMode(encrypted.Permissions) != f.mode {
				t.Errorf("%s recorded as type %q mode %v, want %q %v",
					f.rel, encrypted.KeyType, os.FileMode(encrypted.Permissions), f.keyType, f.mode)
			}
		}

		for _, f := range fixtureDotfiles {
			entry, ok := entries["dotfiles/"+f.rel]
			if !ok || entry.Body != f.content || entry.Mode != int64(f.mode) {
				t.Errorf("dotfiles/%s = %+v, want %q mode %o", f.rel, entry, f.content, f.mode)
			}
		}
		for _, f := range fixtureSensitive {
			if _, ok := entries["dotfiles/"+f.rel]; ok {
				t.Errorf("dotfiles/%s is in the backup, but the user didn't choose shell history and .npmrc", f.rel)
			}
		}
		for _, f := range fixtureExcluded {
			if _, ok := entries["dotfiles/"+f.rel]; ok {
				t.Errorf("dotfiles/%s is in the backup", f.rel)
			}
		}

		automationFiles := map[string]string{
			"automation/systemd/backup.service": fixtureAutomation().SystemDServices[0].Content,
			"automation/cron/user-crontab":      fixtureAutomation().UserCronjobs[0].Content,
		}
		for name, content := range automationFiles {
			if entries[name].Body != content {
				t.Errorf("%s = %q, want %q", name, entries[name].Body, content)
			}
		}
	})

	wipeHome(t, home)
	if err := NewRestoreManager().RestoreFromBackup(tarball, passphrase, backupHostDistro); err != nil {
		t.Fatalf("RestoreFromBackup: %v", err)
	}

	t.Run("keys and dotfiles restored", func(t *testing.T) {
		assertRestored(t, home, fixtureKeys)
		assertRestored(t, home, fixtureDotfiles)
	})

	t.Run("install script", func(t *testing.T) {
		lines := strings.Split(testutil.ReadFile(t, domain.RestoreScriptPath), "\n")
		for _, want := range []string{
			"#!/bin/bash",
			"set -- 'base' 'vim'",
			`if ! sudo pacman -S --needed --noconfirm "$@"; then`,
			"    yay -S --needed --noconfirm 'visual-studio-code-bin' || add_failed 'visual-studio-code-bin'",
			"  sudo flatpak install --noninteractive 'flathub' 'org.mozilla.firefox' || add_failed 'org.mozilla.firefox'",
			"  sudo snap install 'firefox' || add_failed 'firefox'",
			`sudo install -D -m 0644 "$automation_dir"/'systemd/backup.service' '/etc/systemd/system/backup.service' || true`,
			"sudo systemctl daemon-reload || true",
			"sudo systemctl enable --now 'backup.service' || true",
			`if [ "$(id -u)" -ne 0 ]; then crontab "$automation_dir"/'cron/user-crontab' || true; else echo 'Skipped your crontab: run this script as yourself, not with sudo, to restore it.'; fi`,
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("install script has no line %q:\n%s", want, strings.Join(lines, "\n"))
			}
		}
	})
}

// captureStdout returns what fn printed on stdout. fn must not call t methods,
// since their output would be captured too.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdout")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = f
	func() {
		defer func() { os.Stdout = saved }()
		fn()
	}()
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return testutil.ReadFile(t, path)
}

func TestIntegrationUnifiedBackupSensitiveDotfiles(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupBackupHost(t)
	if err := NewUnifiedBackupManager().CreateUnifiedBackup(customKeyPaths, passphrase, true); err != nil {
		t.Fatalf("CreateUnifiedBackup: %v", err)
	}
	tarball := onlyFile(t, "dist/unified-backup-*.tar.gz")

	entries := testutil.TarEntryMap(t, tarball)
	for _, f := range fixtureSensitive {
		entry, ok := entries["dotfiles/"+f.rel]
		if !ok || entry.Body != f.content || entry.Mode != int64(f.mode) {
			t.Errorf("dotfiles/%s = %+v, want %q mode %o", f.rel, entry, f.content, f.mode)
		}
	}

	wipeHome(t, home)
	if err := NewRestoreManager().RestoreFromBackup(tarball, passphrase, backupHostDistro); err != nil {
		t.Fatalf("RestoreFromBackup: %v", err)
	}
	assertRestored(t, home, fixtureSensitive)
}

func TestIntegrationUnifiedBackupKeysUnderConfig(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupBackupHost(t)
	testutil.WriteFile(t, filepath.Join(home, ".config", "app", "keys", "id_app"), "TOP-SECRET-APP", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".config", "sops", "age", "keys.txt"), "TOP-SECRET-AGE", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".config", "gcloud", "credentials.db"), "TOP-SECRET-GCLOUD", 0o600)

	var err error
	stdout := captureStdout(t, func() {
		err = NewUnifiedBackupManager().CreateUnifiedBackup([]string{"~/.config/app/keys", "~/.config/sops/age"}, passphrase, false)
	})
	if err != nil {
		t.Fatalf("CreateUnifiedBackup: %v", err)
	}
	entries := testutil.TarEntryMap(t, onlyFile(t, "dist/unified-backup-*.tar.gz"))

	// Keys the user added under ~/.config are only in the archive encrypted.
	for name, entry := range entries {
		if strings.Contains(entry.Body, "TOP-SECRET") {
			t.Errorf("%s holds a secret in plain text", name)
		}
	}
	var data UnifiedBackupData
	if err := json.Unmarshal([]byte(entries["unified_backup.json"].Body), &data); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".config/app/keys/id_app", ".config/sops/age/keys.txt"} {
		if _, ok := data.EncryptedKeys[filepath.Join(home, rel)]; !ok {
			t.Errorf("%s isn't among the encrypted keys", rel)
		}
	}
	if want := "Warning: skipped ~/.config/gcloud: it holds credentials; add it as an extra key location to back it up encrypted\n"; !strings.Contains(stdout, want) {
		t.Errorf("output has no %q:\n%s", want, stdout)
	}
	if strings.Contains(stdout, "skipped ~/.config/sops") {
		t.Errorf("warned about a credential folder the user added as keys:\n%s", stdout)
	}
	if want := "  - ~/.config: 2 file(s), 1 KiB\n"; !strings.Contains(stdout, want) {
		t.Errorf("output has no %q:\n%s", want, stdout)
	}
}

func TestIntegrationUnifiedBackupWarnsAboutMissingPackageLists(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	setupBackupHost(t)
	fakes := maps.Clone(fakePackageManagers)
	fakes["pacman"] = "#!/bin/sh\necho 'error: failed to initialize alpm library' >&2\nexit 1\n"
	testutil.FakePATH(t, fakes)

	var err error
	stdout := captureStdout(t, func() {
		err = NewUnifiedBackupManager().CreateUnifiedBackup(customKeyPaths, passphrase, false)
	})
	if err != nil {
		t.Fatalf("CreateUnifiedBackup: %v", err)
	}

	for _, want := range []string{
		"Warning: listing official_packages: pacman -Qqen: exit status 1: error: failed to initialize alpm library\n",
		"Warning: listing yay_packages: pacman -Qqem: exit status 1: error: failed to initialize alpm library\n",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout doesn't contain %q:\n%s", want, stdout)
		}
	}
	var data UnifiedBackupData
	jsonBody := testutil.TarEntryMap(t, onlyFile(t, "dist/unified-backup-*.tar.gz"))["unified_backup.json"].Body
	if err := json.Unmarshal([]byte(jsonBody), &data); err != nil {
		t.Fatalf("unified_backup.json doesn't parse: %v", err)
	}
	want := map[string][]string{
		"flatpak_packages": wantPackages["flatpak_packages"],
		"snap_packages":    wantPackages["snap_packages"],
	}
	if !reflect.DeepEqual(data.Packages, want) {
		t.Errorf("packages = %q, want %q", data.Packages, want)
	}
}

func TestIntegrationRestoreRejectsTamperedBackup(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupBackupHost(t)
	tarball := createUnifiedBackup(t)
	wipeHome(t, home)

	entries := testutil.ReadTarGz(t, tarball)
	tamperedJSON := false
	for i, entry := range entries {
		if entry.Name == "unified_backup.json" && strings.Count(entry.Body, `"distro": "manjaro"`) == 1 {
			entries[i].Body = strings.Replace(entry.Body, `"distro": "manjaro"`, `"distro": "evilos"`, 1)
			tamperedJSON = true
		}
	}
	if !tamperedJSON {
		t.Fatal(`unified_backup.json has no single "distro": "manjaro" to tamper with`)
	}
	tampered := filepath.Join(t.TempDir(), "tampered.tar.gz")
	testutil.WriteTarGz(t, tampered, entries)

	err := NewRestoreManager().RestoreFromBackup(tampered, passphrase, backupHostDistro)
	if err == nil || !strings.Contains(err.Error(), "integrity check failed") {
		t.Fatalf("RestoreFromBackup(tampered) error = %v, want an integrity error", err)
	}
	assertMissing(t,
		filepath.Join(home, ".bashrc"),
		filepath.Join(home, ".ssh", "id_ed25519"),
		domain.RestoreScriptPath,
	)
}

func TestIntegrationRestoreWrongPassphrase(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	home := setupBackupHost(t)
	tarball := createUnifiedBackup(t)
	wipeHome(t, home)
	bashrc := filepath.Join(home, ".bashrc")
	testutil.WriteFile(t, bashrc, "# set up on the new machine\n", 0o644)

	err := NewRestoreManager().RestoreFromBackup(tarball, "wrong passphrase", backupHostDistro)
	if err == nil || !strings.Contains(err.Error(), "wrong passphrase") {
		t.Fatalf("RestoreFromBackup(wrong passphrase) error = %v, want a wrong-passphrase error", err)
	}
	if got := testutil.ReadFile(t, bashrc); got != "# set up on the new machine\n" {
		t.Errorf("restore with the wrong passphrase overwrote .bashrc with %q", got)
	}
	assertMissing(t,
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".gnupg"),
		domain.RestoreScriptPath,
	)
}

func TestIntegrationRestoreOldArchiveWithoutKeyParams(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)

	payload, err := json.Marshal(&UnifiedBackupData{
		Distro:        domain.Distro{BaseDistro: "arch"},
		EncryptedKeys: map[string]domain.EncryptedKey{"id_ed25519": {OriginalPath: filepath.Join(home, ".ssh", "id_ed25519"), EncryptedData: "c2VjcmV0", Permissions: 0o600}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tarball := filepath.Join(t.TempDir(), "old.tar.gz")
	testutil.WriteTarGz(t, tarball, []testutil.TarEntry{
		{Name: "unified_backup.json", Body: string(payload)},
		{Name: "dotfiles/.bashrc", Mode: 0o644, Body: "# old bashrc\n"},
	})

	rm := NewRestoreManager()
	if err := rm.RestoreFromBackup(tarball, "any passphrase", backupHostDistro); err != nil {
		t.Fatalf("RestoreFromBackup(old archive): %v", err)
	}
	if got := testutil.ReadFile(t, filepath.Join(home, ".bashrc")); got != "# old bashrc\n" {
		t.Errorf(".bashrc = %q, want the archived one", got)
	}
	if _, err := os.Stat(domain.RestoreScriptPath); err != nil {
		t.Errorf("install script not generated: %v", err)
	}
	assertMissing(t, filepath.Join(home, ".ssh", "id_ed25519"))
	if rm.warnings != 1 {
		t.Errorf("warnings = %d, want 1 for the skipped keys", rm.warnings)
	}
}

func TestIntegrationRestoreKeyFolderModes(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	home := setupBackupHost(t)
	tarball := createUnifiedBackup(t)
	wipeHome(t, home)
	if err := NewRestoreManager().RestoreFromBackup(tarball, passphrase, backupHostDistro); err != nil {
		t.Fatalf("RestoreFromBackup: %v", err)
	}
	for _, dir := range []string{".ssh", ".gnupg"} {
		info, err := os.Stat(filepath.Join(home, dir))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Errorf("~/%s restored with mode %v, want 0700", dir, info.Mode().Perm())
		}
	}
}

func TestIntegrationRestoreRejectsPathsOutsideHome(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	t.Run("dot-dot", func(t *testing.T) {
		home := craftedRestoreHome(t)
		escaped := filepath.Join(filepath.Dir(home), "escaped.txt")
		assertCraftedEntryRejected(t, home, "dotfiles/../escaped.txt", escaped)
	})
	t.Run("absolute path", func(t *testing.T) {
		home := craftedRestoreHome(t)
		absolute := filepath.Join(filepath.Dir(home), "escaped.txt")
		assertCraftedEntryRejected(t, home, "dotfiles/"+absolute, absolute, filepath.Join(home, absolute))
	})
}

func craftedRestoreHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	testutil.WorkDir(t)
	return home
}

// assertCraftedEntryRejected restores an archive holding a good dotfile and then
// entryName, and checks that the restore fails without writing anything.
func assertCraftedEntryRejected(t *testing.T, home, entryName string, mustNotExist ...string) {
	t.Helper()
	payload, err := json.Marshal(&UnifiedBackupData{Distro: domain.Distro{BaseDistro: "arch"}, KeyDerivationParams: testParams()})
	if err != nil {
		t.Fatal(err)
	}
	crafted := filepath.Join(t.TempDir(), "crafted.tar.gz")
	testutil.WriteTarGz(t, crafted, []testutil.TarEntry{
		{Name: "integrity.hash", Body: hashOf(t, string(payload))},
		{Name: "unified_backup.json", Body: string(payload)},
		{Name: "dotfiles/.bashrc", Mode: 0o644, Body: "# from the crafted archive\n"},
		{Name: entryName, Mode: 0o644, Body: "written outside $HOME"},
	})

	err = NewRestoreManager().RestoreFromBackup(crafted, passphrase, backupHostDistro)
	if err == nil || !strings.Contains(err.Error(), "unsafe archive entry") {
		t.Errorf("RestoreFromBackup(crafted) error = %v, want an unsafe-entry error", err)
	}
	assertMissing(t, append(mustNotExist, filepath.Join(home, ".bashrc"), domain.RestoreScriptPath)...)
}

func TestIntegrationRestoreUnpacksAutomationFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupBackupHost(t)
	tarball := createUnifiedBackup(t)
	wipeHome(t, home)
	if err := NewRestoreManager().RestoreFromBackup(tarball, passphrase, backupHostDistro); err != nil {
		t.Fatalf("RestoreFromBackup: %v", err)
	}

	// Every file the script reads from "$automation_dir" was unpacked beside it.
	script := testutil.ReadFile(t, domain.RestoreScriptPath)
	automationDir := filepath.Join(filepath.Dir(domain.RestoreScriptPath), "automation")
	want := map[string]string{
		"systemd/backup.service": fixtureAutomation().SystemDServices[0].Content,
		"cron/user-crontab":      fixtureAutomation().UserCronjobs[0].Content,
	}
	for file, content := range want {
		if !strings.Contains(script, `"$automation_dir"/'`+file+`'`) {
			t.Errorf("script doesn't read %s:\n%s", file, script)
		}
		if got := testutil.ReadFile(t, filepath.Join(automationDir, file)); got != content {
			t.Errorf("%s = %q, want %q", file, got, content)
		}
	}
	if n := strings.Count(script, `"$automation_dir"/`); n != len(want) {
		t.Errorf("script reads %d automation files, want %d:\n%s", n, len(want), script)
	}
}

func TestIntegrationRestoreOnAnotherDistro(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	tests := []struct {
		name         string
		target       domain.Distro
		wantLines    []string // in the install script
		wantWarnings []string
	}{
		{
			name:   "same family",
			target: domain.Distro{ID: "endeavouros", BaseDistro: "arch"},
			wantLines: []string{
				`if ! sudo pacman -S --needed --noconfirm "$@"; then`,
				"    yay -S --needed --noconfirm 'visual-studio-code-bin' || add_failed 'visual-studio-code-bin'",
			},
		},
		{
			// Flatpak apps and snaps don't depend on the family, so they still install.
			name:   "another family",
			target: domain.Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "41"},
			wantLines: []string{
				"set -- 'base' 'vim'",
				`if ! sudo dnf install -y "$@"; then`,
				"echo 'Skipped AUR packages: the AUR is only for Arch-based distros.'",
				"add_failed 'visual-studio-code-bin'",
				"  sudo dnf install -y flatpak",
				"  sudo flatpak install --noninteractive 'flathub' 'org.mozilla.firefox' || add_failed 'org.mozilla.firefox'",
				"  sudo dnf install -y snapd",
				"  sudo snap install 'firefox' || add_failed 'firefox'",
			},
			wantWarnings: []string{
				"Warning: The backup is from the arch family and this system is fedora. Package names aren't translated, so packages named differently here won't install; the script lists them at the end",
				"Warning: AUR packages are skipped, since the AUR is only for Arch-based distros; the script lists them at the end",
			},
		},
		{
			name:   "unknown family",
			target: domain.Distro{ID: "solus", BaseDistro: "unknown", VersionID: "4.5"},
			wantLines: []string{
				"echo 'Unsupported distro: skipping package installation.'",
				"sudo systemctl enable --now 'backup.service' || true",
			},
			wantWarnings: []string{
				"Warning: This system's distro family is unknown, so the install script won't install any packages",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := setupBackupHost(t)
			tarball := createUnifiedBackup(t)
			wipeHome(t, home)

			var restoreErr error
			stdout := captureStdout(t, func() {
				restoreErr = NewRestoreManager().RestoreFromBackup(tarball, passphrase, tt.target)
			})
			if restoreErr != nil {
				t.Fatalf("RestoreFromBackup: %v", restoreErr)
			}
			assertRestored(t, home, fixtureKeys)
			assertRestored(t, home, fixtureDotfiles)

			for _, want := range []string{
				"Original system: alice@" + mustHostname(t) + ", manjaro 25.0.1 (arch family)\n",
				"This system: " + tt.target.Description() + "\n",
			} {
				if !strings.Contains(stdout, want) {
					t.Errorf("output has no %q:\n%s", want, stdout)
				}
			}
			var warnings []string
			for _, line := range strings.Split(stdout, "\n") {
				if strings.HasPrefix(line, "Warning:") {
					warnings = append(warnings, line)
				}
			}
			if !slices.Equal(warnings, tt.wantWarnings) {
				t.Errorf("warnings = %q, want %q", warnings, tt.wantWarnings)
			}

			script := testutil.ReadFile(t, domain.RestoreScriptPath)
			lines := strings.Split(script, "\n")
			for _, want := range tt.wantLines {
				if !slices.Contains(lines, want) {
					t.Errorf("install script has no line %q:\n%s", want, script)
				}
			}
			if tt.target.BaseDistro != "arch" && (strings.Contains(script, "pacman") || strings.Contains(script, "yay")) {
				t.Errorf("install script for %s uses pacman or yay:\n%s", tt.target.BaseDistro, script)
			}
		})
	}
}

// mustHostname returns the host name the backup records.
func mustHostname(t *testing.T) string {
	t.Helper()
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	return hostname
}

func TestIntegrationRestoreKeysIntoNewHome(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	t.Skip("known bug (AGENTS.md §5): Keys are restored to the old machine's absolute paths (such as /home/olduser/.ssh/...), while dotfiles go to the new $HOME; a different username breaks key restore; remove this skip in the PR that fixes it")

	setupBackupHost(t)
	tarball := createUnifiedBackup(t)
	newHome := testutil.FakeHome(t)

	if err := NewRestoreManager().RestoreFromBackup(tarball, passphrase, backupHostDistro); err != nil {
		t.Fatalf("RestoreFromBackup: %v", err)
	}
	assertRestored(t, newHome, fixtureKeys)
	assertRestored(t, newHome, fixtureDotfiles)
}

// setupKeysHost makes a hermetic machine for the keys-only and dotfiles-only
// backups, which don't detect the distro or run any host command.
func setupKeysHost(t *testing.T, makeDist bool) string {
	t.Helper()
	testutil.Umask(t, 0o022)
	home := testutil.FakeHome(t)
	testutil.WorkDir(t)
	t.Setenv("USER", "alice")
	writeFixtureHome(t, home)
	if makeDist {
		if err := os.Mkdir("dist", 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestIntegrationKeysOnlyBackup(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupKeysHost(t, true)

	if err := NewBackupManager().CreateBackup(customKeyPaths, passphrase); err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	entries := testutil.ReadTarGz(t, onlyFile(t, "dist/key-backup-*.tar.gz"))
	if len(entries) != 2 || entries[0].Name != "integrity.hash" || entries[1].Name != "backup.json" {
		t.Fatalf("archive entries = %+v, want integrity.hash then backup.json", entries)
	}
	if entries[0].Body != hashOf(t, entries[1].Body) {
		t.Error("integrity.hash doesn't match backup.json")
	}
	if strings.Contains(entries[1].Body, "TOP-SECRET") {
		t.Error("backup.json holds a key in plain text")
	}

	var data domain.BackupData
	if err := json.Unmarshal([]byte(entries[1].Body), &data); err != nil {
		t.Fatalf("backup.json doesn't parse: %v", err)
	}
	if data.SystemInfo.Username != "alice" || data.KeyDerivationParams == nil {
		t.Fatalf("backup.json = %+v", data)
	}

	key := &EncryptionConfig{Key: DeriveKey(passphrase, data.KeyDerivationParams)}
	wrongKey := &EncryptionConfig{Key: DeriveKey("wrong passphrase", data.KeyDerivationParams)}
	byPath := make(map[string]domain.EncryptedKey)
	for _, encrypted := range data.EncryptedKeys {
		byPath[encrypted.OriginalPath] = encrypted
	}
	if len(byPath) != len(fixtureKeys) {
		t.Errorf("archive holds %d keys, want %d", len(byPath), len(fixtureKeys))
	}
	rm := &RestoreManager{}
	for _, f := range fixtureKeys {
		encrypted, ok := byPath[filepath.Join(home, f.rel)]
		if !ok {
			t.Errorf("%s not in the archive", f.rel)
			continue
		}
		plain, err := rm.decryptData(encrypted.EncryptedData, key)
		if err != nil || string(plain) != f.content {
			t.Errorf("%s decrypts to (%q, %v), want %q", f.rel, plain, err, f.content)
		}
		if _, err := rm.decryptData(encrypted.EncryptedData, wrongKey); err == nil {
			t.Errorf("%s decrypts with the wrong passphrase", f.rel)
		}
		if encrypted.KeyType != f.keyType {
			t.Errorf("%s has type %q, want %q", f.rel, encrypted.KeyType, f.keyType)
		}
	}
}

func TestIntegrationKeysOnlyBackupNoKeys(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakeHome(t)
	testutil.WorkDir(t)
	if err := os.Mkdir("dist", 0o700); err != nil {
		t.Fatal(err)
	}

	if err := NewBackupManager().CreateBackup(nil, passphrase); err != nil {
		t.Fatalf("CreateBackup with no keys: %v", err)
	}
	if matches, _ := filepath.Glob("dist/*"); len(matches) != 0 {
		t.Errorf("CreateBackup with no keys wrote %q", matches)
	}
}

func TestIntegrationKeysOnlyBackupWithoutDist(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	t.Skip("known bug (AGENTS.md §5): Menu 4 (keys only) fails when dist/ doesn't exist; remove this skip in the PR that fixes it")

	setupKeysHost(t, false)
	if err := NewBackupManager().CreateBackup(customKeyPaths, passphrase); err != nil {
		t.Fatalf("CreateBackup without dist/: %v", err)
	}
	onlyFile(t, "dist/key-backup-*.tar.gz")
}

func TestIntegrationDotfilesOnlyBackup(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	home := setupKeysHost(t, true)
	testutil.WriteFile(t, filepath.Join(home, ".config", "gh", "hosts.yml"), "oauth_token: TOP-SECRET-GH\n", 0o600)

	var err error
	stdout := captureStdout(t, func() {
		err = NewDotfileBackupManager().CreateDotfileBackup(domain.DotfileOutputPath, true)
	})
	if err != nil {
		t.Fatalf("CreateDotfileBackup: %v", err)
	}
	if want := "Warning: skipped ~/.config/gh/hosts.yml: it holds credentials"; !strings.Contains(stdout, want) {
		t.Errorf("output has no %q:\n%s", want, stdout)
	}
	entries := testutil.ReadTarGz(t, domain.DotfileOutputPath)

	// backup.json first, then the files in domain.DotfilePaths order and the
	// sensitive ones the user chose, at their $HOME-relative paths with no
	// dotfiles/ prefix and no hash.
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	wantFiles := []string{".bashrc", ".vimrc", ".config/dconf/user", ".config/nvim/init.lua", ".gitconfig",
		".zsh_history", ".local/share/fish/fish_history", ".npmrc"}
	wantNames := append([]string{"backup.json"}, wantFiles...)
	if !slices.Equal(names, wantNames) {
		t.Fatalf("entries = %q, want %q", names, wantNames)
	}
	byName := testutil.TarEntryMap(t, domain.DotfileOutputPath)
	for _, f := range append(slices.Clone(fixtureDotfiles), fixtureSensitive...) {
		if byName[f.rel].Body != f.content || byName[f.rel].Mode != int64(f.mode) {
			t.Errorf("%s = %+v, want %q mode %o", f.rel, byName[f.rel], f.content, f.mode)
		}
	}

	var meta domain.BackupMetadata
	if err := json.Unmarshal([]byte(byName["backup.json"].Body), &meta); err != nil {
		t.Fatalf("backup.json doesn't parse: %v", err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	if meta.Hostname != hostname || !slices.Equal(realPaths(meta.Files), wantFiles) {
		t.Errorf("backup.json has hostname %q and files %q, want %q and %q",
			meta.Hostname, realPaths(meta.Files), hostname, wantFiles)
	}
}
