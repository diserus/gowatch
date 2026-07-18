package rules

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/diser/gowatch/internal/notifier"
	"github.com/diser/gowatch/internal/storage"
)

type Store interface {
	storage.Storage
	ListAlertRules(ctx context.Context, enabledOnly bool) ([]storage.AlertRule, error)
	ActiveAlertEventByRule(ctx context.Context, ruleID int64) (storage.AlertEvent, error)
	CreateAlertEvent(ctx context.Context, ruleID int64, value float64, notified bool) (storage.AlertEvent, error)
	ResolveAlertEvent(ctx context.Context, eventID int64) error
}

type Engine struct {
	store           Store
	notifier        notifier.Notifier
	interval        time.Duration
	logger          *slog.Logger
	firstSeen       map[int64]time.Time
	onAlertFired    func(ruleName string)
	onAlertResolved func(ruleName string)
}

func NewEngine(store Store, n notifier.Notifier, interval time.Duration, logger *slog.Logger) *Engine {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	if n == nil {
		n = notifier.NewLogNotifier(logger)
	}
	return &Engine{
		store:     store,
		notifier:  n,
		interval:  interval,
		logger:    logger,
		firstSeen: make(map[int64]time.Time),
	}
}

func (e *Engine) SetOnAlertFired(fn func(ruleName string))    { e.onAlertFired = fn }
func (e *Engine) SetOnAlertResolved(fn func(ruleName string)) { e.onAlertResolved = fn }

func (e *Engine) Run(ctx context.Context) {
	e.logger.Info("rule engine started", "interval", e.interval)

	if err := e.Check(ctx, time.Now()); err != nil {
		e.logger.Error("rule check failed", "error", err)
	}

	ticker := time.NewTicker(e.interval)
	defer ticker.Stop()

	for {
		select {
		case now := <-ticker.C:
			if err := e.Check(ctx, now); err != nil {
				e.logger.Error("rule check failed", "error", err)
			}
		case <-ctx.Done():
			return
		}
	}
}

func (e *Engine) Check(ctx context.Context, now time.Time) error {
	rules, err := e.store.ListAlertRules(ctx, true)
	if err != nil {
		return fmt.Errorf("list rules: %w", err)
	}

	if len(rules) > 0 {
		e.logger.Info("checking alert rules", "count", len(rules))
	}

	for _, rule := range rules {
		if err := e.checkRule(ctx, now, rule); err != nil {
			e.logger.Error("rule evaluation failed", "rule_id", rule.ID, "rule", rule.Name, "error", err)
		}
	}
	return nil
}

func (e *Engine) checkRule(ctx context.Context, now time.Time, rule storage.AlertRule) error {
	value, _, err := e.store.QueryLatest(ctx, rule.MetricName, rule.LabelMatch)
	if errors.Is(err, storage.ErrNotFound) {
		return e.resolveIfActive(ctx, rule)
	}
	if err != nil {
		return fmt.Errorf("query latest: %w", err)
	}

	matches, err := Compare(value, rule.Operator, rule.Threshold)
	if err != nil {
		return err
	}
	if !matches {
		delete(e.firstSeen, rule.ID)
		return e.resolveIfActive(ctx, rule)
	}

	since, ok := e.firstSeen[rule.ID]
	if !ok {
		since = now
		e.firstSeen[rule.ID] = since
	}
	if now.Sub(since) < time.Duration(rule.ForSeconds)*time.Second {
		return nil
	}

	if _, err := e.store.ActiveAlertEventByRule(ctx, rule.ID); err == nil {
		return nil
	} else if !errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("lookup active alert: %w", err)
	}

	alert := notifier.AlertEvent{
		RuleName:  rule.Name,
		Severity:  rule.Severity,
		Metric:    rule.MetricName,
		Value:     value,
		Threshold: rule.Threshold,
		FiredAt:   now,
	}
	notified := true
	if err := e.notifier.Send(ctx, alert); err != nil {
		notified = false
		e.logger.Error("send alert notification failed", "rule_id", rule.ID, "error", err)
	}
	if _, err := e.store.CreateAlertEvent(ctx, rule.ID, value, notified); err != nil {
		return fmt.Errorf("create alert event: %w", err)
	}
	if e.onAlertFired != nil {
		e.onAlertFired(rule.Name)
	}
	e.logger.Warn("alert fired", "rule", rule.Name, "metric", rule.MetricName, "value", value, "threshold", rule.Threshold, "severity", rule.Severity)
	return nil
}

func (e *Engine) resolveIfActive(ctx context.Context, rule storage.AlertRule) error {
	event, err := e.store.ActiveAlertEventByRule(ctx, rule.ID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lookup active alert: %w", err)
	}
	if err := e.store.ResolveAlertEvent(ctx, event.ID); err != nil {
		return fmt.Errorf("resolve alert: %w", err)
	}

	alert := notifier.AlertEvent{
		RuleName:  rule.Name,
		Severity:  "resolved",
		Metric:    rule.MetricName,
		Value:     0,
		Threshold: rule.Threshold,
		FiredAt:   time.Now(),
	}
	if err := e.notifier.Send(ctx, alert); err != nil {
		e.logger.Warn("resolve notification failed", "rule_id", rule.ID, "error", err)
	}

	if e.onAlertResolved != nil {
		e.onAlertResolved(rule.Name)
	}

	return nil
}

func Compare(value float64, operator string, threshold float64) (bool, error) {
	switch operator {
	case ">":
		return value > threshold, nil
	case "<":
		return value < threshold, nil
	case ">=":
		return value >= threshold, nil
	case "<=":
		return value <= threshold, nil
	case "==":
		return value == threshold, nil
	default:
		return false, fmt.Errorf("unsupported operator %q", operator)
	}
}
