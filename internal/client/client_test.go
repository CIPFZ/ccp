package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeAdminHandler is a minimal admin API server for testing the client.
func fakeAdminHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch r.URL.Path {
	case "/admin/health":
		json.NewEncoder(w).Encode(HealthResponse{Status: "ok", Version: "1.0.0"})
	case "/admin/models":
		json.NewEncoder(w).Encode(ModelsResponse{
			Providers: map[string]ProviderInfo{
				"openai": {Type: "openai-compatible", BaseURL: "https://api.openai.com", Models: []string{"gpt-5.5"}},
			},
			Aliases: map[string]AliasInfo{
				"opus": {Provider: "openai", Model: "gpt-5.5"},
			},
		})
	case "/admin/aliases":
		if r.Method == http.MethodPost {
			var req struct {
				Alias    string `json:"alias"`
				Provider string `json:"provider"`
				Model    string `json:"model"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Alias == "" || req.Provider == "" || req.Model == "" {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(errorResponse{Error: "alias, provider, and model are required"})
				return
			}
			if req.Provider == "unknown" {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(errorResponse{Error: "provider \"unknown\" not configured"})
				return
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(AliasInfo{Provider: req.Provider, Model: req.Model})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "/admin/aliases/test-alias":
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "/admin/aliases/nonexistent":
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(errorResponse{Error: "alias \"nonexistent\" not found"})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "/admin/reload":
		if r.Method == http.MethodPost {
			json.NewEncoder(w).Encode(ReloadResponse{Status: "reloaded", Providers: 1, Aliases: 1})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "/admin/providers":
		if r.Method == http.MethodPost {
			var req struct {
				Name    string `json:"name"`
				Type    string `json:"type"`
				BaseURL string `json:"base_url"`
				APIKey  string `json:"api_key"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.Name == "" || req.Type == "" || req.BaseURL == "" || req.APIKey == "" {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(errorResponse{Error: "name, type, base_url, and api_key are required"})
				return
			}
			if req.Type != "openai-compatible" && req.Type != "anthropic-compatible" {
				w.WriteHeader(http.StatusBadRequest)
				json.NewEncoder(w).Encode(errorResponse{Error: "unknown provider type"})
				return
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(AddProviderResponse{Name: req.Name, Type: req.Type, BaseURL: req.BaseURL})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "/admin/providers/test-provider":
		if r.Method == http.MethodDelete {
			json.NewEncoder(w).Encode(DeleteProviderResponse{Name: "test-provider", CleanedAliases: []string{"alias1"}})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "/admin/providers/nonexistent":
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(errorResponse{Error: "provider \"nonexistent\" not found"})
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newTestServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(fakeAdminHandler))
}

func TestClientHealth(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	resp, err := c.Health()
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "ok" {
		t.Fatalf("status=%q", resp.Status)
	}
}

func TestClientListModels(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	resp, err := c.ListModels()
	if err != nil {
		t.Fatal(err)
	}
	if resp.Providers["openai"].Type != "openai-compatible" {
		t.Fatalf("providers=%+v", resp.Providers)
	}
	if resp.Aliases["opus"].Provider != "openai" {
		t.Fatalf("aliases=%+v", resp.Aliases)
	}
}

func TestClientAddAlias(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	if err := c.AddAlias("fast", "openai", "gpt-4o-mini"); err != nil {
		t.Fatal(err)
	}
}

func TestClientAddAliasInvalidProvider(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	err := c.AddAlias("fast", "unknown", "gpt-4o-mini")
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestClientDeleteAlias(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	if err := c.DeleteAlias("test-alias"); err != nil {
		t.Fatal(err)
	}
}

func TestClientDeleteAliasNotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	err := c.DeleteAlias("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent alias")
	}
}

func TestClientReload(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	resp, err := c.Reload()
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != "reloaded" {
		t.Fatalf("status=%q", resp.Status)
	}
}

func TestClientConnectionRefused(t *testing.T) {
	c := NewAdminClient("http://127.0.0.1:19999")
	_, err := c.Health()
	if err == nil {
		t.Fatal("expected connection error")
	}
}

func TestClientAddProvider(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	resp, err := c.AddProvider("openai", "openai-compatible", "https://api.openai.com", "sk-test", "", 16)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Name != "openai" {
		t.Fatalf("name=%q", resp.Name)
	}
}

func TestClientAddProviderInvalidType(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	_, err := c.AddProvider("bad", "unknown", "https://x.com", "sk", "", 16)
	if err == nil {
		t.Fatal("expected error for unknown type")
	}
}

func TestClientDeleteProvider(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	resp, err := c.DeleteProvider("test-provider")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Name != "test-provider" {
		t.Fatalf("name=%q", resp.Name)
	}
	if len(resp.CleanedAliases) != 1 || resp.CleanedAliases[0] != "alias1" {
		t.Fatalf("cleaned=%v", resp.CleanedAliases)
	}
}

func TestClientDeleteProviderNotFound(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := NewAdminClient(srv.URL)
	_, err := c.DeleteProvider("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent provider")
	}
}
