package sim

import (
	"testing"

	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func mustPack(t *testing.T, preset string) *worldpack.WorldPack {
	t.Helper()
	p, err := worldpack.GenerateDraftPack(preset)
	if err != nil {
		t.Fatalf("GenerateDraftPack(%s): %v", preset, err)
	}
	return p
}

func TestCalendar2813AndCycles(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	cal := p.World.Calendar
	d0 := ComputeDate(0, cal, p.LoreCycles)
	if d0.Year != cal.StartYear || d0.Month != 1 || d0.DayOfMonth != 1 {
		t.Fatalf("expected Y%d M1 D1, got %+v", cal.StartYear, d0)
	}
	// End of month 1 (day 28 => tick 27).
	d27 := ComputeDate(27, cal, p.LoreCycles)
	if !d27.IsMonthEnd || d27.DayOfMonth != 28 {
		t.Fatalf("expected month end at tick 27, got %+v", d27)
	}
	// Last regular day of year 1 (tick 363 => M13 D28).
	d363 := ComputeDate(363, cal, p.LoreCycles)
	if d363.Year != cal.StartYear || d363.Month != 13 || d363.DayOfMonth != 28 {
		t.Fatalf("expected M13 D28 at tick 363, got %+v", d363)
	}
	// Check festival day (tick 364) if FestivalDays > 0.
	if cal.FestivalDays > 0 {
		dFest := ComputeDate(364, cal, p.LoreCycles)
		if !dFest.IsFestivalDay {
			t.Fatalf("expected festival day at tick 364, got %+v", dFest)
		}
	}
	// Check leap day in first leap year >= StartYear.
	if cal.LeapEveryYears > 0 {
		var ticks int64
		for y := cal.StartYear; y < cal.StartYear+cal.LeapEveryYears*2; y++ {
			yd, leap := daysInYear(cal, y)
			if leap {
				dLeap := ComputeDate(ticks+int64(yd)-1, cal, p.LoreCycles)
				if !dLeap.IsLeapDay || !dLeap.IsYearEnd {
					t.Fatalf("expected leap day at end of year %d, got %+v", y, dLeap)
				}
				break
			}
			ticks += int64(yd)
		}
	}
	// Moon phase & tides bounded.
	for tick := int64(0); tick < 364; tick += 7 {
		d := ComputeDate(tick, cal, p.LoreCycles)
		if d.MoonPhase < 0 || d.MoonPhase > 1 {
			t.Fatalf("moon phase out of bounds: %v", d.MoonPhase)
		}
		if d.TideFactor < 0.5 || d.TideFactor > 2.0 {
			t.Fatalf("tide factor out of bounds: %v", d.TideFactor)
		}
		if d.VioletDawnIndex < 0 || d.VioletDawnIndex > 1.5 {
			t.Fatalf("violet dawn out of bounds: %v", d.VioletDawnIndex)
		}
	}
}

func TestDeterminismBitForBit(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e1, err := NewEngine(p, 2813)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := NewEngine(p, 2813)
	if err != nil {
		t.Fatal(err)
	}
	e1.StepDays(364)
	e2.StepDays(364)
	h1, h2 := e1.StateHash(), e2.StateHash()
	if h1 != h2 {
		t.Fatalf("non-deterministic simulation: %s != %s", h1, h2)
	}
	// Checkpoint round-trip preserves exact state hash.
	cp, err := e1.SaveCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	e3, err := NewEngine(p, 9999)
	if err != nil {
		t.Fatal(err)
	}
	if err := e3.LoadCheckpoint(cp); err != nil {
		t.Fatal(err)
	}
	if h3 := e3.StateHash(); h3 != h1 {
		t.Fatalf("checkpoint round-trip mismatch: %s != %s", h3, h1)
	}
}

// Scenario 1: Drought -> grain price rises -> regional sentiment drops.
func TestScenario1DroughtPriceAndSentiment(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 101)
	e.StepDays(14)
	target := p.Regions[0].ID
	before := e.Snapshot()
	var beforeGrain, beforeSent float64
	for _, m := range before.Markets {
		if m.RegionID == target && m.CommodityID == "grain" {
			beforeGrain = m.PriceKRM
		}
	}
	for _, r := range before.Regions {
		if r.ID == target {
			beforeSent = r.Sentiment
		}
	}
	if _, err := e.TriggerShock(ShockRequest{Type: "drought", TargetRegion: target, DurationDays: 45}); err != nil {
		t.Fatal(err)
	}
	e.StepDays(40)
	after := e.Snapshot()
	var afterGrain, afterSent float64
	for _, m := range after.Markets {
		if m.RegionID == target && m.CommodityID == "grain" {
			afterGrain = m.PriceKRM
		}
	}
	for _, r := range after.Regions {
		if r.ID == target {
			afterSent = r.Sentiment
		}
	}
	if afterGrain <= beforeGrain {
		t.Fatalf("expected grain price to rise during drought: before=%.2f after=%.2f", beforeGrain, afterGrain)
	}
	if afterSent > beforeSent+2.0 {
		t.Fatalf("expected sentiment not to jump up during prolonged drought: before=%.2f after=%.2f", beforeSent, afterSent)
	}
}

