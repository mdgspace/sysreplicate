package backup

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// any saved keylcoation
type KeyLocation struct {
	Path string

	Type string // "ssh", "gpg", "custom" strongs can be stored

	Files []string

	IsDirectory bool
}

// searches for keys in standard locations
func searchStandardLocations() ([]KeyLocation, error) {
	var locations []KeyLocation
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}

	for _, location := range domain.StandardKeyLocations {
		// replace ~operator with actual home directory
		fullPath := strings.Replace(location, "~", homeDir, 1)

		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			continue // skip on dir invalid
		}

		keyType := determineKeyType(fullPath)
		files := discoverKeyFiles(fullPath)
		if len(files) > 0 {
			locations = append(locations, KeyLocation{

				Path:        fullPath,
				Type:        keyType,
				Files:       files,
				IsDirectory: true,
			})
		}
	}

	return locations, nil
}

// determineKeyType identifies the type of keys based on directory path
func determineKeyType(path string) string {
	if strings.Contains(path, ".ssh") {
		return "ssh"
	}
	if strings.Contains(path, ".gnupg") {
		return "gpg"
	}
	return "custom"
}

// discoverKeyFiles returns every file under dirPath that belongs in the backup.
// Symlinked folders are followed only after the real folders, so a file is
// recorded under its real path whenever it has one.
func discoverKeyFiles(dirPath string) []string {
	var keyFiles []string
	seen := make(map[string]bool)
	pending := []string{dirPath}
	for len(pending) > 0 {
		dir := pending[0]
		pending = pending[1:]
		pending = append(pending, collectKeyFiles(dir, seen, &keyFiles)...)
	}
	return keyFiles
}

// collectKeyFiles adds the regular files under dir to keyFiles and returns the
// symlinked folders it found. seen holds the real folders already visited, so a
// link loop ends.
func collectKeyFiles(dir string, seen map[string]bool, keyFiles *[]string) []string {
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		log.Printf("Warning: skipping %s: %v", dir, err)
		return nil
	}
	if seen[realDir] {
		return nil
	}
	seen[realDir] = true

	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Printf("Warning: skipping %s: %v", dir, err)
		return nil
	}
	var links []string
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		switch {
		case info.IsDir() && entry.Type()&os.ModeSymlink != 0:
			links = append(links, path)
		case info.IsDir():
			links = append(links, collectKeyFiles(path, seen, keyFiles)...)
		case info.Mode().IsRegular() && !isRuntimeFile(entry.Name()):
			*keyFiles = append(*keyFiles, path)
		}
	}
	return links
}

// isRuntimeFile reports whether name is a lock file or GnuPG's random_seed, which are never restored.
func isRuntimeFile(name string) bool {
	return name == "random_seed" || strings.HasSuffix(name, ".lock") || strings.HasPrefix(name, ".#lk")
}
