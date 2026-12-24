package domain

import (
	"strings"
	"testing"
)

func TestFetchCommandsUseNoFixedTempFiles(t *testing.T) {
	t.Skip("known bug (AGENTS.md §5): The Debian fetch command writes and deletes the fixed files /tmp/all.txt and /tmp/manual.txt, clobbering existing files and racing in a shared /tmp; remove this skip in the PR that fixes it")

	commands := map[string]string{
		"debian":   DebianFetchCmd,
		"arch":     ArchOfficialFetchCmd,
		"arch yay": ArchYayFetchCmd,
		"rhel":     RhelFetchCmd,
		"void":     VoidFetchCmd,
		"opensuse": OpenSUSEFetchCmd,
		"alpine":   AlpineFetchCmd,
		"nixos":    NixOSFetchCmd,
		"gentoo":   GentooFetchCmd,
		"flatpak":  FlatpakFetchCmd,
		"snap":     SnapFetchCmd,
	}
	for name, cmd := range commands {
		if strings.Contains(cmd, "/tmp/") {
			t.Errorf("%s fetch command uses a fixed file in /tmp: %q", name, cmd)
		}
	}
}
