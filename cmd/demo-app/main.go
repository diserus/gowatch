package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/diser/gowatch/pkg/exporter"
)

var (
	dbQuerySum   *exporter.Counter
	dbQueryCount *exporter.Counter
)

func main() {
	reg := exporter.NewRegistry()
	defer reg.Close()
	reg.RegisterDefaultGoMetrics()

	ordersProcessed := reg.NewCounter("orders_processed_total", "status")
	apiErrors := reg.NewCounter("api_errors_total", "endpoint", "type")
	dbQuerySum = reg.NewCounter("db_query_duration_seconds_sum", "query")
	dbQueryCount = reg.NewCounter("db_query_duration_seconds_count", "query")
	cacheHits := reg.NewCounter("cache_requests_total", "result")
	usersOnline := reg.NewGauge("users_online")

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			usersOnline.Set(float64(rand.Intn(200) + 50))
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/metrics", reg.Handler())
	mux.Handle("/healthz", reg.InstrumentHandler("/healthz", http.HandlerFunc(healthzHandler)))

	mux.Handle("/api/orders", reg.InstrumentHandler("/api/orders", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			apiErrors.Inc("/api/orders", "method")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		time.Sleep(time.Duration(rand.Intn(120)+20) * time.Millisecond)
		if rand.Intn(10) == 0 {
			ordersProcessed.Inc("failed")
			apiErrors.Inc("/api/orders", "internal")
			http.Error(w, "temporary order processing error", http.StatusInternalServerError)
			return
		}
		simulateDB("get_orders")
		ordersProcessed.Inc("ok")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "count": "42"})
	})))

	mux.Handle("/api/products", reg.InstrumentHandler("/api/products", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			apiErrors.Inc("/api/products", "method")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		time.Sleep(time.Duration(rand.Intn(80)+10) * time.Millisecond)
		if rand.Intn(20) == 0 {
			apiErrors.Inc("/api/products", "timeout")
			http.Error(w, "upstream timeout", http.StatusGatewayTimeout)
			return
		}
		if rand.Intn(2) == 0 {
			cacheHits.Inc("hit")
		} else {
			cacheHits.Inc("miss")
			simulateDB("get_products")
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 1, "name": "Widget", "price": 9.99},
			{"id": 2, "name": "Gadget", "price": 24.99},
		})
	})))

	addr := ":" + envDefault("PORT", "8080")
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("demo app started", "addr", addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("demo app stopped with error", "error", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("demo app shutdown failed", "error", err)
	}
	slog.Info("demo app stopped")
}

func simulateDB(query string) {
	start := time.Now()
	time.Sleep(time.Duration(rand.Intn(40)+5) * time.Millisecond)
	dbQuerySum.Add(time.Since(start).Seconds(), query)
	dbQueryCount.Add(1, query)
}

func healthzHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok\n"))
}

func envDefault(name, fallback string) string {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	return value
}
