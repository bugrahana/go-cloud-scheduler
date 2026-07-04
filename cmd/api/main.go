// Command api is the go-cloud-scheduler HTTP server: a clean-room cloud
// resource scheduler (groups, scheduled start/stop, RBAC, cost) backed by an
// AWS-shaped mock provider.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bugrahana/go-cloud-scheduler/internal/api"
	"github.com/bugrahana/go-cloud-scheduler/internal/config"
	"github.com/bugrahana/go-cloud-scheduler/internal/data"
	"github.com/bugrahana/go-cloud-scheduler/internal/provider"
	"github.com/bugrahana/go-cloud-scheduler/internal/rbac"
	"github.com/bugrahana/go-cloud-scheduler/internal/service"
	"github.com/bugrahana/go-cloud-scheduler/internal/ticker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()

	store, err := openStore(cfg, log)
	if err != nil {
		log.Error("open store", "error", err)
		os.Exit(1)
	}

	prov := provider.NewMockProvider()
	prov.Seed(cfg.SeedInstances)

	rb, err := rbac.New()
	if err != nil {
		log.Error("init rbac", "error", err)
		os.Exit(1)
	}
	if seeded, err := rbac.SeedDefaultUsers(store, cfg.Passwords); err != nil {
		log.Error("seed users", "error", err)
		os.Exit(1)
	} else {
		for _, u := range seeded {
			log.Info("seeded user", "username", u.Username, "role", u.Role, "token", u.Token)
		}
	}

	svc := service.New(store, prov)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tk := ticker.New(svc, cfg.TickerInterval, log)
	go tk.Run(ctx)

	router := api.New(svc, rb, cfg.WebDir).Router()
	srv := &http.Server{Addr: ":" + cfg.Port, Handler: router}

	go func() {
		log.Info("http server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("listen", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown", "error", err)
	}
}

func openStore(cfg config.Config, log *slog.Logger) (*data.Store, error) {
	if cfg.DatabaseURL != "" {
		log.Info("using postgres")
		return data.OpenPostgres(cfg.DatabaseURL)
	}
	log.Info("using sqlite", "path", cfg.SQLitePath)
	return data.OpenSQLite(cfg.SQLitePath)
}
