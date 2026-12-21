package worldpack

import (
	"fmt"
	"math"
	"math/rand/v2"
)

// DefaultCalendar returns the canonical Gemora 28/13 calendar structure.
func DefaultCalendar() CalendarConfig {
	return CalendarConfig{
		MonthsPerYear:   13,
		DaysPerMonth:    28,
		FestivalDays:    1,
		LeapEveryYears:  4,
		StartYear:       1,
		MonthNames: []string{
			"Aurelia", "Vireon", "Solstice", "Thalassa", "Pyra",
			"Echelon", "Zenith", "Cinder", "Vesper", "Noctis",
			"Obsidia", "Borealis", "Astral",
		},
		SeasonByMonth: []string{
			"Dawn-Bloom", "Dawn-Bloom", "Dawn-Bloom",
			"High-Sun", "High-Sun", "High-Sun",
			"Monsoon", "Monsoon", "Monsoon", "Monsoon",
			"Ash-Frost", "Ash-Frost", "Ash-Frost",
		},
		FestivalDayName: "Violet Concord Day",
	}
}

// DefaultTuning returns balanced numerical stability coefficients calibrated for 10y+ runs.
func DefaultTuning() TuningConfig {
	return TuningConfig{
		PriceDamping:         0.08,
		MaxDailyPriceMovePct: 0.06,
		MinPriceRatio:        0.35,
		MaxPriceRatio:        4.50,
		TradeArbitrageRate:   0.18,
		MonetaryDamping:      0.03,
		BaseBirthRateMonthly: 0.0022,
		BaseDeathRateMonthly: 0.0014,
		MigrationRateMonthly: 0.012,
		ShockDailyProb:       0.025,
		ShockCooldownDays:    18,
		StrikeThreshold:      38,
		LootingThreshold:     24,
		UnrestThreshold:      15,
		WarDemandMultiplier:  1.45,
	}
}

// DefaultLore returns canonical Gemosphere, Violet Dawn, and GEC multiplier defaults.
func DefaultLore() LoreConfig {
	return LoreConfig{
		GemosphereBaseLevel: 0.72,
		GemosphereAmplitude: 0.18,
		VioletDawnCycleDays: 28,
		VioletDawnCommBonus: 0.30,
		FullMoonTideAmp:     0.25,
		MonthlyResonanceMod: []float64{1.05, 1.08, 1.12, 1.15, 1.10, 1.02, 0.96, 0.92, 0.95, 1.00, 1.04, 1.10, 1.18},
		GECMultipliers: map[string]GECMod{
			"Amorphous":   {AnomalyRisk: 0.05, LoreYieldMod: 1.00, SecurityPenalty: 0.0},
			"Crystalline": {AnomalyRisk: 0.18, LoreYieldMod: 1.18, SecurityPenalty: 4.0},
			"Metamorphic": {AnomalyRisk: 0.34, LoreYieldMod: 1.28, SecurityPenalty: 9.0},
			"Catalyst":    {AnomalyRisk: 0.25, LoreYieldMod: 1.45, SecurityPenalty: 5.0},
			"Singularity": {AnomalyRisk: 0.60, LoreYieldMod: 1.80, SecurityPenalty: 22.0},
			"Zero-State":  {AnomalyRisk: 0.02, LoreYieldMod: 0.80, SecurityPenalty: 1.0},
		},
	}
}

// GenerateDraftPack produces a deterministic draft-fixture WorldPack (MVP or Medium).
// All factions share Gemora's canonical single currency: Kron (KRM).
// None of these coordinates or names come from the placeholder website MapPage.
func GenerateDraftPack(preset string) (*WorldPack, error) {
	switch preset {
	case "starter-mvp":
		return buildPack("gemora-starter-mvp", "Gemora Starter MVP (Draft Fixture)", 12, 20, 5, 18, 5, 281301), nil
	case "benchmark-medium":
		return buildPack("gemora-benchmark-medium", "Gemora Benchmark Medium (Draft Fixture)", 50, 50, 15, 100, 6, 281302), nil
	default:
		return nil, fmt.Errorf("unknown preset %q (expected starter-mvp or benchmark-medium)", preset)
	}
}

