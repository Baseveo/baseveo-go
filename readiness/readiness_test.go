package readiness_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/baseveo/baseveo-go/readiness"
)

var errRefused = errors.New("connect to postgres://baseveo_auth:secret@postgres:5432: refused")

func passing(context.Context) error { return nil }

func ask(ctx context.Context, handler http.Handler) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, readiness.Path, nil))
	return recorder
}

func TestTheAnswerNamesWhatIsMissingAndNothingElse(t *testing.T) {
	failing := func(context.Context) error { return errRefused }
	tests := []struct {
		name         string
		checks       []readiness.Check
		expectedCode int
		expectedBody string
	}{
		{
			name:         "nothing to check",
			expectedCode: http.StatusOK,
			expectedBody: `{"service":"auth","status":"ready","version":"v1.2.3"}`,
		},
		{
			name:         "every check passes",
			checks:       []readiness.Check{{Name: "database", Run: passing}, {Name: "files", Run: passing}},
			expectedCode: http.StatusOK,
			expectedBody: `{"service":"auth","status":"ready","version":"v1.2.3","checks":{"database":"ready","files":"ready"}}`,
		},
		{
			name:         "one check fails",
			checks:       []readiness.Check{{Name: "database", Run: failing}, {Name: "files", Run: passing}},
			expectedCode: http.StatusServiceUnavailable,
			expectedBody: `{"service":"auth","status":"unavailable","version":"v1.2.3","checks":{"database":"unavailable","files":"ready"}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := ask(t.Context(), readiness.NewHandler("auth", "v1.2.3", slog.New(slog.DiscardHandler), test.checks...))

			assert.Equal(t, test.expectedCode, recorder.Code)
			assert.JSONEq(t, test.expectedBody, recorder.Body.String())
			assert.Equal(t, "application/json", recorder.Header().Get("Content-Type"))
			assert.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
		})
	}
}

func TestADependencyThatHangsFailsInTwoSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hanging := func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}
		handler := readiness.NewHandler("auth", "dev", slog.New(slog.DiscardHandler),
			readiness.Check{Name: "database", Run: hanging}, readiness.Check{Name: "files", Run: hanging})
		started := time.Now()

		recorder := ask(t.Context(), handler)

		assert.Equal(t, http.StatusServiceUnavailable, recorder.Code)
		assert.Equal(t, 2*time.Second, time.Since(started))
	})
}

func TestManyProbesShareOneRoundOfChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var runs atomic.Int64
		slow := func(context.Context) error {
			runs.Add(1)
			time.Sleep(time.Second)
			return nil
		}
		handler := readiness.NewHandler("auth", "dev", slog.New(slog.DiscardHandler), readiness.Check{Name: "database", Run: slow})

		var probes sync.WaitGroup
		for range 50 {
			probes.Go(func() { ask(t.Context(), handler) })
		}
		probes.Wait()
		together := runs.Load()
		time.Sleep(time.Second)
		ask(t.Context(), handler)

		assert.Equal(t, int64(1), together)
		assert.Equal(t, int64(2), runs.Load(), "an old result is not used again")
	})
}

func TestAProbeThatGoesAwayDoesNotFailTheChecks(t *testing.T) {
	check := func(ctx context.Context) error { return ctx.Err() }
	handler := readiness.NewHandler("auth", "dev", slog.New(slog.DiscardHandler), readiness.Check{Name: "database", Run: check})
	gone, cancel := context.WithCancel(t.Context())
	cancel()

	recorder := ask(gone, handler)

	assert.Equal(t, http.StatusOK, recorder.Code)
}

func TestAnOutageIsLoggedOnceAndEndsByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		down := true
		check := func(context.Context) error {
			if down {
				return errRefused
			}
			return nil
		}
		handler := readiness.NewHandler("auth", "dev", slog.New(slog.NewTextHandler(&logs, nil)), readiness.Check{Name: "database", Run: check})
		codes := make([]int, 0, 5)
		for round := range 5 {
			down = round < 3
			codes = append(codes, ask(t.Context(), handler).Code)
			time.Sleep(time.Second)
		}

		assert.Equal(t, []int{503, 503, 503, 200, 200}, codes)
		assert.Equal(t, 1, strings.Count(logs.String(), `msg="not ready" check=database error=`))
		assert.Equal(t, 1, strings.Count(logs.String(), `msg="ready again" check=database`))
	})
}

func portOf(t *testing.T, server *httptest.Server) string {
	t.Helper()
	address, err := url.Parse(server.URL)
	require.NoError(t, err)
	return address.Port()
}

func TestProbe(t *testing.T) {
	failing := func(context.Context) error { return errRefused }
	tests := []struct {
		name     string
		handler  http.Handler
		expected string
	}{
		{name: "ready", handler: readiness.NewHandler("auth", "dev", slog.New(slog.DiscardHandler))},
		{
			name: "not ready",
			handler: readiness.NewHandler("auth", "dev", slog.New(slog.DiscardHandler),
				readiness.Check{Name: "replication", Run: failing}, readiness.Check{Name: "database", Run: failing}),
			expected: "not ready: status 503, failing: database, replication",
		},
		{name: "a service without the route", handler: http.NotFoundHandler(), expected: "not ready: status 404"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := http.NewServeMux()
			router.Handle("GET "+readiness.Path, test.handler)
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)

			err := readiness.Probe(t.Context(), portOf(t, server))

			if test.expected == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, test.expected)
		})
	}
}

func TestProbeFailsWhenNothingListens(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	require.NoError(t, listener.Close())

	err = readiness.Probe(t.Context(), port)

	require.ErrorContains(t, err, "ask for readiness")
}
