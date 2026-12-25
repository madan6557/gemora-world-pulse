package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/store"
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

func (s *Server) persistIntradayBatch(before []byte, steps []sim.IntradayStepResult) error {
	if s.store != nil {
		after, err := s.engine.SaveCheckpoint()
		if err == nil {
			err = s.store.CommitIntradayBatch(s.engine.Pack().World.ID, steps, s.engine.Tick(), after)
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

func (s *Server) advanceSlots(count int, anchorMS int64, startTotalSlot int64) (int, bool, error) {
	if count <= 0 {
		return 0, false, nil
	}
	before, err := s.engine.SaveCheckpoint()
	if err != nil {
		return 0, false, err
	}
	steps := make([]sim.IntradayStepResult, 0, count)
	hitMonthEnd := false
	for i := 0; i < count; i++ {
		slotTS := anchorMS + (startTotalSlot+int64(i)+1)*sim.SlotLength.Milliseconds()
		res := s.engine.Step30(slotTS)
		if res.DayCompleted && res.IsMonthEnd {
			hitMonthEnd = true
		}
		steps = append(steps, res)
	}
	if err = s.persistIntradayBatch(before, steps); err != nil {
		return 0, false, err
	}
	v := s.cache.Get()
	s.broker.Publish(SSEEvent{
		Topic: "tick",
		Data: map[string]any{
			"tick":                    v.Tick,
			"slot":                    v.Slot,
			"slot_time":               v.Snapshot.SlotTime,
			"interval_minutes":        v.Snapshot.IntervalMinutes,
			"date":                    v.Snapshot.Date.Formatted,
			"slots_advanced":          count,
			"global_cpi":              v.Snapshot.GlobalCPI,
			"global_purchasing_power": v.Snapshot.GlobalPurchasingPower,
			"currency_code":           v.Snapshot.CurrencyCode,
			"idr_per_krm":             v.Snapshot.IDRPerKRM,
		},
	})
	for _, st := range steps {
		for _, ev := range st.Events {
			s.broker.Publish(SSEEvent{Topic: "shock", Region: ev.Target, Data: ev})
		}
		for _, item := range st.DeliveredNews {
			s.broker.Publish(SSEEvent{Topic: "news", Region: item.TargetRegion, Data: item})
		}
	}
	return count, hitMonthEnd, nil
}

func (s *Server) triggerAutoCompact(worldID string, tick int64) {
	if s.store == nil || !s.compacting.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.compacting.Store(false)
		rep, err := s.store.CompactHistory(worldID, tick, s.cfg.KeepDailyDays, s.cfg.ArchiveDir)
		if err != nil {
			log.Printf("auto-compact failed: %v", err)
			return
		}
		log.Printf("auto-compact done: candles=%d pruned=%d archived=%d", rep.CreatedOHLCCandles, rep.PrunedDailyRows, rep.ArchivedFiles)
		if s.cfg.ArchiveDir != "" && s.cfg.S3Archive.Enabled() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			uploaded, upErr := store.UploadParquetDir(ctx, s.cfg.S3Archive, s.cfg.ArchiveDir)
			if upErr != nil {
				log.Printf("auto-archive s3 upload failed: %v", upErr)
				return
			}
			log.Printf("auto-archive s3 uploaded %d files", len(uploaded))
		}
	}()
}

func (s *Server) syncClock(now time.Time) (time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	anchor := s.engine.Anchor()
	if anchor <= 0 {
		return 0, fmt.Errorf("missing UTC anchor")
	}
	elapsed := now.Sub(time.UnixMilli(anchor))
	targetDay, targetSlot, _, _, _ := sim.LocalClockSlot(elapsed, 0)
	targetTotalSlots := (targetDay-sim.PresentTick)*sim.IntervalsPerDay + int64(targetSlot)
	curTotalSlots := (s.engine.Tick()-1-sim.PresentTick)*sim.IntervalsPerDay + int64(s.engine.Slot())
	deltaSlots := targetTotalSlots - curTotalSlots
	const maxCatchup = int64(28 * sim.IntervalsPerDay)
	if deltaSlots > 0 {
		n := int(min(deltaSlots, maxCatchup))
		_, hitMonthEnd, err := s.advanceSlots(n, anchor, curTotalSlots)
		if err != nil {
			return 0, err
		}
		if hitMonthEnd {
			s.triggerAutoCompact(s.engine.Pack().World.ID, s.engine.Tick())
		}
		if deltaSlots > maxCatchup {
			return time.Millisecond, nil
		}
	}
	newTotalSlots := (s.engine.Tick()-1-sim.PresentTick)*sim.IntervalsPerDay + int64(s.engine.Slot())
	wait := time.Until(time.UnixMilli(anchor).Add(time.Duration(newTotalSlots+1) * sim.SlotLength))
	if wait < time.Millisecond {
		return time.Millisecond, nil
	}
	return wait, nil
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

func (s *Server) nextPulseMS(v *CachedView) int64 {
	if v.AnchorMS <= 0 {
		return 0
	}
	curTotalSlots := (v.Tick-sim.PresentTick)*sim.IntervalsPerDay + int64(v.Slot)
	return v.AnchorMS + (curTotalSlots+1)*sim.SlotLength.Milliseconds()
}

func (s *Server) handleAtlas(w http.ResponseWriter, r *http.Request) {
	v := s.cache.Get()
	if v.Snapshot.WorldID != worldpack.CanonID || v.AnchorMS == 0 {
		writeJSONError(w, 409, "no live atlas for this world")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, 200, map[string]any{
		"world_id":         v.Snapshot.WorldID,
		"tick":             v.Tick,
		"slot":             v.Slot,
		"slot_time":        v.Snapshot.SlotTime,
		"interval_minutes": v.Snapshot.IntervalMinutes,
		"anchor_ms":        v.AnchorMS,
		"server_ms":        time.Now().UnixMilli(),
		"next_pulse_ms":    s.nextPulseMS(v),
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
