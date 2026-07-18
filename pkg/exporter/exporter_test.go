package exporter

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRegistryFormatsMetrics(t *testing.T) {
	reg := NewRegistry()
	counter := reg.NewCounter("orders_processed_total", "status")
	gauge := reg.NewGauge("queue_depth", "name")

	counter.Add(3, "ok")
	gauge.Set(12, "billing")

	got := reg.Format()

	assertContains(t, got, "# TYPE orders_processed_total counter")
	assertContains(t, got, `orders_processed_total{status="ok"} 3`)
	assertContains(t, got, "# TYPE queue_depth gauge")
	assertContains(t, got, `queue_depth{name="billing"} 12`)
}

func TestDefaultGoMetricsAreCollected(t *testing.T) {
	reg := NewRegistry()
	defer reg.Close()

	reg.RegisterDefaultGoMetrics()

	select {
	case <-reg.defaultsDone:
	case <-time.After(time.Second):
		t.Fatal("default metrics were not collected")
	}

	got := reg.Format()

	assertContains(t, got, "go_goroutines ")
	assertContains(t, got, "go_memory_heap_alloc_bytes ")
	assertContains(t, got, "go_memory_heap_sys_bytes ")
	assertContains(t, got, "go_memory_heap_inuse_bytes ")
	assertContains(t, got, "go_memory_heap_objects ")
	assertContains(t, got, "go_memory_stack_inuse_bytes ")
	assertContains(t, got, "go_gc_pause_seconds_total ")
	assertContains(t, got, "go_gc_runs_total ")
	assertContains(t, got, "process_uptime_seconds ")
}

func TestInstrumentHandlerRecordsRequests(t *testing.T) {
	reg := NewRegistry()
	handler := reg.InstrumentHandler("/api/users", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusTeapot {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusTeapot)
	}

	got := reg.Format()
	assertContains(t, got, `http_requests_total{method="GET",path="/api/users",status="418"} 1`)
	assertContains(t, got, `http_request_duration_seconds_count{path="/api/users"} 1`)
	assertContains(t, got, `http_request_duration_seconds_sum{path="/api/users"}`)
}

func TestMetricsAreConcurrentSafe(t *testing.T) {
	reg := NewRegistry()
	counter := reg.NewCounter("requests_total", "worker")
	gauge := reg.NewGauge("active_workers")

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				counter.Inc("a")
				gauge.Inc()
				gauge.Dec()
				_ = reg.Format()
			}
		}()
	}
	wg.Wait()

	if got := counter.Value("a"); got != 10000 {
		t.Fatalf("counter = %v, want 10000", got)
	}
}

func assertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("expected output to contain %q\noutput:\n%s", needle, haystack)
	}
}
