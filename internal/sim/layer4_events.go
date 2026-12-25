package sim

import (
	"fmt"
	"math"
)

// ShockRequest describes a world shock triggered manually or by the probability engine.
type ShockRequest struct {
	Type         string `json:"type"` // drought|plague|quake|mine_discovery|tech_breakthrough|gemosphere_bloom|embargo
	TargetRegion string `json:"target_region,omitempty"`
	TargetFac    string `json:"target_faction,omitempty"`
	DurationDays int    `json:"duration_days,omitempty"`
	Severity     string `json:"severity,omitempty"`
}

// WorldEvent is a structured simulation event supporting domino cause tracking.
type WorldEvent struct {
	ID           string             `json:"id"`
	Tick         int64              `json:"tick"`
	Date         string             `json:"date"`
	Kind         string             `json:"kind"`
	Scope        string             `json:"scope"`
	Target       string             `json:"target"`
	CauseEventID string             `json:"cause_event_id,omitempty"`
	Severity     string             `json:"severity"`
	Message      string             `json:"message"`
	Metrics      map[string]float64 `json:"metrics,omitempty"`
}

// NewsDelivery represents an event arriving at a specific region after graph propagation latency.
type NewsDelivery struct {
	EventID       string `json:"event_id"`
	OriginRegion  string `json:"origin_region"`
	TargetRegion  string `json:"target_region"`
	PublishedTick int64  `json:"published_tick"`
	ArrivedTick   int64  `json:"arrived_tick"`
	LatencyDays   int    `json:"latency_days"`
	Headline      string `json:"headline"`
}

// StateDelta tracks sparse state transitions with valid_from/valid_to ticks.
type StateDelta struct {
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	Field      string `json:"field"`
	Value      string `json:"value"`
	FromTick   int64  `json:"valid_from_tick"`
	ToTick     *int64 `json:"valid_to_tick,omitempty"`
}

func (e *Engine) stepLayer4(date GemoraDate) {
	e.stepEvents(date, 1, true)
}

func (e *Engine) stepEvents(date GemoraDate, dt float64, startDay bool) {
	t := e.pack.World.Tuning
	// Decay active shock cooldowns.
	for k, v := range e.shockCooldown {
		if startDay && v > 0 {
			e.shockCooldown[k] = v - 1
		}
	}

	// Probabilistically trigger calibrated world shocks.
	if e.rng.Float64() < 1-math.Pow(1-t.ShockDailyProb, dt) {
		types := []string{"drought", "plague", "quake", "mine_discovery", "tech_breakthrough", "gemosphere_bloom"}
		if e.canon {
			types = []string{"drought", "quake", "mine_discovery", "gemosphere_bloom"}
			if date.Year >= 21 {
				t.ShockCooldownDays *= 2
			}
		}
		pick := types[e.rng.IntN(len(types))]
		if e.shockCooldown[pick] == 0 {
			reg := e.pack.Regions[e.rng.IntN(e.nRegions)].ID
			_ = e.InjectShock(ShockRequest{Type: pick, TargetRegion: reg, DurationDays: 14 + e.rng.IntN(21)})
			e.shockCooldown[pick] = t.ShockCooldownDays
		}
	}

	// Propagate in-flight news items arriving on this tick.
	e.deliverArrivingNews(date.Tick)
}

// InjectShock applies a localized or global shock immediately and broadcasts delayed news.
func (e *Engine) InjectShock(req ShockRequest) error {
	dur := req.DurationDays
	if dur <= 0 {
		dur = 14
	}
	rIdx := 0
	if req.TargetRegion != "" {
		var ok bool
		rIdx, ok = e.regionMap[req.TargetRegion]
		if !ok {
			return fmt.Errorf("unknown target_region %q", req.TargetRegion)
		}
	}
	reg := e.pack.Regions[rIdx]
	nC := e.nCommodities
	var msg string
	sev := "high"
	if req.Severity != "" {
		sev = req.Severity
	}

	switch req.Type {
	case "drought", "crop_failure":
		e.regionDroughtDays[rIdx] += dur
		if gIdx, ok := e.commodityMap["grain"]; ok {
			e.stock[rIdx*nC+gIdx] *= 0.65
		}
		msg = fmt.Sprintf("Severe drought hits %s for %d days; grain stocks disrupted", reg.Name, dur)
	case "plague":
		e.population[rIdx] = math.Max(500, e.population[rIdx]*0.92)
		e.sentiment[rIdx] = clamp(e.sentiment[rIdx]-12, 0, 100)
		msg = fmt.Sprintf("Outbreak strikes %s; labor supply and sentiment declining", reg.Name)
	case "quake":
		for rtIdx, rt := range e.pack.Routes {
			if rt.FromRegion == reg.ID || rt.ToRegion == reg.ID {
				e.routeDisruptDays[rtIdx] = max(e.routeDisruptDays[rtIdx], dur)
			}
		}
		msg = fmt.Sprintf("Seismic tremor disrupts logistics corridors around %s for %d days", reg.Name, dur)
	case "mine_discovery":
		added := 0.0
		for _, depIdx := range e.regionDepositIdx[rIdx] {
			if !e.deposits[depIdx].Renewable {
				bonus := e.deposits[depIdx].Capacity * 0.45
				e.deposits[depIdx].Capacity += bonus
				e.deposits[depIdx].Remaining += bonus
				added += bonus
			}
		}
		sev = "medium"
		msg = fmt.Sprintf("New mineral vein discovered in %s (+%.0f reserve capacity)", reg.Name, added)
	case "tech_breakthrough":
		e.regionLoreYieldMod[rIdx] *= 1.15
		sev = "medium"
		msg = fmt.Sprintf("Industrial/lore breakthrough increases efficiency in %s", reg.Name)
	case "gemosphere_bloom":
		for i := 0; i < e.nRegions; i++ {
			e.weather[i] = WeatherGemosphereSurge
		}
		msg = "Global Gemosphere bloom intensifies Violet Dawn refraction"
	case "embargo":
		if req.TargetFac != "" && req.TargetFac != reg.FactionID {
			return e.SetDiplomacy(reg.FactionID, req.TargetFac, "embargo", "")
		}
		if e.nFactions >= 2 {
			other := (e.regionFactionIdx[rIdx] + 1) % e.nFactions
			return e.SetDiplomacy(reg.FactionID, e.pack.Factions[other].ID, "embargo", "")
		}
		msg = "Embargo skipped (requires >= 2 factions)"
	default:
		return fmt.Errorf("unknown shock type %q", req.Type)
	}

	ev := e.emitEvent("shock_"+req.Type, "regional", reg.ID, "", msg, sev, nil)
	e.enqueueNews(ev, rIdx)
	return nil
}

