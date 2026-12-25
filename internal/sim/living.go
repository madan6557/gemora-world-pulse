package sim

import (
	"fmt"
	"math"
	"sort"
)

type Shipment struct {
	Due     int64
	DueSlot int `json:"due_slot,omitempty"`
	Slot    int
	Qty     float64
}
type Proposal struct {
	ID   string `json:"id"`
	Tick int64  `json:"tick"`
	A    string `json:"a"`
	B    string `json:"b"`
}
type LivingState struct {
	AnchorMS  int64
	Cargo     []Shipment
	Closures  map[string]string
	Shortages map[string]string
	Proposals map[string]Proposal
}

func (e *Engine) SetAnchor(ms int64) { e.mu.Lock(); defer e.mu.Unlock(); e.life.AnchorMS = ms }
func (e *Engine) Anchor() int64      { e.mu.RLock(); defer e.mu.RUnlock(); return e.life.AnchorMS }

func cmdDemand(v float64, cat string, temp float64) float64 {
	if cat == "energy" && temp < 8 {
		return v * 1.25
	}
	return v
}

func (e *Engine) receiveCargo() {
	kept := e.life.Cargo[:0]
	for _, c := range e.life.Cargo {
		if c.Due > e.tick {
			kept = append(kept, c)
			continue
		}
		e.stock[c.Slot] += c.Qty
	}
	e.life.Cargo = kept
}

func (e *Engine) addCargo(dueDay int64, dueSlot, marketSlot int, qty float64) {
	if qty <= 0 {
		return
	}
	for i := range e.life.Cargo {
		if e.life.Cargo[i].Due == dueDay && e.life.Cargo[i].DueSlot == dueSlot && e.life.Cargo[i].Slot == marketSlot {
			e.life.Cargo[i].Qty += qty
			return
		}
	}
	e.life.Cargo = append(e.life.Cargo, Shipment{Due: dueDay, DueSlot: dueSlot, Slot: marketSlot, Qty: qty})
}

func (e *Engine) coalesceCargo() {
	if len(e.life.Cargo) <= 1 {
		return
	}
	type cargoKey struct {
		due     int64
		dueSlot int
		slot    int
	}
	idxByKey := make(map[cargoKey]int, len(e.life.Cargo))
	merged := make([]Shipment, 0, min(len(e.life.Cargo), 512))
	for _, c := range e.life.Cargo {
		if c.Qty <= 0 {
			continue
		}
		k := cargoKey{due: c.Due, dueSlot: c.DueSlot, slot: c.Slot}
		if idx, ok := idxByKey[k]; ok {
			merged[idx].Qty += c.Qty
			continue
		}
		idxByKey[k] = len(merged)
		merged = append(merged, c)
	}
	e.life.Cargo = merged
}

func (e *Engine) receiveCargoAt(day int64, slot int) {
	kept := e.life.Cargo[:0]
	for _, c := range e.life.Cargo {
		if c.Due > day || (c.Due == day && c.DueSlot > slot) {
			kept = append(kept, c)
			continue
		}
		e.stock[c.Slot] += c.Qty
	}
	e.life.Cargo = kept
}

func (e *Engine) proposeWar(a, b int) {
	if a > b {
		a, b = b, a
	}
	left, right := e.pack.Factions[a].ID, e.pack.Factions[b].ID
	key := left + "-" + right
	if _, ok := e.life.Proposals[key]; !ok {
		e.life.Proposals[key] = Proposal{key, e.tick, left, right}
	}
}

