package generator

import (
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
const fakeInstaller = fakeLogger + `for arg in "$@"; do
  case "$arg" in
    flatpak) cp "$0" "${0%/*}/flatpak" ;;
    snapd) cp "$0" "${0%/*}/snap" ;;
    yay) cp "$0" "${0%/*}/yay" ;;
  esac
done
`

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
	bash := testutil.LookPath(t, "bash")
	binDir := testutil.FakePATH(t, fakes, "dirname", "cp", "mkdir", "mktemp", "rm")

	dir := t.TempDir()
	script := filepath.Join(dir, "install.sh")
	if err := GenerateInstallScript(base, packages, data, script); err != nil {
		t.Fatalf("GenerateInstallScript: %v", err)
	}
	logPath := filepath.Join(dir, "fake.log")

	cmd := exec.Command(bash, script) //nolint:gosec // runs a script this test generated, with only fake commands on PATH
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

func sorted(lines []string) []string {
	out := slices.Clone(lines)
	slices.Sort(out)
	return out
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
	// is still started. The tab in the Flatpak entry splits it into the remote
	// and the app ID.
	want := []string{
		"sudo pacman -S --noconfirm base", "pacman -S --noconfirm base",
		"sudo pacman -S --noconfirm vim", "pacman -S --noconfirm vim",
		"yay -S --noconfirm visual-studio-code-bin",
		"sudo flatpak install --noninteractive flathub org.mozilla.firefox",
		"flatpak install --noninteractive flathub org.mozilla.firefox",
		"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
		"sudo snap wait system seed.loaded", "snap wait system seed.loaded",
		"sudo snap install spotify", "snap install spotify",
	}
	if got := sorted(logged); !slices.Equal(got, sorted(want)) {
		t.Errorf("script ran\n%q\nwant (any order)\n%q", logged, want)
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
				"sudo pacman -S --noconfirm flatpak", "pacman -S --noconfirm flatpak",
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
				"sudo pacman -S --noconfirm yay", "pacman -S --noconfirm yay",
				"yay -S --noconfirm visual-studio-code-bin",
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
			name:     "snapd from the AUR on arch",
			base:     "arch",
			packages: map[string][]string{"snap_packages": {"spotify"}},
			fakes:    map[string]string{"yay": fakeInstaller, "systemctl": fakeLogger},
			want: []string{
				"yay -S --noconfirm snapd",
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
				"yay -S --noconfirm snapd",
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
		"sudo pacman -S --noconfirm yay", "pacman -S --noconfirm yay",
		"sudo pacman -S --noconfirm git base-devel", "pacman -S --noconfirm git base-devel",
		"git clone --depth 1 https://aur.archlinux.org/yay-bin.git yay-bin",
	}

	t.Run("build works", func(t *testing.T) {
		fakes := fakePackageTools()
		fakes["pacman"], fakes["git"], fakes["makepkg"], fakes["yay.fake"] = pacman, git, makepkg, fakeLogger
		logged, _, runErr := runScript(t, "arch", packages, nil, fakes)
		if runErr != nil {
			t.Fatalf("install script failed: %v", runErr)
		}
		want := append(slices.Clone(tryRepos), "makepkg -si --noconfirm in yay-bin", "yay -S --noconfirm visual-studio-code-bin")
		if !slices.Equal(logged, want) {
			t.Errorf("script ran\n%q\nwant\n%q", logged, want)
		}
	})

	t.Run("clone fails", func(t *testing.T) {
		fakes := fakePackageTools()
		fakes["pacman"], fakes["git"], fakes["makepkg"] = pacman, fakeLogger+"exit 1\n", makepkg
		logged, output, runErr := runScript(t, "arch", packages, nil, fakes)
		if runErr != nil {
			t.Fatalf("install script failed: %v", runErr)
		}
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
		if runErr != nil {
			t.Fatalf("install script failed: %v", runErr)
		}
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
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}
	if want := []string{"sudo pacman -S --noconfirm vim", "pacman -S --noconfirm vim"}; !slices.Equal(logged, want) {
		t.Errorf("script ran %q, want only %q", logged, want)
	}
	if !strings.Contains(output, "Skipped AUR packages: run this script as yourself, not with sudo, to install them.") {
		t.Error("no message about the skipped AUR packages")
	}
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
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}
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
}

func TestIntegrationInstallScriptContinuesAfterFailedPackage(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	fakes := fakePackageTools()
	fakes["pacman"] = fakeLogger + "[ \"$3\" = broken ] && exit 1\nexit 0\n"
	packages := map[string][]string{"official_packages": {"broken", "vim"}}

	logged, _, runErr := runScript(t, "arch", packages, nil, fakes)
	if runErr != nil {
		t.Fatalf("one failed package stopped the script: %v", runErr)
	}
	if !slices.Contains(logged, "pacman -S --noconfirm vim") {
		t.Errorf("the package after the failed one wasn't installed; ran %q", logged)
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
	want := []string{"sudo pacman -S --noconfirm vim", "pacman -S --noconfirm vim"}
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
