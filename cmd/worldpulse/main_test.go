package main

import "testing"

func TestResolveListenAddrAndDBTarget(t *testing.T) {
	envFrom := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	if got := resolveListenAddr("", envFrom(map[string]string{})); got != "127.0.0.1:8190" {
		t.Fatalf("default listen mismatch: %s", got)
	}
	if got := resolveListenAddr("", envFrom(map[string]string{"PORT": "8080"})); got != "0.0.0.0:8080" {
		t.Fatalf("PORT listen mismatch: %s", got)
	}
	if got := resolveListenAddr("", envFrom(map[string]string{"PORT": "8080", "WORLDPULSE_LISTEN": "127.0.0.1:9000"})); got != "127.0.0.1:9000" {
		t.Fatalf("WORLDPULSE_LISTEN precedence mismatch: %s", got)
	}
	if got := resolveListenAddr("0.0.0.0:7000", envFrom(map[string]string{"PORT": "8080"})); got != "0.0.0.0:7000" {
		t.Fatalf("flag precedence mismatch: %s", got)
	}

	if got := resolveDBTarget("", envFrom(map[string]string{})); got != "data/worldpulse.db" {
		t.Fatalf("default DB mismatch: %s", got)
	}
	if got := resolveDBTarget("", envFrom(map[string]string{"WORLDPULSE_DB": "/data/wp.db"})); got != "/data/wp.db" {
		t.Fatalf("WORLDPULSE_DB mismatch: %s", got)
	}
	if got := resolveDBTarget("", envFrom(map[string]string{"DATABASE_URL": "postgresql://u:p@pg:5432/app", "WORLDPULSE_DB": "/data/wp.db"})); got != "postgresql://u:p@pg:5432/app" {
		t.Fatalf("DATABASE_URL precedence mismatch: %s", got)
	}
}
