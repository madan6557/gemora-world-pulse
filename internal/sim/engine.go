package sim

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"sync"
	"time"

	"morneven.com/gemora-world-pulse/internal/worldpack"
)

type neighbor struct {
	To           int
	DistanceDays float64
	Mode         string
}

// TickResult contains all records generated during a single simulated day (tick) for batch storage.
type TickResult struct {
	Date           GemoraDate
	WeatherRows    []WeatherRecord
	MarketRows     []MarketRecord
	MonetaryRows   []MonetaryRecord
	RouteRows      []RouteRecord
	ResourceRows   []ResourceRecord
	DemographyRows []DemographyRecord
	Events         []WorldEvent
	DeliveredNews  []NewsDelivery
	Deltas         []StateDelta
}

type WeatherRecord struct {
	Tick        int64
	RegionID    string
	Weather     string
	TempC       float64
	Rainfall    float64
	HarvestMult float64
}

type MarketRecord struct {
	Tick        int64
	RegionID    string
	CommodityID string
	PriceKRM    float64
	Stock       float64
	Demand      float64
	Volume      float64
}

type MonetaryRecord struct {
	Tick                  int64
	FactionID             string // "" for global KRM index row
	GlobalCPI             float64
	GlobalPurchasingPower float64
	TotalSupplyKRM        float64
	TotalReserveKRM       float64
	ReserveBackingRatio   float64
	FactionReserveKRM     float64
	FactionLiquidityKRM   float64
	TradeBalanceKRM       float64
	LocalCPI              float64
	PurchasingPower       float64
	SovereignSpread       float64
	IDRPerKRM             float64
	LocalIDRPerKRM        float64
}

type RouteRecord struct {
	Tick       int64
	RouteID    string
	Active     bool
	Status     string
	TravelDays float64
	Load       float64
}

type ResourceRecord struct {
	Tick        int64
	RegionID    string
	CommodityID string
	Remaining   float64
	Capacity    float64
}

type DemographyRecord struct {
	Tick         int64
	RegionID     string
	Population   float64
	NetMigration float64
	Sentiment    float64
	FoodSecurity float64
}

// WorldSnapshot is the immutable API-facing projection of current world state.
type WorldSnapshot struct {
	WorldID               string            `json:"world_id"`
	WorldName             string            `json:"world_name"`
	WorldStatus           string            `json:"world_status"`
	CurrencyCode          string            `json:"currency_code"`
	CurrencyName          string            `json:"currency_name"`
	ReferenceFiat         string            `json:"reference_fiat"`
	BaseIDRPerKRM         float64           `json:"base_idr_per_krm"`
	FloorIDRPerKRM        float64           `json:"floor_idr_per_krm"`
	IDRPerKRM             float64           `json:"idr_per_krm"`
	KRMPerIDR             float64           `json:"krm_per_idr"`
	IDRChangeVsBasePct    float64           `json:"idr_change_vs_base_pct"`
	Seed                  uint64            `json:"seed"`
	Date                  GemoraDate        `json:"date"`
	Slot                  int               `json:"slot"`
	SlotTime              string            `json:"slot_time"`
	IntervalMinutes       int               `json:"interval_minutes"`
	GlobalCPI             float64           `json:"global_cpi"`
	GlobalPurchasingPower float64           `json:"global_purchasing_power"`
	TotalSupplyKRM        float64           `json:"total_supply_krm"`
	TotalReserveKRM       float64           `json:"total_reserve_krm"`
	TotalSupplyIDR        float64           `json:"total_supply_idr"`
	TotalReserveIDR       float64           `json:"total_reserve_idr"`
	ReserveBackingRatio   float64           `json:"reserve_backing_ratio"`
	BaseInterestRate      float64           `json:"base_interest_rate"`
	TotalPopulation       float64           `json:"total_population"`
	AvgSentiment          float64           `json:"avg_sentiment"`
	ActiveRoutes          int               `json:"active_routes"`
	TotalRoutes           int               `json:"total_routes"`
	Regions               []RegionSnapshot  `json:"regions"`
	Factions              []FactionSnapshot `json:"factions"`
	Routes                []RouteSnapshot   `json:"routes"`
	Markets               []MarketSnapshot  `json:"markets"`
	Diplomacy             []DiplomacyPair   `json:"diplomacy"`
	RecentEvents          []WorldEvent      `json:"recent_events"`
	RecentNews            []NewsDelivery    `json:"recent_news"`
}

type RegionSnapshot struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	FactionID     string           `json:"faction_id"`
	ClimateZoneID string           `json:"climate_zone_id"`
	Biome         string           `json:"biome"`
	Coords        worldpack.Coords `json:"coords"`
	Coastal       bool             `json:"coastal"`
	GECTier       string           `json:"gec_tier"`
	DangerLevel   int              `json:"danger_level"`
	CommQuality   float64          `json:"comm_quality"`
	Weather       string           `json:"weather"`
	TempC         float64          `json:"temp_c"`
	Rainfall      float64          `json:"rainfall"`
	Population    float64          `json:"population"`
	Sentiment     float64          `json:"sentiment"`
	FoodSecurity  float64          `json:"food_security"`
	CPI           float64          `json:"cpi"`
}

