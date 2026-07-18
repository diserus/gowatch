package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func (s *PostgresStorage) ListAlertRules(ctx context.Context, enabledOnly bool) ([]AlertRule, error) {
	query := `
		SELECT id, name, metric_name, label_match, operator, threshold, for_seconds, severity, enabled, created_at
		FROM alert_rules
	`
	if enabledOnly {
		query += ` WHERE enabled = true`
	}
	query += ` ORDER BY id ASC`

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}
	defer rows.Close()

	rules := make([]AlertRule, 0)
	for rows.Next() {
		rule, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alert rule rows: %w", err)
	}
	return rules, nil
}

func (s *PostgresStorage) CreateAlertRule(ctx context.Context, input AlertRuleInput) (AlertRule, error) {
	if input.LabelMatch == nil {
		input.LabelMatch = map[string]string{}
	}
	labels, err := json.Marshal(input.LabelMatch)
	if err != nil {
		return AlertRule{}, fmt.Errorf("marshal label match: %w", err)
	}
	if input.Severity == "" {
		input.Severity = "warning"
	}
	if input.ForSeconds == 0 {
		input.ForSeconds = 60
	}

	row := s.pool.QueryRow(ctx, `
		INSERT INTO alert_rules (name, metric_name, label_match, operator, threshold, for_seconds, severity, enabled)
		VALUES ($1, $2, $3::jsonb, $4, $5, $6, $7, $8)
		RETURNING id, name, metric_name, label_match, operator, threshold, for_seconds, severity, enabled, created_at
	`, input.Name, input.MetricName, string(labels), input.Operator, input.Threshold, input.ForSeconds, input.Severity, input.Enabled)

	return scanAlertRule(row)
}

func (s *PostgresStorage) DeleteAlertRule(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM alert_rules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete alert rule: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStorage) ListActiveAlertEvents(ctx context.Context) ([]AlertEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.rule_id, r.name, r.severity, r.metric_name, e.fired_at, e.resolved_at, e.value_at_fire, e.notified
		FROM alert_events e
		JOIN alert_rules r ON r.id = e.rule_id
		WHERE e.resolved_at IS NULL
		ORDER BY e.fired_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list active alert events: %w", err)
	}
	defer rows.Close()

	events := make([]AlertEvent, 0)
	for rows.Next() {
		event, err := scanAlertEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("active alert event rows: %w", err)
	}
	return events, nil
}

func (s *PostgresStorage) ListAlertEvents(ctx context.Context, ruleID int64) ([]AlertEvent, error) {
	query := `
		SELECT e.id, e.rule_id, r.name, r.severity, r.metric_name, e.fired_at, e.resolved_at, e.value_at_fire, e.notified
		FROM alert_events e
		JOIN alert_rules r ON r.id = e.rule_id
	`
	args := []any{}
	if ruleID > 0 {
		query += ` WHERE e.rule_id = $1`
		args = append(args, ruleID)
	}
	query += ` ORDER BY e.fired_at DESC LIMIT 200`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list alert events: %w", err)
	}
	defer rows.Close()

	events := make([]AlertEvent, 0)
	for rows.Next() {
		event, err := scanAlertEvent(rows)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alert event rows: %w", err)
	}
	return events, nil
}

func (s *PostgresStorage) ActiveAlertEventByRule(ctx context.Context, ruleID int64) (AlertEvent, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT e.id, e.rule_id, r.name, r.severity, r.metric_name, e.fired_at, e.resolved_at, e.value_at_fire, e.notified
		FROM alert_events e
		JOIN alert_rules r ON r.id = e.rule_id
		WHERE e.rule_id = $1 AND e.resolved_at IS NULL
		ORDER BY e.fired_at DESC
		LIMIT 1
	`, ruleID)

	event, err := scanAlertEvent(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return AlertEvent{}, ErrNotFound
	}
	return event, err
}

func (s *PostgresStorage) CreateAlertEvent(ctx context.Context, ruleID int64, value float64, notified bool) (AlertEvent, error) {
	row := s.pool.QueryRow(ctx, `
		INSERT INTO alert_events (rule_id, value_at_fire, notified)
		VALUES ($1, $2, $3)
		RETURNING id, rule_id, fired_at, resolved_at, value_at_fire, notified
	`, ruleID, value, notified)

	var event AlertEvent
	if err := row.Scan(&event.ID, &event.RuleID, &event.FiredAt, &event.ResolvedAt, &event.ValueAtFire, &event.Notified); err != nil {
		return AlertEvent{}, fmt.Errorf("create alert event: %w", err)
	}
	return event, nil
}

func (s *PostgresStorage) ResolveAlertEvent(ctx context.Context, eventID int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE alert_events SET resolved_at = now() WHERE id = $1 AND resolved_at IS NULL`, eventID)
	if err != nil {
		return fmt.Errorf("resolve alert event: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAlertRule(row rowScanner) (AlertRule, error) {
	var (
		rule      AlertRule
		rawLabels []byte
	)
	if err := row.Scan(
		&rule.ID,
		&rule.Name,
		&rule.MetricName,
		&rawLabels,
		&rule.Operator,
		&rule.Threshold,
		&rule.ForSeconds,
		&rule.Severity,
		&rule.Enabled,
		&rule.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AlertRule{}, ErrNotFound
		}
		return AlertRule{}, fmt.Errorf("scan alert rule: %w", err)
	}
	rule.LabelMatch = map[string]string{}
	if err := json.Unmarshal(rawLabels, &rule.LabelMatch); err != nil {
		return AlertRule{}, fmt.Errorf("unmarshal alert rule labels: %w", err)
	}
	return rule, nil
}

func scanAlertEvent(row rowScanner) (AlertEvent, error) {
	var event AlertEvent
	if err := row.Scan(
		&event.ID,
		&event.RuleID,
		&event.RuleName,
		&event.Severity,
		&event.MetricName,
		&event.FiredAt,
		&event.ResolvedAt,
		&event.ValueAtFire,
		&event.Notified,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AlertEvent{}, ErrNotFound
		}
		return AlertEvent{}, fmt.Errorf("scan alert event: %w", err)
	}
	return event, nil
}
