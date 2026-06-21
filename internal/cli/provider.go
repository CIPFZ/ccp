package cli

import (
	"fmt"

	"ccp/internal/client"

	"github.com/spf13/cobra"
)

func newProviderCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "provider",
		Short: "Manage providers (model vendors)",
	}
	cmd.AddCommand(newProviderAddCommand())
	cmd.AddCommand(newProviderDeleteCommand())
	cmd.AddCommand(newProviderListCommand())
	return cmd
}

func newProviderAddCommand() *cobra.Command {
	var ptype, baseURL, apiKey, proxyURL string
	var maxConcurrent int

	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add or update a provider",
		Args:  cobra.ExactArgs(1),
		Example: `  ccp provider add minmax --type anthropic-compatible --base-url https://api.minimaxi.com/anthropic --api-key sk-xxx
  ccp provider add openai --type openai-compatible --base-url https://api.openai.com --api-key sk-xxx --proxy-url http://127.0.0.1:7897`,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if ptype != "anthropic-compatible" && ptype != "openai-compatible" {
				return fmt.Errorf("--type must be 'anthropic-compatible' or 'openai-compatible'")
			}
			if baseURL == "" {
				return fmt.Errorf("--base-url is required")
			}
			if apiKey == "" {
				return fmt.Errorf("--api-key is required")
			}

			c := client.NewAdminClient(client.DefaultBaseURL)
			resp, err := c.AddProvider(name, ptype, baseURL, apiKey, proxyURL, maxConcurrent)
			if err != nil {
				return fmt.Errorf("failed to add provider: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Provider %q added (type=%s, base_url=%s)\n", resp.Name, resp.Type, resp.BaseURL)
			return nil
		},
	}

	cmd.Flags().StringVar(&ptype, "type", "", "provider type: anthropic-compatible | openai-compatible")
	cmd.Flags().StringVar(&baseURL, "base-url", "", "provider base URL")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "API key (or ${ENV_VAR} reference)")
	cmd.Flags().StringVar(&proxyURL, "proxy-url", "", "outbound proxy URL")
	cmd.Flags().IntVar(&maxConcurrent, "max-concurrent", 16, "max concurrent requests")
	return cmd
}

func newProviderDeleteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "Remove a provider",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			c := client.NewAdminClient(client.DefaultBaseURL)
			resp, err := c.DeleteProvider(name)
			if err != nil {
				return fmt.Errorf("failed to delete provider: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Provider %q removed\n", resp.Name)
			if len(resp.CleanedAliases) > 0 {
				for _, a := range resp.CleanedAliases {
					fmt.Fprintf(cmd.OutOrStdout(), "  (alias %q was cleaned up)\n", a)
				}
			}
			return nil
		},
	}
}

func newProviderListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all providers (alias for 'ccp list')",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd.OutOrStdout())
		},
	}
}
