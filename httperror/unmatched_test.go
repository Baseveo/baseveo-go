package httperror_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/baseveo/baseveo-go/httperror"
)

func newRouter() *http.ServeMux {
	router := http.NewServeMux()
	router.HandleFunc("GET /todos", func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
	})
	router.HandleFunc("POST /todos", func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusCreated)
	})
	return router
}

func TestAnswersARequestNoRouteServesInJSON(t *testing.T) {
	tests := []struct {
		name          string
		method        string
		path          string
		options       []httperror.UnmatchedOption
		expectedCode  int
		expectedAllow string
		expectedBody  string
	}{
		{
			name:         "unknown path",
			method:       http.MethodGet,
			path:         "/invoices",
			expectedCode: http.StatusNotFound,
			expectedBody: `{"error":"not_found","reason":"unknown_route","message":"no route GET /invoices"}`,
		},
		{
			name:         "unknown path on a service that lists its routes",
			method:       http.MethodGet,
			path:         "/socket",
			options:      []httperror.UnmatchedOption{httperror.ExpectedRoutes("/websocket")},
			expectedCode: http.StatusNotFound,
			expectedBody: `{"error":"not_found","reason":"unknown_route","message":"no route GET /socket","expected":["/websocket"]}`,
		},
		{
			name:          "method the path does not accept",
			method:        http.MethodDelete,
			path:          "/todos",
			expectedCode:  http.StatusMethodNotAllowed,
			expectedAllow: "GET, HEAD, POST",
			expectedBody: `{"error":"method_not_allowed","message":"DELETE is not accepted on /todos",` +
				`"expected":["GET","HEAD","POST"]}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := httperror.WithJSONErrors(newRouter(), test.options...)
			recorder := httptest.NewRecorder()

			handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), test.method, test.path, nil))

			assert.Equal(t, test.expectedCode, recorder.Code)
			assert.Equal(t, test.expectedAllow, recorder.Header().Get("Allow"))
			assert.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
			assert.JSONEq(t, test.expectedBody, recorder.Body.String())
		})
	}
}

func TestLetsTheRouterServeWhatItCanServe(t *testing.T) {
	tests := []struct {
		name         string
		method       string
		path         string
		expectedCode int
	}{
		{name: "matched route", method: http.MethodPost, path: "/todos", expectedCode: http.StatusCreated},
		{name: "path to clean up", method: http.MethodGet, path: "/x/../todos", expectedCode: http.StatusTemporaryRedirect},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := httperror.WithJSONErrors(newRouter())
			recorder := httptest.NewRecorder()

			handler.ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), test.method, test.path, nil))

			assert.Equal(t, test.expectedCode, recorder.Code)
		})
	}
}
