package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/core/automation"
	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/util"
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

	var script strings.Builder
	script.WriteString("#!/bin/bash\nset -e\necho 'Starting package installation...'\n")
	writePackages(&script, baseDistro, packages)

	if automationData != nil {
		commands := automation.GenerateRestorationCommands(automationData)
		if len(commands) > 0 {
			automationDir := filepath.Join(filepath.Dir(scriptPath), automation.RestoreDir)
			if err = automation.WriteRestoreFiles(automationData, automationDir); err != nil {
				return err
			}
			script.WriteString("\necho 'Restoring automation files...'\n")
			for _, command := range commands {
				script.WriteString(command + "\n")
			}
		}
	}

	_, err = f.WriteString(script.String())
	return err
}

// writePackages writes official packages first, since AUR packages may depend
// on them, then AUR, Flatpak and Snap packages.
func writePackages(script *strings.Builder, baseDistro string, packages map[string][]string) {
	installCmd := officialInstallCmd(baseDistro)
	if installCmd == "" {
		// Automation doesn't depend on the package manager, so it is still restored.
		script.WriteString("echo 'Unsupported distro: skipping package installation.'\n")
		return
	}
	// A section with no names is skipped, so a manager the old system didn't use
	// isn't set up. Older backups record a missing Flatpak or Snap as [""].
	if pkgs := packageNames(packages["official_packages"]); len(pkgs) > 0 {
		writeOfficial(script, baseDistro, installCmd, pkgs)
	}
	if pkgs := packageNames(packages["yay_packages"]); len(pkgs) > 0 {
		writeAUR(script, pkgs)
	}
	if pkgs := packageNames(packages["flatpak_packages"]); len(pkgs) > 0 {
		writeFlatpak(script, installCmd, pkgs)
	}
	if pkgs := packageNames(packages["snap_packages"]); len(pkgs) > 0 {
		writeSnap(script, installCmd, pkgs)
	}
}

// packageNames returns the names in pkgs, trimmed, without blank ones or ones
// a package manager would read as an option.
func packageNames(pkgs []string) []string {
	var names []string
	for _, pkg := range pkgs {
		pkg = strings.TrimSpace(pkg)
		if pkg != "" && !looksLikeOption(pkg) {
			names = append(names, pkg)
		}
	}
	return names
}

// looksLikeOption reports whether name, or the remote or app ID of a
// "remote<TAB>app" Flatpak entry, starts with "-". Quoting doesn't stop a
// command reading such a value as an option, and no real package, snap, app ID
// or remote starts with "-".
func looksLikeOption(name string) bool {
	for _, field := range strings.Split(name, "\t") {
		if strings.HasPrefix(field, "-") {
			return true
		}
	}
	return false
}

// officialInstallCmd returns the family's install command, or "" for an unknown family.
func officialInstallCmd(baseDistro string) string {
	switch baseDistro {
	case "debian":
		return domain.DebianInstallCmd
	case "arch":
		return domain.ArchInstallCmd
	case "rhel", "fedora":
		return domain.RhelInstallCmd
	case "void":
		return domain.VoidInstallCmd
	case "opensuse":
		return domain.OpenSUSEInstallCmd
	case "alpine":
		return domain.AlpineInstallCmd
	case "nixos":
		return domain.NixOSInstallCmd
	case "gentoo":
		return domain.GentooInstallCmd
	default:
		return ""
	}
}

func writeOfficial(script *strings.Builder, baseDistro, installCmd string, pkgs []string) {
	fmt.Fprintf(script, "echo 'Installing packages with %s...'\n", installCmd)
	for _, pkg := range pkgs {
		if baseDistro == "nixos" {
			pkg = "nixpkgs." + pkg
		}
		fmt.Fprintf(script, "%s %s || true\n", installCmd, util.ShellQuote(pkg))
	}
}

func writeAUR(script *strings.Builder, pkgs []string) {
	script.WriteString("if ! command -v yay >/dev/null; then\n  echo 'yay not found, installing yay...'\n  sudo pacman -S --noconfirm yay\nfi\n")
	script.WriteString("echo 'Installing AUR packages with yay...'\n")
	for _, pkg := range pkgs {
		fmt.Fprintf(script, "yay -S --noconfirm %s || true\n", util.ShellQuote(pkg))
	}
}

func writeFlatpak(script *strings.Builder, installCmd string, pkgs []string) {
	fmt.Fprintf(script, "if ! command -v flatpak >/dev/null; then\n  echo 'flatpak not found, installing flatpak...'\n  %s flatpak\nfi\n", installCmd)
	script.WriteString("echo 'Installing Flatpak packages...'\n")
	for _, pkg := range pkgs {
		fmt.Fprintf(script, "sudo flatpak install --noninteractive %s || true\n", flatpakArgs(pkg))
	}
}

// flatpakArgs splits a "remote<TAB>app" entry from flatpak list into quoted
// install arguments. An entry without a remote installs from any remote.
func flatpakArgs(entry string) string {
	remote, app, found := strings.Cut(entry, "\t")
	if !found {
		return util.ShellQuote(entry)
	}
	return util.ShellQuote(remote) + " " + util.ShellQuote(app)
}

// writeSnap enables snapd.socket after installing snapd, which assumes systemd.
func writeSnap(script *strings.Builder, installCmd string, pkgs []string) {
	fmt.Fprintf(script, "if ! command -v snap >/dev/null; then\n  echo 'snap not found, installing snapd...'\n  %s snapd\nsudo systemctl enable --now snapd.socket\nfi\n", installCmd)
	script.WriteString("echo 'Installing Snap packages...'\n")
	for _, pkg := range pkgs {
		fmt.Fprintf(script, "sudo snap install %s || true\n", util.ShellQuote(pkg))
	}
}
