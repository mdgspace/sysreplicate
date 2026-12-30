package generator

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/core/automation"
	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// wantHeader starts the list of packages that didn't install.
const wantHeader = `#!/bin/bash
echo 'Starting package installation...'

# Packages that didn't install, one per line, printed at the end.
failed=''
add_failed() {
  for name in "$@"; do
    failed="$failed  $name
"
  done
}
`

// wantSummary lists the packages that failed and exits with 1 if there were any.
var wantSummary = []string{
	"",
	`if [ -n "$failed" ]; then`,
	"  echo 'These packages could not be installed:'",
	`  printf '%s' "$failed"`,
	"  exit 1",
	"fi",
}

// wantBatch is what the script runs for two or more names: one install, then
// one per name if that fails. indent is put before every line.
func wantBatch(indent, cmd, quotedNames string) []string {
	return []string{
		indent + "set -- " + quotedNames,
		indent + "if ! " + cmd + ` "$@"; then`,
		indent + "  echo 'Installing them one at a time...'",
		indent + `  for pkg in "$@"; do`,
		indent + "    " + cmd + ` "$pkg" || add_failed "$pkg"`,
		indent + "  done",
		indent + "fi",
	}
}

// generate writes an install script into a temporary folder and returns its lines.
func generate(t *testing.T, base string, packages map[string][]string, data *domain.AutomationData) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "install.sh")
	if err := GenerateInstallScript(base, packages, data, path); err != nil {
		t.Fatalf("GenerateInstallScript(%s): %v", base, err)
	}
	script := testutil.ReadFile(t, path)
	if !strings.HasPrefix(script, wantHeader) {
		t.Fatalf("script doesn't start with the bash header:\n%s", script)
	}
	lines := strings.Split(strings.TrimSuffix(script, "\n"), "\n")
	if !slices.Equal(lines[max(0, len(lines)-len(wantSummary)):], wantSummary) {
		t.Fatalf("script doesn't end with the failure summary:\n%s", script)
	}
	return lines
}

// assertBlock checks that header appears once and is followed directly by body.
func assertBlock(t *testing.T, lines []string, header string, body []string) {
	t.Helper()
	i := slices.Index(lines, header)
	if i < 0 {
		t.Errorf("no %q line in script:\n%s", header, strings.Join(lines, "\n"))
		return
	}
	if slices.Index(lines[i+1:], header) >= 0 {
		t.Errorf("%q appears twice in script", header)
	}
	end := min(i+1+len(body), len(lines))
	if got := lines[i+1 : end]; !slices.Equal(got, body) {
		t.Errorf("after %q got\n%q\nwant\n%q", header, got, body)
	}
}

func TestGenerateInstallScriptFamilies(t *testing.T) {
	tests := []struct {
		base       string
		installCmd string
		pkgPrefix  string
	}{
		{"debian", "sudo apt-get install -y", ""},
		{"arch", "sudo pacman -S --needed --noconfirm", ""},
		{"rhel", "sudo dnf install -y", ""},
		{"fedora", "sudo dnf install -y", ""},
		{"void", "sudo xbps-install -y", ""},
		{"opensuse", "sudo zypper install -y", ""},
		{"alpine", "sudo apk add", ""},
		{"nixos", "nix-env -iA", "nixpkgs."},
		{"gentoo", "sudo emerge -q", ""},
	}
	for _, tt := range tests {
		t.Run(tt.base, func(t *testing.T) {
			lines := generate(t, tt.base, map[string][]string{
				"official_packages": {"curl", "", "git"},
			}, nil)
			names := "'" + tt.pkgPrefix + "curl' '" + tt.pkgPrefix + "git'"
			assertBlock(t, lines, "echo 'Installing packages with "+tt.installCmd+"...'", wantBatch("", tt.installCmd, names))
			if want := strings.Count(wantHeader, "\n") + 1 + 7 + len(wantSummary); len(lines) != want {
				t.Errorf("script has %d lines, want %d (header, banner, install, summary):\n%s", len(lines), want, strings.Join(lines, "\n"))
			}
		})
	}
}