type FactionSnapshot struct {
	ID                 string  `json:"id"`
	Name               string  `json:"name"`
	ReserveAssetsKRM   float64 `json:"reserve_assets_krm"`
	LiquidityKRM       float64 `json:"liquidity_krm"`
	ReserveRatio       float64 `json:"reserve_ratio"`
	TradeBalanceKRM    float64 `json:"trade_balance_krm"`
	LocalCPI           float64 `json:"local_cpi"`
	PurchasingPower    float64 `json:"purchasing_power"`
	EffectiveIDRPerKRM float64 `json:"effective_idr_per_krm"`
	ReserveAssetsIDR   float64 `json:"reserve_assets_idr"`
	LiquidityIDR       float64 `json:"liquidity_idr"`
	TradeBalanceIDR    float64 `json:"trade_balance_idr"`
	TaxRate            float64 `json:"tax_rate"`
	EffectiveRate      float64 `json:"effective_interest_rate"`
	SovereignSpread    float64 `json:"sovereign_spread"`
	AtWar              bool    `json:"at_war"`
}

type RouteSnapshot struct {
	ID         string  `json:"id"`
	FromRegion string  `json:"from_region"`
	ToRegion   string  `json:"to_region"`
	Mode       string  `json:"mode"`
	Active     bool    `json:"active"`
	Status     string  `json:"status"`
	TravelDays float64 `json:"travel_days"`
	LastLoad   float64 `json:"last_load"`
}

type MarketSnapshot struct {
	RegionID    string  `json:"region_id"`
	CommodityID string  `json:"commodity_id"`
	PriceKRM    float64 `json:"price_krm"`
	PriceIDR    float64 `json:"price_idr"`
	Stock       float64 `json:"stock"`
	Demand      float64 `json:"demand"`
}

type DiplomacyPair struct {
	FactionA string `json:"faction_a"`
	FactionB string `json:"faction_b"`
	Status   string `json:"status"`
}

// Engine holds the full in-memory simulation state using flat SoA slices.
type Engine struct {
	mu       sync.RWMutex
	pack     *worldpack.WorldPack
	seed     uint64
	rng      *rand.Rand
	pcg      *rand.PCG
	packHash string
	life     LivingState
	canon    bool
	tick     int64
	slot     int
	seq      int64

	nRegions     int
	nCommodities int
	nFactions    int
	nRoutes      int

	regionMap    map[string]int
	commodityMap map[string]int
	factionMap   map[string]int

	regionFactionIdx []int
	regionZoneIdx    []int
	regionDepositIdx [][]int
	neighbors        [][]neighbor

	// Layer 1 state
	weather            []WeatherState
	temperatureC       []float64
	rainfall           []float64
	harvestMult        []float64
	deposits           []depositState
	regionDroughtDays  []int
	regionLoreYieldMod []float64

	// Layer 2 state (single currency KRM)
	stock                  []float64
	price                  []float64
	dailyDemand            []float64
	dailyVolume            []float64
	foodSecurity           []float64
	regionCPI              []float64
	routeActive            []bool
	routeStatus            []string
	routeTravelDays        []float64
	routeLoad              []float64
	routeDisruptDays       []int
	globalCPI              float64
	globalPurchasingPower  float64
	totalSupplyKRM         float64
	totalReserveKRM        float64
	reserveBackingRatio    float64
	factionReserveKRM      []float64
	factionLiquidityKRM    []float64
	factionTradeBalanceKRM []float64
	factionCPI             []float64
	factionPurchasingPower []float64
	factionSpread          []float64
	intradayBasis          float64
	slotTradeUnits         float64
	slotTradeFlow          float64
	slotFactionFlow        []float64

	// Layer 3 state
	population   []float64
	laborRatio   []float64
	netMigration []float64
	sentiment    []float64
	diplomacy    []string

	// Layer 4 state
	shockCooldown map[string]int
	pendingNews   []NewsDelivery
	deliveredNews []NewsDelivery
	recentEvents  []WorldEvent
	lastKnownTick []int64

	// Per-tick output buffers
	tickEvents []WorldEvent
	tickNews   []NewsDelivery
	tickDeltas []StateDelta
}

