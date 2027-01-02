package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mdgspace/sysreplicate/internal/core/generator"
	"github.com/mdgspace/sysreplicate/internal/domain"
)

type RestoreManager struct {
	backupData *UnifiedBackupData
	warnings   int
}

type decryptedKey struct {
	path string
	mode os.FileMode
	data []byte
}

func NewRestoreManager() *RestoreManager {
	return &RestoreManager{}
}

// RestoreFromBackup checks the archive, and the passphrase when the backup holds keys, before it writes anything.
// target is the system being restored on; the install script is built for its family.
func (rm *RestoreManager) RestoreFromBackup(tarballPath string, passphrase string, target domain.Distro) error {
	fmt.Printf("Starting system restore from: %s\n", tarballPath)

	err := rm.extractBackupData(tarballPath)
	if err != nil {
		return fmt.Errorf("failed to extract backup data: %w", err)
	}

	fmt.Printf("Backup created on: %s\n", rm.backupData.Timestamp.Format("2006-01-09 15:04:05"))
	source := rm.backupData.Distro
	fmt.Printf("Original system: %s@%s, %s\n",
		rm.backupData.SystemInfo.Username,
		rm.backupData.SystemInfo.Hostname,
		source.Description())
	fmt.Printf("This system: %s\n", target.Description())

	fmt.Println("Restoring SSH/GPG keys...")
	keys, err := rm.decryptKeys(passphrase)
	if err != nil {
		return err
	}
	keysRestored := rm.writeKeys(keys)
	fmt.Println()

	fmt.Println("Restoring dotfiles...")
	dotfilesRestored, err := rm.restoreDotfiles(tarballPath)
	if err != nil {
		rm.warnf("Dotfile restoration failed: %v", err)
	}
	fmt.Println()

	fmt.Println("Generating package installation script...")
	rm.warnAboutTarget(target)
	if err := rm.generateInstallScript(target); err != nil {
		rm.warnf("Package script generation failed: %v", err)
	}
	fmt.Println()

	if rm.warnings > 0 {
		fmt.Printf("System restore finished with %d warning(s); see the messages above.\n", rm.warnings)
	} else {
		fmt.Println("System restore completed successfully!")
	}
	fmt.Println()
	fmt.Printf("Restore Summary:\n")
	fmt.Printf("  Keys restored: %d of %d\n", keysRestored, len(rm.backupData.EncryptedKeys))
	fmt.Printf("  Dotfiles restored: %d\n", dotfilesRestored)
	fmt.Printf("  Package categories: %d\n", len(rm.backupData.Packages))

	if rm.backupData.Automation != nil {
		automationCount := len(rm.backupData.Automation.SystemDServices) + len(rm.backupData.Automation.SystemDTimers) +
			len(rm.backupData.Automation.UserCronjobs) + len(rm.backupData.Automation.SystemCronjobs)
		if automationCount > 0 {
			fmt.Printf("  Automation files: %d (%d services, %d timers, %d user cronjobs, %d system cronjobs)\n",
				automationCount, len(rm.backupData.Automation.SystemDServices), len(rm.backupData.Automation.SystemDTimers),
				len(rm.backupData.Automation.UserCronjobs), len(rm.backupData.Automation.SystemCronjobs))
		}
	}

	fmt.Println()
	fmt.Println("Note: Run the generated install script to restore packages and automation:")
	fmt.Println("  chmod +x dist/restored_packages_install.sh")
	fmt.Println("  ./dist/restored_packages_install.sh")

	return nil
}

func (rm *RestoreManager) warnf(format string, args ...any) {
	rm.warnings++
	fmt.Printf("Warning: "+format+"\n", args...)
}

