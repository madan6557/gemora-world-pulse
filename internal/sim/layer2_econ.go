package sim

import (
	"math"
)

// diurnalActivity returns a normalized market activity curve over the 52 half-hour slots
// of a 26-hour Gemora day. Its mean over slots 0..51 is exactly 1.0.
func diurnalActivity(slot int) float64 {
	return 1.0 - 0.35*math.Cos(2*math.Pi*float64(slot-4)/float64(IntervalsPerDay))
}

// stepLayer2 runs production, consumption, damped KRM market pricing, logistics,
// and single-currency Kron (KRM) fiscal & purchasing-power updates.
func (e *Engine) stepLayer2(date GemoraDate) {
	e.stepProduction(date)
	e.stepMarkets(date, 1, true, -1)
}

func (e *Engine) stepProduction(date GemoraDate) {
	t := e.pack.World.Tuning
	nC := e.nCommodities

	// Reset daily accumulators.
	for r := 0; r < e.nRegions; r++ {
		base := r * nC
		for c := 0; c < nC; c++ {
			e.dailyVolume[base+c] = 0
		}
	}
	for f := 0; f < e.nFactions; f++ {
		e.factionTradeBalanceKRM[f] = 0
	}

	// 1. Resource extraction + manufacturing recipes.
	for r := 0; r < e.nRegions; r++ {
		facIdx := e.regionFactionIdx[r]
		base := r * nC
		laborFactor := clamp(e.laborRatio[r], 0.35, 1.35)
		strikeMod := e.strikeMultiplier(r)
		loreMod := e.regionLoreYieldMod[r] * date.GemosphereLevel
		if e.weather[r] == WeatherGemosphereSurge {
			loreMod *= 1.35
		}

		// Raw deposit extraction.
		for _, depIdx := range e.regionDepositIdx[r] {
			dep := &e.deposits[depIdx]
			if dep.Remaining <= 0.01 {
				continue
			}
			c := dep.CommodityIdx
			cat := e.pack.Commodities[c].Category
			mod := laborFactor * strikeMod
			switch cat {
			case "food":
				mod *= e.harvestMult[r] * e.pack.Regions[r].FoodFocus
			case "lore":
				mod *= loreMod
			default:
				mod *= e.pack.Regions[r].IndustryFocus
			}
			// Depletion raises cost / lowers effective yield as reserve dwindles.
			reserveRatio := dep.Remaining / dep.Capacity
			depletionMod := 0.35 + 0.65*math.Min(1.0, reserveRatio*2.0)
			qty := math.Min(dep.Remaining, dep.ExtractRate*mod*depletionMod)
			if e.canon {
				// Collect only enough to maintain a reserve, leaving breeding stock.
				need := e.population[r] / 1000 * cmdDemand(e.pack.Commodities[c].DemandPerCap, cat, e.temperatureC[r])
				if cat == "food" {
					need *= 1.3
				}
				qty = math.Min(qty, math.Max(0, need*18-e.stock[base+c]))
				if dep.Renewable {
					qty = math.Min(qty, math.Max(0, dep.Remaining-dep.Capacity*.18))
				}
			}
			dep.Remaining -= qty
			e.stock[base+c] += qty
			e.dailyVolume[base+c] += qty
		}

		// Secondary recipe production (e.g., grain+fish -> rations, iron+coal -> steel).
		for c := 0; c < nC; c++ {
			cmd := e.pack.Commodities[c]
			if len(cmd.RecipeInputs) == 0 {
				continue
			}
			target := (e.population[r] / 1000.0) * cmd.DemandPerCap * 1.15 * e.pack.Regions[r].IndustryFocus * laborFactor * strikeMod
			if cmd.Category == "lore" {
				target *= loreMod
			}
			maxBatch := target
			if e.canon {
				maxBatch = math.Min(maxBatch, math.Max(0, 18*cmd.DemandPerCap*e.population[r]/1000-e.stock[base+c]))
			}
			for _, in := range cmd.RecipeInputs {
				inIdx := e.commodityMap[in.CommodityID]
				avail := e.stock[base+inIdx] / in.Qty
				if avail < maxBatch {
					maxBatch = avail
				}
			}
			if maxBatch <= 0.01 {
				continue
			}
			for _, in := range cmd.RecipeInputs {
				inIdx := e.commodityMap[in.CommodityID]
				e.stock[base+inIdx] -= maxBatch * in.Qty
			}
			e.stock[base+c] += maxBatch
			e.dailyVolume[base+c] += maxBatch
		}

		// Population & military consumption + spoilage.
		warMult := 1.0
		if e.factionAtWar(facIdx) {
			warMult = t.WarDemandMultiplier
		}
		fuelZoneMod := e.pack.ClimateZones[e.regionZoneIdx[r]].FuelDemandMod
		if e.temperatureC[r] < 8 {
			fuelZoneMod *= 1.25
		}
		var foodAvail, foodTarget float64
		for c := 0; c < nC; c++ {
			cmd := e.pack.Commodities[c]
			if cmd.Perishability > 0 {
				e.stock[base+c] *= (1.0 - cmd.Perishability)
			}
			dem := (e.population[r] / 1000.0) * cmd.DemandPerCap
			if cmd.Category == "energy" {
				dem *= fuelZoneMod
			}
			if cmd.Strategic || cmd.Category == "food" {
				dem *= warMult
			}
			if e.canon && cmd.Category == "food" && date.CelebratedAt(e.pack.Regions[r].ID) {
				dem *= 1.08
			}
			consumed := math.Min(e.stock[base+c], dem)
			e.stock[base+c] -= consumed
			e.dailyDemand[base+c] = dem
			e.dailyVolume[base+c] += consumed
			if cmd.Category == "food" {
				foodTarget += dem
				foodAvail += consumed
			}
		}
		if foodTarget > 0 {
			e.foodSecurity[r] = clamp(foodAvail/foodTarget, 0, 1)
		} else {
			e.foodSecurity[r] = 1
		}
	}
}

