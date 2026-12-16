package secretstore

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func testKey(t *testing.T, password string) []byte {
	t.Helper()
	k, err := DeriveKey(password, []byte("fixed-salt-for-test"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := testKey(t, "pw")
	plain := []byte(`{"p1":{"username":"alice","password":"s3cret"}}`)

	enc, err := Encrypt(plain, key)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	// The secrets must not be readable in the encrypted file.
	for _, leak := range []string{"alice", "s3cret", "username"} {
		if strings.Contains(string(enc), leak) {
			t.Fatalf("%q leaked into ciphertext: %s", leak, enc)
		}
	}
	if !IsEncrypted(enc) {
		t.Fatal("output not recognised as an envelope")
	}

	got, err := Decrypt(enc, key)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip mismatch: %s", got)
	}
}

// The point of a password-derived key: the same password reproduces the same
// key anywhere, so a file copied to another machine opens there.
func TestDecryptsOnAnotherMachineFromPasswordAlone(t *testing.T) {
	salt := []byte("salt-stored-next-to-the-data")
	plain := []byte(`{"secret":"travels"}`)

	keyHere, err := DeriveKey("shared-password", salt, 1000)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := Encrypt(plain, keyHere)
	if err != nil {
		t.Fatal(err)
	}

	// "Other machine": nothing carried over but the file, the salt and the
	// password the user typed.
	keyThere, err := DeriveKey("shared-password", salt, 1000)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decrypt(enc, keyThere)
	if err != nil {
		t.Fatalf("a copied file failed to open with the same password: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("content differs after the move: %s", got)
	}
}

func TestWrongPasswordFails(t *testing.T) {
	enc, err := Encrypt([]byte("data"), testKey(t, "right"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decrypt(enc, testKey(t, "wrong")); !errors.Is(err, ErrCannotDecrypt) {
		t.Fatalf("expected ErrCannotDecrypt, got %v", err)
	}
}

func TestTamperedCiphertextIsRejected(t *testing.T) {
	key := testKey(t, "pw")
	enc, err := Encrypt([]byte("important"), key)
	if err != nil {
		t.Fatal(err)
	}
	// Flip a character inside the base64 payload. GCM authenticates, so this
	// must fail loudly rather than return garbage.
	s := string(enc)
	i := strings.Index(s, `"data": "`) + len(`"data": "`)
	b := []byte(s)
	if b[i] == 'A' {
		b[i] = 'B'
	} else {
		b[i] = 'A'
	}
	if _, err := Decrypt(b, key); err == nil {
		t.Fatal("tampered ciphertext was accepted")
	}
}

// A store opened with a key must still read files written before the password
// was turned on, otherwise enabling it would orphan existing data.
func TestPlaintextPassesThrough(t *testing.T) {
	plain := []byte(`{"still":"plaintext"}`)
	if IsEncrypted(plain) {
		t.Fatal("plaintext misdetected as encrypted")
	}
	got, err := Decrypt(plain, testKey(t, "pw"))
	if err != nil {
		t.Fatalf("plaintext should pass through: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatal("plaintext was altered")
	}
}

func TestRejectsWrongKeyLength(t *testing.T) {
	if _, err := Encrypt([]byte("x"), []byte("too-short")); err == nil {
		t.Fatal("a short key must be rejected")
	}
}
