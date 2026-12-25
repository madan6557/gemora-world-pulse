package api

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/store"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

//go:embed openapi.yaml
var openAPISpec []byte

//go:embed web/*
var webAssets embed.FS

// Config holds HTTP server dependencies and behavior flags.
type Config struct {
	WorldDir      string
	Seed          uint64
	KeepDailyDays int
	ArchiveDir    string
	S3Archive     store.S3ArchiveConfig
	Auth          AuthConfig
}

// Server serves the cached REST + SSE API for Gemora World Pulse.
type Server struct {
	mu         sync.Mutex // serializes admin mutations (tick/shock/reload/compact)
	compacting atomic.Bool
	cfg        Config
	engine     *sim.Engine
	store      store.Store
	cache      *SnapshotCache
	auth       *AuthGuard
	broker     *SSEBroker
	mux        *http.ServeMux
	started    time.Time
}

// NewServer constructs a Server backed by the provided Engine and optional Store.
func NewServer(eng *sim.Engine, st store.Store, cfg Config) (*Server, error) {
	if cfg.KeepDailyDays <= 0 {
		cfg.KeepDailyDays = 364
	}
	cache, err := NewSnapshotCache(eng)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:     cfg,
		engine:  eng,
		store:   st,
		cache:   cache,
		auth:    NewAuthGuard(cfg.Auth),
		broker:  NewSSEBroker(),
		mux:     http.NewServeMux(),
		started: time.Now().UTC(),
	}
	s.registerRoutes()
	return s, nil
}

func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /{$}", s.handleWebIndex)
	s.mux.HandleFunc("GET /assets/{file}", s.handleWebAsset)
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /openapi.yaml", s.handleOpenAPI)

	s.mux.HandleFunc("OPTIONS /v1/public/{path...}", s.auth.RequirePublic(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	s.mux.HandleFunc("GET /v1/public/pulse", s.auth.RequirePublic(s.handlePublicPulse))
	s.mux.HandleFunc("GET /v1/public/currency/intraday", s.auth.RequirePublic(s.handlePublicCurrencyIntraday))
	s.mux.HandleFunc("GET /v1/public/atlas", s.auth.RequirePublic(s.handlePublicAtlas))
	s.mux.HandleFunc("GET /v1/public/stream", s.auth.RequirePublic(s.handlePublicStream))

	s.mux.HandleFunc("GET /v1/atlas", s.auth.RequireRead(s.handleAtlas))
	s.mux.HandleFunc("GET /v1/admin/proposals", s.auth.RequireAdmin(s.handleProposals))
	s.mux.HandleFunc("POST /v1/admin/proposals", s.auth.RequireAdmin(s.handleProposals))
	s.mux.HandleFunc("GET /v1/pulse", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.PulseJSON })))
	s.mux.HandleFunc("GET /v1/calendar", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.CalJSON })))
	s.mux.HandleFunc("GET /v1/regions", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.RegionsJSON })))
	s.mux.HandleFunc("GET /v1/regions/{id}", s.auth.RequireRead(s.handleRegionDetail))
	s.mux.HandleFunc("GET /v1/markets", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.MarketsJSON })))
	s.mux.HandleFunc("GET /v1/markets/{region}/{commodity}/history", s.auth.RequireRead(s.handleMarketHistory))
	s.mux.HandleFunc("GET /v1/routes", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.RoutesJSON })))
	s.mux.HandleFunc("GET /v1/currency", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.CurrJSON })))
	s.mux.HandleFunc("GET /v1/currency/history", s.auth.RequireRead(s.handleCurrencyHistory))
	s.mux.HandleFunc("GET /v1/factions", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.FactionsJSON })))
	s.mux.HandleFunc("GET /v1/diplomacy", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.DiploJSON })))
	s.mux.HandleFunc("GET /v1/events", s.auth.RequireRead(s.handleEvents))
	s.mux.HandleFunc("GET /v1/news", s.auth.RequireRead(s.handleNews))
	s.mux.HandleFunc("GET /v1/lore", s.auth.RequireRead(s.serveCached(func(v *CachedView) []byte { return v.LoreJSON })))
	s.mux.HandleFunc("GET /v1/stream", s.auth.RequireRead(s.broker.ServeHTTP))

	s.mux.HandleFunc("POST /v1/admin/tick", s.auth.RequireAdmin(s.handleAdminTick))
	s.mux.HandleFunc("POST /v1/admin/fast-forward", s.auth.RequireAdmin(s.handleAdminTick))
	s.mux.HandleFunc("POST /v1/admin/shocks", s.auth.RequireAdmin(s.handleAdminShock))
	s.mux.HandleFunc("POST /v1/admin/world/reload", s.auth.RequireAdmin(s.handleAdminReload))
	s.mux.HandleFunc("POST /v1/admin/compact", s.auth.RequireAdmin(s.handleAdminCompact))
}