// NewEngine initializes a deterministic simulation engine from a validated WorldPack and seed.
func NewEngine(pack *worldpack.WorldPack, seed uint64) (*Engine, error) {
	if err := worldpack.Validate(pack); err != nil {
		return nil, err
	}
	if seed == 0 {
		seed = pack.World.DefaultSeed
	}
	source := rand.NewPCG(seed, seed^0x517cc1b727220a95)
	raw, err := json.Marshal(pack)
	if err != nil {
		return nil, err
	}
	e := &Engine{
		packHash: fmt.Sprintf("%x", sha256.Sum256(raw)), pcg: source, canon: pack.World.ID == worldpack.CanonID,
		pack:          pack,
		seed:          seed,
		rng:           rand.New(source),
		nRegions:      len(pack.Regions),
		nCommodities:  len(pack.Commodities),
		nFactions:     len(pack.Factions),
		nRoutes:       len(pack.Routes),
		regionMap:     make(map[string]int, len(pack.Regions)),
		commodityMap:  make(map[string]int, len(pack.Commodities)),
		factionMap:    make(map[string]int, len(pack.Factions)),
		shockCooldown: make(map[string]int),
	}

	zoneMap := make(map[string]int, len(pack.ClimateZones))
	for i, z := range pack.ClimateZones {
		zoneMap[z.ID] = i
	}
	for i, f := range pack.Factions {
		e.factionMap[f.ID] = i
	}
	for i, c := range pack.Commodities {
		e.commodityMap[c.ID] = i
	}
	for i, r := range pack.Regions {
		e.regionMap[r.ID] = i
	}

	nR, nC, nF, nRt := e.nRegions, e.nCommodities, e.nFactions, e.nRoutes
	e.regionFactionIdx = make([]int, nR)
	e.regionZoneIdx = make([]int, nR)
	e.neighbors = make([][]neighbor, nR)
	e.weather = make([]WeatherState, nR)
	e.temperatureC = make([]float64, nR)
	e.rainfall = make([]float64, nR)
	e.harvestMult = make([]float64, nR)
	e.regionDroughtDays = make([]int, nR)
	e.regionLoreYieldMod = make([]float64, nR)
	e.foodSecurity = make([]float64, nR)
	e.regionCPI = make([]float64, nR)
	e.population = make([]float64, nR)
	e.laborRatio = make([]float64, nR)
	e.netMigration = make([]float64, nR)
	e.sentiment = make([]float64, nR)
	e.lastKnownTick = make([]int64, nR*nR)

	e.stock = make([]float64, nR*nC)
	e.price = make([]float64, nR*nC)
	e.dailyDemand = make([]float64, nR*nC)
	e.dailyVolume = make([]float64, nR*nC)

	e.routeActive = make([]bool, nRt)
	e.routeStatus = make([]string, nRt)
	e.routeTravelDays = make([]float64, nRt)
	e.routeLoad = make([]float64, nRt)
	e.routeDisruptDays = make([]int, nRt)

	e.factionReserveKRM = make([]float64, nF)
	e.factionLiquidityKRM = make([]float64, nF)
	e.factionTradeBalanceKRM = make([]float64, nF)
	e.factionCPI = make([]float64, nF)
	e.factionPurchasingPower = make([]float64, nF)
	e.factionSpread = make([]float64, nF)
	e.slotFactionFlow = make([]float64, nF)
	e.diplomacy = make([]string, nF*nF)

	e.deposits, e.regionDepositIdx = initDeposits(pack, e.regionMap, e.commodityMap)

	for r, def := range pack.Regions {
		e.regionFactionIdx[r] = e.factionMap[def.FactionID]
		e.regionZoneIdx[r] = zoneMap[def.ClimateZoneID]
		e.population[r] = def.BasePopulation
		e.laborRatio[r] = 1.0
		e.sentiment[r] = def.InitialSentiment
		e.foodSecurity[r] = 1.0
		e.regionCPI[r] = 100.0
		e.harvestMult[r] = 1.0
		gec := pack.LoreCycles.GECMultipliers[def.GECTier]
		if gec.LoreYieldMod <= 0 {
			gec.LoreYieldMod = 1.0
		}
		e.regionLoreYieldMod[r] = gec.LoreYieldMod

		base := r * nC
		for c, cmd := range pack.Commodities {
			dem := math.Max(1.0, (def.BasePopulation/1000.0)*cmd.DemandPerCap)
			e.stock[base+c] = dem * 14.0
			e.dailyDemand[base+c] = dem
			e.price[base+c] = cmd.BasePriceKRM
		}
	}

	e.globalCPI = 100.0
	e.globalPurchasingPower = 1.0
	var sumSup, sumRes float64
	for f, fd := range pack.Factions {
		e.factionReserveKRM[f] = fd.ReserveAssetsKRM
		e.factionLiquidityKRM[f] = fd.LiquidityKRM
		e.factionCPI[f] = 100.0
		e.factionPurchasingPower[f] = 1.0
		e.factionSpread[f] = fd.InterestSpread
		sumSup += fd.LiquidityKRM
		sumRes += fd.ReserveAssetsKRM
		for o := 0; o < nF; o++ {
			e.diplomacy[f*nF+o] = "peace"
		}
	}
	e.totalSupplyKRM = sumSup
	e.totalReserveKRM = sumRes
	if sumSup > 0 {
		e.reserveBackingRatio = sumRes / sumSup
	}
	for _, fd := range pack.Factions {
		a := e.factionMap[fd.ID]
		for _, edge := range fd.DiplomacyInitial {
			b := e.factionMap[edge.TargetFactionID]
			e.diplomacy[a*nF+b] = edge.Status
			e.diplomacy[b*nF+a] = edge.Status
		}
	}

	for i, rt := range pack.Routes {
		a := e.regionMap[rt.FromRegion]
		b := e.regionMap[rt.ToRegion]
		e.routeActive[i] = true
		e.routeStatus[i] = "open"
		e.routeTravelDays[i] = rt.DistanceDays
		e.neighbors[a] = append(e.neighbors[a], neighbor{To: b, DistanceDays: rt.DistanceDays, Mode: rt.Mode})
		if rt.Bidirectional {
			e.neighbors[b] = append(e.neighbors[b], neighbor{To: a, DistanceDays: rt.DistanceDays, Mode: rt.Mode})
		}
	}
	if e.canon {
		e.tick = WarTick
		e.life = LivingState{Closures: make(map[string]string), Shortages: make(map[string]string), Proposals: map[string]Proposal{}}
	}
	return e, nil
}

