package automation

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// fakeTree points the scanners at an empty temporary root for one test and
// returns the root. Unit files go under root/etc/systemd/system and cron files
// under root/etc. PATH is emptied, so there is no crontab command unless the
// test adds one with fakeCrontab.
func fakeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	saved := []string{systemdDir, systemCrontab, cronDDir}
	systemdDir = filepath.Join(root, "etc", "systemd", "system")
	systemCrontab = filepath.Join(root, "etc", "crontab")
	cronDDir = filepath.Join(root, "etc", "cron.d")
	t.Cleanup(func() {
		systemdDir, systemCrontab, cronDDir = saved[0], saved[1], saved[2]
	})
	testutil.FakePATH(t, nil)
	return root
}

// fakeCrontab puts a crontab command on PATH that runs script when called as
// `crontab -l` and fails otherwise.
func fakeCrontab(t *testing.T, script string) {
	t.Helper()
	testutil.FakePATH(t, map[string]string{
		"crontab": "#!/bin/sh\n[ \"$*\" = -l ] || exit 99\n" + script,
	})
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func unitNames(units []domain.SystemDUnit) []string {
	var names []string
	for _, unit := range units {
		names = append(names, unit.Name)
	}
	slices.Sort(names)
	return names
}

const (
	serviceUnit = "[Unit]\nDescription=Nightly backup\n\n[Service]\nExecStart=/usr/local/bin/backup\n"
	timerUnit   = "[Timer]\nOnCalendar=daily\n\n[Install]\nWantedBy=timers.target\n"
	targetUnit  = "[Unit]\nDescription=Custom target\n"
)

func TestIsCustomSystemDUnit(t *testing.T) {
	dir := t.TempDir()
	regular := filepath.Join(dir, "backup.service")
	testutil.WriteFile(t, regular, serviceUnit, 0o644)
	elsewhere := filepath.Join(t.TempDir(), "linked.service")
	testutil.WriteFile(t, elsewhere, serviceUnit, 0o644)

	tests := []struct {
		name   string
		link   string // name of a symlink to create; empty means test the regular file
		target string
		want   bool
	}{
		{"regular file", "", "", true},
		{"link into /usr/lib/systemd/system", "sshd.service", "/usr/lib/systemd/system/sshd.service", false},
		{"link into /lib/systemd/system", "cron.service", "/lib/systemd/system/cron.service", false},
		{"link into /usr/share/systemd", "tmp.mount", "/usr/share/systemd/tmp.mount", false},
		{"link to a unit in another folder", "linked.service", elsewhere, true},
		{"dangling link outside package dirs", "gone.service", "/opt/units/gone.service", true},
		{"alias of a unit in the same folder", "alias.service", regular, false},
		{"relative alias", "alias2.service", "backup.service", false},
		{"masked unit", "bluetooth.service", "/dev/null", false},
		{"NixOS unit in the Nix store", "nix-sshd.service", "/nix/store/abc-unit-sshd.service/sshd.service", false},
		{"NixOS unit in /etc/static", "nscd.service", "/etc/static/systemd/system/nscd.service", false},
	}
	am := &AutomationManager{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := regular
			if tt.link != "" {
				path = filepath.Join(dir, tt.link)
				symlink(t, tt.target, path)
			}
			if got := am.isCustomSystemDUnit(path); got != tt.want {
				t.Errorf("isCustomSystemDUnit(%s) = %v, want %v", path, got, tt.want)
			}
		})
	}

	t.Run("missing file", func(t *testing.T) {
		if am.isCustomSystemDUnit(filepath.Join(dir, "missing.service")) {
			t.Error("isCustomSystemDUnit(missing) = true, want false")
		}
	})
}

