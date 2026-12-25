package sim

import (
	"math"
	"os"
	"testing"
)

func TestIntradayRolloverCoalescingAndBounds(t *testing.T) {
	e := gemora(t, 0)
	cpV2, err := os.ReadFile("../../worldpacks/gemora/present.gz")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.LoadCheckpoint(cpV2); err != nil {
		t.Fatal(err)
	}
	startTick := e.Tick()
	if startTick != PresentTick+1 || e.Slot() != 0 {
		t.Fatalf("unexpected start state: tick=%d slot=%d", startTick, e.Slot())
	}

	// Simulate 60 Gemora days (3,120 half-hour slots = >2 months).
	const days = 60
	const slots = days * IntervalsPerDay
	var (
		prevIDR       = e.CurrentIntradayRecord(0).IDRPerKRM
		sumAbsMove    float64
		dailyCount    int
		weeklyResRows int
		monthlyDem    int
	)
	for i := 1; i <= slots; i++ {
		res := e.Step30(int64(i) * SlotLength.Milliseconds())
		move := math.Abs(res.Intraday.IDRPerKRM - prevIDR)
		sumAbsMove += move
		prevIDR = res.Intraday.IDRPerKRM
		if res.Intraday.GlobalCPI < 60 || res.Intraday.GlobalCPI > 200 {
			t.Fatalf("CPI out of bounds at slot %d: %.2f", i, res.Intraday.GlobalCPI)
		}
		if res.DayCompleted {
			dailyCount++
			if res.DailyResult == nil {
				t.Fatalf("missing DailyResult at completed day slot %d", i)
			}
			if len(res.DailyResult.ResourceRows) > 0 {
				weeklyResRows++
			}
			if res.IsMonthEnd && len(res.DailyResult.DemographyRows) > 0 {
				monthlyDem++
			}
		}
	}

	if dailyCount < days-1 || weeklyResRows < 7 || monthlyDem < 2 {
		t.Fatalf("unexpected cadence counts: daily=%d weekly=%d monthly=%d", dailyCount, weeklyResRows, monthlyDem)
	}
	avgMove := sumAbsMove / float64(slots)
	if avgMove < 0.15 || avgMove > 3.50 {
		t.Fatalf("unexpected avg 30m KRM/IDR move: %.4f (want [0.15, 3.50])", avgMove)
	}
	if len(e.life.Cargo) >= 1000 {
		t.Fatalf("cargo not coalesced: %d entries", len(e.life.Cargo))
	}

	// Verify v3 checkpoint size and round-trip determinism.
	cpV3, err := e.SaveCheckpoint()
	if err != nil {
		t.Fatal(err)
	}
	if len(cpV3) >= 40*1024 {
		t.Fatalf("checkpoint too large: %d bytes (want < 40KB)", len(cpV3))
	}
	hashBefore := e.StateHash()
	reloaded := gemora(t, 99)
	if err := reloaded.LoadCheckpoint(cpV3); err != nil {
		t.Fatal(err)
	}
	if reloaded.StateHash() != hashBefore {
		t.Fatalf("v3 checkpoint round-trip hash mismatch")
	}
	t.Logf("60d/3120 slots: avg30mMove=%.3f IDR, cargo=%d, cpV3=%d bytes, weekly=%d, monthly=%d", avgMove, len(e.life.Cargo), len(cpV3), weeklyResRows, monthlyDem)
}
