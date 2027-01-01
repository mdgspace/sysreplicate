package backup

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// expand ~ to home dir
func expandHome(path string) string {
	if strings.HasPrefix(path, "~") {
		home, err := os.UserHomeDir()
		if err == nil {
			if len(path) == 1 {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// isReadable reports whether the file at path can be opened for reading.
func isReadable(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

// ScanDotfiles returns the dotfiles to back up, with shell history and
// ~/.npmrc only if includeSensitive is set. Files that can't be read are left out.
func ScanDotfiles(includeSensitive bool) ([]domain.Dotfile, error) {
	var results []domain.Dotfile
	home, _ := os.UserHomeDir()

	paths := domain.DotfilePaths
	if includeSensitive {
		paths = slices.Concat(domain.DotfilePaths, domain.SensitiveDotfilePaths)
	}
	for _, raw := range paths {
		full := expandHome(raw)

		info, err := os.Stat(full)
		if err != nil {
			continue
		}

		realPath, _ := filepath.Rel(home, full)
		entry := domain.Dotfile{
			Path:     full,
			RealPath: realPath,
			IsDir:    info.IsDir(),
			Mode:     info.Mode(),
		}

		if !info.IsDir() && !isReadable(full) {
			continue
		}

		results = append(results, entry)
	}

	return results, nil
}
