//go:build windows

// Package secret encrypts small secrets (the Nexus API key) at rest using the
// Windows Data Protection API (DPAPI). Ciphertext is bound to the current user
// account, so config.json never holds the key in plaintext. A "DPAPI:" prefix on
// the stored value marks it as encrypted, letting Decrypt transparently pass through
// legacy plaintext values (which then get re-encrypted on the next save).
package secret

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const prefix = "DPAPI:"

// cryptProtectUIForbidden tells DPAPI never to show a UI prompt (we run headless).
const cryptProtectUIForbidden = 0x1

var (
	crypt32            = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtect   = crypt32.NewProc("CryptProtectData")
	procCryptUnprotect = crypt32.NewProc("CryptUnprotectData")
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procLocalFree      = kernel32.NewProc("LocalFree")
)

// Encrypt returns the DPAPI-protected, "DPAPI:"-prefixed, base64 form of plaintext.
// Empty input returns "" (nothing to protect).
func Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	in := []byte(plaintext)
	var inBlob windows.DataBlob
	inBlob.Size = uint32(len(in))
	inBlob.Data = &in[0]

	var outBlob windows.DataBlob
	ret, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, // szDataDescr
		0, // pOptionalEntropy
		0, // pvReserved
		0, // pPromptStruct
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if ret == 0 {
		return "", fmt.Errorf("CryptProtectData: %w", err)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.Data)))

	out := blobBytes(outBlob)
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

// IsEncrypted reports whether stored is already in DPAPI-protected form (vs. legacy
// plaintext or empty).
func IsEncrypted(stored string) bool {
	return strings.HasPrefix(stored, prefix)
}

// Decrypt reverses Encrypt. A value without the "DPAPI:" prefix is treated as legacy
// plaintext and returned unchanged, so old config files keep working.
func Decrypt(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, prefix) {
		return stored, nil // legacy plaintext
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, prefix))
	if err != nil {
		return "", fmt.Errorf("decode protected secret: %w", err)
	}
	if len(raw) == 0 {
		return "", nil
	}
	var inBlob windows.DataBlob
	inBlob.Size = uint32(len(raw))
	inBlob.Data = &raw[0]

	var outBlob windows.DataBlob
	ret, _, callErr := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, // ppszDataDescr
		0, // pOptionalEntropy
		0, // pvReserved
		0, // pPromptStruct
		uintptr(cryptProtectUIForbidden),
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if ret == 0 {
		return "", fmt.Errorf("CryptUnprotectData: %w", callErr)
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.Data)))

	return string(blobBytes(outBlob)), nil
}

// blobBytes copies a DATA_BLOB's bytes into a Go slice (the original is owned by
// LocalAlloc and freed by the caller).
func blobBytes(b windows.DataBlob) []byte {
	if b.Size == 0 || b.Data == nil {
		return nil
	}
	src := unsafe.Slice(b.Data, b.Size)
	out := make([]byte, b.Size)
	copy(out, src)
	return out
}