func (s *Server) handleWebIndex(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(webAssets, "web/index.html")
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "page unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (s *Server) handleWebAsset(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	var contentType string
	switch file {
	case "app.css":
		contentType = "text/css; charset=utf-8"
	case "app.js":
		contentType = "application/javascript; charset=utf-8"
	default:
		writeJSONError(w, http.StatusNotFound, "asset not found")
		return
	}
	b, err := fs.ReadFile(webAssets, "web/"+file)
	if err != nil {
		writeJSONError(w, http.StatusNotFound, "asset not found")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (s *Server) handlePublicPulse(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	var payload map[string]any
	if err := json.Unmarshal(v.PublicPulseJSON, &payload); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "snapshot serialization error")
		return
	}
	payload["anchor_ms"] = v.AnchorMS
	payload["server_ms"] = time.Now().UnixMilli()
	payload["next_pulse_ms"] = s.nextPulseMS(v)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handlePublicAtlas(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	var payload map[string]any
	if err := json.Unmarshal(v.PublicAtlasJSON, &payload); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "atlas serialization error")
		return
	}
	payload["anchor_ms"] = v.AnchorMS
	payload["server_ms"] = time.Now().UnixMilli()
	payload["next_pulse_ms"] = s.nextPulseMS(v)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handlePublicStream(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("topics", "tick,shock")
	r2 := r.Clone(r.Context())
	u := *r.URL
	u.RawQuery = q.Encode()
	r2.URL = &u
	s.broker.ServeHTTP(w, r2)
}

func downsampleIntraday(pts []store.IntradayPoint, maxPts int) []store.IntradayPoint {
	if maxPts <= 2 || len(pts) <= maxPts {
		return pts
	}
	out := make([]store.IntradayPoint, 0, maxPts)
	step := float64(len(pts)-1) / float64(maxPts-1)
	for i := 0; i < maxPts-1; i++ {
		idx := int(float64(i) * step)
		out = append(out, pts[idx])
	}
	out = append(out, pts[len(pts)-1])
	return out
}

