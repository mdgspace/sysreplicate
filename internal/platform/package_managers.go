package platform

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// Files where some families record the packages the user chose. Tests point
// them at fixtures.
var (
	zyppAutoInstalledFile = domain.ZyppAutoInstalledPath
	apkWorldFile          = domain.ApkWorldPath
	portageWorldFile      = domain.PortageWorldPath
)

// aptManual lists the Debian packages installed on purpose, not as dependencies.
func aptManual() ([]string, error) {
	return commandLines("apt-mark", "showmanual")
}

// pacmanNative lists the packages installed on purpose from the Arch repos.
func pacmanNative() ([]string, error) {
	return pacmanQuery("-Qqen")
}

// pacmanForeign lists the packages installed on purpose from elsewhere, mostly the AUR.
func pacmanForeign() ([]string, error) {
	return pacmanQuery("-Qqem")
}

// pacmanQuery runs a pacman query. pacman exits 1 without listing anything
// when no package matches, which just means the list is empty, though it may
// still print warnings, such as about an unknown pacman.conf setting.
func pacmanQuery(query string) ([]string, error) {
	out, err := commandOutput("pacman", query)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && out == "" && onlyWarnings(string(exitErr.Stderr)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return splitLines(out), nil
}

// onlyWarnings reports whether every line pacman printed on stderr is a
// warning. Errors, including translated ones, count as a failure.
func onlyWarnings(stderr string) bool {
	for _, line := range splitLines(stderr) {
		if !strings.HasPrefix(line, "warning:") {
			return false
		}
	}
	return true
}

// dnfUserInstalled lists the RPM packages installed on purpose. With the
// repos disabled, the query works offline and without root. -q keeps plugin
// messages off stdout, such as RHEL's "Not root, Subscription Management
// repositories not updated". dnf5 needs the "\n" in the format; dnf4 adds a
// newline of its own, so every other line is blank there.
func dnfUserInstalled() ([]string, error) {
	return commandLines("dnf", "-q", "repoquery", "--userinstalled", "--disablerepo=*", "--qf", "%{name}\n")
}

// xbpsManual lists the Void packages installed on purpose.
func xbpsManual() ([]string, error) {
	out, err := commandOutput("xbps-query", "-m")
	if err != nil {
		return nil, err
	}
	return parseXbpsPackages(out), nil
}

// parseXbpsPackages turns xbps's name-version_revision lines into names.
// Versions never contain a dash, so the name ends at the last one.
func parseXbpsPackages(output string) []string {
	var names []string
	for _, line := range splitLines(output) {
		if i := strings.LastIndex(line, "-"); i > 0 {
			line = line[:i]
		}
		names = append(names, line)
	}
	return names
}

// zypperUserInstalled lists the openSUSE packages not installed as
// dependencies, the ones zypper search marks "i+": every RPM package except
// those in zypper's AutoInstalled file. gpg-pubkey entries are imported
// signing keys, not packages.
func zypperUserInstalled() ([]string, error) {
	out, err := commandOutput("rpm", "-qa", "--qf", "%{NAME}\n")
	if err != nil {
		return nil, err
	}
	auto, err := readZyppAutoInstalled()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range splitLines(out) {
		if name != "gpg-pubkey" && !auto[name] {
			names = append(names, name)
		}
	}
	return names, nil
}

// readZyppAutoInstalled returns the names in zypper's AutoInstalled file. If
// the file is missing, no package counts as a dependency.
func readZyppAutoInstalled() (map[string]bool, error) {
	data, err := os.ReadFile(zyppAutoInstalledFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	auto := make(map[string]bool)
	for _, line := range splitLines(string(data)) {
		if !strings.HasPrefix(line, "#") {
			auto[line] = true
		}
	}
	return auto, nil
}

// apkWorld lists the packages in Alpine's world file, where apk records the
// ones the user asked for.
func apkWorld() ([]string, error) {
	data, err := os.ReadFile(apkWorldFile)
	if err != nil {
		return nil, err
	}
	return parseApkWorld(string(data)), nil
}

// parseApkWorld drops version and repository constraints from world entries
// ("curl>8", "foo@testing"), and skips "!name" entries, which ban a package.
func parseApkWorld(world string) []string {
	var names []string
	for _, entry := range strings.Fields(world) {
		if strings.HasPrefix(entry, "!") {
			continue
		}
		if i := strings.IndexAny(entry, "=<>~@"); i >= 0 {
			entry = entry[:i]
		}
		if entry != "" {
			names = append(names, entry)
		}
	}
	return names
}

// portageWorld lists the packages in Portage's world file, the ones the user
// asked emerge for, as category/name. Slot and repository suffixes (":3.12",
// "::gentoo") are dropped.
func portageWorld() ([]string, error) {
	data, err := os.ReadFile(portageWorldFile)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, atom := range splitLines(string(data)) {
		name, _, _ := strings.Cut(atom, ":")
		names = append(names, name)
	}
	return names, nil
}

// nixProfile lists the packages in the user's Nix profile.
func nixProfile() ([]string, error) {
	out, err := commandOutput("nix-env", "-q")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range splitLines(out) {
		names = append(names, nixPackageName(line))
	}
	return names, nil
}

// nixPackageName drops the version from a Nix name-version. Like Nix, it takes
// the version to start at the first dash followed by something not a letter.
func nixPackageName(name string) string {
	for i := 0; i+1 < len(name); i++ {
		if name[i] == '-' && !isASCIILetter(name[i+1]) {
			return name[:i]
		}
	}
	return name
}

func isASCIILetter(c byte) bool {
	return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

// flatpakApps lists Flatpak apps as "remote<TAB>app ID", the form the install
// script groups by remote.
func flatpakApps() ([]string, error) {
	return commandLines("flatpak", "list", "--app", "--columns=origin,application")
}

// snaps lists installed snaps by name.
func snaps() ([]string, error) {
	out, err := commandOutput("snap", "list")
	if err != nil {
		return nil, err
	}
	return parseSnapList(out), nil
}

// parseSnapList returns the first column of snap list, under its header line.
// With no snaps installed, snap list prints only a note on stderr.
func parseSnapList(output string) []string {
	lines := splitLines(output)
	if len(lines) == 0 {
		return nil
	}
	var names []string
	for _, line := range lines[1:] {
		names = append(names, strings.Fields(line)[0])
	}
	return names
}
