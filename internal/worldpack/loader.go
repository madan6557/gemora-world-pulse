package worldpack

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Load reads and strictly validates a declarative World Pack directory.
func Load(dir string) (*WorldPack, error) {
	var pack WorldPack
	if err := readYAML(filepath.Join(dir, "world.yaml"), &pack.World); err != nil {
		return nil, fmt.Errorf("load world.yaml: %w", err)
	}
	var cz ClimateZonesFile
	if err := readYAML(filepath.Join(dir, "climate_zones.yaml"), &cz); err != nil {
		return nil, fmt.Errorf("load climate_zones.yaml: %w", err)
	}
	pack.ClimateZones = cz.Zones

	if err := readYAML(filepath.Join(dir, "lore_cycles.yaml"), &pack.LoreCycles); err != nil {
		return nil, fmt.Errorf("load lore_cycles.yaml: %w", err)
	}
	if err := readJSON(filepath.Join(dir, "factions.json"), &pack.Factions); err != nil {
		return nil, fmt.Errorf("load factions.json: %w", err)
	}
	if err := readJSON(filepath.Join(dir, "commodities.json"), &pack.Commodities); err != nil {
		return nil, fmt.Errorf("load commodities.json: %w", err)
	}
	if err := readJSON(filepath.Join(dir, "regions.json"), &pack.Regions); err != nil {
		return nil, fmt.Errorf("load regions.json: %w", err)
	}
	if err := readJSON(filepath.Join(dir, "routes.json"), &pack.Routes); err != nil {
		return nil, fmt.Errorf("load routes.json: %w", err)
	}
	if err := Validate(&pack); err != nil {
		return nil, fmt.Errorf("validate worldpack %q: %w", dir, err)
	}
	return &pack, nil
}