func TestGenerateInstallScriptUnknownFamily(t *testing.T) {
	packages := map[string][]string{
		"official_packages": {"curl"},
		"flatpak_packages":  {"flathub\torg.mozilla.firefox"},
	}
	header := slices.Concat(strings.Split(strings.TrimSuffix(wantHeader, "\n"), "\n"),
		[]string{"echo 'Unsupported distro: skipping package installation.'"})
	if lines, want := generate(t, "unknown", packages, nil), slices.Concat(header, wantSummary); !slices.Equal(lines, want) {
		t.Errorf("script = %q, want %q", lines, want)
	}

	data := &domain.AutomationData{UserCronjobs: []domain.Cronjob{{Content: "0 * * * * echo hi\n", Type: "user"}}}
	want := slices.Concat(header, []string{"", "echo 'Restoring automation files...'"}, automation.GenerateRestorationCommands(data), wantSummary)
	if lines := generate(t, "unknown", packages, data); !slices.Equal(lines, want) {
		t.Errorf("script with automation = %q, want %q", lines, want)
	}
}

func TestGenerateInstallScriptAllSources(t *testing.T) {
	lines := generate(t, "arch", map[string][]string{
		"official_packages": {"base", "vim"},
		"yay_packages":      {"visual-studio-code-bin"},
		"flatpak_packages":  {"flathub\torg.mozilla.firefox"},
		"snap_packages":     {"core22", "spotify"},
		"unknown_source":    {"ignored"},
	}, nil)

	assertBlock(t, lines, "echo 'Installing packages with sudo pacman -S --needed --noconfirm...'",
		wantBatch("", "sudo pacman -S --needed --noconfirm", "'base' 'vim'"))
	// The rest of the AUR section is checked in TestGenerateInstallScriptYayBootstrap.
	if !slices.Contains(lines, "    yay -S --needed --noconfirm 'visual-studio-code-bin' || add_failed 'visual-studio-code-bin'") {
		t.Errorf("no AUR install line in script:\n%s", strings.Join(lines, "\n"))
	}
	assertBlock(t, lines, "echo 'Installing Flatpak packages...'", []string{
		"if ! command -v flatpak >/dev/null; then",
		"  echo 'flatpak not found, installing flatpak...'",
		"  sudo pacman -S --needed --noconfirm flatpak",
		"fi",
		"if ! command -v flatpak >/dev/null; then",
		"  echo 'Skipped Flatpak packages: flatpak could not be installed.'",
		"  add_failed 'org.mozilla.firefox'",
		"else",
		"  sudo flatpak install --noninteractive 'flathub' 'org.mozilla.firefox' || add_failed 'org.mozilla.firefox'",
		"fi",
	})
	// The snapd setup on Arch is checked in TestGenerateInstallScriptArchSnapdBootstrap.
	assertBlock(t, lines, "  echo 'Skipped Snap packages: snapd could not be installed.'", slices.Concat([]string{
		"  add_failed 'core22' 'spotify'",
		"else",
		"  sudo systemctl enable --now snapd.socket &&",
		"    sudo snap wait system seed.loaded",
	}, wantBatch("  ", "sudo snap install", "'core22' 'spotify'"), []string{
		"fi",
	}))
	if slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "ignored") }) {
		t.Error("packages from an unknown source were written to the script")
	}
}

func TestGenerateInstallScriptSectionOrder(t *testing.T) {
	packages := map[string][]string{
		"snap_packages":     {"spotify"},
		"flatpak_packages":  {"flathub\torg.mozilla.firefox"},
		"yay_packages":      {"visual-studio-code-bin"},
		"official_packages": {"vim"},
	}
	banners := []string{
		"echo 'Installing packages with sudo pacman -S --needed --noconfirm...'",
		"echo 'Installing AUR packages...'",
		"echo 'Installing Flatpak packages...'",
		"echo 'Installing Snap packages...'",
	}
	// Map order changes between runs, so a few runs would catch a section that follows it.
	for range 5 {
		lines := generate(t, "arch", packages, nil)
		last := -1
		for _, banner := range banners {
			i := slices.Index(lines, banner)
			if i <= last {
				t.Fatalf("%q is out of order (want official, AUR, Flatpak, Snap):\n%s", banner, strings.Join(lines, "\n"))
			}
			last = i
		}
	}
}

