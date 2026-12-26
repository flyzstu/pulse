package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
)

func Encrypt(key, plaintext string) (string, error) {
	block, err := newBlock(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func Decrypt(key, ciphertext string) (string, error) {
	block, err := newBlock(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	sealed, err := base64.RawStdEncoding.DecodeString(ciphertext)
	if err != nil || len(sealed) < gcm.NonceSize() {
		return "", errors.New("invalid encrypted value")
	}
	nonce, payload := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", errors.New("unable to decrypt value")
	}
	return string(plaintext), nil
}

func newBlock(key string) (cipher.Block, error) {
	if len(key) < 32 {
		return nil, errors.New("data encryption key must contain at least 32 characters")
	}
	derived := sha256.Sum256([]byte(key))
	return aes.NewCipher(derived[:])
}
