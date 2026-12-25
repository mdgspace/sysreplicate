package backup

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// keyFolder fills a folder with every kind of file a real ~/.ssh or ~/.gnupg can
// hold. It returns the folder and, sorted, the files a backup must take from it.
func keyFolder(t *testing.T) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	keep := []string{
		"id_ed25519", "id_ed25519.pub", "github", "github.pub", "config", "config.d/work",
		"known_hosts", "authorized_keys", "allowed_signers", "notes.txt",
		"pubring.kbx", "public-keys.d/pubring.db", "trustdb.gpg", "sshcontrol", "common.conf",
		"private-keys-v1.d/0123456789ABCDEF.key", "openpgp-revocs.d/0123456789ABCDEF.rev",
	}
	for _, name := range keep {
		testutil.WriteFile(t, filepath.Join(dir, name), "data", 0o600)
	}
	for _, name := range []string{"random_seed", "pubring.kbx.lock", "public-keys.d/.#lk0x00005611.laptop.4242"} {
		testutil.WriteFile(t, filepath.Join(dir, name), "runtime", 0o600)
	}

	sharedConfig := filepath.Join(t.TempDir(), "shared_config")
	testutil.WriteFile(t, sharedConfig, "Host *\n", 0o600)
	linkedFolder := t.TempDir()
	testutil.WriteFile(t, filepath.Join(linkedFolder, "id_rsa"), "folder linked in by a dotfile manager", 0o600)
	links := map[string]string{
		"linked_config":     sharedConfig,
		"linked_folder":     linkedFolder,
		"broken_link":       filepath.Join(dir, "missing"),
		"loop":              dir,
		"config.d.again":    filepath.Join(dir, "config.d"),
		"private-keys-link": "private-keys-v1.d",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	keep = append(keep, "linked_config", "linked_folder/id_rsa")

	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if listener, err := net.Listen("unix", filepath.Join(dir, "S.gpg-agent")); err != nil {
		t.Logf("no socket in the fixture: %v", err)
	} else {
		t.Cleanup(func() { _ = listener.Close() })
	}

	var want []string
	for _, name := range keep {
		want = append(want, filepath.Join(dir, name))
	}
	slices.Sort(want)
	return dir, want
}

func TestDiscoverKeyFiles(t *testing.T) {
	dir, want := keyFolder(t)

	got := discoverKeyFiles(dir)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("discoverKeyFiles =\n%q\nwant\n%q", got, want)
	}

	t.Run("folder reached through a symlink", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "keys-link")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		got := discoverKeyFiles(link)
		var wantLinked []string
		for _, path := range want {
			wantLinked = append(wantLinked, link+strings.TrimPrefix(path, dir))
		}
		slices.Sort(got)
		if !slices.Equal(got, wantLinked) {
			t.Errorf("discoverKeyFiles(link) =\n%q\nwant\n%q", got, wantLinked)
		}
	})

	t.Run("missing folder", func(t *testing.T) {
		if got := discoverKeyFiles(filepath.Join(dir, "missing")); len(got) != 0 {
			t.Errorf("discoverKeyFiles(missing) = %q, want nothing", got)
		}
	})
}

func TestIsRuntimeFile(t *testing.T) {
	tests := map[string]bool{
		"random_seed":                true,
		"pubring.kbx.lock":           true,
		".#lk0x00005611.laptop.4242": true,
		"random_seed.bak":            false,
		"lockfile":                   false,
		"known_hosts":                false,
		"pubring.kbx":                false,
	}
	for name, want := range tests {
		if got := isRuntimeFile(name); got != want {
			t.Errorf("isRuntimeFile(%q) = %v, want %v", name, got, want)
		}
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

func TestSearchStandardLocations(t *testing.T) {
	home := testutil.FakeHome(t)

	t.Run("empty home", func(t *testing.T) {
		got, err := searchStandardLocations()
		if err != nil || len(got) != 0 {
			t.Errorf("searchStandardLocations() = (%v, %v), want nothing and no error", got, err)
		}
	})

	testutil.WriteFile(t, filepath.Join(home, ".ssh", "id_ed25519"), "private", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".ssh", "github"), "custom-named private key", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "pubring.kbx"), "public keyring", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "private-keys-v1.d", "ABCDEF.key"), "secret", 0o600)
	testutil.WriteFile(t, filepath.Join(home, ".gnupg", "random_seed"), "seed", 0o600)

	got, err := searchStandardLocations()
	if err != nil {
		t.Fatalf("searchStandardLocations: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d locations, want 2: %+v", len(got), got)
	}
	want := []KeyLocation{
		{Path: filepath.Join(home, ".ssh") + "/", Type: "ssh", IsDirectory: true, Files: []string{
			filepath.Join(home, ".ssh", "github"), filepath.Join(home, ".ssh", "id_ed25519"),
		}},
		{Path: filepath.Join(home, ".gnupg") + "/", Type: "gpg", IsDirectory: true, Files: []string{
			filepath.Join(home, ".gnupg", "private-keys-v1.d", "ABCDEF.key"), filepath.Join(home, ".gnupg", "pubring.kbx"),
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
	testutil.WriteFile(t, filepath.Join(home, "work-keys", "deploy-token"), "token", 0o600)
	if err := os.Mkdir(filepath.Join(home, "no-keys"), 0o700); err != nil {
		t.Fatal(err)
	}
	token := filepath.Join(home, "token.txt")
	testutil.WriteFile(t, token, "token", 0o600)

	workDir := testutil.WorkDir(t)
	testutil.WriteFile(t, filepath.Join(workDir, "rel-keys", "ci.pem"), "pem", 0o600)

	got := processCustomPaths([]string{
		"",
		"~/work-keys",
		filepath.Join(home, "no-keys"),
		filepath.Join(home, "missing"),
		token,
		"rel-keys",
	})

	want := []KeyLocation{
		{Path: filepath.Join(home, "work-keys"), Type: "custom", Files: []string{
			filepath.Join(home, "work-keys", "deploy-token"), filepath.Join(home, "work-keys", "server.pem"),
		}, IsDirectory: true},
		{Path: token, Type: "custom", Files: []string{token}, IsDirectory: false},
		{Path: filepath.Join(workDir, "rel-keys"), Type: "custom", Files: []string{
			filepath.Join(workDir, "rel-keys", "ci.pem"),
		}, IsDirectory: true},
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
