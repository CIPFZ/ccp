package cli

import (
	"fmt"

	"ccp/internal/client"
	"ccp/internal/config"

	"github.com/spf13/cobra"
)

func newReloadCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reload",
		Short: "Trigger config reload on the running server",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := client.NewAdminClient(client.DefaultBaseURL)
			resp, err := c.Reload()
			if err != nil {
				// Server not running: validate config locally.
				_, cfgErr := config.Load(opts.configPath)
				if cfgErr != nil {
					return fmt.Errorf("config invalid and server not running: %w", cfgErr)
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Config valid but no server running to apply\n")
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Config reloaded (%d providers, %d aliases)\n", resp.Providers, resp.Aliases)
			return nil
		},
	}
}
