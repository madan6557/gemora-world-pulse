package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/store"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func setupTestServer(t *testing.T, auth AuthConfig) (*httptest.Server, *store.SQLiteStore) {
	t.Helper()
	p, err := worldpack.GenerateDraftPack("starter-mvp")
	if err != nil {
		t.Fatal(err)
	}
	eng, err := sim.NewEngine(p, 42)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	srv, err := NewServer(eng, st, Config{
		KeepDailyDays: 364,
		Auth:          auth,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

func TestAPIAuthETagAndSingleCurrency(t *testing.T) {
	ts, _ := setupTestServer(t, AuthConfig{
		DevOpenRead:     false,
		AdminKey:        "adm-secret",
		ReadKeys:        map[string]string{"read-svc": "svc-wiki"},
		RateLimitPerMin: 600,
		Burst:           30,
	})

	// Missing key -> 401
	res, err := http.Get(ts.URL + "/v1/pulse")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", res.StatusCode)
	}

	// Read key -> 200 with ETag
	req, _ := http.NewRequest("GET", ts.URL+"/v1/currency", nil)
	req.Header.Set("X-API-Key", "read-svc")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with read key, got %d", res.StatusCode)
	}
	if body["currency_code"] != "KRM" || body["single_currency"] != true {
		t.Fatalf("expected single currency KRM response, got %+v", body)
	}
	if body["reference_fiat"] != "IDR" || body["base_idr_per_krm"] != 1200.0 || body["floor_idr_per_krm"] != 100.0 {
		t.Fatalf("unexpected IDR reference metadata: %+v", body)
	}
	idrPerKRM, ok := body["idr_per_krm"].(float64)
	if !ok || idrPerKRM < 100.0 {
		t.Fatalf("invalid idr_per_krm: %+v", body["idr_per_krm"])
	}
	if krmPerIDR, ok := body["krm_per_idr"].(float64); !ok || krmPerIDR <= 0 {
		t.Fatalf("invalid krm_per_idr: %+v", body["krm_per_idr"])
	}
	if _, ok := body["idr_change_vs_base_pct"].(float64); !ok {
		t.Fatalf("missing idr_change_vs_base_pct: %+v", body)
	}
	if supIDR, ok := body["total_supply_idr"].(float64); !ok || supIDR <= 0 {
		t.Fatalf("invalid total_supply_idr: %+v", body["total_supply_idr"])
	}
	if resIDR, ok := body["total_reserve_idr"].(float64); !ok || resIDR <= 0 {
		t.Fatalf("invalid total_reserve_idr: %+v", body["total_reserve_idr"])
	}
	if facs, ok := body["factions"].([]any); !ok || len(facs) == 0 {
		t.Fatalf("expected factions list in /v1/currency")
	} else {
		f0 := facs[0].(map[string]any)
		if v, ok := f0["effective_idr_per_krm"].(float64); !ok || v < 100.0 {
			t.Fatalf("invalid faction effective_idr_per_krm: %+v", f0)
		}
	}

	// Markets endpoint includes price_idr per quote.
	mReq, _ := http.NewRequest("GET", ts.URL+"/v1/markets", nil)
	mReq.Header.Set("X-API-Key", "read-svc")
	mRes, err := http.DefaultClient.Do(mReq)
	if err != nil {
		t.Fatal(err)
	}
	var mBody map[string]any
	_ = json.NewDecoder(mRes.Body).Decode(&mBody)
	mRes.Body.Close()
	if mRes.StatusCode != http.StatusOK || mBody["reference_fiat"] != "IDR" {
		t.Fatalf("expected 200 and reference_fiat=IDR on /v1/markets, got %d %+v", mRes.StatusCode, mBody["reference_fiat"])
	}
	if mkts, ok := mBody["markets"].([]any); !ok || len(mkts) == 0 {
		t.Fatalf("expected markets list")
	} else {
		q0 := mkts[0].(map[string]any)
		if v, ok := q0["price_idr"].(float64); !ok || v <= 0 {
			t.Fatalf("invalid market price_idr: %+v", q0)
		}
	}
	etag := res.Header.Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag header")
	}

	// Same ETag -> 304 Not Modified
	req2, _ := http.NewRequest("GET", ts.URL+"/v1/currency", nil)
	req2.Header.Set("X-API-Key", "read-svc")
	req2.Header.Set("If-None-Match", etag)
	res2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	res2.Body.Close()
	if res2.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 for matching ETag, got %d", res2.StatusCode)
	}

	// Read key cannot access admin endpoint -> 403
	admReq, _ := http.NewRequest("POST", ts.URL+"/v1/admin/tick", bytes.NewBufferString(`{"days":2}`))
	admReq.Header.Set("X-API-Key", "read-svc")
	res3, err := http.DefaultClient.Do(admReq)
	if err != nil {
		t.Fatal(err)
	}
	res3.Body.Close()
	if res3.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for read key on admin endpoint, got %d", res3.StatusCode)
	}

	// Admin key advances tick -> 200
	admReq2, _ := http.NewRequest("POST", ts.URL+"/v1/admin/tick", bytes.NewBufferString(`{"days":3}`))
	admReq2.Header.Set("Authorization", "Bearer adm-secret")
	res4, err := http.DefaultClient.Do(admReq2)
	if err != nil {
		t.Fatal(err)
	}
	var tickBody map[string]any
	_ = json.NewDecoder(res4.Body).Decode(&tickBody)
	res4.Body.Close()
	if res4.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for admin tick, got %d", res4.StatusCode)
	}
	if v, ok := tickBody["idr_per_krm"].(float64); !ok || v < 100.0 {
		t.Fatalf("expected valid idr_per_krm in tick response, got %+v", tickBody)
	}

	// Currency history exposes IDR reference metadata and daily IDR series.
	hReq, _ := http.NewRequest("GET", ts.URL+"/v1/currency/history?limit=10", nil)
	hReq.Header.Set("X-API-Key", "read-svc")
	hRes, err := http.DefaultClient.Do(hReq)
	if err != nil {
		t.Fatal(err)
	}
	var hBody map[string]any
	_ = json.NewDecoder(hRes.Body).Decode(&hBody)
	hRes.Body.Close()
	if hRes.StatusCode != http.StatusOK || hBody["reference_fiat"] != "IDR" || hBody["base_idr_per_krm"] != 1200.0 {
		t.Fatalf("unexpected /v1/currency/history response: %d %+v", hRes.StatusCode, hBody)
	}
	if pts, ok := hBody["points"].([]any); !ok || len(pts) == 0 {
		t.Fatalf("expected monetary history points, got %+v", hBody["points"])
	} else {
		p0 := pts[0].(map[string]any)
		if v, ok := p0["idr_per_krm"].(float64); !ok || v < 100.0 {
			t.Fatalf("invalid history idr_per_krm: %+v", p0)
		}
	}

	// OpenAPI spec available
	specRes, err := http.Get(ts.URL + "/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	specRes.Body.Close()
	if specRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /openapi.yaml, got %d", specRes.StatusCode)
	}
}

