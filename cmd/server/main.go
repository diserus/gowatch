package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/diser/gowatch/internal/api"
	"github.com/diser/gowatch/internal/config"
	"github.com/diser/gowatch/internal/notifier"
	"github.com/diser/gowatch/internal/rules"
	"github.com/diser/gowatch/internal/scraper"
	"github.com/diser/gowatch/internal/storage"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func main() {
	configPath := flag.String("config", "configs/config.example.yaml", "path to YAML config")
	migrationsPath := flag.String("migrations", "file://migrations", "path to migrations")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(*configPath)
	if err != nil {
		logger.Error("load config failed", "error", err)
		os.Exit(1)
	}

	if err := runMigrations(cfg.Database.URL, *migrationsPath); err != nil {
		logger.Error("run migrations failed", "error", err)
		os.Exit(1)
	}

	store, err := storage.Connect(ctx, cfg.Database.URL)
	if err != nil {
		logger.Error("connect storage failed", "error", err)
		os.Exit(1)
	}
	defer store.Close()

	store.StartRetention(ctx, time.Hour, cfg.Storage.Retention.Duration, logger)

	targets := make([]scraper.Target, 0, len(cfg.Scrape.Targets))
	apiTargets := make([]api.Target, 0, len(cfg.Scrape.Targets))
	for _, target := range cfg.Scrape.Targets {
		targets = append(targets, scraper.Target{Name: target.Name, URL: target.URL})
		apiTargets = append(apiTargets, api.Target{Name: target.Name, URL: target.URL})
	}

	s := scraper.New(targets, store, cfg.Scrape.Interval.Duration, cfg.Scrape.Timeout.Duration, logger)
	go s.Run(ctx)

	ruleNotifier := buildNotifier(cfg, logger)
	ruleEngine := rules.NewEngine(store, ruleNotifier, cfg.Rules.Interval.Duration, logger)
	go ruleEngine.Run(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/api/", api.NewHandler(store, apiTargets).Routes())

	server := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("server started", "addr", cfg.HTTP.Addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown failed", "error", err)
	}
	logger.Info("server stopped")
}

func buildNotifier(cfg config.Config, logger *slog.Logger) notifier.Notifier {
	if cfg.SMTP.Host == "" || cfg.SMTP.From == "" || cfg.SMTP.To == "" {
		logger.Info("smtp notifier is not configured; alerts will be logged")
		return notifier.NewLogNotifier(logger)
	}

	return notifier.NewEmailNotifier(notifier.EmailConfig{
		Host:           cfg.SMTP.Host,
		Port:           cfg.SMTP.Port,
		Username:       cfg.SMTP.Username,
		Password:       cfg.SMTP.Password,
		From:           cfg.SMTP.From,
		To:             cfg.SMTP.To,
		RateLimitEvery: cfg.SMTP.RateLimitEvery.Duration,
	})
}

func runMigrations(databaseURL, migrationsPath string) error {
	sqlDB, err := sqlOpen(databaseURL)
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	driver, err := postgres.WithInstance(sqlDB, &postgres.Config{})
	if err != nil {
		return err
	}

	m, err := migrate.NewWithDatabaseInstance(migrationsPath, "postgres", driver)
	if err != nil {
		return err
	}
	defer m.Close()

	err = m.Up()
	if errors.Is(err, migrate.ErrNoChange) {
		return nil
	}
	return err
}