// Scenario 2: Embargo blocks cross-faction routes and raises risk spread.
func TestScenario2EmbargoBlocksRoutes(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 202)
	fA, fB := p.Factions[0].ID, p.Factions[1].ID
	if _, _, err := e.UpdateDiplomacy(fA, fB, "embargo", ""); err != nil {
		t.Fatal(err)
	}
	e.StepDays(5)
	snap := e.Snapshot()
	blocked := 0
	for _, rt := range snap.Routes {
		if rt.Status == "blocked:embargo" && !rt.Active {
			blocked++
		}
	}
	if blocked == 0 {
		t.Fatalf("expected at least one route blocked by embargo between %s and %s", fA, fB)
	}
}

// Scenario 3: Mine discovery increases non-renewable mineral reserve capacity.
func TestScenario3MineDiscovery(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 303)
	var targetReg, targetCmd string
	for _, r := range p.Regions {
		for _, res := range r.Resources {
			if !res.Renewable {
				targetReg, targetCmd = r.ID, res.CommodityID
				break
			}
		}
		if targetReg != "" {
			break
		}
	}
	if targetReg == "" {
		t.Skip("no non-renewable deposit found in starter pack")
	}
	before, ok := e.DepositRemaining(targetReg, targetCmd)
	if !ok {
		t.Fatalf("deposit lookup failed for %s/%s", targetReg, targetCmd)
	}
	if _, err := e.TriggerShock(ShockRequest{Type: "mine_discovery", TargetRegion: targetReg}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.DepositRemaining(targetReg, targetCmd)
	if after <= before {
		t.Fatalf("expected mine discovery to increase reserve: before=%.2f after=%.2f", before, after)
	}
}

// Scenario 4: Low sentiment crosses strike/looting thresholds and emits social events.
func TestScenario4LowSentimentSocialUnrest(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 404)
	target := p.Regions[0].ID
	// Put sentiment just above strike threshold and force severe drought so sentiment drops across threshold.
	e.SetRegionSentimentForTest(target, p.World.Tuning.StrikeThreshold+1.5)
	_, _ = e.TriggerShock(ShockRequest{Type: "drought", TargetRegion: target, DurationDays: 60})
	// Also raise local region war/tax pressure via diplomacy.
	fA, fB := p.Factions[0].ID, p.Factions[1].ID
	_, _, _ = e.UpdateDiplomacy(fA, fB, "war", "")

	var sawSocial bool
	results := e.StepDays(45)
	for _, tr := range results {
		for _, ev := range tr.Events {
			if ev.Kind == "social_strike" || ev.Kind == "social_looting" {
				sawSocial = true
				break
			}
		}
	}
	if !sawSocial {
		t.Logf("note: final sentiment=%.2f (threshold=%.2f)", e.Snapshot().Regions[0].Sentiment, p.World.Tuning.StrikeThreshold)
		t.Fatalf("expected social_strike or social_looting event under severe drought + war")
	}
}

// Scenario 5: War increases sovereign spread in single-currency KRM union.
func TestScenario5WarRaisesSpread(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 505)
	e.StepDays(10)
	fA, fB := p.Factions[0].ID, p.Factions[1].ID
	beforeSpread := e.Snapshot().Factions[0].SovereignSpread
	_, _, err := e.UpdateDiplomacy(fA, fB, "war", "")
	if err != nil {
		t.Fatal(err)
	}
	e.StepDays(60)
	snap := e.Snapshot()
	if snap.CurrencyCode != worldpack.CanonicalCurrencyCode {
		t.Fatalf("expected single currency KRM, got %s", snap.CurrencyCode)
	}
	afterSpread := snap.Factions[0].SovereignSpread
	if afterSpread <= beforeSpread {
		t.Fatalf("expected sovereign spread to rise under war: before=%.4f after=%.4f", beforeSpread, afterSpread)
	}
	if !snap.Factions[0].AtWar {
		t.Fatalf("expected faction %s AtWar=true", fA)
	}
}

