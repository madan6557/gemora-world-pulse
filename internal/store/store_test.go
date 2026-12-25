package store

import (
	"os"
	"path/filepath"
	"testing"

	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func TestSQLiteCompactAndParquetRoundTrip(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	pqDir := filepath.Join(dir, "parquet")

	p, err := worldpack.GenerateDraftPack("starter-mvp")
	if err != nil {
		t.Fatal(err)
	}
	eng, err := sim.NewEngine(p, 1234)
	if err != nil {
		t.Fatal(err)
	}

	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Simulate 420 days (> 364) so compaction rolls older daily rows into monthly OHLC.
	results := eng.StepDays(420)
	if err := st.SaveTickBatch(p.World.ID, results); err != nil {
		t.Fatal(err)
	}

	cp, err := eng.SaveCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveCheckpoint(p.World.ID, eng.Tick(), cp); err != nil {
		t.Fatal(err)
	}
	gotTick, gotCP, found, err := st.LoadLatestCheckpoint(p.World.ID)
	if err != nil || !found || gotTick != eng.Tick() || len(gotCP) == 0 {
		t.Fatalf("checkpoint load failed: found=%v tick=%d err=%v", found, gotTick, err)
	}

	rep, err := st.CompactHistory(p.World.ID, eng.Tick(), 364, pqDir)
	if err != nil {
		t.Fatal(err)
	}
	if rep.CreatedOHLCCandles == 0 || rep.PrunedDailyRows == 0 || rep.ArchivedFiles == 0 {
		t.Fatalf("unexpected compact report: %+v", rep)
	}

	candles, err := st.GetMarketOHLC(p.World.ID, p.Regions[0].ID, p.Commodities[0].ID, 20)
	if err != nil || len(candles) == 0 {
		t.Fatalf("expected OHLC candles after compact, got %d err=%v", len(candles), err)
	}
	for _, c := range candles {
		if c.HighKRM < c.LowKRM || c.HighKRM < c.OpenKRM || c.HighKRM < c.CloseKRM {
			t.Fatalf("invalid OHLC candle bounds: %+v", c)
		}
	}

	// Parquet round-trip verification.
	mktFile := filepath.Join(pqDir, "market_ohlc.parquet")
	if _, err := os.Stat(mktFile); err != nil {
		t.Fatalf("missing parquet archive %s: %v", mktFile, err)
	}
	back, err := ReadParquet[OHLCRecord](mktFile)
	if err != nil || len(back) == 0 {
		t.Fatalf("parquet read back failed: len=%d err=%v", len(back), err)
	}
	monFile := filepath.Join(pqDir, "monetary_daily.parquet")
	monBack, err := ReadParquet[MonetaryPoint](monFile)
	if err != nil || len(monBack) == 0 {
		t.Fatalf("monetary parquet read back failed: len=%d err=%v", len(monBack), err)
	}
	if monBack[0].IDRPerKRM < 100.0 || monBack[0].LocalIDRPerKRM < 100.0 {
		t.Fatalf("expected IDR reference rate in monetary_daily.parquet, got %+v", monBack[0])
	}
}

func TestSQLiteVacuumAndOpenAuto(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "vac.db")
	st, err := OpenAuto(dbPath, true)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, _ := worldpack.GenerateDraftPack("starter-mvp")
	eng, _ := sim.NewEngine(p, 77)
	if err := st.SaveTickBatch(p.World.ID, eng.StepDays(400)); err != nil {
		t.Fatal(err)
	}
	beforeInfo, _ := os.Stat(dbPath)
	rep, err := st.CompactHistory(p.World.ID, eng.Tick(), 300, "")
	if err != nil {
		t.Fatalf("CompactHistory with VACUUM failed: %v", err)
	}
	if rep.PrunedDailyRows == 0 {
		t.Fatalf("expected pruned rows, got %+v", rep)
	}
	afterInfo, _ := os.Stat(dbPath)
	if afterInfo.Size() >= beforeInfo.Size() {
		t.Logf("note: sqlite size before=%d after=%d", beforeInfo.Size(), afterInfo.Size())
	}
	// Verify PostgresStore implements Store at compile time.
	var _ Store = (*PostgresStore)(nil)
}

