package pkgsign

import (
	"bytes"
	"crypto/rand"
	"io"
	"strconv"
	"strings"
	"testing"

	"aead.dev/minisign"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newKey returns an Ed25519 key pair, the kind of the official, partner and
// plugin keys.
func newKey(t *testing.T) (string, minisign.PrivateKey) {
	t.Helper()
	public, private, err := minisign.GenerateEdDSAKey(rand.Reader)
	require.NoError(t, err)
	encoded, err := public.MarshalText()
	require.NoError(t, err)
	return string(encoded), private
}

// prehashedSignature is what "minisign -S" writes by default.
func prehashedSignature(t *testing.T, message []byte, key minisign.PrivateKey) []byte {
	t.Helper()
	reader := minisign.NewReader(bytes.NewReader(message))
	_, err := io.Copy(io.Discard, reader)
	require.NoError(t, err)
	return reader.Sign(key)
}

func TestVerifyBytesAcceptsBothAlgorithms(t *testing.T) {
	public, private := newKey(t)
	message := []byte("abc  plugin.json\n")

	for name, signature := range map[string][]byte{
		"legacy":    minisign.Sign(private, message),
		"prehashed": prehashedSignature(t, message, private),
	} {
		t.Run(name, func(t *testing.T) {
			keyID, err := VerifyBytes(message, signature, []string{public})
			require.NoError(t, err)
			assert.Equal(t, private.ID(), keyID)

			_, err = VerifyBytes([]byte("tampered"), signature, []string{public})
			assert.ErrorIs(t, err, ErrSignatureInvalid)
		})
	}
}

func TestVerifyBytesReportsTheKeyProblems(t *testing.T) {
	public, private := newKey(t)
	other, _ := newKey(t)
	message := []byte("message")
	signature := minisign.Sign(private, message)

	keyID, err := VerifyBytes(message, signature, []string{other})
	assert.ErrorIs(t, err, ErrSignatureKeyUnknown)
	assert.Equal(t, private.ID(), keyID)

	_, err = VerifyBytes(message, signature, nil)
	assert.ErrorIs(t, err, ErrTrustedSignatureKeysEmpty)

	_, err = VerifyBytes(message, signature, []string{"not a key"})
	assert.ErrorIs(t, err, ErrTrustedSignatureKeysBad)

	_, err = VerifyBytes(message, []byte("not a signature"), []string{public})
	assert.ErrorIs(t, err, ErrSignatureInvalid)
}

func TestKeyID(t *testing.T) {
	_, private := newKey(t)
	keyID, err := KeyID(minisign.Sign(private, []byte("message")))
	require.NoError(t, err)
	assert.Equal(t, private.ID(), keyID)

	_, err = KeyID([]byte("garbage"))
	assert.ErrorIs(t, err, ErrSignatureInvalid)
}

// keyPairs are an Ed25519 key pair, the kind the official, partner and
// plugin keys are, and an SLH-DSA key pair, the default of minisign v0.4.
func keyPairs(t *testing.T) map[string]minisign.PrivateKey {
	t.Helper()
	_, ed25519Key, err := minisign.GenerateEdDSAKey(rand.Reader)
	require.NoError(t, err)
	_, slhdsaKey, err := minisign.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return map[string]minisign.PrivateKey{"Ed25519": ed25519Key, "SLH-DSA": slhdsaKey}
}

func publicOf(t *testing.T, private minisign.PrivateKey) minisign.PublicKey {
	t.Helper()
	public, ok := private.Public().(minisign.PublicKey)
	require.True(t, ok)
	return public
}

func TestPublicKeyTextFormsOfBothMinisignVersions(t *testing.T) {
	other, _ := newKey(t)
	for name, private := range keyPairs(t) {
		t.Run(name, func(t *testing.T) {
			public := publicOf(t, private)
			marshaled, err := public.MarshalText()
			require.NoError(t, err)
			encoded, err := EncodePublicKey(public)
			require.NoError(t, err)
			// The two lines, without the final newline minisign v0.4 adds.
			assert.Equal(t, strings.TrimSpace(string(marshaled)), encoded)
			assert.Equal(t, 1, strings.Count(encoded, "\n"))

			forms := map[string]string{
				"minisign v0.4 text": string(marshaled),
				"canonical text":     encoded,
				"key line only":      public.String(),
				"CRLF line endings":  strings.ReplaceAll(string(marshaled), "\n", "\r\n"),
				"surrounding space":  "\n  " + encoded + "\n\n",
			}
			if private.Algorithm() == minisign.EdDSA {
				// minisign v0.3 only had Ed25519 keys, and wrote them with
				// "public key:" and no final newline.
				forms["minisign v0.3 text"] = "untrusted comment: minisign public key: " +
					strings.ToUpper(strconv.FormatUint(public.ID(), 16)) + "\n" + public.String()
			}
			signature := prehashedSignature(t, []byte("abc  plugin.json\n"), private)
			for form, text := range forms {
				parsed, err := ParsePublicKey(text)
				require.NoError(t, err, form)
				assert.True(t, public.Equal(parsed), form)
				for otherForm, otherText := range forms {
					assert.True(t, SameKey(text, otherText), "%s vs %s", form, otherForm)
				}
				assert.False(t, SameKey(text, other), form)
				assert.False(t, SameKey(text, "garbage"), form)
				keyID, err := VerifyBytes([]byte("abc  plugin.json\n"), signature, []string{text})
				require.NoError(t, err, form)
				assert.Equal(t, private.ID(), keyID)
			}
		})
	}
	assert.False(t, SameKey("garbage", "garbage"))
	assert.False(t, SameKey("", ""))
}

func TestRequireEd25519(t *testing.T) {
	keys := keyPairs(t)
	assert.NoError(t, RequireEd25519(keys["Ed25519"].Algorithm()))
	assert.ErrorIs(t, RequireEd25519(keys["SLH-DSA"].Algorithm()), ErrKeyNotEd25519)
}