// StepDay advances the simulation by exactly 1 Gemora day.
func (e *Engine) StepDay() TickResult {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.tickEvents = e.tickEvents[:0]
	e.tickNews = e.tickNews[:0]
	e.tickDeltas = e.tickDeltas[:0]

	date := ComputeDate(e.tick, e.pack.World.Calendar, e.pack.LoreCycles)
	if e.canon {
		e.receiveCargo()
	}
	e.stepLayer1(date)
	if e.canon {
		e.seasonalLife(date)
	}
	e.stepLayer2(date)
	e.stepLayer3(date)
	if e.canon {
		e.reportChanges(date)
	}
	e.stepLayer4(date)

	res := e.collectTickResult(date)
	e.tick++
	return res
}

// StepDays advances the simulation N days and returns the final tick result.
func (e *Engine) StepDays(days int) []TickResult {
	results := make([]TickResult, 0, days)
	for i := 0; i < days; i++ {
		results = append(results, e.StepDay())
	}
	return results
}

func (e *Engine) collectTickResult(date GemoraDate) TickResult {
	res := TickResult{
		Date:          date,
		WeatherRows:   make([]WeatherRecord, e.nRegions),
		MarketRows:    make([]MarketRecord, 0, e.nRegions*e.nCommodities),
		MonetaryRows:  make([]MonetaryRecord, 0, e.nFactions+1),
		RouteRows:     make([]RouteRecord, e.nRoutes),
		Events:        append([]WorldEvent(nil), e.tickEvents...),
		DeliveredNews: append([]NewsDelivery(nil), e.tickNews...),
		Deltas:        append([]StateDelta(nil), e.tickDeltas...),
	}
	for r := 0; r < e.nRegions; r++ {
		rid := e.pack.Regions[r].ID
		res.WeatherRows[r] = WeatherRecord{
			Tick: date.Tick, RegionID: rid, Weather: e.weatherLabel(r),
			TempC: round2(e.temperatureC[r]), Rainfall: round2(e.rainfall[r]), HarvestMult: round2(e.harvestMult[r]),
		}
		base := r * e.nCommodities
		for c := 0; c < e.nCommodities; c++ {
			res.MarketRows = append(res.MarketRows, MarketRecord{
				Tick: date.Tick, RegionID: rid, CommodityID: e.pack.Commodities[c].ID,
				PriceKRM: round2(e.price[base+c]), Stock: round2(e.stock[base+c]),
				Demand: round2(e.dailyDemand[base+c]), Volume: round2(e.dailyVolume[base+c]),
			})
		}
	}
	globalPP := round4(e.livePP())
	globalIDR := e.idrPerKRMForPP(globalPP)
	res.MonetaryRows = append(res.MonetaryRows, MonetaryRecord{
		Tick: date.Tick, FactionID: "",
		GlobalCPI: round2(e.globalCPI), GlobalPurchasingPower: globalPP,
		TotalSupplyKRM: round2(e.totalSupplyKRM), TotalReserveKRM: round2(e.totalReserveKRM),
		ReserveBackingRatio: round4(e.reserveBackingRatio),
		IDRPerKRM:           globalIDR,
		LocalIDRPerKRM:      globalIDR,
	})
	for f := 0; f < e.nFactions; f++ {
		localPP := round4(e.factionPurchasingPower[f])
		res.MonetaryRows = append(res.MonetaryRows, MonetaryRecord{
			Tick: date.Tick, FactionID: e.pack.Factions[f].ID,
			GlobalCPI: round2(e.globalCPI), GlobalPurchasingPower: globalPP,
			TotalSupplyKRM: round2(e.totalSupplyKRM), TotalReserveKRM: round2(e.totalReserveKRM),
			ReserveBackingRatio: round4(e.reserveBackingRatio),
			FactionReserveKRM:   round2(e.factionReserveKRM[f]),
			FactionLiquidityKRM: round2(e.factionLiquidityKRM[f]),
			TradeBalanceKRM:     round2(e.factionTradeBalanceKRM[f]),
			LocalCPI:            round2(e.factionCPI[f]),
			PurchasingPower:     localPP,
			SovereignSpread:     round4(e.factionSpread[f]),
			IDRPerKRM:           globalIDR,
			LocalIDRPerKRM:      e.idrPerKRMForPP(localPP),
		})
	}
	for i, rt := range e.pack.Routes {
		res.RouteRows[i] = RouteRecord{
			Tick: date.Tick, RouteID: rt.ID, Active: e.routeActive[i],
			Status: e.routeStatus[i], TravelDays: round2(e.routeTravelDays[i]), Load: round2(e.routeLoad[i]),
		}
	}
	if date.IsWeekEnd {
		res.ResourceRows = make([]ResourceRecord, len(e.deposits))
		for i, dep := range e.deposits {
			res.ResourceRows[i] = ResourceRecord{
				Tick: date.Tick, RegionID: e.pack.Regions[dep.RegionIdx].ID,
				CommodityID: e.pack.Commodities[dep.CommodityIdx].ID,
				Remaining:   round2(dep.Remaining), Capacity: round2(dep.Capacity),
			}
		}
	}
	if date.IsMonthEnd {
		res.DemographyRows = make([]DemographyRecord, e.nRegions)
		for r := 0; r < e.nRegions; r++ {
			res.DemographyRows[r] = DemographyRecord{
				Tick: date.Tick, RegionID: e.pack.Regions[r].ID,
				Population: math.Round(e.population[r]), NetMigration: math.Round(e.netMigration[r]),
				Sentiment: round2(e.sentiment[r]), FoodSecurity: round3(e.foodSecurity[r]),
			}
		}
	}
	return res
}