func TestValidateAutomationData(t *testing.T) {
	service := domain.SystemDUnit{Name: "backup.service", UnitType: "service"}
	target := domain.SystemDUnit{Name: "custom.target", UnitType: "target"}
	timer := domain.SystemDUnit{Name: "backup.timer", UnitType: "timer"}

	tests := []struct {
		name    string
		data    domain.AutomationData
		wantErr string
	}{
		{"empty", domain.AutomationData{}, ""},
		{"valid units", domain.AutomationData{
			SystemDServices: []domain.SystemDUnit{service, target},
			SystemDTimers:   []domain.SystemDUnit{timer},
		}, ""},
		{"duplicate service", domain.AutomationData{
			SystemDServices: []domain.SystemDUnit{service, service},
		}, "duplicate SystemD unit name: backup.service"},
		{"same name as service and timer", domain.AutomationData{
			SystemDServices: []domain.SystemDUnit{service},
			SystemDTimers:   []domain.SystemDUnit{{Name: "backup.service", UnitType: "timer"}},
		}, "duplicate SystemD unit name: backup.service"},
		{"timer in the service list", domain.AutomationData{
			SystemDServices: []domain.SystemDUnit{timer},
		}, "invalid unit type for service backup.timer: timer"},
		{"service in the timer list", domain.AutomationData{
			SystemDTimers: []domain.SystemDUnit{service},
		}, "invalid unit type for timer backup.service: service"},
	}
	am := &AutomationManager{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := am.ValidateAutomationData(&tt.data)
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || err.Error() != tt.wantErr):
				t.Errorf("error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

// sampleData is automation data as the scanners record it.
func sampleData() *domain.AutomationData {
	return &domain.AutomationData{
		SystemDServices: []domain.SystemDUnit{
			{Name: "backup.service", Path: "/etc/systemd/system/backup.service", Content: serviceUnit, UnitType: "service", IsEnabled: true, Mode: 0o600},
			{Name: "custom.target", Path: "/etc/systemd/system/custom.target", Content: targetUnit, UnitType: "target"},
		},
		SystemDTimers: []domain.SystemDUnit{
			{Name: "cleanup.timer", Path: "/etc/systemd/system/cleanup.timer", Content: timerUnit, UnitType: "timer", IsEnabled: true},
		},
		UserCronjobs: []domain.Cronjob{
			{Content: "0 * * * * echo hi\n", Type: "user"},
		},
		SystemCronjobs: []domain.Cronjob{
			{Path: "/etc/crontab", Content: "30 2 * * * root /usr/local/bin/backup-photos\n", Type: "system"},
			{Path: "/etc/cron.d/backup", Content: "0 3 * * * root /usr/local/bin/backup\n", Type: "cron_d", Mode: 0o666},
		},
	}
}

func TestGenerateRestorationCommands(t *testing.T) {
	t.Run("no automation", func(t *testing.T) {
		if cmds := GenerateRestorationCommands(&domain.AutomationData{}); len(cmds) != 0 {
			t.Errorf("commands for empty data = %q, want none", cmds)
		}
	})

	t.Run("units and cron", func(t *testing.T) {
		want := []string{
			`automation_dir="$(dirname "$0")/automation"`,
			"echo 'Restoring SystemD units...'",
			`sudo install -D -m 0600 "$automation_dir"/'systemd/backup.service' '/etc/systemd/system/backup.service' || true`,
			`sudo install -D -m 0644 "$automation_dir"/'systemd/custom.target' '/etc/systemd/system/custom.target' || true`,
			`sudo install -D -m 0644 "$automation_dir"/'systemd/cleanup.timer' '/etc/systemd/system/cleanup.timer' || true`,
			"sudo systemctl daemon-reload || true",
			"sudo systemctl enable --now 'backup.service' || true",
			"sudo systemctl enable --now 'cleanup.timer' || true",
			"echo 'Restoring cronjobs...'",
			`if [ "$(id -u)" -ne 0 ]; then crontab "$automation_dir"/'cron/user-crontab' || true; else echo 'Skipped your crontab: run this script as yourself, not with sudo, to restore it.'; fi`,
			`sudo install -D -m 0644 "$automation_dir"/'cron/crontab' '/etc/crontab' || true`,
			`sudo install -D -m 0644 "$automation_dir"/'cron/cron.d/backup' '/etc/cron.d/backup' || true`,
			"echo 'Cron jobs run only if a cron service is installed and enabled (cronie on Arch and Fedora, cron on Debian and Ubuntu).'",
		}
		if got := GenerateRestorationCommands(sampleData()); !slices.Equal(got, want) {
			t.Errorf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})

	t.Run("cron only", func(t *testing.T) {
		data := &domain.AutomationData{SystemCronjobs: sampleData().SystemCronjobs}
		cmds := GenerateRestorationCommands(data)
		if slices.ContainsFunc(cmds, func(cmd string) bool { return strings.Contains(cmd, "systemctl") }) {
			t.Errorf("systemctl without any units: %q", cmds)
		}
		if len(cmds) != 5 {
			t.Errorf("commands = %q, want the folder, the banner, 2 copies and the cron note", cmds)
		}
	})

	t.Run("destinations come from names, not recorded paths", func(t *testing.T) {
		data := &domain.AutomationData{
			SystemDServices: []domain.SystemDUnit{{Name: "it's.service", Path: "/etc/systemd/system/old/it's.service", UnitType: "service"}},
			SystemCronjobs:  []domain.Cronjob{{Path: "/tmp/fake-root/etc/cron.d/backup", Type: "cron_d"}},
		}
		cmds := GenerateRestorationCommands(data)
		for _, want := range []string{
			`sudo install -D -m 0644 "$automation_dir"/'systemd/it'\''s.service' '/etc/systemd/system/it'\''s.service' || true`,
			`sudo install -D -m 0644 "$automation_dir"/'cron/cron.d/backup' '/etc/cron.d/backup' || true`,
		} {
			if !slices.Contains(cmds, want) {
				t.Errorf("no line %s in %q", want, cmds)
			}
		}
	})

	t.Run("unsafe names and unknown types", func(t *testing.T) {
		if cmds := GenerateRestorationCommands(unsafeData()); len(cmds) != 0 {
			t.Errorf("commands for unsafe entries = %q, want none", cmds)
		}
	})
}

// unsafeData holds entries a crafted archive could carry, none of which may be restored.
func unsafeData() *domain.AutomationData {
	return &domain.AutomationData{
		SystemDServices: []domain.SystemDUnit{
			{Name: "../escape.service", Content: "x"},
			{Name: "nested/unit.service", Content: "x"},
			{Name: "..", Content: "x"},
			{Name: "", Content: "x"},
		},
		SystemDTimers: []domain.SystemDUnit{{Name: ".", Content: "x"}},
		SystemCronjobs: []domain.Cronjob{
			{Path: "/etc/cron.d/..", Content: "x", Type: "cron_d"},
			{Path: "", Content: "x", Type: "cron_d"},
			{Path: "/etc/cron.daily/job", Content: "x", Type: "cron_daily"},
		},
	}
}

func TestWriteRestoreFiles(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "automation")
	// Older copies are replaced; files this backup doesn't name are left alone.
	testutil.WriteFile(t, filepath.Join(dir, "systemd", "backup.service"), "from an earlier restore", 0o600)
	testutil.WriteFile(t, filepath.Join(dir, "notes.txt"), "not ours", 0o600)

	data := sampleData()
	data.SystemDServices = append(data.SystemDServices, unsafeData().SystemDServices...)
	data.SystemCronjobs = append(data.SystemCronjobs, unsafeData().SystemCronjobs...)
	if err := WriteRestoreFiles(data, dir); err != nil {
		t.Fatalf("WriteRestoreFiles: %v", err)
	}

	want := map[string]string{
		"systemd/backup.service": serviceUnit,
		"systemd/custom.target":  targetUnit,
		"systemd/cleanup.timer":  timerUnit,
		"cron/user-crontab":      data.UserCronjobs[0].Content,
		"cron/crontab":           data.SystemCronjobs[0].Content,
		"cron/cron.d/backup":     data.SystemCronjobs[1].Content,
		"notes.txt":              "not ours",
	}
	got := make(map[string]string)
	err := filepath.WalkDir(parent, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", path, info.Mode())
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		got[rel] = testutil.ReadFile(t, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("files written = %v, want %v", got, want)
	}
}

func TestWriteRestoreFilesError(t *testing.T) {
	notAFolder := filepath.Join(t.TempDir(), "file")
	testutil.WriteFile(t, notAFolder, "", 0o600)
	if err := WriteRestoreFiles(sampleData(), filepath.Join(notAFolder, "automation")); err == nil {
		t.Error("WriteRestoreFiles under a regular file returned no error")
	}
}

func TestGenerateRestorationCommandsEnablesOnlyEnabledUnits(t *testing.T) {
	data := sampleData()
	data.SystemDServices = append(data.SystemDServices,
		domain.SystemDUnit{Name: "graphical-extra.target", UnitType: "target", IsEnabled: true})
	cmds := GenerateRestorationCommands(data)

	var enabled []string
	for _, cmd := range cmds {
		if strings.Contains(cmd, "systemctl enable") {
			enabled = append(enabled, cmd)
		}
	}
	slices.Sort(enabled)
	want := []string{
		"sudo systemctl enable --now 'backup.service' || true",
		"sudo systemctl enable --now 'cleanup.timer' || true",
		"sudo systemctl enable --now 'graphical-extra.target' || true",
	}
	if !slices.Equal(enabled, want) {
		t.Errorf("enable commands = %q, want %q (custom.target was not enabled)", enabled, want)
	}
}

func TestRestoreMode(t *testing.T) {
	tests := map[uint32]uint32{
		0:     0o644, // not recorded: an archive from before modes were kept
		0o644: 0o644,
		0o600: 0o600,
		0o640: 0o640,
		0o755: 0o644,
		0o666: 0o644,
		0o777: 0o644,
		0o400: 0o400,
	}
	for in, want := range tests {
		if got := restoreMode(in); got != want {
			t.Errorf("restoreMode(%04o) = %04o, want %04o", in, got, want)
		}
	}
}

func TestShellQuote(t *testing.T) {
	tests := map[string]string{
		"backup.service":    "'backup.service'",
		"":                  "''",
		"it's":              `'it'\''s'`,
		"a b;rm -rf /":      "'a b;rm -rf /'",
		"$(reboot) `id` \\": "'$(reboot) `id` \\'",
	}
	for in, want := range tests {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestBackupAutomation(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	am := &AutomationManager{}
	withUnsafe := sampleData()
	withUnsafe.SystemDServices = append(withUnsafe.SystemDServices, unsafeData().SystemDServices...)
	withUnsafe.SystemCronjobs = append(withUnsafe.SystemCronjobs, unsafeData().SystemCronjobs...)
	if err := am.BackupAutomation(withUnsafe, tw); err != nil {
		t.Fatalf("BackupAutomation: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	got := make(map[string]string)
	tr := tar.NewReader(&buf)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		wantMode := int64(0o644)
		if hdr.Name == "automation/systemd/backup.service" {
			wantMode = 0o600
		}
		if hdr.Mode != wantMode {
			t.Errorf("%s has mode %o, want %o", hdr.Name, hdr.Mode, wantMode)
		}
		got[hdr.Name] = string(body)
	}

	data := sampleData()
	want := map[string]string{
		"automation/systemd/backup.service": serviceUnit,
		"automation/systemd/custom.target":  targetUnit,
		"automation/systemd/cleanup.timer":  timerUnit,
		"automation/cron/user-crontab":      data.UserCronjobs[0].Content,
		"automation/cron/crontab":           data.SystemCronjobs[0].Content,
		"automation/cron/cron.d/backup":     data.SystemCronjobs[1].Content,
	}
	if len(got) != len(want) {
		t.Errorf("archive has %d entries, want %d: %v", len(got), len(want), got)
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("%s = %q, want %q", name, got[name], content)
		}
	}
}

// writeUnitTree fills the fake /etc/systemd/system with custom units and the
// package-managed links a real system has.
func writeUnitTree(t *testing.T) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(systemdDir, "backup.service"), serviceUnit, 0o600)
	testutil.WriteFile(t, filepath.Join(systemdDir, "backup.timer"), timerUnit, 0o644)
	testutil.WriteFile(t, filepath.Join(systemdDir, "custom.target"), targetUnit, 0o644)
	// Ignored: not a .service, .timer or .target, or no extension at all.
	testutil.WriteFile(t, filepath.Join(systemdDir, "backup.service.d", "override.conf"), "[Service]\nNice=10\n", 0o644)
	testutil.WriteFile(t, filepath.Join(systemdDir, "docker.socket"), "[Socket]\n", 0o644)
	testutil.WriteFile(t, filepath.Join(systemdDir, "README"), "notes\n", 0o644)
	// Ignored: systemd doesn't load units from subfolders.
	testutil.WriteFile(t, filepath.Join(systemdDir, "old", "legacy.service"), serviceUnit, 0o644)
	// Package-managed: links into the distro's unit folders.
	symlink(t, "/usr/lib/systemd/system/sshd.service", filepath.Join(systemdDir, "sshd.service"))
	symlink(t, "/lib/systemd/system/getty@.service", filepath.Join(systemdDir, "getty.target.wants", "getty@tty1.service"))
}

func TestDetectSystemDUnits(t *testing.T) {
	fakeTree(t)
	writeUnitTree(t)

	services, timers, err := (&AutomationManager{}).detectSystemDUnits()
	if err != nil {
		t.Fatalf("detectSystemDUnits: %v", err)
	}

	if got, want := unitNames(services), []string{"backup.service", "custom.target"}; !slices.Equal(got, want) {
		t.Errorf("services = %q, want %q", got, want)
	}
	if got, want := unitNames(timers), []string{"backup.timer"}; !slices.Equal(got, want) {
		t.Errorf("timers = %q, want %q", got, want)
	}

	wantUnits := map[string]domain.SystemDUnit{
		"backup.service": {Name: "backup.service", Path: filepath.Join(systemdDir, "backup.service"), Content: serviceUnit, UnitType: "service", Mode: 0o600},
		"custom.target":  {Name: "custom.target", Path: filepath.Join(systemdDir, "custom.target"), Content: targetUnit, UnitType: "target", Mode: 0o644},
		"backup.timer":   {Name: "backup.timer", Path: filepath.Join(systemdDir, "backup.timer"), Content: timerUnit, UnitType: "timer", Mode: 0o644},
	}
	for _, unit := range append(services, timers...) {
		if want := wantUnits[unit.Name]; unit != want {
			t.Errorf("unit %s = %+v, want %+v", unit.Name, unit, want)
		}
	}
}

func TestDetectSystemDUnitsMissingFolder(t *testing.T) {
	fakeTree(t)
	services, timers, err := (&AutomationManager{}).detectSystemDUnits()
	if err != nil || len(services) != 0 || len(timers) != 0 {
		t.Errorf("detectSystemDUnits() = (%v, %v, %v), want no units and no error", services, timers, err)
	}
}

func TestDetectSystemDUnitsUnreadableFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read any folder")
	}
	fakeTree(t)
	writeUnitTree(t)
	if err := os.Chmod(systemdDir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(systemdDir, 0o700) }) //nolint:gosec // lets t.TempDir clean up the folder

	if _, _, err := (&AutomationManager{}).detectSystemDUnits(); err == nil {
		t.Error("detectSystemDUnits() on an unreadable folder returned no error")
	}
}

