package scraper

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/diser/gowatch/internal/hostmetrics"
	"github.com/diser/gowatch/internal/procmetrics"
	"github.com/diser/gowatch/internal/storage"
)

type TargetType string

const (
	TargetHTTP    TargetType = "http"
	TargetProcess TargetType = "process"
	TargetHost    TargetType = "host"
)

type Target struct {
	Name     string
	Type     TargetType
	URL      string
	PID      int
	ProcPath string
}

type Scraper struct {
	targets      []Target
	store        storage.Storage
	interval     time.Duration
	timeout      time.Duration
	logger       *slog.Logger
	httpClient   *http.Client
	procCols     map[string]*procmetrics.Collector
	hostCols     map[string]*hostmetrics.Collector
	mu           sync.Mutex
	onScrapeDone func(target string, success bool, duration time.Duration)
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
		httpClient: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				MaxIdleConns:       10,
				IdleConnTimeout:    30 * time.Second,
				DisableCompression: false,
			},
		},
		procCols: make(map[string]*procmetrics.Collector),
		hostCols: make(map[string]*hostmetrics.Collector),
	}
}

func (s *Scraper) SetOnScrapeDone(fn func(target string, success bool, duration time.Duration)) {
	s.onScrapeDone = fn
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
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	select {
	case <-time.After(2 * time.Second):
		s.scrapeOnce(ctx, target)
	case <-ctx.Done():
		return
	}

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

	startTime := time.Now()
	now := startTime
	points, up, err := s.fetchTarget(ctx, target, now)
	success := err == nil && up
	duration := time.Since(startTime)
	if err != nil {
		s.logger.Error("scrape failed", "target", target.Name, "error", err)
		points = []storage.MetricPoint{upPoint(target.Name, 0, now)}
	} else if up {
		points = append([]storage.MetricPoint{upPoint(target.Name, 1, now)}, points...)
	} else {
		points = append([]storage.MetricPoint{upPoint(target.Name, 0, now)}, points...)
	}

	writeCtx, writeCancel := context.WithTimeout(parent, s.timeout)
	defer writeCancel()
	if err := s.store.WriteBatch(writeCtx, points); err != nil {
		s.logger.Error("write scraped metrics failed", "target", target.Name, "error", err)
	}

	if s.onScrapeDone != nil {
		s.onScrapeDone(target.Name, success, duration)
	}
}

func (s *Scraper) fetchTarget(ctx context.Context, target Target, ts time.Time) ([]storage.MetricPoint, bool, error) {
	if target.Type == TargetHost {
		collector := s.hostCollector(target.ProcPath)
		metrics, err := collector.Collect(ctx)
		if err != nil {
			return nil, false, err
		}
		labels := map[string]string{"target": target.Name, "instance": target.Name}
		points := []storage.MetricPoint{
			{Name: "host_cpu_percent", Labels: labels, Value: metrics.CPUPercent, Timestamp: ts},
			{Name: "host_mem_total_bytes", Labels: labels, Value: float64(metrics.MemTotal), Timestamp: ts},
			{Name: "host_mem_free_bytes", Labels: labels, Value: float64(metrics.MemFree), Timestamp: ts},
			{Name: "host_mem_avail_bytes", Labels: labels, Value: float64(metrics.MemAvail), Timestamp: ts},
			{Name: "host_load1", Labels: labels, Value: metrics.Load1, Timestamp: ts},
			{Name: "host_load5", Labels: labels, Value: metrics.Load5, Timestamp: ts},
			{Name: "host_load15", Labels: labels, Value: metrics.Load15, Timestamp: ts},
		}
		return points, true, nil
	}

	if target.Type == TargetProcess {
		if target.PID <= 0 {
			return nil, false, fmt.Errorf("invalid pid for process target %q", target.Name)
		}
		collector := s.processCollector(target.PID, target.ProcPath)
		metrics, err := collector.Collect(ctx)
		if err != nil {
			return nil, false, err
		}
		points := []storage.MetricPoint{
			{Name: "process_cpu_percent", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: metrics.CPUPercent, Timestamp: ts},
			{Name: "process_rss_bytes", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: float64(metrics.RSSBytes), Timestamp: ts},
			{Name: "process_vsize_bytes", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: float64(metrics.VSizeBytes), Timestamp: ts},
			{Name: "process_threads", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: float64(metrics.Threads), Timestamp: ts},
			{Name: "process_open_fds", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: float64(metrics.OpenFDs), Timestamp: ts},
			{Name: "process_io_read_bytes", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: float64(metrics.IOReadBytes), Timestamp: ts},
			{Name: "process_io_write_bytes", Labels: map[string]string{"target": target.Name, "instance": target.Name}, Value: float64(metrics.IOWriteBytes), Timestamp: ts},
		}
		return points, true, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return nil, false, fmt.Errorf("build request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("http get: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, false, fmt.Errorf("unexpected status: %d", resp.StatusCode)
	}

	points, err := ParseMetrics(resp.Body, ts)
	if err != nil {
		return nil, false, fmt.Errorf("parse metrics: %w", err)
	}

	for i := range points {
		if points[i].Labels == nil {
			points[i].Labels = map[string]string{}
		}
		points[i].Labels["instance"] = target.Name
	}

	return points, true, nil
}

func (s *Scraper) hostCollector(procPath string) *hostmetrics.Collector {
	if procPath == "" {
		procPath = "/proc"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	col, ok := s.hostCols[procPath]
	if !ok {
		col = hostmetrics.NewCollector(procPath)
		s.hostCols[procPath] = col
	}
	return col
}

func (s *Scraper) processCollector(pid int, procPath string) *procmetrics.Collector {
	if procPath == "" {
		procPath = "/proc"
	}
	key := fmt.Sprintf("%s:%d", procPath, pid)
	s.mu.Lock()
	defer s.mu.Unlock()
	col, ok := s.procCols[key]
	if !ok {
		col = procmetrics.NewCollector(pid, procPath)
		s.procCols[key] = col
	}
	return col
}

func upPoint(target string, value float64, ts time.Time) storage.MetricPoint {
	return storage.MetricPoint{
		Name:      "up",
		Labels:    map[string]string{"target": target},
		Value:     value,
		Timestamp: ts,
	}
}
