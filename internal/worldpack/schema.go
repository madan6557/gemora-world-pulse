package worldpack

const CanonID = "gemora-yar"

// SchemaVersion is the supported declarative World Pack schema version.
const SchemaVersion = 1

// Canonical single currency code for Gemora.
const CanonicalCurrencyCode = "KRM"

// Canonical external Earth reference fiat aligned with KRON app baseline.
const (
	CanonicalReferenceFiat  = "IDR"
	DefaultBaseIDRPerKRM    = 1200.0
	DefaultFloorIDRPerKRM   = 100.0
)

// Valid GEC (Gemora Entropy Classification) tiers from canonical lore.
var ValidGECTiers = map[string]bool{
	"Amorphous":   true,
	"Crystalline": true,
	"Metamorphic": true,
	"Catalyst":    true,
	"Singularity": true,
	"Zero-State":  true,
}

// Valid weather keys used by the climate Markov engine.
var ValidWeatherStates = []string{
	"Clear",
	"Rain",
	"HeavyRain",
	"Drought",
	"Storm",
	"GemosphereSurge",
}

// Valid trade route modes.
var ValidRouteModes = map[string]bool{
	"land":  true,
	"river": true,
	"sea":   true,
	"relay": true,
}

// Valid commodity categories.
var ValidCommodityCategories = map[string]bool{
	"food":       true,
	"energy":     true,
	"metal":      true,
	"industrial": true,
	"timber":     true,
	"lore":       true,
}

// Valid diplomacy statuses.
var ValidDiplomacyStates = map[string]bool{
	"peace":      true,
	"trade_pact": true,
	"tension":    true,
	"embargo":    true,
	"war":        true,
}

// WorldPack is the complete, self-contained data bundle defining a Gemora world.
// Engine code stays strictly decoupled from map coordinates, biomes, and lore tuning.
type WorldPack struct {
	World        WorldConfig    `json:"world"`
	ClimateZones []ClimateZone  `json:"climate_zones"`
	LoreCycles   LoreConfig     `json:"lore_cycles"`
	Factions     []FactionDef   `json:"factions"`
	Commodities  []CommodityDef `json:"commodities"`
	Regions      []RegionDef    `json:"regions"`
	Routes       []RouteDef     `json:"routes"`
}

// CurrencyConfig defines Gemora's canonical single currency: Kron (KRM),
// plus the optional external Earth reference valuation in Indonesian Rupiah (IDR).
type CurrencyConfig struct {
	Code              string  `yaml:"code" json:"code"` // Canonical: "KRM"
	Name              string  `yaml:"name" json:"name"` // Canonical: "Gemora Kron"
	InitialSupplyKRM  float64 `yaml:"initial_supply_krm" json:"initial_supply_krm"`
	InitialReserveKRM float64 `yaml:"initial_reserve_krm" json:"initial_reserve_krm"`
	BaseInterestRate  float64 `yaml:"base_interest_rate" json:"base_interest_rate"`
	BaseIDRPerKRM     float64 `yaml:"base_idr_per_krm,omitempty" json:"base_idr_per_krm,omitempty"`
	FloorIDRPerKRM    float64 `yaml:"floor_idr_per_krm,omitempty" json:"floor_idr_per_krm,omitempty"`
}

// EffectiveBaseIDRPerKRM returns the configured equilibrium IDR per 1 KRM (CPI=100), defaulting to Rp 1.200.
func (c CurrencyConfig) EffectiveBaseIDRPerKRM() float64 {
	if c.BaseIDRPerKRM > 0 {
		return c.BaseIDRPerKRM
	}
	return DefaultBaseIDRPerKRM
}

// EffectiveFloorIDRPerKRM returns the configured minimum IDR per 1 KRM floor, defaulting to Rp 100.
func (c CurrencyConfig) EffectiveFloorIDRPerKRM() float64 {
	if c.FloorIDRPerKRM > 0 {
		return c.FloorIDRPerKRM
	}
	return DefaultFloorIDRPerKRM
}

// WorldConfig corresponds to world.yaml.
type WorldConfig struct {
	SchemaVersion int            `yaml:"schema_version" json:"schema_version"`
	ID            string         `yaml:"id" json:"id"`
	Name          string         `yaml:"name" json:"name"`
	Status        string         `yaml:"status" json:"status"` // e.g. "draft-fixture" or "canon"
	Description   string         `yaml:"description" json:"description"`
	Currency      CurrencyConfig `yaml:"currency" json:"currency"`
	DefaultSeed   uint64         `yaml:"default_seed" json:"default_seed"`
	Calendar      CalendarConfig `yaml:"calendar" json:"calendar"`
	Tuning        TuningConfig   `yaml:"tuning" json:"tuning"`
}