func TestDetectSystemDUnitsEnabledUnitOnce(t *testing.T) {
	fakeTree(t)
	writeUnitTree(t)
	// What `systemctl enable` creates for each kind of [Install] section.
	symlink(t, filepath.Join(systemdDir, "backup.service"), filepath.Join(systemdDir, "multi-user.target.wants", "backup.service"))
	symlink(t, filepath.Join(systemdDir, "backup.service"), filepath.Join(systemdDir, "default.target.wants", "backup.service"))
	symlink(t, filepath.Join(systemdDir, "backup.timer"), filepath.Join(systemdDir, "timers.target.wants", "backup.timer"))
	symlink(t, filepath.Join(systemdDir, "custom.target"), filepath.Join(systemdDir, "graphical.target.requires", "custom.target"))

	am := &AutomationManager{}
	services, timers, err := am.detectSystemDUnits()
	if err != nil {
		t.Fatalf("detectSystemDUnits: %v", err)
	}
	if got, want := unitNames(services), []string{"backup.service", "custom.target"}; !slices.Equal(got, want) {
		t.Errorf("services = %q, want %q", got, want)
	}
	if got, want := unitNames(timers), []string{"backup.timer"}; !slices.Equal(got, want) {
		t.Errorf("timers = %q, want %q", got, want)
	}
	for _, unit := range append(services, timers...) {
		if !unit.IsEnabled {
			t.Errorf("%s is not marked enabled", unit.Name)
		}
	}
	data := &domain.AutomationData{SystemDServices: services, SystemDTimers: timers}
	if err := am.ValidateAutomationData(data); err != nil {
		t.Errorf("ValidateAutomationData: %v", err)
	}
}

