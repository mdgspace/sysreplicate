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
