package server

import (
	"context"
	"log/slog"

	"ccp/internal/config"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

// WatchConfig sets up a viper watch on the config file. When the file changes,
// it calls config.Load to reload, then applies the new config via reloadFn.
func WatchConfig(ctx context.Context, v *viper.Viper, configPath string, logger *slog.Logger, reloadFn func(cfg *config.Config) error) {
	v.OnConfigChange(func(e fsnotify.Event) {
		logger.Info("config changed, reloading", "file", e.Name)
		cfg, err := config.Load(configPath)
		if err != nil {
			logger.Error("config reload failed", "error", err)
			return
		}
		if err := reloadFn(cfg); err != nil {
			logger.Error("config apply failed", "error", err)
			return
		}
		logger.Info("config reloaded successfully",
			"providers", len(cfg.Providers),
			"aliases", len(cfg.Aliases),
		)
	})

	v.WatchConfig()
	logger.Info("config watcher started", "file", configPath)

	<-ctx.Done()
	logger.Info("config watcher stopped")
}
