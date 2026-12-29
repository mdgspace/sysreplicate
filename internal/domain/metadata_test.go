package domain

import "testing"

func TestDistroDescription(t *testing.T) {
	tests := []struct {
		distro Distro
		want   string
	}{
		{Distro{ID: "fedora", BaseDistro: "fedora", VersionID: "41", VariantID: "workstation"}, "fedora 41 workstation (fedora family)"},
		{Distro{ID: "ubuntu", BaseDistro: "debian", VersionID: "24.04"}, "ubuntu 24.04 (debian family)"},
		{Distro{ID: "manjaro", BaseDistro: "arch"}, "manjaro (arch family)"},
		{Distro{ID: "solus", BaseDistro: "unknown"}, "solus (unknown family)"},
		{Distro{BaseDistro: "unknown"}, "unknown (unknown family)"},
		{Distro{}, "unknown (unknown family)"},
	}
	for _, tt := range tests {
		if got := tt.distro.Description(); got != tt.want {
			t.Errorf("%#v.Description() = %q, want %q", tt.distro, got, tt.want)
		}
	}
}
