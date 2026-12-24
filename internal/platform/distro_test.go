package platform

import (
	"maps"
	"path/filepath"
	"testing"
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
		file       string
		wantDistro string
		wantBase   string
	}{
		{"arch", "arch", "arch"},
		{"manjaro", "manjaro", "arch"},
		{"endeavouros", "endeavouros", "arch"},
		{"steamos", "steamos", "arch"},
		{"debian", "debian", "debian"},
		{"ubuntu", "ubuntu", "debian"},
		{"linuxmint", "linuxmint", "debian"},
		{"pop", "pop", "debian"},
		{"zorin", "zorin", "debian"},
		{"fedora", "fedora", "fedora"},
		{"silverblue", "fedora", "fedora"},
		{"kinoite", "fedora", "fedora"},
		{"rhel", "rhel", "rhel"},
		{"centos", "centos", "rhel"},
		{"rocky", "rocky", "rhel"},
		{"almalinux", "almalinux", "rhel"},
		{"void", "void", "void"},
		{"opensuse-tumbleweed", "opensuse-tumbleweed", "opensuse"},
		{"opensuse-leap", "opensuse-leap", "opensuse"},
		{"opensuse-microos", "opensuse-microos", "opensuse"},
		{"alpine", "alpine", "alpine"},
		{"nixos", "nixos", "nixos"},
		{"gentoo", "gentoo", "gentoo"},
		{"solus", "solus", "unknown"},
		{"crlf", "arch", "arch"},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			useOSRelease(t, fixture(tt.file))
			distro, base := DetectDistro()
			if distro != tt.wantDistro || base != tt.wantBase {
				t.Errorf("DetectDistro() = (%q, %q), want (%q, %q)", distro, base, tt.wantDistro, tt.wantBase)
			}
		})
	}
}

func TestDetectDistroFallbacks(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	t.Run("first readable file wins", func(t *testing.T) {
		useOSRelease(t, missing, fixture("debian"), fixture("arch"))
		distro, base := DetectDistro()
		if distro != "debian" || base != "debian" {
			t.Errorf("DetectDistro() = (%q, %q), want (debian, debian)", distro, base)
		}
	})

	t.Run("no readable file", func(t *testing.T) {
		useOSRelease(t, missing, missing+"-too")
		distro, base := DetectDistro()
		if distro != "unknown" || base != "unknown" {
			t.Errorf("DetectDistro() = (%q, %q), want (unknown, unknown)", distro, base)
		}
	})

	t.Run("file without an ID line", func(t *testing.T) {
		// Documented in AGENTS.md §4.6: lsb-release has no ID= line, so the
		// distro is empty and the family unknown.
		useOSRelease(t, missing, fixture("lsb-release"))
		distro, base := DetectDistro()
		if distro != "" || base != "unknown" {
			t.Errorf("DetectDistro() = (%q, %q), want (\"\", unknown)", distro, base)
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