func TestDetectSystemDUnitsEnabledStatePerUnit(t *testing.T) {
	fakeTree(t)
	writeUnitTree(t)
	symlink(t, filepath.Join(systemdDir, "backup.timer"), filepath.Join(systemdDir, "timers.target.upholds", "backup.timer"))
	// What `systemctl link` creates: the unit is known to systemd, not enabled.
	linked := filepath.Join(t.TempDir(), "app.service")
	testutil.WriteFile(t, linked, serviceUnit, 0o644)
	symlink(t, linked, filepath.Join(systemdDir, "app.service"))

	services, timers, err := (&AutomationManager{}).detectSystemDUnits()
	if err != nil {
		t.Fatalf("detectSystemDUnits: %v", err)
	}
	for _, unit := range append(services, timers...) {
		if want := unit.Name == "backup.timer"; unit.IsEnabled != want {
			t.Errorf("%s IsEnabled = %v, want %v", unit.Name, unit.IsEnabled, want)
		}
	}
}

func TestDetectSystemDUnitsSkipsMaskedUnitsAndAliases(t *testing.T) {
	fakeTree(t)
	testutil.WriteFile(t, filepath.Join(systemdDir, "backup.service"), serviceUnit, 0o644)
	testutil.WriteFile(t, filepath.Join(systemdDir, "my-dm.service"), serviceUnit, 0o644)
	// What `systemctl mask bluetooth` and Alias= lines in [Install] create; an
	// alias, relative or absolute, means its unit is enabled.
	symlink(t, "/dev/null", filepath.Join(systemdDir, "bluetooth.service"))
	symlink(t, filepath.Join(systemdDir, "backup.service"), filepath.Join(systemdDir, "nightly.service"))
	symlink(t, "my-dm.service", filepath.Join(systemdDir, "display-manager.service"))

	services, timers, err := (&AutomationManager{}).detectSystemDUnits()
	if err != nil {
		t.Fatalf("detectSystemDUnits: %v", err)
	}
	units := append(services, timers...)
	if got, want := unitNames(units), []string{"backup.service", "my-dm.service"}; !slices.Equal(got, want) {
		t.Errorf("units = %q, want only %q", got, want)
	}
	for _, unit := range units {
		if !unit.IsEnabled {
			t.Errorf("%s has an alias but is not marked enabled", unit.Name)
		}
	}
}

