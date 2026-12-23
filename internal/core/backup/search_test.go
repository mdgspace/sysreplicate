package backup

import (
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// nameInfo is an fs.FileInfo that only knows its name, which is all isKeyFile reads.
type nameInfo string

func (n nameInfo) Name() string       { return string(n) }
func (n nameInfo) Size() int64        { return 0 }
func (n nameInfo) Mode() fs.FileMode  { return 0o600 }
func (n nameInfo) ModTime() time.Time { return time.Time{} }
func (n nameInfo) IsDir() bool        { return false }
func (n nameInfo) Sys() any           { return nil }

func TestIsKeyFile(t *testing.T) {
	tests := []struct {
		name     string
		want     bool
		knownBug string
	}{
		{"id_rsa", true, ""},
		{"id_dsa", true, ""},
		{"id_ecdsa", true, ""},
		{"id_ed25519", true, ""},
		{"id_ed25519.pub", true, ""},
		{"id_ed25519_sk", true, ""},
		{"authorized_keys", true, ""},
		{"known_hosts", true, ""},
		{"known_hosts.old", true, ""},
		{"config", true, ""},
		{"pubring.gpg", true, ""},
		{"secring.gpg", true, ""},
		{"trustdb.gpg", true, ""},
		{"gpg.conf", true, ""},
		{"gpg-agent.conf", true, ""},
		{"server.pem", true, ""},
		{"tls.key", true, ""},
		{"0123456789ABCDEF.key", true, ""}, // ~/.gnupg/private-keys-v1.d
		{"deploy.pub", true, ""},
		{"notes.txt", false, ""},
		{"environment", false, ""},
		{"random_seed", false, ""},
		{"S.gpg-agent", false, ""},
		{"pubring.kbx", true, "The GPG public keyring (pubring.kbx, public-keys.d/pubring.db) is not matched"},
		{"pubring.db", true, "The GPG public keyring (pubring.kbx, public-keys.d/pubring.db) is not matched"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.knownBug != "" {
				t.Skip("known bug (AGENTS.md §5): " + tt.knownBug + "; remove this skip in the PR that fixes it")
			}
			if got := isKeyFile("/any/dir/"+tt.name, nameInfo(tt.name)); got != tt.want {
				t.Errorf("isKeyFile(%q) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestDetermineKeyType(t *testing.T) {
	tests := map[string]string{
		"/home/alice/.ssh/":     "ssh",
		"/home/alice/.ssh/old":  "ssh",
		"/home/alice/.gnupg/":   "gpg",
		"/home/alice/work-keys": "custom",
	}
	for path, want := range tests {
		if got := determineKeyType(path); got != want {
			t.Errorf("determineKeyType(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestDiscoverKeyFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"id_ed25519", "id_ed25519.pub", "config", "known_hosts", "notes.txt", "environment", "old/id_rsa", "old/readme"} {
		testutil.WriteFile(t, filepath.Join(dir, name), "data", 0o600)
	}

	got, err := discoverKeyFiles(dir)
	if err != nil {
		t.Fatalf("discoverKeyFiles: %v", err)
	}
	want := []string{
		filepath.Join(dir, "config"),
		filepath.Join(dir, "id_ed25519"),
		filepath.Join(dir, "id_ed25519.pub"),
		filepath.Join(dir, "known_hosts"),
		filepath.Join(dir, "old", "id_rsa"),
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("discoverKeyFiles = %q, want %q", got, want)
	}

	t.Run("missing folder", func(t *testing.T) {
		got, err := discoverKeyFiles(filepath.Join(dir, "missing"))
		if err != nil || len(got) != 0 {
			t.Errorf("discoverKeyFiles(missing) = (%q, %v), want nothing and no error", got, err)
		}
	})
}

func TestSearchStandardLocations(t *testing.T) {
	home := testutil.FakeHome(t)

	t.Run("empty home", func(t *testing.T) {
		got, err := searchStandardLocations()
		if err != nil || len(got) != 0 {
			t.Errorf("searchStandardLocations() = (%v, %v), want nothing and no error", got, err)
		}
	})

	testutil.WriteFile(t, filepath.Join(home, ".ssh", "id_ed25519"), "private", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".ssh", "id_ed25519.pub"), "public", 0o644)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "gpg.conf"), "use-agent\n", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "private-keys-v1.d", "ABCDEF.key"), "secret", 0o600)

	got, err := searchStandardLocations()
	if err != nil {
		t.Fatalf("searchStandardLocations: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d locations, want 2: %+v", len(got), got)
	}
	want := []KeyLocation{
		{Path: filepath.Join(home, ".ssh") + "/", Type: "ssh", IsDirectory: true, Files: []string{
			filepath.Join(home, ".ssh", "id_ed25519"), filepath.Join(home, ".ssh", "id_ed25519.pub"),
		}},
		{Path: filepath.Join(home, ".gnupg") + "/", Type: "gpg", IsDirectory: true, Files: []string{
			filepath.Join(home, ".gnupg", "gpg.conf"), filepath.Join(home, ".gnupg", "private-keys-v1.d", "ABCDEF.key"),
		}},
	}
	for i := range want {
		if got[i].Path != want[i].Path || got[i].Type != want[i].Type || got[i].IsDirectory != want[i].IsDirectory {
			t.Errorf("location %d = %+v, want %+v", i, got[i], want[i])
		}
		// Walk order is lexical, but compare as sets so only the contents matter.
		files := slices.Clone(got[i].Files)
		slices.Sort(files)
		if !slices.Equal(files, want[i].Files) {
			t.Errorf("location %d files = %q, want %q", i, files, want[i].Files)
		}
	}
}

func TestProcessCustomPaths(t *testing.T) {
	home := testutil.FakeHome(t)
	testutil.WriteFile(t, filepath.Join(home, "work-keys", "server.pem"), "pem", 0o600)
	testutil.WriteFile(t, filepath.Join(home, "work-keys", "README"), "docs", 0o600)
	testutil.WriteFile(t, filepath.Join(home, "no-keys", "README"), "docs", 0o600)
	token := filepath.Join(home, "token.txt")
	testutil.WriteFile(t, token, "token", 0o600)

	got := (&BackupManager{}).processCustomPaths([]string{
		"",
		"~/work-keys",
		filepath.Join(home, "no-keys"),
		filepath.Join(home, "missing"),
		token,
	})

	want := []KeyLocation{
		{Path: filepath.Join(home, "work-keys"), Type: "custom", Files: []string{filepath.Join(home, "work-keys", "server.pem")}, IsDirectory: true},
		{Path: token, Type: "custom", Files: []string{token}, IsDirectory: false},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d locations, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Path != want[i].Path || got[i].Type != want[i].Type ||
			got[i].IsDirectory != want[i].IsDirectory || !slices.Equal(got[i].Files, want[i].Files) {
			t.Errorf("location %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
