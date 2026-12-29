package generator

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// Fake commands for running a generated install script. Each logs its name and
// arguments to $FAKE_LOG and succeeds; sudo then runs the rest of its arguments,
// which resolve to the other fakes because PATH holds nothing else.
const (
	fakeLogger = "#!/bin/sh\nprintf '%s\\n' \"${0##*/} $*\" >> \"$FAKE_LOG\"\n"
	fakeSudo   = fakeLogger + "exec \"$@\"\n"
)

// fakeInstaller is a fake package manager that logs its arguments and, when
// asked to install flatpak, snapd or yay, copies itself in as that manager's
// command, so the script finds the manager afterwards.
const fakeInstaller = fakeLogger + installManagers

const installManagers = `for arg in "$@"; do
  case "$arg" in
    flatpak) cp "$0" "${0%/*}/flatpak" ;;
    snapd) cp "$0" "${0%/*}/snap" ;;
    yay) cp "$0" "${0%/*}/yay" ;;
  esac
done
`

// fakeArchPacman is plain Arch's pacman as a fake installer: snapd isn't in
// its repos, as it is in Manjaro's. The yay it installs is a copy that can
// install snapd.
const fakeArchPacman = fakeLogger + `if [ "${0##*/}" = pacman ]; then
  case " $* " in *" snapd "*) exit 1 ;; esac
fi
` + installManagers

// fakePackageTools are the commands an Arch install script may call, run by
// a user who isn't root.
func fakePackageTools(names ...string) map[string]string {
	fakes := map[string]string{"sudo": fakeSudo, "id": fakeID(1000)}
	for _, name := range names {
		fakes[name] = fakeLogger
	}
	return fakes
}

// runScript generates an install script, runs it under bash with only fakes
// and a few file tools on PATH, from a folder other than the script's, and
// returns the commands the fakes logged, the script's output and its exit
// error. bash gets a minimal environment (PATH, FAKE_LOG, and a temporary HOME
// and TMPDIR), so BASH_ENV, the real home and other host settings can't change
// what it runs. It fails the test if the script leaves anything in TMPDIR.
func runScript(t *testing.T, base string, packages map[string][]string, data *domain.AutomationData, fakes map[string]string) ([]string, string, error) {
	t.Helper()
	return runScriptWith(t, []string{testutil.LookPath(t, "bash")}, base, packages, data, fakes)
}

// runScriptWith is runScript with the script run by shell instead of bash.
func runScriptWith(t *testing.T, shell []string, base string, packages map[string][]string, data *domain.AutomationData, fakes map[string]string) ([]string, string, error) {
	t.Helper()
	binDir := testutil.FakePATH(t, fakes, "dirname", "cp", "mkdir", "mktemp", "rm")

	dir := t.TempDir()
	script := filepath.Join(dir, "install.sh")
	if err := GenerateInstallScript(base, packages, data, script); err != nil {
		t.Fatalf("GenerateInstallScript: %v", err)
	}
	logPath := filepath.Join(dir, "fake.log")

	cmd := exec.Command(shell[0], append(shell[1:], script)...) //nolint:gosec // runs a script this test generated, with only fake commands on PATH
	cmd.Dir = t.TempDir()
	tmpDir := t.TempDir()
	cmd.Env = []string{
		"PATH=" + binDir,
		"FAKE_LOG=" + logPath,
		"HOME=" + t.TempDir(),
		"TMPDIR=" + tmpDir,
	}
	output, runErr := cmd.CombinedOutput()
	t.Logf("script output:\n%s", output)
	if left, _ := os.ReadDir(tmpDir); len(left) > 0 {
		t.Errorf("script left %d temporary files", len(left))
	}

	logData, err := os.ReadFile(logPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("reading fake log: %v", err)
	}
	logged := strings.Split(strings.TrimSuffix(string(logData), "\n"), "\n")
	if len(logData) == 0 {
		logged = nil
	}
	return logged, string(output), runErr
}