// No narrative proposal is published to the simulated population before approval.
func (e *Engine) Proposals() []Proposal {
	e.mu.RLock()
	defer e.mu.RUnlock()
	result := []Proposal{}
	for _, p := range e.life.Proposals {
		if e.getDiplomacy(e.factionMap[p.A], e.factionMap[p.B]) == "embargo" {
			result = append(result, p)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}
func (e *Engine) Decide(id string, tick int64, approve bool) (TickResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, ok := e.life.Proposals[id]
	if !ok || p.Tick != tick || e.getDiplomacy(e.factionMap[p.A], e.factionMap[p.B]) != "embargo" {
		return TickResult{}, fmt.Errorf("proposal unavailable or changed")
	}
	delete(e.life.Proposals, id)
	if !approve {
		return TickResult{}, nil
	}
	e.tickEvents = nil
	e.tickDeltas = nil
	// Author decisions take effect on the displayed day, not tomorrow.
	e.tick--
	err := e.SetDiplomacy(p.A, p.B, "war", "")
	e.tick++
	return TickResult{Events: e.tickEvents, Deltas: e.tickDeltas}, err
}

func (e *Engine) seasonalLife(d GemoraDate) {
	for _, o := range d.Observances {
		scope, target := "world", "gemora"
		if o.ID == "tide" {
			scope, target = "regional", "lira"
		}
		if o.ID == "drifters" {
			scope, target = "regional", "hollows"
		}
		msg := o.Name + " · " + o.Rite
		if o.ID == "light" && d.Year < 16 {
			msg = "Day of Light · The surviving crews hold a minute of silence at 14:00."
		}
		e.emitEvent("observance", scope, target, "", msg, "info", nil)
	}
	if d.Year >= 17 && d.DayOfYear == 1+91*(d.Quarter-1)+int((uint64(d.Year*41+d.Quarter*67)^e.seed)%85) {
		e.emitEvent("drill", "world", "gemora", "", "Code Aurora · A quarterly drill tests evacuation and cold-storage handovers.", "info", nil)
	}
	for i, r := range e.pack.Regions {
		zone := e.pack.ClimateZones[e.regionZoneIdx[i]]
		// Different basins plant at different points of the same civil calendar.
		if r.ID == "lira" && e.weather[i] == WeatherStorm {
			// The inlet is closed to fishing and salt water reaches the lower terraces.
			e.harvestMult[i] *= .22
		}
		rain := zone.MonthlyRainfall[d.Month-1]
		e.harvestMult[i] *= .93 + rain*.23
		if d.DayOfMonth == 1 && rain >= .61 && zone.MonthlyRainfall[(d.Month+11)%13] < .61 {
			e.emitEvent("planting", "regional", r.ID, "", r.Name+" · Water returns to the terrace channels. Nurseries release their first seedlings.", "info", nil)
		}
		if r.ID == "hollows" && d.Year >= 17 && d.DayOfYear >= 122 && d.DayOfYear < 136 {
			e.harvestMult[i] *= 1.09
			if d.DayOfYear == 122 {
				e.emitEvent("migration", "regional", r.ID, "", "Mossback herds carry seed baskets through the reopened canopy paths.", "info", nil)
			}
		}
		if d.Year >= 21 && d.DayOfYear == CoverDay+1 {
			e.sentiment[i] = math.Min(98, e.sentiment[i]+1)
		}
		if d.Year >= 15 && d.DayOfYear == VictoryDay+1 {
			e.sentiment[i] = math.Min(98, e.sentiment[i]+2)
		}
		if d.Year >= 24 && d.DayOfYear == OarsDay+1 && r.ID == "lira" {
			e.sentiment[i] = math.Min(98, e.sentiment[i]+3)
		}
	}
	// Leviathan season diverts traffic around the trench, with no attacks on Institute vessels.
	if d.Year >= 47 && (d.DayOfYear == 268 || d.DayOfYear == 296) {
		msg := "Tideglass migration · Pilots divert the eastern crossings around the trench."
		if d.DayOfYear == 296 {
			msg = "Hydrophones fall quiet. The shorter eastern crossing reopens."
		}
		e.emitEvent("migration", "regional", "kuro", "", msg, "info", nil)
	}
}

func (e *Engine) reportChanges(d GemoraDate) {
	for i, rt := range e.pack.Routes {
		// The two lifeline channels get public dispatches. Minor delays stay on the map.
		if rt.FromRegion != "lira" || rt.Mode != "river" {
			continue
		}
		cause, closed := e.life.Closures[rt.ID]
		a, b := e.regionMap[rt.FromRegion], e.regionMap[rt.ToRegion]
		if !closed && !e.routeActive[i] {
			ev := e.emitEvent("crossing_closed", "regional", rt.FromRegion, "", fmt.Sprintf("Lirang · %s crossing suspended (%s). Stores are being drawn down.", e.pack.Regions[b].Name, e.routeStatus[i]), "medium", nil)
			e.life.Closures[rt.ID] = ev.ID
			e.enqueueNews(ev, a)
		} else if closed && e.routeActive[i] {
			ev := e.emitEvent("crossing_open", "regional", rt.FromRegion, cause, "Lirang · Departures resume for "+e.pack.Regions[b].Name+". Supplies are still in transit.", "info", nil)
			delete(e.life.Closures, rt.ID)
			e.enqueueNews(ev, a)
		}
	}
	for i, r := range e.pack.Regions {
		id, low := e.life.Shortages[r.ID]
		if !low && e.foodSecurity[i] < .79 {
			cause := ""
			if r.ID == "lira" {
				cause = e.life.Closures["lira-meratus"]
			}
			ev := e.emitEvent("food_watch", "regional", r.ID, cause, r.Name+" · Kitchens switch to reserve portions after a shortfall.", "medium", nil)
			e.life.Shortages[r.ID] = ev.ID
			e.enqueueNews(ev, i)
		} else if low && e.foodSecurity[i] > .97 {
			ev := e.emitEvent("food_recovered", "regional", r.ID, id, r.Name+" · Deliveries and local harvests cover the full ration again.", "info", nil)
			e.enqueueNews(ev, i)
			delete(e.life.Shortages, r.ID)
		}
	}
}
