package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"ccp/internal/config"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// best-effort; if encoding fails, the header is already sent
	}
}

type healthResponse struct {
	Status      string `json:"status"`
	Version     string `json:"version"`
	ConfigPath  string `json:"config_path"`
	Providers   int    `json:"providers"`
	Aliases     int    `json:"aliases"`
	UptimeSecs  int64  `json:"uptime_seconds"`
}

func (s *Server) handleAdminHealth(w http.ResponseWriter, r *http.Request) {
	st := s.loadState()
	resp := healthResponse{
		Status:     "ok",
		Version:    "1.0.0",
		ConfigPath: s.configPath,
		Providers:  len(st.providers),
		Aliases:    len(st.aliases),
		UptimeSecs: int64(time.Since(s.startTime).Seconds()),
	}
	writeJSON(w, http.StatusOK, resp)
}

type providerInfo struct {
	Type    string   `json:"type"`
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models"`
}

type aliasInfo struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type modelsResponse struct {
	Providers map[string]providerInfo `json:"providers"`
	Aliases   map[string]aliasInfo    `json:"aliases"`
}

func (s *Server) handleAdminModels(w http.ResponseWriter, r *http.Request) {
	st := s.loadState()

	// Build provider info from config.
	providers := make(map[string]providerInfo, len(st.cfg.Providers))
	for name, pc := range st.cfg.Providers {
		providers[name] = providerInfo{
			Type:    pc.Type,
			BaseURL: pc.BaseURL,
		}
	}

	// Collect models referenced by aliases for each provider.
	modelsByProvider := make(map[string]map[string]bool)
	for _, target := range st.aliases {
		// target is "provider:model"
		for i := len(target) - 1; i >= 0; i-- {
			if target[i] == ':' {
				prov := target[:i]
				model := target[i+1:]
				if modelsByProvider[prov] == nil {
					modelsByProvider[prov] = make(map[string]bool)
				}
				modelsByProvider[prov][model] = true
				break
			}
		}
	}
	for name, models := range modelsByProvider {
		if pi, ok := providers[name]; ok {
			list := make([]string, 0, len(models))
			for m := range models {
				list = append(list, m)
			}
			pi.Models = list
			providers[name] = pi
		}
	}

	// Build alias info.
	aliases := make(map[string]aliasInfo, len(st.aliases))
	for alias, target := range st.aliases {
		for i := len(target) - 1; i >= 0; i-- {
			if target[i] == ':' {
				aliases[alias] = aliasInfo{
					Provider: target[:i],
					Model:    target[i+1:],
				}
				break
			}
		}
	}

	resp := modelsResponse{
		Providers: providers,
		Aliases:   aliases,
	}
	writeJSON(w, http.StatusOK, resp)
}

type addAliasRequest struct {
	Alias    string `json:"alias"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (s *Server) handleAdminAliases(w http.ResponseWriter, r *http.Request) {
	var req addAliasRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}

	if err := s.AddAlias(req.Alias, req.Provider, req.Model); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Persist to config file.
	if s.configPath != "" {
		if err := s.persistConfig(); err != nil {
			s.logger.Warn("admin: config write failed", "error", err)
		} else {
			s.MarkConfigWritten()
		}
	}

	writeJSON(w, http.StatusCreated, aliasInfo{
		Provider: req.Provider,
		Model:    req.Model,
	})
}

func (s *Server) handleAdminDeleteAlias(w http.ResponseWriter, r *http.Request) {
	alias := r.PathValue("alias")

	if err := s.RemoveAlias(alias); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	// Persist to config file.
	if s.configPath != "" {
		if err := s.persistConfig(); err != nil {
			s.logger.Warn("admin: config write failed", "error", err)
		} else {
			s.MarkConfigWritten()
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

type addProviderRequest struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	BaseURL       string `json:"base_url"`
	APIKey        string `json:"api_key"`
	ProxyURL      string `json:"proxy_url,omitempty"`
	MaxConcurrent int    `json:"max_concurrent"`
}

type addProviderResponse struct {
	Name          string `json:"name"`
	Type          string `json:"type"`
	BaseURL       string `json:"base_url"`
	MaxConcurrent int    `json:"max_concurrent"`
}

type deleteProviderResponse struct {
	Name           string   `json:"name"`
	CleanedAliases []string `json:"cleaned_aliases,omitempty"`
}

func (s *Server) handleAdminProviders(w http.ResponseWriter, r *http.Request) {
	var req addProviderRequest
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON: " + err.Error()})
		return
	}

	if err := s.AddProvider(req.Name, req.Type, req.BaseURL, req.APIKey, req.ProxyURL, req.MaxConcurrent); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Persist to config file.
	if s.configPath != "" {
		if err := s.persistConfig(); err != nil {
			s.logger.Warn("admin: config write failed", "error", err)
		} else {
			s.MarkConfigWritten()
		}
	}

	writeJSON(w, http.StatusCreated, addProviderResponse{
		Name:          req.Name,
		Type:          req.Type,
		BaseURL:       req.BaseURL,
		MaxConcurrent: req.MaxConcurrent,
	})
}

func (s *Server) handleAdminDeleteProvider(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	cleaned, err := s.RemoveProvider(name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}

	// Persist to config file.
	if s.configPath != "" {
		if err := s.persistConfig(); err != nil {
			s.logger.Warn("admin: config write failed", "error", err)
		} else {
			s.MarkConfigWritten()
		}
	}

	writeJSON(w, http.StatusOK, deleteProviderResponse{
		Name:           name,
		CleanedAliases: cleaned,
	})
}

type reloadResponse struct {
	Status    string `json:"status"`
	Providers int    `json:"providers"`
	Aliases   int    `json:"aliases"`
}

func (s *Server) handleAdminReload(w http.ResponseWriter, r *http.Request) {
	if s.configPath == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no config path configured"})
		return
	}
	cfg, err := config.Load(s.configPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "config load error: " + err.Error()})
		return
	}
	if err := s.Reload(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "reload error: " + err.Error()})
		return
	}
	st := s.loadState()
	resp := reloadResponse{
		Status:    "reloaded",
		Providers: len(st.providers),
		Aliases:   len(st.aliases),
	}
	writeJSON(w, http.StatusOK, resp)
}

var _ = slog.Info
