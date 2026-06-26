package exporter

import (
	"fmt"
	"math"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	metricTypeCounter = "counter"
	metricTypeGauge   = "gauge"
)

var defaultStartTime = time.Now()

// Registry stores application metrics and exposes them in GoWatch text format.
type Registry struct {
	mu      sync.RWMutex
	metrics map[string]*metricFamily

	startTime     time.Time
	defaultsOnce  sync.Once
	defaultsDone  chan struct{}
	defaultsStop  chan struct{}
	defaultsClose sync.Once
}

type metricFamily struct {
	name       string
	typ        string
	labelNames []string
	values     map[string]*metricValue
}

type metricValue struct {
	labels map[string]string
	bits   atomic.Uint64
}

// Counter is a monotonically increasing metric.
type Counter struct {
	registry *Registry
	family   *metricFamily
}

// Gauge is a metric that can go up or down.
type Gauge struct {
	registry *Registry
	family   *metricFamily
}

// NewRegistry creates an empty metric registry.
func NewRegistry() *Registry {
	return &Registry{
		metrics:      make(map[string]*metricFamily),
		startTime:    defaultStartTime,
		defaultsDone: make(chan struct{}),
		defaultsStop: make(chan struct{}),
	}
}

// RegisterDefaultGoMetrics starts background collection of basic Go runtime metrics.
func (r *Registry) RegisterDefaultGoMetrics() {
	r.defaultsOnce.Do(func() {
		goroutines := r.NewGauge("go_goroutines")
		heapAlloc := r.NewGauge("go_memory_heap_alloc_bytes")
		heapSys := r.NewGauge("go_memory_heap_sys_bytes")
		gcPause := r.NewCounter("go_gc_pause_seconds_total")
		gcRuns := r.NewCounter("go_gc_runs_total")
		uptime := r.NewCounter("process_uptime_seconds")

		updateDefaultGoMetrics(goroutines, heapAlloc, heapSys, gcPause, gcRuns, uptime, r.startTime)
		close(r.defaultsDone)

		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()

			for {
				select {
				case <-ticker.C:
					updateDefaultGoMetrics(goroutines, heapAlloc, heapSys, gcPause, gcRuns, uptime, r.startTime)
				case <-r.defaultsStop:
					return
				}
			}
		}()
	})
}

// Close stops background collectors owned by the registry.
func (r *Registry) Close() {
	r.defaultsClose.Do(func() {
		close(r.defaultsStop)
	})
}

// NewCounter registers or returns a counter family with the given label names.
func (r *Registry) NewCounter(name string, labels ...string) *Counter {
	family := r.registerFamily(name, metricTypeCounter, labels)
	return &Counter{registry: r, family: family}
}

// NewGauge registers or returns a gauge family with the given label names.
func (r *Registry) NewGauge(name string, labels ...string) *Gauge {
	family := r.registerFamily(name, metricTypeGauge, labels)
	return &Gauge{registry: r, family: family}
}

// Handler returns an HTTP handler that renders all metrics in text format.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.1; charset=utf-8")
		_, _ = w.Write([]byte(r.Format()))
	})
}

// InstrumentHandler wraps a handler and records request count and total duration.
func (r *Registry) InstrumentHandler(path string, next http.Handler) http.Handler {
	requests := r.NewCounter("http_requests_total", "method", "path", "status")
	durationSum := r.NewCounter("http_request_duration_seconds_sum", "path")
	durationCount := r.NewCounter("http_request_duration_seconds_count", "path")

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()

		next.ServeHTTP(recorder, req)

		status := strconv.Itoa(recorder.status)
		requests.Add(1, req.Method, path, status)
		durationSum.Add(time.Since(start).Seconds(), path)
		durationCount.Add(1, path)
	})
}

// Inc increments a counter by 1.
func (c *Counter) Inc(labelValues ...string) {
	c.Add(1, labelValues...)
}

// Add increments a counter by a non-negative value.
func (c *Counter) Add(delta float64, labelValues ...string) {
	if delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		return
	}
	value := c.registry.valueFor(c.family, labelValues)
	atomicAddFloat64(&value.bits, delta)
}

// Value returns the current counter value for a label set.
func (c *Counter) Value(labelValues ...string) float64 {
	return math.Float64frombits(c.registry.valueFor(c.family, labelValues).bits.Load())
}

// Set updates a gauge value.
func (g *Gauge) Set(value float64, labelValues ...string) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	g.registry.valueFor(g.family, labelValues).bits.Store(math.Float64bits(value))
}

// Inc increments a gauge by 1.
func (g *Gauge) Inc(labelValues ...string) {
	g.Add(1, labelValues...)
}

// Dec decrements a gauge by 1.
func (g *Gauge) Dec(labelValues ...string) {
	g.Add(-1, labelValues...)
}

// Add updates a gauge by delta.
func (g *Gauge) Add(delta float64, labelValues ...string) {
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return
	}
	value := g.registry.valueFor(g.family, labelValues)
	atomicAddFloat64(&value.bits, delta)
}

