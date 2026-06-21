package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"ccp/internal/config"
	"ccp/internal/providers"
	anthropicprovider "ccp/internal/providers/anthropic"
	openaiprovider "ccp/internal/providers/openai"
)

type serverState struct {
	providers       map[string]providers.Provider
	providerLimiter map[string]*limiter
	aliases         map[string]string
	globalLimiter   *limiter
	cfg             *config.Config
}

type Server struct {
	mu            sync.RWMutex
	state         *serverState
	lastWriteTime time.Time
	startTime     time.Time
	configPath    string
	logger        *slog.Logger
}

func New(cfg *config.Config, logger *slog.Logger) (*Server, error) {
	state, err := buildState(cfg)
	if err != nil {
		return nil, err
	}
	return &Server{
		state:     state,
		startTime: time.Now(),
		logger:    logger,
	}, nil
}

// SetConfigPath sets the config path for admin health endpoint reporting.
func (s *Server) SetConfigPath(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.configPath = path
}

func buildState(cfg *config.Config) (*serverState, error) {
	registry := map[string]providers.Provider{}
	providerLimiters := map[string]*limiter{}
	for name, providerCfg := range cfg.Providers {
		pcfg := providers.Config{
			Name:    name,
			Type:    providerCfg.Type,
			BaseURL: providerCfg.BaseURL,
			APIKey:  providerCfg.ResolvedAPIKey,
			Proxy: providers.ProxyConfig{
				Enabled: providerCfg.Proxy.Enabled,
				URL:     providerCfg.Proxy.URL,
			},
			Headers: providerCfg.Headers,
		}
		switch providerCfg.Type {
		case "anthropic-compatible":
			p, err := anthropicprovider.New(pcfg)
			if err != nil {
				return nil, fmt.Errorf("provider %q: %w", name, err)
			}
			registry[name] = p
		case "openai-compatible":
			p, err := openaiprovider.New(pcfg)
			if err != nil {
				return nil, fmt.Errorf("provider %q: %w", name, err)
			}
			registry[name] = p
		default:
			return nil, fmt.Errorf("provider %q: unknown type %q", name, providerCfg.Type)
		}
		providerLimiters[name] = newLimiter(providerCfg.MaxConcurrentRequests, 2*time.Second)
	}
	return &serverState{
		providers:       registry,
		providerLimiter: providerLimiters,
		aliases:         cfg.Aliases,
		globalLimiter:   newLimiter(cfg.Server.MaxConcurrentRequests, 2*time.Second),
		cfg:             cfg,
	}, nil
}

func (s *Server) loadState() *serverState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *Server) swapState(newState *serverState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = newState
}

func (s *Server) Reload(cfg *config.Config) error {
	newState, err := buildState(cfg)
	if err != nil {
		return err
	}
	s.swapState(newState)
	return nil
}

// MarkConfigWritten records the current time so that the fsnotify watcher can
// suppress events triggered by the admin API's own config writes.
func (s *Server) MarkConfigWritten() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastWriteTime = time.Now()
}

// ShouldSuppressReload returns true if the config was written by the admin API
// within the suppression window.
func (s *Server) ShouldSuppressReload() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return time.Since(s.lastWriteTime) < 2*time.Second
}

// AddAlias adds or updates an alias mapping. It returns an error if the
// provider does not exist.
func (s *Server) AddAlias(alias, provider, model string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if alias == "" || provider == "" || model == "" {
		return fmt.Errorf("alias, provider, and model are required")
	}
	if _, ok := s.state.providers[provider]; !ok {
		return fmt.Errorf("provider %q not configured", provider)
	}
	// Clone the aliases map to avoid data races with in-flight requests
	// that hold a stale loadState() snapshot.
	newAliases := make(map[string]string, len(s.state.aliases)+1)
	for k, v := range s.state.aliases {
		newAliases[k] = v
	}
	newAliases[alias] = provider + ":" + model
	s.state.aliases = newAliases
	return nil
}

// RemoveAlias removes an alias. It returns an error if the alias does not exist.
func (s *Server) RemoveAlias(alias string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.state.aliases[alias]; !ok {
		return fmt.Errorf("alias %q not found", alias)
	}
	newAliases := make(map[string]string, len(s.state.aliases)-1)
	for k, v := range s.state.aliases {
		if k != alias {
			newAliases[k] = v
		}
	}
	s.state.aliases = newAliases
	return nil
}

