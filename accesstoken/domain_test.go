package accesstoken

import (
	"crypto/ed25519"
	"encoding/base64"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

// The Ed25519 half signs with a Baseveo context (Ed25519ctx), so it is worthless as the
// signature of a plain EdDSA token, which other libraries would accept on their own.
func TestTheEd25519HalfIsNotAValidPlainEdDSASignature(t *testing.T) {
	key, err := GenerateKey(rand.NewChaCha8([32]byte{1}))
	require.NoError(t, err)
	claims := jwt.RegisteredClaims{Subject: "user-1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}
	plain := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	signingString, err := plain.SigningString()
	require.NoError(t, err)
	hybridSignature, err := signingMethod{}.Sign(signingString, key)
	require.NoError(t, err)
	ed25519Half := hybridSignature[len(hybridSignature)-ed25519.SignatureSize:]
	forged := signingString + "." + base64.RawURLEncoding.EncodeToString(ed25519Half)

	_, err = jwt.Parse(forged, func(*jwt.Token) (any, error) { return key.public.ed25519, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}))

	require.ErrorIs(t, err, jwt.ErrTokenSignatureInvalid)
}
