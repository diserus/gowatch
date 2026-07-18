package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/diser/gowatch/internal/api"
	"github.com/diser/gowatch/internal/config"
	"github.com/diser/gowatch/internal/notifier"
	"github.com/diser/gowatch/internal/rules"
	"github.com/diser/gowatch/internal/scraper"
	"github.com/diser/gowatch/internal/storage"
	"github.com/diser/gowatch/pkg/exporter"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

func main() {
	configPath := flag.String("config", "configs/config.yaml", "path to YAML config")
	migrationsPath := flag.String("migrations", "file://migrations", "path to migrations")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	reg := exporter.NewRegistry()
	defer reg.Close()
	reg.RegisterDefaultGoMetrics()

	selfScrapesTotal := reg.NewCounter("gowatch_scrapes_total", "target", "status")
	selfScrapeErrors := reg.NewCounter("gowatch_scrape_errors_total", "target")
	selfScrapeDuration := reg.NewGauge("gowatch_scrape_duration_seconds", "target")
	selfAlertsFired := reg.NewCounter("gowatch_alerts_fired_total")
	selfAlertsResolved := reg.NewCounter("gowatch_alerts_resolved_total")

	var totalScrapes, totalScrapeErrors uint64
	var alertsFiredCount, alertsResolvedCount uint64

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

	retentionDeleted := reg.NewCounter("gowatch_retention_deleted_total")
	store.StartRetention(ctx, time.Hour, cfg.Storage.Retention.Duration, logger, func(deleted int64) {
		retentionDeleted.Add(float64(deleted))
	})

	dbActive := reg.NewGauge("gowatch_db_connections_active")
	dbIdle := reg.NewGauge("gowatch_db_connections_idle")
	dbTotal := reg.NewGauge("gowatch_db_connections_total")
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				active, idle, total := store.PoolStats()
				dbActive.Set(float64(active))
				dbIdle.Set(float64(idle))
				dbTotal.Set(float64(total))
			case <-ctx.Done():
				return
			}
		}
	}()

	targets := make([]scraper.Target, 0, len(cfg.Scrape.Targets))
	apiTargets := make([]api.Target, 0, len(cfg.Scrape.Targets))
	for _, target := range cfg.Scrape.Targets {
		targetType := scraper.TargetHTTP
		if target.Type != "" {
			targetType = scraper.TargetType(target.Type)
		}
		targets = append(targets, scraper.Target{
			Name:     target.Name,
			Type:     targetType,
			URL:      target.URL,
			PID:      target.PID,
			ProcPath: target.ProcPath,
		})
		apiTarget := api.Target{Name: target.Name, URL: target.URL, Type: string(targetType)}
		if apiTarget.Type == "" {
			apiTarget.Type = "http"
		}
		apiTargets = append(apiTargets, apiTarget)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/metrics", reg.Handler())
	mux.Handle("/api/", api.NewHandler(store, apiTargets).Routes())
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, _ *http.Request) {
		active, idle, total := store.PoolStats()
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"scrapes_total":           atomic.LoadUint64(&totalScrapes),
			"scrape_errors_total":     atomic.LoadUint64(&totalScrapeErrors),
			"alerts_fired_total":      atomic.LoadUint64(&alertsFiredCount),
			"alerts_resolved_total":   atomic.LoadUint64(&alertsResolvedCount),
			"retention_deleted_total": retentionDeleted.Value(),
			"db_connections_active":   active,
			"db_connections_idle":     idle,
			"db_connections_total":    total,
			"go_goroutines":           runtime.NumGoroutine(),
			"go_memory_heap_alloc":    mem.HeapAlloc,
		})
	})

	if err := registerStatic(mux); err != nil {
		logger.Warn("static files not available", "error", err)
	}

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

	s := scraper.New(targets, store, cfg.Scrape.Interval.Duration, cfg.Scrape.Timeout.Duration, logger)
	s.SetOnScrapeDone(func(target string, success bool, duration time.Duration) {
		status := "ok"
		if !success {
			status = "error"
			selfScrapeErrors.Inc(target)
			atomic.AddUint64(&totalScrapeErrors, 1)
		}
		selfScrapesTotal.Inc(target, status)
		atomic.AddUint64(&totalScrapes, 1)
		selfScrapeDuration.Set(duration.Seconds(), target)
	})
	go s.Run(ctx)

	ruleNotifier := buildNotifier(cfg, logger)
	ruleEngine := rules.NewEngine(store, ruleNotifier, cfg.Rules.Interval.Duration, logger)
	ruleEngine.SetOnAlertFired(func(ruleName string) {
		selfAlertsFired.Inc()
		atomic.AddUint64(&alertsFiredCount, 1)
	})
	ruleEngine.SetOnAlertResolved(func(ruleName string) {
		selfAlertsResolved.Inc()
		atomic.AddUint64(&alertsResolvedCount, 1)
	})
	go ruleEngine.Run(ctx)

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown failed", "error", err)
	}
	logger.Info("server stopped")
}

func buildNotifier(cfg config.Config, logger *slog.Logger) notifier.Notifier {
	if cfg.SMTP.Host == "" || cfg.SMTP.Password == "" || cfg.SMTP.From == "" || cfg.SMTP.To == "" {
		logger.Info("smtp not fully configured; alerts will be logged to stdout")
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

func registerStatic(mux *http.ServeMux) error {
	dirs := []string{
		"web/dist",
		"../web/dist",
		"../../web/dist",
		"../../../web/dist",
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err == nil {
			strip := http.StripPrefix("/", http.FileServer(http.Dir(dir)))
			mux.Handle("/", strip)
			return nil
		}
	}
	return errors.New("static files not found")
}