func TestGenerateInstallScriptOptionalManagersUseFamilyCommand(t *testing.T) {
	lines := generate(t, "debian", map[string][]string{
		"flatpak_packages": {"flathub\torg.gimp.GIMP"},
		"snap_packages":    {"spotify"},
	}, nil)
	assertBlock(t, lines, "  echo 'flatpak not found, installing flatpak...'", []string{
		"  sudo apt-get install -y flatpak",
		"fi",
	})
	assertBlock(t, lines, "  echo 'snap not found, installing snapd...'", []string{
		"  sudo apt-get install -y snapd",
		"fi",
	})
}

func TestGroupByRemote(t *testing.T) {
	remotes, apps := groupByRemote([]string{
		"flathub\torg.gimp.GIMP",
		"org.example.NoRemote",
		"fedora\torg.gnome.Maps",
		"flathub\tcom.spotify.Client",
	})
	if want := []string{"flathub", "", "fedora"}; !slices.Equal(remotes, want) {
		t.Errorf("remotes = %q, want %q", remotes, want)
	}
	want := map[string][]string{
		"flathub": {"org.gimp.GIMP", "com.spotify.Client"},
		"":        {"org.example.NoRemote"},
		"fedora":  {"org.gnome.Maps"},
	}
	if !maps.EqualFunc(apps, want, slices.Equal) {
		t.Errorf("apps = %q, want %q", apps, want)
	}
}

func TestGenerateInstallScriptFlatpakRemotes(t *testing.T) {
	lines := generate(t, "arch", map[string][]string{"flatpak_packages": {
		"flathub\torg.mozilla.firefox",
		"fedora\torg.gnome.Maps",
		"flathub\tcom.spotify.Client",
	}}, nil)
	// One install per remote, since flatpak install takes a single remote.
	want := slices.Concat(
		[]string{
			"  add_failed 'org.mozilla.firefox' 'com.spotify.Client' 'org.gnome.Maps'",
			"else",
		},
		wantBatch("  ", "sudo flatpak install --noninteractive 'flathub'", "'org.mozilla.firefox' 'com.spotify.Client'"),
		[]string{
			"  sudo flatpak install --noninteractive 'fedora' 'org.gnome.Maps' || add_failed 'org.gnome.Maps'",
			"fi",
		})
	assertBlock(t, lines, "  echo 'Skipped Flatpak packages: flatpak could not be installed.'", want)
}

