// Command api runs the Food Loot backend: the HTTP API, its background jobs, and a few maintenance subcommands.
//
//	api server              serve the API (default)
//	api worker              serve the notification worker: receives Pub/Sub pushes and delivers each notification
//	api migrate             create or update the database schema, then exit
//	api seed   load the mock catalogue, coupons and demo users (development only)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	docs "github.com/Infinite-Locus-Product/food-loot-be/docs/swagger"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/postgres"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/pubsub"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/adapter/security"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/app"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/bootstrap"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/domain"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/config"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/database"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/platform/logx"
	"github.com/Infinite-Locus-Product/food-loot-be/internal/seed"
)

//	@title			Food Loot API
//	@version		1.0
//	@description	Backend for Coca-Cola Food Loot 2027: a free loyalty programme where pack codes earn coins and coins buy QSR food coupons.
//	@description	Success responses are {"success":true,"data":...}; failures are {"success":false,"error":{"code","message"}}. Branch on error.code.
//	@description	Claim and Loot endpoints require an Idempotency-Key header so a retried tap never double-charges.
//	@BasePath		/backend/api/v1
//	@securityDefinitions.apikey	BearerAuth
//	@in				header
//	@name			Authorization
//	@description	Type "Bearer " followed by the access token from /auth/otp/verify (users) or /admin/auth/login (admins).
//	@securityDefinitions.apikey	ApiKeyAuth
//	@in				header
//	@name			X-API-Key
//	@description	Operations key for the /ops endpoints.

func main() {
	_ = godotenv.Load() // optional local .env; real environments inject variables directly
	cmd := "server"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if err := run(cmd, os.Args[min(2, len(os.Args)):]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(cmd string, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	logx.Setup(cfg.Env, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "server":
		return serve(ctx, cfg)
	case "worker":
		return serveWorker(ctx, cfg)
	case "migrate":
		return migrate(ctx, cfg)
	case "seed":
		return seedDev(ctx, cfg, args)
	default:
		return fmt.Errorf("unknown command %q (use server, worker, migrate or seed)", cmd)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	application, err := bootstrap.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()

	docs.SwaggerInfo.Host = cfg.SwaggerHost
	docs.SwaggerInfo.BasePath = cfg.BasePath
	router, err := application.Router(cfg.Env == "development" || cfg.SwaggerEnabled)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr: ":" + cfg.HTTPPort, Handler: router,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second,
	}

	jobsCtx, stopJobs := context.WithCancel(ctx)
	defer stopJobs()
	jobsDone := make(chan struct{})
	if cfg.RunJobs {
		go func() {
			defer close(jobsDone)
			application.Jobs.Run(jobsCtx)
		}()
	} else {
		close(jobsDone)
	}

	failed := make(chan error, 1)
	go func() {
		slog.Info("food loot api listening", "addr", srv.Addr, "env", cfg.Env, "base_path", cfg.BasePath, "jobs", cfg.RunJobs)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdownCtx)
	stopJobs()
	<-jobsDone
	return err
}

// serveWorker runs the notification worker. It shares the API's image and configuration but serves only the Pub/Sub push
// endpoint and a health check, and leaves migrations and background jobs to the API.
func serveWorker(ctx context.Context, cfg config.Config) error {
	cfg.RunMigrations, cfg.RunJobs = false, false
	application, err := bootstrap.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()

	mux := http.NewServeMux()
	mux.Handle("/pubsub/push", pubsub.PushHandler(application.Services.Notify))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	srv := &http.Server{Addr: ":" + cfg.HTTPPort, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second}

	failed := make(chan error, 1)
	go func() {
		slog.Info("food loot worker listening", "addr", srv.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func migrate(ctx context.Context, cfg config.Config) error {
	db, err := database.Open(ctx, cfg.DB, 60*time.Second)
	if err != nil {
		return err
	}
	if err := postgres.Migrate(db); err != nil {
		return err
	}
	slog.Info("schema is up to date")
	return nil
}

func seedDev(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	force := fs.Bool("force", false, "allow seeding when APP_ENV=production")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if cfg.IsProduction() && !*force {
		return errors.New("refusing to seed mock data in production (pass -force to override)")
	}
	cfg.RunMigrations = true
	application, err := bootstrap.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()
	s := &seed.Seeder{
		Catalog: application.Services.Catalog, Coupons: application.Services.Coupons, Claims: application.Services.Claims,
		Store: application.Store, IDs: security.UUIDGenerator{}, Now: time.Now,
		Actor: app.Actor{ID: "00000000-0000-0000-0000-000000000000", Email: "seed@system", Role: domain.RoleSuperAdmin},
	}
	return s.Run(ctx)
}
