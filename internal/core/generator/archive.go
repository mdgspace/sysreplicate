package generator

import (
	"archive/tar"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"

	"github.com/mdgspace/sysreplicate/internal/domain"
)

// WriteTarGz writes a .tar.gz archive at path and removes it if any step fails.
func WriteTarGz(path string, write func(*tar.Writer) error) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)

	writeErr := write(tarWriter)
	// Every writer is closed, in order; the first error wins.
	err = cmp.Or(writeErr, tarWriter.Close(), gzipWriter.Close(), file.Close())
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

// AddFileToTar adds the regular file at path to the archive under name.
func AddFileToTar(tarWriter *tar.Writer, path, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	// Reading the whole file first keeps the header size right even if the file changes meanwhile.
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	header, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	header.Name = name
	header.Size = int64(len(data))
	if err := tarWriter.WriteHeader(header); err != nil {
		return err
	}
	_, err = tarWriter.Write(data)
	return err
}

// create a compressed tarball with the backup data
func CreateBackupTarball(backupData *domain.BackupData, tarballPath string) error {
	jsonData, err := json.MarshalIndent(backupData, "", "  ")
	if err != nil {
		return err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(jsonData))

	return WriteTarGz(tarballPath, func(tarWriter *tar.Writer) error {
		hashEntry := &tar.Header{
			Name: "integrity.hash",
			Mode: 0644,
			Size: int64(len(hash)),
		}
		if err := tarWriter.WriteHeader(hashEntry); err != nil {
			return err
		}
		if _, err := tarWriter.Write([]byte(hash)); err != nil {
			return err
		}

		header := &tar.Header{
			Name: "backup.json",
			Mode: 0644,
			Size: int64(len(jsonData)),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return err
		}
		_, err := tarWriter.Write(jsonData)
		return err
	})
}

func CreateDotfilesBackupTarball(meta *domain.BackupMetadata, tarballPath string) error {
	jsonData, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal metadata: %w", err)
	}

	return WriteTarGz(tarballPath, func(tarWriter *tar.Writer) error {
		header := &tar.Header{
			Name: "backup.json",
			Mode: 0644,
			Size: int64(len(jsonData)),
		}
		if err := tarWriter.WriteHeader(header); err != nil {
			return fmt.Errorf("failed to write header for metadata: %w", err)
		}
		if _, err := tarWriter.Write(jsonData); err != nil {
			return fmt.Errorf("failed to write metadata to tar: %w", err)
		}

		for _, f := range meta.Files {
			if f.IsDir {
				continue
			}
			// Unreadable files are skipped.
			_ = AddFileToTar(tarWriter, f.Path, f.RealPath)
		}
		return nil
	})
}
