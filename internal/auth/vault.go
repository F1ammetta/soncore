package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// Vault seals Subsonic passwords at rest with AES-256-GCM.
//
// The Subsonic token scheme (t = md5(password + salt)) forces the server to
// know the plaintext at verification time, so a one-way hash is not an option
// for these accounts. Sealing with a master key is the least-bad design:
// a stolen database alone is useless without SONCORE_SECRET_KEY.
type Vault struct {
	aead cipher.AEAD
}

// associatedData binds ciphertexts to their purpose; changing the string
// invalidates every existing sealed password (intentional migration barrier).
var associatedData = []byte("soncore/user-password/v1")

// NewVault builds a vault from a 32-byte key.
func NewVault(key []byte) (*Vault, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("vault key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("gcm: %w", err)
	}
	return &Vault{aead: aead}, nil
}

// Seal encrypts plaintext, returning nonce||ciphertext.
func (v *Vault) Seal(plaintext string) ([]byte, error) {
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	return v.aead.Seal(nonce, nonce, []byte(plaintext), associatedData), nil
}

// Open decrypts a nonce||ciphertext blob.
func (v *Vault) Open(blob []byte) (string, error) {
	ns := v.aead.NonceSize()
	if len(blob) < ns {
		return "", errors.New("ciphertext too short")
	}
	plain, err := v.aead.Open(nil, blob[:ns], blob[ns:], associatedData)
	if err != nil {
		return "", fmt.Errorf("decrypt: %w", err)
	}
	return string(plain), nil
}
