package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/core/automation"
	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/util"
)

// GenerateInstallScript creates a shell script that installs packages with the
// package manager of baseDistro, the family of the system it will run on, plus
// the automation files it copies into place, in a folder beside the script.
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
	script.WriteString(scriptHeader)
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

	script.WriteString(failureSummary)
	_, err = f.WriteString(script.String())
	return err
}

// scriptHeader sets up the list of packages that didn't install, which
// failureSummary prints. The script sticks to POSIX sh, so it also runs with
// sh, and has no set -e: every step handles its own failure, so one can't stop
// the rest.
const scriptHeader = `#!/bin/bash
echo 'Starting package installation...'

# Packages that didn't install, one per line, printed at the end.
failed=''
add_failed() {
  for name in "$@"; do
    failed="$failed  $name
"
  done
}
`

// failureSummary lists the packages that didn't install and exits with 1 if any.
const failureSummary = `
if [ -n "$failed" ]; then
  echo 'These packages could not be installed:'
  printf '%s' "$failed"
  exit 1
fi
`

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
	aur := packageNames(packages["yay_packages"])
	aurSection := baseDistro == "arch" && len(aur) > 0
	if aurSection {
		writeAUR(script, aur)
	}
	if skipped := SkippedAURPackages(packages); baseDistro != "arch" && len(skipped) > 0 {
		script.WriteString("echo 'Skipped AUR packages: the AUR is only for Arch-based distros.'\n")
		fmt.Fprintf(script, "add_failed %s\n", quoteAll(skipped))
	}
	if pkgs := packageNames(packages["flatpak_packages"]); len(pkgs) > 0 {
		writeFlatpak(script, installCmd, pkgs)
	}
	if pkgs := packageNames(packages["snap_packages"]); len(pkgs) > 0 {
		writeSnap(script, baseDistro, installCmd, pkgs, aurSection)
	}
}

// SkippedAURPackages returns the AUR packages that a script for a family other
// than Arch lists as not installed: all of them except yay's own builds, which
// only matter on Arch, and snapd when there are snaps, since the Snap section
// installs it with the family's command.
func SkippedAURPackages(packages map[string][]string) []string {
	hasSnaps := len(packageNames(packages["snap_packages"])) > 0
	return slices.DeleteFunc(packageNames(packages["yay_packages"]), func(pkg string) bool {
		return isYay(pkg) || (hasSnaps && pkg == "snapd")
	})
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
	if baseDistro == "nixos" {
		pkgs = slices.Clone(pkgs)
		for i, pkg := range pkgs {
			pkgs[i] = "nixpkgs." + pkg
		}
	}
	writeInstall(script, installCmd, pkgs)
}

func writeAUR(script *strings.Builder, pkgs []string) {
	// yay is there by the time these install, so its own package is left out:
	// another build of it would conflict with the one installed.
	var install strings.Builder
	if names := slices.DeleteFunc(slices.Clone(pkgs), isYay); len(names) > 0 {
		writeInstall(&install, domain.AURInstallCmd, names)
	}
	var section strings.Builder
	writeManagerSection(&section, yayManager, install.String(), pkgs)

	script.WriteString("echo 'Installing AUR packages...'\n")
	// yay and makepkg refuse to run as root.
	script.WriteString("if [ \"$(id -u)\" -eq 0 ]; then\n")
	script.WriteString("  echo 'Skipped AUR packages: run this script as yourself, not with sudo, to install them.'\n")
	fmt.Fprintf(script, "  add_failed %s\n", quoteAll(pkgs))
	script.WriteString("else\n")
	script.WriteString(indent(section.String()))
	script.WriteString("fi\n")
}

// isYay reports whether pkg is one of the AUR builds of yay.
func isYay(pkg string) bool {
	return pkg == "yay" || pkg == "yay-bin" || pkg == "yay-git"
}

// yayManager sets yay up for AUR packages, and for snapd on Arch.
var yayManager = manager{label: "AUR", command: "yay", pkg: "yay", setup: yaySetup}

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

// writeFlatpak installs each remote's apps together, since one flatpak install
// takes a single remote.
func writeFlatpak(script *strings.Builder, installCmd string, pkgs []string) {
	var install strings.Builder
	var allApps []string
	remotes, apps := groupByRemote(pkgs)
	for _, remote := range remotes {
		cmd := "sudo flatpak install --noninteractive"
		if remote != "" {
			cmd += " " + util.ShellQuote(remote)
		}
		writeInstall(&install, cmd, apps[remote])
		allApps = append(allApps, apps[remote]...)
	}
	flatpak := manager{label: "Flatpak", command: "flatpak", pkg: "flatpak", setup: installCmd + " flatpak\n"}
	script.WriteString("echo 'Installing Flatpak packages...'\n")
	writeManagerSection(script, flatpak, install.String(), allApps)
}