func (s *Server) handlePublicCurrencyIntraday(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	rng := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("range")))
	if rng == "" {
		rng = "24h"
	}
	nowMS := time.Now().UnixMilli()
	var sinceMS int64
	limit := 1500
	switch rng {
	case "24h":
		sinceMS = nowMS - int64(24*time.Hour/time.Millisecond)
		limit = 60
	case "7d":
		sinceMS = nowMS - int64(7*24*time.Hour/time.Millisecond)
		limit = 400
	case "30d":
		sinceMS = nowMS - int64(30*24*time.Hour/time.Millisecond)
		limit = 1600
	case "90d":
		sinceMS = nowMS - int64(90*24*time.Hour/time.Millisecond)
		limit = 4800
	case "1y":
		sinceMS = nowMS - int64(365*24*time.Hour/time.Millisecond)
		limit = 18000
	case "all":
		sinceMS = 0
		limit = 50000
	default:
		rng = "24h"
		sinceMS = nowMS - int64(24*time.Hour/time.Millisecond)
		limit = 60
	}

	var pts []store.IntradayPoint
	if s.store != nil {
		rows, err := s.store.GetCurrencyIntraday(v.Snapshot.WorldID, sinceMS, limit)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		pts = rows
		if len(pts) == 0 && sinceMS > 0 {
			pts, _ = s.store.GetCurrencyIntraday(v.Snapshot.WorldID, 0, min(limit, 500))
		}
	}
	if len(pts) == 0 {
		cur := s.engine.CurrentIntradayRecord(nowMS)
		pts = []store.IntradayPoint{{
			DayTick:      cur.DayTick,
			Slot:         cur.Slot,
			TimestampMS:  cur.TimestampMS,
			GlobalCPI:    cur.GlobalCPI,
			IDRPerKRM:    cur.IDRPerKRM,
			KRMPerIDR:    cur.KRMPerIDR,
			TradeUnits:   cur.TradeUnits,
			ActiveRoutes: cur.ActiveRoutes,
			Storms:       cur.Storms,
		}}
	}
	pts = downsampleIntraday(pts, 1500)
	highIDR := pts[0].IDRPerKRM
	lowIDR := pts[0].IDRPerKRM
	for _, p := range pts[1:] {
		if p.IDRPerKRM > highIDR {
			highIDR = p.IDRPerKRM
		}
		if p.IDRPerKRM < lowIDR {
			lowIDR = p.IDRPerKRM
		}
	}
	firstIDR := pts[0].IDRPerKRM
	lastIDR := pts[len(pts)-1].IDRPerKRM
	changePct := 0.0
	if firstIDR > 0 {
		changePct = float64(int(((lastIDR/firstIDR-1.0)*100.0)*100+0.5)) / 100
		if lastIDR < firstIDR {
			changePct = float64(int(((lastIDR/firstIDR-1.0)*100.0)*100-0.5)) / 100
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"world_id":            v.Snapshot.WorldID,
		"currency_code":       v.Snapshot.CurrencyCode,
		"reference_fiat":      v.Snapshot.ReferenceFiat,
		"range":               rng,
		"interval_minutes":    30,
		"base_idr_per_krm":    v.Snapshot.BaseIDRPerKRM,
		"current_idr_per_krm": lastIDR,
		"change_pct":          changePct,
		"high_idr":            highIDR,
		"low_idr":             lowIDR,
		"count":               len(pts),
		"points":              pts,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "ok",
		"world_id":         v.Snapshot.WorldID,
		"tick":             v.Tick,
		"slot":             v.Slot,
		"interval_minutes": v.Snapshot.IntervalMinutes,
		"currency_code":    v.Snapshot.CurrencyCode,
		"sse_clients":      s.broker.ClientCount(),
		"uptime_sec":       int64(time.Since(s.started).Seconds()),
	})
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(openAPISpec)
}

func (s *Server) serveCached(pick func(*CachedView) []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := s.cache.Get()
		if etagMatched(r.Header.Get("If-None-Match"), v.ETag) {
			w.Header().Set("ETag", v.ETag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("ETag", v.ETag)
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(pick(v))
	}
}

func (s *Server) handleRegionDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	v := s.cache.Get()
	body, ok := v.RegionByID[id]
	if !ok {
		writeJSONError(w, http.StatusNotFound, "region not found: "+id)
		return
	}
	if etagMatched(r.Header.Get("If-None-Match"), v.ETag) {
		w.Header().Set("ETag", v.ETag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("ETag", v.ETag)
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) handleMarketHistory(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "storage backend not configured")
		return
	}
	regionID := r.PathValue("region")
	cmdID := r.PathValue("commodity")
	gran := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("granularity")))
	if gran == "" {
		gran = "auto"
	}
	limit := parseIntQuery(r, "limit", 364, 1, 5000)
	v := s.cache.Get()
	wid := v.Snapshot.WorldID

	if gran == "monthly" {
		candles, err := s.store.GetMarketOHLC(wid, regionID, cmdID, limit)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"world_id":      wid,
			"region_id":     regionID,
			"commodity_id":  cmdID,
			"currency_code": v.Snapshot.CurrencyCode,
			"granularity":   "monthly_ohlc",
			"candles":       candles,
		})
		return
	}

	if gran == "auto" && (limit > 364 || v.Tick > int64(s.cfg.KeepDailyDays)) {
		candles, err := s.store.GetMarketOHLC(wid, regionID, cmdID, limit)
		if err == nil && len(candles) > 0 {
			daily, _ := s.store.GetMarketHistory(wid, regionID, cmdID, 364)
			writeJSON(w, http.StatusOK, map[string]any{
				"world_id":      wid,
				"region_id":     regionID,
				"commodity_id":  cmdID,
				"currency_code": v.Snapshot.CurrencyCode,
				"granularity":   "hybrid",
				"candles":       candles,
				"recent_daily":  daily,
			})
			return
		}
	}

	pts, err := s.store.GetMarketHistory(wid, regionID, cmdID, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"world_id":      wid,
		"region_id":     regionID,
		"commodity_id":  cmdID,
		"currency_code": v.Snapshot.CurrencyCode,
		"granularity":   "daily",
		"points":        pts,
	})
}