func TestDetectSystemDUnitsSkipsSnapUnits(t *testing.T) {
	fakeTree(t)
	testutil.WriteFile(t, filepath.Join(systemdDir, "backup.service"), serviceUnit, 0o644)
	// What snapd writes for `snap install lxd`.
	snapUnit := "[Unit]\nDescription=Service for snap application lxd.daemon\nRequires=snap-lxd-24322.mount\nX-Snappy=yes\n\n[Service]\nExecStart=/usr/bin/snap run lxd.daemon\n"
	testutil.WriteFile(t, filepath.Join(systemdDir, "snap.lxd.daemon.service"), snapUnit, 0o644)
	symlink(t, filepath.Join(systemdDir, "snap.lxd.daemon.service"), filepath.Join(systemdDir, "multi-user.target.wants", "snap.lxd.daemon.service"))

	services, _, err := (&AutomationManager{}).detectSystemDUnits()
	if err != nil {
		t.Fatalf("detectSystemDUnits: %v", err)
	}
	if got, want := unitNames(services), []string{"backup.service"}; !slices.Equal(got, want) {
		t.Errorf("services = %q, want only %q", got, want)
	}
}

func TestDetectCronjobs(t *testing.T) {
	fakeTree(t)
	fakeCrontab(t, "printf '# m h dom mon dow command\\n0 * * * * echo hi\\n'\n")
	systemCron := "SHELL=/bin/sh\n30 2 * * * root /usr/local/bin/backup-photos\n"
	testutil.WriteFile(t, systemCrontab, systemCron, 0o644)
	cronD := "0 3 * * * root /usr/local/bin/backup\n"
	testutil.WriteFile(t, filepath.Join(cronDDir, "backup"), cronD, 0o640)
	// Skipped: only comments and blank lines, and a folder.
	testutil.WriteFile(t, filepath.Join(cronDDir, "placeholder"), "# nothing here\n\n   \n", 0o644)
	testutil.WriteFile(t, filepath.Join(cronDDir, "nested", "job"), cronD, 0o644)

	user, system, err := (&AutomationManager{}).detectCronjobs()
	if err != nil {
		t.Fatalf("detectCronjobs: %v", err)
	}

	wantUser := []domain.Cronjob{
		{Content: "# m h dom mon dow command\n0 * * * * echo hi\n", Type: "user"},
	}
	if !slices.Equal(user, wantUser) {
		t.Errorf("user cronjobs = %+v, want %+v", user, wantUser)
	}
	wantSystem := []domain.Cronjob{
		{Path: systemCrontab, Content: systemCron, Type: "system", Mode: 0o644},
		{Path: filepath.Join(cronDDir, "backup"), Content: cronD, Type: "cron_d", Mode: 0o640},
	}
	if !slices.Equal(system, wantSystem) {
		t.Errorf("system cronjobs = %+v, want %+v", system, wantSystem)
	}
}

