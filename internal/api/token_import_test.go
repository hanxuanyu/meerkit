package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"meerkit/internal/auth"
	"meerkit/internal/runtimeconfig"
	"meerkit/internal/store"
)

func TestCreateAPITokenAfterImportIntoFreshInstance(t *testing.T) {
	for _, includeData := range []bool{false, true} {
		name := "configuration"
		if includeData {
			name = "business backup"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			newInstance := func() *APIServer {
				// Use the same initialization path as RunServer, with an empty directory.
				database, err := store.Open(ctx, store.Options{Type: store.DatabaseSQLite, DataDir: t.TempDir(), AutoMigrate: true})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { database.Close() })
				manager, err := runtimeconfig.New(ctx, database)
				if err != nil {
					t.Fatal(err)
				}
				return &APIServer{store: database, runtime: manager, auth: auth.NewService(database, time.Hour)}
			}
			source, target := newInstance(), newInstance()
			body, err := json.Marshal(map[string]any{"data": includeData, "monitors": true})
			if err != nil {
				t.Fatal(err)
			}
			exported := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(exported)
			c.Request = httptest.NewRequest(http.MethodPost, "/export", strings.NewReader(string(body)))
			source.exportConfiguration(c)
			if exported.Code != http.StatusOK {
				t.Fatalf("export failed: %d %s", exported.Code, exported.Body.String())
			}
			imported := httptest.NewRecorder()
			c, _ = gin.CreateTestContext(imported)
			c.Request = configImportRequestForTest(t, "/import", exported.Body.Bytes(), "replace", "", true)
			target.importConfiguration(c)
			if imported.Code != http.StatusOK {
				t.Fatalf("import failed: %d %s", imported.Code, imported.Body.String())
			}
			created := httptest.NewRecorder()
			c, _ = gin.CreateTestContext(created)
			c.Request = httptest.NewRequest(http.MethodPost, "/tokens", strings.NewReader(`{"name":"After import","type":"rest","scopes":["api:read"]}`))
			c.Request.Header.Set("Content-Type", "application/json")
			target.createToken(c)
			if created.Code != http.StatusCreated {
				t.Fatalf("create token after import failed: %d %s", created.Code, created.Body.String())
			}
			var response struct {
				Token string `json:"token"`
			}
			if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if _, err := target.auth.AuthenticateToken(ctx, response.Token); err != nil {
				t.Fatalf("token created after import is unusable: %v", err)
			}
		})
	}
}
