package generator

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/mdgspace/sysreplicate/internal/core/automation"
	"github.com/mdgspace/sysreplicate/internal/domain"
)

// GenerateInstallScript creates a shell script to install all packages for the given distro,
// plus the automation files it copies into place, in a folder beside the script.
// Returns an error if the script or those files cannot be written.
func GenerateInstallScript(baseDistro string, packages map[string][]string, automationData *domain.AutomationData, scriptPath string) (err error) {
	f, err := os.Create(scriptPath)
	if err != nil {
		return err
	}
	defer func() {
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		// A half-written script must not be left behind for the user to run.
		if err != nil {
			_ = os.Remove(scriptPath)
		}
	}()

	_, err = fmt.Fprintln(f, "#!/bin/bash\nset -e\necho 'Starting package installation...'")
	if err != nil {
		return err
	}

	var officialInstallCmd string
	switch baseDistro {
	case "debian":
		officialInstallCmd = domain.DebianInstallCmd
	case "arch":
		officialInstallCmd = domain.ArchInstallCmd
	case "rhel", "fedora":
		officialInstallCmd = domain.RhelInstallCmd
	case "void":
		officialInstallCmd = domain.VoidInstallCmd
	case "opensuse":
		officialInstallCmd = domain.OpenSUSEInstallCmd
	case "alpine":
		officialInstallCmd = domain.AlpineInstallCmd
	case "nixos":
		officialInstallCmd = domain.NixOSInstallCmd
	case "gentoo":
		officialInstallCmd = domain.GentooInstallCmd
	default:
		// Automation doesn't depend on the package manager, so it is still restored.
		if _, err = fmt.Fprintln(f, "echo 'Unsupported distro: skipping package installation.'"); err != nil {
			return err
		}
		packages = nil
	}

	for repo, pkgs := range packages {
		switch repo {
		case "official_packages":
			_, err = fmt.Fprintf(f, "echo 'Installing packages with %s...'\n", officialInstallCmd)
			if err != nil {
				return err
			}
			for _, pkg := range pkgs {
				if pkg == "" {
					continue
				}
				if baseDistro == "nixos" {
					_, err = fmt.Fprintf(f, "%s nixpkgs.%s || true\n", officialInstallCmd, pkg)
				} else {
					_, err = fmt.Fprintf(f, "%s %s || true\n", officialInstallCmd, pkg)
				}
				if err != nil {
					return err
				}
			}
		case "yay_packages":
			_, err = fmt.Fprintln(f, "if ! command -v yay >/dev/null; then\n  echo 'yay not found, installing yay...'\n  sudo pacman -S --noconfirm yay\nfi")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(f, "echo 'Installing AUR packages with yay...'")
			if err != nil {
				return err
			}
			for _, pkg := range pkgs {
				if pkg == "" {
					continue
				}
				_, err = fmt.Fprintf(f, "yay -S --noconfirm %s || true\n", pkg)
				if err != nil {
					return err
				}
			}

		case "flatpak_packages":
			_, err = fmt.Fprintf(f, "if ! command -v flatpak >/dev/null; then\n  echo 'flatpak not found, installing flatpak...'\n  %s flatpak\nfi\n", officialInstallCmd)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(f, "echo 'Installing Flatpak packages...'")
			if err != nil {
				return err
			}
			for _, pkg := range pkgs {
				if pkg == "" {
					continue
				}
				_, err = fmt.Fprintf(f, "sudo flatpak install --noninteractive %s || true\n", pkg)
				if err != nil {
					return err
				}
			}

		case "snap_packages":
			_, err = fmt.Fprintf(f, "if ! command -v snap >/dev/null; then\n  echo 'snap not found, installing snapd...'\n  %s snapd\nsudo systemctl enable --now snapd.socket\nfi\n", officialInstallCmd)
			// this limits it to systemctl, but need to replace this in future to support non systemd systems
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(f, "echo 'Installing Snap packages...'")
			if err != nil {
				return err
			}
			for _, pkg := range pkgs {
				if pkg == "" {
					continue
				}
				_, err = fmt.Fprintf(f, "sudo snap install %s || true\n", pkg)
				if err != nil {
					return err
				}
			}

		}
	}

	if automationData != nil {
		automationCommands := automation.GenerateRestorationCommands(automationData)

		if len(automationCommands) > 0 {
			automationDir := filepath.Join(filepath.Dir(scriptPath), automation.RestoreDir)
			if err = automation.WriteRestoreFiles(automationData, automationDir); err != nil {
				return err
			}
			_, err = fmt.Fprintln(f, "\necho 'Restoring automation files...'")
			if err != nil {
				return err
			}

			for _, cmd := range automationCommands {
				_, err = fmt.Fprintf(f, "%s\n", cmd)
				if err != nil {
					return err
				}
			}
		}
	}

	return nil

}
