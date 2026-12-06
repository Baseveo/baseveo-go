package accesstoken_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/accesstoken"
)

const testIssuer = "https://api.example.com/auth/v1"

var issuedAt = time.Date(2026, time.December, 6, 10, 0, 0, 0, time.UTC)

// claimsFor returns the claims of a token issued at issuedAt and valid for 15 minutes.
func claimsFor(subject string) jwt.RegisteredClaims {
	return jwt.RegisteredClaims{
		Issuer:    testIssuer,
		Subject:   subject,
		Audience:  jwt.ClaimStrings{accesstoken.Audience},
		IssuedAt:  jwt.NewNumericDate(issuedAt),
		ExpiresAt: jwt.NewNumericDate(issuedAt.Add(15 * time.Minute)),
	}
}

func signed(t *testing.T, claims jwt.Claims, key *accesstoken.PrivateKey) string {
	t.Helper()
	value, err := accesstoken.Sign(claims, key)
	require.NoError(t, err)
	return value
}

func verifierAt(t *testing.T, now time.Time, keys ...*accesstoken.PrivateKey) *accesstoken.Verifier {
	t.Helper()
	publicKeys := make([]*accesstoken.PublicKey, 0, len(keys))
	for _, key := range keys {
		publicKeys = append(publicKeys, key.Public())
	}
	verifier, err := accesstoken.NewVerifier(publicKeys, testIssuer, func() time.Time { return now })
	require.NoError(t, err)
	return verifier
}

// decodedHeader returns the JOSE header of a compact token.
func decodedHeader(t *testing.T, value string) map[string]any {
	t.Helper()
	encoded, _, _ := strings.Cut(value, ".")
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	require.NoError(t, err)
	var header map[string]any
	require.NoError(t, json.Unmarshal(raw, &header))
	return header
}

// signatureOf returns the raw signature of a compact token.
func signatureOf(t *testing.T, value string) []byte {
	t.Helper()
	signature, err := base64.RawURLEncoding.DecodeString(value[strings.LastIndex(value, ".")+1:])
	require.NoError(t, err)
	return signature
}

// withSignature replaces the signature of a compact token.
func withSignature(value string, signature []byte) string {
	return value[:strings.LastIndex(value, ".")+1] + base64.RawURLEncoding.EncodeToString(signature)
}

// mldsaSignatureSize is the size of the ML-DSA-65 half, which comes first.
const mldsaSignatureSize = 3309

// withForeignHalf returns token with one half of its signature taken from other, a valid token
// for another payload: each half is valid somewhere, the pair is not valid anywhere.
func withForeignHalf(t *testing.T, token, other string, foreignMLDSA bool) string {
	t.Helper()
	own, foreign := signatureOf(t, token), signatureOf(t, other)
	if foreignMLDSA {
		return withSignature(token, append(foreign[:mldsaSignatureSize:mldsaSignatureSize], own[mldsaSignatureSize:]...))
	}
	return withSignature(token, append(own[:mldsaSignatureSize:mldsaSignatureSize], foreign[mldsaSignatureSize:]...))
}

// withHeader re-encodes a token's header with header, keeping its payload and signature.
func withHeader(t *testing.T, value string, header map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(header)
	require.NoError(t, err)
	_, rest, _ := strings.Cut(value, ".")
	return base64.RawURLEncoding.EncodeToString(raw) + "." + rest
}

// withPayload replaces a token's payload, keeping its header and signature.
func withPayload(t *testing.T, value string, claims jwt.Claims) string {
	t.Helper()
	raw, err := json.Marshal(claims)
	require.NoError(t, err)
	parts := strings.Split(value, ".")
	return parts[0] + "." + base64.RawURLEncoding.EncodeToString(raw) + "." + parts[2]
}

func hmacSigned(t *testing.T, claims jwt.Claims) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("a shared secret of thirty-two bytes"))
	require.NoError(t, err)
	return value
}

func unsigned(t *testing.T, claims jwt.Claims) string {
	t.Helper()
	value, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	return value
}

func TestASignedTokenVerifiesAndGivesBackItsClaims(t *testing.T) {
	key := newKey(t, 1)
	value := signed(t, claimsFor("user-1"), key)

	var claims jwt.RegisteredClaims
	err := verifierAt(t, issuedAt.Add(time.Minute), key).Verify(value, &claims)

	require.NoError(t, err)
	assert.Equal(t, "user-1", claims.Subject)
}