func (e *Engine) stepMarkets(date GemoraDate, dt float64, endDay bool, slot int) {
	t := e.pack.World.Tuning
	nC := e.nCommodities

	// 2. Trade route logistics & arbitrage in single currency KRM.
	e.stepTradeRoutesInterval(date, t.TradeArbitrageRate, dt, endDay, slot)

	// 3. Damped Supply & Demand pricing in KRM with daily move clamp.
	var cpiSum float64
	var cpiWeight float64
	for r := 0; r < e.nRegions; r++ {
		base := r * nC
		var regCost, regBase float64
		facIdx := e.regionFactionIdx[r]
		// Slight inflation pressure when local faction liquidity expands faster than reserves.
		resRatio := e.factionReserveRatio(facIdx)
		liquidityPressure := 1.0 + clamp((1.0-resRatio)*0.18, -0.05, 0.35)

		for c := 0; c < nC; c++ {
			cmd := e.pack.Commodities[c]
			dem := math.Max(0.5, e.dailyDemand[base+c])
			desiredStock := dem * 14.0
			ratio := desiredStock / math.Max(dem*0.35, e.stock[base+c])
			target := cmd.BasePriceKRM * math.Pow(ratio, 0.42) * liquidityPressure
			minP := cmd.BasePriceKRM * t.MinPriceRatio
			maxP := cmd.BasePriceKRM * t.MaxPriceRatio
			target = clamp(target, minP, maxP)

			cur := e.price[base+c]
			if cur <= 0 || math.IsNaN(cur) || math.IsInf(cur, 0) {
				cur = cmd.BasePriceKRM
			}
			delta := (target - cur) * (1 - math.Pow(1-t.PriceDamping, dt))
			maxMove := cur * t.MaxDailyPriceMovePct * dt
			delta = clamp(delta, -maxMove, maxMove)
			nextP := clamp(cur+delta, minP, maxP)
			e.price[base+c] = nextP

			w := cmd.DemandPerCap
			regCost += nextP * w
			regBase += cmd.BasePriceKRM * w
		}
		if regBase > 0 {
			e.regionCPI[r] = (regCost / regBase) * 100.0
			cpiSum += e.regionCPI[r] * e.population[r]
			cpiWeight += e.population[r]
		}
	}

	// 4. Single-currency Gemora Kron (KRM) global & per-faction fiscal indicators.
	if cpiWeight > 0 {
		e.globalCPI = cpiSum / cpiWeight
	} else {
		e.globalCPI = 100.0
	}
	e.globalPurchasingPower = 100.0 / math.Max(1.0, e.globalCPI)

	var totalSupply, totalReserve float64
	for f := 0; f < e.nFactions; f++ {
		tb := e.factionTradeBalanceKRM[f]
		tbStep := tb
		if slot >= 0 {
			tbStep = e.slotFactionFlow[f]
		}
		// Trade balance feeds reserves; war drains reserves slightly.
		warDrain := 0.0
		if e.factionAtWar(f) {
			warDrain = e.factionLiquidityKRM[f] * 0.0008 * dt
		}
		e.factionReserveKRM[f] = math.Max(1000.0, e.factionReserveKRM[f]+tbStep*0.20-warDrain)
		totalSupply += e.factionLiquidityKRM[f]
		totalReserve += e.factionReserveKRM[f]

		// Aggregate local CPI across regions belonging to this faction.
		var fcSum, fcPop float64
		for r := 0; r < e.nRegions; r++ {
			if e.regionFactionIdx[r] == f {
				fcSum += e.regionCPI[r] * e.population[r]
				fcPop += e.population[r]
			}
		}
		if fcPop > 0 {
			e.factionCPI[f] = e.factionCPI[f] + (fcSum/fcPop-e.factionCPI[f])*(1-math.Pow(1-t.MonetaryDamping*4.0, dt))
		}
		e.factionPurchasingPower[f] = 100.0 / math.Max(1.0, e.factionCPI[f])

		// Sovereign risk spread in single-currency KRM union rises under low reserves, war, or deficit.
		resRatio := e.factionReserveRatio(f)
		targetSpread := e.pack.Factions[f].InterestSpread + math.Max(0, 0.85-resRatio)*0.08
		if e.factionAtWar(f) {
			targetSpread += 0.045
		}
		if tb < 0 {
			targetSpread += clamp((-tb/math.Max(1, e.factionReserveKRM[f]))*0.5, 0, 0.03)
		}
		e.factionSpread[f] += (clamp(targetSpread, 0, 0.25) - e.factionSpread[f]) * (1 - math.Pow(1-t.MonetaryDamping, dt))
	}
	e.totalSupplyKRM = totalSupply
	e.totalReserveKRM = totalReserve
	if totalSupply > 0 {
		e.reserveBackingRatio = totalReserve / totalSupply
	}

	// Mean-reverting intraday basis anchored to the 26-hour fundamental purchasing power.
	if slot >= 0 {
		act := diurnalActivity(slot)
		stormCount := 0
		for r := 0; r < e.nRegions; r++ {
			if e.weather[r] == WeatherStorm {
				stormCount++
			}
		}
		disruptCount := 0
		for i := 0; i < e.nRoutes; i++ {
			if !e.routeActive[i] {
				disruptCount++
			}
		}
		stress := (float64(stormCount)/math.Max(1, float64(e.nRegions)))*0.7 +
			(float64(disruptCount)/math.Max(1, float64(e.nRoutes)))*0.3
		flowSignal := clamp(e.slotTradeFlow*0.000015, -0.0018, 0.0018)
		noise := (e.rng.Float64()*2.0 - 1.0) * 0.0018 * act
		impulse := noise + flowSignal - stress*0.0012
		e.intradayBasis = clamp(e.intradayBasis*0.86+impulse, -0.025, 0.025)
	}
}