func TestSQLiteIntradayTieringAndReset(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "tier.db")
	pqDir := filepath.Join(dir, "parquet")

	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, err := worldpack.Load("../../worldpacks/gemora")
	if err != nil {
		t.Fatal(err)
	}
	eng, err := sim.NewEngine(p, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate 420 days via StepDay for baseline heavy rows + add intraday ticks spanning >364 days.
	if err := st.SaveTickBatch(p.World.ID, eng.StepDays(420)); err != nil {
		t.Fatal(err)
	}
	var intraSteps []sim.IntradayStepResult
	for i := 0; i < 40; i++ {
		stRes := eng.Step30(int64(1000 + i*1800_000))
		intraSteps = append(intraSteps, stRes)
	}
	cp, err := eng.SaveCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CommitIntradayBatch(p.World.ID, intraSteps, eng.Tick(), cp); err != nil {
		t.Fatal(err)
	}

	pts, err := st.GetCurrencyIntraday(p.World.ID, 0, 100)
	if err != nil || len(pts) != 40 {
		t.Fatalf("expected 40 intraday points, got %d err=%v", len(pts), err)
	}
	if pts[0].TimestampMS >= pts[len(pts)-1].TimestampMS {
		t.Fatalf("intraday points not sorted ascending")
	}
	filtered, err := st.GetCurrencyIntraday(p.World.ID, int64(1000+20*1800_000), 100)
	if err != nil || len(filtered) != 20 {
		t.Fatalf("expected 20 filtered intraday points, got %d err=%v", len(filtered), err)
	}

	// CompactHistory should prune heavy daily/weekly/per-faction rows while keeping currency_intraday and global monetary_daily.
	beforeStats, _ := st.Stats(p.World.ID)
	rep, err := st.CompactHistory(p.World.ID, eng.Tick(), 364, pqDir)
	if err != nil {
		t.Fatal(err)
	}
	if rep.PrunedDailyRows == 0 || rep.ArchivedFiles == 0 {
		t.Fatalf("expected pruning and archive export, got %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(pqDir, "currency_intraday.parquet")); err != nil {
		t.Fatalf("missing currency_intraday.parquet: %v", err)
	}
	afterStats, _ := st.Stats(p.World.ID)
	if afterStats["currency_intraday"] != 40 {
		t.Fatalf("currency_intraday must never be pruned, got %d", afterStats["currency_intraday"])
	}
	if afterStats["weather_daily"] >= beforeStats["weather_daily"] {
		t.Fatalf("expected weather_daily to be pruned: before=%d after=%d", beforeStats["weather_daily"], afterStats["weather_daily"])
	}
	globalMon, err := st.GetMonetaryHistory(p.World.ID, "", 5000)
	if err != nil || len(globalMon) == 0 {
		t.Fatalf("expected global monetary_daily preserved, got %d err=%v", len(globalMon), err)
	}

	// Meta & ResetWorld idempotency.
	if err := st.SetMeta(p.World.ID, "reset_epoch", "ep-1"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := st.GetMeta(p.World.ID, "reset_epoch"); err != nil || !ok || v != "ep-1" {
		t.Fatalf("unexpected meta: %q %v %v", v, ok, err)
	}
	if err := st.ResetWorld(p.World.ID); err != nil {
		t.Fatal(err)
	}
	resetStats, _ := st.Stats(p.World.ID)
	for tbl, n := range resetStats {
		if n != 0 {
			t.Fatalf("expected table %s empty after ResetWorld, got %d", tbl, n)
		}
	}
	if v, ok, err := st.GetMeta(p.World.ID, "reset_epoch"); err != nil || !ok || v != "ep-1" {
		t.Fatalf("reset_epoch should remain controlled by caller, got %q %v %v", v, ok, err)
	}
}