// AddProvider adds or updates a provider in the running state.
// It does NOT persist to disk — callers should call persistConfig afterwards.
func (s *Server) AddProvider(name, providerType, baseURL, apiKey, proxyURL string, maxConcurrent int) error {
	if name == "" || providerType == "" || baseURL == "" || apiKey == "" {
		return fmt.Errorf("name, type, base_url, and api_key are required")
	}
	if providerType != "anthropic-compatible" && providerType != "openai-compatible" {
		return fmt.Errorf("unknown provider type %q", providerType)
	}

	pcfg := providers.Config{
		Name:    name,
		Type:    providerType,
		BaseURL: baseURL,
		APIKey:  apiKey,
		Proxy: providers.ProxyConfig{
			Enabled: proxyURL != "",
			URL:     proxyURL,
		},
	}
	var p providers.Provider
	var err error
	switch providerType {
	case "anthropic-compatible":
		p, err = anthropicprovider.New(pcfg)
	case "openai-compatible":
		p, err = openaiprovider.New(pcfg)
	}
	if err != nil {
		return fmt.Errorf("create provider %q: %w", name, err)
	}

	limit := maxConcurrent
	if limit <= 0 {
		limit = 16
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Clone providers map.
	newProviders := make(map[string]providers.Provider, len(s.state.providers)+1)
	for k, v := range s.state.providers {
		newProviders[k] = v
	}
	newProviders[name] = p

	// Clone limiters map.
	newLimiters := make(map[string]*limiter, len(s.state.providerLimiter)+1)
	for k, v := range s.state.providerLimiter {
		newLimiters[k] = v
	}
	newLimiters[name] = newLimiter(limit, 2*time.Second)

	// Clone config Providers map.
	newCfgProviders := make(map[string]config.ProviderConfig, len(s.state.cfg.Providers)+1)
	for k, v := range s.state.cfg.Providers {
		newCfgProviders[k] = v
	}
	newCfgProviders[name] = config.ProviderConfig{
		Type:    providerType,
		BaseURL: baseURL,
		APIKey:  apiKey,
		Proxy: config.ProxyConfig{
			Enabled: proxyURL != "",
			URL:     proxyURL,
		},
		MaxConcurrentRequests: limit,
		ResolvedAPIKey:        apiKey,
	}
	s.state.cfg.Providers = newCfgProviders
	s.state.providers = newProviders
	s.state.providerLimiter = newLimiters
	return nil
}

// RemoveProvider removes a provider from the running state.
// It also cleans up any aliases that reference the provider.
// It does NOT persist to disk — callers should call persistConfig afterwards.
func (s *Server) RemoveProvider(name string) (cleanedAliases []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.state.providers[name]; !ok {
		return nil, fmt.Errorf("provider %q not found", name)
	}

	// Collect aliases referencing this provider.
	for alias, target := range s.state.aliases {
		if strings.HasPrefix(target, name+":") {
			cleanedAliases = append(cleanedAliases, alias)
		}
	}

	// Remove provider from maps.
	delete(s.state.providers, name)
	delete(s.state.providerLimiter, name)

	newCfgProviders := make(map[string]config.ProviderConfig, len(s.state.cfg.Providers)-1)
	for k, v := range s.state.cfg.Providers {
		if k != name {
			newCfgProviders[k] = v
		}
	}
	s.state.cfg.Providers = newCfgProviders

	// Remove cleaned aliases.
	if len(cleanedAliases) > 0 {
		newAliases := make(map[string]string, len(s.state.aliases)-len(cleanedAliases))
		for k, v := range s.state.aliases {
			found := false
			for _, a := range cleanedAliases {
				if a == k {
					found = true
					break
				}
			}
			if !found {
				newAliases[k] = v
			}
		}
		s.state.aliases = newAliases
	}

	return cleanedAliases, nil
}

// Aliases returns a copy of the current aliases map.
func (s *Server) Aliases() map[string]string {
	st := s.loadState()
	cp := make(map[string]string, len(st.aliases))
	for k, v := range st.aliases {
		cp[k] = v
	}
	return cp
}

// StateSnapshot returns a consistent snapshot of the server state for admin
// handlers.
func (s *Server) StateSnapshot() *serverState {
	return s.loadState()
}

// persistConfig creates a copy of the current config with the current aliases
// and writes it to the configured path.
func (s *Server) persistConfig() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Build a fresh config by copying the stored cfg and updating aliases.
	cfg := *s.state.cfg
	aliases := make(map[string]string, len(s.state.aliases))
	for k, v := range s.state.aliases {
		aliases[k] = v
	}
	cfg.Aliases = aliases
	return cfg.Write(s.configPath)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /v1/messages", s.handleMessages)
	mux.HandleFunc("GET /admin/health", s.handleAdminHealth)
	mux.HandleFunc("GET /admin/models", s.handleAdminModels)
	mux.HandleFunc("POST /admin/aliases", s.handleAdminAliases)
	mux.HandleFunc("DELETE /admin/aliases/{alias}", s.handleAdminDeleteAlias)
	mux.HandleFunc("POST /admin/providers", s.handleAdminProviders)
	mux.HandleFunc("DELETE /admin/providers/{name}", s.handleAdminDeleteProvider)
	mux.HandleFunc("POST /admin/reload", s.handleAdminReload)
	return mux
}

func (s *Server) ListenAndServe(ctx context.Context) error {
	st := s.loadState()
	addr := fmt.Sprintf("%s:%d", st.cfg.Server.Host, st.cfg.Server.Port)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		s.logger.Info("listening", "addr", addr)
		errCh <- httpServer.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func PortAvailable(host string, port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
	if err != nil {
		return err
	}
	return ln.Close()
}
