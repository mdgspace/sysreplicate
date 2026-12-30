package generator

import (
	"encoding/json"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// GenerateMetadata creates a well-structured JSON object for the distro and packages.
func GenerateMetadata(distro domain.Distro, packages map[string][]string) ([]byte, error) {
	output := struct {
		OS string `json:"os"`
		domain.Distro
		Packages map[string][]string `json:"packages"`
	}{
		OS:       "linux",
		Distro:   distro,
		Packages: packages,
	}
	return json.MarshalIndent(output, "", "  ")
}
