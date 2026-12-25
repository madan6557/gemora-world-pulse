package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

// CachedView holds an immutable world snapshot and pre-serialized JSON payloads for zero-alloc reads.
type CachedView struct {
	AnchorMS        int64
	ETag            string
	Tick            int64
	Slot            int
	Snapshot        sim.WorldSnapshot
	PulseJSON       []byte
	PublicPulseJSON []byte
	PublicAtlasJSON []byte
	CalJSON         []byte
	RegionsJSON     []byte
	RegionByID      map[string][]byte
	MarketsJSON     []byte
	RoutesJSON      []byte
	CurrJSON        []byte
	FactionsJSON    []byte
	DiploJSON       []byte
	EventsJSON      []byte
	NewsJSON        []byte
	LoreJSON        []byte
}

// SnapshotCache provides lock-free atomic reads of the latest pre-serialized API responses.
type SnapshotCache struct {
	current atomic.Pointer[CachedView]
}

// NewSnapshotCache builds an initial cache from the given engine.
func NewSnapshotCache(eng *sim.Engine) (*SnapshotCache, error) {
	c := &SnapshotCache{}
	if err := c.Refresh(eng); err != nil {
		return nil, err
	}
	return c, nil
}

// Get returns the current immutable CachedView.
func (c *SnapshotCache) Get() *CachedView {
	return c.current.Load()
}

// Refresh rebuilds all pre-serialized JSON views atomically from the engine snapshot.
func (c *SnapshotCache) Refresh(eng *sim.Engine) error {
	snap := eng.Snapshot()
	pack := eng.Pack()
	view, err := buildCachedView(snap, pack)
	if err != nil {
		return err
	}
	view.AnchorMS = eng.Anchor()
	c.current.Store(view)
	return nil
}

var publicBulletinKinds = map[string]bool{
	"crossing_closed": true,
	"crossing_open":   true,
	"migration":       true,
	"food_watch":      true,
	"food_recovered":  true,
	"planting":        true,
}

func filterPublicBulletins(events []sim.WorldEvent) []sim.WorldEvent {
	out := make([]sim.WorldEvent, 0, min(len(events), 24))
	for i := len(events) - 1; i >= 0 && len(out) < 24; i-- {
		ev := events[i]
		if publicBulletinKinds[ev.Kind] && !strings.Contains(ev.Message, "[L") {
			out = append(out, ev)
		}
	}
	return out
}