func TestIntegrationInstallScriptArch(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	packages := map[string][]string{
		"official_packages": {"base", "vim"},
		"yay_packages":      {"visual-studio-code-bin"},
		"flatpak_packages":  {"flathub\torg.mozilla.firefox"},
		"snap_packages":     {"spotify"},
	}
	// If the host environment leaked into bash, this would log an extra line.
	bashEnv := filepath.Join(t.TempDir(), "bash_env")
	testutil.WriteFile(t, bashEnv, "printf 'BASH_ENV leaked\\n' >> \"$FAKE_LOG\"\n", 0o600)
	t.Setenv("BASH_ENV", bashEnv)

	logged, _, runErr := runScript(t, "arch", packages, nil, fakePackageTools("pacman", "yay", "flatpak", "snap", "systemctl"))
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}

	// yay, flatpak and snap are present, so nothing is bootstrapped, but snapd
	// is still started. Each source installs its packages in one go, and the
	// tab in the Flatpak entry splits it into the remote and the app ID.
	want := []string{
		"sudo pacman -S --needed --noconfirm base vim", "pacman -S --needed --noconfirm base vim",
		"yay -S --needed --noconfirm visual-studio-code-bin",
		"sudo flatpak install --noninteractive flathub org.mozilla.firefox",
		"flatpak install --noninteractive flathub org.mozilla.firefox",
		"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
		"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
		"sudo snap install spotify", "snap install spotify",
	}
	if !slices.Equal(logged, want) {
		t.Errorf("script ran\n%q\nwant\n%q", logged, want)
	}
}

func TestIntegrationInstallScriptBootstrapsMissingManagers(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	tests := []struct {
		name     string
		base     string
		packages map[string][]string
		fakes    map[string]string
		want     []string
	}{
		{
			name:     "flatpak on arch",
			base:     "arch",
			packages: map[string][]string{"flatpak_packages": {"flathub\torg.gimp.GIMP"}},
			fakes:    map[string]string{"pacman": fakeInstaller},
			want: []string{
				"sudo pacman -S --needed --noconfirm flatpak", "pacman -S --needed --noconfirm flatpak",
				"sudo flatpak install --noninteractive flathub org.gimp.GIMP", "flatpak install --noninteractive flathub org.gimp.GIMP",
			},
		},
		{
			// yay's own package isn't installed again with yay.
			name:     "yay from the repos",
			base:     "arch",
			packages: map[string][]string{"yay_packages": {"yay", "visual-studio-code-bin"}},
			fakes:    map[string]string{"pacman": fakeInstaller},
			want: []string{
				"sudo pacman -S --needed --noconfirm yay", "pacman -S --needed --noconfirm yay",
				"yay -S --needed --noconfirm visual-studio-code-bin",
			},
		},
		{
			name:     "snapd on debian",
			base:     "debian",
			packages: map[string][]string{"snap_packages": {"spotify"}},
			fakes:    map[string]string{"apt-get": fakeInstaller, "systemctl": fakeLogger},
			want: []string{
				"sudo apt-get install -y snapd", "apt-get install -y snapd",
				"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
				"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
				"sudo snap install spotify", "snap install spotify",
			},
		},
		{
			name:     "snapd from the repos on manjaro",
			base:     "arch",
			packages: map[string][]string{"snap_packages": {"spotify"}},
			fakes:    map[string]string{"pacman": fakeInstaller, "systemctl": fakeLogger},
			want: []string{
				"sudo pacman -S --needed --noconfirm snapd", "pacman -S --needed --noconfirm snapd",
				"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
				"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
				"sudo snap install spotify", "snap install spotify",
			},
		},
		{
			name:     "snapd from the AUR on arch",
			base:     "arch",
			packages: map[string][]string{"snap_packages": {"spotify"}},
			fakes:    map[string]string{"pacman": fakeArchPacman, "yay": fakeInstaller, "systemctl": fakeLogger},
			want: []string{
				"sudo pacman -S --needed --noconfirm snapd", "pacman -S --needed --noconfirm snapd",
				"yay -S --needed --noconfirm snapd",
				"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
				"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
				"sudo snap install spotify", "snap install spotify",
			},
		},
		{
			// With no AUR packages to set yay up, the Snap section does it.
			name:     "yay, then snapd, on arch",
			base:     "arch",
			packages: map[string][]string{"official_packages": {"vim"}, "snap_packages": {"spotify"}},
			fakes:    map[string]string{"pacman": fakeArchPacman, "systemctl": fakeLogger},
			want: []string{
				"sudo pacman -S --needed --noconfirm vim", "pacman -S --needed --noconfirm vim",
				"sudo pacman -S --needed --noconfirm snapd", "pacman -S --needed --noconfirm snapd",
				"sudo pacman -S --needed --noconfirm yay", "pacman -S --needed --noconfirm yay",
				"yay -S --needed --noconfirm snapd",
				"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
				"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
				"sudo snap install spotify", "snap install spotify",
			},
		},
		{
			// Installing snapd doesn't start it on Arch, so it is started even
			// though snap is there by the time the Snap section runs.
			name:     "snapd with the AUR packages on arch",
			base:     "arch",
			packages: map[string][]string{"yay_packages": {"snapd"}, "snap_packages": {"spotify"}},
			fakes:    map[string]string{"yay": fakeInstaller, "systemctl": fakeLogger},
			want: []string{
				"yay -S --needed --noconfirm snapd",
				"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
				"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
				"sudo snap install spotify", "snap install spotify",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakes := fakePackageTools()
			maps.Copy(fakes, tt.fakes)
			logged, _, runErr := runScript(t, tt.base, tt.packages, nil, fakes)
			if runErr != nil {
				t.Fatalf("install script failed: %v", runErr)
			}
			if !slices.Equal(logged, tt.want) {
				t.Errorf("script ran\n%q\nwant\n%q", logged, tt.want)
			}
		})
	}
}

