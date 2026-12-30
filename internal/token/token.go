// Package token implements the compact Ed25519-signed bearer token used by vxkey.
package token

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Claims is the signed payload. Objects maps a resource kind (machine, disk,
// secret) to the exact IDs the token may touch.
type Claims struct {
	JTI     string              `json:"jti"`
	Sub     string              `json:"sub,omitempty"`
	Iat     int64               `json:"iat"`
	Exp     int64               `json:"exp"`
	Methods []string            `json:"methods"`
	Objects map[string][]string `json:"objects,omitempty"`
}

// GenerateKeypair returns a base64-encoded public key and private key seed.
func GenerateKeypair() (pub, priv []byte, err error) {
	p, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	return p, k.Seed(), nil
}

// EncodeKey renders a raw key as a single base64 line.
func EncodeKey(k []byte) string { return base64.StdEncoding.EncodeToString(k) }

// DecodePublicKey accepts a base64-encoded 32-byte Ed25519 public key.
func DecodePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("public key is not base64: %w", err)
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("public key is %d bytes, want %d", len(b), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(b), nil
}

// DecodePrivateKey accepts a base64-encoded 32-byte Ed25519 seed.
func DecodePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("private key is not base64: %w", err)
	}
	if len(b) != ed25519.SeedSize {
		return nil, fmt.Errorf("private key seed is %d bytes, want %d", len(b), ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(b), nil
}

// LoadPublicKey reads a base64 public key file.
func LoadPublicKey(path string) (ed25519.PublicKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodePublicKey(string(b))
}

// LoadPrivateKey reads a base64 private-key seed file.
func LoadPrivateKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodePrivateKey(string(b))
}

// NewID returns a fresh opaque token ID.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "tok_" + hex.EncodeToString(b[:])
}

// Sign serialises claims and signs the encoded payload with key.
func Sign(c Claims, key ed25519.PrivateKey) (string, error) {
	if c.JTI == "" {
		return "", errors.New("jti is required")
	}
	if len(c.Methods) == 0 {
		return "", errors.New("at least one method is required")
	}
	if c.Iat == 0 {
		c.Iat = time.Now().Unix()
	}
	if c.Exp == 0 {
		c.Exp = c.Iat + 600
	}
	if c.Exp <= c.Iat {
		return "", errors.New("exp must be after iat")
	}
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(key, payload)
	return base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(sig), nil
}

// Parse verifies the signature and expiry and returns the claims.
func Parse(compact string, pub ed25519.PublicKey) (Claims, error) {
	var zero Claims
	if len(pub) != ed25519.PublicKeySize {
		return zero, errors.New("invalid public key")
	}
	parts := strings.Split(compact, ".")
	if len(parts) != 2 {
		return zero, errors.New("token must be <payload>.<signature>")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return zero, errors.New("payload is not base64url")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return zero, errors.New("signature is not base64url")
	}
	if !ed25519.Verify(pub, payload, sig) {
		return zero, errors.New("bad signature")
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return zero, errors.New("payload is not a claims document")
	}
	if c.JTI == "" {
		return zero, errors.New("token has no jti")
	}
	if len(c.Methods) == 0 {
		return zero, errors.New("token has no methods")
	}
	now := time.Now().Unix()
	if c.Exp <= now {
		return zero, errors.New("token expired")
	}
	if c.Iat > now+300 {
		return zero, errors.New("token was issued in the future")
	}
	return c, nil
}
