package onionkey

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// Key from RFC 8032 (7.1, TEST 1). Its address is taken from Tor's tests (src/test/test_hs_common.c).
const (
	seedHex     = "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60"
	pubHex      = "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"
	wantAddress = "25njqamcweflpvkl73j4szahhihoc4xt3ktcgjnpaingr5yhkenl5sid.onion"
	// SHA-512 of the seed after clamping.
	expandedHex = "307c83864f2833cb427a2ef1c00a013cfdff2768d980c0a3a520f006904de94f" +
		"9b4f0afe280b746a778684e75442502057b7473a03f08f96f5a38e9287e01f8f"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAddress(t *testing.T) {
	if got := Address(unhex(t, pubHex)); got != wantAddress {
		t.Fatalf("got %s, want %s", got, wantAddress)
	}
}

func TestFilesMatchTorFormat(t *testing.T) {
	dir := t.TempDir()
	if err := write(dir, unhex(t, seedHex)); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{
		secretFile: append([]byte("== ed25519v1-secret: type0 ==\x00\x00\x00"), unhex(t, expandedHex)...),
		publicFile: append([]byte("== ed25519v1-public: type0 ==\x00\x00\x00"), unhex(t, pubHex)...),
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s:\n got  %x\n want %x", name, got, want)
		}
	}
	got, err := Load(dir)
	if err != nil || got != wantAddress {
		t.Fatalf("Load: %q, %v", got, err)
	}
}

func TestEnsureKeepsKey(t *testing.T) {
	dir := t.TempDir()
	first, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("the address changed: %s and %s", first, second)
	}
	other, err := Ensure(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if other == first {
		t.Fatal("different folders got the same address")
	}
}

func TestEnsureDoesNotOverwriteBrokenKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, secretFile)
	if err := os.WriteFile(path, []byte("truncated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(dir); err == nil {
		t.Fatal("damaged key accepted")
	}
	if got, _ := os.ReadFile(path); string(got) != "truncated" {
		t.Fatal("damaged key overwritten")
	}
}
