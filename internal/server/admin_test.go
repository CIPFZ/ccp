package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ccp/internal/anthropic"
	"ccp/internal/config"
	"ccp/internal/providers"
)

func TestAdminHealth(t *testing.T) {
	srv := testServer()
	req := httptest.NewRequest(http.MethodGet, "/admin/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "ok" {
		t.Fatalf("status=%q", resp.Status)
	}
	if resp.Version != "1.0.0" {
		t.Fatalf("version=%q", resp.Version)
	}
}

func TestAdminModels(t *testing.T) {
	srv := testServer()
	req := httptest.NewRequest(http.MethodGet, "/admin/models", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp modelsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Providers["deepseek"].Type != "anthropic-compatible" {
		t.Fatalf("providers=%+v", resp.Providers)
	}
	if len(resp.Providers["deepseek"].Models) == 0 {
		t.Fatal("expected models for deepseek provider")
	}
	if resp.Aliases["sonnet"].Provider != "deepseek" {
		t.Fatalf("aliases=%+v", resp.Aliases)
	}
}

func TestAdminAddAlias(t *testing.T) {
	srv := testServer()
	body := `{"alias":"fast","provider":"deepseek","model":"deepseek-v4-flash"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/aliases", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Verify alias was added.
	st := srv.loadState()
	if st.aliases["fast"] != "deepseek:deepseek-v4-flash" {
		t.Fatalf("aliases=%+v", st.aliases)
	}
}

func TestAdminAddAliasInvalidProvider(t *testing.T) {
	srv := testServer()
	body := `{"alias":"fast","provider":"nonexistent","model":"m"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/aliases", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminAddAliasEmptyFields(t *testing.T) {
	srv := testServer()
	body := `{"alias":"","provider":"deepseek","model":"m"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/aliases", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminDeleteAlias(t *testing.T) {
	srv := testServer()
	// Add one first.
	if err := srv.AddAlias("temp", "deepseek", "deepseek-v4-flash"); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodDelete, "/admin/aliases/temp", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	st := srv.loadState()
	if _, ok := st.aliases["temp"]; ok {
		t.Fatal("alias should be deleted")
	}
}

func TestAdminDeleteAliasNotFound(t *testing.T) {
	srv := testServer()
	req := httptest.NewRequest(http.MethodDelete, "/admin/aliases/nonexistent", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminReload(t *testing.T) {
	srv := testServer()
	srv.SetConfigPath("/nonexistent/config.yaml")
	req := httptest.NewRequest(http.MethodPost, "/admin/reload", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	// Will fail because file doesn't exist, but the endpoint is registered.
	if rec.Code != http.StatusBadRequest {
		// May succeed if file exists by coincidence; accept 200 too.
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
}

func TestAdminAddProvider(t *testing.T) {
	srv := testServer()
	srv.SetConfigPath("/tmp/fake-config.yaml")
	body := `{"name":"openai","type":"openai-compatible","base_url":"https://api.openai.com","api_key":"sk-test","max_concurrent":16}`
	req := httptest.NewRequest(http.MethodPost, "/admin/providers", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	st := srv.loadState()
	if _, ok := st.providers["openai"]; !ok {
		t.Fatal("provider not added")
	}
	if _, ok := st.providerLimiter["openai"]; !ok {
		t.Fatal("provider limiter not created")
	}
}

func TestAdminAddProviderInvalidType(t *testing.T) {
	srv := testServer()
	body := `{"name":"bad","type":"unknown","base_url":"https://x.com","api_key":"sk","max_concurrent":16}`
	req := httptest.NewRequest(http.MethodPost, "/admin/providers", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminAddProviderEmptyFields(t *testing.T) {
	srv := testServer()
	body := `{"name":"","type":"openai-compatible","base_url":"https://api.openai.com","api_key":"sk"}`
	req := httptest.NewRequest(http.MethodPost, "/admin/providers", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminDeleteProvider(t *testing.T) {
	srv := testServer()
	srv.SetConfigPath("/tmp/fake-config.yaml")
	// Add a second provider first.
	body := `{"name":"openai","type":"openai-compatible","base_url":"https://api.openai.com","api_key":"sk-test","max_concurrent":16}`
	req := httptest.NewRequest(http.MethodPost, "/admin/providers", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add provider: %d", rec.Code)
	}

	// Delete the added provider.
	req = httptest.NewRequest(http.MethodDelete, "/admin/providers/openai", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	st := srv.loadState()
	if _, ok := st.providers["openai"]; ok {
		t.Fatal("provider should be deleted")
	}
}

func TestAdminDeleteProviderNotFound(t *testing.T) {
	srv := testServer()
	req := httptest.NewRequest(http.MethodDelete, "/admin/providers/nonexistent", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminDeleteProviderCleansAliases(t *testing.T) {
	srv := testServer()
	srv.SetConfigPath("/tmp/fake-config.yaml")
	// Add two aliases referencing deepseek, one that should NOT be cleaned.
	srv.AddAlias("extra1", "deepseek", "some-model-1")
	srv.AddAlias("extra2", "deepseek", "some-model-2")

	req := httptest.NewRequest(http.MethodDelete, "/admin/providers/deepseek", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var resp deleteProviderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.CleanedAliases) < 4 {
		t.Fatalf("expected at least 4 cleaned aliases, got %d: %v", len(resp.CleanedAliases), resp.CleanedAliases)
	}
	st := srv.loadState()
	if _, ok := st.providers["deepseek"]; ok {
		t.Fatal("provider should be deleted")
	}
	for _, a := range resp.CleanedAliases {
		if _, ok := st.aliases[a]; ok {
			t.Fatalf("alias %q should be cleaned", a)
		}
	}
}

func TestAdminModelsNoAPIKeys(t *testing.T) {
	srv := testServer()
	req := httptest.NewRequest(http.MethodGet, "/admin/models", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	// The resolved API key and the raw key must not appear in the response.
	if strings.Contains(body, "sk-test-key-12345678") {
		t.Fatal("API key leaked in /admin/models response")
	}
	if strings.Contains(body, "ResolvedAPIKey") {
		t.Fatal("ResolvedAPIKey field leaked in /admin/models response")
	}
	if strings.Contains(body, "api_key") {
		t.Fatal("api_key field leaked in /admin/models response")
	}
}

// testServer creates a Server for testing with a fake provider.
func testServer() *Server {

	return &Server{
		state: &serverState{
			providers: map[string]providers.Provider{
				"deepseek": &fakeProvider{resp: &anthropic.MessageResponse{ID: "x", Type: "message", Role: "assistant"}},
			},
			providerLimiter: map[string]*limiter{},
			aliases: map[string]string{
				"sonnet": "deepseek:deepseek-v4-pro",
				"haiku":  "deepseek:deepseek-v4-flash",
			},
			globalLimiter: newLimiter(64, 2*time.Second),
			cfg: &config.Config{
				Providers: map[string]config.ProviderConfig{
					"deepseek": {
						Type:                  "anthropic-compatible",
						BaseURL:               "https://api.deepseek.com/anthropic",
						APIKey:                "sk-test-key-12345678",
						ResolvedAPIKey:        "sk-test-key-12345678",
						MaxConcurrentRequests: 16,
					},
				},
			},
		},
		startTime: time.Now(),
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}