func TestGenerateInstallScriptAutomation(t *testing.T) {
	data := &domain.AutomationData{
		SystemDServices: []domain.SystemDUnit{
			{Name: "backup.service", Path: "/etc/systemd/system/backup.service", Content: "[Service]\n", UnitType: "service"},
		},
		UserCronjobs: []domain.Cronjob{
			{Content: "0 * * * * echo hi\n", Type: "user"},
		},
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "install.sh")
	if err := GenerateInstallScript("arch", map[string][]string{"official_packages": {"vim"}}, data, path); err != nil {
		t.Fatalf("GenerateInstallScript: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(testutil.ReadFile(t, path), "\n"), "\n")

	// The automation commands come after the packages, behind a blank line and a
	// banner, and before the summary of packages that failed.
	want := slices.Concat([]string{"", "echo 'Restoring automation files...'"}, automation.GenerateRestorationCommands(data), wantSummary)
	if len(lines) < len(want) {
		t.Fatalf("script too short:\n%s", strings.Join(lines, "\n"))
	}
	if got := lines[len(lines)-len(want):]; !slices.Equal(got, want) {
		t.Errorf("script ends with\n%q\nwant\n%q", got, want)
	}

	// The files the commands copy sit beside the script.
	for file, content := range map[string]string{
		"automation/systemd/backup.service": "[Service]\n",
		"automation/cron/user-crontab":      "0 * * * * echo hi\n",
	} {
		if got := testutil.ReadFile(t, filepath.Join(dir, file)); got != content {
			t.Errorf("%s = %q, want %q", file, got, content)
		}
	}

	for name, noAutomation := range map[string]*domain.AutomationData{"nil": nil, "empty": {}} {
		t.Run(name+" automation", func(t *testing.T) {
			dir := t.TempDir()
			if err := GenerateInstallScript("arch", map[string][]string{"official_packages": {"vim"}}, noAutomation, filepath.Join(dir, "install.sh")); err != nil {
				t.Fatalf("GenerateInstallScript: %v", err)
			}
			if strings.Contains(testutil.ReadFile(t, filepath.Join(dir, "install.sh")), "Restoring automation files") {
				t.Errorf("automation section written for %s data", name)
			}
			if _, err := os.Lstat(filepath.Join(dir, "automation")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("automation folder written for %s data (Lstat error %v)", name, err)
			}
		})
	}
}

func TestGenerateInstallScriptAutomationFilesError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete files in a read-only folder")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "automation", "systemd")
	testutil.WriteFile(t, filepath.Join(locked, "old.service"), "", 0o600)
	if err := os.Chmod(locked, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) }) //nolint:gosec // lets t.TempDir clean up the folder

	path := filepath.Join(dir, "install.sh")
	data := &domain.AutomationData{SystemDServices: []domain.SystemDUnit{{Name: "backup.service", UnitType: "service"}}}
	if err := GenerateInstallScript("arch", nil, data, path); err == nil {
		t.Fatal("GenerateInstallScript returned no error when the automation files couldn't be written")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("script %s was left behind without its automation files (Lstat error %v)", path, err)
	}
}

func TestGenerateInstallScriptCreateError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "install.sh")
	if err := GenerateInstallScript("arch", nil, nil, path); err == nil {
		t.Error("GenerateInstallScript into a missing folder returned no error")
	}
}

