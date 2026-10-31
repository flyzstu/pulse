package security

import "testing"

func TestEncryptDecrypt(t *testing.T) {
	key := "test-only-encryption-key-with-at-least-32-characters"
	ciphertext, err := Encrypt(key, "secret subscription key")
	if err != nil {
		t.Fatal(err)
	}
	plaintext, err := Decrypt(key, ciphertext)
	if err != nil {
		t.Fatal(err)
	}
	if plaintext != "secret subscription key" {
		t.Fatalf("plaintext = %q", plaintext)
	}
	if _, err := Decrypt("another test encryption key with enough length", ciphertext); err == nil {
		t.Fatal("wrong key decrypted ciphertext")
	}
}
