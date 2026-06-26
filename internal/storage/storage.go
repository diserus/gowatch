package storage

import (
	"context"
	"time"
)

type Storage interface {
	WriteBatch(ctx context.Context, points []MetricPoint) error
	QueryRange(ctx context.Context, q RangeQuery) ([]Series, error)
	QueryLatest(ctx context.Context, name string, labels map[string]string) (float64, time.Time, error)
}

type MetricPoint struct {
	Name      string
	Labels    map[string]string
	Value     float64
	Timestamp time.Time
}

type RangeQuery struct {
	MetricName string
	LabelMatch map[string]string
	From       time.Time
	To         time.Time
	Step       time.Duration
}

type Series struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"`
	Points []Point           `json:"points"`
}

type Point struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

type AlertRule struct {
	ID         int64             `json:"id"`
	Name       string            `json:"name"`
	MetricName string            `json:"metric_name"`
	LabelMatch map[string]string `json:"label_match"`
	Operator   string            `json:"operator"`
	Threshold  float64           `json:"threshold"`
	ForSeconds int               `json:"for_seconds"`
	Severity   string            `json:"severity"`
	Enabled    bool              `json:"enabled"`
	CreatedAt  time.Time         `json:"created_at"`
}

type AlertEvent struct {
	ID          int64      `json:"id"`
	RuleID      int64      `json:"rule_id"`
	RuleName    string     `json:"rule_name,omitempty"`
	Severity    string     `json:"severity,omitempty"`
	MetricName  string     `json:"metric_name,omitempty"`
	FiredAt     time.Time  `json:"fired_at"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
	ValueAtFire float64    `json:"value_at_fire"`
	Notified    bool       `json:"notified"`
}

type AlertRuleInput struct {
	Name       string            `json:"name"`
	MetricName string            `json:"metric_name"`
	LabelMatch map[string]string `json:"label_match"`
	Operator   string            `json:"operator"`
	Threshold  float64           `json:"threshold"`
	ForSeconds int               `json:"for_seconds"`
	Severity   string            `json:"severity"`
	Enabled    bool              `json:"enabled"`
}