// Snapshot returns a thread-safe, immutable view of the current world state.
func (e *Engine) Snapshot() WorldSnapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()

	date := ComputeDate(max(0, e.tick-1), e.pack.World.Calendar, e.pack.LoreCycles)
	if e.tick == 0 {
		date = ComputeDate(0, e.pack.World.Calendar, e.pack.LoreCycles)
	}
	baseIDR := e.pack.World.Currency.EffectiveBaseIDRPerKRM()
	floorIDR := e.pack.World.Currency.EffectiveFloorIDRPerKRM()
	globalPP := round4(e.livePP())
	globalIDR := e.idrPerKRMForPP(globalPP)
	snap := WorldSnapshot{
		WorldID: e.pack.World.ID, WorldName: e.pack.World.Name, WorldStatus: e.pack.World.Status,
		CurrencyCode: e.pack.World.Currency.Code, CurrencyName: e.pack.World.Currency.Name,
		ReferenceFiat:      worldpack.CanonicalReferenceFiat,
		BaseIDRPerKRM:      round2(baseIDR),
		FloorIDRPerKRM:     round2(floorIDR),
		IDRPerKRM:          globalIDR,
		KRMPerIDR:          round6(1.0 / globalIDR),
		IDRChangeVsBasePct: round2((globalIDR/baseIDR - 1.0) * 100.0),
		Seed:               e.seed, Date: date,
		Slot: e.slot, SlotTime: SlotTimeString(e.slot), IntervalMinutes: int(SlotLength / time.Minute),
		GlobalCPI: round2(e.globalCPI), GlobalPurchasingPower: globalPP,
		TotalSupplyKRM: round2(e.totalSupplyKRM), TotalReserveKRM: round2(e.totalReserveKRM),
		TotalSupplyIDR:      round2(e.totalSupplyKRM * globalIDR),
		TotalReserveIDR:     round2(e.totalReserveKRM * globalIDR),
		ReserveBackingRatio: round4(e.reserveBackingRatio),
		BaseInterestRate:    e.pack.World.Currency.BaseInterestRate,
		TotalRoutes:         e.nRoutes,
		Regions:             make([]RegionSnapshot, e.nRegions),
		Factions:            make([]FactionSnapshot, e.nFactions),
		Routes:              make([]RouteSnapshot, e.nRoutes),
		Markets:             make([]MarketSnapshot, 0, e.nRegions*e.nCommodities),
	}

	var sumPop, sumSent float64
	for r, reg := range e.pack.Regions {
		sumPop += e.population[r]
		sumSent += e.sentiment[r]
		snap.Regions[r] = RegionSnapshot{
			ID: reg.ID, Name: reg.Name, FactionID: reg.FactionID, ClimateZoneID: reg.ClimateZoneID,
			Biome: reg.Biome, Coords: reg.Coords, Coastal: reg.Coastal, GECTier: reg.GECTier,
			DangerLevel: reg.DangerLevel, CommQuality: reg.CommQuality,
			Weather: e.weatherLabel(r), TempC: round2(e.temperatureC[r]), Rainfall: round2(e.rainfall[r]),
			Population: math.Round(e.population[r]), Sentiment: round2(e.sentiment[r]),
			FoodSecurity: round3(e.foodSecurity[r]), CPI: round2(e.regionCPI[r]),
		}
		base := r * e.nCommodities
		for c, cmd := range e.pack.Commodities {
			priceKRM := round2(e.price[base+c])
			snap.Markets = append(snap.Markets, MarketSnapshot{
				RegionID: reg.ID, CommodityID: cmd.ID,
				PriceKRM: priceKRM, PriceIDR: round2(priceKRM * globalIDR),
				Stock: round2(e.stock[base+c]), Demand: round2(e.dailyDemand[base+c]),
			})
		}
	}
	snap.TotalPopulation = math.Round(sumPop)
	if e.nRegions > 0 {
		snap.AvgSentiment = round2(sumSent / float64(e.nRegions))
	}

	for f, fd := range e.pack.Factions {
		localPP := round4(e.factionPurchasingPower[f])
		localIDR := e.idrPerKRMForPP(localPP)
		snap.Factions[f] = FactionSnapshot{
			ID: fd.ID, Name: fd.Name,
			ReserveAssetsKRM:   round2(e.factionReserveKRM[f]),
			LiquidityKRM:       round2(e.factionLiquidityKRM[f]),
			ReserveRatio:       round4(e.factionReserveRatio(f)),
			TradeBalanceKRM:    round2(e.factionTradeBalanceKRM[f]),
			LocalCPI:           round2(e.factionCPI[f]),
			PurchasingPower:    localPP,
			EffectiveIDRPerKRM: localIDR,
			ReserveAssetsIDR:   round2(e.factionReserveKRM[f] * localIDR),
			LiquidityIDR:       round2(e.factionLiquidityKRM[f] * localIDR),
			TradeBalanceIDR:    round2(e.factionTradeBalanceKRM[f] * localIDR),
			TaxRate:            fd.TaxRate,
			EffectiveRate:      round4(e.pack.World.Currency.BaseInterestRate + e.factionSpread[f]),
			SovereignSpread:    round4(e.factionSpread[f]),
			AtWar:              e.factionAtWar(f),
		}
		for o := f + 1; o < e.nFactions; o++ {
			snap.Diplomacy = append(snap.Diplomacy, DiplomacyPair{
				FactionA: fd.ID, FactionB: e.pack.Factions[o].ID, Status: e.diplomacy[f*e.nFactions+o],
			})
		}
	}
	for i, rt := range e.pack.Routes {
		if e.routeActive[i] {
			snap.ActiveRoutes++
		}
		snap.Routes[i] = RouteSnapshot{
			ID: rt.ID, FromRegion: rt.FromRegion, ToRegion: rt.ToRegion, Mode: rt.Mode,
			Active: e.routeActive[i], Status: e.routeStatus[i],
			TravelDays: round2(e.routeTravelDays[i]), LastLoad: round2(e.routeLoad[i]),
		}
	}
	evStart := max(0, len(e.recentEvents)-50)
	snap.RecentEvents = append([]WorldEvent(nil), e.recentEvents[evStart:]...)
	newsStart := max(0, len(e.deliveredNews)-50)
	snap.RecentNews = append([]NewsDelivery(nil), e.deliveredNews[newsStart:]...)
	return snap
}

