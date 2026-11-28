package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errorFieldsLogger keeps the fields of every Warn/Error call.
type errorFieldsLogger struct{ fields [][]any }

func (r *errorFieldsLogger) Debug(context.Context, string, ...any) {}
func (r *errorFieldsLogger) Info(context.Context, string, ...any)  {}
func (r *errorFieldsLogger) Warn(_ context.Context, _ string, kv ...any) {
	r.fields = append(r.fields, kv)
}
func (r *errorFieldsLogger) Error(_ context.Context, _ string, kv ...any) {
	r.fields = append(r.fields, kv)
}
func (r *errorFieldsLogger) Fatal(context.Context, string, ...any) {}

func logged(t *testing.T, log *errorFieldsLogger) string {
	t.Helper()
	require.NotEmpty(t, log.fields)
	return fmt.Sprint(log.fields)
}

func TestErrorLogsRedactPrivatePaths(t *testing.T) {
	RegisterPrivateLogPaths("/media/images/", "/posts/images")
	const imageID = "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11"

	for _, tc := range []struct{ route, path string }{
		{"/media/images/:id/:variant", "/media/images/" + imageID + "/thumb"},
		{"/posts/images/:id", "/posts/images/" + imageID},
	} {
		t.Run(tc.route, func(t *testing.T) {
			log := &errorFieldsLogger{}
			e := echo.New()
			e.HTTPErrorHandler = ErrorHandler(log, "", false)
			e.GET(tc.route, func(c echo.Context) error {
				c.Set("username", "alice")
				return errors.New("boom")
			})
			e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tc.path, nil))

			out := logged(t, log)
			assert.NotContains(t, out, imageID, "image IDs must not be logged")
			assert.NotContains(t, out, "alice", "usernames must not be logged for image routes")
			assert.Contains(t, out, tc.route, "the route template replaces the raw path")
		})
	}
}

func TestErrorLogsKeepOtherPathsAndUsers(t *testing.T) {
	RegisterPrivateLogPaths("/media/images/")
	log := &errorFieldsLogger{}
	e := echo.New()
	e.HTTPErrorHandler = ErrorHandler(log, "", false)
	e.GET("/posts/:id", func(c echo.Context) error {
		c.Set("username", "alice")
		return errors.New("boom")
	})
	e.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/posts/42", nil))

	out := logged(t, log)
	assert.Contains(t, out, "/posts/42")
	assert.Contains(t, out, "alice")
	assert.False(t, strings.Contains(out, "[redacted]"))
}

func TestRegisterPrivateLogPathsIsIdempotent(t *testing.T) {
	RegisterPrivateLogPaths("/x-test/", "/x-test/")
	count := 0
	privateLogPathsMu.RLock()
	for _, p := range privateLogPaths {
		if p == "/x-test/" {
			count++
		}
	}
	privateLogPathsMu.RUnlock()
	assert.Equal(t, 1, count)
	assert.True(t, isPrivateLogPath("/x-test/abc"))
	assert.False(t, isPrivateLogPath("/x-testing"))
}
