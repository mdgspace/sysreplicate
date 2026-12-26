package automation

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// TODO(@jaadu): IMPROVE THE RESTORE LOGIC AND RESTORATION COMMAND
func GenerateRestorationCommands(data *domain.AutomationData) []string {
	var commands []string
	if len(data.SystemDServices) > 0 || len(data.SystemDTimers) > 0 {
		commands = append(commands, "echo 'Restoring SystemD units...'")

		for _, service := range data.SystemDServices {
			commands = append(commands, fmt.Sprintf("sudo cp automation/systemd/%s %s",
				filepath.Base(service.Path), service.Path))
		}
		for _, timer := range data.SystemDTimers {
			commands = append(commands, fmt.Sprintf("sudo cp automation/systemd/%s %s",
				filepath.Base(timer.Path), timer.Path))
		}

		commands = append(commands, "sudo systemctl daemon-reload")
		// Only units that were enabled on the old system; the full name keeps a
		// timer from being read as its service.
		for _, unit := range append(slices.Clone(data.SystemDServices), data.SystemDTimers...) {
			if unit.IsEnabled {
				commands = append(commands, fmt.Sprintf("sudo systemctl enable --now %s || true", shellQuote(unit.Name)))
			}
		}
	}
	if len(data.UserCronjobs) > 0 || len(data.SystemCronjobs) > 0 {
		commands = append(commands, "echo 'Restoring cronjobs...'")
		for _, cronjob := range data.UserCronjobs {
			if cronjob.Type == "user" {
				commands = append(commands, fmt.Sprintf("crontab automation/cron/%s || true",
					filepath.Base(cronjob.Path)))
			}
		}
		for _, cronjob := range data.SystemCronjobs {
			switch cronjob.Type {
			case "system", "cron_d":
				commands = append(commands, fmt.Sprintf("sudo cp automation/cron/%s %s",
					filepath.Base(cronjob.Path), cronjob.Path))
			}
		}
	}

	return commands
}

// shellQuote wraps s in single quotes for the install script, so the shell
// reads it as one word and runs nothing inside it.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