// enqueueNews computes shortest propagation latency over the trade/relay graph weighted by Violet Veil comm quality.
func (e *Engine) enqueueNews(ev WorldEvent, originIdx int) {
	date := ComputeDate(e.tick, e.pack.World.Calendar, e.pack.LoreCycles)
	dawnBonus := 1.0 + date.VioletDawnIndex*e.pack.LoreCycles.VioletDawnCommBonus

	dist := e.shortestLatencyDays(originIdx, dawnBonus)
	for r := 0; r < e.nRegions; r++ {
		lat := int(math.Ceil(dist[r]))
		if r == originIdx {
			lat = 0
		} else if lat < 1 {
			lat = 1
		}
		e.pendingNews = append(e.pendingNews, NewsDelivery{
			EventID:       ev.ID,
			OriginRegion:  e.pack.Regions[originIdx].ID,
			TargetRegion:  e.pack.Regions[r].ID,
			PublishedTick: e.tick,
			ArrivedTick:   e.tick + int64(lat),
			LatencyDays:   lat,
			Headline:      ev.Message,
		})
	}
}

func (e *Engine) deliverArrivingNews(tick int64) {
	if len(e.pendingNews) == 0 {
		return
	}
	kept := e.pendingNews[:0]
	for _, n := range e.pendingNews {
		if n.ArrivedTick <= tick {
			e.deliveredNews = append(e.deliveredNews, n)
			e.tickNews = append(e.tickNews, n)
			if len(e.deliveredNews) > 1000 {
				e.deliveredNews = e.deliveredNews[len(e.deliveredNews)-1000:]
			}
			// Mark news known in target region (updates perceived prices).
			if rIdx, ok := e.regionMap[n.TargetRegion]; ok {
				if oIdx, ok2 := e.regionMap[n.OriginRegion]; ok2 {
					e.lastKnownTick[rIdx*e.nRegions+oIdx] = tick
				}
			}
		} else {
			kept = append(kept, n)
		}
	}
	e.pendingNews = kept
}

func (e *Engine) shortestLatencyDays(origin int, dawnBonus float64) []float64 {
	dist := make([]float64, e.nRegions)
	visited := make([]bool, e.nRegions)
	for i := range dist {
		dist[i] = math.Inf(1)
	}
	dist[origin] = 0

	for step := 0; step < e.nRegions; step++ {
		u := -1
		best := math.Inf(1)
		for i := 0; i < e.nRegions; i++ {
			if !visited[i] && dist[i] < best {
				best = dist[i]
				u = i
			}
		}
		if u < 0 {
			break
		}
		visited[u] = true
		for _, nb := range e.neighbors[u] {
			commFactor := 0.5 + 0.5*(e.pack.Regions[u].CommQuality+e.pack.Regions[nb.To].CommQuality)/2.0
			edgeLat := nb.DistanceDays / (commFactor * dawnBonus * 1.4)
			if nb.Mode == "relay" {
				edgeLat *= 0.35
			}
			cand := dist[u] + edgeLat
			if cand < dist[nb.To] {
				dist[nb.To] = cand
			}
		}
	}
	// Disconnected fallback.
	for i := range dist {
		if math.IsInf(dist[i], 1) {
			dist[i] = 14.0
		}
	}
	return dist
}

// perceivedPrice models information lag: until a shock news item arrives at viewer r,
// traders in r blend their local price expectation with the remote market slowly.
func (e *Engine) perceivedPrice(viewer, remote, commodity int) float64 {
	actual := e.price[remote*e.nCommodities+commodity]
	if viewer == remote {
		return actual
	}
	lag := e.tick - e.lastKnownTick[viewer*e.nRegions+remote]
	if lag <= 1 {
		return actual
	}
	// Stale information dampens immediate arbitrage reaction slightly.
	local := e.price[viewer*e.nCommodities+commodity]
	infoWeight := clamp(1.0-float64(lag)*0.02, 0.55, 1.0)
	return actual*infoWeight + local*(1.0-infoWeight)
}
