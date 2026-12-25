package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/store"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func liveAtlas(t testing.TB, db store.Store) (*Server, time.Time) {
	t.Helper()
	dir := "../../worldpacks/gemora"
	pack, err := worldpack.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := sim.NewEngine(pack, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "present.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if err = eng.LoadCheckpoint(b); err != nil {
		t.Fatal(err)
	}
	anchor := time.Now().Truncate(time.Millisecond).Add(-6 * time.Hour)
	eng.SetAnchor(anchor.UnixMilli())
	s, err := NewServer(eng, db, Config{Auth: AuthConfig{ReadKeys: map[string]string{"reader": "website"}, AdminKey: "writer"}})
	if err != nil {
		t.Fatal(err)
	}
	return s, anchor
}

func TestAnniversaryRollOverAndRecovery(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "pulse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, anchor := liveAtlas(t, st)
	get := func(path, key string, status int) []byte {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-API-Key", key)
		s.mux.ServeHTTP(rr, req)
		if rr.Code != status {
			t.Fatal(path, rr.Code)
		}
		return rr.Body.Bytes()
	}
	get("/v1/atlas", "", 401)
	get("/v1/atlas", "invalid", 403)
	get("/v1/admin/proposals", "reader", 403)
	body := get("/v1/atlas", "reader", 200)
	var data struct {
		Tick     int64
		Regions  []sim.RegionSnapshot
		Routes   []sim.RouteSnapshot
		Calendar []sim.Observance
	}
	if err := json.Unmarshal(body, &data); err != nil || data.Tick != sim.PresentTick || len(data.Routes) != 42 || len(data.Regions) != 26 || len(data.Calendar) != 15 {
		t.Fatal(err, data.Tick, len(data.Routes), len(data.Regions), len(data.Calendar))
	}
	if file := os.Getenv("GEMORA_TEST_SURVEY"); file != "" {
		if err := os.WriteFile(file, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(now time.Time, days int64) {
		if _, err := s.syncClock(now); err != nil {
			t.Fatal(err)
		}
		if s.cache.Get().Tick != sim.PresentTick+days || s.engine.Tick() != sim.PresentTick+days+1 {
			t.Fatal(s.cache.Get().Tick, days)
		}
	}
	check(anchor.Add(sim.DayLength-time.Millisecond), 0)
	check(anchor.Add(sim.DayLength), 1)
	later := anchor.Add(31*sim.DayLength + 14*time.Hour)
	check(later, 29)
	check(later, 31)
	hash := s.engine.StateHash()
	tick, cp, ok, err := st.LoadLatestCheckpoint(worldpack.CanonID)
	if err != nil || !ok || tick != s.engine.Tick() {
		t.Fatal(ok, err, tick)
	}
	s, _ = liveAtlas(t, st)
	if err = s.engine.LoadCheckpoint(cp); err != nil {
		t.Fatal(err)
	}
	if err = s.cache.Refresh(s.engine); err != nil {
		t.Fatal(err)
	}
	check(later.Add(30*time.Second), 31)
	if s.engine.StateHash() != hash || s.engine.Anchor() != anchor.UnixMilli() {
		t.Fatal("repeat after restore")
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.syncClock(later.Add(sim.DayLength)); err == nil || hash != s.engine.StateHash() || s.cache.Get().Tick != sim.PresentTick+31 {
		t.Fatal("failed commit changed state")
	}
}

func BenchmarkAtlas(b *testing.B) {
	s, _ := liveAtlas(b, nil)
	req := httptest.NewRequest("GET", "/v1/atlas", nil)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		s.handleAtlas(w, req)
		if w.Code != 200 {
			b.Fatal(w.Code)
		}
	}
}

func TestIntradayRolloverPublicAPIAndUI(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "public.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s, anchor := liveAtlas(t, st)

	// Advance +30m, +60m, +25h30m, +26h
	checkSlot := func(offset time.Duration, wantDays int64, wantSlot int) {
		if _, err := s.syncClock(anchor.Add(offset)); err != nil {
			t.Fatal(err)
		}
		v := s.cache.Get()
		if v.Tick != sim.PresentTick+wantDays || v.Slot != wantSlot {
			t.Fatalf("at +%v: got tick=%d slot=%d, want +%d slot=%d", offset, v.Tick, v.Slot, wantDays, wantSlot)
		}
	}
	checkSlot(30*time.Minute, 0, 1)
	checkSlot(60*time.Minute, 0, 2)
	checkSlot(25*time.Hour+30*time.Minute, 0, 51)
	checkSlot(26*time.Hour, 1, 0)

	// HTML & JS assets
	for _, tc := range []struct {
		path string
		ct   string
	}{
		{"/", "text/html"},
		{"/assets/app.css", "text/css"},
		{"/assets/app.js", "application/javascript"},
	} {
		rr := httptest.NewRecorder()
		s.mux.ServeHTTP(rr, httptest.NewRequest("GET", tc.path, nil))
		if rr.Code != 200 || rr.Header().Get("Content-Type") == "" {
			t.Fatalf("GET %s failed: %d", tc.path, rr.Code)
		}
	}

	// CORS preflight
	optReq := httptest.NewRequest("OPTIONS", "/v1/public/pulse", nil)
	optReq.Header.Set("Origin", "https://morneven.com")
	optRes := httptest.NewRecorder()
	s.mux.ServeHTTP(optRes, optReq)
	if optRes.Code != 204 || optRes.Header().Get("Access-Control-Allow-Origin") != "https://morneven.com" {
		t.Fatalf("CORS preflight failed: %d origin=%q", optRes.Code, optRes.Header().Get("Access-Control-Allow-Origin"))
	}

	// Public pulse verifies Lirang core & Iron Citadel frontline
	pReq := httptest.NewRequest("GET", "/v1/public/pulse", nil)
	pReq.Header.Set("Origin", "https://morneven.com")
	pRes := httptest.NewRecorder()
	s.mux.ServeHTTP(pRes, pReq)
	if pRes.Code != 200 {
		t.Fatalf("GET /v1/public/pulse: %d", pRes.Code)
	}
	var pulse struct {
		IntervalMinutes int            `json:"interval_minutes"`
		CoreRegion      map[string]any `json:"core_region"`
		FrontlineRegion map[string]any `json:"frontline_region"`
	}
	if err := json.Unmarshal(pRes.Body.Bytes(), &pulse); err != nil {
		t.Fatal(err)
	}
	if pulse.IntervalMinutes != 30 || pulse.CoreRegion["id"] != "lira" || pulse.FrontlineRegion["id"] != "iron" {
		t.Fatalf("unexpected public pulse: %+v", pulse)
	}

	// Public intraday history
	iRes := httptest.NewRecorder()
	s.mux.ServeHTTP(iRes, httptest.NewRequest("GET", "/v1/public/currency/intraday?range=24h", nil))
	if iRes.Code != 200 {
		t.Fatalf("GET /v1/public/currency/intraday: %d", iRes.Code)
	}
	var intra struct {
		Count  int                   `json:"count"`
		Points []store.IntradayPoint `json:"points"`
	}
	if err := json.Unmarshal(iRes.Body.Bytes(), &intra); err != nil || intra.Count < 10 {
		t.Fatalf("unexpected intraday payload: count=%d err=%v", intra.Count, err)
	}

	// Public atlas
	aRes := httptest.NewRecorder()
	s.mux.ServeHTTP(aRes, httptest.NewRequest("GET", "/v1/public/atlas", nil))
	if aRes.Code != 200 {
		t.Fatalf("GET /v1/public/atlas: %d", aRes.Code)
	}

	// Rate limit check (burst=25)
	got429 := false
	for i := 0; i < 35; i++ {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/v1/public/pulse", nil)
		req.RemoteAddr = "203.0.113.10:12345"
		s.mux.ServeHTTP(rr, req)
		if rr.Code == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatalf("expected 429 from public per-IP rate limiter")
	}
}
