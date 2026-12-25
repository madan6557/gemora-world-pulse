package store

import (
	"database/sql"
	"github.com/parquet-go/parquet-go"
	"os"
	"path/filepath"
	"strings"
)

// Keep archive exports independent of the number of simulated years.
// Each table is written in deterministic order to a sibling temporary file.
type exportJob func(*sql.Rows, string) error

func columnBatch[T any](scan func(*sql.Rows, *T) error) exportJob {
	return func(rows *sql.Rows, path string) error {
		out, err := os.CreateTemp(filepath.Dir(path), ".gemora-*.tmp")
		if err != nil {
			return err
		}
		defer os.Remove(out.Name())
		defer out.Close()
		w := parquet.NewGenericWriter[T](out, parquet.Compression(&parquet.Zstd), parquet.MaxRowsPerRowGroup(32768))
		block := make([]T, 4096)
		n := 0
		for {
			if err := scan(rows, &block[n]); err != nil {
				return err
			}
			n++
			if n == len(block) {
				if _, err := w.Write(block); err != nil {
					return err
				}
				n = 0
			}
			if !rows.Next() {
				break
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if n > 0 {
			if _, err := w.Write(block[:n]); err != nil {
				return err
			}
		}
		if err := w.Close(); err != nil {
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		return os.Rename(out.Name(), path)
	}
}

func exportTables(db *sql.DB, id, dir, param string) ([]string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	tables := []struct {
		name, query string
		write       exportJob
	}{
		{"market_daily", `SELECT tick, region_id, commodity_id, price_krm, stock, demand, volume FROM market_daily WHERE world_id=? ORDER BY tick, region_id, commodity_id`, columnBatch(func(rows *sql.Rows, p *MarketPoint) error {
			return rows.Scan(&p.Tick, &p.RegionID, &p.CmdID, &p.PriceKRM, &p.Stock, &p.Demand, &p.Volume)
		})},
		{"market_ohlc", `SELECT bucket, granularity, start_tick, end_tick, region_id, commodity_id, open_krm, high_krm, low_krm, close_krm, volume FROM market_ohlc WHERE world_id=? ORDER BY start_tick, region_id, commodity_id`, columnBatch(func(rows *sql.Rows, p *OHLCRecord) error {
			return rows.Scan(&p.Bucket, &p.Granularity, &p.StartTick, &p.EndTick, &p.RegionID, &p.CommodityID, &p.OpenKRM, &p.HighKRM, &p.LowKRM, &p.CloseKRM, &p.Volume)
		})},
		{"monetary_daily", `SELECT tick, faction_id, global_cpi, global_pp, total_supply_krm, total_reserve_krm, reserve_backing_ratio, faction_reserve_krm, faction_liquidity_krm, trade_balance_krm, local_cpi, purchasing_power, sovereign_spread, idr_per_krm, local_idr_per_krm FROM monetary_daily WHERE world_id=? ORDER BY tick, faction_id`, columnBatch(func(rows *sql.Rows, p *MonetaryPoint) error {
			return rows.Scan(&p.Tick, &p.FactionID, &p.GlobalCPI, &p.GlobalPurchasingPower, &p.TotalSupplyKRM, &p.TotalReserveKRM, &p.ReserveBackingRatio, &p.FactionReserveKRM, &p.FactionLiquidityKRM, &p.TradeBalanceKRM, &p.LocalCPI, &p.PurchasingPower, &p.SovereignSpread, &p.IDRPerKRM, &p.LocalIDRPerKRM)
		})},
		{"currency_intraday", `SELECT day_tick, slot, ts_ms, global_cpi, idr_per_krm, krm_per_idr, trade_units, active_routes, storms FROM currency_intraday WHERE world_id=? ORDER BY ts_ms, day_tick, slot`, columnBatch(func(rows *sql.Rows, p *IntradayPoint) error {
			return rows.Scan(&p.DayTick, &p.Slot, &p.TimestampMS, &p.GlobalCPI, &p.IDRPerKRM, &p.KRMPerIDR, &p.TradeUnits, &p.ActiveRoutes, &p.Storms)
		})},
		{"demography_monthly", `SELECT tick, region_id, population, net_migration, sentiment, food_security FROM demography_monthly WHERE world_id=? ORDER BY tick, region_id`, columnBatch(func(rows *sql.Rows, p *DemographyPoint) error {
			return rows.Scan(&p.Tick, &p.RegionID, &p.Population, &p.NetMigration, &p.Sentiment, &p.FoodSecurity)
		})},
		{"world_events", `SELECT id, tick, date, kind, scope, target, cause_event_id, severity, message FROM world_events WHERE world_id=? ORDER BY tick DESC, id DESC`, columnBatch(func(rows *sql.Rows, p *EventParquetRow) error {
			return rows.Scan(&p.ID, &p.Tick, &p.Date, &p.Kind, &p.Scope, &p.Target, &p.CauseEventID, &p.Severity, &p.Message)
		})},
	}
	var paths []string
	for _, table := range tables {
		rows, err := db.Query(strings.Replace(table.query, "?", param, 1), id)
		if err != nil {
			return nil, err
		}
		if !rows.Next() {
			err := rows.Err()
			rows.Close()
			if err != nil {
				return nil, err
			}
			continue
		}
		path := filepath.Join(dir, table.name+".parquet")
		err = table.write(rows, path)
		rows.Close()
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}
