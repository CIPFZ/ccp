package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"ccp/internal/config"
)

func pidPath() string {
	return filepath.Join(config.HomeDir(), ".ccp", "ccp.pid")
}

func daemonize(cfg *config.Config) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("daemon: cannot find executable: %w", err)
	}
	var args []string
	for _, a := range os.Args[1:] {
		if a == "--daemon" || a == "-d" {
			continue
		}
		args = append(args, a)
	}
	args = append(args, "--daemon-child")

	child := &exec.Cmd{
		Path:   exe,
		Args:   append([]string{exe}, args...),
		Stdin:  nil,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
	// Close stdin so child doesn't hold terminal
	child.Stdin, _ = os.Open(os.DevNull)
	if cfg.Log.File != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.Log.File), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(cfg.Log.File, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err == nil {
			child.Stdout = f
			child.Stderr = f
		}
	}
	if err := child.Start(); err != nil {
		return fmt.Errorf("daemon: start failed: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(pidPath()), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(pidPath(), []byte(fmt.Sprintf("%d\n", child.Process.Pid)), 0600); err != nil {
		return err
	}
	fmt.Printf("ccp daemon started (pid=%d)\nStop: kill $(cat %s)\n", child.Process.Pid, pidPath())
	os.Exit(0)
	return nil
}

func unlinkPID() {
	// best-effort cleanup, ignore errors
	if data, err := os.ReadFile(pidPath()); err == nil {
		pid := strings.TrimSpace(string(data))
		if pid == fmt.Sprintf("%d", os.Getpid()) {
			_ = os.Remove(pidPath())
		}
	}
}
