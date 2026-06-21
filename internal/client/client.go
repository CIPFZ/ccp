package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// DefaultBaseURL is the default address of the CCP admin API.
const DefaultBaseURL = "http://127.0.0.1:8787"

// AdminClient provides methods for interacting with the CCP admin API.
type AdminClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewAdminClient creates a new admin API client.
func NewAdminClient(baseURL string) *AdminClient {
	return &AdminClient{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// HealthResponse is the response from GET /admin/health.
type HealthResponse struct {
	Status     string `json:"status"`
	Version    string `json:"version"`
	ConfigPath string `json:"config_path"`
	Providers  int    `json:"providers"`
	Aliases    int    `json:"aliases"`
	UptimeSecs int64  `json:"uptime_seconds"`
}

// ProviderInfo describes a configured provider.
type ProviderInfo struct {
	Type    string   `json:"type"`
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models"`
}

// AliasInfo describes an alias mapping.
type AliasInfo struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// ModelsResponse is the response from GET /admin/models.
type ModelsResponse struct {
	Providers map[string]ProviderInfo `json:"providers"`
	Aliases   map[string]AliasInfo    `json:"aliases"`
}

// ReloadResponse is the response from POST /admin/reload.
type ReloadResponse struct {
	Status    string `json:"status"`
	Providers int    `json:"providers"`
	Aliases   int    `json:"aliases"`
}

// AddProviderResponse is the response from POST /admin/providers.
type AddProviderResponse struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	BaseURL       string `json:"base_url"`
	MaxConcurrent int    `json:"max_concurrent"`
}

// DeleteProviderResponse is the response from DELETE /admin/providers/{name}.
type DeleteProviderResponse struct {
	Name           string   `json:"name"`
	CleanedAliases []string `json:"cleaned_aliases,omitempty"`
}

// errorResponse is returned by the admin API on failure.
type errorResponse struct {
	Error string `json:"error"`
}

func (c *AdminClient) do(method, path string, body any) (*http.Response, error) {
	url := c.baseURL + path
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("admin client: %w", err)
	}
	return resp, nil
}

func readError(resp *http.Response) error {
	if resp.StatusCode < 400 {
		return nil
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var errResp errorResponse
	if json.Unmarshal(data, &errResp) == nil && errResp.Error != "" {
		return fmt.Errorf("%s (status %d)", errResp.Error, resp.StatusCode)
	}
	return fmt.Errorf("admin API error (status %d): %s", resp.StatusCode, string(data))
}

// Health calls GET /admin/health.
func (c *AdminClient) Health() (*HealthResponse, error) {
	resp, err := c.do(http.MethodGet, "/admin/health", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := readError(resp); err != nil {
		return nil, err
	}
	var out HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListModels calls GET /admin/models.
func (c *AdminClient) ListModels() (*ModelsResponse, error) {
	resp, err := c.do(http.MethodGet, "/admin/models", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := readError(resp); err != nil {
		return nil, err
	}
	var out ModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddAlias calls POST /admin/aliases.
func (c *AdminClient) AddAlias(alias, provider, model string) error {
	resp, err := c.do(http.MethodPost, "/admin/aliases", map[string]string{
		"alias":    alias,
		"provider": provider,
		"model":    model,
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return readError(resp)
}

// DeleteAlias calls DELETE /admin/aliases/{alias}.
func (c *AdminClient) DeleteAlias(alias string) error {
	resp, err := c.do(http.MethodDelete, "/admin/aliases/"+alias, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return readError(resp)
}

// Reload calls POST /admin/reload.
func (c *AdminClient) Reload() (*ReloadResponse, error) {
	resp, err := c.do(http.MethodPost, "/admin/reload", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := readError(resp); err != nil {
		return nil, err
	}
	var out ReloadResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddProvider calls POST /admin/providers.
func (c *AdminClient) AddProvider(name, ptype, baseURL, apiKey, proxyURL string, maxConcurrent int) (*AddProviderResponse, error) {
	resp, err := c.do(http.MethodPost, "/admin/providers", map[string]any{
		"name":           name,
		"type":           ptype,
		"base_url":       baseURL,
		"api_key":        apiKey,
		"proxy_url":      proxyURL,
		"max_concurrent": maxConcurrent,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := readError(resp); err != nil {
		return nil, err
	}
	var out AddProviderResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteProvider calls DELETE /admin/providers/{name}.
func (c *AdminClient) DeleteProvider(name string) (*DeleteProviderResponse, error) {
	resp, err := c.do(http.MethodDelete, "/admin/providers/"+name, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := readError(resp); err != nil {
		return nil, err
	}
	var out DeleteProviderResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}
