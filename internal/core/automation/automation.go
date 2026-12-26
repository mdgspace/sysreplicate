package automation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/util"
)

var Log = util.NewLogger(util.InfoLevel)

type AutomationManager struct{}

func NewAutomationManager() *AutomationManager {
	return &AutomationManager{}
}

func (am *AutomationManager) DetectAutomation() (*domain.AutomationData, error) {
	Log.Info("Detecting automation files...")

	data := &domain.AutomationData{
		SystemDServices: make([]domain.SystemDUnit, 0),
		SystemDTimers:   make([]domain.SystemDUnit, 0),
		UserCronjobs:    make([]domain.Cronjob, 0),
		SystemCronjobs:  make([]domain.Cronjob, 0),
	}

	systemdServices, systemdTimers, err := am.detectSystemDUnits()
	if err != nil {
		Log.Warn("Failed to detect SystemD units: %v", err)
	} else {
		data.SystemDServices = systemdServices
		data.SystemDTimers = systemdTimers
	}

	userCronjobs, systemCronjobs, err := am.detectCronjobs()
	if err != nil {
		Log.Warn("Failed to detect cronjobs: %v", err)
	} else {
		data.UserCronjobs = userCronjobs
		data.SystemCronjobs = systemCronjobs
	}

	Log.Info("Detected %d SystemD services, %d SystemD timers, %d user cronjobs, %d system cronjobs",
		len(data.SystemDServices), len(data.SystemDTimers), len(data.UserCronjobs), len(data.SystemCronjobs))

	if len(data.SystemDServices) > 0 {
		Log.Debug("SystemD Services found:")
		for _, service := range data.SystemDServices {
			Log.Debug("  - %s (%s)", service.Name, service.Path)
		}
	}

	if len(data.SystemDTimers) > 0 {
		Log.Debug("SystemD Timers found:")
		for _, timer := range data.SystemDTimers {
			Log.Debug("  - %s (%s)", timer.Name, timer.Path)
		}
	}

	if len(data.UserCronjobs) > 0 {
		Log.Debug("User crontab found (crontab -l)")
	}

	if len(data.SystemCronjobs) > 0 {
		Log.Debug("System Cronjobs found:")
		for _, cronjob := range data.SystemCronjobs {
			Log.Debug("  - %s", cronjob.Path)
		}
	}

	return data, nil
}

// isCustomSystemDUnit reports whether a unit file is one the user wrote: a
// regular file, or a symlink to a file outside the package-managed folders.
// Masked units (links to /dev/null) and aliases (links to another unit in the
// same folder, which is backed up on its own) are not.
func (am *AutomationManager) isCustomSystemDUnit(filePath string) bool {
	linkInfo, err := os.Lstat(filePath)
	if err != nil {
		return false
	}
	if linkInfo.Mode()&os.ModeSymlink == 0 {
		return true
	}

	target, err := linkTarget(filePath)
	if err != nil {
		return false
	}
	if target == os.DevNull || filepath.Dir(target) == filepath.Dir(filePath) {
		return false
	}

	for _, dir := range domain.PackageManagedDirs {
		if strings.HasPrefix(target, dir) {
			return false
		}
	}

	return true
}

// linkTarget returns the absolute, cleaned target of the symlink at path.
func linkTarget(path string) (string, error) {
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target), nil
}

// readFileContent reads a regular file and returns its permission bits too.
// Anything else is an error, so a named pipe can't block the backup.
func (am *AutomationManager) readFileContent(filePath string) (string, uint32, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("%s is not a regular file", filePath)
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return "", 0, err
	}
	return string(content), uint32(info.Mode().Perm()), nil
}