// StateHash returns a deterministic SHA-256 fingerprint of core state (used by determinism tests).
func (e *Engine) StateHash() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	b, _ := json.Marshal(e.buildCheckpointPayload())
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Tick returns the next tick index to execute.
func (e *Engine) Tick() int64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.tick
}

// Slot returns the current completed 30-minute slot (0..51) for the displayed day.
func (e *Engine) Slot() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.slot
}

func (e *Engine) livePP() float64 {
	return clamp(e.globalPurchasingPower*(1.0+e.intradayBasis), 0.10, 4.0)
}

// TriggerShock acquires the engine lock, applies a shock, and returns newly emitted events.
func (e *Engine) TriggerShock(req ShockRequest) ([]WorldEvent, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tickEvents = e.tickEvents[:0]
	if e.canon {
		e.tick--
		defer func() { e.tick++ }()
	}
	if err := e.InjectShock(req); err != nil {
		return nil, err
	}
	return append([]WorldEvent(nil), e.tickEvents...), nil
}

// UpdateDiplomacy acquires the engine lock and updates bilateral faction diplomacy.
func (e *Engine) UpdateDiplomacy(facA, facB, status, causeID string) ([]WorldEvent, []StateDelta, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tickEvents = e.tickEvents[:0]
	e.tickDeltas = e.tickDeltas[:0]
	if err := e.SetDiplomacy(facA, facB, status, causeID); err != nil {
		return nil, nil, err
	}
	return append([]WorldEvent(nil), e.tickEvents...), append([]StateDelta(nil), e.tickDeltas...), nil
}

// SetRegionSentimentForTest adjusts a region's sentiment under lock (used by scenario tests).
func (e *Engine) SetRegionSentimentForTest(regionID string, val float64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	idx, ok := e.regionMap[regionID]
	if !ok {
		return false
	}
	e.sentiment[idx] = clamp(val, 0, 100)
	return true
}

// DepositRemaining returns the remaining reserve for a region+commodity deposit.
func (e *Engine) DepositRemaining(regionID, commodityID string) (float64, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	rIdx, okR := e.regionMap[regionID]
	cIdx, okC := e.commodityMap[commodityID]
	if !okR || !okC {
		return 0, false
	}
	for _, depIdx := range e.regionDepositIdx[rIdx] {
		if e.deposits[depIdx].CommodityIdx == cIdx {
			return e.deposits[depIdx].Remaining, true
		}
	}
	return 0, false
}

// Pack returns the loaded WorldPack.
func (e *Engine) Pack() *worldpack.WorldPack { return e.pack }

