package sim

import (
	"fmt"
	"math"
)

// stepLayer3 updates social sentiment daily (fast reaction) and demography/migration monthly (28 days).
func (e *Engine) stepLayer3(date GemoraDate) {
	t := e.pack.World.Tuning

	// Daily sentiment update reacting to food affordability, tax burden, and security (DL).
	for r := 0; r < e.nRegions; r++ {
		fac := &e.pack.Factions[e.regionFactionIdx[r]]
		reg := &e.pack.Regions[r]
		gecMod := e.pack.LoreCycles.GECMultipliers[reg.GECTier]

		foodScore := e.foodSecurity[r] * 100.0
		cpiPenalty := math.Max(0, (e.regionCPI[r]-115.0)*0.45)
		taxPenalty := math.Max(0, (fac.TaxRate-0.14)*160.0)
		secPenalty := float64(reg.DangerLevel-1)*3.5 + gecMod.SecurityPenalty*0.35
		if e.factionAtWar(e.regionFactionIdx[r]) {
			secPenalty += 12.0
		}

		target := clamp(foodScore*0.65+38.0-cpiPenalty-taxPenalty-secPenalty, 5, 98)
		if e.canon {
			target -= 14
			if e.weather[r] == WeatherStorm || e.weather[r] == WeatherGemosphereSurge {
				target -= 9
			}
			if e.weather[r] == WeatherDrought {
				target -= 13
			}
			if date.Year < 21 {
				target -= 7
			}
			if date.CelebratedAt(reg.ID) {
				target += 6
			}
			if reg.ID == "lira" {
				target -= float64(len(e.life.Closures)) * 4
			}
		}
		prev := e.sentiment[r]
		next := clamp(prev+(target-prev)*0.08, 0, 100)
		e.sentiment[r] = next

		// Emit social threshold events on downward crossings.
		if prev >= t.StrikeThreshold && next < t.StrikeThreshold {
			e.emitEvent("social_strike", "regional", reg.ID, "", fmt.Sprintf("Labor strike triggered in %s (sentiment %.1f)", reg.Name, next), "high", map[string]float64{"sentiment": round2(next)})
		}
		if prev >= t.LootingThreshold && next < t.LootingThreshold {
			e.emitEvent("social_looting", "regional", reg.ID, "", fmt.Sprintf("Warehouse looting reported in %s (sentiment %.1f)", reg.Name, next), "critical", map[string]float64{"sentiment": round2(next)})
		}
	}

	// Demography & migration execute on Gemora's 28-day monthly cycle.
	if date.IsMonthEnd {
		e.stepMonthlyDemography(date)
	}

	// Seasonal diplomacy evaluation.
	if date.IsSeasonStart && date.Tick > 0 {
		e.stepSeasonalDiplomacy()
	}
}

func (e *Engine) stepMonthlyDemography(date GemoraDate) {
	t := e.pack.World.Tuning
	// Compute regional attractiveness score.
	attract := make([]float64, e.nRegions)
	var sumAttract float64
	for r := 0; r < e.nRegions; r++ {
		score := e.sentiment[r]*0.6 + e.foodSecurity[r]*40.0
		if e.factionAtWar(e.regionFactionIdx[r]) {
			score -= 22.0
		}
		attract[r] = math.Max(1.0, score)
		sumAttract += attract[r]
	}
	avgAttract := sumAttract / float64(e.nRegions)

	for r := 0; r < e.nRegions; r++ {
		birth := t.BaseBirthRateMonthly * (0.65 + 0.5*e.foodSecurity[r])
		death := t.BaseDeathRateMonthly * (1.0 + math.Max(0, 0.7-e.foodSecurity[r])*3.0)
		if e.factionAtWar(e.regionFactionIdx[r]) {
			death *= 1.45
		}
		netNatural := e.population[r] * (birth - death)
		e.population[r] = math.Max(500.0, e.population[r]+netNatural)
		e.netMigration[r] = 0
	}

	// Organic migration from low-attractiveness to high-attractiveness neighbors.
	for r := 0; r < e.nRegions; r++ {
		if attract[r] >= avgAttract*0.92 {
			continue
		}
		pressure := (avgAttract - attract[r]) / math.Max(1.0, avgAttract)
		outflow := e.population[r] * t.MigrationRateMonthly * clamp(pressure, 0, 1.5)
		if outflow < 10 {
			continue
		}
		// Pick best adjacent region (or global top region if isolated).
		best := -1
		bestScore := attract[r]
		for _, nb := range e.neighbors[r] {
			if e.canon && nb.Mode == "relay" {
				continue
			}
			if attract[nb.To] > bestScore {
				bestScore = attract[nb.To]
				best = nb.To
			}
		}
		if best < 0 {
			continue
		}
		e.population[r] -= outflow
		e.population[best] += outflow
		e.netMigration[r] -= outflow
		e.netMigration[best] += outflow
		if outflow >= 250 {
			e.emitEvent("migration_wave", "inter_regional", e.pack.Regions[r].ID, "", fmt.Sprintf("%.0f residents migrated from %s to %s", outflow, e.pack.Regions[r].Name, e.pack.Regions[best].Name), "medium", map[string]float64{"migrants": math.Round(outflow)})
		}
	}

	// Labor availability tracks population vs baseline.
	for r := 0; r < e.nRegions; r++ {
		e.laborRatio[r] = clamp(e.population[r]/e.pack.Regions[r].BasePopulation, 0.4, 1.5)
	}
	_ = date
}

