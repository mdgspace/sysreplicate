package platform

import (
	"os"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

var knownDistros = map[string]string{
	"debian":              "debian",
	"ubuntu":              "debian",
	"linuxmint":           "debian",
	"pop":                 "debian",
	"arch":                "arch",
	"manjaro":             "arch",
	"endeavouros":         "arch",
	"rhel":                "rhel",
	"fedora":              "fedora",
	"centos":              "rhel",
	"rocky":               "rhel",
	"alma":                "rhel",
	"void":                "void",
	"opensuse":            "opensuse",
	"opensuse-leap":       "opensuse",
	"opensuse-tumbleweed": "opensuse",
	"suse":                "opensuse",
	"alpine":              "alpine",
	"nixos":               "nixos",
	"gentoo":              "gentoo",
}

func normalizeDistro(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func resolveBaseDistro(candidates []string) string {
	for _, c := range candidates {
		normalized := normalizeDistro(c)
		if base, ok := knownDistros[normalized]; ok {
			return base
		}
	}
	return ""
}

// extractField returns the value on the first line that starts with prefix,
// without surrounding spaces or quotes, or "" if no line does.
func extractField(data, prefix string) string {
	for _, line := range strings.Split(data, "\n") {
		if value, found := strings.CutPrefix(line, prefix); found {
			return strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return ""
}

// osReleaseFiles are the files readOSRelease tries, in order. The os-release
// spec reads /usr/lib/os-release when /etc/os-release is missing. It is a
// variable only so tests can point it at fixtures; production code never
// changes it.
var osReleaseFiles = []string{domain.OsReleasePath, "/usr/lib/os-release", "/etc/lsb-release", "/etc/issue"}

func readOSRelease() (string, error) {
	for _, p := range osReleaseFiles {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		return string(data), nil
	}
	return "", os.ErrNotExist
}

// DetectDistro returns what os-release says about this system. ID and
// BaseDistro are "unknown" when no file can be read, and BaseDistro is
// "unknown" when no ID or ID_LIKE entry is a known family.
func DetectDistro() domain.Distro {
	data, err := readOSRelease()
	if err != nil {
		return domain.Distro{ID: "unknown", BaseDistro: "unknown"}
	}

	id := normalizeDistro(extractField(data, "ID="))
	candidates := []string{id}
	candidates = append(candidates, strings.Fields(extractField(data, "ID_LIKE="))...)

	baseDistro := resolveBaseDistro(candidates)
	if baseDistro == "" {
		baseDistro = "unknown"
	}

	return domain.Distro{
		ID:         id,
		BaseDistro: baseDistro,
		VersionID:  extractField(data, "VERSION_ID="),
		VariantID:  extractField(data, "VARIANT_ID="),
	}
}

func IsImmutableDistro() bool {
	data, err := readOSRelease()
	if err != nil {
		return false
	}

	id := normalizeDistro(extractField(data, "ID="))
	variant := normalizeDistro(extractField(data, "VARIANT_ID="))

	switch {
	case variant == "silverblue" || variant == "kinoite":
		return true
	case strings.Contains(id, "steamos"):
		return true
	case strings.Contains(id, "opensuse-microos"):
		return true
	}

	return false
}