func buildPack(id, name string, numRegions, numCommodities, numFactions, numRoutes, numZones int, seed uint64) *WorldPack {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))

	zoneTemplates := []ClimateZone{
		{
			ID: "temperate_basin", Name: "Temperate Basin",
			Description:     "Balanced rainfall and mild seasons suitable for staple agriculture.",
			MonthlyTempC:    []float64{17, 19, 22, 25, 27, 26, 23, 21, 20, 18, 15, 13, 15},
			MonthlyRainfall: []float64{0.45, 0.50, 0.55, 0.38, 0.30, 0.35, 0.72, 0.80, 0.70, 0.58, 0.40, 0.35, 0.42},
			DroughtProb: 0.04, StormProb: 0.05, SurgeProb: 0.02, HarvestMod: 1.15, FuelDemandMod: 0.95,
		},
		{
			ID: "coastal_monsoon", Name: "Coastal Monsoon",
			Description:     "Humid maritime belt with strong seasonal winds and tidal currents.",
			MonthlyTempC:    []float64{24, 25, 26, 28, 29, 28, 27, 26, 25, 25, 24, 23, 23},
			MonthlyRainfall: []float64{0.60, 0.58, 0.52, 0.45, 0.42, 0.65, 0.88, 0.92, 0.86, 0.78, 0.65, 0.55, 0.58},
			DroughtProb: 0.02, StormProb: 0.11, SurgeProb: 0.03, HarvestMod: 1.05, FuelDemandMod: 0.90,
		},
		{
			ID: "arid_crystalline", Name: "Arid Crystalline Plains",
			Description:     "Dry, thin-air expanses prone to drought yet rich in mineral shards.",
			MonthlyTempC:    []float64{26, 29, 32, 36, 39, 38, 35, 33, 30, 27, 22, 19, 22},
			MonthlyRainfall: []float64{0.10, 0.08, 0.06, 0.04, 0.04, 0.07, 0.16, 0.18, 0.12, 0.08, 0.06, 0.07, 0.09},
			DroughtProb: 0.16, StormProb: 0.03, SurgeProb: 0.07, HarvestMod: 0.55, FuelDemandMod: 1.15,
		},
		{
			ID: "highland_frost", Name: "Highland Ash-Frost",
			Description:     "Cold elevated ridges requiring elevated heating fuel consumption.",
			MonthlyTempC:    []float64{3, 5, 8, 12, 14, 13, 9, 6, 4, 1, -3, -6, -2},
			MonthlyRainfall: []float64{0.40, 0.42, 0.48, 0.45, 0.42, 0.50, 0.62, 0.58, 0.52, 0.46, 0.42, 0.38, 0.39},
			DroughtProb: 0.03, StormProb: 0.08, SurgeProb: 0.04, HarvestMod: 0.72, FuelDemandMod: 1.45,
		},
		{
			ID: "canopy_leyline", Name: "Canopy Leyline Forest",
			Description:     "Old-growth forest buffered by natural resonance and dense flora.",
			MonthlyTempC:    []float64{19, 20, 22, 24, 25, 24, 23, 22, 21, 20, 18, 17, 18},
			MonthlyRainfall: []float64{0.68, 0.70, 0.72, 0.64, 0.60, 0.66, 0.82, 0.84, 0.78, 0.72, 0.66, 0.64, 0.67},
			DroughtProb: 0.02, StormProb: 0.04, SurgeProb: 0.06, HarvestMod: 1.25, FuelDemandMod: 0.85,
		},
		{
			ID: "rift_badlands", Name: "Rift Badlands",
			Description:     "Volatile geological zone with frequent Gemosphere surge events.",
			MonthlyTempC:    []float64{21, 23, 26, 29, 31, 30, 28, 26, 24, 22, 18, 16, 19},
			MonthlyRainfall: []float64{0.22, 0.20, 0.18, 0.15, 0.14, 0.20, 0.36, 0.38, 0.30, 0.24, 0.18, 0.18, 0.20},
			DroughtProb: 0.10, StormProb: 0.07, SurgeProb: 0.12, HarvestMod: 0.68, FuelDemandMod: 1.25,
		},
	}
	zones := zoneTemplates[:numZones]

	coreCommodities := []CommodityDef{
		{ID: "grain", Name: "Grain", Category: "food", Unit: "ton", BasePriceKRM: 18, Perishability: 0.004, Weight: 1.0, DemandPerCap: 0.42},
		{ID: "fish", Name: "Salt Fish", Category: "food", Unit: "ton", BasePriceKRM: 24, Perishability: 0.012, Weight: 1.0, DemandPerCap: 0.18},
		{ID: "timber", Name: "Timber", Category: "timber", Unit: "m3", BasePriceKRM: 16, Perishability: 0.001, Weight: 1.2, DemandPerCap: 0.14},
		{ID: "coal", Name: "Thermal Coal", Category: "energy", Unit: "ton", BasePriceKRM: 22, Perishability: 0.0, Weight: 1.4, DemandPerCap: 0.22},
		{ID: "iron_ore", Name: "Iron Ore", Category: "metal", Unit: "ton", BasePriceKRM: 28, Perishability: 0.0, Weight: 2.0, DemandPerCap: 0.05},
		{ID: "copper_ore", Name: "Copper Ore", Category: "metal", Unit: "ton", BasePriceKRM: 36, Perishability: 0.0, Weight: 1.8, DemandPerCap: 0.03},
		{ID: "worldshard", Name: "Worldshard Crystal", Category: "lore", Unit: "kg", BasePriceKRM: 240, Perishability: 0.0, Weight: 0.4, Strategic: true, DemandPerCap: 0.015},
		{ID: "aetherium", Name: "Aetherium Core Dust", Category: "lore", Unit: "kg", BasePriceKRM: 380, Perishability: 0.0, Weight: 0.3, Strategic: true, DemandPerCap: 0.008},
		{ID: "steel", Name: "Refined Steel", Category: "industrial", Unit: "ton", BasePriceKRM: 68, Perishability: 0.0, Weight: 1.8, Strategic: true, DemandPerCap: 0.08,
			RecipeInputs: []RecipeInput{{CommodityID: "iron_ore", Qty: 1.4}, {CommodityID: "coal", Qty: 0.6}}},
		{ID: "fuel_cells", Name: "Fuel Cells", Category: "energy", Unit: "crate", BasePriceKRM: 92, Perishability: 0.002, Weight: 0.9, Strategic: true, DemandPerCap: 0.11,
			RecipeInputs: []RecipeInput{{CommodityID: "coal", Qty: 0.9}, {CommodityID: "worldshard", Qty: 0.08}}},
		{ID: "medicine", Name: "Medical Rations", Category: "industrial", Unit: "crate", BasePriceKRM: 84, Perishability: 0.006, Weight: 0.5, DemandPerCap: 0.07},
		{ID: "rations", Name: "Preserved Rations", Category: "food", Unit: "crate", BasePriceKRM: 42, Perishability: 0.001, Weight: 0.8, DemandPerCap: 0.15,
			RecipeInputs: []RecipeInput{{CommodityID: "grain", Qty: 0.8}, {CommodityID: "fish", Qty: 0.3}}},
		{ID: "optics", Name: "Leyline Optics", Category: "lore", Unit: "unit", BasePriceKRM: 190, Perishability: 0.0, Weight: 0.4, DemandPerCap: 0.02,
			RecipeInputs: []RecipeInput{{CommodityID: "copper_ore", Qty: 0.6}, {CommodityID: "worldshard", Qty: 0.25}}},
		{ID: "textiles", Name: "Weave Textiles", Category: "industrial", Unit: "bale", BasePriceKRM: 34, Perishability: 0.002, Weight: 0.6, DemandPerCap: 0.10},
		{ID: "lumber", Name: "Structural Lumber", Category: "timber", Unit: "m3", BasePriceKRM: 30, Perishability: 0.001, Weight: 1.1, DemandPerCap: 0.09,
			RecipeInputs: []RecipeInput{{CommodityID: "timber", Qty: 1.2}}},
		{ID: "salt", Name: "Mineral Salt", Category: "food", Unit: "ton", BasePriceKRM: 15, Perishability: 0.0, Weight: 1.0, DemandPerCap: 0.08},
		{ID: "oil", Name: "Refined Oil", Category: "energy", Unit: "bbl", BasePriceKRM: 58, Perishability: 0.001, Weight: 1.0, DemandPerCap: 0.10},
		{ID: "alloy", Name: "Crystal Alloy", Category: "metal", Unit: "ton", BasePriceKRM: 145, Perishability: 0.0, Weight: 1.5, Strategic: true, DemandPerCap: 0.03,
			RecipeInputs: []RecipeInput{{CommodityID: "steel", Qty: 0.8}, {CommodityID: "worldshard", Qty: 0.2}}},
		{ID: "components", Name: "Mech Components", Category: "industrial", Unit: "crate", BasePriceKRM: 210, Perishability: 0.0, Weight: 1.2, Strategic: true, DemandPerCap: 0.025,
			RecipeInputs: []RecipeInput{{CommodityID: "steel", Qty: 0.7}, {CommodityID: "copper_ore", Qty: 0.5}}},
		{ID: "resonator", Name: "Relay Resonator", Category: "lore", Unit: "unit", BasePriceKRM: 320, Perishability: 0.0, Weight: 0.5, Strategic: true, DemandPerCap: 0.01,
			RecipeInputs: []RecipeInput{{CommodityID: "aetherium", Qty: 0.2}, {CommodityID: "optics", Qty: 0.5}}},
	}

	commodities := make([]CommodityDef, 0, numCommodities)
	commodities = append(commodities, coreCommodities[:min(numCommodities, len(coreCommodities))]...)
	cats := []string{"food", "energy", "metal", "industrial", "timber", "lore"}
	for i := len(commodities); i < numCommodities; i++ {
		cat := cats[i%len(cats)]
		base := 18.0 + float64(rng.IntN(160))
		perish := 0.0
		if cat == "food" {
			perish = 0.004 + rng.Float64()*0.008
		}
		commodities = append(commodities, CommodityDef{
			ID:            fmt.Sprintf("cmd_%02d", i+1),
			Name:          fmt.Sprintf("Draft %s Good %02d", cat, i+1),
			Category:      cat,
			Unit:          "unit",
			BasePriceKRM:  math.Round(base*100) / 100,
			Perishability: math.Round(perish*1000) / 1000,
			Weight:        0.5 + math.Round(rng.Float64()*15)/10,
			Strategic:     cat == "lore" || (cat == "metal" && i%3 == 0),
			DemandPerCap:  0.02 + math.Round(rng.Float64()*8)/100,
		})
	}

	// All factions operate inside Gemora's single currency: Kron (KRM).
	factions := make([]FactionDef, 0, numFactions)
	var totalSupply, totalReserves float64
	for i := 0; i < numFactions; i++ {
		fName := fmt.Sprintf("Draft Bloc %02d", i+1)
		if i == 0 {
			fName = "Central Concord (Draft)"
		}
		reserve := float64(450_000 + rng.IntN(900_000))
		liquidity := float64(600_000 + rng.IntN(1_100_000))
		totalReserves += reserve
		totalSupply += liquidity
		factions = append(factions, FactionDef{
			ID:               fmt.Sprintf("fac_%02d", i+1),
			Name:             fName,
			ReserveAssetsKRM: reserve,
			LiquidityKRM:     liquidity,
			TaxRate:          math.Round((0.08+rng.Float64()*0.18)*1000) / 1000,
			InterestSpread:   math.Round((rng.Float64()*0.035)*1000) / 1000,
			TradeTariff:      math.Round((0.02+rng.Float64()*0.10)*1000) / 1000,
			MilitaryPosture:  math.Round((0.20+rng.Float64()*0.50)*100) / 100,
		})
	}
	for i := 0; i < numFactions; i++ {
		next := (i + 1) % numFactions
		if next != i {
			status := "trade_pact"
			if i%4 == 2 {
				status = "tension"
			}
			factions[i].DiplomacyInitial = append(factions[i].DiplomacyInitial, DiplomacyEdge{
				TargetFactionID: factions[next].ID,
				Status:          status,
			})
		}
	}

	biomes := []string{"Plains", "Forest", "Coast", "Highlands", "Badlands", "Delta"}
	gecPool := []string{"Amorphous", "Amorphous", "Crystalline", "Metamorphic", "Catalyst", "Zero-State"}
	regions := make([]RegionDef, 0, numRegions)
	for i := 0; i < numRegions; i++ {
		zone := zones[i%len(zones)]
		fac := factions[i%len(factions)]
		coastal := zone.ID == "coastal_monsoon" || i%3 == 0
		gec := gecPool[rng.IntN(len(gecPool))]
		dl := 1 + rng.IntN(3)
		if gec == "Metamorphic" {
			dl = min(5, dl+1)
		}
		if zone.ID == "rift_badlands" {
			dl = min(5, max(dl, 3))
		}
		angle := (2 * math.Pi * float64(i)) / float64(numRegions)
		dist := 180 + rng.Float64()*280
		cx := math.Round((500 + math.Cos(angle)*dist)*10) / 10
		cy := math.Round((500 + math.Sin(angle)*dist)*10) / 10

		resources := []ResourceDeposit{
			{CommodityID: "grain", Capacity: 12000 + float64(rng.IntN(16000)), Renewable: true, RegenPerDay: 22 + rng.Float64()*35, ExtractRate: 18 + rng.Float64()*28},
			{CommodityID: "timber", Capacity: 9000 + float64(rng.IntN(12000)), Renewable: true, RegenPerDay: 14 + rng.Float64()*22, ExtractRate: 10 + rng.Float64()*20},
			{CommodityID: "coal", Capacity: 20000 + float64(rng.IntN(30000)), Renewable: false, ExtractRate: 8 + rng.Float64()*14},
		}
		if coastal {
			resources = append(resources, ResourceDeposit{CommodityID: "fish", Capacity: 8000 + float64(rng.IntN(8000)), Renewable: true, RegenPerDay: 18 + rng.Float64()*24, ExtractRate: 12 + rng.Float64()*18})
		}
		if i%2 == 0 {
			resources = append(resources, ResourceDeposit{CommodityID: "iron_ore", Capacity: 16000 + float64(rng.IntN(28000)), Renewable: false, ExtractRate: 7 + rng.Float64()*15})
		}
		if i%3 == 0 {
			resources = append(resources, ResourceDeposit{CommodityID: "copper_ore", Capacity: 12000 + float64(rng.IntN(20000)), Renewable: false, ExtractRate: 6 + rng.Float64()*11})
		}
		if zone.ID == "arid_crystalline" || zone.ID == "rift_badlands" || i%5 == 0 {
			resources = append(resources, ResourceDeposit{CommodityID: "worldshard", Capacity: 4500 + float64(rng.IntN(7500)), Renewable: false, ExtractRate: 2.2 + rng.Float64()*4.5})
		}
		if i%7 == 0 {
			resources = append(resources, ResourceDeposit{CommodityID: "aetherium", Capacity: 2400 + float64(rng.IntN(4000)), Renewable: false, ExtractRate: 1.0 + rng.Float64()*2.4})
		}
		for idx := range resources {
			resources[idx].Initial = math.Round(resources[idx].Capacity*(0.68+rng.Float64()*0.25)*10) / 10
			resources[idx].RegenPerDay = math.Round(resources[idx].RegenPerDay*100) / 100
			resources[idx].ExtractRate = math.Round(resources[idx].ExtractRate*100) / 100
		}

		regions = append(regions, RegionDef{
			ID:               fmt.Sprintf("reg_%02d", i+1),
			Name:             fmt.Sprintf("Draft Sector %02d", i+1),
			FactionID:        fac.ID,
			ClimateZoneID:    zone.ID,
			Biome:            biomes[i%len(biomes)],
			Coords:           Coords{X: cx, Y: cy},
			ElevationM:       math.Round(rng.Float64() * 900),
			Coastal:          coastal,
			GECTier:          gec,
			DangerLevel:      dl,
			CommQuality:      math.Round((0.40+rng.Float64()*0.55)*100) / 100,
			BasePopulation:   float64(18_000 + rng.IntN(72_000)),
			InitialSentiment: math.Round((56 + rng.Float64()*28)*10) / 10,
			FoodFocus:        math.Round((0.55+rng.Float64()*0.75)*100) / 100,
			IndustryFocus:    math.Round((0.45+rng.Float64()*0.85)*100) / 100,
			Resources:        resources,
		})
	}

	seen := make(map[string]bool, numRoutes)
	routes := make([]RouteDef, 0, numRoutes)
	addRoute := func(a, b int) {
		if a == b || len(routes) >= numRoutes {
			return
		}
		if a > b {
			a, b = b, a
		}
		key := fmt.Sprintf("%d-%d", a, b)
		if seen[key] {
			return
		}
		seen[key] = true
		ra, rb := regions[a], regions[b]
		dx := ra.Coords.X - rb.Coords.X
		dy := ra.Coords.Y - rb.Coords.Y
		distDays := math.Max(1.0, math.Round(math.Hypot(dx, dy)/55.0*10)/10)
		mode := "land"
		tidal := false
		wSens := 0.45
		if ra.Coastal && rb.Coastal {
			mode = "sea"
			tidal = true
			wSens = 0.85
		} else if (a+b)%5 == 0 {
			mode = "river"
			wSens = 0.60
		} else if (a+b)%11 == 0 {
			mode = "relay"
			wSens = 0.25
		}
		routes = append(routes, RouteDef{
			ID:                 fmt.Sprintf("rt_%03d", len(routes)+1),
			FromRegion:         ra.ID,
			ToRegion:           rb.ID,
			Mode:               mode,
			DistanceDays:       distDays,
			Capacity:           math.Round(120 + rng.Float64()*260),
			BaseCostKRM:        math.Round((3.0+distDays*1.6)*10) / 10,
			BaseRisk:           math.Round((0.005+rng.Float64()*0.025)*1000) / 1000,
			WeatherSensitivity: wSens,
			TidalSensitive:     tidal,
			Bidirectional:      true,
		})
	}
	for i := 0; i < numRegions; i++ {
		addRoute(i, (i+1)%numRegions)
	}
	attempts := 0
	for len(routes) < numRoutes && attempts < numRoutes*20 {
		attempts++
		addRoute(rng.IntN(numRegions), rng.IntN(numRegions))
	}

	return &WorldPack{
		World: WorldConfig{
			SchemaVersion: SchemaVersion,
			ID:            id,
			Name:          name,
			Status:        "draft-fixture",
			Description:   "Synthetic fixture using Gemora single currency Kron (KRM), decoupled from placeholder website map.",
			Currency: CurrencyConfig{
				Code:              CanonicalCurrencyCode,
				Name:              "Gemora Kron",
				InitialSupplyKRM:  totalSupply,
				InitialReserveKRM: totalReserves,
				BaseInterestRate:  0.045,
				BaseIDRPerKRM:     DefaultBaseIDRPerKRM,
				FloorIDRPerKRM:    DefaultFloorIDRPerKRM,
			},
			DefaultSeed: seed,
			Calendar:    DefaultCalendar(),
			Tuning:      DefaultTuning(),
		},
		ClimateZones: zones,
		LoreCycles:   DefaultLore(),
		Factions:     factions,
		Commodities:  commodities,
		Regions:      regions,
		Routes:       routes,
	}
}