func TestDetectSkipsNamedPipes(t *testing.T) {
	fakeTree(t)
	testutil.WriteFile(t, filepath.Join(systemdDir, "backup.service"), serviceUnit, 0o644)
	testutil.WriteFile(t, filepath.Join(cronDDir, "backup"), "0 3 * * * root /usr/local/bin/backup\n", 0o644)
	for _, pipe := range []string{filepath.Join(systemdDir, "pipe.service"), filepath.Join(cronDDir, "pipe")} {
		if err := syscall.Mkfifo(pipe, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Reading a pipe blocks forever, so a regression must fail here, not hang the run.
	done := make(chan *domain.AutomationData, 1)
	go func() {
		data, err := (&AutomationManager{}).DetectAutomation()
		if err != nil {
			t.Errorf("DetectAutomation: %v", err)
		}
		done <- data
	}()
	var data *domain.AutomationData
	select {
	case data = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("DetectAutomation blocked reading a named pipe")
	}
	if got := unitNames(data.SystemDServices); !slices.Equal(got, []string{"backup.service"}) {
		t.Errorf("services = %q, want only backup.service", got)
	}
	if len(data.SystemCronjobs) != 1 || data.SystemCronjobs[0].Path != filepath.Join(cronDDir, "backup") {
		t.Errorf("system cronjobs = %+v, want only cron.d/backup", data.SystemCronjobs)
	}
}

func TestDetectCronjobsUserCrontab(t *testing.T) {
	tests := []struct {
		name   string
		script string // empty means no crontab command at all
	}{
		{"no cron installed", ""},
		{"no crontab yet", "echo 'no crontab for alice' >&2\nexit 1\n"},
		{"no crontab yet, BusyBox", "echo \"crontab: can't open 'alice': No such file or directory\" >&2\nexit 1\n"},
		// What `crontab -e` leaves behind when every job is deleted or disabled.
		{"only comments", "printf '# Edit this file to introduce tasks.\\n#\\n# 0 5 * * 1 tar -zcf /var/backups/home.tgz /home/\\n\\n   \\n'\n"},
		{"not allowed to use cron", "echo 'You (alice) are not allowed to use this program (crontab)' >&2\nexit 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeTree(t)
			if tt.script != "" {
				fakeCrontab(t, tt.script)
			}
			testutil.WriteFile(t, systemCrontab, "30 2 * * * root /usr/local/bin/backup\n", 0o644)

			user, system, err := (&AutomationManager{}).detectCronjobs()
			if err != nil {
				t.Fatalf("detectCronjobs: %v", err)
			}
			if len(user) != 0 {
				t.Errorf("user cronjobs = %+v, want none", user)
			}
			if len(system) != 1 {
				t.Errorf("system cronjobs = %+v, want /etc/crontab despite the user crontab", system)
			}
		})
	}
}

func TestReadUserCrontabErrors(t *testing.T) {
	fakeTree(t)
	if content, err := readUserCrontab(); content != "" || err != nil {
		t.Errorf("readUserCrontab() without crontab = (%q, %v), want nothing and no error", content, err)
	}

	fakeCrontab(t, "echo 'You (alice) are not allowed to use this program (crontab)' >&2\nexit 1\n")
	_, err := readUserCrontab()
	if err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("readUserCrontab() error = %v, want one that quotes crontab's message", err)
	}

	for _, message := range []string{"No crontab for alice", "crontab: can't open 'alice': No such file or directory"} {
		fakeCrontab(t, "echo \""+message+"\" >&2\nexit 1\n")
		if content, err := readUserCrontab(); content != "" || err != nil {
			t.Errorf("readUserCrontab() after %q = (%q, %v), want no crontab and no error", message, content, err)
		}
	}
}

