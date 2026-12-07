package requestid_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/requestid"
)

func seenID(t *testing.T, headerValue string, present bool) string {
	t.Helper()
	var seen string
	next := http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		seen = requestid.FromContext(request.Context())
	})
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	if present {
		request.Header.Set(requestid.Header, headerValue)
	}

	requestid.Middleware(next).ServeHTTP(httptest.NewRecorder(), request)

	return seen
}

func TestTheMiddlewareKeepsTheGatewaysID(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		present  bool
		expected string
	}{
		{name: "gateway ID", value: "QJ5W2ZLNOJ2GK43UNFXW4ZDBMV", present: true, expected: "QJ5W2ZLNOJ2GK43UNFXW4ZDBMV"},
		{name: "no header", present: false, expected: ""},
		{name: "line break", value: "abc\nfake log line", present: true, expected: ""},
		{name: "too long", value: string(bytes.Repeat([]byte("a"), 65)), present: true, expected: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			id := seenID(t, test.value, test.present)

			assert.Equal(t, test.expected, id)
		})
	}
}

func logLine(ctx context.Context, t *testing.T, logger func(*slog.Logger) *slog.Logger) map[string]any {
	t.Helper()
	var output bytes.Buffer
	base := slog.New(requestid.LogHandler(slog.NewJSONHandler(&output, nil)))

	logger(base).ErrorContext(ctx, "request failed", "path", "/todos")

	var line map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &line))
	return line
}

func TestLogLinesCarryTheRequestID(t *testing.T) {
	ctx := requestid.WithID(context.Background(), "QJ5W2ZLNOJ2GK43UNFXW4ZDBMV")

	line := logLine(ctx, t, func(logger *slog.Logger) *slog.Logger { return logger })

	assert.Equal(t, "QJ5W2ZLNOJ2GK43UNFXW4ZDBMV", line["request_id"])
	assert.Equal(t, "/todos", line["path"])
}

func TestDerivedLoggersCarryTheRequestIDToo(t *testing.T) {
	ctx := requestid.WithID(context.Background(), "QJ5W2ZLNOJ2GK43UNFXW4ZDBMV")

	line := logLine(ctx, t, func(logger *slog.Logger) *slog.Logger { return logger.With("service", "rest") })

	assert.Equal(t, "QJ5W2ZLNOJ2GK43UNFXW4ZDBMV", line["request_id"])
	assert.Equal(t, "rest", line["service"])
}

func TestLogLinesOutsideARequestHaveNoRequestID(t *testing.T) {
	line := logLine(context.Background(), t, func(logger *slog.Logger) *slog.Logger { return logger })

	assert.NotContains(t, line, "request_id")
}
