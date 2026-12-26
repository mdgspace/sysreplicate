package generator

import (
	"fmt"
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

// fakePackageTools are the commands an Arch install script may call.
func fakePackageTools(names ...string) map[string]string {
	fakes := map[string]string{"sudo": fakeSudo}
	for _, name := range names {
		fakes[name] = fakeLogger
	}
	return fakes
}

// runScript generates an install script, runs it under bash with only fakes
// and dirname on PATH, from a folder other than the script's, and returns the
// commands the fakes logged and the script's exit error. bash gets a minimal
// environment (PATH, FAKE_LOG and a temporary HOME), so BASH_ENV, the real
// home and other host settings can't change what it runs.
func runScript(t *testing.T, base string, packages map[string][]string, data *domain.AutomationData, fakes map[string]string) ([]string, error) {
	t.Helper()
	bash := testutil.LookPath(t, "bash")
	binDir := testutil.FakePATH(t, fakes, "dirname")

	dir := t.TempDir()
	script := filepath.Join(dir, "install.sh")
	if err := GenerateInstallScript(base, packages, data, script); err != nil {
		t.Fatalf("GenerateInstallScript: %v", err)
	}
	logPath := filepath.Join(dir, "fake.log")

	cmd := exec.Command(bash, script) //nolint:gosec // runs a script this test generated, with only fake commands on PATH
	cmd.Dir = t.TempDir()
	cmd.Env = []string{
		"PATH=" + binDir,
		"FAKE_LOG=" + logPath,
		"HOME=" + t.TempDir(),
	}
	output, runErr := cmd.CombinedOutput()
	t.Logf("script output:\n%s", output)

	logData, err := os.ReadFile(logPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("reading fake log: %v", err)
	}
	logged := strings.Split(strings.TrimSuffix(string(logData), "\n"), "\n")
	if len(logData) == 0 {
		logged = nil
	}
	return logged, runErr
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

	logged, runErr := runScript(t, "arch", packages, nil, fakePackageTools("pacman", "yay", "flatpak", "snap", "systemctl"))
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}

	// yay, flatpak and snap are present, so nothing is bootstrapped. The tab in
	// the Flatpak entry splits it into the remote and the app ID.
	want := []string{
		"sudo pacman -S --noconfirm base", "pacman -S --noconfirm base",
		"sudo pacman -S --noconfirm vim", "pacman -S --noconfirm vim",
		"yay -S --noconfirm visual-studio-code-bin",
		"sudo flatpak install --noninteractive flathub org.mozilla.firefox",
		"flatpak install --noninteractive flathub org.mozilla.firefox",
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
	// Arch's snapd bootstrap is a known bug (see TestGenerateInstallScriptArchSnapdBootstrap),
	// so snapd is checked on Debian.
	tests := []struct {
		name     string
		base     string
		packages map[string][]string
		fakes    []string
		want     []string
	}{
		{
			name:     "flatpak on arch",
			base:     "arch",
			packages: map[string][]string{"flatpak_packages": {"flathub\torg.gimp.GIMP"}},
			fakes:    []string{"pacman"},
			want:     []string{"sudo pacman -S --noconfirm flatpak", "pacman -S --noconfirm flatpak"},
		},
		{
			name:     "snapd on debian",
			base:     "debian",
			packages: map[string][]string{"snap_packages": {"spotify"}},
			fakes:    []string{"apt-get", "systemctl"},
			want: []string{
				"sudo apt-get install -y snapd", "apt-get install -y snapd",
				"sudo systemctl enable --now snapd.socket", "systemctl enable --now snapd.socket",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logged, runErr := runScript(t, tt.base, tt.packages, nil, fakePackageTools(tt.fakes...))
			if runErr != nil {
				t.Fatalf("install script failed: %v", runErr)
			}
			// The manager itself is still a missing command afterwards, so its
			// install line fails under `|| true`; the bootstrap must come first.
			if !slices.Equal(logged[:min(len(tt.want), len(logged))], tt.want) {
				t.Errorf("script ran %q, want it to start with %q", logged, tt.want)
			}
		})
	}
}

func TestIntegrationInstallScriptContinuesAfterFailedPackage(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test")
	}
	fakes := fakePackageTools()
	fakes["pacman"] = fakeLogger + "[ \"$3\" = broken ] && exit 1\nexit 0\n"
	packages := map[string][]string{"official_packages": {"broken", "vim"}}

	logged, runErr := runScript(t, "arch", packages, nil, fakes)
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
	fakes["id"] = fakeID(1000)
	logged, runErr := runScript(t, "arch", map[string][]string{"official_packages": {"vim"}}, data, fakes)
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
	fakes["id"] = fakeID(1000)
	logged, runErr := runScript(t, "arch", nil, data, fakes)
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
	logged, runErr := runScript(t, "arch", nil, data, fakes)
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
	t.Skip(`known bug (AGENTS.md §5): The install script always installs Flatpak and snapd when they're missing, even if the old system had neither, because their lists are [""] rather than absent; remove this skip in the PR that fixes it`)

	// What FetchPackages records on a system without Flatpak and Snap.
	packages := map[string][]string{
		"official_packages": {"vim"},
		"flatpak_packages":  {""},
		"snap_packages":     {""},
	}
	logged, runErr := runScript(t, "arch", packages, nil, fakePackageTools("pacman", "systemctl"))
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
	t.Skip("known bug (AGENTS.md §5): Package names, unit names and file paths are written unquoted into the install script, whose lines call sudo; remove this skip in the PR that fixes it")

	fakes := fakePackageTools("pwned")
	// Logs each argument on its own line, so splitting shows.
	fakes["pacman"] = "#!/bin/sh\nfor arg in \"$@\"; do printf 'arg %s\\n' \"$arg\" >> \"$FAKE_LOG\"; done\n"
	packages := map[string][]string{"official_packages": {"vim;pwned"}}

	logged, runErr := runScript(t, "arch", packages, nil, fakes)
	if runErr != nil {
		t.Fatalf("install script failed: %v", runErr)
	}
	if slices.ContainsFunc(logged, func(line string) bool { return strings.HasPrefix(line, "pwned") }) {
		t.Errorf("a package name ran a command: %q", logged)
	}
	if !slices.Contains(logged, "arg vim;pwned") {
		t.Errorf("pacman didn't get the package name as one argument: %q", logged)
	}
}
