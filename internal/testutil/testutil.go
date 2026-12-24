// Package testutil holds small helpers shared by SysReplicate's tests.
//
// It exists so tests stay hermetic: FakeHome and WorkDir keep reads and writes
// inside temporary folders, Umask fixes the modes of created files, and
// FakePATH replaces PATH with a folder holding only fake commands plus links to
// the real tools a test needs. ReadTarGz and WriteTarGz read and craft the
// archives the tool produces.
//
// Only test code imports this package.
package testutil

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// FakeHome points $HOME at a new empty temporary folder and returns its path.
// The previous value comes back when the test ends.
func FakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}

// WorkDir makes a new empty temporary folder the current directory and returns
// its path, so files written to the relative dist/ folder stay in it.
func WorkDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	return dir
}

// Umask sets the process umask for one test, so the modes of files the code
// creates don't depend on the user's shell settings. Tests that call it must
// not run in parallel.
func Umask(t *testing.T, mask int) {
	t.Helper()
	old := syscall.Umask(mask)
	t.Cleanup(func() { syscall.Umask(old) })
}

// FakePATH sets PATH to a new folder holding only:
//   - an executable shell script for each entry in fakes (command name to script
//     body; the body should start with "#!/bin/sh"), and
//   - a symlink to each real tool in realTools, looked up in the current PATH.
//
// Host commands that aren't listed can't leak into the test. The test fails if
// a real tool is missing or a name is both faked and real. Returns the folder.
func FakePATH(t *testing.T, fakes map[string]string, realTools ...string) string {
	t.Helper()
	binDir := t.TempDir()

	for name, script := range fakes {
		WriteFile(t, filepath.Join(binDir, name), script, 0o755)
	}

	for _, tool := range realTools {
		if _, faked := fakes[tool]; faked {
			t.Fatalf("%q is both a fake and a real tool", tool)
		}
		realPath, err := exec.LookPath(tool)
		if err != nil {
			t.Fatalf("real tool %q not found in PATH: %v", tool, err)
		}
		if err := os.Symlink(realPath, filepath.Join(binDir, tool)); err != nil {
			t.Fatalf("linking %s: %v", tool, err)
		}
	}

	t.Setenv("PATH", binDir)
	return binDir
}

// LookPath finds a real tool in the current PATH, failing the test if it is
// missing. Call it before FakePATH replaces PATH.
func LookPath(t *testing.T, tool string) string {
	t.Helper()
	path, err := exec.LookPath(tool)
	if err != nil {
		t.Fatalf("real tool %q not found in PATH: %v", tool, err)
	}
	return path
}

// WriteFile writes content to path with exactly the given mode, creating
// missing parent folders. It fails the test on any error.
func WriteFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("creating parent of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	// WriteFile applies the umask; set the mode explicitly so tests don't depend on it.
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("setting mode of %s: %v", path, err)
	}
}

// FullDiskPath returns a symlink to /dev/full, where every write fails with ENOSPC.
func FullDiskPath(t *testing.T, name string) string {
	t.Helper()
	full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
	if err != nil {
		t.Skipf("/dev/full is not available: %v", err)
	}
	_ = full.Close()
	path := filepath.Join(t.TempDir(), name)
	if err := os.Symlink("/dev/full", path); err != nil {
		t.Fatalf("linking %s to /dev/full: %v", path, err)
	}
	return path
}

// ReadFile returns the content of path and fails the test if it can't be read.
func ReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(data)
}

// TarEntry is one entry of a .tar.gz archive.
type TarEntry struct {
	Name     string
	Mode     int64
	Body     string
	Typeflag byte // zero means a regular file; for a link, Body is its target
}

// ReadTarGz returns the entries of the .tar.gz archive at path, in archive order.
func ReadTarGz(t *testing.T, path string) []TarEntry {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("opening %s: %v", path, err)
	}
	defer func() { _ = file.Close() }()

	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatalf("reading gzip header of %s: %v", path, err)
	}
	defer func() { _ = gz.Close() }()

	var entries []TarEntry
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("reading tar entry in %s: %v", path, err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("reading %s in %s: %v", hdr.Name, path, err)
		}
		entries = append(entries, TarEntry{Name: hdr.Name, Mode: hdr.Mode, Body: string(body)})
	}
	return entries
}

// TarEntryMap returns the entries of the .tar.gz archive at path keyed by name.
// It fails the test if a name appears twice.
func TarEntryMap(t *testing.T, path string) map[string]TarEntry {
	t.Helper()
	byName := make(map[string]TarEntry)
	for _, entry := range ReadTarGz(t, path) {
		if _, seen := byName[entry.Name]; seen {
			t.Fatalf("%s holds %q twice", path, entry.Name)
		}
		byName[entry.Name] = entry
	}
	return byName
}

// WriteTarGz writes entries, in order, into a new .tar.gz archive at path.
// Tests use it to craft archives.
func WriteTarGz(t *testing.T, path string, entries []TarEntry) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	for _, entry := range entries {
		hdr := &tar.Header{
			Name:     entry.Name,
			Mode:     entry.Mode,
			Size:     int64(len(entry.Body)),
			Typeflag: tar.TypeReg,
		}
		if entry.Typeflag != 0 {
			hdr.Typeflag = entry.Typeflag
			hdr.Size = 0
			hdr.Linkname = entry.Body
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("writing tar header for %s: %v", entry.Name, err)
		}
		if entry.Typeflag != 0 {
			continue
		}
		if _, err := tw.Write([]byte(entry.Body)); err != nil {
			t.Fatalf("writing tar body for %s: %v", entry.Name, err)
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("closing tar writer: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("closing gzip writer: %v", err)
	}
	WriteFile(t, path, buf.String(), 0o600)
}
