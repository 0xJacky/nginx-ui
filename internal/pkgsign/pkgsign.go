// Package pkgsign verifies minisign signatures of downloaded archives. It is
// shared by the core upgrader and the plugin installer.
package pkgsign

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"aead.dev/minisign"
	"github.com/0xJacky/Nginx-UI/internal/releasesign"
)

var (
	ErrSignatureInvalid          = errors.New("archive signature is invalid")
	ErrSignatureKeyUnknown       = errors.New("archive signature key is not trusted")
	ErrTrustedSignatureKeysEmpty = errors.New("no trusted signature keys configured")
	ErrTrustedSignatureKeysBad   = errors.New("trusted signature keys are invalid")
	ErrKeyNotEd25519             = errors.New("the key is not an Ed25519 minisign key")
)

// VerifyFile checks signature against the file at path using the given
// trusted public keys (minisign text form). It returns the key id that
// produced the signature.
func VerifyFile(path string, signature []byte, trustedKeys []string) (uint64, error) {
	keyID, publicKey, err := signerKey(signature, trustedKeys)
	if err != nil {
		return keyID, err
	}

	f, err := os.Open(path)
	if err != nil {
		return keyID, err
	}
	defer f.Close()

	reader := minisign.NewReader(f)
	if _, err = io.Copy(io.Discard, reader); err != nil {
		return keyID, err
	}
	if !reader.Verify(publicKey, signature) {
		return keyID, ErrSignatureInvalid
	}
	return keyID, nil
}

// VerifyBytes checks signature against message using the given trusted
// public keys (minisign text form). Both the legacy and the prehashed
// algorithm are accepted. It returns the key id that produced the signature.
func VerifyBytes(message, signature []byte, trustedKeys []string) (uint64, error) {
	keyID, publicKey, err := signerKey(signature, trustedKeys)
	if err != nil {
		return keyID, err
	}
	if !minisign.Verify(publicKey, message, signature) {
		return keyID, ErrSignatureInvalid
	}
	return keyID, nil
}

// KeyID returns the id of the key a minisign signature names.
func KeyID(signature []byte) (uint64, error) {
	var parsed minisign.Signature
	if err := parsed.UnmarshalText(signature); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrSignatureInvalid, err)
	}
	return parsed.KeyID, nil
}

// signerKey finds the trusted key a signature names.
func signerKey(signature []byte, trustedKeys []string) (uint64, minisign.PublicKey, error) {
	keyID, err := KeyID(signature)
	if err != nil {
		return 0, minisign.PublicKey{}, err
	}
	keys, err := ParseTrustedKeys(trustedKeys)
	if err != nil {
		return keyID, minisign.PublicKey{}, err
	}
	publicKey, ok := keys[keyID]
	if !ok {
		return keyID, minisign.PublicKey{}, fmt.Errorf("%w: %016X", ErrSignatureKeyUnknown, keyID)
	}
	return keyID, publicKey, nil
}

// VerifyFileWithReleaseKeys verifies against the release keys pinned in the binary.
func VerifyFileWithReleaseKeys(path string, signature []byte) (uint64, error) {
	return VerifyFile(path, signature, releasesign.TrustedPublicKeys())
}

// ParseTrustedKeys parses minisign public keys and indexes them by key id.
func ParseTrustedKeys(encodedKeys []string) (map[uint64]minisign.PublicKey, error) {
	keys := make(map[uint64]minisign.PublicKey)
	for _, encoded := range encodedKeys {
		if strings.TrimSpace(encoded) == "" {
			continue
		}
		publicKey, err := ParsePublicKey(encoded)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrTrustedSignatureKeysBad, err)
		}
		if _, exists := keys[publicKey.ID()]; exists {
			return nil, fmt.Errorf("%w: duplicate key ID %016X", ErrTrustedSignatureKeysBad, publicKey.ID())
		}
		keys[publicKey.ID()] = publicKey
	}
	if len(keys) == 0 {
		return nil, ErrTrustedSignatureKeysEmpty
	}
	return keys, nil
}

// ParsePublicKey reads a minisign public key in text form: the key line
// alone, or a whole public key file with its untrusted comment line. The
// comment text, CRLF line endings and surrounding whitespace do not matter,
// so the forms that minisign v0.3 and v0.4 write both parse.
func ParsePublicKey(encoded string) (minisign.PublicKey, error) {
	var publicKey minisign.PublicKey
	if err := publicKey.UnmarshalText([]byte(strings.TrimSpace(encoded))); err != nil {
		return minisign.PublicKey{}, err
	}
	return publicKey, nil
}

// EncodePublicKey returns the two line text form of a public key, the
// untrusted comment and the key line, without a trailing newline. minisign
// v0.4 ends its text form with a newline and v0.3 did not, so the trailing
// whitespace is cut to keep the text this package hands out, stores and
// writes into files the same whichever version produced it.
func EncodePublicKey(publicKey minisign.PublicKey) (string, error) {
	encoded, err := publicKey.MarshalText()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(encoded), "\r\n"), nil
}

// SameKey reports whether two public keys in text form are the same key,
// whatever comment line, line endings or surrounding whitespace each one
// carries. Two keys are the same when algorithm, key id and key bytes all
// match. A text that does not parse is not the same as any key.
func SameKey(a, b string) bool {
	first, err := ParsePublicKey(a)
	if err != nil {
		return false
	}
	second, err := ParsePublicKey(b)
	if err != nil {
		return false
	}
	return first.Equal(second)
}

// RequireEd25519 refuses a key of any other algorithm than Ed25519 for the
// keys Nginx UI signs with or certifies. minisign v0.4 also reads SLH-DSA
// keys, the default of minisign 2.0, but Nginx UI releases built with
// minisign v0.3 read neither those keys nor their signatures, and the
// developer portal only accepts Ed25519 primary keys. Verification still
// accepts both algorithms.
func RequireEd25519(algorithm uint16) error {
	if algorithm != minisign.EdDSA {
		return fmt.Errorf("%w: create one with \"minisign -G -E\" or \"nginx-ui plugin key init\"", ErrKeyNotEd25519)
	}
	return nil
}