func TestIntegrationInstallScriptBuildsYayFromAUR(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// pacman can't install yay, as on plain Arch. git logs the clone's folder
	// name and creates it; makepkg logs where it ran and installs a fake yay.
	pacman := fakeLogger + `case " $* " in *" yay "*) exit 1 ;; esac` + "\n"
	git := "#!/bin/sh\nprintf 'git %s %s %s %s %s\\n' \"$1\" \"$2\" \"$3\" \"$4\" \"${5##*/}\" >> \"$FAKE_LOG\"\nmkdir \"$5\"\n"
	makepkg := "#!/bin/sh\nprintf 'makepkg %s in %s\\n' \"$*\" \"${PWD##*/}\" >> \"$FAKE_LOG\"\n" + `cp "${0%/*}/yay.fake" "${0%/*}/yay"` + "\n"
	packages := map[string][]string{"yay_packages": {"visual-studio-code-bin"}}
	tryRepos := []string{
		"sudo pacman -S --needed --noconfirm yay", "pacman -S --needed --noconfirm yay",
		"sudo pacman -S --needed --noconfirm git base-devel", "pacman -S --needed --noconfirm git base-devel",
		"git clone --depth 1 https://aur.archlinux.org/yay-bin.git yay-bin",
	}

	t.Run("build works", func(t *testing.T) {
		fakes := fakePackageTools()
		fakes["pacman"], fakes["git"], fakes["makepkg"], fakes["yay.fake"] = pacman, git, makepkg, fakeLogger
		logged, _, runErr := runScript(t, "arch", packages, nil, fakes)
		if runErr != nil {
			t.Fatalf("install script failed: %v", runErr)
		}
		want := append(slices.Clone(tryRepos), "makepkg -si --noconfirm in yay-bin", "yay -S --needed --noconfirm visual-studio-code-bin")
		if !slices.Equal(logged, want) {
			t.Errorf("script ran\n%q\nwant\n%q", logged, want)
		}
	})

	t.Run("clone fails", func(t *testing.T) {
		fakes := fakePackageTools()
		fakes["pacman"], fakes["git"], fakes["makepkg"] = pacman, fakeLogger+"exit 1\n", makepkg
		logged, output, runErr := runScript(t, "arch", packages, nil, fakes)
		assertFailed(t, runErr, output, "visual-studio-code-bin")
		if slices.ContainsFunc(logged, func(line string) bool { return strings.HasPrefix(line, "makepkg") }) {
			t.Errorf("makepkg ran after the clone failed: %q", logged)
		}
		if !strings.Contains(output, "Skipped AUR packages: yay could not be installed.") {
			t.Error("no message about the skipped AUR packages")
		}
	})

	t.Run("build fails", func(t *testing.T) {
		fakes := fakePackageTools()
		fakes["pacman"], fakes["git"], fakes["makepkg"] = pacman, git, fakeLogger+"exit 1\n"
		_, output, runErr := runScript(t, "arch", packages, nil, fakes)
		assertFailed(t, runErr, output, "visual-studio-code-bin")
		if !strings.Contains(output, "Skipped AUR packages: yay could not be installed.") {
			t.Error("no message about the skipped AUR packages")
		}
	})
}

