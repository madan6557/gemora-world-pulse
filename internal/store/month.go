package store

import (
	"fmt"
	"math"
	"morneven.com/gemora-world-pulse/internal/sim"
)

// SaveColdMonth bypasses the daily market table only for a full, contiguous
// calendar month guaranteed to fall outside the requested hot window.
func (s *SQLiteStore) SaveColdMonth(id string, batch []sim.TickResult) (CompactReport, error) {
	var rep CompactReport
	if len(batch) != 28 || batch[0].Date.Tick%28 != 0 {
		return rep, fmt.Errorf("expected a complete aligned month")
	}
	start := batch[0].Date.Tick
	daily := append([]sim.TickResult(nil), batch...)
	candles := make([]OHLCRecord, len(batch[0].MarketRows))
	bucket := fmt.Sprintf("M%04d", start/28)
	for day, res := range batch {
		if res.Date.Tick != start+int64(day) || len(res.MarketRows) != len(candles) {
			return rep, fmt.Errorf("incomplete days")
		}
		for i, m := range res.MarketRows {
			c := &candles[i]
			if day == 0 {
				*c = OHLCRecord{Bucket: bucket, Granularity: "monthly", StartTick: start, EndTick: start + 27, RegionID: m.RegionID, CommodityID: m.CommodityID, OpenKRM: m.PriceKRM, HighKRM: m.PriceKRM, LowKRM: m.PriceKRM}
			}
			if c.RegionID != m.RegionID || c.CommodityID != m.CommodityID || m.Tick != res.Date.Tick {
				return rep, fmt.Errorf("misaligned market series")
			}
			c.HighKRM = math.Max(c.HighKRM, m.PriceKRM)
			c.LowKRM = math.Min(c.LowKRM, m.PriceKRM)
			c.CloseKRM = m.PriceKRM
			c.Volume += m.Volume
		}
		daily[day].MarketRows = nil
	}
	rep.CreatedOHLCCandles = int64(len(candles))
	rep.RolledUpMarketRows = 28 * rep.CreatedOHLCCandles
	return rep, s.save(id, daily, 0, nil, candles)
}