// groupByRemote splits "remote<TAB>app" entries from flatpak list by remote,
// in the order the remotes first appear. Entries without a remote get "",
// which installs from any remote.
func groupByRemote(entries []string) ([]string, map[string][]string) {
	var remotes []string
	apps := make(map[string][]string)
	for _, entry := range entries {
		remote, app, found := strings.Cut(entry, "\t")
		if !found {
			remote, app = "", entry
		}
		if _, seen := apps[remote]; !seen {
			remotes = append(remotes, remote)
		}
		apps[remote] = append(apps[remote], app)
	}
	return remotes, apps
}

// writeSnap starts snapd before installing snaps, even when snap was already
// there: snapd may have come in with the official or AUR packages, and
// installing it doesn't start it on Arch. Starting it assumes systemd. snapd
// isn't in Arch's official repos, so on Arch it may come from the AUR; yayTried
// says the AUR section has already tried to set yay up.
func writeSnap(script *strings.Builder, baseDistro, installCmd string, pkgs []string, yayTried bool) {
	var install strings.Builder
	install.WriteString("sudo systemctl enable --now snapd.socket &&\n  sudo snap wait system seed.loaded\n")
	writeInstall(&install, "sudo snap install", pkgs)
	snapdSetup := installCmd + " snapd\n"
	if baseDistro == "arch" {
		snapdSetup = archSnapdSetup(yayTried)
	}
	snap := manager{label: "Snap", command: "snap", pkg: "snapd", setup: snapdSetup}
	script.WriteString("echo 'Installing Snap packages...'\n")
	writeManagerSection(script, snap, install.String(), pkgs)
}

// archSnapdSetup returns lines that install snapd from the repos, which
// Manjaro's carry, or else from the AUR with yay, setting yay up first unless
// yayTried. makepkg, which builds AUR packages, refuses to run as root.
func archSnapdSetup(yayTried bool) string {
	var withYay strings.Builder
	if !yayTried {
		writeSetup(&withYay, yayManager)
	}
	fmt.Fprintf(&withYay, "command -v yay >/dev/null && %s snapd\n", domain.AURInstallCmd)

	var fromAUR strings.Builder
	fromAUR.WriteString("if [ \"$(id -u)\" -eq 0 ]; then\n")
	fromAUR.WriteString("  echo 'snapd is in the AUR: run this script as yourself, not with sudo, to install it.'\n")
	fromAUR.WriteString("else\n")
	fromAUR.WriteString(indent(withYay.String()))
	fromAUR.WriteString("fi\n")

	return "if ! " + domain.ArchInstallCmd + " snapd; then\n" +
		"  echo 'snapd is not in your repos, installing it from the AUR...'\n" +
		indent(fromAUR.String()) +
		"fi\n"
}

// manager is a package manager the script installs first if it's missing.
type manager struct {
	label   string // names its packages in messages, such as "Flatpak"
	command string // the command the script looks for
	pkg     string // the package that provides command
	setup   string // lines that install pkg
}

// writeManagerSection writes a section that sets up m when it's missing, then
// skips names, adding them to the failed list, if m still isn't there, or else
// runs install, which may be empty.
func writeManagerSection(script *strings.Builder, m manager, install string, names []string) {
	writeSetup(script, m)
	fmt.Fprintf(script, "if ! command -v %s >/dev/null; then\n", m.command)
	fmt.Fprintf(script, "  echo 'Skipped %s packages: %s could not be installed.'\n", m.label, m.pkg)
	fmt.Fprintf(script, "  add_failed %s\n", quoteAll(names))
	if install != "" {
		script.WriteString("else\n")
		script.WriteString(indent(install))
	}
	script.WriteString("fi\n")
}

// writeSetup writes lines that run m's setup when its command is missing.
func writeSetup(script *strings.Builder, m manager) {
	fmt.Fprintf(script, "if ! command -v %s >/dev/null; then\n", m.command)
	fmt.Fprintf(script, "  echo '%s not found, installing %s...'\n", m.command, m.pkg)
	script.WriteString(indent(m.setup))
	script.WriteString("fi\n")
}

// writeInstall writes lines that install names with cmd in one go, then one at
// a time if that fails, so one bad name doesn't block the rest. Names that
// still fail go on the failed list. The names become the script's positional
// parameters, the only list POSIX sh has.
func writeInstall(script *strings.Builder, cmd string, names []string) {
	if len(names) == 1 {
		name := util.ShellQuote(names[0])
		fmt.Fprintf(script, "%s %s || add_failed %s\n", cmd, name, name)
		return
	}
	fmt.Fprintf(script, "set -- %s\n", quoteAll(names))
	fmt.Fprintf(script, "if ! %s \"$@\"; then\n", cmd)
	script.WriteString("  echo 'Installing them one at a time...'\n")
	script.WriteString("  for pkg in \"$@\"; do\n")
	fmt.Fprintf(script, "    %s \"$pkg\" || add_failed \"$pkg\"\n", cmd)
	script.WriteString("  done\n")
	script.WriteString("fi\n")
}

// quoteAll shell-quotes each name and joins them with spaces.
func quoteAll(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = util.ShellQuote(name)
	}
	return strings.Join(quoted, " ")
}

// indent puts two spaces before each line of lines.
func indent(lines string) string {
	return "  " + strings.ReplaceAll(strings.TrimSuffix(lines, "\n"), "\n", "\n  ") + "\n"
}
