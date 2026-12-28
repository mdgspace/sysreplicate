package platform

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// Fake package managers. Each prints what the real tool prints for the
// arguments FetchPackages passes, and exits 2 on anything else.
const (
	fakePacman = `#!/bin/sh
case "$1" in
  -Qqen) printf 'base\nlinux\nvim\n' ;;
  -Qqem) printf 'yay-bin\nvisual-studio-code-bin\n' ;;
  *) echo "fake pacman: unexpected arguments: $*" >&2; exit 2 ;;
esac
`
	fakeFlatpak = `#!/bin/sh
if [ "$*" != "list --app --columns=origin,application" ]; then
  echo "fake flatpak: unexpected arguments: $*" >&2; exit 2
fi
printf 'flathub\torg.mozilla.firefox\nflathub\tcom.spotify.Client\n'
`
	fakeSnap = `#!/bin/sh
if [ "$*" != "list" ]; then
  echo "fake snap: unexpected arguments: $*" >&2; exit 2
fi
printf 'Name      Version    Rev    Tracking       Publisher   Notes\n'
printf 'core22    20240111   1122   latest/stable  canonical   base\n'
printf 'firefox   129.0      4650   latest/stable  mozilla     -\n'
`
	// pacmanWithoutForeign has no AUR packages: like the real pacman, it exits
	// 1 without listing anything when a query matches nothing.
	pacmanWithoutForeign = `#!/bin/sh
case "$1" in
  -Qqen) printf 'base\n\nvim\n' ;;
  -Qqem) exit 1 ;;
  *) exit 2 ;;
esac
`
)

// fetchPackages calls FetchPackages and fails the test if it reports an error.
func fetchPackages(t *testing.T, baseDistro string) map[string][]string {
	t.Helper()
	got, err := FetchPackages(baseDistro)
	if err != nil {
		t.Fatalf("FetchPackages(%s) error: %v", baseDistro, err)
	}
	return got
}

func TestIntegrationFetchPackagesArch(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakePATH(t, map[string]string{
		"pacman":  fakePacman,
		"flatpak": fakeFlatpak,
		"snap":    fakeSnap,
	})

	got := fetchPackages(t, "arch")

	want := map[string][]string{
		"official_packages": {"base", "linux", "vim"},
		"yay_packages":      {"visual-studio-code-bin", "yay-bin"},
		"flatpak_packages":  {"flathub\tcom.spotify.Client", "flathub\torg.mozilla.firefox"},
		"snap_packages":     {"core22", "firefox"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FetchPackages(arch) =\n%q\nwant\n%q", got, want)
	}
}

func TestIntegrationFetchPackagesUnknownFamily(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakePATH(t, map[string]string{
		"flatpak": fakeFlatpak,
		"snap":    fakeSnap,
	})

	got, err := FetchPackages("unknown")

	if err == nil || !strings.Contains(err.Error(), `unsupported distro family "unknown"`) {
		t.Errorf("error = %v, want one about the unsupported family", err)
	}
	if _, ok := got["official_packages"]; ok {
		t.Errorf("official_packages present for an unknown family: %q", got["official_packages"])
	}
	if want := []string{"core22", "firefox"}; !reflect.DeepEqual(got["snap_packages"], want) {
		t.Errorf("snap_packages = %q, want %q", got["snap_packages"], want)
	}
	if len(got["flatpak_packages"]) != 2 {
		t.Errorf("flatpak_packages = %q, want 2 entries", got["flatpak_packages"])
	}
}

func TestIntegrationFetchPackagesWithoutFlatpakOrSnap(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakePATH(t, map[string]string{"pacman": fakePacman})

	got := fetchPackages(t, "arch")

	for _, key := range []string{"flatpak_packages", "snap_packages"} {
		if pkgs, ok := got[key]; ok {
			t.Errorf("%s = %q with the tool missing, want it absent", key, pkgs)
		}
	}
	if want := []string{"base", "linux", "vim"}; !reflect.DeepEqual(got["official_packages"], want) {
		t.Errorf("official_packages = %q, want %q", got["official_packages"], want)
	}
}

func TestIntegrationFetchPackagesLeavesOutEmptyLists(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// Flatpak without apps, and snap without snaps, which prints a note on stderr.
	testutil.FakePATH(t, map[string]string{
		"pacman":  pacmanWithoutForeign,
		"flatpak": "#!/bin/sh\n",
		"snap":    "#!/bin/sh\necho \"No snaps are installed yet. Try 'snap install hello-world'.\" >&2\n",
	})

	got := fetchPackages(t, "arch")

	want := map[string][]string{"official_packages": {"base", "vim"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FetchPackages(arch) = %q, want %q", got, want)
	}
}

func TestIntegrationFetchPackagesSortsAndDropsDuplicates(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	const pacmanUnsorted = "#!/bin/sh\n[ \"$1\" = -Qqen ] && printf 'vim\\nbase\\nvim\\n'\n"
	testutil.FakePATH(t, map[string]string{"pacman": pacmanUnsorted})

	got := fetchPackages(t, "arch")

	if want := []string{"base", "vim"}; !reflect.DeepEqual(got["official_packages"], want) {
		t.Errorf("official_packages = %q, want %q", got["official_packages"], want)
	}
}

func TestIntegrationFetchPackagesIgnoresErrorOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}

	t.Run("warnings on stderr", func(t *testing.T) {
		// pacman translates its messages; this one is German unless LC_ALL=C.
		const noisyPacman = `#!/bin/sh
if [ "$LC_ALL" = C ]; then level=warning; else level=Warnung; fi
echo "$level: config file /etc/pacman.conf, line 9: directive 'Foo' in section 'options' not recognized." >&2
case "$1" in
  -Qqen) printf 'base\n' ;;
  -Qqem) exit 1 ;;
  *) echo "fake pacman: unexpected arguments: $*" >&2; exit 2 ;;
esac
`
		t.Setenv("LC_ALL", "de_DE.UTF-8")
		testutil.FakePATH(t, map[string]string{"pacman": noisyPacman})

		got := fetchPackages(t, "arch")

		want := map[string][]string{"official_packages": {"base"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("FetchPackages(arch) = %q, want %q", got, want)
		}
	})

	t.Run("pacman missing", func(t *testing.T) {
		testutil.FakePATH(t, nil)

		got, err := FetchPackages("arch")

		if len(got) != 0 {
			t.Errorf("FetchPackages(arch) = %q without pacman, want nothing", got)
		}
		for _, want := range []string{"listing official_packages: pacman -Qqen: ", "listing yay_packages: pacman -Qqem: ", "executable file not found"} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want it to contain %q", err, want)
			}
		}
	})
}

func TestIntegrationFetchPackagesReportsFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	tests := []struct {
		name   string
		fakes  map[string]string
		want   map[string][]string
		errors []string
	}{
		{
			name: "pacman error",
			fakes: map[string]string{
				"pacman": "#!/bin/sh\necho 'warning: something odd' >&2\necho 'error: failed to initialize alpm library' >&2\nexit 1\n",
				"snap":   fakeSnap,
			},
			want: map[string][]string{"snap_packages": {"core22", "firefox"}},
			errors: []string{
				"listing official_packages: pacman -Qqen: exit status 1: error: failed to initialize alpm library",
				"listing yay_packages: pacman -Qqem: exit status 1: error: failed to initialize alpm library",
			},
		},
		{
			name:  "pacman exits 1 after listing packages",
			fakes: map[string]string{"pacman": "#!/bin/sh\nprintf 'base\\n'\nexit 1\n"},
			want:  map[string][]string{},
			errors: []string{
				"listing official_packages: pacman -Qqen: exit status 1",
				"listing yay_packages: pacman -Qqem: exit status 1",
			},
		},
		{
			name: "flatpak fails after printing apps",
			fakes: map[string]string{
				"pacman":  fakePacman,
				"flatpak": "#!/bin/sh\nprintf 'flathub\\torg.mozilla.firefox\\n'\necho 'error: No such remote' >&2\nexit 1\n",
			},
			want: map[string][]string{
				"official_packages": {"base", "linux", "vim"},
				"yay_packages":      {"visual-studio-code-bin", "yay-bin"},
			},
			errors: []string{"listing flatpak_packages: flatpak list --app --columns=origin,application: exit status 1: error: No such remote"},
		},
		{
			name: "snapd not running",
			fakes: map[string]string{
				"pacman": fakePacman,
				"snap":   "#!/bin/sh\necho 'error: cannot communicate with server: connection refused' >&2\nexit 1\n",
			},
			want: map[string][]string{
				"official_packages": {"base", "linux", "vim"},
				"yay_packages":      {"visual-studio-code-bin", "yay-bin"},
			},
			errors: []string{"listing snap_packages: snap list: exit status 1: error: cannot communicate with server: connection refused"},
		},
		{
			name:  "killed without output",
			fakes: map[string]string{"pacman": "#!/bin/sh\nkill -9 $$\n"},
			want:  map[string][]string{},
			errors: []string{
				"listing official_packages: pacman -Qqen: signal: killed",
				"listing yay_packages: pacman -Qqem: signal: killed",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testutil.FakePATH(t, tt.fakes)

			got, err := FetchPackages("arch")

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FetchPackages(arch) = %q, want %q", got, tt.want)
			}
			if err == nil {
				t.Fatal("FetchPackages(arch) reported no error")
			}
			if lines := strings.Split(err.Error(), "\n"); len(lines) != len(tt.errors) {
				t.Errorf("error has %d lines, want %d:\n%v", len(lines), len(tt.errors), err)
			}
			for _, want := range tt.errors {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want it to contain %q", err, want)
				}
			}
		})
	}
}

