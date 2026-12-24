package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"meerkit/internal/app"
	"meerkit/internal/auth"
	"meerkit/internal/store"
)

func TestPublicDocumentationRoutes(t *testing.T) {
	previous := frontendFS
	t.Cleanup(func() { SetFrontendFS(previous) })
	SetFrontendFS(fstest.MapFS{
		"index.html":                      {Data: []byte("management application")},
		"docs/index.html":                 {Data: []byte("public documentation")},
		"docs/guide/getting-started.html": {Data: []byte("getting started")},
		"docs/assets/app.js":              {Data: []byte("console.log('docs')")},
		"docs/assets/_search.js":          {Data: []byte("local search")},
	})
	database, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	service := auth.NewService(database, time.Hour)
	if _, err := service.Setup(context.Background(), "documentation-test-access-key"); err != nil {
		t.Fatal(err)
	}
	server := &APIServer{store: database, auth: service, config: app.DefaultConfig()}
	handler := server.Router()
	for _, tc := range []struct {
		method, path string
		status       int
		body         string
	}{
		{"GET", "/docs", 308, ""},
		{"GET", "/docs/", 200, "public documentation"},
		{"GET", "/docs/guide/getting-started", 200, "getting started"},
		{"GET", "/docs/guide/getting-started.html", 200, "getting started"},
		{"GET", "/docs/assets/app.js", 200, "console.log('docs')"},
		{"GET", "/docs/assets/_search.js", 200, "local search"},
		{"HEAD", "/docs/guide/getting-started", 200, ""},
		{"GET", "/docs/missing-page", 404, ""},
		{"GET", "/docs/assets/missing.js", 404, ""},
		{"GET", "/docs/../index.html", 404, ""},
		{"GET", "/docs/%2e%2e/index.html", 404, ""},
		{"POST", "/docs/", 405, ""},
		{"GET", "/api/v1/monitors", 401, ""},
		{"GET", "/", 200, "management application"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
			if response.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", response.Code, tc.status, response.Body.String())
			}
			if tc.body != "" && !strings.Contains(response.Body.String(), tc.body) {
				t.Fatalf("missing body %q: %s", tc.body, response.Body.String())
			}
			if tc.status == 404 && strings.Contains(response.Body.String(), "management application") {
				t.Fatal("docs fell back to management SPA")
			}
			if tc.method == "HEAD" && response.Body.Len() != 0 {
				t.Fatal("HEAD returned a body")
			}
			if tc.path == "/docs" && response.Header().Get("Location") != "/docs/" {
				t.Fatal("missing canonical redirect")
			}
		})
	}
}

func TestDocumentationUnavailableDoesNotServeManagementUI(t *testing.T) {
	previous := frontendFS
	t.Cleanup(func() { SetFrontendFS(previous) })
	SetFrontendFS(fstest.MapFS{"index.html": {Data: []byte("management application")}})
	response := httptest.NewRecorder()
	serveDocumentation(response, httptest.NewRequest("GET", "/docs/", nil))
	if response.Code != 404 {
		t.Fatalf("missing docs status = %d", response.Code)
	}
}
