package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"ccp/internal/config"

	"github.com/spf13/cobra"
)

func newInstallCommand() *cobra.Command {
	var bind string
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install systemd user service for auto-start",
		Long: `Install a systemd user service so ccp starts automatically on login.

The service will use the current binary path and config file.
On WSL2 without systemd support, use "ccp serve --daemon" instead
and add it to your shell profile.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			exe, err := os.Executable()
			if err != nil {
				return fmt.Errorf("cannot find executable: %w", err)
			}
			configPath := opts.configPath
			if configPath == "" {
				configPath = config.DefaultPath()
			}
			svcDir := filepath.Join(config.HomeDir(), ".config", "systemd", "user")
			svcPath := filepath.Join(svcDir, "ccp.service")

			unit := fmt.Sprintf(`[Unit]
Description=CCP - Claude Code Proxy
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s serve --config %s --bind %s
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, exe, configPath, bind)

			if dryRun {
				fmt.Fprintf(cmd.OutOrStdout(), "# Will write to %s:\n\n%s", svcPath, unit)
				return nil
			}

			if err := os.MkdirAll(svcDir, 0700); err != nil {
				return err
			}
			if err := os.WriteFile(svcPath, []byte(unit), 0644); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s\n", svcPath)

			if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
				return fmt.Errorf("systemctl --user daemon-reload: %w\n%s", err, out)
			}
			for _, action := range []string{"enable", "start"} {
				out, err := exec.Command("systemctl", "--user", action, "ccp.service").CombinedOutput()
				if err != nil {
					return fmt.Errorf("systemctl --user %s: %w\n%s", action, err, out)
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), "ccp service enabled and started (user scope)")
			return nil
		},
	}

	cmd.Flags().StringVarP(&bind, "bind", "b", "127.0.0.1", "bind address for the service")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the unit file without installing")
	return cmd
}