func TestDetectCronjobsTypesByFolder(t *testing.T) {
	// Point the seams away from any path containing /etc/cron.d/, so the type
	// must come from the configured folder, not from a fixed path.
	root := fakeTree(t)
	systemCrontab = filepath.Join(root, "system-crontab")
	cronDDir = filepath.Join(root, "dropins")
	job := "0 3 * * * root /usr/local/bin/backup\n"
	testutil.WriteFile(t, systemCrontab, job, 0o644)
	testutil.WriteFile(t, filepath.Join(cronDDir, "backup"), job, 0o644)

	_, system, err := (&AutomationManager{}).detectCronjobs()
	if err != nil {
		t.Fatalf("detectCronjobs: %v", err)
	}
	want := []domain.Cronjob{
		{Path: systemCrontab, Content: job, Type: "system", Mode: 0o644},
		{Path: filepath.Join(cronDDir, "backup"), Content: job, Type: "cron_d", Mode: 0o644},
	}
	if !slices.Equal(system, want) {
		t.Errorf("system cronjobs = %+v, want %+v", system, want)
	}
}

func TestDetectCronjobsNothingThere(t *testing.T) {
	fakeTree(t)
	user, system, err := (&AutomationManager{}).detectCronjobs()
	if err != nil || len(user) != 0 || len(system) != 0 {
		t.Errorf("detectCronjobs() = (%v, %v, %v), want nothing and no error", user, system, err)
	}
}

func TestDetectAutomation(t *testing.T) {
	fakeTree(t)
	writeUnitTree(t)
	fakeCrontab(t, "echo '0 * * * * echo hi'\n")
	testutil.WriteFile(t, filepath.Join(cronDDir, "backup"), "0 3 * * * root /usr/local/bin/backup\n", 0o644)

	am := NewAutomationManager()
	data, err := am.DetectAutomation()
	if err != nil {
		t.Fatalf("DetectAutomation: %v", err)
	}
	if got := unitNames(data.SystemDServices); !slices.Equal(got, []string{"backup.service", "custom.target"}) {
		t.Errorf("services = %q", got)
	}
	if got := unitNames(data.SystemDTimers); !slices.Equal(got, []string{"backup.timer"}) {
		t.Errorf("timers = %q", got)
	}
	if len(data.UserCronjobs) != 1 || len(data.SystemCronjobs) != 1 {
		t.Errorf("cronjobs = %+v / %+v, want 1 user and 1 system", data.UserCronjobs, data.SystemCronjobs)
	}
	if err := am.ValidateAutomationData(data); err != nil {
		t.Errorf("detected data fails validation: %v", err)
	}
}
