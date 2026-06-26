package scraper

import (
	"strings"
	"testing"
	"time"
)

func TestParseMetrics(t *testing.T) {
	ts := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	input := `
# TYPE go_goroutines gauge
go_goroutines 47

# comment
http_requests_total{method="GET",path="/api/users",status="200"} 1024
http_request_duration_seconds_sum{path="/api/users"} 182.4
`

	points, err := ParseMetrics(strings.NewReader(input), ts)
	if err != nil {
		t.Fatalf("ParseMetrics returned error: %v", err)
	}
	if len(points) != 3 {
		t.Fatalf("points len = %d, want 3", len(points))
	}

	if points[0].Name != "go_goroutines" || points[0].Value != 47 {
		t.Fatalf("unexpected first point: %+v", points[0])
	}
	if got := points[1].Labels["path"]; got != "/api/users" {
		t.Fatalf("path label = %q, want /api/users", got)
	}
	if !points[2].Timestamp.Equal(ts) {
		t.Fatalf("timestamp = %v, want %v", points[2].Timestamp, ts)
	}
}

func TestParseMetricsRejectsInvalidInput(t *testing.T) {
	tests := []string{
		"BadMetric 1",
		"http_requests_total{method=GET} 1",
		"http_requests_total{method=\"GET\"} nope",
		"http_requests_total{method=\"GET\"} 1 trailing",
	}

	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseMetrics(strings.NewReader(input), time.Now()); err == nil {
				t.Fatal("expected parse error")
			}
		})
	}
}

func TestParseLabelsSupportsEscapes(t *testing.T) {
	labels, err := parseLabels(`path="/api/\"quoted\"",method="GET"`)
	if err != nil {
		t.Fatalf("parseLabels returned error: %v", err)
	}
	if got := labels["path"]; got != `/api/"quoted"` {
		t.Fatalf("path = %q", got)
	}
	if got := labels["method"]; got != "GET" {
		t.Fatalf("method = %q", got)
	}
}
