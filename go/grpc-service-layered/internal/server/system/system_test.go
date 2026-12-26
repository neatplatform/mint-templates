package system

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSystemServer(t *testing.T) {
	createHandler := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}
	}

	s := New(":9090",
		createHandler("health"),
		createHandler("metrics"),
	)

	assert.Equal(t, "system-server", s.String())

	ss, ok := s.(*systemServer)
	assert.True(t, ok)

	routes := []struct {
		path         string
		expectedBody string
	}{
		{"/live", ""},
		{"/ready", "health"},
		{"/metrics", "metrics"},
	}

	methods := []struct {
		method         string
		expectedStatus int
	}{
		{http.MethodGet, http.StatusOK},
		{http.MethodHead, http.StatusOK},
		{http.MethodPost, http.StatusMethodNotAllowed},
		{http.MethodPut, http.StatusMethodNotAllowed},
		{http.MethodPatch, http.StatusMethodNotAllowed},
		{http.MethodDelete, http.StatusMethodNotAllowed},
		{http.MethodOptions, http.StatusMethodNotAllowed},
	}

	for _, r := range routes {
		for _, m := range methods {
			t.Run(m.method+" "+r.path, func(t *testing.T) {
				rec := httptest.NewRecorder()
				ss.Handler.ServeHTTP(rec, httptest.NewRequest(m.method, r.path, nil))

				assert.Equal(t, m.expectedStatus, rec.Code)

				if m.expectedStatus == http.StatusOK {
					assert.Equal(t, r.expectedBody, rec.Body.String())
				}
			})
		}
	}
}
