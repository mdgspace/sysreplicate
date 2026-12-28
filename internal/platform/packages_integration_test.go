package platform

import (
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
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
		base   string
		fakes  map[string]string
		want   map[string][]string
		errors []string
	}{
		{
			name: "pacman error",
			base: "arch",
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
			base:  "arch",
			fakes: map[string]string{"pacman": "#!/bin/sh\nprintf 'base\\n'\nexit 1\n"},
			want:  map[string][]string{},
			errors: []string{
				"listing official_packages: pacman -Qqen: exit status 1",
				"listing yay_packages: pacman -Qqem: exit status 1",
			},
		},
		{
			name: "flatpak fails after printing apps",
			base: "arch",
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
			base: "arch",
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
			name:   "dnf missing",
			base:   "rhel",
			want:   map[string][]string{},
			errors: []string{`listing official_packages: dnf -q repoquery --userinstalled --disablerepo=* --qf %{name}\n: exec: "dnf": executable file not found in $PATH`},
		},
		{
			name:  "killed without output",
			base:  "arch",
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

			got, err := FetchPackages(tt.base)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("FetchPackages(%s) = %q, want %q", tt.base, got, tt.want)
			}
			if err == nil {
				t.Fatalf("FetchPackages(%s) reported no error", tt.base)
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

// fixtureCommand returns a fake that prints testdata/packages/<fixture> when
// it gets args (same count, same text when joined by spaces), and exits 2 on
// anything else, so a changed command fails loudly instead of parsing output
// meant for other arguments.
func fixtureCommand(t *testing.T, args []string, fixture string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "packages", fixture))
	if err != nil {
		t.Fatal(err)
	}
	return "#!/bin/sh\n" +
		"if [ $# -ne " + strconv.Itoa(len(args)) + " ] || [ \"$*\" != '" + strings.Join(args, " ") + "' ]; then\n" +
		"  echo \"unexpected arguments: $*\" >&2; exit 2\n" +
		"fi\n" +
		"exec cat '" + path + "'\n"
}

// fixtureLines returns the non-blank lines of a fixture, sorted: what
// FetchPackages records for a tool that prints one name per line.
func fixtureLines(t *testing.T, fixture string) []string {
	t.Helper()
	lines := splitLines(readFixture(t, fixture))
	slices.Sort(lines)
	return lines
}

func TestIntegrationFetchPackagesOtherFamilies(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	dnfArgs := []string{"-q", "repoquery", "--userinstalled", "--disablerepo=*", "--qf", "%{name}\n"}
	tests := []struct {
		name    string
		base    string
		command string
		args    []string
		fixture string
		want    []string
	}{
		{
			name:    "debian",
			base:    "debian",
			command: "apt-mark",
			args:    []string{"showmanual"},
			fixture: "apt-mark-showmanual",
			want:    fixtureLines(t, "apt-mark-showmanual"),
		},
		{
			name:    "fedora with dnf5",
			base:    "fedora",
			command: "dnf",
			args:    dnfArgs,
			fixture: "dnf5-repoquery-userinstalled",
			want: []string{
				"bash", "bzip2", "coreutils", "dnf5", "dnf5-plugins", "fedora-release-container",
				"filesystem", "gawk", "glibc-minimal-langpack", "gzip", "rootfiles", "rpm",
				"shadow-utils", "sudo", "systemd-standalone-sysusers", "tar", "tmux", "tzdata",
				"util-linux-core", "vim-enhanced", "vim-minimal", "xz", "zstd",
			},
		},
		{
			name:    "rhel with dnf4",
			base:    "rhel",
			command: "dnf",
			args:    dnfArgs,
			fixture: "dnf4-repoquery-userinstalled",
			want: []string{
				"almalinux-release", "bash", "binutils", "coreutils-single", "crypto-policies-scripts",
				"curl-minimal", "findutils", "glibc-minimal-langpack", "hostname", "iputils",
				"krb5-libs", "less", "libcurl-minimal", "python3-dnf-plugins-core", "rootfiles",
				"systemd", "tar", "tmux", "vim-enhanced", "vim-minimal", "xz", "yum",
			},
		},
		{
			name:    "void",
			base:    "void",
			command: "xbps-query",
			args:    []string{"-m"},
			fixture: "xbps-query-m",
			want:    []string{"base-files", "coreutils", "dash", "gawk", "grep", "run-parts", "sed", "tmux", "vim", "xbps"},
		},
		{
			name:    "nixos",
			base:    "nixos",
			command: "nix-env",
			args:    []string{"-q"},
			fixture: "nix-env-q",
			want: []string{
				"bash-interactive", "coreutils-full", "curl", "findutils", "git-minimal", "gnugrep",
				"gnutar", "gzip", "iana-etc", "less", "man-db", "nix", "nss-cacert", "openssh",
				"wget", "which",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testutil.FakePATH(t, map[string]string{tt.command: fixtureCommand(t, tt.args, tt.fixture)}, "cat")

			got := fetchPackages(t, tt.base)

			want := map[string][]string{"official_packages": tt.want}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("FetchPackages(%s) =\n%q\nwant\n%q", tt.base, got, want)
			}
		})
	}
}

