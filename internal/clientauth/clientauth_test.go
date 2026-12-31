package clientauth

import (
	"crypto/ecdh"
	"encoding/hex"
	"strings"
	"testing"
)

const address = "25njqamcweflpvkl73j4szahhihoc4xt3ktcgjnpaingr5yhkenl5sid"

func TestPairMatches(t *testing.T) {
	private, public, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := encoding.DecodeString(private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := encoding.EncodeToString(key.PublicKey().Bytes()); got != public {
		t.Fatalf("public key does not match this private key: %s and %s", got, public)
	}
}

// Pair from RFC 7748, 6.1 (Alice's key).
func TestLines(t *testing.T) {
	b32 := func(s string) string {
		raw, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return encoding.EncodeToString(raw)
	}
	private := b32("77076d0a7318a57d3c16c17251b26645df4c2f92ebc0992ac177fba51db92c2a")
	public := b32("8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a")

	server, err := ServerLine(public + "\n")
	if err != nil || server != "descriptor:x25519:"+public+"\n" {
		t.Errorf("ServerLine: %q, %v", server, err)
	}
	client, err := ClientLine(strings.ToUpper(address)+".onion", private+"\n")
	if err != nil || client != address+":descriptor:x25519:"+private+"\n" {
		t.Errorf("ClientLine: %q, %v", client, err)
	}
}

func TestRejectsBadInput(t *testing.T) {
	private, public, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "garbage", public[:len(public)-4], public + public} {
		if line, err := ServerLine(bad); err == nil {
			t.Errorf("ServerLine(%q) = %q", bad, line)
		}
	}
	for _, bad := range []string{"", "example.com", address[1:], "1" + address[1:]} {
		if line, err := ClientLine(bad, private); err == nil {
			t.Errorf("ClientLine(%q) = %q", bad, line)
		}
	}
}

func TestDerive(t *testing.T) {
	private, public, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	derive := func(private, label string) string {
		t.Helper()
		secret, err := Derive(private, label, 32)
		if err != nil || len(secret) != 32 {
			t.Fatalf("Derive: %d bytes, %v", len(secret), err)
		}
		return string(secret)
	}
	one := derive(private, "one")
	if one != derive(private+"\n", "one") {
		t.Error("the same label gives different secrets")
	}
	if one == derive(private, "two") || one == derive(public, "one") {
		t.Error("different labels or keys give the same secret")
	}
	if _, err := Derive("garbage", "one", 32); err == nil {
		t.Error("accepted garbage instead of a key")
	}
}