func TestTheTokenHeaderNamesTheAlgorithmAndTheKey(t *testing.T) {
	key := newKey(t, 1)

	header := decodedHeader(t, signed(t, claimsFor("user-1"), key))

	assert.Equal(t, accesstoken.Algorithm, header["alg"])
	assert.Equal(t, key.ID(), header["kid"])
}

func TestTheSignatureHoldsAnMLDSAThenAnEd25519Signature(t *testing.T) {
	value := signed(t, claimsFor("user-1"), newKey(t, 1))

	assert.Len(t, signatureOf(t, value), mldsaSignatureSize+64)
}

func TestATokenSignedWithAnyAcceptedKeyVerifies(t *testing.T) {
	oldKey := newKey(t, 1)
	newerKey := newKey(t, 2)
	value := signed(t, claimsFor("user-1"), newerKey)

	var claims jwt.RegisteredClaims
	err := verifierAt(t, issuedAt, oldKey, newerKey).Verify(value, &claims)

	require.NoError(t, err)
}

func TestVerifyRejectsForgedOrForeignTokens(t *testing.T) {
	key := newKey(t, 1)
	otherKey := newKey(t, 2)
	valid := signed(t, claimsFor("user-1"), key)
	otherUser := signed(t, claimsFor("user-2"), key)
	sameIDOtherKey := withHeader(t, signed(t, claimsFor("user-1"), otherKey), map[string]any{"alg": accesstoken.Algorithm, "kid": key.ID(), "typ": "JWT"})
	wrongIssuer := claimsFor("user-1")
	wrongIssuer.Issuer = "https://elsewhere.example.com"
	wrongAudience := claimsFor("user-1")
	wrongAudience.Audience = jwt.ClaimStrings{"service_role"}
	noExpiry := claimsFor("user-1")
	noExpiry.ExpiresAt = nil
	tests := []struct {
		name  string
		value string
	}{
		{name: "signed by an unknown key", value: signed(t, claimsFor("user-1"), otherKey)},
		{name: "unknown key claiming an accepted ID", value: sameIDOtherKey},
		{name: "payload changed after signing", value: withPayload(t, valid, claimsFor("user-2"))},
		{name: "ML-DSA half from another token", value: withForeignHalf(t, valid, otherUser, true)},
		{name: "Ed25519 half from another token", value: withForeignHalf(t, valid, otherUser, false)},
		{name: "ML-DSA half only", value: withSignature(valid, signatureOf(t, valid)[:mldsaSignatureSize])},
		{name: "signature truncated", value: withSignature(valid, signatureOf(t, valid)[:100])},
		{name: "no key ID", value: withHeader(t, valid, map[string]any{"alg": accesstoken.Algorithm, "typ": "JWT"})},
		{name: "HS256 with a shared secret", value: hmacSigned(t, claimsFor("user-1"))},
		{name: "alg none", value: unsigned(t, claimsFor("user-1"))},
		{name: "wrong issuer", value: signed(t, wrongIssuer, key)},
		{name: "wrong audience", value: signed(t, wrongAudience, key)},
		{name: "no expiry", value: signed(t, noExpiry, key)},
		{name: "no subject", value: signed(t, claimsFor(""), key)},
		{name: "not a token", value: "not.a.token"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var claims jwt.RegisteredClaims
			err := verifierAt(t, issuedAt.Add(time.Minute), key).Verify(test.value, &claims)

			require.ErrorIs(t, err, accesstoken.ErrInvalidToken)
		})
	}
}

func TestVerifyRejectsAnExpiredToken(t *testing.T) {
	key := newKey(t, 1)
	value := signed(t, claimsFor("user-1"), key)

	var claims jwt.RegisteredClaims
	err := verifierAt(t, issuedAt.Add(16*time.Minute), key).Verify(value, &claims)

	require.ErrorIs(t, err, accesstoken.ErrInvalidToken)
}

func TestNewVerifierNeedsAtLeastOneKey(t *testing.T) {
	_, err := accesstoken.NewVerifier(nil, testIssuer, time.Now)

	require.ErrorIs(t, err, accesstoken.ErrInvalidKey)
}

func TestNewVerifierRejectsTwoKeysWithTheSameID(t *testing.T) {
	public := newKey(t, 1).Public()

	_, err := accesstoken.NewVerifier([]*accesstoken.PublicKey{public, public}, testIssuer, time.Now)

	require.ErrorIs(t, err, accesstoken.ErrInvalidKey)
}