func TestIntegrationInstallScriptSkipsAURAsRoot(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	fakes := fakePackageTools("pacman", "yay")
	fakes["id"] = fakeID(0)
	packages := map[string][]string{"official_packages": {"vim"}, "yay_packages": {"visual-studio-code-bin"}}

	logged, output, runErr := runScript(t, "arch", packages, nil, fakes)
	assertFailed(t, runErr, output, "visual-studio-code-bin")
	if want := []string{"sudo pacman -S --needed --noconfirm vim", "pacman -S --needed --noconfirm vim"}; !slices.Equal(logged, want) {
		t.Errorf("script ran %q, want only %q", logged, want)
	}
	if !strings.Contains(output, "Skipped AUR packages: run this script as yourself, not with sudo, to install them.") {
		t.Error("no message about the skipped AUR packages")
	}
}

func TestIntegrationInstallScriptSkipsAUROffArch(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// snapd comes from Debian's repos with the snaps, so only the other AUR
	// package is listed as not installed.
	packages := map[string][]string{
		"official_packages": {"vim"},
		"yay_packages":      {"snapd", "visual-studio-code-bin"},
		"snap_packages":     {"spotify"},
	}
	fakes := fakePackageTools("systemctl")
	fakes["apt-get"] = fakeInstaller

	logged, output, runErr := runScript(t, "debian", packages, nil, fakes)
	assertFailed(t, runErr, output, "visual-studio-code-bin")
	want := []string{
		"sudo apt-get install -y vim", "apt-get install -y vim",
		"sudo apt-get install -y snapd", "apt-get install -y snapd",
		"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
		"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
		"sudo snap install spotify", "snap install spotify",
	}
	if !slices.Equal(logged, want) {
		t.Errorf("script ran\n%q\nwant\n%q", logged, want)
	}
	if !strings.Contains(output, "Skipped AUR packages: the AUR is only for Arch-based distros.") {
		t.Error("no message about the skipped AUR packages")
	}
}

func TestIntegrationInstallScriptSnapdAsRootOnArch(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	packages := map[string][]string{"snap_packages": {"spotify"}}
	pacmanSnapd := []string{"sudo pacman -S --needed --noconfirm snapd", "pacman -S --needed --noconfirm snapd"}

	t.Run("from the repos", func(t *testing.T) {
		fakes := fakePackageTools("systemctl")
		fakes["pacman"], fakes["id"] = fakeInstaller, fakeID(0)
		logged, _, runErr := runScript(t, "arch", packages, nil, fakes)
		if runErr != nil {
			t.Fatalf("install script failed: %v", runErr)
		}
		if !slices.Contains(logged, "snap install spotify") || !slices.Equal(logged[:2], pacmanSnapd) {
			t.Errorf("script ran %q, want snapd from pacman, then the snaps", logged)
		}
	})

	t.Run("only in the AUR", func(t *testing.T) {
		fakes := fakePackageTools()
		fakes["pacman"], fakes["id"] = fakeArchPacman, fakeID(0)
		logged, output, runErr := runScript(t, "arch", packages, nil, fakes)
		assertFailed(t, runErr, output, "spotify")
		if !slices.Equal(logged, pacmanSnapd) {
			t.Errorf("script ran %q, want only %q as root", logged, pacmanSnapd)
		}
		for _, msg := range []string{
			"snapd is in the AUR: run this script as yourself, not with sudo, to install it.",
			"Skipped Snap packages: snapd could not be installed.",
		} {
			if !strings.Contains(output, msg) {
				t.Errorf("output has no %q", msg)
			}
		}
	})
}