// Value returns the current gauge value for a label set.
func (g *Gauge) Value(labelValues ...string) float64 {
	return math.Float64frombits(g.registry.valueFor(g.family, labelValues).bits.Load())
}

// Format renders all registered metrics in the text protocol from README.md.
func (r *Registry) Format() string {
	r.mu.RLock()
	families := make([]*metricFamily, 0, len(r.metrics))
	for _, family := range r.metrics {
		families = append(families, family.snapshot())
	}
	r.mu.RUnlock()

	sort.Slice(families, func(i, j int) bool {
		return families[i].name < families[j].name
	})

	var b strings.Builder
	for _, family := range families {
		b.WriteString("# TYPE ")
		b.WriteString(family.name)
		b.WriteByte(' ')
		b.WriteString(family.typ)
		b.WriteByte('\n')

		keys := make([]string, 0, len(family.values))
		for key := range family.values {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		for _, key := range keys {
			value := family.values[key]
			b.WriteString(family.name)
			b.WriteString(formatLabels(value.labels, family.labelNames))
			b.WriteByte(' ')
			b.WriteString(strconv.FormatFloat(math.Float64frombits(value.bits.Load()), 'g', -1, 64))
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	return b.String()
}

func (r *Registry) registerFamily(name, typ string, labels []string) *metricFamily {
	r.mu.Lock()
	defer r.mu.Unlock()

	if family, ok := r.metrics[name]; ok {
		return family
	}

	labelNames := append([]string(nil), labels...)
	family := &metricFamily{
		name:       name,
		typ:        typ,
		labelNames: labelNames,
		values:     make(map[string]*metricValue),
	}
	r.metrics[name] = family
	return family
}

func (r *Registry) valueFor(family *metricFamily, labelValues []string) *metricValue {
	labels := buildLabels(family.labelNames, labelValues)
	key := labelKey(labels)

	r.mu.RLock()
	value := family.values[key]
	r.mu.RUnlock()
	if value != nil {
		return value
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if value = family.values[key]; value != nil {
		return value
	}

	value = &metricValue{labels: labels}
	family.values[key] = value
	return value
}

func (f *metricFamily) snapshot() *metricFamily {
	values := make(map[string]*metricValue, len(f.values))
	for key, value := range f.values {
		labels := make(map[string]string, len(value.labels))
		for labelKey, labelValue := range value.labels {
			labels[labelKey] = labelValue
		}
		copyValue := &metricValue{labels: labels}
		copyValue.bits.Store(value.bits.Load())
		values[key] = copyValue
	}

	return &metricFamily{
		name:       f.name,
		typ:        f.typ,
		labelNames: append([]string(nil), f.labelNames...),
		values:     values,
	}
}

func buildLabels(labelNames []string, labelValues []string) map[string]string {
	labels := make(map[string]string, len(labelNames))
	for i, name := range labelNames {
		if i < len(labelValues) {
			labels[name] = labelValues[i]
		} else {
			labels[name] = ""
		}
	}
	return labels
}

func labelKey(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}

	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, key := range keys {
		b.WriteString(key)
		b.WriteByte('=')
		b.WriteString(labels[key])
		b.WriteByte('\xff')
	}
	return b.String()
}

func formatLabels(labels map[string]string, labelOrder []string) string {
	if len(labels) == 0 {
		return ""
	}

	order := append([]string(nil), labelOrder...)
	if len(order) == 0 {
		for key := range labels {
			order = append(order, key)
		}
		sort.Strings(order)
	}

	parts := make([]string, 0, len(labels))
	for _, key := range order {
		value, ok := labels[key]
		if !ok {
			continue
		}
		parts = append(parts, fmt.Sprintf(`%s=%q`, key, value))
	}

	return "{" + strings.Join(parts, ",") + "}"
}

func updateDefaultGoMetrics(goroutines, heapAlloc, heapSys *Gauge, gcPause, gcRuns, uptime *Counter, start time.Time) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	goroutines.Set(float64(runtime.NumGoroutine()))
	heapAlloc.Set(float64(mem.HeapAlloc))
	heapSys.Set(float64(mem.HeapSys))
	gcPause.setAbsolute(float64(mem.PauseTotalNs) / float64(time.Second))
	gcRuns.setAbsolute(float64(mem.NumGC))
	uptime.setAbsolute(time.Since(start).Seconds())
}

func (c *Counter) setAbsolute(value float64, labelValues ...string) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	c.registry.valueFor(c.family, labelValues).bits.Store(math.Float64bits(value))
}

func atomicAddFloat64(bits *atomic.Uint64, delta float64) {
	for {
		oldBits := bits.Load()
		old := math.Float64frombits(oldBits)
		next := old + delta
		if bits.CompareAndSwap(oldBits, math.Float64bits(next)) {
			return
		}
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}