func buildCachedView(snap sim.WorldSnapshot, pack *worldpack.WorldPack) (*CachedView, error) {
	v := &CachedView{
		ETag:       fmt.Sprintf(`W/"tick-%d-s%d"`, snap.Date.Tick, snap.Slot),
		Tick:       snap.Date.Tick,
		Slot:       snap.Slot,
		Snapshot:   snap,
		RegionByID: make(map[string][]byte, len(snap.Regions)),
	}

	var err error
	pulsePayload := map[string]any{
		"world_id":                snap.WorldID,
		"world_name":              snap.WorldName,
		"world_status":            snap.WorldStatus,
		"currency_code":           snap.CurrencyCode,
		"currency_name":           snap.CurrencyName,
		"reference_fiat":          snap.ReferenceFiat,
		"base_idr_per_krm":        snap.BaseIDRPerKRM,
		"idr_per_krm":             snap.IDRPerKRM,
		"krm_per_idr":             snap.KRMPerIDR,
		"idr_change_vs_base_pct":  snap.IDRChangeVsBasePct,
		"seed":                    snap.Seed,
		"date":                    snap.Date,
		"slot":                    snap.Slot,
		"slot_time":               snap.SlotTime,
		"interval_minutes":        snap.IntervalMinutes,
		"global_cpi":              snap.GlobalCPI,
		"global_purchasing_power": snap.GlobalPurchasingPower,
		"total_supply_krm":        snap.TotalSupplyKRM,
		"total_reserve_krm":       snap.TotalReserveKRM,
		"reserve_backing_ratio":   snap.ReserveBackingRatio,
		"base_interest_rate":      snap.BaseInterestRate,
		"total_population":        snap.TotalPopulation,
		"avg_sentiment":           snap.AvgSentiment,
		"active_routes":           snap.ActiveRoutes,
		"total_routes":            snap.TotalRoutes,
		"region_count":            len(snap.Regions),
		"faction_count":           len(snap.Factions),
		"recent_event_count":      len(snap.RecentEvents),
	}
	if v.PulseJSON, err = json.Marshal(pulsePayload); err != nil {
		return nil, err
	}

	bulletins := filterPublicBulletins(snap.RecentEvents)
	stormCount := 0
	var coreRegion, frontlineRegion any
	for _, r := range snap.Regions {
		if r.Weather == "Storm" {
			stormCount++
		}
		if r.ID == "lira" {
			coreRegion = map[string]any{
				"id": r.ID, "name": r.Name, "role": "Core Headquarters",
				"weather": r.Weather, "temp_c": r.TempC, "population": r.Population,
				"food_security": r.FoodSecurity, "sentiment": r.Sentiment, "danger_level": r.DangerLevel,
			}
		}
		if r.ID == "iron" {
			frontlineRegion = map[string]any{
				"id": r.ID, "name": r.Name, "role": "Frontline · Forbidden Sector 7",
				"weather": r.Weather, "temp_c": r.TempC, "population": r.Population,
				"food_security": r.FoodSecurity, "sentiment": r.Sentiment, "danger_level": r.DangerLevel,
			}
		}
	}
	pubFactions := make([]map[string]any, 0, len(snap.Factions))
	for _, f := range snap.Factions {
		pubFactions = append(pubFactions, map[string]any{
			"id":                    f.ID,
			"name":                  f.Name,
			"local_cpi":             f.LocalCPI,
			"purchasing_power":      f.PurchasingPower,
			"effective_idr_per_krm": f.EffectiveIDRPerKRM,
			"at_war":                f.AtWar,
		})
	}
	if v.PublicPulseJSON, err = json.Marshal(map[string]any{
		"world_id":                snap.WorldID,
		"world_name":              snap.WorldName,
		"currency_code":           snap.CurrencyCode,
		"currency_name":           snap.CurrencyName,
		"reference_fiat":          snap.ReferenceFiat,
		"base_idr_per_krm":        snap.BaseIDRPerKRM,
		"floor_idr_per_krm":       snap.FloorIDRPerKRM,
		"idr_per_krm":             snap.IDRPerKRM,
		"krm_per_idr":             snap.KRMPerIDR,
		"idr_change_vs_base_pct":  snap.IDRChangeVsBasePct,
		"date":                    snap.Date,
		"slot":                    snap.Slot,
		"slot_time":               snap.SlotTime,
		"interval_minutes":        snap.IntervalMinutes,
		"global_cpi":              snap.GlobalCPI,
		"global_purchasing_power": snap.GlobalPurchasingPower,
		"total_population":        snap.TotalPopulation,
		"avg_sentiment":           snap.AvgSentiment,
		"active_routes":           snap.ActiveRoutes,
		"total_routes":            snap.TotalRoutes,
		"storm_count":             stormCount,
		"core_region":             coreRegion,
		"frontline_region":        frontlineRegion,
		"factions":                pubFactions,
		"recent_bulletins":        bulletins,
	}); err != nil {
		return nil, err
	}
	if v.PublicAtlasJSON, err = json.Marshal(map[string]any{
		"world_id":         snap.WorldID,
		"tick":             snap.Date.Tick,
		"slot":             snap.Slot,
		"slot_time":        snap.SlotTime,
		"interval_minutes": snap.IntervalMinutes,
		"currency": map[string]any{
			"code":                    snap.CurrencyCode,
			"reference_fiat":          snap.ReferenceFiat,
			"base_idr_per_krm":        snap.BaseIDRPerKRM,
			"idr_per_krm":             snap.IDRPerKRM,
			"krm_per_idr":             snap.KRMPerIDR,
			"global_cpi":              snap.GlobalCPI,
			"global_purchasing_power": snap.GlobalPurchasingPower,
		},
		"factions": pubFactions,
		"regions":  snap.Regions,
		"routes":   snap.Routes,
		"events":   bulletins,
		"calendar": sim.CalendarRules(),
	}); err != nil {
		return nil, err
	}
	if v.CalJSON, err = json.Marshal(map[string]any{
		"world_id": snap.WorldID,
		"calendar": pack.World.Calendar,
		"date":     snap.Date,
	}); err != nil {
		return nil, err
	}
	if v.RegionsJSON, err = json.Marshal(map[string]any{
		"world_id": snap.WorldID,
		"tick":     snap.Date.Tick,
		"regions":  snap.Regions,
	}); err != nil {
		return nil, err
	}
	// Pre-index region market rows for O(1) detail serialization.
	mktsByReg := make(map[string][]sim.MarketSnapshot, len(snap.Regions))
	for _, m := range snap.Markets {
		mktsByReg[m.RegionID] = append(mktsByReg[m.RegionID], m)
	}
	for _, r := range snap.Regions {
		b, mErr := json.Marshal(map[string]any{
			"world_id": snap.WorldID,
			"tick":     snap.Date.Tick,
			"region":   r,
			"markets":  mktsByReg[r.ID],
		})
		if mErr != nil {
			return nil, mErr
		}
		v.RegionByID[r.ID] = b
	}
	if v.MarketsJSON, err = json.Marshal(map[string]any{
		"world_id":       snap.WorldID,
		"tick":           snap.Date.Tick,
		"currency_code":  snap.CurrencyCode,
		"reference_fiat": snap.ReferenceFiat,
		"idr_per_krm":    snap.IDRPerKRM,
		"markets":        snap.Markets,
	}); err != nil {
		return nil, err
	}
	if v.RoutesJSON, err = json.Marshal(map[string]any{
		"world_id": snap.WorldID,
		"tick":     snap.Date.Tick,
		"routes":   snap.Routes,
	}); err != nil {
		return nil, err
	}
	if v.CurrJSON, err = json.Marshal(map[string]any{
		"world_id":                snap.WorldID,
		"tick":                    snap.Date.Tick,
		"slot":                    snap.Slot,
		"slot_time":               snap.SlotTime,
		"interval_minutes":        snap.IntervalMinutes,
		"currency_code":           snap.CurrencyCode,
		"currency_name":           snap.CurrencyName,
		"single_currency":         true,
		"reference_fiat":          snap.ReferenceFiat,
		"base_idr_per_krm":        snap.BaseIDRPerKRM,
		"floor_idr_per_krm":       snap.FloorIDRPerKRM,
		"idr_per_krm":             snap.IDRPerKRM,
		"krm_per_idr":             snap.KRMPerIDR,
		"idr_change_vs_base_pct":  snap.IDRChangeVsBasePct,
		"global_cpi":              snap.GlobalCPI,
		"global_purchasing_power": snap.GlobalPurchasingPower,
		"total_supply_krm":        snap.TotalSupplyKRM,
		"total_reserve_krm":       snap.TotalReserveKRM,
		"total_supply_idr":        snap.TotalSupplyIDR,
		"total_reserve_idr":       snap.TotalReserveIDR,
		"reserve_backing_ratio":   snap.ReserveBackingRatio,
		"base_interest_rate":      snap.BaseInterestRate,
		"factions":                snap.Factions,
	}); err != nil {
		return nil, err
	}
	if v.FactionsJSON, err = json.Marshal(map[string]any{
		"world_id":       snap.WorldID,
		"tick":           snap.Date.Tick,
		"currency_code":  snap.CurrencyCode,
		"reference_fiat": snap.ReferenceFiat,
		"idr_per_krm":    snap.IDRPerKRM,
		"factions":       snap.Factions,
	}); err != nil {
		return nil, err
	}
	if v.DiploJSON, err = json.Marshal(map[string]any{
		"world_id":  snap.WorldID,
		"tick":      snap.Date.Tick,
		"diplomacy": snap.Diplomacy,
	}); err != nil {
		return nil, err
	}
	if v.EventsJSON, err = json.Marshal(map[string]any{
		"world_id": snap.WorldID,
		"tick":     snap.Date.Tick,
		"events":   snap.RecentEvents,
	}); err != nil {
		return nil, err
	}
	if v.NewsJSON, err = json.Marshal(map[string]any{
		"world_id": snap.WorldID,
		"tick":     snap.Date.Tick,
		"news":     snap.RecentNews,
	}); err != nil {
		return nil, err
	}
	if v.LoreJSON, err = json.Marshal(map[string]any{
		"world_id":        snap.WorldID,
		"tick":            snap.Date.Tick,
		"lore_cycles":     pack.LoreCycles,
		"violet_dawn":     snap.Date.VioletDawnIndex,
		"gemosphere":      snap.Date.GemosphereLevel,
		"moon_phase":      snap.Date.MoonPhase,
		"moon_phase_name": moonPhaseName(snap.Date.MoonPhase),
		"tide_factor":     snap.Date.TideFactor,
		"climate_zones":   pack.ClimateZones,
	}); err != nil {
		return nil, err
	}
	return v, nil
}

func moonPhaseName(p float64) string {
	switch {
	case p < 0.06 || p > 0.94:
		return "New Moon"
	case p < 0.22:
		return "Waxing Crescent"
	case p < 0.28:
		return "First Quarter"
	case p < 0.44:
		return "Waxing Gibbous"
	case p < 0.56:
		return "Full Moon"
	case p < 0.72:
		return "Waning Gibbous"
	case p < 0.78:
		return "Last Quarter"
	default:
		return "Waning Crescent"
	}
}
