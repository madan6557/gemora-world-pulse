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