func TestGenerateInstallScriptRemovesFailedScript(t *testing.T) {
	path := testutil.FullDiskPath(t, "install.sh")
	err := GenerateInstallScript("arch", map[string][]string{"official_packages": {"git"}}, nil, path)
	if !errors.Is(err, syscall.ENOSPC) {
		t.Fatalf("GenerateInstallScript error = %v, want ENOSPC", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("half-written script %s was left behind (Lstat error %v)", path, err)
	}
}

func TestGenerateInstallScriptLeavesOutOptions(t *testing.T) {
	lines := generate(t, "debian", map[string][]string{
		"official_packages": {"-oDPkg::Pre-Invoke::=touch /tmp/pwned", "curl"},
		"flatpak_packages":  {"--from=https://example.com/app.flatpakref\tapp", "flathub\t--user", "flathub\torg.gimp.GIMP"},
		"snap_packages":     {"--dangerous"},
	}, nil)
	script := strings.Join(lines, "\n")
	for _, option := range []string{"-oDPkg", "--from", "--user", "--dangerous"} {
		if strings.Contains(script, option) {
			t.Errorf("script passes %q, which the package manager would read as an option:\n%s", option, script)
		}
	}
	for _, name := range []string{"'curl'", "'org.gimp.GIMP'"} {
		if !strings.Contains(script, name) {
			t.Errorf("script lost %s:\n%s", name, script)
		}
	}
	// The Snap section's only name was dropped, so the section is too.
	if strings.Contains(script, "snap") {
		t.Errorf("script has a Snap section without snaps:\n%s", script)
	}
}

func TestGenerateInstallScriptSkipsEmptyLists(t *testing.T) {
	// Older backups record a missing Flatpak or Snap, and an empty AUR list, as [""].
	for name, packages := range map[string]map[string][]string{
		"blank names": {
			"official_packages": {"", "  "},
			"yay_packages":      {""},
			"flatpak_packages":  {""},
			"snap_packages":     {""},
		},
		"empty lists": {
			"official_packages": {},
			"yay_packages":      nil,
			"flatpak_packages":  {},
		},
	} {
		t.Run(name, func(t *testing.T) {
			lines := generate(t, "arch", packages, nil)
			want := slices.Concat(strings.Split(strings.TrimSuffix(wantHeader, "\n"), "\n"), wantSummary)
			if !slices.Equal(lines, want) {
				t.Errorf("script = %q, want only the header and summary %q", lines, want)
			}
		})
	}
}

func TestGenerateInstallScriptTrimsNames(t *testing.T) {
	lines := generate(t, "arch", map[string][]string{"official_packages": {" vim\n"}}, nil)
	assertBlock(t, lines, "echo 'Installing packages with sudo pacman -S --needed --noconfirm...'", []string{
		"sudo pacman -S --needed --noconfirm 'vim' || add_failed 'vim'",
	})
}

func TestGenerateInstallScriptArchSnapdBootstrap(t *testing.T) {
	// snapd comes from the repos where a distro carries it, as Manjaro does,
	// and is otherwise built from the AUR with yay, which is set up first when
	// no AUR section did. Neither builds as root.
	lines := generate(t, "arch", map[string][]string{"snap_packages": {"spotify"}}, nil)
	assertBlock(t, lines, "  echo 'snap not found, installing snapd...'", []string{
		"  if ! sudo pacman -S --needed --noconfirm snapd; then",
		"    echo 'snapd is not in your repos, installing it from the AUR...'",
		`    if [ "$(id -u)" -eq 0 ]; then`,
		"      echo 'snapd is in the AUR: run this script as yourself, not with sudo, to install it.'",
		"    else",
		"      if ! command -v yay >/dev/null; then",
		"        echo 'yay not found, installing yay...'",
		"        if ! sudo pacman -S --needed --noconfirm yay; then",
		"          echo 'yay is not in your repos, building it from the AUR...'",
		"          if build_dir=$(mktemp -d); then",
		"            sudo pacman -S --needed --noconfirm git base-devel &&",
		`              git clone --depth 1 https://aur.archlinux.org/yay-bin.git "$build_dir/yay-bin" &&`,
		`              (cd "$build_dir/yay-bin" && makepkg -si --noconfirm)`,
		`            rm -rf "$build_dir"`,
		"          fi",
		"        fi",
		"      fi",
		"      command -v yay >/dev/null && yay -S --needed --noconfirm snapd",
		"    fi",
		"  fi",
		"fi",
	})

	// After an AUR section, yay is either there or couldn't be set up.
	lines = generate(t, "arch", map[string][]string{"yay_packages": {"zoom"}, "snap_packages": {"spotify"}}, nil)
	assertBlock(t, lines, "  echo 'snap not found, installing snapd...'", []string{
		"  if ! sudo pacman -S --needed --noconfirm snapd; then",
		"    echo 'snapd is not in your repos, installing it from the AUR...'",
		`    if [ "$(id -u)" -eq 0 ]; then`,
		"      echo 'snapd is in the AUR: run this script as yourself, not with sudo, to install it.'",
		"    else",
		"      command -v yay >/dev/null && yay -S --needed --noconfirm snapd",
		"    fi",
		"  fi",
		"fi",
	})
}

func TestGenerateInstallScriptYayBootstrap(t *testing.T) {
	lines := generate(t, "arch", map[string][]string{"yay_packages": {"visual-studio-code-bin"}}, nil)
	// yay comes from the repos where a distro carries it, as Manjaro does, and
	// is otherwise built from the AUR. Neither works as root.
	assertBlock(t, lines, "echo 'Installing AUR packages...'", []string{
		`if [ "$(id -u)" -eq 0 ]; then`,
		"  echo 'Skipped AUR packages: run this script as yourself, not with sudo, to install them.'",
		"  add_failed 'visual-studio-code-bin'",
		"else",
		"  if ! command -v yay >/dev/null; then",
		"    echo 'yay not found, installing yay...'",
		"    if ! sudo pacman -S --needed --noconfirm yay; then",
		"      echo 'yay is not in your repos, building it from the AUR...'",
		"      if build_dir=$(mktemp -d); then",
		"        sudo pacman -S --needed --noconfirm git base-devel &&",
		`          git clone --depth 1 https://aur.archlinux.org/yay-bin.git "$build_dir/yay-bin" &&`,
		`          (cd "$build_dir/yay-bin" && makepkg -si --noconfirm)`,
		`        rm -rf "$build_dir"`,
		"      fi",
		"    fi",
		"  fi",
		"  if ! command -v yay >/dev/null; then",
		"    echo 'Skipped AUR packages: yay could not be installed.'",
		"    add_failed 'visual-studio-code-bin'",
		"  else",
		"    yay -S --needed --noconfirm 'visual-studio-code-bin' || add_failed 'visual-studio-code-bin'",
		"  fi",
		"fi",
	})
}

func TestGenerateInstallScriptSkipsAUROffArch(t *testing.T) {
	// A backup from Arch restored on another family: the AUR packages are
	// listed as not installed, and yay is never set up.
	for _, base := range []string{"debian", "fedora", "nixos"} {
		t.Run(base, func(t *testing.T) {
			lines := generate(t, base, map[string][]string{
				"official_packages": {"vim"},
				"yay_packages":      {"visual-studio-code-bin", "yay", "zoom"},
			}, nil)
			assertBlock(t, lines, "echo 'Skipped AUR packages: the AUR is only for Arch-based distros.'", []string{
				"add_failed 'visual-studio-code-bin' 'zoom'",
			})
			if slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "yay") || strings.Contains(line, "pacman") }) {
				t.Errorf("script sets up or lists yay off Arch:\n%s", strings.Join(lines, "\n"))
			}
		})
	}

	// With only yay's own builds, there is nothing to list.
	lines := generate(t, "debian", map[string][]string{"yay_packages": {"yay-bin"}}, nil)
	if slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "AUR") }) {
		t.Errorf("script has an AUR line for yay alone:\n%s", strings.Join(lines, "\n"))
	}
}

