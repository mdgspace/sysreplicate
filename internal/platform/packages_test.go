package platform

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// readFixture returns a file from testdata/packages.
func readFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "packages", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParseSnapList(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   []string
	}{
		{
			name:   "snaps",
			output: readFixture(t, "snap-list"),
			want:   []string{"bare", "code", "core22", "firefox", "gtk-common-themes", "snapd"},
		},
		{name: "header only", output: "Name  Version  Rev  Tracking  Publisher  Notes\n"},
		{name: "nothing on stdout", output: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseSnapList(tt.output); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseSnapList() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOnlyWarnings(t *testing.T) {
	tests := []struct {
		stderr string
		want   bool
	}{
		{"", true},
		{"warning: database file for 'core' does not exist (use '-Sy' to download)\n\n", true},
		{"warning: something odd\nerror: failed to initialize alpm library\n", false},
		{"Fehler: Initialisierung der alpm-Bibliothek fehlgeschlagen\n", false},
	}
	for _, tt := range tests {
		if got := onlyWarnings(tt.stderr); got != tt.want {
			t.Errorf("onlyWarnings(%q) = %v, want %v", tt.stderr, got, tt.want)
		}
	}
}

func TestParseXbpsPackages(t *testing.T) {
	got := parseXbpsPackages(readFixture(t, "xbps-query-m") + "no-version-here\nplain\n")
	want := []string{
		"base-files", "coreutils", "dash", "gawk", "grep", "run-parts", "sed", "tmux", "vim", "xbps",
		"no-version", "plain",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseXbpsPackages() =\n%q\nwant\n%q", got, want)
	}
}

func TestNixPackageName(t *testing.T) {
	tests := map[string]string{
		"bash-interactive-5.3p20":    "bash-interactive",
		"iana-etc-20251215":          "iana-etc",
		"openssh-10.6p2":             "openssh",
		"python3.12-requests-2.31.0": "python3.12-requests",
		"perl5.38.2-Moose-2.2206":    "perl5.38.2-Moose",
		"nix-0.12pre12876":           "nix",
		"hello":                      "hello",
		"font-awesome":               "font-awesome",
		"trailing-":                  "trailing-",
		"name-_odd":                  "name",
	}
	for name, want := range tests {
		if got := nixPackageName(name); got != want {
			t.Errorf("nixPackageName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParseApkWorld(t *testing.T) {
	extra := "!banned bar@testing baz=1.2-r0 qux~1.2 so:libc.musl-x86_64.so.1 =1.0\n"
	got := parseApkWorld(readFixture(t, "apk-world") + extra)
	want := []string{
		"alpine-baselayout", "alpine-keys", "alpine-release", "apk-tools", "busybox", "curl", "musl-utils", "tmux", "vim",
		"bar", "baz", "qux", "so:libc.musl-x86_64.so.1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseApkWorld() =\n%q\nwant\n%q", got, want)
	}
}
