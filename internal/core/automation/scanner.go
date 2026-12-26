package automation

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

type SystemDUnit = domain.SystemDUnit
type Cronjob = domain.Cronjob
type AutomationData = domain.AutomationData

// Paths the scanners read. They are variables only so tests can point the
// scanners at a fake tree; production code never changes them.
var (
	systemdDir    = domain.SystemdDirPath
	systemCrontab = domain.SystemCrontabDefaultPath
	cronDDir      = domain.CronDDirPath
)

// detectSystemDUnits reads the unit files at the top of /etc/systemd/system.
// Subfolders hold drop-ins and the links `systemctl enable` makes, which only
// tell which units are enabled.
func (am *AutomationManager) detectSystemDUnits() ([]SystemDUnit, []SystemDUnit, error) {
	var services []SystemDUnit
	var timers []SystemDUnit

	entries, err := os.ReadDir(systemdDir)
	if errors.Is(err, os.ErrNotExist) {
		Log.Warn("SystemD directory %s does not exist, skipping SystemD detection", systemdDir)
		return services, timers, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to scan SystemD directory: %w", err)
	}

	enabled := enabledUnits(entries)
	for _, entry := range entries {
		unitName := entry.Name()
		ext := filepath.Ext(unitName)
		if entry.IsDir() || (ext != ".service" && ext != ".timer" && ext != ".target") {
			continue
		}
		path := filepath.Join(systemdDir, unitName)
		if !am.isCustomSystemDUnit(path) {
			continue
		}

		content, mode, err := am.readFileContent(path)
		if err != nil {
			Log.Warn("Could not read SystemD unit %s: %v", path, err)
			continue
		}
		if isSnapUnit(content) {
			continue
		}

		unit := domain.SystemDUnit{
			Name:      unitName,
			Path:      path,
			Content:   content,
			UnitType:  ext[1:],
			IsEnabled: enabled[unitName],
			Mode:      mode,
		}
		if ext == ".timer" {
			timers = append(timers, unit)
		} else {
			services = append(services, unit)
		}
	}

	return services, timers, nil
}

// enabledUnits returns the names `systemctl enable` linked: from the *.wants,
// *.requires and *.upholds folders, and the units that aliases point to.
func enabledUnits(entries []os.DirEntry) map[string]bool {
	enabled := make(map[string]bool)
	for _, entry := range entries {
		path := filepath.Join(systemdDir, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			if target, err := linkTarget(path); err == nil && filepath.Dir(target) == filepath.Dir(path) {
				enabled[filepath.Base(target)] = true
			}
			continue
		}
		ext := filepath.Ext(entry.Name())
		if !entry.IsDir() || (ext != ".wants" && ext != ".requires" && ext != ".upholds") {
			continue
		}
		links, err := os.ReadDir(path)
		if err != nil {
			Log.Warn("Could not read %s: %v", path, err)
			continue
		}
		for _, link := range links {
			enabled[link.Name()] = true
		}
	}
	return enabled
}

// isSnapUnit reports whether snapd wrote the unit. snapd writes it again, for
// the new revision, when the snap is installed on the new system.
func isSnapUnit(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == "X-Snappy=yes" {
			return true
		}
	}
	return false
}

// detectCronjobs reads the user's crontab with `crontab -l`, which works on
// every distro without root, and the system cron files.
func (am *AutomationManager) detectCronjobs() ([]domain.Cronjob, []domain.Cronjob, error) {
	var userCronjobs []domain.Cronjob
	var systemCronjobs []domain.Cronjob

	content, err := readUserCrontab()
	if err != nil {
		Log.Warn("Could not read your crontab: %v", err)
	} else if hasEntries(content) {
		userCronjobs = append(userCronjobs, domain.Cronjob{Content: content, Type: "user"})
	}

	systemCronPaths := []string{
		systemCrontab,
	}

	if am.dirExists(cronDDir) {
		if files, err := filepath.Glob(filepath.Join(cronDDir, "*")); err == nil {
			for _, file := range files {
				if info, err := os.Stat(file); err == nil && !info.IsDir() {
					systemCronPaths = append(systemCronPaths, file)
				}
			}
		}
	}

	for _, cronPath := range systemCronPaths {
		if content, mode, err := am.readFileContent(cronPath); err == nil && hasEntries(content) {
			cronType := "system"
			if strings.HasPrefix(cronPath, cronDDir+"/") {
				cronType = "cron_d"
			}

			systemCronjobs = append(systemCronjobs, domain.Cronjob{
				Path:    cronPath,
				Content: content,
				Type:    cronType,
				Mode:    mode,
			})
		}
	}

	return userCronjobs, systemCronjobs, nil
}

// readUserCrontab returns the output of `crontab -l`, or "" when the user has
// no crontab or no cron is installed.
func readUserCrontab() (string, error) {
	output, err := exec.Command("crontab", "-l").Output()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return string(output), nil
	case errors.Is(err, exec.ErrNotFound):
		return "", nil
	case errors.As(err, &exitErr) && isNoCrontabMessage(exitErr.Stderr):
		return "", nil
	case errors.As(err, &exitErr):
		return "", fmt.Errorf("crontab -l: %w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
	default:
		return "", fmt.Errorf("crontab -l: %w", err)
	}
}

// isNoCrontabMessage reports whether crontab failed only because the user has
// no crontab: "no crontab for alice" from cronie and Debian cron, or "can't
// open 'alice': No such file or directory" from BusyBox.
func isNoCrontabMessage(stderr []byte) bool {
	message := strings.ToLower(string(stderr))
	return strings.Contains(message, "no crontab for") || strings.Contains(message, "no such file or directory")
}

// hasEntries reports whether a cron file has a line that isn't blank or a comment.
func hasEntries(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return true
		}
	}
	return false
}

func (am *AutomationManager) dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
