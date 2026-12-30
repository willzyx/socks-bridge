// Package onionkey creates the onion address key in Tor's file format and computes the address itself.
package onionkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha3"
	"crypto/sha512"
	"encoding/base32"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// File names and headers are set by the HiddenServiceDir format (crypto_write_tagged_contents_to_file in Tor).
const (
	secretFile = "hs_ed25519_secret_key"
	publicFile = "hs_ed25519_public_key"

	headerSize   = 32
	secretHeader = "== ed25519v1-secret: type0 =="
	publicHeader = "== ed25519v1-public: type0 =="

	expandedKeySize = 64
	addressVersion  = 3
)

// Ensure returns the address from dir, creating the key if there is none yet.
// A damaged key is not overwritten: the address would be lost with it forever.
func Ensure(dir string) (string, error) {
	_, err := os.Lstat(filepath.Join(dir, secretFile))
	if err == nil {
		return Load(dir)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	seed := make([]byte, ed25519.SeedSize)
	rand.Read(seed)
	if err := write(dir, seed); err != nil {
		return "", fmt.Errorf("writing the address key: %w", err)
	}
	return Load(dir)
}

// Load reads the address from dir and checks that both key files are in place.
func Load(dir string) (string, error) {
	if _, err := readTagged(filepath.Join(dir, secretFile), secretHeader, expandedKeySize); err != nil {
		return "", err
	}
	pub, err := readTagged(filepath.Join(dir, publicFile), publicHeader, ed25519.PublicKeySize)
	if err != nil {
		return "", err
	}
	return Address(pub), nil
}

// Address computes a v3 address including the .onion suffix.
func Address(pub ed25519.PublicKey) string {
	sum := sha3.Sum256(append(append([]byte(".onion checksum"), pub...), addressVersion))
	raw := append(append([]byte{}, pub...), sum[0], sum[1], addressVersion)
	return strings.ToLower(base32.StdEncoding.EncodeToString(raw)) + ".onion"
}

// write saves the private key last: Ensure takes it as the sign that the key has been created.
func write(dir string, seed []byte) error {
	pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	if err := writeTagged(filepath.Join(dir, publicFile), publicHeader, pub); err != nil {
		return err
	}
	return writeTagged(filepath.Join(dir, secretFile), secretHeader, expand(seed))
}

// expand returns the expanded private key (RFC 8032, 5.1.5): Tor stores it, not the seed.
func expand(seed []byte) []byte {
	h := sha512.Sum512(seed)
	h[0] &= 248
	h[31] &= 127
	h[31] |= 64
	return h[:]
}

func writeTagged(path, header string, data []byte) error {
	buf := make([]byte, headerSize, headerSize+len(data))
	copy(buf, header)
	buf = append(buf, data...)

	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(buf)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readTagged(path, header string, size int) ([]byte, error) {
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	want := make([]byte, headerSize)
	copy(want, header)
	if len(buf) != headerSize+size || string(buf[:headerSize]) != string(want) {
		return nil, fmt.Errorf("key file %s is damaged", path)
	}
	return buf[headerSize:], nil
}
