package platform

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// useOSRelease points readOSRelease at the given files for one test.
func useOSRelease(t *testing.T, files ...string) {
	t.Helper()
	saved := osReleaseFiles
	osReleaseFiles = files
	t.Cleanup(func() { osReleaseFiles = saved })
}

func fixture(name string) string {
	return filepath.Join("testdata", "os-release", name)
}

func TestKnownDistros(t *testing.T) {
	// Guards the family table: changing it changes which package manager the
	// generated install script uses.
	want := map[string]string{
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
	if len(knownDistros) != 20 {
		t.Errorf("knownDistros has %d entries, want 20", len(knownDistros))
	}
	if !maps.Equal(knownDistros, want) {
		t.Errorf("knownDistros = %v\nwant %v", knownDistros, want)
	}
	for name, base := range want {
		if got := resolveBaseDistro([]string{name}); got != base {
			t.Errorf("resolveBaseDistro([%q]) = %q, want %q", name, got, base)
		}
	}
}

func TestNormalizeDistro(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"arch", "arch"},
		{"Ubuntu", "ubuntu"},
		{"  Fedora \n", "fedora"},
		{"openSUSE-Tumbleweed\r", "opensuse-tumbleweed"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := normalizeDistro(tt.in); got != tt.want {
			t.Errorf("normalizeDistro(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestResolveBaseDistro(t *testing.T) {
	tests := []struct {
		name       string
		candidates []string
		want       string
	}{
		{"exact ID", []string{"manjaro"}, "arch"},
		{"ID is normalised", []string{"  Ubuntu "}, "debian"},
		{"falls back to ID_LIKE", []string{"zorin", "ubuntu", "debian"}, "debian"},
		{"first known candidate wins", []string{"rhel", "fedora"}, "rhel"},
		{"skips unknown candidates", []string{"almalinux", "centos"}, "rhel"},
		{"nothing known", []string{"solus", "haiku"}, ""},
		{"no candidates", nil, ""},
		{"empty candidate", []string{""}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveBaseDistro(tt.candidates); got != tt.want {
				t.Errorf("resolveBaseDistro(%q) = %q, want %q", tt.candidates, got, tt.want)
			}
		})
	}
}

func TestExtractField(t *testing.T) {
	const data = "NAME=\"Fedora Linux\"\n" +
		"ID=fedora\n" +
		"ID_LIKE=\"rhel centos\"\n" +
		"VARIANT_ID=\n" +
		"  INDENTED=yes\n" +
		"URL=\"https://example.org/?a=b\"\n" +
		"VERSION_ID=\"40\"\r\n" +
		"VERSION_CODENAME='noble'\n" +
		"ID=second\n"

	tests := []struct {
		prefix string
		want   string
	}{
		{"NAME=", "Fedora Linux"},
		{"ID=", "fedora"}, // the first match wins
		{"ID_LIKE=", "rhel centos"},
		{"VARIANT_ID=", ""},
		{"URL=", "https://example.org/?a=b"}, // only the first = splits
		{"VERSION_ID=", "40"},                // quotes go even before a CR
		{"VERSION_CODENAME=", "noble"},       // os-release allows single quotes too
		{"INDENTED=", ""},                    // the prefix must start the line
		{"MISSING=", ""},
	}
	for _, tt := range tests {
		if got := extractField(data, tt.prefix); got != tt.want {
			t.Errorf("extractField(%q) = %q, want %q", tt.prefix, got, tt.want)
		}
	}
}

func TestDetectDistro(t *testing.T) {
	tests := []struct {
		file string
		want domain.Distro
	}{
		{"arch", domain.Distro{ID: "arch", BaseDistro: "arch"}},
		{"manjaro", domain.Distro{ID: "manjaro", BaseDistro: "arch"}},
		{"endeavouros", domain.Distro{ID: "endeavouros", BaseDistro: "arch"}},
		{"steamos", domain.Distro{ID: "steamos", BaseDistro: "arch", VariantID: "steamdeck"}},
		{"debian", domain.Distro{ID: "debian", BaseDistro: "debian", VersionID: "12"}},
		{"ubuntu", domain.Distro{ID: "ubuntu", BaseDistro: "debian", VersionID: "24.04"}},
		{"linuxmint", domain.Distro{ID: "linuxmint", BaseDistro: "debian", VersionID: "22"}},
		{"pop", domain.Distro{ID: "pop", BaseDistro: "debian", VersionID: "22.04"}},
		{"zorin", domain.Distro{ID: "zorin", BaseDistro: "debian", VersionID: "17"}},
		{"fedora", domain.Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "40", VariantID: "workstation"}},
		{"silverblue", domain.Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "40", VariantID: "silverblue"}},
		{"kinoite", domain.Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "40", VariantID: "kinoite"}},
		{"rhel", domain.Distro{ID: "rhel", BaseDistro: "rhel", VersionID: "9.4"}},
		{"centos", domain.Distro{ID: "centos", BaseDistro: "rhel", VersionID: "9"}},
		{"rocky", domain.Distro{ID: "rocky", BaseDistro: "rhel", VersionID: "9.4"}},
		{"almalinux", domain.Distro{ID: "almalinux", BaseDistro: "rhel", VersionID: "9.4"}},
		{"void", domain.Distro{ID: "void", BaseDistro: "void"}},
		{"opensuse-tumbleweed", domain.Distro{ID: "opensuse-tumbleweed", BaseDistro: "opensuse", VersionID: "20240801"}},
		{"opensuse-leap", domain.Distro{ID: "opensuse-leap", BaseDistro: "opensuse", VersionID: "15.6"}},
		{"opensuse-microos", domain.Distro{ID: "opensuse-microos", BaseDistro: "opensuse", VersionID: "20240801", VariantID: "container-host"}},
		{"alpine", domain.Distro{ID: "alpine", BaseDistro: "alpine", VersionID: "3.20.2"}},
		{"nixos", domain.Distro{ID: "nixos", BaseDistro: "nixos", VersionID: "24.05"}},
		{"gentoo", domain.Distro{ID: "gentoo", BaseDistro: "gentoo", VersionID: "2.15"}},
		{"solus", domain.Distro{ID: "solus", BaseDistro: "unknown", VersionID: "4.5"}},
		{"crlf", domain.Distro{ID: "arch", BaseDistro: "arch", VariantID: "silverblue"}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			useOSRelease(t, fixture(tt.file))
			if got := DetectDistro(); got != tt.want {
				t.Errorf("DetectDistro() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestOSReleaseFiles(t *testing.T) {
	want := []string{"/etc/os-release", "/usr/lib/os-release", "/etc/lsb-release", "/etc/issue"}
	if !slices.Equal(osReleaseFiles, want) {
		t.Errorf("osReleaseFiles = %q, want %q", osReleaseFiles, want)
	}
}

func TestDetectDistroFallbacks(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	t.Run("first readable file wins", func(t *testing.T) {
		useOSRelease(t, missing, fixture("debian"), fixture("arch"))
		if got := DetectDistro(); got.ID != "debian" || got.BaseDistro != "debian" {
			t.Errorf("DetectDistro() = %#v, want debian", got)
		}
	})

	t.Run("no readable file", func(t *testing.T) {
		useOSRelease(t, missing, missing+"-too")
		if got, want := DetectDistro(), (domain.Distro{ID: "unknown", BaseDistro: "unknown"}); got != want {
			t.Errorf("DetectDistro() = %#v, want %#v", got, want)
		}
	})

	t.Run("file without an ID line", func(t *testing.T) {
		// Documented in AGENTS.md §4.6: lsb-release has no ID= line, so the
		// distro is empty and the family unknown.
		useOSRelease(t, missing, fixture("lsb-release"))
		if got, want := DetectDistro(), (domain.Distro{BaseDistro: "unknown"}); got != want {
			t.Errorf("DetectDistro() = %#v, want %#v", got, want)
		}
	})
}

func TestIsImmutableDistro(t *testing.T) {
	tests := []struct {
		file string
		want bool
	}{
		{"silverblue", true},
		{"kinoite", true},
		{"steamos", true},
		{"opensuse-microos", true},
		{"fedora", false},
		{"arch", false},
		{"manjaro", false},
		{"ubuntu", false},
		{"opensuse-tumbleweed", false},
		{"lsb-release", false},
		{"crlf", true}, // VARIANT_ID=silverblue with a CRLF line ending
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			useOSRelease(t, fixture(tt.file))
			if got := IsImmutableDistro(); got != tt.want {
				t.Errorf("IsImmutableDistro() = %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("no readable file", func(t *testing.T) {
		useOSRelease(t, filepath.Join(t.TempDir(), "missing"))
		if IsImmutableDistro() {
			t.Error("IsImmutableDistro() = true without an os-release file, want false")
		}
	})
}