func (e *Engine) stepSeasonalDiplomacy() {
	if e.nFactions < 2 {
		return
	}
	// Evaluate small probability shifts driven by trade reserves and existing tension.
	a := e.rng.IntN(e.nFactions)
	b := e.rng.IntN(e.nFactions)
	if a == b {
		return
	}
	cur := e.getDiplomacy(a, b)
	roll := e.rng.Float64()
	var next string
	switch cur {
	case "peace":
		if roll < 0.08 {
			next = "trade_pact"
		} else if roll > 0.94 {
			next = "tension"
		}
	case "trade_pact":
		if roll > 0.96 {
			next = "tension"
		}
	case "tension":
		if roll < 0.25 {
			next = "peace"
		} else if roll > 0.88 {
			next = "embargo"
		}
	case "embargo":
		if roll < 0.22 {
			next = "tension"
		} else if roll > 0.95 {
			next = "war"
		}
	case "war":
		if roll < 0.28 {
			next = "tension"
		}
	}
	if e.canon && next == "war" {
		e.proposeWar(a, b)
		return
	}
	if next != "" && next != cur {
		e.SetDiplomacy(e.pack.Factions[a].ID, e.pack.Factions[b].ID, next, "")
	}
}

func (e *Engine) getDiplomacy(a, b int) string {
	if a == b || a < 0 || b < 0 || a >= e.nFactions || b >= e.nFactions {
		return "peace"
	}
	return e.diplomacy[a*e.nFactions+b]
}

// SetDiplomacy updates a bilateral faction status and records a delta change.
func (e *Engine) SetDiplomacy(facA, facB, status, causeID string) error {
	a, okA := e.factionMap[facA]
	b, okB := e.factionMap[facB]
	if !okA || !okB || a == b {
		return fmt.Errorf("invalid faction pair %q / %q", facA, facB)
	}
	prev := e.diplomacy[a*e.nFactions+b]
	if e.canon && status != "embargo" {
		delete(e.life.Proposals, e.pack.Factions[min(a, b)].ID+"-"+e.pack.Factions[max(a, b)].ID)
	}
	if prev == status {
		return nil
	}
	e.diplomacy[a*e.nFactions+b] = status
	e.diplomacy[b*e.nFactions+a] = status
	sev := "medium"
	if status == "war" || status == "embargo" {
		sev = "high"
	}
	key := facA + ":" + facB
	e.recordDelta("diplomacy", key, "status", status)
	e.emitEvent("diplomacy_change", "global", key, causeID, fmt.Sprintf("Relation %s ↔ %s changed: %s → %s", facA, facB, prev, status), sev, nil)
	return nil
}

func (e *Engine) factionAtWar(f int) bool {
	for o := 0; o < e.nFactions; o++ {
		if o != f && e.diplomacy[f*e.nFactions+o] == "war" {
			return true
		}
	}
	return false
}
