package platform

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// lister returns the names of one source's packages.
type lister func() ([]string, error)

// FetchPackages lists the installed packages for the given base distro, plus
// Flatpak apps and snaps when those tools are installed. A source with no
// packages is left out. The error describes every source that couldn't be
// listed; the map still holds the ones that could.
func FetchPackages(baseDistro string) (map[string][]string, error) {
	var errs []error
	listers := nativeListers(baseDistro)
	if listers == nil {
		errs = append(errs, fmt.Errorf("listing official_packages: unsupported distro family %q", baseDistro))
		listers = make(map[string]lister)
	}
	if _, err := exec.LookPath("flatpak"); err == nil {
		listers["flatpak_packages"] = flatpakApps
	}
	if _, err := exec.LookPath("snap"); err == nil {
		listers["snap_packages"] = snaps
	}

	packages := make(map[string][]string)
	for _, key := range slices.Sorted(maps.Keys(listers)) {
		names, err := listers[key]()
		if err != nil {
			errs = append(errs, fmt.Errorf("listing %s: %w", key, err))
			continue
		}
		if len(names) > 0 {
			slices.Sort(names)
			packages[key] = slices.Compact(names)
		}
	}
	return packages, errors.Join(errs...)
}

// nativeListers returns the listers for a family's own package manager, or nil
// for a family it doesn't know.
func nativeListers(baseDistro string) map[string]lister {
	switch baseDistro {
	case "debian":
		return map[string]lister{"official_packages": aptManual}
	case "arch":
		return map[string]lister{"official_packages": pacmanNative, "yay_packages": pacmanForeign}
	case "rhel", "fedora":
		return map[string]lister{"official_packages": dnfUserInstalled}
	case "void":
		return map[string]lister{"official_packages": xbpsManual}
	case "opensuse":
		return map[string]lister{"official_packages": shellLister(domain.OpenSUSEFetchCmd)}
	case "alpine":
		return map[string]lister{"official_packages": shellLister(domain.AlpineFetchCmd)}
	case "nixos":
		return map[string]lister{"official_packages": nixProfile}
	case "gentoo":
		return map[string]lister{"official_packages": shellLister(domain.GentooFetchCmd)}
	}
	return nil
}

// shellLister runs a fixed fetch command from internal/domain with sh.
func shellLister(cmd string) lister {
	return func() ([]string, error) { return commandLines("sh", "-c", cmd) }
}

// commandOutput runs a command and returns what it printed on stdout. Stderr
// never ends up in the result; its last line only explains a failure.
func commandOutput(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...) //nolint:gosec // every command and argument is fixed in this package
	// Untranslated messages, so pacman's warnings can be told from its errors.
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err == nil {
		return string(out), nil
	}
	// dnf's format holds a newline; keep the message on one line.
	command := strings.ReplaceAll(strings.Join(append([]string{name}, args...), " "), "\n", `\n`)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if msg := lastLine(string(exitErr.Stderr)); msg != "" {
			return string(out), fmt.Errorf("%s: %w: %s", command, err, msg)
		}
	}
	return string(out), fmt.Errorf("%s: %w", command, err)
}

// commandLines runs a command and returns the lines it printed on stdout.
func commandLines(name string, args ...string) ([]string, error) {
	out, err := commandOutput(name, args...)
	if err != nil {
		return nil, err
	}
	return splitLines(out), nil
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

// lastLine returns the last non-blank line of output.
func lastLine(output string) string {
	lines := splitLines(output)
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}
