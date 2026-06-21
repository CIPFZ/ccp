package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ccp/internal/anthropic"
	"ccp/internal/client"
	"ccp/internal/config"
	"ccp/internal/model"
	"ccp/internal/providers"
	anthropicprovider "ccp/internal/providers/anthropic"
	openaiprovider "ccp/internal/providers/openai"

	"github.com/spf13/cobra"
)

func newTestCommand() *cobra.Command {
	var stream bool
	var host string
	var maxTokens int

	cmd := &cobra.Command{
		Use:   "test <model> <prompt>",
		Short: "Send a test prompt through a model alias or provider:model",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			modelArg := args[0]
			prompt := args[1]

			if host == "" {
				host = client.DefaultBaseURL
			}

			// Primary path: try running server.
			if err := testViaServer(host, modelArg, prompt, maxTokens, stream, cmd.OutOrStdout()); err != nil {
				if !isConnectionError(err) {
					return err
				}
				// Fallback: standalone provider.
				return testStandalone(cmd.Context(), modelArg, prompt, maxTokens, cmd.OutOrStdout())
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&stream, "stream", "s", false, "stream the response")
	cmd.Flags().StringVar(&host, "host", "", "server address (default http://127.0.0.1:8787)")
	cmd.Flags().IntVarP(&maxTokens, "max-tokens", "m", 512, "max tokens in response")
	return cmd
}

func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "admin client:")
}

func testViaServer(baseURL, modelArg, prompt string, maxTokens int, stream bool, w io.Writer) error {
	body := map[string]any{
		"model":      modelArg,
		"max_tokens": maxTokens,
		"stream":     stream,
		"messages":   []map[string]string{{"role": "user", "content": prompt}},
	}

	data, err := json.Marshal(body)
	if err != nil {
		return err
	}

	url := baseURL + "/v1/messages"
	resp, err := http.Post(url, "application/json", strings.NewReader(string(data)))
	if err != nil {
		return fmt.Errorf("admin client: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	if stream {
		// For streaming, just copy the SSE stream.
		_, err = io.Copy(w, resp.Body)
		return err
	}

	var msgResp anthropic.MessageResponse
	if err := json.NewDecoder(resp.Body).Decode(&msgResp); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	for _, block := range msgResp.Content {
		if block.Type == "text" && block.Text != "" {
			_, _ = fmt.Fprintln(w, block.Text)
		}
	}
	return nil
}

func testStandalone(ctx context.Context, modelArg, prompt string, maxTokens int, w io.Writer) error {
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		return err
	}
	route, err := model.Resolve(modelArg, cfg.Aliases)
	if err != nil {
		return err
	}
	pcfg, ok := cfg.Providers[route.Provider]
	if !ok {
		return fmt.Errorf("provider %q not configured", route.Provider)
	}
	providerCfg := providers.Config{
		Name:    route.Provider,
		Type:    pcfg.Type,
		BaseURL: pcfg.BaseURL,
		APIKey:  pcfg.ResolvedAPIKey,
		Proxy: providers.ProxyConfig{
			Enabled: pcfg.Proxy.Enabled,
			URL:     pcfg.Proxy.URL,
		},
		Headers: pcfg.Headers,
	}
	var provider providers.Provider
	switch pcfg.Type {
	case "anthropic-compatible":
		provider, err = anthropicprovider.New(providerCfg)
	case "openai-compatible":
		provider, err = openaiprovider.New(providerCfg)
	default:
		return fmt.Errorf("unknown provider type %q", pcfg.Type)
	}
	if err != nil {
		return err
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	resp, err := provider.Messages(timeoutCtx, providers.Route(route), anthropic.MessageRequest{
		Model:     modelArg,
		MaxTokens: maxTokens,
		Messages:  []anthropic.Message{{Role: "user", Content: prompt}},
	})
	if err != nil {
		return err
	}
	for _, block := range resp.Content {
		if block.Type == "text" && block.Text != "" {
			_, _ = fmt.Fprintln(w, block.Text)
		}
	}
	return nil
}
