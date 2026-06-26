package scraper

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/diser/gowatch/internal/storage"
)

type Target struct {
	Name string
	URL  string
}

type Scraper struct {
	targets  []Target
	store    storage.Storage
	interval time.Duration
	timeout  time.Duration
	logger   *slog.Logger
}

func New(targets []Target, store storage.Storage, interval, timeout time.Duration, logger *slog.Logger) *Scraper {
	if logger == nil {
		logger = slog.Default()
	}
	return &Scraper{
		targets:  targets,
		store:    store,
		interval: interval,
		timeout:  timeout,
		logger:   logger,
	}
}

func (s *Scraper) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, target := range s.targets {
		target := target
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.runTarget(ctx, target)
		}()
	}
	wg.Wait()
}

func (s *Scraper) runTarget(ctx context.Context, target Target) {
	s.scrapeOnce(ctx, target)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.scrapeOnce(ctx, target)
		case <-ctx.Done():
			return
		}
	}
}

func (s *Scraper) scrapeOnce(parent context.Context, target Target) {
	ctx, cancel := context.WithTimeout(parent, s.timeout)
	defer cancel()

	now := time.Now()
	points, err := s.fetchTarget(ctx, target, now)
	if err != nil {
		s.logger.Error("scrape failed", "target", target.Name, "url", target.URL, "error", err)
		points = []storage.MetricPoint{upPoint(target.Name, 0, now)}
	} else {
		points = append([]storage.MetricPoint{upPoint(target.Name, 1, now)}, points...)
	}

	writeCtx, writeCancel := context.WithTimeout(context.Background(), s.timeout)
	defer writeCancel()
	if err := s.store.WriteBatch(writeCtx, points); err != nil {
		s.logger.Error("write scraped metrics failed", "target", target.Name, "error", err)
	}
}

func (s *Scraper) fetchTarget(ctx context.Context, target Target, ts time.Time) ([]storage.MetricPoint, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	client := &http.Client{Timeout: s.timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	points, err := ParseMetrics(resp.Body, ts)
	if err != nil {
		return nil, fmt.Errorf("parse metrics: %w", err)
	}

	for i := range points {
		if points[i].Labels == nil {
			points[i].Labels = map[string]string{}
		}
		points[i].Labels["instance"] = target.Name
	}

	return points, nil
}

func upPoint(target string, value float64, ts time.Time) storage.MetricPoint {
	return storage.MetricPoint{
		Name:      "up",
		Labels:    map[string]string{"target": target},
		Value:     value,
		Timestamp: ts,
	}
}
