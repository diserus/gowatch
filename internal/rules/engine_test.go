package rules

import (
	"context"
	"testing"
	"time"

	"github.com/diser/gowatch/internal/notifier"
	"github.com/diser/gowatch/internal/storage"
)

func TestCompare(t *testing.T) {
	tests := []struct {
		value     float64
		operator  string
		threshold float64
		want      bool
	}{
		{2, ">", 1, true},
		{2, "<", 1, false},
		{2, ">=", 2, true},
		{2, "<=", 2, true},
		{2, "==", 2, true},
	}

	for _, tt := range tests {
		got, err := Compare(tt.value, tt.operator, tt.threshold)
		if err != nil {
			t.Fatalf("Compare returned error: %v", err)
		}
		if got != tt.want {
			t.Fatalf("Compare(%v, %q, %v) = %v, want %v", tt.value, tt.operator, tt.threshold, got, tt.want)
		}
	}
}

func TestEngineHonorsForSeconds(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	store := newFakeStore()
	store.rules = []storage.AlertRule{{
		ID:         1,
		Name:       "High goroutines",
		MetricName: "go_goroutines",
		Operator:   ">",
		Threshold:  10,
		ForSeconds: 60,
		Severity:   "warning",
		Enabled:    true,
	}}
	store.latestValue = 20
	n := &fakeNotifier{}
	engine := NewEngine(store, n, 30*time.Second, nil)

	if err := engine.Check(ctx, now); err != nil {
		t.Fatalf("first check: %v", err)
	}
	if len(store.events) != 0 {
		t.Fatalf("events len = %d, want 0", len(store.events))
	}

	if err := engine.Check(ctx, now.Add(61*time.Second)); err != nil {
		t.Fatalf("second check: %v", err)
	}
	if len(store.events) != 1 {
		t.Fatalf("events len = %d, want 1", len(store.events))
	}
	if n.sent != 1 {
		t.Fatalf("notifications = %d, want 1", n.sent)
	}
}

func TestEngineResolvesActiveAlert(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC)
	store := newFakeStore()
	store.rules = []storage.AlertRule{{
		ID:         1,
		Name:       "Service down",
		MetricName: "up",
		Operator:   "==",
		Threshold:  0,
		ForSeconds: 0,
		Severity:   "critical",
		Enabled:    true,
	}}
	store.latestValue = 0
	engine := NewEngine(store, &fakeNotifier{}, time.Second, nil)

	if err := engine.Check(ctx, now); err != nil {
		t.Fatalf("fire check: %v", err)
	}
	store.latestValue = 1
	if err := engine.Check(ctx, now.Add(time.Second)); err != nil {
		t.Fatalf("resolve check: %v", err)
	}
	if !store.events[0].ResolvedAt.Equal(now.Add(time.Second)) && store.events[0].ResolvedAt.IsZero() {
		t.Fatal("expected event to be resolved")
	}
}

type fakeStore struct {
	rules       []storage.AlertRule
	latestValue float64
	latestErr   error
	events      []fakeEvent
}

type fakeEvent struct {
	storage.AlertEvent
	ResolvedAt time.Time
}

func newFakeStore() *fakeStore {
	return &fakeStore{}
}

func (s *fakeStore) WriteBatch(context.Context, []storage.MetricPoint) error { return nil }
func (s *fakeStore) QueryRange(context.Context, storage.RangeQuery) ([]storage.Series, error) {
	return nil, nil
}
func (s *fakeStore) QueryLatest(context.Context, string, map[string]string) (float64, time.Time, error) {
	return s.latestValue, time.Now(), s.latestErr
}
func (s *fakeStore) ListAlertRules(context.Context, bool) ([]storage.AlertRule, error) {
	return s.rules, nil
}
func (s *fakeStore) ActiveAlertEventByRule(_ context.Context, ruleID int64) (storage.AlertEvent, error) {
	for _, event := range s.events {
		if event.RuleID == ruleID && event.ResolvedAt.IsZero() {
			return event.AlertEvent, nil
		}
	}
	return storage.AlertEvent{}, storage.ErrNotFound
}
func (s *fakeStore) CreateAlertEvent(_ context.Context, ruleID int64, value float64, notified bool) (storage.AlertEvent, error) {
	event := fakeEvent{AlertEvent: storage.AlertEvent{
		ID:          int64(len(s.events) + 1),
		RuleID:      ruleID,
		ValueAtFire: value,
		Notified:    notified,
	}}
	s.events = append(s.events, event)
	return event.AlertEvent, nil
}
func (s *fakeStore) ResolveAlertEvent(_ context.Context, eventID int64) error {
	for i := range s.events {
		if s.events[i].ID == eventID {
			s.events[i].ResolvedAt = time.Date(2026, 6, 26, 12, 0, 1, 0, time.UTC)
			return nil
		}
	}
	return storage.ErrNotFound
}

type fakeNotifier struct {
	sent int
}

func (n *fakeNotifier) Send(context.Context, notifier.AlertEvent) error {
	n.sent++
	return nil
}
