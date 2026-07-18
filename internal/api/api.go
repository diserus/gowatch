package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/diser/gowatch/internal/query"
	"github.com/diser/gowatch/internal/storage"
)

type Target struct {
	Name string
	URL  string
	Type string
}

type Handler struct {
	store   Store
	query   *query.Engine
	targets []Target
	now     func() time.Time
}

type Store interface {
	storage.Storage
	ListActiveAlertEvents(ctx context.Context) ([]storage.AlertEvent, error)
	ListAlertEvents(ctx context.Context, ruleID int64) ([]storage.AlertEvent, error)
	ListAlertRules(ctx context.Context, enabledOnly bool) ([]storage.AlertRule, error)
	CreateAlertRule(ctx context.Context, input storage.AlertRuleInput) (storage.AlertRule, error)
	DeleteAlertRule(ctx context.Context, id int64) error
}

func NewHandler(store Store, targets []Target) *Handler {
	return &Handler{
		store:   store,
		query:   query.NewEngine(store),
		targets: append([]Target(nil), targets...),
		now:     time.Now,
	}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/targets", h.handleTargets)
	mux.HandleFunc("GET /api/metrics/latest", h.handleMetricLatest)
	mux.HandleFunc("GET /api/metrics/range", h.handleMetricRange)
	mux.HandleFunc("GET /api/alerts/active", h.handleActiveAlerts)
	mux.HandleFunc("GET /api/alerts/history", h.handleAlertHistory)
	mux.HandleFunc("GET /api/alerts/rules", h.handleAlertRules)
	mux.HandleFunc("POST /api/alerts/rules", h.handleCreateAlertRule)
	mux.HandleFunc("DELETE /api/alerts/rules/{id}", h.handleDeleteAlertRule)
	return mux
}

func (h *Handler) handleTargets(w http.ResponseWriter, r *http.Request) {
	type responseTarget struct {
		Name       string     `json:"name"`
		URL        string     `json:"url"`
		Type       string     `json:"type"`
		Up         bool       `json:"up"`
		LastScrape *time.Time `json:"last_scrape,omitempty"`
	}

	result := make([]responseTarget, 0, len(h.targets))
	for _, target := range h.targets {
		value, ts, err := h.store.QueryLatest(r.Context(), "up", map[string]string{"target": target.Name})
		item := responseTarget{Name: target.Name, URL: target.URL, Type: target.Type}
		if err == nil {
			item.Up = value == 1
			item.LastScrape = &ts
		} else if !errors.Is(err, storage.ErrNotFound) {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		result = append(result, item)
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleMetricLatest(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	value, ts, err := h.store.QueryLatest(r.Context(), name, labelsFromQuery(r, "name"))
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "metric not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"name":      name,
		"labels":    labelsFromQuery(r, "name"),
		"value":     value,
		"timestamp": ts,
	})
}

func (h *Handler) handleMetricRange(w http.ResponseWriter, r *http.Request) {
	expr, err := expressionFromRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	to, err := parseTimeParam(r, "to", h.now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	fromDefault := to.Add(-time.Hour)
	from, err := parseTimeParam(r, "from", fromDefault)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	step, err := parseDurationParam(r, "step", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	series, err := h.query.QueryRange(ctx, expr, from, to, step)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"query":  requestQueryLabel(r, expr),
		"from":   from,
		"to":     to,
		"step":   step.String(),
		"series": series,
	})
}

func (h *Handler) handleActiveAlerts(w http.ResponseWriter, r *http.Request) {
	events, err := h.store.ListActiveAlertEvents(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (h *Handler) handleAlertHistory(w http.ResponseWriter, r *http.Request) {
	var ruleID int64
	if v := r.URL.Query().Get("rule_id"); v != "" {
		var err error
		ruleID, err = strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "rule_id must be an integer")
			return
		}
	}
	events, err := h.store.ListAlertEvents(r.Context(), ruleID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (h *Handler) handleAlertRules(w http.ResponseWriter, r *http.Request) {
	rules, err := h.store.ListAlertRules(r.Context(), false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (h *Handler) handleCreateAlertRule(w http.ResponseWriter, r *http.Request) {
	var input storage.AlertRuleInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := validateAlertRule(input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.LabelMatch == nil {
		input.LabelMatch = map[string]string{}
	}
	if input.Severity == "" {
		input.Severity = "warning"
	}
	if input.ForSeconds == 0 {
		input.ForSeconds = 60
	}

	rule, err := h.store.CreateAlertRule(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (h *Handler) handleDeleteAlertRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid rule id")
		return
	}
	if err := h.store.DeleteAlertRule(r.Context(), id); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func expressionFromRequest(r *http.Request) (query.Expression, error) {
	if raw := r.URL.Query().Get("query"); raw != "" {
		return query.ParseExpression(raw)
	}

	name := r.URL.Query().Get("name")
	if name == "" {
		return query.Expression{}, errors.New("name or query is required")
	}
	return query.Expression{
		MetricName: name,
		LabelMatch: labelsFromQuery(r, "name", "from", "to", "step"),
	}, nil
}

func labelsFromQuery(r *http.Request, skip ...string) map[string]string {
	skipSet := make(map[string]struct{}, len(skip))
	for _, key := range skip {
		skipSet[key] = struct{}{}
	}

	labels := map[string]string{}
	for key, values := range r.URL.Query() {
		if _, ok := skipSet[key]; ok || len(values) == 0 {
			continue
		}
		labels[key] = values[len(values)-1]
	}
	return labels
}

func parseTimeParam(r *http.Request, name string, fallback time.Time) (time.Time, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback, nil
	}

	if unix, err := strconv.ParseInt(value, 10, 64); err == nil {
		return time.Unix(unix, 0), nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, errors.New(name + " must be RFC3339 or unix seconds")
	}
	return parsed, nil
}

func parseDurationParam(r *http.Request, name string, fallback time.Duration) (time.Duration, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, errors.New(name + " must be a duration like 1m or 5m")
	}
	return parsed, nil
}

func requestQueryLabel(r *http.Request, expr query.Expression) string {
	if raw := r.URL.Query().Get("query"); raw != "" {
		return raw
	}
	return expr.MetricName
}

func validateAlertRule(input storage.AlertRuleInput) error {
	if input.Name == "" {
		return errors.New("name is required")
	}
	if input.MetricName == "" {
		return errors.New("metric_name is required")
	}
	switch input.Operator {
	case ">", "<", ">=", "<=", "==":
	default:
		return errors.New("operator must be one of >, <, >=, <=, ==")
	}
	if input.ForSeconds < 0 {
		return errors.New("for_seconds must be non-negative")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
