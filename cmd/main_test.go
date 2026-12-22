package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	metricsadapter "github.com/billykore/project-one/internal/operations/adapters/metrics"
	operationsapi "github.com/billykore/project-one/internal/operations/api"
	"github.com/labstack/echo/v4"
)

// newMetricsRouteForTest mounts the real metrics route with credentials read
// from a mounted secret file, mirroring the Compose deployment.
func newMetricsRouteForTest(t *testing.T, username, secret string) *echo.Echo {
	t.Helper()

	secretPath := filepath.Join(t.TempDir(), "metrics-password")
	if err := os.WriteFile(secretPath, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}

	credential, err := metricsadapter.LoadCredential(username, secretPath)
	if err != nil {
		t.Fatalf("LoadCredential returned %v, want nil", err)
	}

	recorder := metricsadapter.NewPrometheus()
	recorder.ObserveRequest(context.Background(), "GET", "/posts/:id", "2xx")

	e := echo.New()
	operationsapi.RegisterMetricsRoute(e, recorder.Handler(credential))
	return e
}

func requestMetrics(t *testing.T, e *echo.Echo, username, password string) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	if username != "" || password != "" {
		request.SetBasicAuth(username, password)
	}

	response := httptest.NewRecorder()
	e.ServeHTTP(response, request)
	return response
}

func TestMetricsRouteRejectsRequestsWithoutCredentials(t *testing.T) {
	e := newMetricsRouteForTest(t, "projectone-metrics", "mounted-secret")

	anonymous := requestMetrics(t, e, "", "")
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d for a request without credentials", anonymous.Code, http.StatusUnauthorized)
	}
	if strings.Contains(anonymous.Body.String(), "projectone_http_requests_total") {
		t.Fatalf("unauthenticated response leaked measurements: %s", anonymous.Body.String())
	}
}

func TestMetricsRouteRejectsInvalidCredentials(t *testing.T) {
	e := newMetricsRouteForTest(t, "projectone-metrics", "mounted-secret")

	tests := []struct {
		name     string
		username string
		password string
	}{
		{name: "wrong password", username: "projectone-metrics", password: "wrong-secret"},
		{name: "wrong username", username: "not-the-metrics-user", password: "mounted-secret"},
		{name: "empty password", username: "projectone-metrics", password: " "},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := requestMetrics(t, e, test.username, test.password)
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
			}
			if strings.Contains(response.Body.String(), "projectone_http_requests_total") {
				t.Fatalf("rejected response leaked measurements: %s", response.Body.String())
			}
		})
	}
}

func TestMetricsRouteServesMeasurementsWithValidCredentials(t *testing.T) {
	e := newMetricsRouteForTest(t, "projectone-metrics", "mounted-secret")

	response := requestMetrics(t, e, "projectone-metrics", "mounted-secret")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}

	body := response.Body.String()
	for _, expected := range []string{
		"projectone_http_requests_total",
		`route="/posts/:id"`,
		"process_start_time_seconds",
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("exposition is missing %q:\n%s", expected, body)
		}
	}
}

func TestMetricsRouteRejectsEveryRequestWhenMonitoringIsUnconfigured(t *testing.T) {
	credential, err := metricsadapter.LoadCredential("", "")
	if err != nil || credential != nil {
		t.Fatalf("LoadCredential with monitoring disabled = (%v, %v), want (nil, nil)", credential, err)
	}

	e := echo.New()
	operationsapi.RegisterMetricsRoute(e, metricsadapter.NewPrometheus().Handler(credential))

	response := requestMetrics(t, e, "", "")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}

	// Even a well-formed credential must not work when none is configured.
	response = requestMetrics(t, e, "projectone-metrics", "mounted-secret")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d without configured monitoring credentials", response.Code, http.StatusUnauthorized)
	}
}

func TestCheckStatus(t *testing.T) {
	t.Run("returns nil when status endpoint responds 200 OK", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/status" {
				t.Fatalf("path = %q, want /status", r.URL.Path)
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		if err := checkStatus(context.Background(), srv.URL+"/status"); err != nil {
			t.Fatalf("checkStatus returned %v, want nil", err)
		}
	})

	t.Run("returns error when status endpoint responds non-200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer srv.Close()

		if err := checkStatus(context.Background(), srv.URL+"/status"); err == nil {
			t.Fatal("checkStatus returned nil, want error for 503 response")
		}
	})

	t.Run("returns error when endpoint is unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NewServeMux())
		url := srv.URL + "/status"
		srv.Close()

		if err := checkStatus(context.Background(), url); err == nil {
			t.Fatal("checkStatus returned nil, want error for closed server")
		}
	})
}

func TestRunHealthcheck(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("split listener address: %v", err)
	}

	t.Run("exits 0 silently when ready", func(t *testing.T) {
		var stderr bytes.Buffer
		if code := runHealthcheck(port, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("code = %d, stderr = %q, want 0 and no output", code, stderr.String())
		}
	})

	t.Run("exits 1 and reports the cause when not ready", func(t *testing.T) {
		status = http.StatusServiceUnavailable
		var stderr bytes.Buffer
		if code := runHealthcheck(port, &stderr); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if want := "healthcheck failed: unexpected status code: 503\n"; stderr.String() != want {
			t.Fatalf("stderr = %q, want %q", stderr.String(), want)
		}
	})
}
