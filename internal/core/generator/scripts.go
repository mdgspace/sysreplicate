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
	// No set -e: every step handles its own failure, so one can't stop the rest.
	script.WriteString("#!/bin/bash\necho 'Starting package installation...'\n")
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
		writeSnap(script, baseDistro, installCmd, pkgs)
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
	// yay is there by the time these install, so its own package is left out:
	// another build of it would conflict with the one installed.
	var install strings.Builder
	for _, pkg := range pkgs {
		if !isYay(pkg) {
			fmt.Fprintf(&install, "yay -S --noconfirm %s || true\n", util.ShellQuote(pkg))
		}
	}
	yay := manager{label: "AUR", command: "yay", pkg: "yay", setup: yaySetup}
	var section strings.Builder
	writeManagerSection(&section, yay, install.String())

	script.WriteString("echo 'Installing AUR packages...'\n")
	// yay and makepkg refuse to run as root.
	script.WriteString("if [ \"$(id -u)\" -eq 0 ]; then\n")
	script.WriteString("  echo 'Skipped AUR packages: run this script as yourself, not with sudo, to install them.'\n")
	script.WriteString("else\n")
	script.WriteString(indent(section.String()))
	script.WriteString("fi\n")
}

// isYay reports whether pkg is one of the AUR builds of yay.
func isYay(pkg string) bool {
	return pkg == "yay" || pkg == "yay-bin" || pkg == "yay-git"
}

// yaySetup installs yay from the repos, which Manjaro and some other Arch-based
// distros carry, or else builds yay-bin, its prebuilt release, from the AUR.
const yaySetup = "if ! " + domain.ArchInstallCmd + ` yay; then
  echo 'yay is not in your repos, building it from the AUR...'
  if build_dir=$(mktemp -d); then
    ` + domain.ArchInstallCmd + ` git base-devel &&
      git clone --depth 1 https://aur.archlinux.org/yay-bin.git "$build_dir/yay-bin" &&
      (cd "$build_dir/yay-bin" && makepkg -si --noconfirm)
    rm -rf "$build_dir"
  fi
fi
`

func writeFlatpak(script *strings.Builder, installCmd string, pkgs []string) {
	var install strings.Builder
	for _, pkg := range pkgs {
		fmt.Fprintf(&install, "sudo flatpak install --noninteractive %s || true\n", flatpakArgs(pkg))
	}
	flatpak := manager{label: "Flatpak", command: "flatpak", pkg: "flatpak", setup: installCmd + " flatpak\n"}
	script.WriteString("echo 'Installing Flatpak packages...'\n")
	writeManagerSection(script, flatpak, install.String())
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

// writeSnap starts snapd before installing snaps, even when snap was already
// there: snapd may have come in with the official or AUR packages, and
// installing it doesn't start it on Arch. Starting it assumes systemd. snapd
// isn't in Arch's official repos, so on Arch it comes from the AUR.
func writeSnap(script *strings.Builder, baseDistro, installCmd string, pkgs []string) {
	var install strings.Builder
	install.WriteString("sudo systemctl enable --now snapd.socket &&\n  sudo snap wait system seed.loaded\n")
	for _, pkg := range pkgs {
		fmt.Fprintf(&install, "sudo snap install %s || true\n", util.ShellQuote(pkg))
	}
	snapdCmd := installCmd
	if baseDistro == "arch" {
		snapdCmd = "yay -S --noconfirm"
	}
	snap := manager{label: "Snap", command: "snap", pkg: "snapd", setup: snapdCmd + " snapd\n"}
	script.WriteString("echo 'Installing Snap packages...'\n")
	writeManagerSection(script, snap, install.String())
}

// manager is a package manager the script installs first if it's missing.
type manager struct {
	label   string // names its packages in messages, such as "Flatpak"
	command string // the command the script looks for
	pkg     string // the package that provides command
	setup   string // lines that install pkg
}

// writeManagerSection writes a section that sets up m when it's missing, then
// skips the packages with a message if m still isn't there, or else runs
// install, which may be empty.
func writeManagerSection(script *strings.Builder, m manager, install string) {
	fmt.Fprintf(script, "if ! command -v %s >/dev/null; then\n", m.command)
	fmt.Fprintf(script, "  echo '%s not found, installing %s...'\n", m.command, m.pkg)
	script.WriteString(indent(m.setup))
	script.WriteString("fi\n")
	fmt.Fprintf(script, "if ! command -v %s >/dev/null; then\n", m.command)
	fmt.Fprintf(script, "  echo 'Skipped %s packages: %s could not be installed.'\n", m.label, m.pkg)
	if install != "" {
		script.WriteString("else\n")
		script.WriteString(indent(install))
	}
	script.WriteString("fi\n")
}

// indent puts two spaces before each line of lines.
func indent(lines string) string {
	return "  " + strings.ReplaceAll(strings.TrimSuffix(lines, "\n"), "\n", "\n  ") + "\n"
}
