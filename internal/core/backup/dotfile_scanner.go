package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// maxDotfileSize leaves out big files, which are data or caches rather than settings.
const maxDotfileSize = 16 << 20

var (
	errLinkInFolder = errors.New("links inside folders aren't backed up")
	errCredentials  = errors.New("it holds credentials; add it as an extra key location to back it up encrypted")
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

// dotfileScan collects the files one ScanDotfiles call finds, and what it had to leave out.
type dotfileScan struct {
	home             string
	includeSensitive bool
	keyPaths         []string
	files            []domain.Dotfile
	problems         []error
}

// ScanDotfiles returns the dotfiles to back up: the listed files, and the files
// inside listed folders such as ~/.config, apart from the excluded ones. Shell
// history and ~/.npmrc are included only if includeSensitive is set. keyPaths
// are files the backup already holds as encrypted keys; they are left out. The
// error names each file or folder that was left out for another reason.
func ScanDotfiles(includeSensitive bool, keyPaths []string) ([]domain.Dotfile, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("finding your home folder: %w", err)
	}
	scan := &dotfileScan{home: home, includeSensitive: includeSensitive, keyPaths: keyPaths}

	paths := domain.DotfilePaths
	if includeSensitive {
		paths = slices.Concat(domain.DotfilePaths, domain.SensitiveDotfilePaths)
	}
	for _, raw := range paths {
		path := expandHome(raw)
		info, err := os.Stat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// Not everyone has every file.
		case err != nil:
			scan.skip(path, err)
		case info.IsDir():
			scan.walk(path)
		default:
			scan.add(path, info)
		}
	}
	return scan.files, errors.Join(scan.problems...)
}

// walk adds the files under dir. Excluded names and paths, links, and anything
// that isn't a file or folder, such as a socket, are left out.
func (s *dotfileScan) walk(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		s.skip(dir, err)
		return
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		switch {
		case s.excluded(path, entry):
			continue
		case isCredential(s.relative(path), entry.Name()):
			// Part of it was added as an extra key location, so it's already in the archive, encrypted.
			if !s.holdsKeys(path) {
				s.skip(path, errCredentials)
			}
		case entry.Type()&fs.ModeSymlink != 0:
			s.skip(path, errLinkInFolder)
		case entry.IsDir():
			s.walk(path)
		default:
			info, err := entry.Info()
			if err != nil {
				s.skip(path, err)
				continue
			}
			s.add(path, info)
		}
	}
}

// excluded reports whether path is left out without a warning: see
// domain.DotfileExcludedNames and domain.DotfileExcludedPaths, Chromium-family
// browsers, empty lock files, and files the backup holds as keys. Names that
// look like shell history or npm settings are left out unless the user chose them.
func (s *dotfileScan) excluded(path string, entry fs.DirEntry) bool {
	name := entry.Name()
	switch {
	case slices.Contains(domain.DotfileExcludedNames, name), strings.HasSuffix(name, ".log"):
		return true
	case slices.Contains(domain.DotfileExcludedPaths, s.relative(path)), slices.Contains(s.keyPaths, path):
		return true
	case entry.IsDir() && isChromiumBrowser(path), isRuntimeLock(entry):
		return true
	}
	return !s.includeSensitive && isSensitiveName(name)
}

// isSensitiveName reports whether a file name looks like shell history or npm settings.
func isSensitiveName(name string) bool {
	return strings.HasSuffix(name, "_history") || name == "history" || name == ".history" ||
		name == ".zhistory" || name == ".histfile" || name == "npmrc" || name == ".npmrc"
}

// isCredential reports whether the file or folder at the home-relative path rel
// holds credentials: see domain.DotfileCredentialPaths, plus private key files.
func isCredential(rel, name string) bool {
	lower := strings.ToLower(name)
	return slices.Contains(domain.DotfileCredentialPaths, rel) ||
		strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, "key.pem")
}

// isChromiumBrowser reports whether dir is a Chromium-family browser's folder,
// which holds a Local State file and a Default profile. Electron apps have no Default.
func isChromiumBrowser(dir string) bool {
	_, stateErr := os.Lstat(filepath.Join(dir, "Local State"))
	profile, profileErr := os.Lstat(filepath.Join(dir, "Default"))
	return stateErr == nil && profileErr == nil && profile.IsDir()
}

// isRuntimeLock reports whether entry is a lock file an app holds while it
// runs: named lock, LOCK or *.lock, and empty or a link. Lock files with
// contents, such as flake.lock, pin versions and are kept.
func isRuntimeLock(entry fs.DirEntry) bool {
	name := entry.Name()
	if name != "lock" && name != "LOCK" && !strings.HasSuffix(name, ".lock") {
		return false
	}
	if entry.Type()&fs.ModeSymlink != 0 {
		return true
	}
	info, err := entry.Info()
	return err == nil && info.Mode().IsRegular() && info.Size() == 0
}

// holdsKeys reports whether the folder dir has files the backup holds as keys.
func (s *dotfileScan) holdsKeys(dir string) bool {
	prefix := dir + string(filepath.Separator)
	return slices.ContainsFunc(s.keyPaths, func(keyPath string) bool { return strings.HasPrefix(keyPath, prefix) })
}

// add records the file at path, if it is a regular file that isn't too big and can be read.
func (s *dotfileScan) add(path string, info fs.FileInfo) {
	if !info.Mode().IsRegular() {
		return
	}
	if info.Size() > maxDotfileSize {
		s.skip(path, fmt.Errorf("larger than %d MiB", maxDotfileSize>>20))
		return
	}
	file, err := os.Open(path)
	if err != nil {
		s.skip(path, err)
		return
	}
	_ = file.Close()
	s.files = append(s.files, domain.Dotfile{Path: path, RealPath: s.relative(path), Mode: info.Mode(), Size: info.Size()})
}

// skip records that path was left out, and why. A file that disappeared
// during the scan isn't worth a warning.
func (s *dotfileScan) skip(path string, reason error) {
	if errors.Is(reason, fs.ErrNotExist) {
		return
	}
	// The path is already in the message.
	var pathErr *fs.PathError
	if errors.As(reason, &pathErr) {
		reason = pathErr.Err
	}
	s.problems = append(s.problems, fmt.Errorf("skipped ~/%s: %w", s.relative(path), reason))
}

// relative returns path relative to the home folder.
func (s *dotfileScan) relative(path string) string {
	rel, err := filepath.Rel(s.home, path)
	if err != nil {
		return path
	}
	return rel
}
