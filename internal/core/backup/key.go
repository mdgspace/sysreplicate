package backup

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mdgspace/sysreplicate/internal/core/generator"
	"github.com/mdgspace/sysreplicate/internal/domain"
)

// backup and restore operations
type BackupManager struct {
	config *EncryptionConfig
}

func NewBackupManager() *BackupManager {
	return &BackupManager{}
}

// create a complete backup of keys (no password required)
func (bm *BackupManager) CreateBackup(customPaths []string, passphrase string) error {
	fmt.Println("Starting key backup process...")

	keyParams, err := NewKeyDerivationParams()
	if err != nil {
		return fmt.Errorf("failed to generate key derivation params: %w", err)
	}

	bm.config = &EncryptionConfig{
		Key: DeriveKey(passphrase, keyParams),
	}

	fmt.Println("searching standard key locations...")
	standardLocations, err := searchStandardLocations()
	if err != nil {
		return fmt.Errorf("failed to search standard locations: %w", err)
	}

	customLocations := processCustomPaths(customPaths)

	allLocations := append(standardLocations, customLocations...)
	if len(allLocations) == 0 {
		fmt.Println("No key locations found to backup.")
		return nil
	}

	backupData := &domain.BackupData{
		Timestamp:           time.Now(),
		SystemInfo:          bm.getSystemInfo(),
		KeyDerivationParams: keyParams,
	}

	fmt.Println("Encrypting keys...")
	backupData.EncryptedKeys = encryptKeyFiles(allLocations, bm.config)

	fmt.Println("Creating backup tarball...")
	tarballPath := fmt.Sprintf("dist/key-backup-%s.tar.gz",
		time.Now().Format("2006-01-02-15-04-05"))
	if err := os.MkdirAll(filepath.Dir(tarballPath), 0750); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}
	err = generator.CreateBackupTarball(backupData, tarballPath)
	if err != nil {
		return fmt.Errorf("failed to create tarball: %w", err)
	}

	fmt.Printf("Backup completed successfully: %s\n", tarballPath)
	fmt.Printf("Backed up %d key files\n", len(backupData.EncryptedKeys))
	return nil
}

// maxKeyFileSize keeps a mistyped folder, such as all of ~/.config, from filling memory.
const maxKeyFileSize = 64 << 20

// encryptKeyFiles encrypts every file in locations, keyed by its path so each file is stored once.
func encryptKeyFiles(locations []KeyLocation, config *EncryptionConfig) map[string]domain.EncryptedKey {
	keys := make(map[string]domain.EncryptedKey)
	for _, location := range locations {
		fmt.Printf("  %s keys found:\n", location.Type)
		for _, path := range location.Files {
			if _, done := keys[path]; done {
				continue
			}
			info, err := os.Stat(path)
			if err != nil {
				fmt.Printf("    Warning: Skipping %s: %v\n", path, err)
				continue
			}
			if !info.Mode().IsRegular() {
				fmt.Printf("    Warning: Skipping %s: not a regular file\n", path)
				continue
			}
			if info.Size() > maxKeyFileSize {
				fmt.Printf("    Warning: Skipping %s: larger than %d MiB\n", path, maxKeyFileSize>>20)
				continue
			}
			encryptedData, err := EncryptFile(path, config)
			if err != nil {
				fmt.Printf("    Warning: Failed to encrypt %s: %v\n", path, err)
				continue
			}
			fmt.Printf("    - %s\n", path)
			keys[path] = domain.EncryptedKey{
				OriginalPath:  path,
				KeyType:       location.Type,
				EncryptedData: encryptedData,
				Permissions:   uint32(info.Mode().Perm()),
			}
		}
	}
	return keys
}

// processCustomPaths turns the paths typed at the prompt into key locations.
func processCustomPaths(customPaths []string) []KeyLocation {
	var locations []KeyLocation
	for _, path := range customPaths {
		if path == "" {
			continue
		}

		// Expand home directory
		if strings.HasPrefix(path, "~/") {
			homeDir, err := os.UserHomeDir()
			if err != nil {
				fmt.Printf("Warning: Skipping %s: %v\n", path, err)
				continue
			}
			path = filepath.Join(homeDir, path[2:])
		}
		absPath, err := filepath.Abs(path)
		if err != nil {
			fmt.Printf("Warning: Skipping %s: %v\n", path, err)
			continue
		}
		path = absPath

		fileInfo, err := os.Stat(path)
		if err != nil {
			fmt.Printf("Warning: Custom path %s does not exist\n", path)
			continue
		}

		if fileInfo.IsDir() {
			files := discoverKeyFiles(path)
			if len(files) > 0 {
				locations = append(locations, KeyLocation{
					Path:        path,
					Type:        "custom",
					Files:       files,
					IsDirectory: true,
				})
			}
		} else {
			locations = append(locations, KeyLocation{
				Path:        path,
				Type:        "custom",
				Files:       []string{path},
				IsDirectory: false,
			})
		}
	}
	return locations
}

// collect basic system information
func (bm *BackupManager) getSystemInfo() domain.SystemInfo {
	hostname, _ := os.Hostname()
	username := os.Getenv("USER")
	if username == "" {
		username = os.Getenv("USERNAME")
	}
	return domain.SystemInfo{
		Hostname: hostname,
		Username: username,
		OS:       "linux",
	}
}

// custom key path prompt to the userss
func GetCustomPaths() []string {
	var paths []string
	scanner := bufio.NewScanner(os.Stdin)
	fmt.Println("\nEnter additional key locations (one per line, empty line to finish):")
	fmt.Println("Examples: ~/mykeys/, /opt/certificates/, ~/.config/app/keys")
	fmt.Println("~/.ssh and ~/.gnupg are always backed up. A folder you type is backed up with everything in it,")
	fmt.Println("so type key folders, not your whole home or ~/.config.")
	fmt.Println("Credentials in ~/.config, such as ~/.config/gcloud or ~/.config/sops/age, are only backed up if you add them here.")

	for {
		fmt.Print("Path: ")
		if !scanner.Scan() {
			break
		}

		path := strings.TrimSpace(scanner.Text())
		if path == "" {
			break
		}
		paths = append(paths, path)
	}
	return paths
}
