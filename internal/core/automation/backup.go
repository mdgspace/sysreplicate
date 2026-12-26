package automation

import (
	"archive/tar"
	"fmt"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

func (am *AutomationManager) BackupAutomation(data *domain.AutomationData, tarWriter *tar.Writer) error {
	Log.Info("Adding automation files to backup...")

	for _, unit := range allUnits(data) {
		if err := am.addFileToTarball(unitFile(unit), unit.Content, unit.Mode, tarWriter); err != nil {
			Log.Warn("Failed to add SystemD unit %s: %v", unit.Name, err)
		}
	}
	for _, cronjob := range allCronjobs(data) {
		if err := am.addFileToTarball(cronFile(cronjob), cronjob.Content, cronjob.Mode, tarWriter); err != nil {
			Log.Warn("Failed to add cron file %s: %v", cronFile(cronjob), err)
		}
	}

	return nil
}

func (am *AutomationManager) addFileToTarball(file, content string, mode uint32, tarWriter *tar.Writer) error {
	tarballPath := RestoreDir + "/" + file
	header := &tar.Header{
		Name: tarballPath,
		Mode: int64(restoreMode(mode)),
		Size: int64(len(content)),
	}
	if err := tarWriter.WriteHeader(header); err != nil {
		return fmt.Errorf("failed to write tar header for %s: %w", tarballPath, err)
	}
	if _, err := tarWriter.Write([]byte(content)); err != nil {
		return fmt.Errorf("failed to write content for %s: %w", tarballPath, err)
	}

	return nil
}

func (am *AutomationManager) ValidateAutomationData(data *domain.AutomationData) error {
	unitNames := make(map[string]bool)

	for _, service := range data.SystemDServices {
		if unitNames[service.Name] {
			return fmt.Errorf("duplicate SystemD unit name: %s", service.Name)
		}
		unitNames[service.Name] = true
	}

	for _, timer := range data.SystemDTimers {
		if unitNames[timer.Name] {
			return fmt.Errorf("duplicate SystemD unit name: %s", timer.Name)
		}
		unitNames[timer.Name] = true
	}
	for _, service := range data.SystemDServices {
		if service.UnitType != "service" && service.UnitType != "target" {
			return fmt.Errorf("invalid unit type for service %s: %s", service.Name, service.UnitType)
		}
	}

	for _, timer := range data.SystemDTimers {
		if timer.UnitType != "timer" {
			return fmt.Errorf("invalid unit type for timer %s: %s", timer.Name, timer.UnitType)
		}
	}

	return nil
}