func TestAPIRateLimitAndSSE(t *testing.T) {
	ts, _ := setupTestServer(t, AuthConfig{
		DevOpenRead:     false,
		AdminKey:        "adm-secret",
		ReadKeys:        map[string]string{"rl-key": "svc-bot"},
		RateLimitPerMin: 60,
		Burst:           2,
	})

	// Exhaust burst=2 then expect 429.
	var got429 bool
	for i := 0; i < 5; i++ {
		req, _ := http.NewRequest("GET", ts.URL+"/v1/pulse", nil)
		req.Header.Set("X-API-Key", "rl-key")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("expected HTTP 429 when exceeding token bucket burst")
	}

	// Verify SSE receives tick event triggered by admin POST.
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	sseReq, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/v1/stream?topics=tick", nil)
	sseReq.Header.Set("X-API-Key", "adm-secret")
	sseRes, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseRes.Body.Close()

	go func() {
		time.Sleep(150 * time.Millisecond)
		r, _ := http.NewRequest("POST", ts.URL+"/v1/admin/tick", bytes.NewBufferString(`{"days":1}`))
		r.Header.Set("X-API-Key", "adm-secret")
		resp, _ := http.DefaultClient.Do(r)
		if resp != nil {
			resp.Body.Close()
		}
	}()

	scanner := bufio.NewScanner(sseRes.Body)
	var sawTick, sawID, sawRetry bool
	var firstID string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "retry: 3000" {
			sawRetry = true
		}
		if strings.HasPrefix(line, "id: ") {
			sawID = true
			firstID = strings.TrimPrefix(line, "id: ")
		}
		if strings.HasPrefix(line, "event: tick") {
			sawTick = true
			break
		}
	}
	if !sawTick || !sawID || !sawRetry {
		t.Fatalf("expected retry/id/tick SSE lines, got retry=%v id=%v tick=%v", sawRetry, sawID, sawTick)
	}
	sseRes.Body.Close()

	// Trigger a second tick while disconnected, then reconnect with Last-Event-ID and verify replay.
	r2, _ := http.NewRequest("POST", ts.URL+"/v1/admin/tick", bytes.NewBufferString(`{"days":1}`))
	r2.Header.Set("X-API-Key", "adm-secret")
	resp2, err := http.DefaultClient.Do(r2)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()

	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	reReq, _ := http.NewRequestWithContext(ctx2, "GET", ts.URL+"/v1/stream?topics=tick", nil)
	reReq.Header.Set("X-API-Key", "adm-secret")
	reReq.Header.Set("Last-Event-ID", firstID)
	reRes, err := http.DefaultClient.Do(reReq)
	if err != nil {
		t.Fatal(err)
	}
	defer reRes.Body.Close()

	sc2 := bufio.NewScanner(reRes.Body)
	var replayed bool
	for sc2.Scan() {
		line := sc2.Text()
		if strings.HasPrefix(line, "event: tick") {
			replayed = true
			break
		}
	}
	if !replayed {
		t.Fatal("expected missed tick frame to replay via Last-Event-ID")
	}
}