func (e *Engine) stepTradeRoutes(date GemoraDate, arbRate float64) {
	e.stepTradeRoutesInterval(date, arbRate, 1, true, -1)
}

func (e *Engine) stepTradeRoutesInterval(date GemoraDate, arbRate, dt float64, endDay bool, slot int) {
	nC := e.nCommodities
	if len(e.slotFactionFlow) != e.nFactions {
		e.slotFactionFlow = make([]float64, e.nFactions)
	}
	for f := range e.slotFactionFlow {
		e.slotFactionFlow[f] = 0
	}
	e.slotTradeFlow = 0
	e.slotTradeUnits = 0
	act := 1.0
	if slot >= 0 {
		act = diurnalActivity(slot)
	}

	for rtIdx, rt := range e.pack.Routes {
		a := e.regionMap[rt.FromRegion]
		b := e.regionMap[rt.ToRegion]
		fa := e.regionFactionIdx[a]
		fb := e.regionFactionIdx[b]

		// Diplomacy check: embargo or war closes official route.
		rel := e.getDiplomacy(fa, fb)
		if (rel == "embargo" || rel == "war") && !(e.canon && rt.Mode == "relay") {
			e.routeActive[rtIdx] = false
			e.routeStatus[rtIdx] = "blocked:" + rel
			e.routeLoad[rtIdx] = 0
			continue
		}
		if e.canon && rt.Mode == "relay" {
			continue
		}

		// Weather & tidal disruption check.
		stormy := e.weather[a] == WeatherStorm || e.weather[b] == WeatherStorm
		disrupt := 0.0
		if stormy {
			disrupt += rt.WeatherSensitivity * 0.72
		}
		if rt.TidalSensitive {
			disrupt += (date.TideFactor - 1.0) * 0.35
		}
		if e.routeDisruptDays[rtIdx] > 0 {
			disrupt = 1.0
			if endDay {
				e.routeDisruptDays[rtIdx]--
			}
		}
		if disrupt >= 0.80 {
			e.routeActive[rtIdx] = false
			e.routeStatus[rtIdx] = "disrupted:weather"
			e.routeLoad[rtIdx] = 0
			continue
		}

		e.routeActive[rtIdx] = true
		e.routeStatus[rtIdx] = "open"
		capLeft := rt.Capacity * dt * act * (1.0 - disrupt*0.5)
		e.routeTravelDays[rtIdx] = rt.DistanceDays * (1.0 + disrupt*0.6)
		if e.canon && date.Year >= 47 && (rt.ID == "sable-kuro" || rt.ID == "weft-aurora") && date.DayOfYear >= 268 && date.DayOfYear < 296 {
			e.routeTravelDays[rtIdx] *= 1.35
			capLeft *= .7
			e.routeStatus[rtIdx] = "detour:migration"
		}
		risk := clamp(rt.BaseRisk*(1.0+disrupt), 0, 0.35)
		movedTotal := 0.0

		// Arbitrage trade on highest spread commodities (subject to news latency perception!).
		for c := 0; c < nC && capLeft > 1.0*dt; c++ {
			if e.rng.Float64() > 0.35 && c > 7 {
				continue
			}
			// Perceived price may lag when remote news hasn't arrived yet.
			pa := e.price[a*nC+c]
			pb := e.perceivedPrice(a, b, c)
			spread := pb - pa
			from, to := a, b
			fromF, toF := fa, fb
			if rt.Bidirectional && spread < 0 {
				spread = -spread
				from, to = b, a
				fromF, toF = fb, fa
			}
			tariff := 0.0
			if fromF != toF {
				tariff = e.pack.Factions[toF].TradeTariff
			}
			// Sovereign spread acts as counterparty risk premium in KRM trade.
			unitCost := rt.BaseCostKRM + e.price[from*nC+c]*(tariff+e.factionSpread[toF]*0.25)

			if spread <= unitCost {
				continue
			}
			surplus := e.stock[from*nC+c] - e.dailyDemand[from*nC+c]*6.0
			if surplus <= 1.0 {
				continue
			}
			qty := math.Min(capLeft, surplus*(1-math.Pow(1-arbRate, dt)))
			if qty <= 0.1*dt {
				continue
			}
			e.stock[from*nC+c] -= qty
			lost := 0.0
			if e.rng.Float64() < risk {
				lost = qty * (0.15 + e.rng.Float64()*0.35)
			}
			delivered := qty - lost
			if e.canon {
				if slot >= 0 {
					travelSlots := int64(math.Max(1, math.Round(e.routeTravelDays[rtIdx]*float64(IntervalsPerDay))))
					absDue := date.Tick*IntervalsPerDay + int64(slot) + travelSlots
					// Coalesce multi-day cargo to daily arrival (slot 0) so checkpoints stay compact (~20-25 KB).
					dueDay := (absDue + IntervalsPerDay - 1) / IntervalsPerDay
					e.addCargo(dueDay, 0, to*nC+c, delivered)
				} else {
					e.life.Cargo = append(e.life.Cargo, Shipment{Due: e.tick + int64(math.Ceil(e.routeTravelDays[rtIdx])), Slot: to*nC + c, Qty: delivered})
				}
			} else {
				e.stock[to*nC+c] += delivered
			}
			capLeft -= qty
			movedTotal += delivered

			tradeVal := delivered * e.price[from*nC+c]
			e.factionTradeBalanceKRM[fromF] += tradeVal
			e.factionTradeBalanceKRM[toF] -= tradeVal
			e.slotFactionFlow[fromF] += tradeVal
			e.slotFactionFlow[toF] -= tradeVal
			e.slotTradeFlow += tradeVal * (1.0 - risk*2.0)
			e.slotTradeUnits += delivered
		}
		e.routeLoad[rtIdx] = movedTotal
	}
}

func (e *Engine) factionReserveRatio(f int) float64 {
	liq := e.factionLiquidityKRM[f]
	if liq <= 0 {
		return 1.0
	}
	return clamp(e.factionReserveKRM[f]/liq, 0.05, 3.0)
}

func (e *Engine) strikeMultiplier(r int) float64 {
	t := e.pack.World.Tuning
	s := e.sentiment[r]
	if s < t.UnrestThreshold {
		return 0.45
	}
	if s < t.LootingThreshold {
		return 0.62
	}
	if s < t.StrikeThreshold {
		return 0.78
	}
	return 1.0
}
