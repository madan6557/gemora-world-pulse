package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

// mutation holds Server.mu throughout. No reader sees speculative state.
func (s *Server) persist(before []byte, results []sim.TickResult) error {
	if s.store != nil {
		after, err := s.engine.SaveCheckpoint()
		if err == nil {
			err = s.store.CommitPulse(s.engine.Pack().World.ID, results, s.engine.Tick(), after)
		}
		if err != nil {
			if restore := s.engine.LoadCheckpoint(before); restore != nil {
				return fmt.Errorf("%w (restore: %v)", err, restore)
			}
			return err
		}
	}
	return s.cache.Refresh(s.engine)
}

func (s *Server) advance(days int, manual bool) (advanced, events, news int, err error) {
	for advanced < days {
		n := min(28, days-advanced)
		before, err := s.engine.SaveCheckpoint()
		if err != nil {
			return advanced, events, news, err
		}
		results := s.engine.StepDays(n)
		if manual && s.engine.Anchor() != 0 {
			s.engine.SetAnchor(s.engine.Anchor() - int64(n)*sim.DayLength.Milliseconds())
		}
		if err = s.persist(before, results); err != nil {
			return advanced, events, news, err
		}
		advanced += n
		v := s.cache.Get()
		events += countEvents(results)
		news += countNews(results)
		s.broker.Publish(SSEEvent{Topic: "tick", Data: map[string]any{"tick": v.Tick, "date": v.Snapshot.Date.Formatted, "days_advanced": n, "global_cpi": v.Snapshot.GlobalCPI, "global_purchasing_power": v.Snapshot.GlobalPurchasingPower, "currency_code": v.Snapshot.CurrencyCode, "idr_per_krm": v.Snapshot.IDRPerKRM}})
		for _, r := range results {
			for _, ev := range r.Events {
				s.broker.Publish(SSEEvent{Topic: "shock", Region: ev.Target, Data: ev})
			}
			for _, item := range r.DeliveredNews {
				s.broker.Publish(SSEEvent{Topic: "news", Region: item.TargetRegion, Data: item})
			}
		}
	}
	return advanced, events, news, nil
}

func (s *Server) syncClock(now time.Time) (time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	anchor := s.engine.Anchor()
	if anchor <= 0 {
		return 0, fmt.Errorf("missing UTC anchor")
	}
	elapsed := now.Sub(time.UnixMilli(anchor))
	target, _, _, _ := sim.LocalClock(elapsed, 0)
	delta := target + 1 - s.engine.Tick()
	if delta > 0 {
		if _, _, _, err := s.advance(int(min(delta, 28)), false); err != nil {
			return 0, err
		}
		if delta > 28 {
			return time.Millisecond, nil
		}
	}
	return time.Until(time.UnixMilli(anchor).Add(time.Duration(s.engine.Tick()-sim.PresentTick) * sim.DayLength)), nil
}

func (s *Server) RunClock(ctx context.Context) {
	for ctx.Err() == nil {
		wait, err := s.syncClock(time.Now())
		if err != nil {
			log.Printf("pulse paused, retrying: %v", err)
			wait = time.Minute
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *Server) handleAtlas(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	if v.Snapshot.WorldID != worldpack.CanonID || v.AnchorMS == 0 {
		writeJSONError(w, 409, "no live atlas for this world")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, map[string]any{
		"world_id":  v.Snapshot.WorldID,
		"tick":      v.Tick,
		"anchor_ms": v.AnchorMS,
		"server_ms": time.Now().UnixMilli(),
		"currency": map[string]any{
			"code":                    v.Snapshot.CurrencyCode,
			"reference_fiat":          v.Snapshot.ReferenceFiat,
			"base_idr_per_krm":        v.Snapshot.BaseIDRPerKRM,
			"idr_per_krm":             v.Snapshot.IDRPerKRM,
			"krm_per_idr":             v.Snapshot.KRMPerIDR,
			"global_cpi":              v.Snapshot.GlobalCPI,
			"global_purchasing_power": v.Snapshot.GlobalPurchasingPower,
		},
		"markets":  v.Snapshot.Markets,
		"factions": v.Snapshot.Factions,
		"regions":  v.Snapshot.Regions,
		"routes":   v.Snapshot.Routes,
		"events":   v.Snapshot.RecentEvents,
		"calendar": sim.CalendarRules(),
	})
}

func (s *Server) handleProposals(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == "GET" {
		writeJSON(w, 200, s.engine.Proposals())
		return
	}
	var req struct {
		ID      string `json:"id"`
		Tick    int64  `json:"tick"`
		Approve *bool  `json:"approve"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Approve == nil {
		writeJSONError(w, 400, "expected id, tick and approve")
		return
	}
	before, err := s.engine.SaveCheckpoint()
	if err != nil {
		writeJSONError(w, 500, "cannot stage decision")
		return
	}
	res, err := s.engine.Decide(req.ID, req.Tick, *req.Approve)
	if err != nil {
		writeJSONError(w, 409, err.Error())
		return
	}
	if err = s.persist(before, []sim.TickResult{res}); err != nil {
		writeJSONError(w, 500, "decision not stored")
		return
	}
	for _, ev := range res.Events {
		s.broker.Publish(SSEEvent{Topic: "shock", Data: ev})
	}
	writeJSON(w, 200, map[string]any{"events": res.Events, "id": req.ID, "approved": *req.Approve})
}
