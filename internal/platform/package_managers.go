package platform

import (
	"errors"
	"os/exec"
	"strings"
)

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
