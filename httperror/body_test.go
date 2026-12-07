package httperror_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/baseveo/baseveo-go/httperror"
)

type signUpRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember,omitempty"`
	Attempts int    `json:"attempts"`
	Ignored  string `json:"-"`
}

var decoder = httperror.BodyDecoder{ErrorCode: "invalid_request", MaxBytes: 64 << 10}

func decode(t *testing.T, bodyDecoder httperror.BodyDecoder, body string) (*httptest.ResponseRecorder, signUpRequest, bool) {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/signup", strings.NewReader(body))
	var target signUpRequest
	decoded := bodyDecoder.Decode(recorder, request, &target)
	return recorder, target, decoded
}

func TestReadsAValidBody(t *testing.T) {
	recorder, target, decoded := decode(t, decoder, `{"email":"ada@example.com","password":"secret","attempts":2}`)

	assert.True(t, decoded)
	assert.Equal(t, signUpRequest{Email: "ada@example.com", Password: "secret", Attempts: 2}, target)
	assert.Empty(t, recorder.Body.String())
}

func TestRejectsABodyItCannotRead(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		expected string
	}{
		{
			name:     "syntax error counted in characters",
			body:     `{"email":"é" "password":"x"}`,
			expected: `{"error":"invalid_request","reason":"invalid_json","message":"request body must be a JSON object","parameter":"body","position":14}`,
		},
		{
			name:     "empty body",
			body:     ``,
			expected: `{"error":"invalid_request","reason":"invalid_json","message":"request body must be a JSON object","parameter":"body"}`,
		},
		{
			name:     "array instead of an object",
			body:     `[]`,
			expected: `{"error":"invalid_request","reason":"invalid_json","message":"request body must be a JSON object","parameter":"body"}`,
		},
		{
			name: "mistyped field",
			body: `{"emial":"ada@example.com"}`,
			expected: `{"error":"invalid_request","reason":"unknown_field","message":"unknown field \"emial\"","parameter":"emial",` +
				`"expected":["email","password","remember","attempts"],"suggestion":"email"}`,
		},
		{
			name: "unknown field close to none",
			body: `{"nickname":"ada"}`,
			expected: `{"error":"invalid_request","reason":"unknown_field","message":"unknown field \"nickname\"","parameter":"nickname",` +
				`"expected":["email","password","remember","attempts"]}`,
		},
		{
			name:     "number where a string is expected",
			body:     `{"email":42}`,
			expected: `{"error":"invalid_request","reason":"invalid_field_type","message":"field \"email\" must be a string","parameter":"email"}`,
		},
		{
			name:     "string where a boolean is expected",
			body:     `{"remember":"yes"}`,
			expected: `{"error":"invalid_request","reason":"invalid_field_type","message":"field \"remember\" must be true or false","parameter":"remember"}`,
		},
		{
			name:     "string where a number is expected",
			body:     `{"attempts":"two"}`,
			expected: `{"error":"invalid_request","reason":"invalid_field_type","message":"field \"attempts\" must be a number","parameter":"attempts"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder, _, decoded := decode(t, decoder, test.body)

			assert.False(t, decoded)
			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.JSONEq(t, test.expected, recorder.Body.String())
		})
	}
}

func TestRejectsABodyOverTheLimit(t *testing.T) {
	tests := []struct {
		name     string
		maxBytes int64
		expected string
	}{
		{
			name:     "limit in KiB",
			maxBytes: 1 << 10,
			expected: `{"error":"invalid_query","reason":"body_too_large","message":"request body must not exceed 1 KiB","parameter":"body"}`,
		},
		{
			name:     "limit in MiB",
			maxBytes: 1 << 20,
			expected: `{"error":"invalid_query","reason":"body_too_large","message":"request body must not exceed 1 MiB","parameter":"body"}`,
		},
		{
			name:     "limit in bytes",
			maxBytes: 100,
			expected: `{"error":"invalid_query","reason":"body_too_large","message":"request body must not exceed 100 bytes","parameter":"body"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			small := httperror.BodyDecoder{ErrorCode: "invalid_query", MaxBytes: test.maxBytes}
			body := `{"email":"` + strings.Repeat("a", int(test.maxBytes)) + `"}`

			recorder, _, decoded := decode(t, small, body)

			assert.False(t, decoded)
			assert.Equal(t, http.StatusRequestEntityTooLarge, recorder.Code)
			assert.JSONEq(t, test.expected, recorder.Body.String())
		})
	}
}