// extractBackupData parses the backup JSON and rejects the archive if any entry is unsafe.
func (rm *RestoreManager) extractBackupData(tarballPath string) error {
	file, err := os.Open(tarballPath)
	if err != nil {
		return fmt.Errorf("failed to open tarball: %w", err)
	}
	defer func() { _ = file.Close() }()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("failed to create gzip reader: %w", err)
	}
	defer func() { _ = gzipReader.Close() }()

	tarReader := tar.NewReader(gzipReader)

	var (
		jsonData []byte
		hashStr  string
	)

	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read tar entry: %w", err)
		}
		if err := checkEntry(header); err != nil {
			return err
		}

		switch header.Name {
		case "integrity.hash":
			data, err := io.ReadAll(tarReader)
			if err != nil {
				return fmt.Errorf("failed to read integrity.hash: %w", err)
			}
			hashStr = string(data)
		case "unified_backup.json":
			data, err := io.ReadAll(tarReader)
			if err != nil {
				return fmt.Errorf("failed to read backup data: %w", err)
			}
			jsonData = data
		}
	}

	if jsonData == nil {
		return fmt.Errorf("backup data not found in tarball")
	}

	if hashStr != "" && !VerifyHash(jsonData, hashStr) {
		return fmt.Errorf("integrity check failed: backup data may be corrupted or tampered")
	}

	rm.backupData = &UnifiedBackupData{}
	if err := json.Unmarshal(jsonData, rm.backupData); err != nil {
		return fmt.Errorf("failed to parse backup data: %w", err)
	}

	return nil
}

// checkEntry rejects a dotfile entry that would be written outside $HOME.
func checkEntry(header *tar.Header) error {
	relativePath, isDotfile := strings.CutPrefix(header.Name, "dotfiles/")
	if isDotfile && header.Typeflag == tar.TypeReg && !filepath.IsLocal(relativePath) {
		return fmt.Errorf("unsafe archive entry %q: it points outside your home folder", header.Name)
	}
	return nil
}

// decryptKeys decrypts every key in memory, so a wrong passphrase stops the restore early.
func (rm *RestoreManager) decryptKeys(passphrase string) ([]decryptedKey, error) {
	encryptedKeys := rm.backupData.EncryptedKeys
	if len(encryptedKeys) == 0 {
		return nil, nil
	}
	if rm.backupData.KeyDerivationParams == nil {
		rm.warnf("This backup was made by an older version, so its %d key(s) can't be decrypted; skipping them", len(encryptedKeys))
		return nil, nil
	}

	params := rm.backupData.KeyDerivationParams
	if params.TimeCost == 0 || params.Threads == 0 {
		return nil, fmt.Errorf("damaged backup: invalid key derivation settings")
	}

	config := &EncryptionConfig{Key: DeriveKey(passphrase, params)}
	keys := make([]decryptedKey, 0, len(encryptedKeys))
	for _, encKey := range encryptedKeys {
		data, err := rm.decryptData(encKey.EncryptedData, config)
		if err != nil {
			return nil, fmt.Errorf("wrong passphrase or damaged backup: could not decrypt %s: %w", encKey.OriginalPath, err)
		}
		keys = append(keys, decryptedKey{
			path: encKey.OriginalPath,
			mode: os.FileMode(encKey.Permissions).Perm(),
			data: data,
		})
	}
	slices.SortFunc(keys, func(a, b decryptedKey) int { return strings.Compare(a.path, b.path) })
	return keys, nil
}

// writeKeys writes decrypted keys to their original paths and returns how many were written.
func (rm *RestoreManager) writeKeys(keys []decryptedKey) int {
	restored := 0
	for _, key := range keys {
		fmt.Printf("Restoring key: %s\n", key.path)

		dir := filepath.Dir(key.path)
		if err := os.MkdirAll(dir, 0700); err != nil {
			rm.warnf("Failed to create directory %s: %v", dir, err)
			continue
		}
		if err := os.WriteFile(key.path, key.data, key.mode); err != nil {
			rm.warnf("Failed to write key to %s: %v", key.path, err)
			continue
		}
		if err := os.Chmod(key.path, key.mode); err != nil {
			rm.warnf("Failed to set permissions for %s: %v", key.path, err)
		}
		restored++
	}

	if restored > 0 {
		fmt.Printf("Successfully restored %d keys\n", restored)
	} else {
		fmt.Println("No keys were restored")
	}
	return restored
}

