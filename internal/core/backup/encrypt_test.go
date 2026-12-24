package backup

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mdgspace/sysreplicate/internal/domain"
	"github.com/mdgspace/sysreplicate/internal/testutil"
)

// countingSalt returns the 32 bytes 0, 1, ..., 31.
func countingSalt() []byte {
	salt := make([]byte, 32)
	for i := range salt {
		salt[i] = byte(i)
	}
	return salt
}

func testParams() *domain.KeyDerivationParams {
	return &domain.KeyDerivationParams{Salt: countingSalt(), TimeCost: 3, MemoryCost: 64 * 1024, Threads: 4}
}

func TestDeriveKeyKnownVector(t *testing.T) {
	// If this changes, archives made by earlier versions can no longer be decrypted.
	const want = "0b220637b2f1ea0425e3c3e4ea5c5c14fd91b0f26b5726839a04f2e387f75f73"
	key := DeriveKey("correct horse battery staple", testParams())
	if got := hex.EncodeToString(key); got != want {
		t.Errorf("DeriveKey = %s, want %s", got, want)
	}
}

func TestDeriveKeyInputsMatter(t *testing.T) {
	base := DeriveKey("correct horse battery staple", testParams())

	otherSalt := testParams()
	otherSalt.Salt[0] = 0xff
	if bytes.Equal(base, DeriveKey("correct horse battery staple", otherSalt)) {
		t.Error("a different salt gave the same key")
	}
	if bytes.Equal(base, DeriveKey("correct horse battery stapler", testParams())) {
		t.Error("a different passphrase gave the same key")
	}
}

func TestNewKeyDerivationParams(t *testing.T) {
	first, err := NewKeyDerivationParams()
	if err != nil {
		t.Fatalf("NewKeyDerivationParams: %v", err)
	}
	if len(first.Salt) != 32 {
		t.Errorf("salt is %d bytes, want 32", len(first.Salt))
	}
	if first.TimeCost != 3 || first.MemoryCost != 64*1024 || first.Threads != 4 {
		t.Errorf("params = time %d, memory %d, threads %d; want 3, 65536, 4",
			first.TimeCost, first.MemoryCost, first.Threads)
	}

	second, err := NewKeyDerivationParams()
	if err != nil {
		t.Fatalf("NewKeyDerivationParams: %v", err)
	}
	if bytes.Equal(first.Salt, second.Salt) {
		t.Error("two calls returned the same salt")
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	plain := "-----BEGIN OPENSSH PRIVATE KEY-----\nsecret\x00bytes\n-----END OPENSSH PRIVATE KEY-----\n"
	path := filepath.Join(t.TempDir(), "id_ed25519")
	testutil.WriteFile(t, path, plain, 0o600)
	key := bytes.Repeat([]byte{7}, 32)
	config := &EncryptionConfig{Key: key}
	rm := &RestoreManager{}

	encoded, err := EncryptFile(path, config)
	if err != nil {
		t.Fatalf("EncryptFile: %v", err)
	}
	if strings.Contains(encoded, "secret") {
		t.Error("encrypted output contains the plaintext")
	}

	got, err := rm.decryptData(encoded, config)
	if err != nil {
		t.Fatalf("decryptData: %v", err)
	}
	if string(got) != plain {
		t.Errorf("decrypted %q, want %q", got, plain)
	}

	t.Run("fresh nonce each time", func(t *testing.T) {
		again, err := EncryptFile(path, config)
		if err != nil {
			t.Fatal(err)
		}
		if again == encoded {
			t.Error("encrypting twice gave the same output")
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		// 12-byte nonce + ciphertext + 16-byte GCM tag.
		if len(raw) != 12+len(plain)+16 {
			t.Errorf("ciphertext is %d bytes, want %d", len(raw), 12+len(plain)+16)
		}
	})

	t.Run("wrong key", func(t *testing.T) {
		wrong := &EncryptionConfig{Key: bytes.Repeat([]byte{8}, 32)}
		if _, err := rm.decryptData(encoded, wrong); err == nil {
			t.Error("decryptData with the wrong key returned no error")
		}
	})

	t.Run("tampered ciphertext", func(t *testing.T) {
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		raw[len(raw)-1] ^= 1
		if _, err := rm.decryptData(base64.StdEncoding.EncodeToString(raw), config); err == nil {
			t.Error("decryptData of tampered data returned no error")
		}
	})
}

func TestDecryptDataBadInput(t *testing.T) {
	rm := &RestoreManager{}
	key := &EncryptionConfig{Key: bytes.Repeat([]byte{7}, 32)}
	tests := []struct {
		name    string
		input   string
		config  *EncryptionConfig
		wantErr string
	}{
		{"not base64", "%%%", key, "failed to decode base64"},
		{"shorter than a nonce", base64.StdEncoding.EncodeToString([]byte("short")), key, "ciphertext too short"},
		{"bad key length", base64.StdEncoding.EncodeToString(make([]byte, 40)), &EncryptionConfig{Key: []byte("short")}, "failed to create cipher"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := rm.decryptData(tt.input, tt.config)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestEncryptFileErrors(t *testing.T) {
	key := &EncryptionConfig{Key: bytes.Repeat([]byte{7}, 32)}
	if _, err := EncryptFile(filepath.Join(t.TempDir(), "missing"), key); err == nil {
		t.Error("EncryptFile of a missing file returned no error")
	}

	path := filepath.Join(t.TempDir(), "key")
	testutil.WriteFile(t, path, "secret", 0o600)
	if _, err := EncryptFile(path, &EncryptionConfig{Key: []byte("too short")}); err == nil {
		t.Error("EncryptFile with a 9-byte key returned no error")
	}
}

func TestHashPayloadAndVerifyHash(t *testing.T) {
	tests := []struct {
		data string
		want string
	}{
		{"", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
	}
	for _, tt := range tests {
		got, err := HashPayload([]byte(tt.data))
		if err != nil {
			t.Fatalf("HashPayload(%q): %v", tt.data, err)
		}
		if got != tt.want {
			t.Errorf("HashPayload(%q) = %s, want %s", tt.data, got, tt.want)
		}
		if !VerifyHash([]byte(tt.data), tt.want) {
			t.Errorf("VerifyHash(%q, its own hash) = false", tt.data)
		}
	}

	abc := tests[1].want
	if VerifyHash([]byte("abd"), abc) {
		t.Error("VerifyHash accepted the wrong data")
	}
	if VerifyHash([]byte("abc"), strings.ToUpper(abc)) {
		t.Error("VerifyHash accepted an upper-case hash; the archive format is lower-case hex")
	}
	if VerifyHash([]byte("abc"), "") {
		t.Error("VerifyHash accepted an empty hash")
	}
}
