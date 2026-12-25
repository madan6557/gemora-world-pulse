package sim

import "fmt"

// IntradayRecord is a compact 30-minute market observation persisted permanently for KRM history.
type IntradayRecord struct {
	DayTick      int64   `json:"day_tick"`
	Slot         int     `json:"slot"`
	TimestampMS  int64   `json:"ts_ms"`
	GlobalCPI    float64 `json:"global_cpi"`
	IDRPerKRM    float64 `json:"idr_per_krm"`
	KRMPerIDR    float64 `json:"krm_per_idr"`
	TradeUnits   float64 `json:"trade_units"`
	ActiveRoutes int     `json:"active_routes"`
	Storms       int     `json:"storms"`
}

// IntradayStepResult holds the output of advancing exactly one 30-minute slot.
type IntradayStepResult struct {
	Intraday      IntradayRecord
	DailyResult   *TickResult // populated only on end-of-day close (slot 51)
	Events        []WorldEvent
	DeliveredNews []NewsDelivery
	Deltas        []StateDelta
	DayCompleted  bool
	IsMonthEnd    bool
}

// SlotTimeString formats a half-hour slot (0..51) as Gemora 26-hour civil time HH:MM.
func SlotTimeString(slot int) string {
	if slot < 0 {
		slot = 0
	}
	if slot >= IntervalsPerDay {
		slot = IntervalsPerDay - 1
	}
	totalMin := slot * 30
	return fmt.Sprintf("%02d:%02d", totalMin/60, totalMin%60)
}

func (e *Engine) buildIntradayRecord(dayTick int64, slot int, tsMS int64) IntradayRecord {
	livePP := e.livePP()
	idr := e.idrPerKRMForPP(livePP)
	krmPerIDR := 0.0
	if idr > 0 {
		krmPerIDR = round6(1.0 / idr)
	}
	activeRoutes := 0
	for _, a := range e.routeActive {
		if a {
			activeRoutes++
		}
	}
	storms := 0
	for _, w := range e.weather {
		if w == WeatherStorm {
			storms++
		}
	}
	return IntradayRecord{
		DayTick:      dayTick,
		Slot:         slot,
		TimestampMS:  tsMS,
		GlobalCPI:    round2(e.globalCPI),
		IDRPerKRM:    idr,
		KRMPerIDR:    krmPerIDR,
		TradeUnits:   round2(e.slotTradeUnits),
		ActiveRoutes: activeRoutes,
		Storms:       storms,
	}
}

// CurrentIntradayRecord snapshots the current slot without advancing the engine.
func (e *Engine) CurrentIntradayRecord(tsMS int64) IntradayRecord {
	e.mu.RLock()
	defer e.mu.RUnlock()
	day := max(int64(0), e.tick-1)
	return e.buildIntradayRecord(day, e.slot, tsMS)
}

// Step30 advances the simulation by exactly one 30-minute slot (1/52 of a 26-hour Gemora day).
//
// Convention: e.slot is the current completed slot (0..51) of displayed day max(0, e.tick-1).
// Advancing from slot 51 rolls into slot 0 of e.tick (incrementing e.tick).
// Production and consumption run once daily at slot 0; social/demography/diplomacy and
// daily persistence run at slot 51; renewable resource regeneration runs weekly at slot 51.
func (e *Engine) Step30(tsMS int64) IntradayStepResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	const dt = 1.0 / float64(IntervalsPerDay)
	e.tickEvents = e.tickEvents[:0]
	e.tickNews = e.tickNews[:0]
	e.tickDeltas = e.tickDeltas[:0]

	nextSlot := (e.slot + 1) % IntervalsPerDay
	var day int64
	if nextSlot == 0 {
		day = e.tick
	} else {
		day = max(int64(0), e.tick-1)
	}
	date := ComputeDate(day, e.pack.World.Calendar, e.pack.LoreCycles)

	var out IntradayStepResult
	switch nextSlot {
	case 0:
		if e.canon {
			e.receiveCargoAt(day, 0)
		}
		refresh := dt
		if e.canon && day == WarTick {
			refresh = 1
		}
		e.stepEnvironment(date, refresh, false, 0, 0)
		if e.canon {
			e.seasonalLife(date)
		}
		e.stepProduction(date)
		e.stepMarkets(date, dt, false, 0)
		if e.canon {
			e.reportChanges(date)
		}
		e.stepEvents(date, dt, true)
		e.tick = day + 1
		e.slot = 0
	case IntervalsPerDay - 1:
		if e.canon {
			e.receiveCargoAt(day, nextSlot)
		}
		regenDays := 0.0
		if date.IsWeekEnd {
			regenDays = 7
		}
		e.stepEnvironment(date, dt, true, regenDays, nextSlot)
		e.stepMarkets(date, dt, true, nextSlot)
		e.stepLayer3(date)
		if e.canon {
			e.reportChanges(date)
		}
		e.stepEvents(date, dt, false)
		e.slot = nextSlot
		daily := e.collectTickResult(date)
		out.DailyResult = &daily
		out.DayCompleted = true
		out.IsMonthEnd = date.IsMonthEnd
	default:
		if e.canon {
			e.receiveCargoAt(day, nextSlot)
		}
		e.stepEnvironment(date, dt, false, 0, nextSlot)
		e.stepMarkets(date, dt, false, nextSlot)
		if e.canon {
			e.reportChanges(date)
		}
		e.stepEvents(date, dt, false)
		e.slot = nextSlot
	}

	out.Intraday = e.buildIntradayRecord(day, e.slot, tsMS)
	out.Events = append([]WorldEvent(nil), e.tickEvents...)
	out.DeliveredNews = append([]NewsDelivery(nil), e.tickNews...)
	out.Deltas = append([]StateDelta(nil), e.tickDeltas...)
	return out
}
