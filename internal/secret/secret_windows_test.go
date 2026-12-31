//go:build windows

package secret

import "testing"

func TestEncryptDecryptRoundTrip(t *testing.T) {
	plain := "abc123-nexus-key-XYZ"
	enc, err := Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	if enc == plain {
		t.Fatal("ciphertext equals plaintext")
	}
	if !IsEncrypted(enc) {
		t.Fatalf("encrypted value not recognized: %q", enc)
	}
	got, err := Decrypt(enc)
	if err != nil {
		t.Fatal(err)
	}
	if got != plain {
		t.Fatalf("round-trip mismatch: got %q want %q", got, plain)
	}
}

func TestDecryptPassesThroughLegacyPlaintext(t *testing.T) {
	got, err := Decrypt("legacy-plain-key")
	if err != nil {
		t.Fatal(err)
	}
	if got != "legacy-plain-key" {
		t.Fatalf("legacy plaintext mangled: %q", got)
	}
}

func TestEncryptEmptyIsEmpty(t *testing.T) {
	enc, err := Encrypt("")
	if err != nil || enc != "" {
		t.Fatalf("empty encrypt: %q err=%v", enc, err)
	}
}