// Scenario 6: News propagation latency satisfies origin=0 and near <= far.
func TestScenario6NewsLatencyPropagation(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 606)
	origin := p.Regions[0].ID
	if _, err := e.TriggerShock(ShockRequest{Type: "quake", TargetRegion: origin, DurationDays: 10}); err != nil {
		t.Fatal(err)
	}
	results := e.StepDays(30)
	var originLat, maxLat int
	var seenOrigin bool
	var count int
	for _, tr := range results {
		for _, nd := range tr.DeliveredNews {
			if nd.OriginRegion != origin {
				continue
			}
			count++
			if nd.TargetRegion == origin {
				originLat = nd.LatencyDays
				seenOrigin = true
			}
			if nd.LatencyDays > maxLat {
				maxLat = nd.LatencyDays
			}
		}
	}
	if !seenOrigin || originLat != 0 {
		t.Fatalf("expected origin region news latency 0, seen=%v lat=%d", seenOrigin, originLat)
	}
	if count < len(p.Regions) {
		t.Fatalf("expected news delivered to all %d regions, got %d", len(p.Regions), count)
	}
	if maxLat < 1 {
		t.Fatalf("expected non-zero propagation latency to distant regions, maxLat=%d", maxLat)
	}
}

// Scenario 7: Single-currency KRM invariants stay finite across 1 full year.
func TestScenario7SingleCurrencyStability(t *testing.T) {
	p := mustPack(t, "starter-mvp")
	e, _ := NewEngine(p, 707)
	e.StepDays(364)
	snap := e.Snapshot()
	if snap.CurrencyCode != "KRM" {
		t.Fatalf("expected KRM, got %s", snap.CurrencyCode)
	}
	if snap.GlobalCPI <= 0 || snap.GlobalPurchasingPower <= 0 || snap.ReserveBackingRatio <= 0 {
		t.Fatalf("invalid global KRM telemetry: cpi=%v pp=%v ratio=%v", snap.GlobalCPI, snap.GlobalPurchasingPower, snap.ReserveBackingRatio)
	}
	wantIDR := round2(1200.0 * snap.GlobalPurchasingPower)
	if wantIDR < 100.0 {
		wantIDR = 100.0
	}
	if snap.ReferenceFiat != "IDR" || snap.BaseIDRPerKRM != 1200.0 || snap.FloorIDRPerKRM != 100.0 || snap.IDRPerKRM != wantIDR {
		t.Fatalf("IDR reference rate mismatch: fiat=%s base=%v floor=%v got=%v want=%v", snap.ReferenceFiat, snap.BaseIDRPerKRM, snap.FloorIDRPerKRM, snap.IDRPerKRM, wantIDR)
	}
	for _, m := range snap.Markets {
		if m.PriceKRM <= 0 || m.PriceIDR <= 0 {
			t.Fatalf("non-positive price in %s/%s: krm=%v idr=%v", m.RegionID, m.CommodityID, m.PriceKRM, m.PriceIDR)
		}
	}
	// Validate rejects negative or inverted IDR reference bounds.
	bad := *p
	bad.World.Currency.BaseIDRPerKRM = 80
	bad.World.Currency.FloorIDRPerKRM = 100
	if err := worldpack.Validate(&bad); err == nil {
		t.Fatal("expected Validate error when floor_idr_per_krm > base_idr_per_krm")
	}
	bad2 := *p
	bad2.World.Currency.BaseIDRPerKRM = -10
	if err := worldpack.Validate(&bad2); err == nil {
		t.Fatal("expected Validate error when base_idr_per_krm < 0")
	}
}

func BenchmarkStepDayMedium(b *testing.B) {
	p, err := worldpack.GenerateDraftPack("benchmark-medium")
	if err != nil {
		b.Fatal(err)
	}
	e, err := NewEngine(p, 2813)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = e.StepDay()
	}
}
