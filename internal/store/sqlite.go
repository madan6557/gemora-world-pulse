package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"morneven.com/gemora-world-pulse/internal/sim"
)

// SQLiteStore implements Store using pure-Go SQLite WAL mode.
type SQLiteStore struct {
	db                 *sql.DB
	vacuumAfterCompact bool
}

// SetVacuumAfterCompact configures whether CompactHistory runs VACUUM after pruning rows.
func (s *SQLiteStore) SetVacuumAfterCompact(v bool) {
	s.vacuumAfterCompact = v
}

// OpenSQLite opens (or creates) a SQLite database tuned for long-running World Pulse workloads.
func OpenSQLite(path string) (*SQLiteStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(FILE)&_pragma=cache_size(-32000)&_pragma=busy_timeout(5000)&_pragma=auto_vacuum(INCREMENTAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // single-writer deterministic engine
	if err := initSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLiteStore{db: db}, nil
}

func initSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS world_checkpoints (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			payload BLOB NOT NULL,
			PRIMARY KEY (world_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS market_daily (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			region_id TEXT NOT NULL,
			commodity_id TEXT NOT NULL,
			price_krm REAL NOT NULL,
			stock REAL NOT NULL,
			demand REAL NOT NULL,
			volume REAL NOT NULL,
			PRIMARY KEY (world_id, region_id, commodity_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS market_ohlc (
			world_id TEXT NOT NULL,
			granularity TEXT NOT NULL,
			bucket TEXT NOT NULL,
			start_tick INTEGER NOT NULL,
			end_tick INTEGER NOT NULL,
			region_id TEXT NOT NULL,
			commodity_id TEXT NOT NULL,
			open_krm REAL NOT NULL,
			high_krm REAL NOT NULL,
			low_krm REAL NOT NULL,
			close_krm REAL NOT NULL,
			volume REAL NOT NULL,
			PRIMARY KEY (world_id, granularity, region_id, commodity_id, bucket)
		);`,
		`CREATE TABLE IF NOT EXISTS weather_daily (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			region_id TEXT NOT NULL,
			weather TEXT NOT NULL,
			temp_c REAL NOT NULL,
			rainfall REAL NOT NULL,
			harvest_mult REAL NOT NULL,
			PRIMARY KEY (world_id, region_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS monetary_daily (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			faction_id TEXT NOT NULL,
			global_cpi REAL NOT NULL,
			global_pp REAL NOT NULL,
			total_supply_krm REAL NOT NULL,
			total_reserve_krm REAL NOT NULL,
			reserve_backing_ratio REAL NOT NULL,
			faction_reserve_krm REAL NOT NULL,
			faction_liquidity_krm REAL NOT NULL,
			trade_balance_krm REAL NOT NULL,
			local_cpi REAL NOT NULL,
			purchasing_power REAL NOT NULL,
			sovereign_spread REAL NOT NULL,
			idr_per_krm REAL NOT NULL DEFAULT 1200.0,
			local_idr_per_krm REAL NOT NULL DEFAULT 1200.0,
			PRIMARY KEY (world_id, faction_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS route_daily (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			route_id TEXT NOT NULL,
			active INTEGER NOT NULL,
			status TEXT NOT NULL,
			travel_days REAL NOT NULL,
			load_qty REAL NOT NULL,
			PRIMARY KEY (world_id, route_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS resource_weekly (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			region_id TEXT NOT NULL,
			commodity_id TEXT NOT NULL,
			remaining REAL NOT NULL,
			capacity REAL NOT NULL,
			PRIMARY KEY (world_id, region_id, commodity_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS demography_monthly (
			world_id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			region_id TEXT NOT NULL,
			population REAL NOT NULL,
			net_migration REAL NOT NULL,
			sentiment REAL NOT NULL,
			food_security REAL NOT NULL,
			PRIMARY KEY (world_id, region_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS state_deltas (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			world_id TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			field TEXT NOT NULL,
			value TEXT NOT NULL,
			valid_from_tick INTEGER NOT NULL,
			valid_to_tick INTEGER
		);`,
		`CREATE INDEX IF NOT EXISTS idx_deltas_lookup ON state_deltas(world_id, entity_type, entity_id, field, valid_to_tick);`,
		`CREATE TABLE IF NOT EXISTS world_events (
			world_id TEXT NOT NULL,
			id TEXT NOT NULL,
			tick INTEGER NOT NULL,
			date TEXT NOT NULL,
			kind TEXT NOT NULL,
			scope TEXT NOT NULL,
			target TEXT NOT NULL,
			cause_event_id TEXT NOT NULL,
			severity TEXT NOT NULL,
			message TEXT NOT NULL,
			metrics_json TEXT NOT NULL,
			PRIMARY KEY (world_id, id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_events_tick ON world_events(world_id, tick DESC);`,
		`CREATE TABLE IF NOT EXISTS news_deliveries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			world_id TEXT NOT NULL,
			event_id TEXT NOT NULL,
			origin_region TEXT NOT NULL,
			target_region TEXT NOT NULL,
			published_tick INTEGER NOT NULL,
			arrived_tick INTEGER NOT NULL,
			latency_days INTEGER NOT NULL,
			headline TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_news_region ON news_deliveries(world_id, target_region, arrived_tick DESC);`,
		`CREATE TABLE IF NOT EXISTS world_meta (
			world_id TEXT NOT NULL,
			key TEXT NOT NULL,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (world_id, key)
		);`,
		`CREATE TABLE IF NOT EXISTS currency_intraday (
			world_id TEXT NOT NULL,
			day_tick INTEGER NOT NULL,
			slot INTEGER NOT NULL,
			ts_ms INTEGER NOT NULL,
			global_cpi REAL NOT NULL,
			idr_per_krm REAL NOT NULL,
			krm_per_idr REAL NOT NULL,
			trade_units REAL NOT NULL,
			active_routes INTEGER NOT NULL,
			storms INTEGER NOT NULL,
			PRIMARY KEY (world_id, day_tick, slot)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_currency_intraday_ts ON currency_intraday(world_id, ts_ms DESC);`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	for _, alter := range []string{
		`ALTER TABLE monetary_daily ADD COLUMN idr_per_krm REAL NOT NULL DEFAULT 1200.0;`,
		`ALTER TABLE monetary_daily ADD COLUMN local_idr_per_krm REAL NOT NULL DEFAULT 1200.0;`,
	} {
		if _, err := db.Exec(alter); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
			return err
		}
	}
	return nil
}

func (s *SQLiteStore) Close() error { return s.db.Close() }

// SaveTickBatch persists one or many simulated days inside a single SQLite transaction.
func (s *SQLiteStore) SaveTickBatch(worldID string, results []sim.TickResult) error {
	return s.save(worldID, results, 0, nil, nil)
}
func (s *SQLiteStore) CommitPulse(worldID string, results []sim.TickResult, tick int64, payload []byte) error {
	return s.save(worldID, results, tick, payload, nil)
}

func (s *SQLiteStore) CommitIntraday(worldID string, step sim.IntradayStepResult, tick int64, payload []byte) error {
	return s.CommitIntradayBatch(worldID, []sim.IntradayStepResult{step}, tick, payload)
}

func (s *SQLiteStore) CommitIntradayBatch(worldID string, steps []sim.IntradayStepResult, tick int64, payload []byte) error {
	if len(steps) == 0 && payload == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmtID, err := tx.Prepare(`INSERT INTO currency_intraday(world_id,day_tick,slot,ts_ms,global_cpi,idr_per_krm,krm_per_idr,trade_units,active_routes,storms) VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(world_id,day_tick,slot) DO UPDATE SET ts_ms=excluded.ts_ms,global_cpi=excluded.global_cpi,idr_per_krm=excluded.idr_per_krm,krm_per_idr=excluded.krm_per_idr,trade_units=excluded.trade_units,active_routes=excluded.active_routes,storms=excluded.storms`)
	if err != nil {
		return err
	}
	defer stmtID.Close()
	stmtMkt, err := tx.Prepare(`INSERT OR REPLACE INTO market_daily(world_id,tick,region_id,commodity_id,price_krm,stock,demand,volume) VALUES(?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtMkt.Close()
	stmtWth, err := tx.Prepare(`INSERT OR REPLACE INTO weather_daily(world_id,tick,region_id,weather,temp_c,rainfall,harvest_mult) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtWth.Close()
	stmtMon, err := tx.Prepare(`INSERT OR REPLACE INTO monetary_daily(world_id,tick,faction_id,global_cpi,global_pp,total_supply_krm,total_reserve_krm,reserve_backing_ratio,faction_reserve_krm,faction_liquidity_krm,trade_balance_krm,local_cpi,purchasing_power,sovereign_spread,idr_per_krm,local_idr_per_krm) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtMon.Close()
	stmtRt, err := tx.Prepare(`INSERT OR REPLACE INTO route_daily(world_id,tick,route_id,active,status,travel_days,load_qty) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtRt.Close()
	stmtRes, err := tx.Prepare(`INSERT OR REPLACE INTO resource_weekly(world_id,tick,region_id,commodity_id,remaining,capacity) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtRes.Close()
	stmtDem, err := tx.Prepare(`INSERT OR REPLACE INTO demography_monthly(world_id,tick,region_id,population,net_migration,sentiment,food_security) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtDem.Close()
	stmtEv, err := tx.Prepare(`INSERT OR REPLACE INTO world_events(world_id,id,tick,date,kind,scope,target,cause_event_id,severity,message,metrics_json) VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtEv.Close()
	stmtNews, err := tx.Prepare(`INSERT INTO news_deliveries(world_id,event_id,origin_region,target_region,published_tick,arrived_tick,latency_days,headline) VALUES(?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtNews.Close()
	stmtCloseDelta, err := tx.Prepare(`UPDATE state_deltas SET valid_to_tick=? WHERE world_id=? AND entity_type=? AND entity_id=? AND field=? AND valid_to_tick IS NULL`)
	if err != nil {
		return err
	}
	defer stmtCloseDelta.Close()
	stmtOpenDelta, err := tx.Prepare(`INSERT INTO state_deltas(world_id,entity_type,entity_id,field,value,valid_from_tick,valid_to_tick) VALUES(?,?,?,?,?,?,NULL)`)
	if err != nil {
		return err
	}
	defer stmtOpenDelta.Close()

	for _, step := range steps {
		p := step.Intraday
		if _, err := stmtID.Exec(worldID, p.DayTick, p.Slot, p.TimestampMS, p.GlobalCPI, p.IDRPerKRM, p.KRMPerIDR, p.TradeUnits, p.ActiveRoutes, p.Storms); err != nil {
			return err
		}
		for _, ev := range step.Events {
			mj := "{}"
			if len(ev.Metrics) > 0 {
				if b, mErr := json.Marshal(ev.Metrics); mErr == nil {
					mj = string(b)
				}
			}
			if _, err := stmtEv.Exec(worldID, ev.ID, ev.Tick, ev.Date, ev.Kind, ev.Scope, ev.Target, ev.CauseEventID, ev.Severity, ev.Message, mj); err != nil {
				return err
			}
		}
		for _, nd := range step.DeliveredNews {
			if _, err := stmtNews.Exec(worldID, nd.EventID, nd.OriginRegion, nd.TargetRegion, nd.PublishedTick, nd.ArrivedTick, nd.LatencyDays, nd.Headline); err != nil {
				return err
			}
		}
		for _, d := range step.Deltas {
			if _, err := stmtCloseDelta.Exec(d.FromTick, worldID, d.EntityType, d.EntityID, d.Field); err != nil {
				return err
			}
			if _, err := stmtOpenDelta.Exec(worldID, d.EntityType, d.EntityID, d.Field, d.Value, d.FromTick); err != nil {
				return err
			}
		}
		if res := step.DailyResult; res != nil {
			for _, m := range res.MarketRows {
				if _, err := stmtMkt.Exec(worldID, m.Tick, m.RegionID, m.CommodityID, m.PriceKRM, m.Stock, m.Demand, m.Volume); err != nil {
					return err
				}
			}
			for _, w := range res.WeatherRows {
				if _, err := stmtWth.Exec(worldID, w.Tick, w.RegionID, w.Weather, w.TempC, w.Rainfall, w.HarvestMult); err != nil {
					return err
				}
			}
			for _, m := range res.MonetaryRows {
				if _, err := stmtMon.Exec(worldID, m.Tick, m.FactionID, m.GlobalCPI, m.GlobalPurchasingPower, m.TotalSupplyKRM, m.TotalReserveKRM, m.ReserveBackingRatio, m.FactionReserveKRM, m.FactionLiquidityKRM, m.TradeBalanceKRM, m.LocalCPI, m.PurchasingPower, m.SovereignSpread, m.IDRPerKRM, m.LocalIDRPerKRM); err != nil {
					return err
				}
			}
			for _, rt := range res.RouteRows {
				act := 0
				if rt.Active {
					act = 1
				}
				if _, err := stmtRt.Exec(worldID, rt.Tick, rt.RouteID, act, rt.Status, rt.TravelDays, rt.Load); err != nil {
					return err
				}
			}
			for _, rr := range res.ResourceRows {
				if _, err := stmtRes.Exec(worldID, rr.Tick, rr.RegionID, rr.CommodityID, rr.Remaining, rr.Capacity); err != nil {
					return err
				}
			}
			for _, dm := range res.DemographyRows {
				if _, err := stmtDem.Exec(worldID, dm.Tick, dm.RegionID, dm.Population, dm.NetMigration, dm.Sentiment, dm.FoodSecurity); err != nil {
					return err
				}
			}
		}
	}
	if payload != nil {
		if _, err := tx.Exec(`INSERT INTO world_checkpoints(world_id,tick,created_at,payload) VALUES(?,?,?,?) ON CONFLICT(world_id,tick) DO UPDATE SET created_at=excluded.created_at,payload=excluded.payload`, worldID, tick, time.Now().UTC().Format(time.RFC3339), payload); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM world_checkpoints WHERE world_id=? AND tick < ?`, worldID, tick-1); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *SQLiteStore) save(worldID string, results []sim.TickResult, tick int64, payload []byte, monthly []OHLCRecord) error {
	if len(results) == 0 && payload == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmtMkt, err := tx.Prepare(`INSERT OR REPLACE INTO market_daily(world_id,tick,region_id,commodity_id,price_krm,stock,demand,volume) VALUES(?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtMkt.Close()
	stmtWth, err := tx.Prepare(`INSERT OR REPLACE INTO weather_daily(world_id,tick,region_id,weather,temp_c,rainfall,harvest_mult) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtWth.Close()
	stmtMon, err := tx.Prepare(`INSERT OR REPLACE INTO monetary_daily(world_id,tick,faction_id,global_cpi,global_pp,total_supply_krm,total_reserve_krm,reserve_backing_ratio,faction_reserve_krm,faction_liquidity_krm,trade_balance_krm,local_cpi,purchasing_power,sovereign_spread,idr_per_krm,local_idr_per_krm) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtMon.Close()
	stmtRt, err := tx.Prepare(`INSERT OR REPLACE INTO route_daily(world_id,tick,route_id,active,status,travel_days,load_qty) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtRt.Close()
	stmtRes, err := tx.Prepare(`INSERT OR REPLACE INTO resource_weekly(world_id,tick,region_id,commodity_id,remaining,capacity) VALUES(?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtRes.Close()
	stmtDem, err := tx.Prepare(`INSERT OR REPLACE INTO demography_monthly(world_id,tick,region_id,population,net_migration,sentiment,food_security) VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtDem.Close()
	stmtEv, err := tx.Prepare(`INSERT OR REPLACE INTO world_events(world_id,id,tick,date,kind,scope,target,cause_event_id,severity,message,metrics_json) VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtEv.Close()
	stmtNews, err := tx.Prepare(`INSERT INTO news_deliveries(world_id,event_id,origin_region,target_region,published_tick,arrived_tick,latency_days,headline) VALUES(?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmtNews.Close()
	stmtCloseDelta, err := tx.Prepare(`UPDATE state_deltas SET valid_to_tick=? WHERE world_id=? AND entity_type=? AND entity_id=? AND field=? AND valid_to_tick IS NULL`)
	if err != nil {
		return err
	}
	defer stmtCloseDelta.Close()
	stmtOpenDelta, err := tx.Prepare(`INSERT INTO state_deltas(world_id,entity_type,entity_id,field,value,valid_from_tick,valid_to_tick) VALUES(?,?,?,?,?,?,NULL)`)
	if err != nil {
		return err
	}
	defer stmtOpenDelta.Close()

	for _, res := range results {
		for _, m := range res.MarketRows {
			if _, err := stmtMkt.Exec(worldID, m.Tick, m.RegionID, m.CommodityID, m.PriceKRM, m.Stock, m.Demand, m.Volume); err != nil {
				return err
			}
		}
		for _, w := range res.WeatherRows {
			if _, err := stmtWth.Exec(worldID, w.Tick, w.RegionID, w.Weather, w.TempC, w.Rainfall, w.HarvestMult); err != nil {
				return err
			}
		}
		for _, m := range res.MonetaryRows {
			if _, err := stmtMon.Exec(worldID, m.Tick, m.FactionID, m.GlobalCPI, m.GlobalPurchasingPower, m.TotalSupplyKRM, m.TotalReserveKRM, m.ReserveBackingRatio, m.FactionReserveKRM, m.FactionLiquidityKRM, m.TradeBalanceKRM, m.LocalCPI, m.PurchasingPower, m.SovereignSpread, m.IDRPerKRM, m.LocalIDRPerKRM); err != nil {
				return err
			}
		}
		for _, rt := range res.RouteRows {
			act := 0
			if rt.Active {
				act = 1
			}
			if _, err := stmtRt.Exec(worldID, rt.Tick, rt.RouteID, act, rt.Status, rt.TravelDays, rt.Load); err != nil {
				return err
			}
		}
		for _, rr := range res.ResourceRows {
			if _, err := stmtRes.Exec(worldID, rr.Tick, rr.RegionID, rr.CommodityID, rr.Remaining, rr.Capacity); err != nil {
				return err
			}
		}
		for _, dm := range res.DemographyRows {
			if _, err := stmtDem.Exec(worldID, dm.Tick, dm.RegionID, dm.Population, dm.NetMigration, dm.Sentiment, dm.FoodSecurity); err != nil {
				return err
			}
		}
		for _, ev := range res.Events {
			mj := "{}"
			if len(ev.Metrics) > 0 {
				if b, mErr := json.Marshal(ev.Metrics); mErr == nil {
					mj = string(b)
				}
			}
			if _, err := stmtEv.Exec(worldID, ev.ID, ev.Tick, ev.Date, ev.Kind, ev.Scope, ev.Target, ev.CauseEventID, ev.Severity, ev.Message, mj); err != nil {
				return err
			}
		}
		for _, nd := range res.DeliveredNews {
			if _, err := stmtNews.Exec(worldID, nd.EventID, nd.OriginRegion, nd.TargetRegion, nd.PublishedTick, nd.ArrivedTick, nd.LatencyDays, nd.Headline); err != nil {
				return err
			}
		}
		for _, d := range res.Deltas {
			if _, err := stmtCloseDelta.Exec(d.FromTick, worldID, d.EntityType, d.EntityID, d.Field); err != nil {
				return err
			}
			if _, err := stmtOpenDelta.Exec(worldID, d.EntityType, d.EntityID, d.Field, d.Value, d.FromTick); err != nil {
				return err
			}
		}
	}
	if len(monthly) > 0 {
		stmt, err := tx.Prepare(`INSERT INTO market_ohlc(world_id,granularity,bucket,start_tick,end_tick,region_id,commodity_id,open_krm,high_krm,low_krm,close_krm,volume) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, c := range monthly {
			if _, err := stmt.Exec(worldID, c.Granularity, c.Bucket, c.StartTick, c.EndTick, c.RegionID, c.CommodityID, c.OpenKRM, c.HighKRM, c.LowKRM, c.CloseKRM, c.Volume); err != nil {
				return err
			}
		}
	}
	if payload != nil {
		if _, err := tx.Exec(`INSERT INTO world_checkpoints(world_id,tick,created_at,payload) VALUES(?,?,?,?) ON CONFLICT(world_id,tick) DO UPDATE SET created_at=excluded.created_at,payload=excluded.payload`, worldID, tick, time.Now().UTC().Format(time.RFC3339), payload); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM world_checkpoints WHERE world_id=? AND tick < ?`, worldID, tick-2); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLiteStore) SaveCheckpoint(worldID string, tick int64, payload []byte) error {
	_, err := s.db.Exec(
		`INSERT OR REPLACE INTO world_checkpoints(world_id, tick, created_at, payload) VALUES(?,?,?,?)`,
		worldID, tick, time.Now().UTC().Format(time.RFC3339), payload,
	)
	return err
}

func (s *SQLiteStore) LoadLatestCheckpoint(worldID string) (int64, []byte, bool, error) {
	var tick int64
	var payload []byte
	err := s.db.QueryRow(`SELECT tick, payload FROM world_checkpoints WHERE world_id=? ORDER BY tick DESC LIMIT 1`, worldID).Scan(&tick, &payload)
	if err == sql.ErrNoRows {
		return 0, nil, false, nil
	}
	if err != nil {
		return 0, nil, false, err
	}
	return tick, payload, true, nil
}

// CompactHistory rolls daily market rows older than keepDailyDays into weekly OHLC candles,
// writes Parquet archives when archiveDir is non-empty, and prunes hot daily rows.
func (s *SQLiteStore) CompactHistory(worldID string, currentTick int64, keepDailyDays int, archiveDir string) (CompactReport, error) {
	var rep CompactReport
	cutoff := (currentTick - int64(keepDailyDays)) / 28 * 28
	if cutoff <= 0 {
		return rep, nil
	}

	// Roll up into 28-day Gemora monthly OHLC buckets.
	rows, err := s.db.Query(`
		SELECT region_id, commodity_id, (tick / 28) AS m_bucket, tick, price_krm, volume
		FROM market_daily
		WHERE world_id = ? AND tick < ?
		ORDER BY region_id, commodity_id, m_bucket, tick ASC
	`, worldID, cutoff)
	if err != nil {
		return rep, err
	}
	type key struct {
		reg, cmd string
		bucket   int64
	}
	candles := make(map[key]*OHLCRecord)
	var order []key
	for rows.Next() {
		var reg, cmd string
		var mb, tick int64
		var price, vol float64
		if err := rows.Scan(&reg, &cmd, &mb, &tick, &price, &vol); err != nil {
			_ = rows.Close()
			return rep, err
		}
		rep.RolledUpMarketRows++
		k := key{reg: reg, cmd: cmd, bucket: mb}
		c, ok := candles[k]
		if !ok {
			c = &OHLCRecord{
				Bucket: fmt.Sprintf("M%04d", mb), Granularity: "monthly",
				StartTick: tick, EndTick: tick,
				RegionID: reg, CommodityID: cmd,
				OpenKRM: price, HighKRM: price, LowKRM: price, CloseKRM: price, Volume: vol,
			}
			candles[k] = c
			order = append(order, k)
		} else {
			if price > c.HighKRM {
				c.HighKRM = price
			}
			if price < c.LowKRM {
				c.LowKRM = price
			}
			c.CloseKRM = price
			c.EndTick = tick
			c.Volume += vol
		}
	}
	_ = rows.Close()

	if len(order) > 0 {
		tx, err := s.db.Begin()
		if err != nil {
			return rep, err
		}
		defer func() { _ = tx.Rollback() }()
		stmt, err := tx.Prepare(`INSERT OR REPLACE INTO market_ohlc(world_id,granularity,bucket,start_tick,end_tick,region_id,commodity_id,open_krm,high_krm,low_krm,close_krm,volume) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
		if err != nil {
			return rep, err
		}
		defer stmt.Close()
		for _, k := range order {
			c := candles[k]
			if _, err := stmt.Exec(worldID, c.Granularity, c.Bucket, c.StartTick, c.EndTick, c.RegionID, c.CommodityID, c.OpenKRM, c.HighKRM, c.LowKRM, c.CloseKRM, c.Volume); err != nil {
				return rep, err
			}
			rep.CreatedOHLCCandles++
		}
		if err := tx.Commit(); err != nil {
			return rep, err
		}
	}

	// Export Parquet before pruning hot rows so cold archives stay complete.
	if archiveDir != "" {
		files, err := s.ExportAllParquet(worldID, archiveDir)
		if err != nil {
			return rep, err
		}
		rep.ArchivedFiles = len(files)
	}

	txPrune, err := s.db.Begin()
	if err != nil {
		return rep, err
	}
	defer func() { _ = txPrune.Rollback() }()
	pruneStmts := []struct {
		query string
		args  []any
	}{
		{`DELETE FROM market_daily WHERE world_id=? AND tick < ?`, []any{worldID, cutoff}},
		{`DELETE FROM weather_daily WHERE world_id=? AND tick < ?`, []any{worldID, cutoff}},
		{`DELETE FROM route_daily WHERE world_id=? AND tick < ?`, []any{worldID, cutoff}},
		{`DELETE FROM resource_weekly WHERE world_id=? AND tick < ?`, []any{worldID, cutoff}},
		{`DELETE FROM monetary_daily WHERE world_id=? AND faction_id != '' AND tick < ?`, []any{worldID, cutoff}},
	}
	if currentTick > 90 {
		pruneStmts = append(pruneStmts, struct {
			query string
			args  []any
		}{`DELETE FROM news_deliveries WHERE world_id=? AND arrived_tick < ?`, []any{worldID, currentTick - 90}})
	}
	for _, ps := range pruneStmts {
		res, err := txPrune.Exec(ps.query, ps.args...)
		if err != nil {
			return rep, err
		}
		pruned, _ := res.RowsAffected()
		rep.PrunedDailyRows += pruned
	}
	if err := txPrune.Commit(); err != nil {
		return rep, err
	}

	_, _ = s.db.Exec(`PRAGMA incremental_vacuum(200);`)
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	if s.vacuumAfterCompact && rep.PrunedDailyRows > 0 {
		if _, err := s.db.Exec(`VACUUM;`); err != nil {
			return rep, fmt.Errorf("vacuum after compact failed: %w", err)
		}
		_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	}
	return rep, nil
}

// ExportAllParquet writes Parquet Zstd archives for all major analytical tables.
func (s *SQLiteStore) ExportAllParquet(worldID, outDir string) ([]string, error) {
	return exportTables(s.db, worldID, outDir, "?")
}

func (s *SQLiteStore) GetMarketHistory(worldID, regionID, commodityID string, limit int) ([]MarketPoint, error) {
	if limit <= 0 {
		limit = 364
	}
	rows, err := s.db.Query(`
		SELECT tick, region_id, commodity_id, price_krm, stock, demand, volume
		FROM market_daily WHERE world_id=? AND region_id=? AND commodity_id=?
		ORDER BY tick DESC LIMIT ?
	`, worldID, regionID, commodityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MarketPoint
	for rows.Next() {
		var p MarketPoint
		if err := rows.Scan(&p.Tick, &p.RegionID, &p.CmdID, &p.PriceKRM, &p.Stock, &p.Demand, &p.Volume); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	reverse(out)
	return out, nil
}

func (s *SQLiteStore) GetMarketOHLC(worldID, regionID, commodityID string, limit int) ([]OHLCRecord, error) {
	if limit <= 0 {
		limit = 130
	}
	rows, err := s.db.Query(`
		SELECT bucket, granularity, start_tick, end_tick, region_id, commodity_id, open_krm, high_krm, low_krm, close_krm, volume
		FROM market_ohlc WHERE world_id=? AND region_id=? AND commodity_id=?
		ORDER BY start_tick DESC LIMIT ?
	`, worldID, regionID, commodityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OHLCRecord
	for rows.Next() {
		var r OHLCRecord
		if err := rows.Scan(&r.Bucket, &r.Granularity, &r.StartTick, &r.EndTick, &r.RegionID, &r.CommodityID, &r.OpenKRM, &r.HighKRM, &r.LowKRM, &r.CloseKRM, &r.Volume); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	reverse(out)
	return out, nil
}

func (s *SQLiteStore) GetMonetaryHistory(worldID, factionID string, limit int) ([]MonetaryPoint, error) {
	if limit <= 0 {
		limit = 364
	}
	rows, err := s.db.Query(`
		SELECT tick, faction_id, global_cpi, global_pp, total_supply_krm, total_reserve_krm, reserve_backing_ratio,
		       faction_reserve_krm, faction_liquidity_krm, trade_balance_krm, local_cpi, purchasing_power, sovereign_spread,
		       idr_per_krm, local_idr_per_krm
		FROM monetary_daily WHERE world_id=? AND faction_id=?
		ORDER BY tick DESC LIMIT ?
	`, worldID, factionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonetaryPoint
	for rows.Next() {
		var p MonetaryPoint
		if err := rows.Scan(&p.Tick, &p.FactionID, &p.GlobalCPI, &p.GlobalPurchasingPower, &p.TotalSupplyKRM, &p.TotalReserveKRM, &p.ReserveBackingRatio,
			&p.FactionReserveKRM, &p.FactionLiquidityKRM, &p.TradeBalanceKRM, &p.LocalCPI, &p.PurchasingPower, &p.SovereignSpread,
			&p.IDRPerKRM, &p.LocalIDRPerKRM); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	reverse(out)
	return out, nil
}

func (s *SQLiteStore) GetCurrencyIntraday(worldID string, sinceMS int64, limit int) ([]IntradayPoint, error) {
	if limit <= 0 {
		limit = 2000
	}
	var rows *sql.Rows
	var err error
	if sinceMS > 0 {
		rows, err = s.db.Query(`
			SELECT day_tick, slot, ts_ms, global_cpi, idr_per_krm, krm_per_idr, trade_units, active_routes, storms
			FROM currency_intraday WHERE world_id=? AND ts_ms >= ?
			ORDER BY ts_ms DESC LIMIT ?
		`, worldID, sinceMS, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT day_tick, slot, ts_ms, global_cpi, idr_per_krm, krm_per_idr, trade_units, active_routes, storms
			FROM currency_intraday WHERE world_id=?
			ORDER BY ts_ms DESC LIMIT ?
		`, worldID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IntradayPoint
	for rows.Next() {
		var p IntradayPoint
		if err := rows.Scan(&p.DayTick, &p.Slot, &p.TimestampMS, &p.GlobalCPI, &p.IDRPerKRM, &p.KRMPerIDR, &p.TradeUnits, &p.ActiveRoutes, &p.Storms); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	reverse(out)
	return out, nil
}

func (s *SQLiteStore) GetMeta(worldID, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM world_meta WHERE world_id=? AND key=?`, worldID, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *SQLiteStore) SetMeta(worldID, key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO world_meta(world_id,key,value,updated_at) VALUES(?,?,?,?)
		 ON CONFLICT(world_id,key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`,
		worldID, key, value, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

func (s *SQLiteStore) ResetWorld(worldID string) error {
	tables := []string{
		"world_checkpoints", "market_daily", "market_ohlc", "weather_daily",
		"monetary_daily", "route_daily", "resource_weekly", "demography_monthly",
		"state_deltas", "world_events", "news_deliveries", "currency_intraday",
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, tbl := range tables {
		if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE world_id=?", worldID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, _ = s.db.Exec(`VACUUM;`)
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	return nil
}

func (s *SQLiteStore) GetEvents(worldID string, limit int) ([]sim.WorldEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, tick, date, kind, scope, target, cause_event_id, severity, message, metrics_json
		FROM world_events WHERE world_id=? ORDER BY tick DESC LIMIT ?
	`, worldID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sim.WorldEvent
	for rows.Next() {
		var ev sim.WorldEvent
		var mj string
		if err := rows.Scan(&ev.ID, &ev.Tick, &ev.Date, &ev.Kind, &ev.Scope, &ev.Target, &ev.CauseEventID, &ev.Severity, &ev.Message, &mj); err != nil {
			return nil, err
		}
		if mj != "" && mj != "{}" {
			_ = json.Unmarshal([]byte(mj), &ev.Metrics)
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *SQLiteStore) GetNewsForRegion(worldID, regionID string, limit int) ([]sim.NewsDelivery, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if regionID == "" {
		rows, err = s.db.Query(`
			SELECT event_id, origin_region, target_region, published_tick, arrived_tick, latency_days, headline
			FROM news_deliveries WHERE world_id=? ORDER BY arrived_tick DESC LIMIT ?
		`, worldID, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT event_id, origin_region, target_region, published_tick, arrived_tick, latency_days, headline
			FROM news_deliveries WHERE world_id=? AND target_region=? ORDER BY arrived_tick DESC LIMIT ?
		`, worldID, regionID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sim.NewsDelivery
	for rows.Next() {
		var n sim.NewsDelivery
		if err := rows.Scan(&n.EventID, &n.OriginRegion, &n.TargetRegion, &n.PublishedTick, &n.ArrivedTick, &n.LatencyDays, &n.Headline); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

func (s *SQLiteStore) GetDeltas(worldID, entityType string, limit int) ([]sim.StateDelta, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if entityType == "" {
		rows, err = s.db.Query(`
			SELECT entity_type, entity_id, field, value, valid_from_tick, valid_to_tick
			FROM state_deltas WHERE world_id=? ORDER BY valid_from_tick DESC LIMIT ?
		`, worldID, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT entity_type, entity_id, field, value, valid_from_tick, valid_to_tick
			FROM state_deltas WHERE world_id=? AND entity_type=? ORDER BY valid_from_tick DESC LIMIT ?
		`, worldID, entityType, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sim.StateDelta
	for rows.Next() {
		var d sim.StateDelta
		var to sql.NullInt64
		if err := rows.Scan(&d.EntityType, &d.EntityID, &d.Field, &d.Value, &d.FromTick, &to); err != nil {
			return nil, err
		}
		if to.Valid {
			v := to.Int64
			d.ToTick = &v
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *SQLiteStore) Stats(worldID string) (map[string]int64, error) {
	tables := []string{"market_daily", "market_ohlc", "weather_daily", "monetary_daily", "currency_intraday", "route_daily", "resource_weekly", "demography_monthly", "state_deltas", "world_events", "news_deliveries"}
	res := make(map[string]int64, len(tables))
	for _, tbl := range tables {
		var n int64
		if err := s.db.QueryRow("SELECT COUNT(*) FROM "+tbl+" WHERE world_id=?", worldID).Scan(&n); err == nil {
			res[tbl] = n
		}
	}
	return res, nil
}

func reverse[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
