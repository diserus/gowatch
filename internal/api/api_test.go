package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/diser/gowatch/internal/storage"
)

type fakeStore struct {
	latest      map[string]map[string]storage.MetricPoint
	rangeSeries []storage.Series
	alerts      []storage.AlertEvent
	rules       []storage.AlertRule
	createdRule *storage.AlertRule
	deletedID   int64
}

func (f *fakeStore) WriteBatch(ctx context.Context, points []storage.MetricPoint) error { return nil }
func (f *fakeStore) QueryRange(ctx context.Context, q storage.RangeQuery) ([]storage.Series, error) {
	return f.rangeSeries, nil
}
func (f *fakeStore) QueryLatest(ctx context.Context, name string, labels map[string]string) (float64, time.Time, error) {
	for _, point := range f.latest[name] {
		match := true
		for k, v := range labels {
			if point.Labels[k] != v {
				match = false
				break
			}
		}
		if match {
			return point.Value, point.Timestamp, nil
		}
	}
	return 0, time.Time{}, storage.ErrNotFound
}
func (f *fakeStore) ListActiveAlertEvents(ctx context.Context) ([]storage.AlertEvent, error) {
	return f.alerts, nil
}
func (f *fakeStore) ListAlertEvents(ctx context.Context, ruleID int64) ([]storage.AlertEvent, error) {
	return f.alerts, nil
}
func (f *fakeStore) ListAlertRules(ctx context.Context, enabledOnly bool) ([]storage.AlertRule, error) {
	return f.rules, nil
}
func (f *fakeStore) CreateAlertRule(ctx context.Context, input storage.AlertRuleInput) (storage.AlertRule, error) {
	f.createdRule = &storage.AlertRule{ID: 1, Name: input.Name, MetricName: input.MetricName, Operator: input.Operator, Threshold: input.Threshold, ForSeconds: input.ForSeconds, Severity: input.Severity, Enabled: input.Enabled}
	return *f.createdRule, nil
}
func (f *fakeStore) DeleteAlertRule(ctx context.Context, id int64) error {
	f.deletedID = id
	return nil
}

func TestHandleTargets(t *testing.T) {
	store := &fakeStore{}
	h := NewHandler(store, []Target{{Name: "svc", URL: "http://localhost:8080/metrics"}})

	req := httptest.NewRequest(http.MethodGet, "/api/targets", nil)
	w := httptest.NewRecorder()
	h.handleTargets(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestHandleMetricLatestMissingName(t *testing.T) {
	store := &fakeStore{}
	h := NewHandler(store, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/metrics/latest", nil)
	w := httptest.NewRecorder()
	h.handleMetricLatest(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestHandleCreateAlertRule(t *testing.T) {
	store := &fakeStore{}
	h := NewHandler(store, nil)

	body := `{"name":"test","metric_name":"up","operator":">","threshold":0,"severity":"critical"}`
	req := httptest.NewRequest(http.MethodPost, "/api/alerts/rules", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.handleCreateAlertRule(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusCreated)
	}
	if store.createdRule == nil || store.createdRule.Name != "test" {
		t.Error("rule not created")
	}
}

func TestHandleDeleteAlertRule(t *testing.T) {
	store := &fakeStore{}
	store.rules = []storage.AlertRule{{ID: 5, Name: "test", Enabled: true}}
	h := NewHandler(store, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /api/alerts/rules/{id}", h.handleDeleteAlertRule)

	req := httptest.NewRequest(http.MethodDelete, "/api/alerts/rules/5", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusNoContent)
	}
	if store.deletedID != 5 {
		t.Errorf("deletedID = %d, want %d", store.deletedID, 5)
	}
}
