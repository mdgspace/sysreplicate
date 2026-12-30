package domain

import (
	"fmt"
	"os"
	"strings"
	"time"
)

type SystemInfo struct {
	Hostname string `json:"hostname"`
	Username string `json:"username"`
	OS       string `json:"os"`
}

// Distro is what os-release says about a system. BaseDistro is the family
// whose package manager it uses, such as "debian" for Ubuntu. ID and BaseDistro
// keep the JSON names archives have always used.
type Distro struct {
	ID         string `json:"distro"`
	BaseDistro string `json:"base_distro"`
	VersionID  string `json:"distro_version_id,omitempty"`
	VariantID  string `json:"distro_variant_id,omitempty"`
}

// Description describes d for messages, such as "fedora 41 workstation
// (fedora family)". It isn't String, which embedding would promote onto
// structs that hold a Distro and hide their other fields when printed.
func (d Distro) Description() string {
	var name []string
	for _, part := range []string{d.ID, d.VersionID, d.VariantID} {
		if part != "" {
			name = append(name, part)
		}
	}
	if len(name) == 0 {
		name = []string{"unknown"}
	}
	family := d.BaseDistro
	if family == "" {
		family = "unknown"
	}
	return fmt.Sprintf("%s (%s family)", strings.Join(name, " "), family)
}

type KeyDerivationParams struct {
	Salt       []byte `json:"salt"`
	TimeCost   uint32 `json:"time_cost"`
	MemoryCost uint32 `json:"memory_cost"`
	Threads    uint8  `json:"threads"`
}

type BackupData struct {
	Timestamp           time.Time               `json:"timestamp"`
	SystemInfo          SystemInfo              `json:"system_info"`
	EncryptedKeys       map[string]EncryptedKey `json:"encrypted_keys"`
	KeyDerivationParams *KeyDerivationParams    `json:"key_derivation_params,omitempty"`
}

type EncryptedKey struct {
	OriginalPath  string `json:"original_path"`
	KeyType       string `json:"key_type"`
	EncryptedData string `json:"encrypted_data"`
	Permissions   uint32 `json:"permissions"`
}

type Dotfile struct {
	Path     string      `json:"path"`
	RealPath string      `json:"real_path"`
	IsDir    bool        `json:"is_dir"`
	IsBinary bool        `json:"is_binary"`
	Mode     os.FileMode `json:"mode"`
	Content  string      `json:"content"` // ignore for the binary files
}

type BackupMetadata struct {
	Timestamp time.Time `json:"timestamp"`
	Hostname  string    `json:"hostname"`
	Files     []Dotfile `json:"files"`
}
