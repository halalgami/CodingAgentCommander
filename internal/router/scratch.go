package router

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// StartScratch runs a private, short-lived LiteLLM for models on its own
// random loopback port, with its own yaml, master key, hook and log in dir.
// The shared proxy that sessions use is never touched. stop is always safe
// to call (and must be called).
func StartScratch(ctx context.Context, models []config.Model, env []string, dir string) (port int, key string, stop func(), err error) {
	key = "sk-scratch-" + randomKey()
	yml, err := GenerateConfig(models, key, Options{})
	if err != nil {
		return 0, "", func() {}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, "", func() {}, err
	}
	cfg := filepath.Join(dir, "litellm.yaml")
	if err := os.WriteFile(cfg, yml, 0o600); err != nil {
		return 0, "", func() {}, err
	}
	if err := os.WriteFile(filepath.Join(dir, HookFile), HookSource(), 0o600); err != nil {
		return 0, "", func() {}, err
	}
	ctl := &Controller{ConfigPath: cfg, Env: env, LogPath: filepath.Join(dir, "litellm.log")}
	if err := ctl.Start(); err != nil {
		return 0, "", func() {}, err
	}
	stop = func() { _ = ctl.Stop() }
	if err := ctl.WaitHealthy(ctx, 90*time.Second); err != nil {
		stop()
		return 0, "", func() {}, fmt.Errorf("the check's model proxy didn't start: %w", err)
	}
	return ctl.Port, key, stop, nil
}
