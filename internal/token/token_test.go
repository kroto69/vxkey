package token

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignParseTamper(t *testing.T) {
	pub, priv, err := GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	p, err := DecodePublicKey(EncodeKey(pub))
	if err != nil {
		t.Fatal(err)
	}
	k, err := DecodePrivateKey(EncodeKey(priv))
	if err != nil {
		t.Fatal(err)
	}
	c := Claims{
		JTI: "tok_test", Iat: time.Now().Unix(), Exp: time.Now().Add(time.Minute).Unix(),
		Methods: []string{"/m"}, Objects: map[string][]string{"machine": {"a"}},
	}
	got, err := Sign(c, k)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(got, p)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.JTI != c.JTI || len(parsed.Methods) != 1 || parsed.Objects["machine"][0] != "a" {
		t.Fatalf("claims mismatch: %+v", parsed)
	}
	if _, err := Parse(got, p); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(got, ".")
	payload := []byte(parts[0])
	payload[0] ^= 0x01
	if _, err := Parse(string(payload)+"."+parts[1], p); err == nil {
		t.Fatal("tampered token accepted")
	}
	if _, err := Parse(got, nil); err == nil {
		t.Fatal("nil public key accepted")
	}
}

func TestExpiredAndBadClaims(t *testing.T) {
	pub, priv, err := GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := DecodePublicKey(EncodeKey(pub))
	k, _ := DecodePrivateKey(EncodeKey(priv))
	now := time.Now().Unix()
	expired := Claims{JTI: "t", Iat: now - 120, Exp: now - 60, Methods: []string{"/m"}}
	tok, err := Sign(expired, k)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(tok, p); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := Sign(Claims{Methods: []string{"/m"}}, k); err == nil {
		t.Fatal("missing jti accepted")
	}
	if _, err := Sign(Claims{JTI: "t"}, k); err == nil {
		t.Fatal("empty methods accepted")
	}
}

func TestRevocationsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "revoked.json")
	r, err := OpenRevocations(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.IsRevoked("a") {
		t.Fatal("fresh list says revoked")
	}
	if err := r.Revoke("a", 0); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o, want 600", info.Mode().Perm())
	}
	again, err := OpenRevocations(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.IsRevoked("a") {
		t.Fatal("revocation did not survive reopen")
	}
}
