package platform

import (
	"log"
	"os/exec"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// FetchPackages returns a list of installed packages for the given base distro.
func FetchPackages(baseDistro string) map[string][]string {
	cmds := make(map[string]*exec.Cmd)

	switch baseDistro {
	case "debian":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.DebianFetchCmd)

	case "arch":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.ArchOfficialFetchCmd)
		cmds["yay_packages"] = exec.Command("sh", "-c", domain.ArchYayFetchCmd)

	case "rhel", "fedora":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.RhelFetchCmd)

	case "void":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.VoidFetchCmd)

	case "opensuse":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.OpenSUSEFetchCmd)

	case "alpine":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.AlpineFetchCmd)

	case "nixos":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.NixOSFetchCmd)

	case "gentoo":
		cmds["official_packages"] = exec.Command("sh", "-c", domain.GentooFetchCmd)
	default:
		log.Println("Unsupported distro for native package manager detection")
	}

	addOptionalPackageManagers(cmds)

	packageMap := make(map[string][]string)

	for key, value := range cmds {
		output, err := value.CombinedOutput()
		if err != nil {
			log.Println("Error retrieving ", key, ": ", err)
			continue
		}
		if names := splitLines(string(output)); len(names) > 0 {
			packageMap[key] = names
		}
	}
	return packageMap
}

// splitLines returns the non-blank lines of output, trimmed.
func splitLines(output string) []string {
	var lines []string
	for _, line := range strings.Split(output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// addOptionalPackageManagers lists Flatpak and Snap packages only when the tool
// is installed, so the install script doesn't set up a manager nobody used.
func addOptionalPackageManagers(cmds map[string]*exec.Cmd) {
	if _, err := exec.LookPath("flatpak"); err == nil {
		cmds["flatpak_packages"] = exec.Command("sh", "-c", domain.FlatpakFetchCmd)
	}
	if _, err := exec.LookPath("snap"); err == nil {
		cmds["snap_packages"] = exec.Command("sh", "-c", domain.SnapFetchCmd)
	}
}
