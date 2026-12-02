package auth

import (
	"testing"
	"time"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == "" || hash[:10] != "$argon2id$" {
		t.Fatalf("unexpected hash format: %q", hash)
	}

	ok, err := VerifyPassword(hash, "correct horse battery staple")
	if err != nil || !ok {
		t.Fatalf("expected verify success, ok=%v err=%v", ok, err)
	}

	ok, err = VerifyPassword(hash, "wrong")
	if err != nil {
		t.Fatalf("verify error: %v", err)
	}
	if ok {
		t.Fatal("wrong password accepted")
	}
}

func TestVaultRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	v, err := NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := v.Seal("hunter2")
	if err != nil {
		t.Fatal(err)
	}
	if string(sealed) == "hunter2" {
		t.Fatal("plaintext leaked into ciphertext")
	}
	plain, err := v.Open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "hunter2" {
		t.Fatalf("got %q", plain)
	}

	// A different key must fail authentication.
	other, _ := NewVault(bytesRepeat(7, 32))
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("wrong key decrypted ciphertext")
	}
}

func TestJWTRoundTrip(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	token, err := SignJWT(secret, Claims{Sub: "u1", Name: "alice", Admin: true}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ParseJWT(secret, token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Sub != "u1" || claims.Name != "alice" || !claims.Admin {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	if _, err := ParseJWT([]byte("another-secret-another-secret-xx"), token); err == nil {
		t.Fatal("token accepted with wrong secret")
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}
