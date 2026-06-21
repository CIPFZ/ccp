package cli

import (
	"ccp/internal/config"
	"ccp/internal/logging"
	"ccp/internal/server"

	"github.com/spf13/cobra"
)

func newServeCommand() *cobra.Command {
	var bind string
	var daemon bool
	var daemonChild bool

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the local proxy",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(opts.configPath)
			if err != nil {
				return err
			}
			if bind != "" {
				cfg.Server.Host = bind
			}
			if daemon && !daemonChild {
				return daemonize(cfg)
			}
			logger, closeLog, err := logging.New(cfg.Log.Level, cfg.Log.File)
			if err != nil {
				return err
			}
			defer closeLog()
			srv, err := server.New(cfg, logger)
			if err != nil {
				return err
			}
			resolvedPath := config.ExpandPath(cfgPath())
			srv.SetConfigPath(resolvedPath)

			v, err := config.NewViper(resolvedPath)
			if err != nil {
				logger.Warn("config watch not available", "error", err)
			} else {
				go server.WatchConfig(cmd.Context(), v, resolvedPath, logger, func(newCfg *config.Config) error {
					if srv.ShouldSuppressReload() {
						return nil
					}
					if bind != "" {
						newCfg.Server.Host = bind
					}
					return srv.Reload(newCfg)
				})
			}
			return srv.ListenAndServe(cmd.Context())
		},
	}

	cmd.Flags().StringVarP(&bind, "bind", "b", "", "bind address (overrides server.host in config)")
	cmd.Flags().BoolVarP(&daemon, "daemon", "d", false, "run in background")
	cmd.Flags().BoolVar(&daemonChild, "daemon-child", false, "internal: child process marker")
	_ = cmd.Flags().MarkHidden("daemon-child")
	return cmd
}

func cfgPath() string {
	if opts.configPath != "" {
		return opts.configPath
	}
	return config.DefaultPath()
}
