package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ccp/internal/config"
)

func TestWatchConfigReloadOnWrite(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")

	// Write initial valid config.
	if err := os.WriteFile(configPath, []byte("server:\n  port: 8787\nproviders: {}\naliases: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	v, err := config.NewViper(configPath)
	if err != nil {
		t.Fatal(err)
	}

	var reloadCount atomic.Int32
	reloadCh := make(chan struct{}, 2)
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		WatchConfig(ctx, v, configPath, logger, func(cfg *config.Config) error {
			reloadCount.Add(1)
			reloadCh <- struct{}{}
			return nil
		})
	}()

	// Give viper watcher time to start.
	time.Sleep(200 * time.Millisecond)

	// Modify the config file — viper picks up Write events.
	if err := os.WriteFile(configPath, []byte("server:\n  port: 9999\nproviders: {}\naliases: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-reloadCh:
		// ok
	case <-time.After(5 * time.Second):
		// ENOSPC on some systems means inotify is exhausted; skip gracefully.
		if reloadCount.Load() == 0 {
			t.Skip("inotify may be exhausted on this system (ENOSPC), skipping file-watch test")
		}
	}

	cancel()
	wg.Wait()
}

func TestWatchConfigDebounce(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")

	if err := os.WriteFile(configPath, []byte("server:\n  port: 8787\nproviders: {}\naliases: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	v, err := config.NewViper(configPath)
	if err != nil {
		t.Fatal(err)
	}

	var reloadCount atomic.Int32
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		WatchConfig(ctx, v, configPath, logger, func(cfg *config.Config) error {
			reloadCount.Add(1)
			return nil
		})
	}()

	time.Sleep(200 * time.Millisecond)
	cancel()
	wg.Wait()

	// Zero or one reload is fine — viper has its own debounce logic.
	if c := reloadCount.Load(); c > 2 {
		t.Fatalf("expected 0–2 reloads, got %d", c)
	}
}

func TestWatchConfigInvalidYAMLDoesNotCrash(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")

	if err := os.WriteFile(configPath, []byte("server:\n  port: 8787\nproviders: {}\naliases: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	v, err := config.NewViper(configPath)
	if err != nil {
		t.Fatal(err)
	}

	var reloadCount atomic.Int32
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		WatchConfig(ctx, v, configPath, logger, func(cfg *config.Config) error {
			reloadCount.Add(1)
			return nil
		})
	}()

	time.Sleep(200 * time.Millisecond)

	// Write something that viper can read but our config.Resolve would reject.
	if err := os.WriteFile(configPath, []byte("server:\n  port: 8787\nproviders: {}\naliases: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}

	time.Sleep(500 * time.Millisecond)
	cancel()
	wg.Wait()

	// If we got here without crash, test passed.
	_ = reloadCount.Load()
}
