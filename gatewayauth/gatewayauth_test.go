package gatewayauth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/gatewayauth"
)

const secret = "rest-secret-rest-secret-rest-secret-01" //nolint:gosec // test fixture, not a real credential

// served records whether the wrapped handler ran and what secret header it saw.
type served struct {
	called     bool
	seenSecret string
}

func guarded(t *testing.T) (http.Handler, *served) {
	t.Helper()
	guard, err := gatewayauth.New(secret)
	require.NoError(t, err)
	record := &served{}
	return guard.Wrap(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		record.called = true
		record.seenSecret = request.Header.Get(gatewayauth.SecretHeader)
		writer.WriteHeader(http.StatusOK)
	})), record
}

func TestNewRefusesAShortSecret(t *testing.T) {
	_, err := gatewayauth.New("short")

	assert.ErrorIs(t, err, gatewayauth.ErrWeakSecret)
}

func TestNewRefusesTheExampleSecret(t *testing.T) {
	tests := []string{
		"change-me-to-the-rest-service-secret-32-bytes",
		"CHANGE-ME-to-the-rest-service-secret-32-bytes",
		"a-secret-that-says-Change-Me-in-the-middle-32",
	}
	for _, value := range tests {
		t.Run(value, func(t *testing.T) {
			_, err := gatewayauth.New(value)

			assert.ErrorIs(t, err, gatewayauth.ErrPlaceholderSecret)
		})
	}
}

func TestIsPlaceholderRecognizesTheExampleValues(t *testing.T) {
	tests := []struct {
		value    string
		expected bool
	}{
		{value: "change-me", expected: true},
		{value: "Change-Me-to-a-public-key-of-at-least-32-bytes", expected: true},
		{value: secret, expected: false},
		{value: "", expected: false},
	}
	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			assert.Equal(t, test.expected, gatewayauth.IsPlaceholder(test.value))
		})
	}
}

func TestARequestCarryingTheSecretReachesTheService(t *testing.T) {
	handler, record := guarded(t)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/todos", nil)
	request.Header.Set(gatewayauth.SecretHeader, secret)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	assert.Equal(t, http.StatusOK, response.Code)
	assert.True(t, record.called)
}

func TestTheServiceNeverSeesTheSecret(t *testing.T) {
	handler, record := guarded(t)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/todos", nil)
	request.Header.Set(gatewayauth.SecretHeader, secret)

	handler.ServeHTTP(httptest.NewRecorder(), request)

	assert.Empty(t, record.seenSecret)
}

func TestARequestWithoutTheRightSecretIsRefused(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
	}{
		{name: "no secret"},
		{name: "empty secret", headers: []string{""}},
		{name: "wrong secret", headers: []string{"meta-secret-meta-secret-meta-secret-01"}},
		{name: "secret with extra characters", headers: []string{secret + "x"}},
		{name: "secret sent twice", headers: []string{secret, secret}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, record := guarded(t)
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/todos", nil)
			for _, value := range test.headers {
				request.Header.Add(gatewayauth.SecretHeader, value)
			}
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			assert.Equal(t, http.StatusUnauthorized, response.Code)
			assert.JSONEq(t, `{"error":"missing_identity","message":"requests must come through the gateway"}`, response.Body.String())
			assert.False(t, record.called)
		})
	}
}