func (s *Server) handleCurrencyHistory(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "storage backend not configured")
		return
	}
	factionID := strings.TrimSpace(r.URL.Query().Get("faction_id"))
	limit := parseIntQuery(r, "limit", 364, 1, 5000)
	v := s.cache.Get()
	pts, err := s.store.GetMonetaryHistory(v.Snapshot.WorldID, factionID, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"world_id":            v.Snapshot.WorldID,
		"currency_code":       v.Snapshot.CurrencyCode,
		"single_currency":     true,
		"reference_fiat":      v.Snapshot.ReferenceFiat,
		"base_idr_per_krm":    v.Snapshot.BaseIDRPerKRM,
		"floor_idr_per_krm":   v.Snapshot.FloorIDRPerKRM,
		"current_idr_per_krm": v.Snapshot.IDRPerKRM,
		"faction_id":          factionID,
		"points":              pts,
	})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	if s.store == nil || r.URL.Query().Get("limit") == "" {
		if etagMatched(r.Header.Get("If-None-Match"), v.ETag) {
			w.Header().Set("ETag", v.ETag)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("ETag", v.ETag)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(v.EventsJSON)
		return
	}
	limit := parseIntQuery(r, "limit", 100, 1, 1000)
	evs, err := s.store.GetEvents(v.Snapshot.WorldID, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"world_id": v.Snapshot.WorldID, "events": evs})
}

func (s *Server) handleNews(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	regionID := strings.TrimSpace(r.URL.Query().Get("region_id"))
	if s.store == nil {
		var filtered []sim.NewsDelivery
		for _, n := range v.Snapshot.RecentNews {
			if regionID == "" || n.TargetRegion == regionID {
				filtered = append(filtered, n)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"world_id": v.Snapshot.WorldID, "region_id": regionID, "news": filtered})
		return
	}
	limit := parseIntQuery(r, "limit", 100, 1, 1000)
	news, err := s.store.GetNewsForRegion(v.Snapshot.WorldID, regionID, limit)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"world_id": v.Snapshot.WorldID, "region_id": regionID, "news": news})
}

