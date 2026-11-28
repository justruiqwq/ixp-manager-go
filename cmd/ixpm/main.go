// Command ixpm is the IXP Manager binary: `ixpm serve` runs the HTTP
// application, `ixpm <artisan-command>` mirrors the Laravel artisan CLI.
package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"ixpm/internal/app"
	"ixpm/internal/cli"
	"ixpm/internal/config"
	"ixpm/internal/server"
)

var (
	envFile    string
	baseDir    string
	listenAddr string
	apiOnly    bool
)

func main() {
	root := &cobra.Command{
		Use:          "ixpm",
		Short:        "IXP Manager (Go) — full stack management platform for Internet eXchange Points",
		Version:      config.ApplicationVersion,
		SilenceUsage: true,
	}
	root.PersistentFlags().StringVar(&envFile, "env", ".env", "path to the .env file")
	root.PersistentFlags().StringVar(&baseDir, "base", "", "application base directory (default: directory of the .env file)")

	serve := &cobra.Command{
		Use:   "serve",
		Short: "Run the HTTP server (web UI + API)",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, env, dir, err := load()
			if err != nil {
				return err
			}
			a, err := app.New(cfg, env, dir, app.WithEnvPath(envFile))
			if err != nil {
				return err
			}
			defer a.Close()
			if err := a.Ping(cmd.Context()); err != nil {
				return fmt.Errorf("database: %w", err)
			}
			srv := &http.Server{
				Addr:              listenAddr,
				Handler:           server.Build(a, server.Options{BaseDir: dir, NoWeb: apiOnly}),
				ReadHeaderTimeout: 15 * time.Second,
				ReadTimeout:       60 * time.Second,
				WriteTimeout:      120 * time.Second,
				IdleTimeout:       120 * time.Second,
			}
			a.Log.Info("IXP Manager listening", "addr", listenAddr, "env", cfg.App.Env, "version", config.ApplicationVersion)
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				return err
			}
			return nil
		},
	}
	serve.Flags().StringVarP(&listenAddr, "listen", "l", ":8000", "listen address")
	serve.Flags().BoolVar(&apiOnly, "api-only", false, "disable the web UI (API only)")
	root.AddCommand(serve)

	// Artisan-equivalent commands.
	cli.Register(root, func(cmd *cobra.Command) (*app.App, error) {
		cfg, env, dir, err := load()
		if err != nil {
			return nil, err
		}
		a, err := app.New(cfg, env, dir)
		if err != nil {
			return nil, err
		}
		if cfg.Session.Driver == "database" {
			a.UseDatabaseSessions()
		}
		return a, nil
	})

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}

// load reads configuration and resolves the base directory.
func load() (*config.Config, *config.Env, string, error) {
	dir := baseDir
	if dir == "" {
		if envFile == ".env" {
			dir, _ = os.Getwd()
			envFile = filepath.Join(dir, ".env")
		} else {
			abs, err := filepath.Abs(envFile)
			if err != nil {
				return nil, nil, "", err
			}
			dir = filepath.Dir(abs)
			envFile = abs
		}
	}
	cfg, err := config.Load(envFile, dir)
	if err != nil {
		return nil, nil, "", err
	}
	env, _ := config.LoadDotEnv(envFile)
	return cfg, env, dir, nil
}
