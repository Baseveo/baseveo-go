package httperror_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/baseveo/baseveo-go/httperror"
)

func TestWritesAnErrorAsJSON(t *testing.T) {
	tests := []struct {
		name     string
		response httperror.Response
		expected string
	}{
		{
			name:     "only the fields every error has",
			response: httperror.Response{Error: "internal_error", Message: "internal error"},
			expected: `{"error":"internal_error","message":"internal error"}`,
		},
		{
			name: "every field of the error format",
			response: httperror.Response{
				Error: "invalid_request", Reason: "unknown_field", Message: "unknown field", Parameter: "emial",
				Position: 3, Expected: []string{"email"}, Suggestion: "email",
			},
			expected: `{"error":"invalid_request","reason":"unknown_field","message":"unknown field","parameter":"emial",` +
				`"position":3,"expected":["email"],"suggestion":"email"}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()

			httperror.Write(recorder, http.StatusBadRequest, test.response)

			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.JSONEq(t, test.expected, recorder.Body.String())
		})
	}
}

func TestForbidsBrowsersFromSniffingAnError(t *testing.T) {
	recorder := httptest.NewRecorder()

	httperror.Write(recorder, http.StatusNotFound, httperror.Response{Error: "not_found", Message: "<script>"})

	assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
}

func TestKeepsTheHeadersTheServiceSetBeforeWriting(t *testing.T) {
	recorder := httptest.NewRecorder()
	recorder.Header().Set("Cache-Control", "no-store")

	httperror.Write(recorder, http.StatusUnauthorized, httperror.Response{Error: "invalid_token", Message: "expired"})

	assert.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
}