// fakeCommand returns a fake that prints output when it gets exactly args
// (joined by spaces) and exits 2 otherwise, so a changed fetch command fails
// loudly instead of parsing output meant for other arguments.
func fakeCommand(name, args, output string) string {
	return "#!/bin/sh\n" +
		"if [ \"$*\" != '" + args + "' ]; then\n" +
		"  echo \"fake " + name + ": unexpected arguments: $*\" >&2; exit 2\n" +
		"fi\n" +
		"printf '%s' '" + output + "'\n"
}

// fakeDpkgQuery answers both dpkg-query calls in the current Debian command.
const fakeDpkgQuery = `#!/bin/sh
fail() { echo "fake dpkg-query: unexpected arguments: $*" >&2; exit 2; }
[ "$1" = "-W" ] || fail "$@"
case "$2" in
  '-f=${Package}\n')
    [ $# -eq 2 ] || fail "$@"
    printf 'bash\ncurl\nlibc6\n' ;;
  '-f=${Package}=${Version}\n')
    shift 2
    for pkg in "$@"; do
      case "$pkg" in
        bash) printf 'bash=5.2.21-2\n' ;;
        curl) printf 'curl=8.5.0-2\n' ;;
        *) fail "$pkg" ;;
      esac
    done ;;
  *) fail "$@" ;;
esac
`

func TestIntegrationFetchPackagesOtherFamilies(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// Running these would also execute the current Debian command, which writes
	// /tmp/all.txt and /tmp/manual.txt outside the test's temporary folders.
	t.Skip("known bug (AGENTS.md §5): Package fetch commands are wrong for every family except Arch (versions pinned, wrong columns, wrong ls); remove this skip in the PR that fixes it")

	// The fakes answer only the arguments today's fetch commands pass and exit
	// 2 on anything else. Rewrite them together with the commands in the
	// PKG-01 fix (docs/vision/VISION.md). Gentoo is left out: its command reads
	// the host's /var/db/pkg.
	tests := []struct {
		base  string
		fakes map[string]string
		want  []string
	}{
		{
			base: "debian",
			fakes: map[string]string{
				"dpkg-query": fakeDpkgQuery,
				"apt-mark":   fakeCommand("apt-mark", "showmanual", "bash\ncurl\n"),
			},
			want: []string{"bash", "curl"},
		},
		{
			base:  "rhel",
			fakes: map[string]string{"rpm": fakeCommand("rpm", "-qa", "bash-5.2.26-3.fc40.x86_64\ncurl-8.6.0-7.fc40.x86_64\n")},
			want:  []string{"bash", "curl"},
		},
		{
			base:  "void",
			fakes: map[string]string{"xbps-query": fakeCommand("xbps-query", "-l", "ii bash-5.2.21_1   GNU Bourne Again Shell\nii curl-8.8.0_1   Client for URLs\n")},
			want:  []string{"bash", "curl"},
		},
		{
			base: "opensuse",
			fakes: map[string]string{"zypper": fakeCommand("zypper", "search --installed-only",
				"Loading repository data...\nReading installed packages...\n\nS  | Name | Summary   | Type\n---+------+-----------+--------\ni+ | bash | The shell | package\ni  | curl | URLs      | package\n")},
			want: []string{"bash", "curl"},
		},
		{
			base:  "alpine",
			fakes: map[string]string{"apk": fakeCommand("apk", "info -v", "bash-5.2.26-r0\ncurl-8.9.0-r0\n")},
			want:  []string{"bash", "curl"},
		},
		{
			base:  "nixos",
			fakes: map[string]string{"nix-env": fakeCommand("nix-env", "-q", "bash-interactive-5.2p26\ncurl-8.7.1\n")},
			want:  []string{"bash-interactive", "curl"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.base, func(t *testing.T) {
			testutil.FakePATH(t, tt.fakes, "sh", "sort", "comm", "xargs", "rm", "tail", "awk", "cut")
			pkgs, _ := FetchPackages(tt.base)
			got := pkgs["official_packages"]
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("official_packages = %q, want %q", got, tt.want)
			}
		})
	}
}
