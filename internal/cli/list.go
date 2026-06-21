package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"ccp/internal/client"
	"ccp/internal/config"

	"github.com/spf13/cobra"
)

func newListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List configured providers and aliases",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(cmd.OutOrStdout())
		},
	}
}

func runList(w io.Writer) error {
	c := client.NewAdminClient(client.DefaultBaseURL)
	modelsResp, err := c.ListModels()
	if err != nil {
		return listFromConfig(w)
	}
	listFromAPI(w, modelsResp)
	return nil
}

func listFromAPI(w io.Writer, m *client.ModelsResponse) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)

	fmt.Fprintln(tw, "Providers:")
	for name, pi := range m.Providers {
		models := strings.Join(pi.Models, ", ")
		if models == "" {
			models = "(none)"
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", name, pi.Type, pi.BaseURL, models)
	}
	tw.Flush()

	fmt.Fprintln(w)
	fmt.Fprintln(w, "Aliases:")
	for name, ai := range m.Aliases {
		fmt.Fprintf(w, "  %s -> %s:%s\n", name, ai.Provider, ai.Model)
	}
}

func listFromConfig(w io.Writer) error {
	cfg, err := config.Load(opts.configPath)
	if err != nil {
		return fmt.Errorf("config load failed (server not running and config invalid): %w", err)
	}

	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)

	fmt.Fprintln(tw, "Providers:")
	for name, pc := range cfg.Providers {
		fmt.Fprintf(tw, "  %s\t%s\t%s\n", name, pc.Type, pc.BaseURL)
	}
	tw.Flush()

	fmt.Fprintln(w)
	fmt.Fprintln(w, "Aliases:")
	for alias, target := range cfg.Aliases {
		fmt.Fprintf(w, "  %s -> %s\n", alias, target)
	}
	return nil
}