func TestIntegrationInstallScriptSkipsManagersItCannotInstall(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	packages := map[string][]string{
		"yay_packages":     {"visual-studio-code-bin"},
		"flatpak_packages": {"flathub\torg.gimp.GIMP"},
		"snap_packages":    {"spotify"},
	}
	data := &domain.AutomationData{UserCronjobs: []domain.Cronjob{{Content: "0 * * * * echo hi\n", Type: "user"}}}
	fakes := fakePackageTools()
	fakes["pacman"] = fakeLogger + "exit 1\n"
	fakes["crontab"] = fakeCrontab

	logged, output, runErr := runScript(t, "arch", packages, data, fakes)
	assertFailed(t, runErr, output, "visual-studio-code-bin", "org.gimp.GIMP", "spotify")
	for _, msg := range []string{
		"Skipped AUR packages: yay could not be installed.",
		"Skipped Flatpak packages: flatpak could not be installed.",
		"Skipped Snap packages: snapd could not be installed.",
	} {
		if !strings.Contains(output, msg) {
			t.Errorf("output has no %q", msg)
		}
	}
	if !slices.Contains(logged, "crontab 0 * * * * echo hi") {
		t.Errorf("the script stopped before restoring the crontab; ran %q", logged)
	}
	// The Snap section doesn't try again to set up the yay the AUR section couldn't.
	if n := strings.Count(strings.Join(logged, "\n"), "sudo pacman -S --needed --noconfirm yay"); n != 1 {
		t.Errorf("script tried to install yay %d times, want once: %q", n, logged)
	}
}

func TestIntegrationInstallScriptRetriesFailedBatch(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	fakes := fakePackageTools()
	fakes["pacman"] = fakeLogger + `case " $* " in *" broken "*) exit 1 ;; esac` + "\n"

	t.Run("batch", func(t *testing.T) {
		packages := map[string][]string{"official_packages": {"broken", "vim", "git"}}
		logged, output, runErr := runScript(t, "arch", packages, nil, fakes)
		assertFailed(t, runErr, output, "broken")
		// One bad name fails the whole batch, so each package is tried on its own.
		want := []string{
			"sudo pacman -S --needed --noconfirm broken vim git", "pacman -S --needed --noconfirm broken vim git",
			"sudo pacman -S --needed --noconfirm broken", "pacman -S --needed --noconfirm broken",
			"sudo pacman -S --needed --noconfirm vim", "pacman -S --needed --noconfirm vim",
			"sudo pacman -S --needed --noconfirm git", "pacman -S --needed --noconfirm git",
		}
		if !slices.Equal(logged, want) {
			t.Errorf("script ran\n%q\nwant\n%q", logged, want)
		}
	})

	t.Run("single package", func(t *testing.T) {
		packages := map[string][]string{"official_packages": {"broken"}}
		logged, output, runErr := runScript(t, "arch", packages, nil, fakes)
		assertFailed(t, runErr, output, "broken")
		// A single package isn't retried, so a slow AUR build doesn't run twice.
		if want := []string{"sudo pacman -S --needed --noconfirm broken", "pacman -S --needed --noconfirm broken"}; !slices.Equal(logged, want) {
			t.Errorf("script ran %q, want %q", logged, want)
		}
	})
}