// restoreDotfiles writes the archive's dotfiles into $HOME and returns how many were written.
func (rm *RestoreManager) restoreDotfiles(tarballPath string) (int, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return 0, fmt.Errorf("failed to find the home folder: %w", err)
	}

	file, err := os.Open(tarballPath)
	if err != nil {
		return 0, fmt.Errorf("failed to open tarball: %w", err)
	}
	defer func() { _ = file.Close() }()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return 0, fmt.Errorf("failed to create gzip reader: %w", err)
	}
	defer func() { _ = gzipReader.Close() }()

	tarReader := tar.NewReader(gzipReader)
	restored := 0

	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return restored, fmt.Errorf("failed to read tar entry: %w", err)
		}
		if err := checkEntry(header); err != nil {
			return restored, err
		}

		relativePath, isDotfile := strings.CutPrefix(header.Name, "dotfiles/")
		if !isDotfile || header.Typeflag != tar.TypeReg {
			continue
		}
		targetPath := filepath.Join(homeDir, relativePath)
		fmt.Printf("Restoring dotfile: %s -> %s\n", header.Name, targetPath)

		dir := filepath.Dir(targetPath)
		if err := os.MkdirAll(dir, 0750); err != nil {
			rm.warnf("Failed to create directory %s: %v", dir, err)
			continue
		}

		if err := replaceFile(targetPath, tarReader, header.FileInfo().Mode().Perm()); err != nil {
			rm.warnf("Failed to write dotfile %s: %v", targetPath, err)
			continue
		}
		restored++
	}

	if restored > 0 {
		fmt.Printf("Successfully restored %d dotfiles\n", restored)
	} else {
		fmt.Println("No dotfiles were restored")
	}
	return restored, nil
}

// replaceFile writes r to a new file and renames it over path, so a program
// that has the old file open or mapped, such as dconf, never reads a half
// written one. If path is a link, the file it points to is replaced.
func replaceFile(path string, r io.Reader, mode os.FileMode) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	// A short name, so a file whose own name is near the length limit still fits.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sysreplicate-*")
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(tmp, r)
	err = errors.Join(copyErr, tmp.Chmod(mode), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// warnAboutTarget warns about packages that won't install on target as recorded.
func (rm *RestoreManager) warnAboutTarget(target domain.Distro) {
	if !isKnownFamily(target.BaseDistro) {
		rm.warnf("This system's distro family is unknown, so the install script won't install any packages")
		return
	}
	source := rm.backupData.BaseDistro
	if isKnownFamily(source) && source != target.BaseDistro {
		rm.warnf("The backup is from the %s family and this system is %s. Package names aren't translated, so packages named differently here won't install; the script lists them at the end", source, target.BaseDistro)
	}
	if target.BaseDistro != "arch" && len(generator.SkippedAURPackages(rm.backupData.Packages)) > 0 {
		rm.warnf("AUR packages are skipped, since the AUR is only for Arch-based distros; the script lists them at the end")
	}
}

// isKnownFamily reports whether family names one; DetectDistro gives "unknown"
// for the rest, and a damaged archive may give "".
func isKnownFamily(family string) bool {
	return family != "" && family != "unknown"
}

// generateInstallScript writes the script that reinstalls packages on target.
func (rm *RestoreManager) generateInstallScript(target domain.Distro) error {
	scriptPath := domain.RestoreScriptPath

	if err := os.MkdirAll(filepath.Dir(scriptPath), 0750); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	return generator.GenerateInstallScript(target.BaseDistro, rm.backupData.Packages, rm.backupData.Automation, scriptPath)
}

// decryptData decrypts base64 encoded data using AES-GCM
func (rm *RestoreManager) decryptData(encryptedBase64 string, config *EncryptionConfig) ([]byte, error) {
	// Decode base64
	ciphertext, err := base64.StdEncoding.DecodeString(encryptedBase64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64: %w", err)
	}

	// creating cipher
	block, err := aes.NewCipher(config.Key)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	// creating GCM
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	// Extract nonce and encrypted data
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce := ciphertext[:nonceSize]
	encryptedData := ciphertext[nonceSize:]

	// Decrypt
	plaintext, err := gcm.Open(nil, nonce, encryptedData, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt: %w", err)
	}

	return plaintext, nil
}
