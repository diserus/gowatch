package notifier

import (
	"strings"
	"testing"
	"time"
)

func TestFormatEmail(t *testing.T) {
	alert := AlertEvent{
		RuleName:  "Service down",
		Severity:  "critical",
		Metric:    "up",
		Value:     0,
		Threshold: 0,
		FiredAt:   time.Date(2026, 6, 26, 12, 0, 0, 0, time.UTC),
	}

	got := FormatEmail("gowatch@example.com", "admin@example.com", alert)

	assertEmailContains(t, got, "Subject: [GoWatch] critical: Service down")
	assertEmailContains(t, got, "Rule: Service down")
	assertEmailContains(t, got, "Metric: up")
	assertEmailContains(t, got, "Fired at: 2026-06-26T12:00:00Z")
}

func assertEmailContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Fatalf("expected email to contain %q\n%s", needle, haystack)
	}
}