func TestIntegrationInstallScriptRunsWithSh(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// Debian and Ubuntu's sh is dash, and Alpine's is BusyBox ash. Neither has
	// bash arrays, so `sh install.sh` must work without them.
	var shell []string
	if dash, err := exec.LookPath("dash"); err == nil {
		shell = []string{dash}
	} else if busybox, err := exec.LookPath("busybox"); err == nil {
		shell = []string{busybox, "sh"}
	} else {
		t.Skip("no dash or busybox to run the script with")
	}
	packages := map[string][]string{
		"official_packages": {"broken", "vim"},
		"yay_packages":      {"visual-studio-code-bin"},
		"flatpak_packages":  {"flathub\torg.mozilla.firefox"},
		"snap_packages":     {"spotify", "core22"},
	}
	data := &domain.AutomationData{UserCronjobs: []domain.Cronjob{{Content: "0 * * * * echo hi\n", Type: "user"}}}
	fakes := fakePackageTools("yay", "flatpak", "snap", "systemctl")
	fakes["pacman"] = fakeLogger + `case " $* " in *" broken "*) exit 1 ;; esac` + "\n"
	fakes["crontab"] = fakeCrontab

	logged, output, runErr := runScriptWith(t, shell, "arch", packages, data, fakes)
	assertFailed(t, runErr, output, "broken")
	for _, want := range []string{
		"pacman -S --needed --noconfirm vim",
		"yay -S --needed --noconfirm visual-studio-code-bin",
		"flatpak install --noninteractive flathub org.mozilla.firefox",
		"snap install spotify core22",
		"crontab 0 * * * * echo hi",
	} {
		if !slices.Contains(logged, want) {
			t.Errorf("no %q in what the script ran: %q", want, logged)
		}
	}
}

// assertFailed checks that the script exited with 1 after listing exactly
// names as the packages it couldn't install.
func assertFailed(t *testing.T, runErr error, output string, names ...string) {
	t.Helper()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 1 {
		t.Errorf("script exit error = %v, want exit status 1", runErr)
	}
	want := "These packages could not be installed:\n"
	for _, name := range names {
		want += "  " + name + "\n"
	}
	if !strings.HasSuffix(output, want) {
		t.Errorf("output doesn't end with\n%s", want)
	}
}

// Fake install and crontab log the first line of the file they were given,
// which proves the file the script points them at exists.
const (
	fakeInstall = `#!/bin/sh
# Called as: install -D -m MODE SOURCE DEST
if IFS= read -r first < "$4"; then
  printf 'install %s %s %s\n' "$3" "$5" "$first" >> "$FAKE_LOG"
else
  printf 'install %s missing source %s\n' "$5" "$4" >> "$FAKE_LOG"
fi
`
	fakeCrontab = `#!/bin/sh
if IFS= read -r first < "$1"; then
  printf 'crontab %s\n' "$first" >> "$FAKE_LOG"
else
  printf 'crontab missing source %s\n' "$1" >> "$FAKE_LOG"
fi
`
)

func TestIntegrationInstallScriptAutomation(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	data := &domain.AutomationData{
		SystemDServices: []domain.SystemDUnit{
			{Name: "backup.service", Content: "[Service]\n", UnitType: "service", IsEnabled: true, Mode: 0o600},
			{Name: "manual.service", Content: "[Unit]\n", UnitType: "service"},
		},
		UserCronjobs: []domain.Cronjob{
			{Content: "0 * * * * echo hi\n", Type: "user"},
		},
		SystemCronjobs: []domain.Cronjob{
			{Path: "/etc/cron.d/backup", Content: "0 3 * * * root /usr/local/bin/backup\n", Type: "cron_d"},
		},
	}
	fakes := fakePackageTools("pacman", "systemctl")
	fakes["install"] = fakeInstall
	fakes["crontab"] = fakeCrontab
	logged, _, runErr := runScript(t, "arch", map[string][]string{"official_packages": {"vim"}}, data, fakes)
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}

	var ran []string
	for _, line := range logged {
		if !strings.HasPrefix(line, "sudo ") && !strings.Contains(line, "pacman") {
			ran = append(ran, line)
		}
	}
	want := []string{
		"install 0600 /etc/systemd/system/backup.service [Service]",
		"install 0644 /etc/systemd/system/manual.service [Unit]",
		"systemctl daemon-reload",
		"systemctl enable --now backup.service",
		"crontab 0 * * * * echo hi",
		"install 0644 /etc/cron.d/backup 0 3 * * * root /usr/local/bin/backup",
	}
	if !slices.Equal(ran, want) {
		t.Errorf("script ran\n%q\nwant\n%q", ran, want)
	}
}

