package platform

import (
	"reflect"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// Fake package managers. Each prints what the real tool prints for the
// arguments the fetch commands in internal/domain/constants.go pass.
const (
	fakePacman = `#!/bin/sh
case "$1" in
  -Qen) printf 'base 3-2\nlinux 6.10.3.arch1-1\nvim 9.1.0-1\n' ;;
  -Qem) printf 'yay-bin 12.3.5-1\nvisual-studio-code-bin 1.92.0-1\n' ;;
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
)

// Real tools the fetch command pipelines use. Everything else on PATH is fake.
var pipelineTools = []string{"sh", "cut", "awk", "true"}

func TestIntegrationFetchPackagesArch(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	testutil.FakePATH(t, map[string]string{
		"pacman":  fakePacman,
		"flatpak": fakeFlatpak,
		"snap":    fakeSnap,
	}, pipelineTools...)

	got := FetchPackages("arch")

	want := map[string][]string{
		"official_packages": {"base", "linux", "vim"},
		"yay_packages":      {"yay-bin", "visual-studio-code-bin"},
		"flatpak_packages":  {"flathub\torg.mozilla.firefox", "flathub\tcom.spotify.Client"},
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
	}, pipelineTools...)

	got := FetchPackages("unknown")

	// Documented in AGENTS.md §4.4: official_packages is missing for unknown
	// families, while Flatpak and Snap are still listed.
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
	t.Skip(`known bug (AGENTS.md §5): Flatpak and Snap lists are [""] rather than absent when the tool isn't installed; remove this skip in the PR that fixes it`)

	testutil.FakePATH(t, map[string]string{"pacman": fakePacman}, pipelineTools...)

	got := FetchPackages("arch")

	for _, key := range []string{"flatpak_packages", "snap_packages"} {
		if pkgs, ok := got[key]; ok && len(pkgs) > 0 {
			t.Errorf("%s = %q with the tool missing, want it absent or empty", key, pkgs)
		}
	}
	if want := []string{"base", "linux", "vim"}; !reflect.DeepEqual(got["official_packages"], want) {
		t.Errorf("official_packages = %q, want %q", got["official_packages"], want)
	}
}

func TestIntegrationFetchPackagesIgnoresStderr(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	t.Skip("known bug (AGENTS.md §5): FetchPackages uses CombinedOutput, so warnings and errors a fetch command prints to stderr become package names; remove this skip in the PR that fixes it")

	const noisyPacman = `#!/bin/sh
echo "warning: database file for 'extra' does not exist" >&2
case "$1" in
  -Qen) printf 'base 3-2\n' ;;
  -Qem) ;;
esac
`
	testutil.FakePATH(t, map[string]string{"pacman": noisyPacman}, pipelineTools...)

	got := FetchPackages("arch")

	if want := []string{"base"}; !reflect.DeepEqual(got["official_packages"], want) {
		t.Errorf("official_packages = %q, want %q", got["official_packages"], want)
	}
	if pkgs := nonEmpty(got["yay_packages"]); len(pkgs) > 0 {
		t.Errorf("yay_packages = %q, want no packages", pkgs)
	}
}

// nonEmpty drops empty names, so checks don't depend on how an empty list is stored.
func nonEmpty(pkgs []string) []string {
	var names []string
	for _, pkg := range pkgs {
		if pkg != "" {
			names = append(names, pkg)
		}
	}
	return names
}

func TestIntegrationFetchPackagesOtherFamilies(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// Running these would also execute the current Debian command, which writes
	// /tmp/all.txt and /tmp/manual.txt outside the test's temporary folders.
	t.Skip("known bug (AGENTS.md §5): Package fetch commands are wrong for every family except Arch (versions pinned, wrong columns, wrong ls); remove this skip in the PR that fixes it")

	tests := []struct {
		base  string
		fakes map[string]string
		want  []string
	}{
		{
			base: "debian",
			fakes: map[string]string{
				"dpkg-query": "#!/bin/sh\nprintf 'bash\\ncurl\\nlibc6\\n'\n",
				"apt-mark":   "#!/bin/sh\nprintf 'bash\\ncurl\\n'\n",
			},
			want: []string{"bash", "curl"},
		},
		{
			base:  "rhel",
			fakes: map[string]string{"rpm": "#!/bin/sh\nprintf 'bash-5.2.26-3.fc40.x86_64\\ncurl-8.6.0-7.fc40.x86_64\\n'\n"},
			want:  []string{"bash", "curl"},
		},
		{
			base:  "void",
			fakes: map[string]string{"xbps-query": "#!/bin/sh\nprintf 'ii bash-5.2.21_1   GNU Bourne Again Shell\\nii curl-8.8.0_1   Client for URLs\\n'\n"},
			want:  []string{"bash", "curl"},
		},
		{
			base:  "opensuse",
			fakes: map[string]string{"zypper": "#!/bin/sh\nprintf 'Loading repository data...\\nReading installed packages...\\n\\nS  | Name | Summary   | Type\\n---+------+-----------+--------\\ni+ | bash | The shell | package\\ni  | curl | URLs      | package\\n'\n"},
			want:  []string{"bash", "curl"},
		},
		{
			base:  "alpine",
			fakes: map[string]string{"apk": "#!/bin/sh\nprintf 'bash-5.2.26-r0\\ncurl-8.9.0-r0\\n'\n"},
			want:  []string{"bash", "curl"},
		},
		{
			base:  "nixos",
			fakes: map[string]string{"nix-env": "#!/bin/sh\nprintf 'bash-interactive-5.2p26\\ncurl-8.7.1\\n'\n"},
			want:  []string{"bash-interactive", "curl"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.base, func(t *testing.T) {
			testutil.FakePATH(t, tt.fakes, "sh", "sort", "comm", "xargs", "rm", "tail", "awk", "cut", "true")
			got := FetchPackages(tt.base)["official_packages"]
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("official_packages = %q, want %q", got, tt.want)
			}
		})
	}
}