func TestSkippedAURPackages(t *testing.T) {
	tests := []struct {
		name     string
		packages map[string][]string
		want     []string
	}{
		{"none", nil, nil},
		{"blank names from older archives", map[string][]string{"yay_packages": {""}}, nil},
		{"yay's own builds", map[string][]string{"yay_packages": {"yay", "yay-bin", "yay-git", "zoom"}}, []string{"zoom"}},
		{"snapd for the snaps", map[string][]string{"yay_packages": {"snapd", "zoom"}, "snap_packages": {"spotify"}}, []string{"zoom"}},
		{"snapd without snaps", map[string][]string{"yay_packages": {"snapd", "zoom"}}, []string{"snapd", "zoom"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SkippedAURPackages(tt.packages); !slices.Equal(got, tt.want) {
				t.Errorf("SkippedAURPackages() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGenerateInstallScriptLeavesOutYay(t *testing.T) {
	// yay is set up before the AUR packages install, so installing yay's own
	// package as well would only conflict with it.
	// If yay can't be set up, all of them are listed as not installed.
	lines := generate(t, "arch", map[string][]string{"yay_packages": {"yay", "visual-studio-code-bin", "yay-git"}}, nil)
	assertBlock(t, lines, "    echo 'Skipped AUR packages: yay could not be installed.'", []string{
		"    add_failed 'yay' 'visual-studio-code-bin' 'yay-git'",
		"  else",
		"    yay -S --needed --noconfirm 'visual-studio-code-bin' || add_failed 'visual-studio-code-bin'",
		"  fi",
	})

	// With nothing else to install, the section only sets yay up.
	lines = generate(t, "arch", map[string][]string{"yay_packages": {"yay-bin"}}, nil)
	assertBlock(t, lines, "    echo 'Skipped AUR packages: yay could not be installed.'", []string{
		"    add_failed 'yay-bin'",
		"  fi",
		"fi",
	})
	if slices.ContainsFunc(lines, func(line string) bool { return strings.Contains(line, "yay -S") }) {
		t.Errorf("script installs yay with yay:\n%s", strings.Join(lines, "\n"))
	}
}
