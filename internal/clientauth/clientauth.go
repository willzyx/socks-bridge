// Package clientauth describes the client key: an x25519 pair without which the onion address cannot be reached.
package clientauth

import (
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"strings"
)

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Generate creates a pair in the form Tor writes it (base32 without "=").
func Generate() (private, public string, err error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return encoding.EncodeToString(key.Bytes()), encoding.EncodeToString(key.PublicKey().Bytes()), nil
}

// ServerLine returns the contents of an authorized_clients/*.auth file.
// The error must not be ignored: without a single valid file Tor opens the address to everyone.
func ServerLine(public string) (string, error) {
	public = strings.TrimSpace(public)
	raw, err := encoding.DecodeString(public)
	if err != nil {
		return "", fmt.Errorf("client public key: %w", err)
	}
	if _, err := ecdh.X25519().NewPublicKey(raw); err != nil {
		return "", fmt.Errorf("client public key: %w", err)
	}
	return "descriptor:x25519:" + public + "\n", nil
}

// ClientLine returns the contents of the *.auth_private file for whoever connects to address.
func ClientLine(address, private string) (string, error) {
	private = strings.TrimSpace(private)
	if _, err := decodePrivate(private); err != nil {
		return "", err
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(address)), ".onion")
	if len(host) != 56 || strings.Trim(host, "abcdefghijklmnopqrstuvwxyz234567") != "" {
		return "", fmt.Errorf("%q does not look like an onion address", address)
	}
	return host + ":descriptor:x25519:" + private + "\n", nil
}

// Derive makes another secret out of the private key, so that the owner has only one key to keep.
// Different labels give unrelated secrets, and the key cannot be found from them.
func Derive(private, label string, size int) ([]byte, error) {
	raw, err := decodePrivate(strings.TrimSpace(private))
	if err != nil {
		return nil, err
	}
	return hkdf.Key(sha256.New, raw, nil, label, size)
}

func decodePrivate(private string) ([]byte, error) {
	raw, err := encoding.DecodeString(private)
	if err == nil {
		_, err = ecdh.X25519().NewPrivateKey(raw)
	}
	if err != nil {
		return nil, fmt.Errorf("client private key: %w", err)
	}
	return raw, nil
}
