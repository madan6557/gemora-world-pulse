package sim

import (
	"math"

	"morneven.com/gemora-world-pulse/internal/worldpack"
)

// WeatherState indexes climate states matching worldpack.ValidWeatherStates.
type WeatherState uint8

const (
	WeatherClear WeatherState = iota
	WeatherRain
	WeatherHeavyRain
	WeatherDrought
	WeatherStorm
	WeatherGemosphereSurge
)

func (w WeatherState) String() string {
	switch w {
	case WeatherClear:
		return "Clear"
	case WeatherRain:
		return "Rain"
	case WeatherHeavyRain:
		return "HeavyRain"
	case WeatherDrought:
		return "Drought"
	case WeatherStorm:
		return "Storm"
	case WeatherGemosphereSurge:
		return "GemosphereSurge"
	default:
		return "Clear"
	}
}

// stepLayer1 updates daily weather via Markov transitions and regenerates natural resources.
func (e *Engine) stepLayer1(date GemoraDate) {
	e.stepEnvironment(date, 1, true, 1, -1)
}

func (e *Engine) stepEnvironment(date GemoraDate, refresh float64, endDay bool, regenDays float64, slot int) {
	mIdx := date.Month - 1
	if mIdx < 0 || mIdx >= len(e.pack.World.Calendar.MonthNames) {
		mIdx = 0
	}
	diurnalTemp := 0.0
	if slot >= 0 {
		// Gentle 26-hour thermal wave: cooler before dawn, warmer midday.
		diurnalTemp = -1.8 * math.Cos(2*math.Pi*float64(slot-4)/float64(IntervalsPerDay))
	}

	for r := 0; r < e.nRegions; r++ {
		z := &e.pack.ClimateZones[e.regionZoneIdx[r]]
		if refresh < 1 && e.regionDroughtDays[r] == 0 && e.rng.Float64() >= refresh {
			targetTemp := z.MonthlyTempC[mIdx] + diurnalTemp
			e.temperatureC[r] += (targetTemp-e.temperatureC[r])*0.06 + (e.rng.Float64()-0.5)*0.3
			if regenDays > 0 {
				e.regenerateRegion(r, e.weather[r], date, regenDays)
			}
			continue
		}
		baseTemp := z.MonthlyTempC[mIdx]
		rainProb := z.MonthlyRainfall[mIdx]

		// Daily jitter around seasonal curve.
		jitter := (e.rng.Float64() - 0.5) * 4.5
		temp := baseTemp + jitter + diurnalTemp

		prev := e.weather[r]
		roll := e.rng.Float64()
		var next WeatherState

		// Markov persistence gives multi-day droughts/storms instead of white noise.
		if prev == WeatherDrought && e.rng.Float64() < 0.62 {
			next = WeatherDrought
		} else if prev == WeatherStorm && e.rng.Float64() < 0.42 {
			next = WeatherStorm
		} else if prev == WeatherGemosphereSurge && e.rng.Float64() < 0.30 {
			next = WeatherGemosphereSurge
		} else {
			droughtP := z.DroughtProb
			stormP := z.StormProb
			surgeP := z.SurgeProb * date.GemosphereLevel
			if roll < surgeP {
				next = WeatherGemosphereSurge
			} else if roll < surgeP+droughtP {
				next = WeatherDrought
			} else if roll < surgeP+droughtP+stormP {
				next = WeatherStorm
			} else if roll < surgeP+droughtP+stormP+rainProb*0.55 {
				if e.rng.Float64() < 0.25 {
					next = WeatherHeavyRain
				} else {
					next = WeatherRain
				}
			} else {
				next = WeatherClear
			}
		}

		// Shock override: forced drought/storm windows from active shocks.
		if e.regionDroughtDays[r] > 0 {
			next = WeatherDrought
			if endDay {
				e.regionDroughtDays[r]--
			}
		}

		e.weather[r] = next
		switch next {
		case WeatherDrought:
			e.temperatureC[r] = temp + 4.5
			e.rainfall[r] = 0.02
			e.harvestMult[r] = z.HarvestMod * 0.42
		case WeatherStorm:
			e.temperatureC[r] = temp - 2.0
			e.rainfall[r] = 0.96
			e.harvestMult[r] = z.HarvestMod * 0.68
		case WeatherHeavyRain:
			e.temperatureC[r] = temp - 1.0
			e.rainfall[r] = 0.85
			e.harvestMult[r] = z.HarvestMod * 0.92
		case WeatherRain:
			e.temperatureC[r] = temp - 0.5
			e.rainfall[r] = 0.60
			e.harvestMult[r] = z.HarvestMod * 1.12
		case WeatherGemosphereSurge:
			e.temperatureC[r] = temp + 1.5
			e.rainfall[r] = math.Max(0.1, rainProb*0.5)
			e.harvestMult[r] = z.HarvestMod * 0.86
		default:
			e.temperatureC[r] = temp
			e.rainfall[r] = math.Max(0.05, rainProb*0.25)
			e.harvestMult[r] = z.HarvestMod
		}

		if regenDays > 0 {
			e.regenerateRegion(r, next, date, regenDays)
		}
	}
}

func (e *Engine) regenerateRegion(r int, next WeatherState, date GemoraDate, days float64) {
	// Regenerate renewable resource deposits via logistic growth.
	for _, depIdx := range e.regionDepositIdx[r] {
		dep := &e.deposits[depIdx]
		if !dep.Renewable || dep.Capacity <= 0 {
			continue
		}
		// Drought slows biological regeneration; lore crystals regenerate with Gemosphere resonance.
		regenMod := 1.0
		if e.pack.Commodities[dep.CommodityIdx].Category == "lore" {
			regenMod = date.GemosphereLevel * e.regionLoreYieldMod[r]
			if next == WeatherGemosphereSurge {
				regenMod *= 1.8
			}
		} else if next == WeatherDrought {
			regenMod = 0.25
		} else if next == WeatherRain {
			regenMod = 1.15
		}
		frac := dep.Remaining / dep.Capacity
		growth := days * dep.RegenPerDay * regenMod * (1.0 - frac) * (0.4 + 0.6*frac)
		dep.Remaining = clamp(dep.Remaining+growth, 0, dep.Capacity)
	}
}

func (e *Engine) weatherLabel(r int) string {
	return e.weather[r].String()
}

// depositState tracks mutable natural resource reserves in flat slice memory.
type depositState struct {
	RegionIdx    int
	CommodityIdx int
	Capacity     float64
	Remaining    float64
	Renewable    bool
	RegenPerDay  float64
	ExtractRate  float64
}

func initDeposits(pack *worldpack.WorldPack, regionMap, commodityMap map[string]int) ([]depositState, [][]int) {
	var deps []depositState
	byRegion := make([][]int, len(pack.Regions))
	for rIdx, r := range pack.Regions {
		for _, res := range r.Resources {
			idx := len(deps)
			deps = append(deps, depositState{
				RegionIdx:    rIdx,
				CommodityIdx: commodityMap[res.CommodityID],
				Capacity:     res.Capacity,
				Remaining:    res.Initial,
				Renewable:    res.Renewable,
				RegenPerDay:  res.RegenPerDay,
				ExtractRate:  res.ExtractRate,
			})
			byRegion[rIdx] = append(byRegion[rIdx], idx)
		}
	}
	_ = regionMap
	return deps, byRegion
}