func (s *Server) handleAdminTick(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Days int `json:"days"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if req.Days <= 0 {
		req.Days = 1
	}
	if req.Days > 3640 {
		writeJSONError(w, http.StatusBadRequest, "days exceeds maximum of 3640 per request")
		return
	}

	s.mu.Lock()
	advanced, events, news, err := s.advance(req.Days, true)
	v := s.cache.Get()
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "advance failed", "days_advanced": advanced, "tick": v.Tick})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"days_advanced":           req.Days,
		"tick":                    v.Tick,
		"date":                    v.Snapshot.Date.Formatted,
		"currency_code":           v.Snapshot.CurrencyCode,
		"base_idr_per_krm":        v.Snapshot.BaseIDRPerKRM,
		"idr_per_krm":             v.Snapshot.IDRPerKRM,
		"global_cpi":              v.Snapshot.GlobalCPI,
		"global_purchasing_power": v.Snapshot.GlobalPurchasingPower,
		"events_emitted":          events,
		"news_delivered":          news,
	})
}

func (s *Server) handleAdminShock(w http.ResponseWriter, r *http.Request) {
	var req sim.ShockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	s.mu.Lock()
	before, err := s.engine.SaveCheckpoint()
	if err != nil {
		s.mu.Unlock()
		writeJSONError(w, 500, "cannot stage shock")
		return
	}
	evs, err := s.engine.TriggerShock(req)
	if err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.persist(before, []sim.TickResult{{Events: evs}}); err != nil {
		s.mu.Unlock()
		writeJSONError(w, 500, "shock not persisted")
		return
	}
	s.mu.Unlock()

	for _, ev := range evs {
		s.broker.Publish(SSEEvent{Topic: "shock", Region: ev.Target, Data: ev})
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs})
}

func (s *Server) handleAdminReload(w http.ResponseWriter, r *http.Request) {
	if s.cache.Get().Snapshot.WorldID == worldpack.CanonID {
		writeJSONError(w, 409, "live world requires a versioned checkpoint migration")
		return
	}
	if s.cfg.WorldDir == "" {
		writeJSONError(w, http.StatusBadRequest, "server started without --world path")
		return
	}
	pack, err := worldpack.Load(s.cfg.WorldDir)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "world pack invalid: "+err.Error())
		return
	}
	seed := s.cfg.Seed
	var body struct {
		Seed uint64 `json:"seed"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Seed != 0 {
		seed = body.Seed
	}
	eng, err := sim.NewEngine(pack, seed)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mu.Lock()
	s.engine = eng
	if err := s.cache.Refresh(s.engine); err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	v := s.cache.Get()
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"reloaded":      true,
		"world_id":      v.Snapshot.WorldID,
		"seed":          v.Snapshot.Seed,
		"currency_code": v.Snapshot.CurrencyCode,
		"regions":       len(v.Snapshot.Regions),
	})
}

func (s *Server) handleAdminCompact(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "storage backend not configured")
		return
	}
	var req struct {
		KeepDailyDays int    `json:"keep_daily_days"`
		ArchiveDir    string `json:"archive_dir"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	keep := req.KeepDailyDays
	if keep <= 0 {
		keep = s.cfg.KeepDailyDays
	}
	arch := req.ArchiveDir
	if arch == "" {
		arch = s.cfg.ArchiveDir
	}

	s.mu.Lock()
	wid := s.engine.Pack().World.ID
	tick := s.engine.Tick()
	rep, err := s.store.CompactHistory(wid, tick, keep, arch)
	s.mu.Unlock()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var uploaded []string
	if arch != "" && s.cfg.S3Archive.Enabled() {
		uploaded, err = store.UploadParquetDir(r.Context(), s.cfg.S3Archive, arch)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, "s3 archive upload failed: "+err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rolled_up_market_rows": rep.RolledUpMarketRows,
		"created_ohlc_candles":  rep.CreatedOHLCCandles,
		"pruned_daily_rows":     rep.PrunedDailyRows,
		"archived_files":        rep.ArchivedFiles,
		"s3_uploaded":           uploaded,
	})
}

func etagMatched(ifNoneMatch, current string) bool {
	if ifNoneMatch == "" {
		return false
	}
	for _, part := range strings.Split(ifNoneMatch, ",") {
		p := strings.TrimSpace(part)
		if p == current || p == "*" {
			return true
		}
	}
	return false
}

func parseIntQuery(r *http.Request, key string, def, minVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func countEvents(results []sim.TickResult) int {
	n := 0
	for _, r := range results {
		n += len(r.Events)
	}
	return n
}

func countNews(results []sim.TickResult) int {
	n := 0
	for _, r := range results {
		n += len(r.DeliveredNews)
	}
	return n
}