// CalendarConfig defines Gemora's 28/13 astronomical calendar.
type CalendarConfig struct {
	Hours           int      `yaml:"hours_per_day,omitempty" json:"hours_per_day,omitempty"`
	Days            []string `yaml:"day_names,omitempty" json:"day_names,omitempty"`
	Epoch           int      `yaml:"earth_epoch,omitempty" json:"earth_epoch,omitempty"`
	MonthsPerYear   int      `yaml:"months_per_year" json:"months_per_year"`
	DaysPerMonth    int      `yaml:"days_per_month" json:"days_per_month"`
	FestivalDays    int      `yaml:"festival_days" json:"festival_days"`
	LeapEveryYears  int      `yaml:"leap_every_years" json:"leap_every_years"`
	StartYear       int      `yaml:"start_year" json:"start_year"`
	MonthNames      []string `yaml:"month_names" json:"month_names"`
	SeasonByMonth   []string `yaml:"season_by_month" json:"season_by_month"`
	FestivalDayName string   `yaml:"festival_day_name" json:"festival_day_name"`
}

// TuningConfig holds numerical stability and feedback-loop coefficients.
type TuningConfig struct {
	PriceDamping         float64 `yaml:"price_damping" json:"price_damping"`
	MaxDailyPriceMovePct float64 `yaml:"max_daily_price_move_pct" json:"max_daily_price_move_pct"`
	MinPriceRatio        float64 `yaml:"min_price_ratio" json:"min_price_ratio"`
	MaxPriceRatio        float64 `yaml:"max_price_ratio" json:"max_price_ratio"`
	TradeArbitrageRate   float64 `yaml:"trade_arbitrage_rate" json:"trade_arbitrage_rate"`
	MonetaryDamping      float64 `yaml:"monetary_damping" json:"monetary_damping"`
	BaseBirthRateMonthly float64 `yaml:"base_birth_rate_monthly" json:"base_birth_rate_monthly"`
	BaseDeathRateMonthly float64 `yaml:"base_death_rate_monthly" json:"base_death_rate_monthly"`
	MigrationRateMonthly float64 `yaml:"migration_rate_monthly" json:"migration_rate_monthly"`
	ShockDailyProb       float64 `yaml:"shock_daily_prob" json:"shock_daily_prob"`
	ShockCooldownDays    int     `yaml:"shock_cooldown_days" json:"shock_cooldown_days"`
	StrikeThreshold      float64 `yaml:"strike_threshold" json:"strike_threshold"`
	LootingThreshold     float64 `yaml:"looting_threshold" json:"looting_threshold"`
	UnrestThreshold      float64 `yaml:"unrest_threshold" json:"unrest_threshold"`
	WarDemandMultiplier  float64 `yaml:"war_demand_multiplier" json:"war_demand_multiplier"`
}

// ClimateZonesFile wraps climate_zones.yaml.
type ClimateZonesFile struct {
	Zones []ClimateZone `yaml:"zones" json:"zones"`
}

// ClimateZone defines seasonal curves across the 13 Gemora months.
type ClimateZone struct {
	ID              string    `yaml:"id" json:"id"`
	Name            string    `yaml:"name" json:"name"`
	Description     string    `yaml:"description" json:"description"`
	MonthlyTempC    []float64 `yaml:"monthly_temp_c" json:"monthly_temp_c"`
	MonthlyRainfall []float64 `yaml:"monthly_rainfall" json:"monthly_rainfall"` // 0..1 normalized
	DroughtProb     float64   `yaml:"drought_prob" json:"drought_prob"`
	StormProb       float64   `yaml:"storm_prob" json:"storm_prob"`
	SurgeProb       float64   `yaml:"surge_prob" json:"surge_prob"`
	HarvestMod      float64   `yaml:"harvest_mod" json:"harvest_mod"`
	FuelDemandMod   float64   `yaml:"fuel_demand_mod" json:"fuel_demand_mod"`
}

// LoreConfig corresponds to lore_cycles.yaml (Gemosphere, Violet Dawn, GEC).
type LoreConfig struct {
	GemosphereBaseLevel float64           `yaml:"gemosphere_base_level" json:"gemosphere_base_level"`
	GemosphereAmplitude float64           `yaml:"gemosphere_amplitude" json:"gemosphere_amplitude"`
	VioletDawnCycleDays int               `yaml:"violet_dawn_cycle_days" json:"violet_dawn_cycle_days"`
	VioletDawnCommBonus float64           `yaml:"violet_dawn_comm_bonus" json:"violet_dawn_comm_bonus"`
	FullMoonTideAmp     float64           `yaml:"full_moon_tide_amp" json:"full_moon_tide_amp"`
	MonthlyResonanceMod []float64         `yaml:"monthly_resonance_mod" json:"monthly_resonance_mod"`
	GECMultipliers      map[string]GECMod `yaml:"gec_multipliers" json:"gec_multipliers"`
}

