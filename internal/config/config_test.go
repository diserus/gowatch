package config

import (
	"os"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTP.Addr != ":9090" {
		t.Errorf("HTTP.Addr = %q, want %q", cfg.HTTP.Addr, ":9090")
	}
	if cfg.Scrape.Interval.Duration != 15*time.Second {
		t.Errorf("Scrape.Interval = %v, want %v", cfg.Scrape.Interval.Duration, 15*time.Second)
	}
}

func TestValidateMissingDatabase(t *testing.T) {
	_, err := Load("")
	if err == nil {
		t.Error("expected error for missing database URL")
	}
}

func TestValidateInvalidTarget(t *testing.T) {
	tmp := t.TempDir()
	path := tmp + "/bad.yaml"
	if err := os.WriteFile(path, []byte("scrape:\n  interval: 15s\n  timeout: 5s\n  targets:\n    - name: test\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Error("expected error for target missing url")
	}
}

func TestProcessTargetRequiresPID(t *testing.T) {
	tmp := t.TempDir()
	path := tmp + "/bad.yaml"
	if err := os.WriteFile(path, []byte("scrape:\n  interval: 15s\n  timeout: 5s\n  targets:\n    - name: test\n      type: process\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Error("expected error for process target missing pid")
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://env/test")
	t.Setenv("HTTP_ADDR", ":8080")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Errorf("HTTP.Addr = %q, want %q", cfg.HTTP.Addr, ":8080")
	}
}
