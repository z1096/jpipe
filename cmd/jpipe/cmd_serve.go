package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"jpipe/internal/config"
	"jpipe/internal/server"
	"jpipe/internal/session"
)

func newServeCmd() *cobra.Command {
	var cfgPath string
	var portOverride int

	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the jpipe HTTP daemon (foreground)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cfgPath == "" {
				home, _ := os.UserHomeDir()
				cfgPath = filepath.Join(home, ".jpipe", "config.yaml")
			}
			cfg, err := config.Load(cfgPath)
			if err != nil {
				return err
			}
			if portOverride > 0 {
				cfg.Port = portOverride
			}

			knownJumpers := make(map[string]bool, len(cfg.Jumpservers))
			for name := range cfg.Jumpservers {
				knownJumpers[name] = true
			}

			spawnFn := makeSpawner(cfg)
			bridge := server.NewPoolBridge(cfg.Session.MaxConcurrent, cfg.Session.IdleTimeout, spawnFn)
			h := server.NewHandler(bridge, server.HandlerConfig{
				KnownJumpers:       knownJumpers,
				ExecTimeoutDefault: cfg.Session.ExecTimeoutDefault,
			})

			srv, err := server.Start(cfg.Bind, cfg.Port, h)
			if err != nil {
				return err
			}
			logrus.WithFields(logrus.Fields{
				"addr": srv.Addr(),
			}).Info("jpipe daemon started")

			// Block on signal.
			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
			<-sigCh

			logrus.Info("shutting down")
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
			bridge.Stop()
			return nil
		},
	}
	cmd.Flags().StringVar(&cfgPath, "config", "", "path to config.yaml (default ~/.jpipe/config.yaml)")
	cmd.Flags().IntVar(&portOverride, "port", 0, "override config port")
	return cmd
}

// makeSpawner closes over config and produces a SessionSpawner used by the
// pool bridge.
func makeSpawner(cfg *config.Config) server.SessionSpawner {
	return func(ctx context.Context, jumper, asset string) (*session.Session, error) {
		js, ok := cfg.Jumpservers[jumper]
		if !ok {
			return nil, fmt.Errorf("unknown_jumper: %s", jumper)
		}
		return session.NewSession(ctx, session.SessionConfig{
			Program:      "ssh",
			Args:         []string{js.SSHAlias},
			MenuPrompt:   js.MenuPrompt,
			Asset:        asset,
			SpawnTimeout: cfg.Session.SpawnTimeout,
			OutputMax:    cfg.Session.OutputMaxBytes,
		})
	}
}