// GECMod controls how each Gemora Entropy Classification tier affects a region.
type GECMod struct {
	AnomalyRisk     float64 `yaml:"anomaly_risk" json:"anomaly_risk"`
	LoreYieldMod    float64 `yaml:"lore_yield_mod" json:"lore_yield_mod"`
	SecurityPenalty float64 `yaml:"security_penalty" json:"security_penalty"`
}

// Coords holds normalized map coordinates (0..1000). Placeholders only until canon map exists.
type Coords struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ResourceDeposit tracks a natural resource reserve inside a region.
type ResourceDeposit struct {
	CommodityID string  `json:"commodity_id"`
	Capacity    float64 `json:"capacity"`
	Initial     float64 `json:"initial"`
	Renewable   bool    `json:"renewable"`
	RegenPerDay float64 `json:"regen_per_day"`
	ExtractRate float64 `json:"extract_rate"`
}

// RegionDef defines a simulated region/settlement in regions.json.
type RegionDef struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	FactionID        string            `json:"faction_id"`
	ClimateZoneID    string            `json:"climate_zone_id"`
	Biome            string            `json:"biome"`
	Coords           Coords            `json:"coords"`
	ElevationM       float64           `json:"elevation_m"`
	Coastal          bool              `json:"coastal"`
	GECTier          string            `json:"gec_tier"`
	DangerLevel      int               `json:"danger_level"` // Canonical DL-1..DL-5
	CommQuality      float64           `json:"comm_quality"` // 0..1 Violet Veil Comm Mesh quality
	BasePopulation   float64           `json:"base_population"`
	InitialSentiment float64           `json:"initial_sentiment"` // 0..100
	FoodFocus        float64           `json:"food_focus"`
	IndustryFocus    float64           `json:"industry_focus"`
	Resources        []ResourceDeposit `json:"resources"`
}

// RecipeInput defines an input commodity required to manufacture one unit of a good.
type RecipeInput struct {
	CommodityID string  `json:"commodity_id"`
	Qty         float64 `json:"qty"`
}

// CommodityDef defines a tradable good priced in single currency KRM.
type CommodityDef struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Category      string        `json:"category"` // food/energy/metal/industrial/timber/lore
	Unit          string        `json:"unit"`
	BasePriceKRM  float64       `json:"base_price_krm"`
	Perishability float64       `json:"perishability"` // daily spoilage fraction 0..1
	Weight        float64       `json:"weight"`
	Strategic     bool          `json:"strategic"`
	DemandPerCap  float64       `json:"demand_per_cap"` // daily consumption per 1000 pop
	RecipeInputs  []RecipeInput `json:"recipe_inputs,omitempty"`
}

// RouteDef defines a logistics corridor between two regions in routes.json.
type RouteDef struct {
	ID                 string  `json:"id"`
	FromRegion         string  `json:"from_region"`
	ToRegion           string  `json:"to_region"`
	Mode               string  `json:"mode"` // land/river/sea/relay
	DistanceDays       float64 `json:"distance_days"`
	Capacity           float64 `json:"capacity"`
	BaseCostKRM        float64 `json:"base_cost_krm"`
	BaseRisk           float64 `json:"base_risk"` // daily cargo loss probability 0..1
	WeatherSensitivity float64 `json:"weather_sensitivity"`
	TidalSensitive     bool    `json:"tidal_sensitive"`
	Bidirectional      bool    `json:"bidirectional"`
}

// DiplomacyEdge sets an initial bilateral relation between two factions.
type DiplomacyEdge struct {
	TargetFactionID string `json:"target_faction_id"`
	Status          string `json:"status"` // peace/trade_pact/tension/embargo/war
}

// FactionDef defines a faction operating inside the single-currency Kron (KRM) economy.
type FactionDef struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	ReserveAssetsKRM float64         `json:"reserve_assets_krm"`
	LiquidityKRM     float64         `json:"liquidity_krm"`
	TaxRate          float64         `json:"tax_rate"`        // 0..1
	InterestSpread   float64         `json:"interest_spread"` // spread above global KRM base rate
	TradeTariff      float64         `json:"trade_tariff"`    // 0..1
	MilitaryPosture  float64         `json:"military_posture"`
	DiplomacyInitial []DiplomacyEdge `json:"diplomacy_initial,omitempty"`
}