type checkpointPayload struct {
	Version                int
	PackHash               string
	RandomState            []byte
	Life                   LivingState
	RouteLoad              []float64
	Recent                 []WorldEvent
	Delivered              []NewsDelivery
	Tick                   int64          `json:"tick"`
	Slot                   int            `json:"slot,omitempty"`
	IntradayBasis          float64        `json:"intraday_basis,omitempty"`
	Seed                   uint64         `json:"seed"`
	Seq                    int64          `json:"seq"`
	Weather                []WeatherState `json:"weather"`
	TempC                  []float64      `json:"temp_c"`
	Rainfall               []float64      `json:"rainfall"`
	HarvestMult            []float64      `json:"harvest_mult"`
	Deposits               []depositState `json:"deposits"`
	RegionDroughtDays      []int          `json:"region_drought_days"`
	RegionLoreYieldMod     []float64      `json:"region_lore_yield_mod"`
	Stock                  []float64      `json:"stock"`
	Price                  []float64      `json:"price"`
	DailyDemand            []float64      `json:"daily_demand"`
	FoodSecurity           []float64      `json:"food_security"`
	RegionCPI              []float64      `json:"region_cpi"`
	RouteActive            []bool         `json:"route_active"`
	RouteStatus            []string       `json:"route_status"`
	RouteTravelDays        []float64      `json:"route_travel_days"`
	RouteDisruptDays       []int          `json:"route_disrupt_days"`
	GlobalCPI              float64        `json:"global_cpi"`
	GlobalPurchasingPower  float64        `json:"global_purchasing_power"`
	TotalSupplyKRM         float64        `json:"total_supply_krm"`
	TotalReserveKRM        float64        `json:"total_reserve_krm"`
	ReserveBackingRatio    float64        `json:"reserve_backing_ratio"`
	FactionReserveKRM      []float64      `json:"faction_reserve_krm"`
	FactionLiquidityKRM    []float64      `json:"faction_liquidity_krm"`
	FactionTradeBalanceKRM []float64      `json:"faction_trade_balance_krm"`
	FactionCPI             []float64      `json:"faction_cpi"`
	FactionPurchasingPower []float64      `json:"faction_purchasing_power"`
	FactionSpread          []float64      `json:"faction_spread"`
	Population             []float64      `json:"population"`
	LaborRatio             []float64      `json:"labor_ratio"`
	Sentiment              []float64      `json:"sentiment"`
	Diplomacy              []string       `json:"diplomacy"`
	ShockCooldown          map[string]int `json:"shock_cooldown"`
	PendingNews            []NewsDelivery `json:"pending_news"`
	LastKnownTick          []int64        `json:"last_known_tick"`
}

func (e *Engine) buildCheckpointPayload() checkpointPayload {
	state, _ := e.pcg.MarshalBinary()
	ver := 2
	if e.slot != 0 || e.intradayBasis != 0 {
		ver = 3
	}
	return checkpointPayload{
		Version: ver, PackHash: e.packHash, RandomState: state, Life: e.life, RouteLoad: e.routeLoad,
		Recent: e.recentEvents[max(0, len(e.recentEvents)-50):], Delivered: e.deliveredNews[max(0, len(e.deliveredNews)-50):],
		Tick: e.tick, Slot: e.slot, IntradayBasis: e.intradayBasis, Seed: e.seed, Seq: e.seq,
		Weather: e.weather, TempC: e.temperatureC, Rainfall: e.rainfall, HarvestMult: e.harvestMult,
		Deposits: e.deposits, RegionDroughtDays: e.regionDroughtDays, RegionLoreYieldMod: e.regionLoreYieldMod,
		Stock: e.stock, Price: e.price, DailyDemand: e.dailyDemand, FoodSecurity: e.foodSecurity, RegionCPI: e.regionCPI,
		RouteActive: e.routeActive, RouteStatus: e.routeStatus, RouteTravelDays: e.routeTravelDays, RouteDisruptDays: e.routeDisruptDays,
		GlobalCPI: e.globalCPI, GlobalPurchasingPower: e.globalPurchasingPower,
		TotalSupplyKRM: e.totalSupplyKRM, TotalReserveKRM: e.totalReserveKRM, ReserveBackingRatio: e.reserveBackingRatio,
		FactionReserveKRM: e.factionReserveKRM, FactionLiquidityKRM: e.factionLiquidityKRM,
		FactionTradeBalanceKRM: e.factionTradeBalanceKRM, FactionCPI: e.factionCPI,
		FactionPurchasingPower: e.factionPurchasingPower, FactionSpread: e.factionSpread,
		Population: e.population, LaborRatio: e.laborRatio, Sentiment: e.sentiment, Diplomacy: e.diplomacy,
		ShockCooldown: e.shockCooldown, PendingNews: e.pendingNews, LastKnownTick: e.lastKnownTick,
	}
}

