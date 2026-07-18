package notifier

import (
	"context"
	"fmt"
	"log/slog"
	"net/smtp"
	"strings"
	"sync"
	"time"
)

type Notifier interface {
	Send(ctx context.Context, alert AlertEvent) error
}

type AlertEvent struct {
	RuleName  string
	Severity  string
	Metric    string
	Value     float64
	Threshold float64
	FiredAt   time.Time
}

type EmailConfig struct {
	Host           string
	Port           int
	Username       string
	Password       string
	From           string
	To             string
	RateLimitEvery time.Duration
}

type EmailNotifier struct {
	cfg      EmailConfig
	now      func() time.Time
	mu       sync.Mutex
	lastSent map[string]time.Time
}

func NewEmailNotifier(cfg EmailConfig) *EmailNotifier {
	if cfg.Port == 0 {
		cfg.Port = 587
	}
	if cfg.RateLimitEvery == 0 {
		cfg.RateLimitEvery = 10 * time.Minute
	}
	return &EmailNotifier{
		cfg:      cfg,
		now:      time.Now,
		lastSent: make(map[string]time.Time),
	}
}

func (n *EmailNotifier) Send(ctx context.Context, alert AlertEvent) error {
	key := alert.RuleName + ":" + alert.Severity
	now := n.now()

	n.mu.Lock()
	if last, ok := n.lastSent[key]; ok && now.Sub(last) < n.cfg.RateLimitEvery {
		n.mu.Unlock()
		return nil
	}
	n.lastSent[key] = now
	n.mu.Unlock()

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	addr := fmt.Sprintf("%s:%d", n.cfg.Host, n.cfg.Port)
	auth := smtp.PlainAuth("", n.cfg.Username, n.cfg.Password, n.cfg.Host)
	message := FormatEmail(n.cfg.From, n.cfg.To, alert)
	if err := smtp.SendMail(addr, auth, n.cfg.From, []string{n.cfg.To}, []byte(message)); err != nil {
		n.mu.Lock()
		delete(n.lastSent, key)
		n.mu.Unlock()
		return fmt.Errorf("send email: %w", err)
	}

	slog.Info("email sent", "to", n.cfg.To, "alert", alert.RuleName, "severity", alert.Severity)
	return nil
}

func FormatEmail(from, to string, alert AlertEvent) string {
	subject := fmt.Sprintf("[GoWatch] %s: %s", alert.Severity, alert.RuleName)
	body := fmt.Sprintf(
		"Rule: %s\nSeverity: %s\nMetric: %s\nValue: %.6g\nThreshold: %.6g\nFired at: %s\n",
		alert.RuleName,
		alert.Severity,
		alert.Metric,
		alert.Value,
		alert.Threshold,
		alert.FiredAt.Format(time.RFC3339),
	)

	headers := []string{
		"From: " + from,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
	}
	return strings.Join(headers, "\r\n") + "\r\n\r\n" + body
}

type LogNotifier struct {
	logger *slog.Logger
}

func NewLogNotifier(logger *slog.Logger) *LogNotifier {
	if logger == nil {
		logger = slog.Default()
	}
	return &LogNotifier{logger: logger}
}

func (n *LogNotifier) Send(_ context.Context, alert AlertEvent) error {
	n.logger.Warn("alert fired",
		"rule", alert.RuleName,
		"severity", alert.Severity,
		"metric", alert.Metric,
		"value", alert.Value,
		"threshold", alert.Threshold,
		"fired_at", alert.FiredAt,
	)
	return nil
}
