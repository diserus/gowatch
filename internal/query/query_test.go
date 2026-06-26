package query

import (
	"testing"
)

func TestParseExpressionSelector(t *testing.T) {
	expr, err := ParseExpression(`go_goroutines{instance="demo-app"}`)
	if err != nil {
		t.Fatalf("ParseExpression returned error: %v", err)
	}

	if expr.Rate {
		t.Fatal("Rate = true, want false")
	}
	if expr.MetricName != "go_goroutines" {
		t.Fatalf("MetricName = %q", expr.MetricName)
	}
	if got := expr.LabelMatch["instance"]; got != "demo-app" {
		t.Fatalf("instance = %q", got)
	}
}

func TestParseExpressionRate(t *testing.T) {
	expr, err := ParseExpression(`rate(http_requests_total{path="/api/orders",status="200"})`)
	if err != nil {
		t.Fatalf("ParseExpression returned error: %v", err)
	}

	if !expr.Rate {
		t.Fatal("Rate = false, want true")
	}
	if got := expr.LabelMatch["path"]; got != "/api/orders" {
		t.Fatalf("path = %q", got)
	}
}

func TestParseExpressionRejectsInvalid(t *testing.T) {
	tests := []string{
		"",
		"BadMetric",
		`metric{label=value}`,
		`rate(metric{label="value"}`,
	}

	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseExpression(input); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