func TestIntegrationInstallScriptAutomationKeepsGoing(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	data := &domain.AutomationData{
		SystemDServices: []domain.SystemDUnit{{Name: "backup.service", Content: "[Service]\n", UnitType: "service", IsEnabled: true}},
		UserCronjobs:    []domain.Cronjob{{Content: "0 * * * * echo hi\n", Type: "user"}},
	}
	// Every privileged step fails, as it would without systemd or with a wrong sudo password.
	fakes := fakePackageTools("pacman")
	fakes["sudo"] = fakeLogger + "exit 1\n"
	fakes["crontab"] = fakeCrontab
	logged, _, runErr := runScript(t, "arch", nil, data, fakes)
	if runErr != nil {
		t.Fatalf("install script stopped on a failed automation step: %v", runErr)
	}
	if !slices.Contains(logged, "crontab 0 * * * * echo hi") {
		t.Errorf("user crontab not restored after the unit steps failed; ran %q", logged)
	}
}

func TestIntegrationInstallScriptAutomationAsRoot(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	data := &domain.AutomationData{UserCronjobs: []domain.Cronjob{{Content: "0 * * * * echo hi\n", Type: "user"}}}
	fakes := fakePackageTools("pacman")
	fakes["crontab"] = fakeCrontab
	fakes["id"] = fakeID(0)
	logged, _, runErr := runScript(t, "arch", nil, data, fakes)
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}
	if slices.ContainsFunc(logged, func(line string) bool { return strings.HasPrefix(line, "crontab") }) {
		t.Errorf("script run as root installed the user crontab, which would give the jobs to root: %q", logged)
	}
}

// fakeID is an id command that reports uid for `id -u`.
func fakeID(uid int) string {
	return fmt.Sprintf("#!/bin/sh\n[ \"$*\" = -u ] && echo %d\n", uid)
}

func TestIntegrationInstallScriptNoOptionalManagersWhenNoneUsed(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// What older versions of FetchPackages recorded on a system without Flatpak and Snap.
	packages := map[string][]string{
		"official_packages": {"vim"},
		"flatpak_packages":  {""},
		"snap_packages":     {""},
	}
	logged, _, runErr := runScript(t, "arch", packages, nil, fakePackageTools("pacman", "systemctl"))
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}
	want := []string{"sudo pacman -S --needed --noconfirm vim", "pacman -S --needed --noconfirm vim"}
	if !slices.Equal(logged, want) {
		t.Errorf("script ran %q, want only %q", logged, want)
	}
}

func TestIntegrationInstallScriptQuotesPackageNames(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	// Logs each argument on its own line, so splitting shows.
	const argLogger = "#!/bin/sh\nfor arg in \"$@\"; do printf '%s arg %s\\n' \"${0##*/}\" \"$arg\" >> \"$FAKE_LOG\"; done\n"
	fakes := fakePackageTools("pwned")
	for _, name := range []string{"pacman", "yay", "flatpak", "snap"} {
		fakes[name] = argLogger
	}
	packages := map[string][]string{
		"official_packages": {"vim;pwned"},
		"yay_packages":      {"$(pwned)"},
		"flatpak_packages":  {"it's\tapp`pwned`"},
		"snap_packages":     {"a b|pwned"},
	}

	logged, _, runErr := runScript(t, "arch", packages, nil, fakes)
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}
	if slices.ContainsFunc(logged, func(line string) bool { return strings.HasPrefix(line, "pwned") }) {
		t.Errorf("a package name ran a command: %q", logged)
	}
	for _, want := range []string{"pacman arg vim;pwned", "yay arg $(pwned)", "flatpak arg it's", "flatpak arg app`pwned`", "snap arg a b|pwned"} {
		if !slices.Contains(logged, want) {
			t.Errorf("no %q line: a package name wasn't passed as one argument; logged %q", want, logged)
		}
	}
}