// setFile points a file seam at path for one test.
func setFile(t *testing.T, seam *string, path string) {
	t.Helper()
	saved := *seam
	*seam = path
	t.Cleanup(func() { *seam = saved })
}

// setFixtureFile points a file seam at testdata/packages/<fixture>.
func setFixtureFile(t *testing.T, seam *string, fixture string) {
	t.Helper()
	setFile(t, seam, filepath.Join("testdata", "packages", fixture))
}

func TestIntegrationFetchPackagesFromPackageRecords(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	rpmNames := func(t *testing.T) map[string]string {
		return map[string]string{"rpm": fixtureCommand(t, []string{"-qa", "--qf", "%{NAME}\n"}, "rpm-qa-name")}
	}

	t.Run("opensuse", func(t *testing.T) {
		testutil.FakePATH(t, rpmNames(t), "cat")
		setFixtureFile(t, &zyppAutoInstalledFile, "zypp-AutoInstalled")

		got := fetchPackages(t, "opensuse")["official_packages"]

		want := []string{
			"aaa_base", "bash", "ca-certificates", "ca-certificates-mozilla", "coreutils",
			"cracklib-dict-small", "curl", "filesystem", "glibc", "glibc-locale-base", "gzip",
			"libcurl-mini4", "lsb-release", "netcfg", "openSUSE-build-key", "openSUSE-release",
			"openSUSE-release-appliance-docker", "openssl", "patterns-base-fips",
			"patterns-base-minimal_base", "procps", "shadow", "system-user-nobody", "tar",
			"timezone", "tmux", "vim", "zypp-excludedocs", "zypp-no-recommends", "zypper",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("official_packages =\n%q\nwant\n%q", got, want)
		}
	})

	t.Run("opensuse without AutoInstalled", func(t *testing.T) {
		testutil.FakePATH(t, rpmNames(t), "cat")
		setFixtureFile(t, &zyppAutoInstalledFile, "missing")

		got := fetchPackages(t, "opensuse")["official_packages"]

		want := slices.DeleteFunc(slices.Compact(fixtureLines(t, "rpm-qa-name")), func(name string) bool {
			return name == "gpg-pubkey"
		})
		if !reflect.DeepEqual(got, want) {
			t.Errorf("official_packages =\n%q\nwant every package but gpg-pubkey:\n%q", got, want)
		}
	})

	t.Run("alpine", func(t *testing.T) {
		testutil.FakePATH(t, nil)
		setFixtureFile(t, &apkWorldFile, "apk-world")

		got := fetchPackages(t, "alpine")["official_packages"]

		want := []string{"alpine-baselayout", "alpine-keys", "alpine-release", "apk-tools", "busybox", "curl", "musl-utils", "tmux", "vim"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("official_packages = %q, want %q", got, want)
		}
	})

	t.Run("gentoo", func(t *testing.T) {
		testutil.FakePATH(t, nil)
		setFixtureFile(t, &portageWorldFile, "portage-world")

		got := fetchPackages(t, "gentoo")["official_packages"]

		want := []string{
			"app-editors/vim", "app-misc/neofetch", "app-shells/zsh", "dev-lang/python",
			"dev-vcs/git", "sys-kernel/gentoo-sources", "www-client/firefox-bin", "x11-terms/alacritty",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("official_packages = %q, want %q", got, want)
		}
	})

	t.Run("unreadable records", func(t *testing.T) {
		dir := t.TempDir()
		tests := []struct {
			base  string
			setup func(t *testing.T)
			want  string
		}{
			{"opensuse", func(t *testing.T) {
				testutil.FakePATH(t, rpmNames(t), "cat")
				setFile(t, &zyppAutoInstalledFile, dir)
			}, "listing official_packages: read " + dir + ": is a directory"},
			{"alpine", func(t *testing.T) {
				testutil.FakePATH(t, nil)
				setFile(t, &apkWorldFile, filepath.Join(dir, "world"))
			}, "listing official_packages: open " + filepath.Join(dir, "world") + ": no such file or directory"},
			{"gentoo", func(t *testing.T) {
				testutil.FakePATH(t, nil)
				setFile(t, &portageWorldFile, filepath.Join(dir, "world"))
			}, "listing official_packages: open " + filepath.Join(dir, "world") + ": no such file or directory"},
		}
		for _, tt := range tests {
			t.Run(tt.base, func(t *testing.T) {
				tt.setup(t)

				got, err := FetchPackages(tt.base)

				if len(got) != 0 {
					t.Errorf("FetchPackages(%s) = %q, want nothing", tt.base, got)
				}
				if err == nil || err.Error() != tt.want {
					t.Errorf("error = %v, want %q", err, tt.want)
				}
			})
		}
	})
}