// Validate checks schema version, required fields, bounds, and cross-file references.
func Validate(p *WorldPack) error {
	var errs []string
	add := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf(format, args...))
	}

	if p.World.SchemaVersion != SchemaVersion {
		add("schema_version must be %d, got %d", SchemaVersion, p.World.SchemaVersion)
	}
	if strings.TrimSpace(p.World.ID) == "" {
		add("world.id is required")
	}
	cur := p.World.Currency
	if strings.TrimSpace(cur.Code) != CanonicalCurrencyCode {
		add("world.currency.code must be %q (Gemora single currency), got %q", CanonicalCurrencyCode, cur.Code)
	}
	if cur.InitialSupplyKRM <= 0 || cur.InitialReserveKRM < 0 {
		add("world.currency supply must be > 0 and reserve >= 0")
	}
	if cur.BaseIDRPerKRM < 0 || cur.FloorIDRPerKRM < 0 {
		add("world.currency base_idr_per_krm and floor_idr_per_krm must be >= 0")
	}
	if cur.EffectiveFloorIDRPerKRM() > cur.EffectiveBaseIDRPerKRM() {
		add("world.currency floor_idr_per_krm (%v) cannot exceed base_idr_per_krm (%v)", cur.EffectiveFloorIDRPerKRM(), cur.EffectiveBaseIDRPerKRM())
	}
	cal := p.World.Calendar
	if cal.MonthsPerYear != 13 || cal.DaysPerMonth != 28 {
		add("calendar must follow Gemora 28/13 structure (got %d/%d)", cal.DaysPerMonth, cal.MonthsPerYear)
	}
	if p.World.ID == CanonID && (cal.StartYear != 0 || cal.Epoch != 6557 || cal.FestivalDays != 0 || cal.LeapEveryYears != 0 || cal.Hours != 26 || len(cal.Days) != 7) {
		add("Gemora requires 6557 = 0 YAR, 26 hours, 7 weekdays, no intercalary days")
	}
	if len(cal.MonthNames) != cal.MonthsPerYear {
		add("calendar.month_names must have %d entries, got %d", cal.MonthsPerYear, len(cal.MonthNames))
	}
	if len(cal.SeasonByMonth) != cal.MonthsPerYear {
		add("calendar.season_by_month must have %d entries, got %d", cal.MonthsPerYear, len(cal.SeasonByMonth))
	}
	if p.World.Tuning.MinPriceRatio <= 0 || p.World.Tuning.MaxPriceRatio <= p.World.Tuning.MinPriceRatio {
		add("tuning price bounds invalid (min=%v, max=%v)", p.World.Tuning.MinPriceRatio, p.World.Tuning.MaxPriceRatio)
	}

	zones := make(map[string]bool, len(p.ClimateZones))
	for _, z := range p.ClimateZones {
		if z.ID == "" || zones[z.ID] {
			add("duplicate or empty climate zone id %q", z.ID)
		}
		zones[z.ID] = true
		if len(z.MonthlyTempC) != cal.MonthsPerYear {
			add("climate zone %q monthly_temp_c must have %d entries", z.ID, cal.MonthsPerYear)
		}
		if len(z.MonthlyRainfall) != cal.MonthsPerYear {
			add("climate zone %q monthly_rainfall must have %d entries", z.ID, cal.MonthsPerYear)
		}
		if z.DroughtProb < 0 || z.StormProb < 0 || z.SurgeProb < 0 || z.DroughtProb+z.StormProb+z.SurgeProb > 1 {
			add("climate zone %q weather probabilities out of range", z.ID)
		}
	}

	if len(p.LoreCycles.MonthlyResonanceMod) != cal.MonthsPerYear {
		add("lore_cycles.monthly_resonance_mod must have %d entries", cal.MonthsPerYear)
	}
	for tier := range p.LoreCycles.GECMultipliers {
		if !ValidGECTiers[tier] {
			add("lore_cycles.gec_multipliers has unknown tier %q", tier)
		}
	}

	factions := make(map[string]bool, len(p.Factions))
	for _, f := range p.Factions {
		if f.ID == "" || factions[f.ID] {
			add("duplicate or empty faction id %q", f.ID)
		}
		factions[f.ID] = true
		if f.LiquidityKRM <= 0 || f.ReserveAssetsKRM < 0 {
			add("faction %q liquidity_krm must be > 0 and reserve_assets_krm >= 0", f.ID)
		}
		if f.TaxRate < 0 || f.TaxRate > 0.9 {
			add("faction %q tax_rate out of range [0,0.9]", f.ID)
		}
		if f.TradeTariff < 0 || f.TradeTariff > 0.9 {
			add("faction %q trade_tariff out of range [0,0.9]", f.ID)
		}
	}
	for _, f := range p.Factions {
		for _, d := range f.DiplomacyInitial {
			if !factions[d.TargetFactionID] {
				add("faction %q diplomacy target %q not found", f.ID, d.TargetFactionID)
			}
			if !ValidDiplomacyStates[d.Status] {
				add("faction %q diplomacy status %q invalid", f.ID, d.Status)
			}
			if d.TargetFactionID == f.ID {
				add("faction %q cannot declare diplomacy against itself", f.ID)
			}
		}
	}

	commodities := make(map[string]bool, len(p.Commodities))
	for _, c := range p.Commodities {
		if c.ID == "" || commodities[c.ID] {
			add("duplicate or empty commodity id %q", c.ID)
		}
		commodities[c.ID] = true
		if !ValidCommodityCategories[c.Category] {
			add("commodity %q category %q invalid", c.ID, c.Category)
		}
		if c.BasePriceKRM <= 0 {
			add("commodity %q base_price_krm must be > 0", c.ID)
		}
		if c.Perishability < 0 || c.Perishability >= 1 {
			add("commodity %q perishability out of range [0,1)", c.ID)
		}
	}
	for _, c := range p.Commodities {
		for _, in := range c.RecipeInputs {
			if !commodities[in.CommodityID] {
				add("commodity %q recipe input %q not found", c.ID, in.CommodityID)
			}
			if in.Qty <= 0 {
				add("commodity %q recipe input %q qty must be > 0 (got %.2f)", c.ID, in.CommodityID, in.Qty)
			}
		}
	}

	regions := make(map[string]bool, len(p.Regions))
	for _, r := range p.Regions {
		if r.ID == "" || regions[r.ID] {
			add("duplicate or empty region id %q", r.ID)
		}
		regions[r.ID] = true
		if !factions[r.FactionID] {
			add("region %q faction_id %q not found", r.ID, r.FactionID)
		}
		if !zones[r.ClimateZoneID] {
			add("region %q climate_zone_id %q not found", r.ID, r.ClimateZoneID)
		}
		if !ValidGECTiers[r.GECTier] {
			add("region %q gec_tier %q invalid", r.ID, r.GECTier)
		}
		if r.DangerLevel < 1 || r.DangerLevel > 5 {
			add("region %q danger_level must be 1..5, got %d", r.ID, r.DangerLevel)
		}
		if r.BasePopulation <= 0 {
			add("region %q base_population must be > 0", r.ID)
		}
		if r.CommQuality < 0 || r.CommQuality > 1 {
			add("region %q comm_quality out of range [0,1]", r.ID)
		}
		if r.InitialSentiment < 0 || r.InitialSentiment > 100 {
			add("region %q initial_sentiment out of range [0,100]", r.ID)
		}
		for _, res := range r.Resources {
			if !commodities[res.CommodityID] {
				add("region %q resource %q not found", r.ID, res.CommodityID)
			}
			if res.Capacity <= 0 || res.Initial < 0 || res.Initial > res.Capacity {
				add("region %q resource %q capacity/initial invalid", r.ID, res.CommodityID)
			}
			if res.ExtractRate < 0 || res.RegenPerDay < 0 {
				add("region %q resource %q rates must be >= 0", r.ID, res.CommodityID)
			}
		}
	}

	routeIDs := make(map[string]bool, len(p.Routes))
	for _, rt := range p.Routes {
		if rt.ID == "" || routeIDs[rt.ID] {
			add("duplicate or empty route id %q", rt.ID)
		}
		routeIDs[rt.ID] = true
		if !regions[rt.FromRegion] || !regions[rt.ToRegion] {
			add("route %q references unknown region (%q -> %q)", rt.ID, rt.FromRegion, rt.ToRegion)
		}
		if rt.FromRegion == rt.ToRegion {
			add("route %q cannot loop to the same region", rt.ID)
		}
		if !ValidRouteModes[rt.Mode] {
			add("route %q mode %q invalid", rt.ID, rt.Mode)
		}
		if rt.DistanceDays <= 0 || rt.Capacity <= 0 {
			add("route %q distance_days and capacity must be > 0", rt.ID)
		}
		if rt.BaseRisk < 0 || rt.BaseRisk >= 1 {
			add("route %q base_risk out of range [0,1)", rt.ID)
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("%d validation error(s): %s", len(errs), strings.Join(errs, "; "))
	}
	return nil
}

// Save writes a WorldPack into a directory as human-editable YAML and JSON files.
func Save(dir string, p *WorldPack) error {
	if err := Validate(p); err != nil {
		return fmt.Errorf("cannot save invalid worldpack: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeYAML(filepath.Join(dir, "world.yaml"), p.World); err != nil {
		return err
	}
	if err := writeYAML(filepath.Join(dir, "climate_zones.yaml"), ClimateZonesFile{Zones: p.ClimateZones}); err != nil {
		return err
	}
	if err := writeYAML(filepath.Join(dir, "lore_cycles.yaml"), p.LoreCycles); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "factions.json"), p.Factions); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "commodities.json"), p.Commodities); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "regions.json"), p.Regions); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "routes.json"), p.Routes); err != nil {
		return err
	}
	return nil
}

func readYAML(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(b, dst)
}

func writeYAML(path string, src any) error {
	b, err := yaml.Marshal(src)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func readJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func writeJSON(path string, src any) error {
	b, err := json.MarshalIndent(src, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
