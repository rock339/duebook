package main

import (
	"testing"
	"time"
)

func TestEnvFallbacks(t *testing.T) {
	t.Setenv("DUEBOOK_TEST_EMPTY", "")
	if got := env("DUEBOOK_TEST_EMPTY", "fallback"); got != "fallback" {
		t.Fatalf("env fallback = %q", got)
	}
	t.Setenv("DUEBOOK_TEST_VALUE", "configured")
	if got := env("DUEBOOK_TEST_VALUE", "fallback"); got != "configured" {
		t.Fatalf("env value = %q", got)
	}
}

func TestDurationEnv(t *testing.T) {
	t.Setenv("DUEBOOK_TEST_DURATION", "")
	if got := durationEnv("DUEBOOK_TEST_DURATION", 6*time.Hour); got != 6*time.Hour {
		t.Fatalf("duration fallback = %s", got)
	}

	t.Setenv("DUEBOOK_TEST_DURATION", "90m")
	if got := durationEnv("DUEBOOK_TEST_DURATION", 6*time.Hour); got != 90*time.Minute {
		t.Fatalf("duration = %s, want 1h30m", got)
	}

	for _, raw := range []string{"not-a-duration", "-5m", "0"} {
		t.Setenv("DUEBOOK_TEST_DURATION", raw)
		if got := durationEnv("DUEBOOK_TEST_DURATION", 6*time.Hour); got != 6*time.Hour {
			t.Fatalf("duration %q = %s, want fallback", raw, got)
		}
	}
}

func TestIntEnv(t *testing.T) {
	t.Setenv("DUEBOOK_TEST_INT", "")
	if got := intEnv("DUEBOOK_TEST_INT", 120); got != 120 {
		t.Fatalf("int fallback = %d", got)
	}

	t.Setenv("DUEBOOK_TEST_INT", "0")
	if got := intEnv("DUEBOOK_TEST_INT", 120); got != 0 {
		t.Fatalf("int zero = %d", got)
	}

	t.Setenv("DUEBOOK_TEST_INT", "45")
	if got := intEnv("DUEBOOK_TEST_INT", 120); got != 45 {
		t.Fatalf("int = %d, want 45", got)
	}

	for _, raw := range []string{"abc", "-1"} {
		t.Setenv("DUEBOOK_TEST_INT", raw)
		if got := intEnv("DUEBOOK_TEST_INT", 120); got != 120 {
			t.Fatalf("int %q = %d, want fallback", raw, got)
		}
	}
}
