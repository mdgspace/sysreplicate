package automation

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// RestoreDir is the folder, beside the install script, that holds the files
// the script copies into place.
const RestoreDir = "automation"

// GenerateRestorationCommands returns the install script lines that put the
// files from WriteRestoreFiles in place and enable the units that were enabled.
func GenerateRestorationCommands(data *domain.AutomationData) []string {
	units := allUnits(data)
	cronjobs := allCronjobs(data)
	if len(units) == 0 && len(cronjobs) == 0 {
		return nil
	}

	commands := []string{`automation_dir="$(dirname "$0")/` + RestoreDir + `"`}
	if len(units) > 0 {
		commands = append(commands, "echo 'Restoring SystemD units...'")
		for _, unit := range units {
			dest := domain.SystemdDirPath + "/" + unit.Name
			commands = append(commands, installCommand(unitFile(unit), dest, unit.Mode))
		}
		commands = append(commands, "sudo systemctl daemon-reload || true")
		// Only units that were enabled on the old system; the full name keeps a
		// timer from being read as its service.
		for _, unit := range units {
			if unit.IsEnabled {
				commands = append(commands, fmt.Sprintf("sudo systemctl enable --now %s || true", shellQuote(unit.Name)))
			}
		}
	}

	if len(cronjobs) > 0 {
		commands = append(commands, "echo 'Restoring cronjobs...'")
		for _, cronjob := range cronjobs {
			if cronjob.Type == "user" {
				// Run with sudo, crontab would give the user's jobs to root.
				commands = append(commands, fmt.Sprintf(
					"if [ \"$(id -u)\" -ne 0 ]; then crontab %s || true; else echo 'Skipped your crontab: run this script as yourself, not with sudo, to restore it.'; fi",
					sourcePath(cronFile(cronjob))))
			} else {
				commands = append(commands, installCommand(cronFile(cronjob), cronDest(cronjob), cronjob.Mode))
			}
		}
		commands = append(commands, "echo 'Cron jobs run only if a cron service is installed and enabled (cronie on Arch and Fedora, cron on Debian and Ubuntu).'")
	}

	return commands
}

// WriteRestoreFiles writes the unit and cron files the install script copies
// into place into dir, replacing older copies. Nothing else in dir is touched.
func WriteRestoreFiles(data *domain.AutomationData, dir string) error {
	units, cronjobs := allUnits(data), allCronjobs(data)
	total := len(data.SystemDServices) + len(data.SystemDTimers) + len(data.UserCronjobs) + len(data.SystemCronjobs)
	if skipped := total - len(units) - len(cronjobs); skipped > 0 {
		Log.Warn("Skipping %d automation file(s) with an unsafe name or unknown type", skipped)
	}

	files := make(map[string]string)
	for _, unit := range units {
		files[unitFile(unit)] = unit.Content
	}
	for _, cronjob := range cronjobs {
		files[cronFile(cronjob)] = cronjob.Content
	}

	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return fmt.Errorf("failed to create %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			return fmt.Errorf("failed to write %s: %w", path, err)
		}
	}
	return nil
}

// allUnits returns the services, targets and timers that can be restored.
func allUnits(data *domain.AutomationData) []domain.SystemDUnit {
	var units []domain.SystemDUnit
	for _, unit := range append(slices.Clone(data.SystemDServices), data.SystemDTimers...) {
		if unitFile(unit) != "" {
			units = append(units, unit)
		}
	}
	return units
}

// allCronjobs returns the user and system cron files that can be restored.
func allCronjobs(data *domain.AutomationData) []domain.Cronjob {
	var cronjobs []domain.Cronjob
	for _, cronjob := range append(slices.Clone(data.UserCronjobs), data.SystemCronjobs...) {
		if cronFile(cronjob) != "" {
			cronjobs = append(cronjobs, cronjob)
		}
	}
	return cronjobs
}

// unitFile and cronFile give a file's path inside the automation folder, which
// is the same in the archive and beside the install script. They return "" for
// a name that could point outside the folder.
func unitFile(unit domain.SystemDUnit) string {
	if !isPlainName(unit.Name) {
		return ""
	}
	return "systemd/" + unit.Name
}

func cronFile(cronjob domain.Cronjob) string {
	switch cronjob.Type {
	case "user":
		return "cron/user-crontab"
	case "system":
		return "cron/crontab"
	case "cron_d":
		if name := filepath.Base(cronjob.Path); isPlainName(name) {
			return "cron/cron.d/" + name
		}
	}
	return ""
}

// cronDest is where a system cron file goes on the new machine.
func cronDest(cronjob domain.Cronjob) string {
	if cronjob.Type == "system" {
		return domain.SystemCrontabDefaultPath
	}
	return domain.CronDDirPath + "/" + filepath.Base(cronjob.Path)
}

func isPlainName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.Contains(name, "/")
}

func installCommand(file, dest string, mode uint32) string {
	return fmt.Sprintf("sudo install -D -m %04o %s %s || true", restoreMode(mode), sourcePath(file), shellQuote(dest))
}

// restoreMode keeps a file's recorded read and owner-write bits, so a unit
// holding a secret stays private, but never group or other write, which would
// let other users change what root runs. Unrecorded modes get 0644.
func restoreMode(mode uint32) uint32 {
	if mode == 0 {
		return 0o644
	}
	return mode & 0o644
}

func sourcePath(file string) string {
	return `"$automation_dir"/` + shellQuote(file)
}

// shellQuote wraps s in single quotes for the install script, so the shell
// reads it as one word and runs nothing inside it.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
