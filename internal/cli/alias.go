package cli

import (
	"fmt"
	"strings"

	"ccp/internal/client"

	"github.com/spf13/cobra"
)

func newAliasCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias",
		Short: "Manage model aliases",
	}
	cmd.AddCommand(newAliasSetCommand())
	cmd.AddCommand(newAliasDeleteCommand())
	cmd.AddCommand(newAliasListCommand())
	return cmd
}

func newAliasSetCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "set <alias> <provider:model>",
		Short: "Add or update a model alias",
		Args:  cobra.ExactArgs(2),
		Example: `  ccp alias set fast openai:gpt-4o-mini
  ccp alias set haiku deepseek:deepseek-v4-flash`,
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			target := args[1]
			provider, model, ok := strings.Cut(target, ":")
			if !ok || provider == "" || model == "" {
				return fmt.Errorf("invalid target format %q; expected <provider:model>", target)
			}

			c := client.NewAdminClient(client.DefaultBaseURL)
			if err := c.AddAlias(alias, provider, model); err != nil {
				return fmt.Errorf("failed to set alias: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Alias %q set to %s:%s\n", alias, provider, model)
			return nil
		},
	}
}

func newAliasDeleteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <alias>",
		Short: "Remove a model alias",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			alias := args[0]
			c := client.NewAdminClient(client.DefaultBaseURL)
			if err := c.DeleteAlias(alias); err != nil {
				return fmt.Errorf("failed to delete alias: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Alias %q removed\n", alias)
			return nil
		},
	}
}

func newAliasListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List all aliases",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd.OutOrStdout())
		},
	}
}
