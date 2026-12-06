package accesstoken_test

import (
	"encoding/base64"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/accesstoken"
)

// newKey derives a signing key from seed, so tests get the same key every run.
func newKey(t *testing.T, seed byte) *accesstoken.PrivateKey {
	t.Helper()
	key, err := accesstoken.GenerateKey(rand.NewChaCha8([32]byte{seed}))
	require.NoError(t, err)
	return key
}

func TestGenerateKeyIsDeterminedByTheRandomSource(t *testing.T) {
	first := newKey(t, 1)
	second := newKey(t, 1)

	assert.Equal(t, first.Encode(), second.Encode())
}

func TestGenerateKeyGivesEachKeyItsOwnID(t *testing.T) {
	first := newKey(t, 1)
	second := newKey(t, 2)

	assert.NotEqual(t, first.ID(), second.ID())
}

func TestAnEncodedPrivateKeyParsesBackToTheSameKey(t *testing.T) {
	key := newKey(t, 1)

	parsed, err := accesstoken.ParsePrivateKey(key.Encode())

	require.NoError(t, err)
	assert.Equal(t, key.Encode(), parsed.Encode())
	assert.Equal(t, key.Public().Encode(), parsed.Public().Encode())
}

func TestAnEncodedPublicKeyParsesBackToTheSameKey(t *testing.T) {
	public := newKey(t, 1).Public()

	parsed, err := accesstoken.ParsePublicKey(public.Encode())

	require.NoError(t, err)
	assert.Equal(t, public.Encode(), parsed.Encode())
	assert.Equal(t, public.ID(), parsed.ID())
}

func TestThePublicKeyKeepsThePrivateKeyID(t *testing.T) {
	key := newKey(t, 1)

	assert.Equal(t, key.ID(), key.Public().ID())
}

func TestThePublicKeyHoldsTheMLDSAThenTheEd25519Key(t *testing.T) {
	encoded := newKey(t, 1).Public().Encode()

	_, material, found := strings.Cut(encoded, ".")
	require.True(t, found)
	raw, err := base64.RawURLEncoding.DecodeString(material)
	require.NoError(t, err)
	assert.Len(t, raw, 1952+32)
}

func TestParsePrivateKeyRejectsMalformedKeys(t *testing.T) {
	valid := newKey(t, 1).Encode()
	identifier, material, _ := strings.Cut(valid, ".")
	tests := []struct {
		name    string
		encoded string
	}{
		{name: "empty", encoded: ""},
		{name: "no separator", encoded: identifier + material},
		{name: "empty ID", encoded: "." + material},
		{name: "ID with a comma", encoded: "a,b." + material},
		{name: "material not base64url", encoded: identifier + ".***"},
		{name: "material too short", encoded: identifier + "." + material[:20]},
		{name: "a public key", encoded: newKey(t, 1).Public().Encode()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := accesstoken.ParsePrivateKey(test.encoded)

			require.ErrorIs(t, err, accesstoken.ErrInvalidKey)
		})
	}
}

func TestParsePublicKeyRejectsMalformedKeys(t *testing.T) {
	valid := newKey(t, 1).Public().Encode()
	identifier, material, _ := strings.Cut(valid, ".")
	tests := []struct {
		name    string
		encoded string
	}{
		{name: "empty", encoded: ""},
		{name: "no separator", encoded: identifier + material},
		{name: "empty ID", encoded: "." + material},
		{name: "material not base64url", encoded: identifier + ".***"},
		{name: "material too short", encoded: identifier + "." + material[:100]},
		{name: "a private key", encoded: newKey(t, 1).Encode()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := accesstoken.ParsePublicKey(test.encoded)

			require.ErrorIs(t, err, accesstoken.ErrInvalidKey)
		})
	}
}

func TestParsePublicKeysReadsACommaSeparatedList(t *testing.T) {
	first := newKey(t, 1).Public()
	second := newKey(t, 2).Public()

	keys, err := accesstoken.ParsePublicKeys(first.Encode() + ", " + second.Encode())

	require.NoError(t, err)
	require.Len(t, keys, 2)
	assert.Equal(t, first.ID(), keys[0].ID())
	assert.Equal(t, second.ID(), keys[1].ID())
}

func TestParsePublicKeysRejectsAnEmptyList(t *testing.T) {
	_, err := accesstoken.ParsePublicKeys(" ")

	require.ErrorIs(t, err, accesstoken.ErrInvalidKey)
}

func TestThePublicJWKNamesTheKeyAndTheAlgorithm(t *testing.T) {
	public := newKey(t, 1).Public()
	_, material, _ := strings.Cut(public.Encode(), ".")

	jwk := public.JWK()

	assert.Equal(t, accesstoken.JWK{
		KeyType:   "AKP",
		Algorithm: accesstoken.Algorithm,
		KeyID:     public.ID(),
		Use:       "sig",
		Public:    material,
	}, jwk)
}