// SaveCheckpoint encodes full simulation state into gzipped JSON.
func (e *Engine) SaveCheckpoint() ([]byte, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(gw).Encode(e.buildCheckpointPayload()); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// LoadCheckpoint restores state from a gzipped JSON checkpoint produced by SaveCheckpoint.
func (e *Engine) LoadCheckpoint(data []byte) error {
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gr.Close()
	raw, err := io.ReadAll(gr)
	if err != nil {
		return err
	}
	var cp checkpointPayload
	if err := json.Unmarshal(raw, &cp); err != nil {
		return err
	}
	if (cp.Version != 2 && cp.Version != 3) || cp.PackHash != e.packHash {
		return fmt.Errorf("incompatible checkpoint version or world content; restore the corresponding pack or rebuild from archive")
	}
	if cp.Slot < 0 || cp.Slot >= IntervalsPerDay {
		return fmt.Errorf("checkpoint slot out of range: %d", cp.Slot)
	}
	source := new(rand.PCG)
	if err := source.UnmarshalBinary(cp.RandomState); err != nil {
		return err
	}
	if cp.Tick < 0 || len(cp.RouteLoad) != e.nRoutes || len(cp.Weather) != e.nRegions || len(cp.Deposits) != len(e.deposits) || len(cp.FactionCPI) != e.nFactions || len(cp.Diplomacy) != e.nFactions*e.nFactions || len(cp.LastKnownTick) != e.nRegions*e.nRegions || len(cp.Population) != e.nRegions || len(cp.Stock) != e.nRegions*e.nCommodities {
		return fmt.Errorf("checkpoint dimensions mismatch world pack")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tick, e.slot, e.intradayBasis, e.seed, e.seq = cp.Tick, cp.Slot, cp.IntradayBasis, cp.Seed, cp.Seq
	e.slotTradeUnits = 0
	e.slotTradeFlow = 0
	e.slotFactionFlow = make([]float64, e.nFactions)
	e.weather, e.temperatureC, e.rainfall, e.harvestMult = cp.Weather, cp.TempC, cp.Rainfall, cp.HarvestMult
	e.deposits, e.regionDroughtDays, e.regionLoreYieldMod = cp.Deposits, cp.RegionDroughtDays, cp.RegionLoreYieldMod
	e.stock, e.price, e.dailyDemand, e.foodSecurity, e.regionCPI = cp.Stock, cp.Price, cp.DailyDemand, cp.FoodSecurity, cp.RegionCPI
	e.routeActive, e.routeStatus, e.routeTravelDays, e.routeDisruptDays = cp.RouteActive, cp.RouteStatus, cp.RouteTravelDays, cp.RouteDisruptDays
	e.globalCPI, e.globalPurchasingPower = cp.GlobalCPI, cp.GlobalPurchasingPower
	e.totalSupplyKRM, e.totalReserveKRM, e.reserveBackingRatio = cp.TotalSupplyKRM, cp.TotalReserveKRM, cp.ReserveBackingRatio
	e.factionReserveKRM, e.factionLiquidityKRM = cp.FactionReserveKRM, cp.FactionLiquidityKRM
	e.factionTradeBalanceKRM, e.factionCPI = cp.FactionTradeBalanceKRM, cp.FactionCPI
	e.factionPurchasingPower, e.factionSpread = cp.FactionPurchasingPower, cp.FactionSpread
	e.population, e.laborRatio, e.sentiment, e.diplomacy = cp.Population, cp.LaborRatio, cp.Sentiment, cp.Diplomacy
	if cp.ShockCooldown != nil {
		e.shockCooldown = cp.ShockCooldown
	}
	e.pendingNews = cp.PendingNews
	e.lastKnownTick = cp.LastKnownTick
	e.pcg = source
	e.rng = rand.New(source)
	e.life = cp.Life
	if cp.Version == 3 || len(e.life.Cargo) > 1000 {
		e.coalesceCargo()
	}
	e.routeLoad = cp.RouteLoad
	e.recentEvents = cp.Recent
	e.deliveredNews = cp.Delivered
	return nil
}

func (e *Engine) emitEvent(kind, scope, target, causeID, msg, severity string, metrics map[string]float64) WorldEvent {
	e.seq++
	date := ComputeDate(e.tick, e.pack.World.Calendar, e.pack.LoreCycles)
	ev := WorldEvent{
		ID:           fmt.Sprintf("ev-%d-%d", e.tick, e.seq),
		Tick:         e.tick,
		Date:         date.Formatted,
		Kind:         kind,
		Scope:        scope,
		Target:       target,
		CauseEventID: causeID,
		Severity:     severity,
		Message:      msg,
		Metrics:      metrics,
	}
	e.tickEvents = append(e.tickEvents, ev)
	e.recentEvents = append(e.recentEvents, ev)
	if len(e.recentEvents) > 500 {
		e.recentEvents = e.recentEvents[len(e.recentEvents)-500:]
	}
	return ev
}

func (e *Engine) recordDelta(entityType, entityID, field, value string) {
	e.tickDeltas = append(e.tickDeltas, StateDelta{
		EntityType: entityType, EntityID: entityID, Field: field, Value: value, FromTick: e.tick,
	})
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (e *Engine) idrPerKRMForPP(pp float64) float64 {
	base := e.pack.World.Currency.EffectiveBaseIDRPerKRM()
	floor := e.pack.World.Currency.EffectiveFloorIDRPerKRM()
	if math.IsNaN(pp) || math.IsInf(pp, 0) || pp <= 0 {
		return round2(base)
	}
	return math.Max(floor, round2(base*pp))
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
func round6(v float64) float64 { return math.Round(v*1000000) / 1000000 }
