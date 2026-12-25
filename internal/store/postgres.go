package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"morneven.com/gemora-world-pulse/internal/sim"
)

// PostgresStore implements Store on PostgreSQL (pure-Go pgx/v5 driver, CGO_ENABLED=0).
type PostgresStore struct {
	db *sql.DB
}

// OpenAuto selects PostgresStore for postgres:// / postgresql:// DSNs and SQLiteStore otherwise.
func OpenAuto(dsnOrPath string, vacuumAfterCompact bool) (Store, error) {
	lower := strings.ToLower(strings.TrimSpace(dsnOrPath))
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		return OpenPostgres(dsnOrPath)
	}
	st, err := OpenSQLite(dsnOrPath)
	if err != nil {
		return nil, err
	}
	st.SetVacuumAfterCompact(vacuumAfterCompact)
	return st, nil
}

// OpenPostgres opens a pooled PostgreSQL connection and initializes the schema idempotently.
func OpenPostgres(dsn string) (*PostgresStore, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := initPostgresSchema(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &PostgresStore{db: db}, nil
}

func initPostgresSchema(db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS world_checkpoints (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			created_at TEXT NOT NULL,
			payload BYTEA NOT NULL,
			PRIMARY KEY (world_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS market_daily (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			region_id TEXT NOT NULL,
			commodity_id TEXT NOT NULL,
			price_krm DOUBLE PRECISION NOT NULL,
			stock DOUBLE PRECISION NOT NULL,
			demand DOUBLE PRECISION NOT NULL,
			volume DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (world_id, region_id, commodity_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS market_ohlc (
			world_id TEXT NOT NULL,
			granularity TEXT NOT NULL,
			bucket TEXT NOT NULL,
			start_tick BIGINT NOT NULL,
			end_tick BIGINT NOT NULL,
			region_id TEXT NOT NULL,
			commodity_id TEXT NOT NULL,
			open_krm DOUBLE PRECISION NOT NULL,
			high_krm DOUBLE PRECISION NOT NULL,
			low_krm DOUBLE PRECISION NOT NULL,
			close_krm DOUBLE PRECISION NOT NULL,
			volume DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (world_id, granularity, region_id, commodity_id, bucket)
		);`,
		`CREATE TABLE IF NOT EXISTS weather_daily (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			region_id TEXT NOT NULL,
			weather TEXT NOT NULL,
			temp_c DOUBLE PRECISION NOT NULL,
			rainfall DOUBLE PRECISION NOT NULL,
			harvest_mult DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (world_id, region_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS monetary_daily (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			faction_id TEXT NOT NULL,
			global_cpi DOUBLE PRECISION NOT NULL,
			global_pp DOUBLE PRECISION NOT NULL,
			total_supply_krm DOUBLE PRECISION NOT NULL,
			total_reserve_krm DOUBLE PRECISION NOT NULL,
			reserve_backing_ratio DOUBLE PRECISION NOT NULL,
			faction_reserve_krm DOUBLE PRECISION NOT NULL,
			faction_liquidity_krm DOUBLE PRECISION NOT NULL,
			trade_balance_krm DOUBLE PRECISION NOT NULL,
			local_cpi DOUBLE PRECISION NOT NULL,
			purchasing_power DOUBLE PRECISION NOT NULL,
			sovereign_spread DOUBLE PRECISION NOT NULL,
			idr_per_krm DOUBLE PRECISION NOT NULL DEFAULT 1200.0,
			local_idr_per_krm DOUBLE PRECISION NOT NULL DEFAULT 1200.0,
			PRIMARY KEY (world_id, faction_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS route_daily (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			route_id TEXT NOT NULL,
			active INTEGER NOT NULL,
			status TEXT NOT NULL,
			travel_days DOUBLE PRECISION NOT NULL,
			load_qty DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (world_id, route_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS resource_weekly (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			region_id TEXT NOT NULL,
			commodity_id TEXT NOT NULL,
			remaining DOUBLE PRECISION NOT NULL,
			capacity DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (world_id, region_id, commodity_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS demography_monthly (
			world_id TEXT NOT NULL,
			tick BIGINT NOT NULL,
			region_id TEXT NOT NULL,
			population DOUBLE PRECISION NOT NULL,
			net_migration DOUBLE PRECISION NOT NULL,
			sentiment DOUBLE PRECISION NOT NULL,
			food_security DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (world_id, region_id, tick)
		);`,
		`CREATE TABLE IF NOT EXISTS state_deltas (
			id BIGSERIAL PRIMARY KEY,
			world_id TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			field TEXT NOT NULL,
			value TEXT NOT NULL,
			valid_from_tick BIGINT NOT NULL,
			valid_to_tick BIGINT
		);`,
		`CREATE INDEX IF NOT EXISTS idx_pg_deltas_lookup ON state_deltas(world_id, entity_type, entity_id, field, valid_to_tick);`,
		`CREATE TABLE IF NOT EXISTS world_events (
			world_id TEXT NOT NULL,
			id TEXT NOT NULL,
			tick BIGINT NOT NULL,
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
		`CREATE INDEX IF NOT EXISTS idx_pg_events_tick ON world_events(world_id, tick DESC);`,
		`CREATE TABLE IF NOT EXISTS news_deliveries (
			id BIGSERIAL PRIMARY KEY,
			world_id TEXT NOT NULL,
			event_id TEXT NOT NULL,
			origin_region TEXT NOT NULL,
			target_region TEXT NOT NULL,
			published_tick BIGINT NOT NULL,
			arrived_tick BIGINT NOT NULL,
			latency_days INTEGER NOT NULL,
			headline TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_pg_news_region ON news_deliveries(world_id, target_region, arrived_tick DESC);`,
		`CREATE TABLE IF NOT EXISTS world_meta (
			world_id TEXT NOT NULL,
			key TEXT NOT NULL,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			PRIMARY KEY (world_id, key)
		);`,
		`CREATE TABLE IF NOT EXISTS currency_intraday (
			world_id TEXT NOT NULL,
			day_tick BIGINT NOT NULL,
			slot INTEGER NOT NULL,
			ts_ms BIGINT NOT NULL,
			global_cpi DOUBLE PRECISION NOT NULL,
			idr_per_krm DOUBLE PRECISION NOT NULL,
			krm_per_idr DOUBLE PRECISION NOT NULL,
			trade_units DOUBLE PRECISION NOT NULL,
			active_routes INTEGER NOT NULL,
			storms INTEGER NOT NULL,
			PRIMARY KEY (world_id, day_tick, slot)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_pg_currency_intraday_ts ON currency_intraday(world_id, ts_ms DESC);`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	for _, alter := range []string{
		`ALTER TABLE monetary_daily ADD COLUMN IF NOT EXISTS idr_per_krm DOUBLE PRECISION NOT NULL DEFAULT 1200.0;`,
		`ALTER TABLE monetary_daily ADD COLUMN IF NOT EXISTS local_idr_per_krm DOUBLE PRECISION NOT NULL DEFAULT 1200.0;`,
	} {
		if _, err := db.Exec(alter); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) Close() error { return s.db.Close() }

func (s *PostgresStore) SaveTickBatch(worldID string, results []sim.TickResult) error {
	return s.save(worldID, results, 0, nil, nil)
}
func (s *PostgresStore) CommitPulse(worldID string, results []sim.TickResult, tick int64, payload []byte) error {
	return s.save(worldID, results, tick, payload, nil)
}

func (s *PostgresStore) CommitIntraday(worldID string, step sim.IntradayStepResult, tick int64, payload []byte) error {
	return s.CommitIntradayBatch(worldID, []sim.IntradayStepResult{step}, tick, payload)
}

func (s *PostgresStore) CommitIntradayBatch(worldID string, steps []sim.IntradayStepResult, tick int64, payload []byte) error {
	if len(steps) == 0 && payload == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmtID, err := tx.Prepare(`INSERT INTO currency_intraday(world_id,day_tick,slot,ts_ms,global_cpi,idr_per_krm,krm_per_idr,trade_units,active_routes,storms)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (world_id,day_tick,slot) DO UPDATE SET ts_ms=EXCLUDED.ts_ms,global_cpi=EXCLUDED.global_cpi,idr_per_krm=EXCLUDED.idr_per_krm,krm_per_idr=EXCLUDED.krm_per_idr,trade_units=EXCLUDED.trade_units,active_routes=EXCLUDED.active_routes,storms=EXCLUDED.storms`)
	if err != nil {
		return err
	}
	defer stmtID.Close()
	stmtMkt, err := tx.Prepare(`INSERT INTO market_daily(world_id,tick,region_id,commodity_id,price_krm,stock,demand,volume)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (world_id,region_id,commodity_id,tick) DO UPDATE SET price_krm=EXCLUDED.price_krm,stock=EXCLUDED.stock,demand=EXCLUDED.demand,volume=EXCLUDED.volume`)
	if err != nil {
		return err
	}
	defer stmtMkt.Close()
	stmtWth, err := tx.Prepare(`INSERT INTO weather_daily(world_id,tick,region_id,weather,temp_c,rainfall,harvest_mult)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (world_id,region_id,tick) DO UPDATE SET weather=EXCLUDED.weather,temp_c=EXCLUDED.temp_c,rainfall=EXCLUDED.rainfall,harvest_mult=EXCLUDED.harvest_mult`)
	if err != nil {
		return err
	}
	defer stmtWth.Close()
	stmtMon, err := tx.Prepare(`INSERT INTO monetary_daily(world_id,tick,faction_id,global_cpi,global_pp,total_supply_krm,total_reserve_krm,reserve_backing_ratio,faction_reserve_krm,faction_liquidity_krm,trade_balance_krm,local_cpi,purchasing_power,sovereign_spread,idr_per_krm,local_idr_per_krm)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (world_id,faction_id,tick) DO UPDATE SET global_cpi=EXCLUDED.global_cpi,global_pp=EXCLUDED.global_pp,total_supply_krm=EXCLUDED.total_supply_krm,total_reserve_krm=EXCLUDED.total_reserve_krm,reserve_backing_ratio=EXCLUDED.reserve_backing_ratio,faction_reserve_krm=EXCLUDED.faction_reserve_krm,faction_liquidity_krm=EXCLUDED.faction_liquidity_krm,trade_balance_krm=EXCLUDED.trade_balance_krm,local_cpi=EXCLUDED.local_cpi,purchasing_power=EXCLUDED.purchasing_power,sovereign_spread=EXCLUDED.sovereign_spread,idr_per_krm=EXCLUDED.idr_per_krm,local_idr_per_krm=EXCLUDED.local_idr_per_krm`)
	if err != nil {
		return err
	}
	defer stmtMon.Close()
	stmtRt, err := tx.Prepare(`INSERT INTO route_daily(world_id,tick,route_id,active,status,travel_days,load_qty)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (world_id,route_id,tick) DO UPDATE SET active=EXCLUDED.active,status=EXCLUDED.status,travel_days=EXCLUDED.travel_days,load_qty=EXCLUDED.load_qty`)
	if err != nil {
		return err
	}
	defer stmtRt.Close()
	stmtRes, err := tx.Prepare(`INSERT INTO resource_weekly(world_id,tick,region_id,commodity_id,remaining,capacity)
		VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT (world_id,region_id,commodity_id,tick) DO UPDATE SET remaining=EXCLUDED.remaining,capacity=EXCLUDED.capacity`)
	if err != nil {
		return err
	}
	defer stmtRes.Close()
	stmtDem, err := tx.Prepare(`INSERT INTO demography_monthly(world_id,tick,region_id,population,net_migration,sentiment,food_security)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (world_id,region_id,tick) DO UPDATE SET population=EXCLUDED.population,net_migration=EXCLUDED.net_migration,sentiment=EXCLUDED.sentiment,food_security=EXCLUDED.food_security`)
	if err != nil {
		return err
	}
	defer stmtDem.Close()
	stmtEv, err := tx.Prepare(`INSERT INTO world_events(world_id,id,tick,date,kind,scope,target,cause_event_id,severity,message,metrics_json)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (world_id,id) DO UPDATE SET message=EXCLUDED.message,metrics_json=EXCLUDED.metrics_json`)
	if err != nil {
		return err
	}
	defer stmtEv.Close()
	stmtNews, err := tx.Prepare(`INSERT INTO news_deliveries(world_id,event_id,origin_region,target_region,published_tick,arrived_tick,latency_days,headline)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)`)
	if err != nil {
		return err
	}
	defer stmtNews.Close()
	stmtCloseDelta, err := tx.Prepare(`UPDATE state_deltas SET valid_to_tick=$1 WHERE world_id=$2 AND entity_type=$3 AND entity_id=$4 AND field=$5 AND valid_to_tick IS NULL`)
	if err != nil {
		return err
	}
	defer stmtCloseDelta.Close()
	stmtOpenDelta, err := tx.Prepare(`INSERT INTO state_deltas(world_id,entity_type,entity_id,field,value,valid_from_tick,valid_to_tick) VALUES($1,$2,$3,$4,$5,$6,NULL)`)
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
		if _, err := tx.Exec(`INSERT INTO world_checkpoints(world_id,tick,created_at,payload) VALUES($1,$2,$3,$4) ON CONFLICT(world_id,tick) DO UPDATE SET created_at=excluded.created_at,payload=excluded.payload`, worldID, tick, time.Now().UTC().Format(time.RFC3339), payload); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM world_checkpoints WHERE world_id=$1 AND tick < $2`, worldID, tick-1); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *PostgresStore) save(worldID string, results []sim.TickResult, tick int64, payload []byte, monthly []OHLCRecord) error {
	if len(results) == 0 && payload == nil {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmtMkt, err := tx.Prepare(`INSERT INTO market_daily(world_id,tick,region_id,commodity_id,price_krm,stock,demand,volume)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (world_id,region_id,commodity_id,tick) DO UPDATE SET price_krm=EXCLUDED.price_krm,stock=EXCLUDED.stock,demand=EXCLUDED.demand,volume=EXCLUDED.volume`)
	if err != nil {
		return err
	}
	defer stmtMkt.Close()
	stmtWth, err := tx.Prepare(`INSERT INTO weather_daily(world_id,tick,region_id,weather,temp_c,rainfall,harvest_mult)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (world_id,region_id,tick) DO UPDATE SET weather=EXCLUDED.weather,temp_c=EXCLUDED.temp_c,rainfall=EXCLUDED.rainfall,harvest_mult=EXCLUDED.harvest_mult`)
	if err != nil {
		return err
	}
	defer stmtWth.Close()
	stmtMon, err := tx.Prepare(`INSERT INTO monetary_daily(world_id,tick,faction_id,global_cpi,global_pp,total_supply_krm,total_reserve_krm,reserve_backing_ratio,faction_reserve_krm,faction_liquidity_krm,trade_balance_krm,local_cpi,purchasing_power,sovereign_spread,idr_per_krm,local_idr_per_krm)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (world_id,faction_id,tick) DO UPDATE SET global_cpi=EXCLUDED.global_cpi,global_pp=EXCLUDED.global_pp,total_supply_krm=EXCLUDED.total_supply_krm,total_reserve_krm=EXCLUDED.total_reserve_krm,reserve_backing_ratio=EXCLUDED.reserve_backing_ratio,faction_reserve_krm=EXCLUDED.faction_reserve_krm,faction_liquidity_krm=EXCLUDED.faction_liquidity_krm,trade_balance_krm=EXCLUDED.trade_balance_krm,local_cpi=EXCLUDED.local_cpi,purchasing_power=EXCLUDED.purchasing_power,sovereign_spread=EXCLUDED.sovereign_spread,idr_per_krm=EXCLUDED.idr_per_krm,local_idr_per_krm=EXCLUDED.local_idr_per_krm`)
	if err != nil {
		return err
	}
	defer stmtMon.Close()
	stmtRt, err := tx.Prepare(`INSERT INTO route_daily(world_id,tick,route_id,active,status,travel_days,load_qty)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (world_id,route_id,tick) DO UPDATE SET active=EXCLUDED.active,status=EXCLUDED.status,travel_days=EXCLUDED.travel_days,load_qty=EXCLUDED.load_qty`)
	if err != nil {
		return err
	}
	defer stmtRt.Close()
	stmtRes, err := tx.Prepare(`INSERT INTO resource_weekly(world_id,tick,region_id,commodity_id,remaining,capacity)
		VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT (world_id,region_id,commodity_id,tick) DO UPDATE SET remaining=EXCLUDED.remaining,capacity=EXCLUDED.capacity`)
	if err != nil {
		return err
	}
	defer stmtRes.Close()
	stmtDem, err := tx.Prepare(`INSERT INTO demography_monthly(world_id,tick,region_id,population,net_migration,sentiment,food_security)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (world_id,region_id,tick) DO UPDATE SET population=EXCLUDED.population,net_migration=EXCLUDED.net_migration,sentiment=EXCLUDED.sentiment,food_security=EXCLUDED.food_security`)
	if err != nil {
		return err
	}
	defer stmtDem.Close()
	stmtEv, err := tx.Prepare(`INSERT INTO world_events(world_id,id,tick,date,kind,scope,target,cause_event_id,severity,message,metrics_json)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (world_id,id) DO UPDATE SET message=EXCLUDED.message,metrics_json=EXCLUDED.metrics_json`)
	if err != nil {
		return err
	}
	defer stmtEv.Close()
	stmtNews, err := tx.Prepare(`INSERT INTO news_deliveries(world_id,event_id,origin_region,target_region,published_tick,arrived_tick,latency_days,headline)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)`)
	if err != nil {
		return err
	}
	defer stmtNews.Close()
	stmtCloseDelta, err := tx.Prepare(`UPDATE state_deltas SET valid_to_tick=$1 WHERE world_id=$2 AND entity_type=$3 AND entity_id=$4 AND field=$5 AND valid_to_tick IS NULL`)
	if err != nil {
		return err
	}
	defer stmtCloseDelta.Close()
	stmtOpenDelta, err := tx.Prepare(`INSERT INTO state_deltas(world_id,entity_type,entity_id,field,value,valid_from_tick,valid_to_tick) VALUES($1,$2,$3,$4,$5,$6,NULL)`)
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

	if payload != nil {
		if _, err := tx.Exec(`INSERT INTO world_checkpoints(world_id,tick,created_at,payload) VALUES($1,$2,$3,$4) ON CONFLICT(world_id,tick) DO UPDATE SET created_at=excluded.created_at,payload=excluded.payload`, worldID, tick, time.Now().UTC().Format(time.RFC3339), payload); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM world_checkpoints WHERE world_id=$1 AND tick < $2`, worldID, tick-2); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *PostgresStore) SaveCheckpoint(worldID string, tick int64, payload []byte) error {
	_, err := s.db.Exec(
		`INSERT INTO world_checkpoints(world_id,tick,created_at,payload) VALUES($1,$2,$3,$4)
		 ON CONFLICT (world_id,tick) DO UPDATE SET created_at=EXCLUDED.created_at,payload=EXCLUDED.payload`,
		worldID, tick, time.Now().UTC().Format(time.RFC3339), payload,
	)
	return err
}

func (s *PostgresStore) LoadLatestCheckpoint(worldID string) (int64, []byte, bool, error) {
	var tick int64
	var payload []byte
	err := s.db.QueryRow(`SELECT tick, payload FROM world_checkpoints WHERE world_id=$1 ORDER BY tick DESC LIMIT 1`, worldID).Scan(&tick, &payload)
	if err == sql.ErrNoRows {
		return 0, nil, false, nil
	}
	if err != nil {
		return 0, nil, false, err
	}
	return tick, payload, true, nil
}

func (s *PostgresStore) CompactHistory(worldID string, currentTick int64, keepDailyDays int, archiveDir string) (CompactReport, error) {
	var rep CompactReport
	cutoff := (currentTick - int64(keepDailyDays)) / 28 * 28
	if cutoff <= 0 {
		return rep, nil
	}

	rows, err := s.db.Query(`
		SELECT region_id, commodity_id, (tick / 28) AS m_bucket, tick, price_krm, volume
		FROM market_daily
		WHERE world_id = $1 AND tick < $2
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
		stmt, err := tx.Prepare(`INSERT INTO market_ohlc(world_id,granularity,bucket,start_tick,end_tick,region_id,commodity_id,open_krm,high_krm,low_krm,close_krm,volume)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
			ON CONFLICT (world_id,granularity,region_id,commodity_id,bucket) DO UPDATE SET start_tick=EXCLUDED.start_tick,end_tick=EXCLUDED.end_tick,open_krm=EXCLUDED.open_krm,high_krm=EXCLUDED.high_krm,low_krm=EXCLUDED.low_krm,close_krm=EXCLUDED.close_krm,volume=EXCLUDED.volume`)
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
		{`DELETE FROM market_daily WHERE world_id=$1 AND tick < $2`, []any{worldID, cutoff}},
		{`DELETE FROM weather_daily WHERE world_id=$1 AND tick < $2`, []any{worldID, cutoff}},
		{`DELETE FROM route_daily WHERE world_id=$1 AND tick < $2`, []any{worldID, cutoff}},
		{`DELETE FROM resource_weekly WHERE world_id=$1 AND tick < $2`, []any{worldID, cutoff}},
		{`DELETE FROM monetary_daily WHERE world_id=$1 AND faction_id != '' AND tick < $2`, []any{worldID, cutoff}},
	}
	if currentTick > 90 {
		pruneStmts = append(pruneStmts, struct {
			query string
			args  []any
		}{`DELETE FROM news_deliveries WHERE world_id=$1 AND arrived_tick < $2`, []any{worldID, currentTick - 90}})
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
	return rep, nil
}

func (s *PostgresStore) ExportAllParquet(worldID, outDir string) ([]string, error) {
	return exportTables(s.db, worldID, outDir, "$1")
}

func (s *PostgresStore) GetMarketHistory(worldID, regionID, commodityID string, limit int) ([]MarketPoint, error) {
	if limit <= 0 {
		limit = 364
	}
	rows, err := s.db.Query(`
		SELECT tick, region_id, commodity_id, price_krm, stock, demand, volume
		FROM market_daily WHERE world_id=$1 AND region_id=$2 AND commodity_id=$3
		ORDER BY tick DESC LIMIT $4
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

func (s *PostgresStore) GetMarketOHLC(worldID, regionID, commodityID string, limit int) ([]OHLCRecord, error) {
	if limit <= 0 {
		limit = 130
	}
	rows, err := s.db.Query(`
		SELECT bucket, granularity, start_tick, end_tick, region_id, commodity_id, open_krm, high_krm, low_krm, close_krm, volume
		FROM market_ohlc WHERE world_id=$1 AND region_id=$2 AND commodity_id=$3
		ORDER BY start_tick DESC LIMIT $4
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

func (s *PostgresStore) GetMonetaryHistory(worldID, factionID string, limit int) ([]MonetaryPoint, error) {
	if limit <= 0 {
		limit = 364
	}
	rows, err := s.db.Query(`
		SELECT tick, faction_id, global_cpi, global_pp, total_supply_krm, total_reserve_krm, reserve_backing_ratio,
		       faction_reserve_krm, faction_liquidity_krm, trade_balance_krm, local_cpi, purchasing_power, sovereign_spread,
		       idr_per_krm, local_idr_per_krm
		FROM monetary_daily WHERE world_id=$1 AND faction_id=$2
		ORDER BY tick DESC LIMIT $3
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

func (s *PostgresStore) GetCurrencyIntraday(worldID string, sinceMS int64, limit int) ([]IntradayPoint, error) {
	if limit <= 0 {
		limit = 2000
	}
	var rows *sql.Rows
	var err error
	if sinceMS > 0 {
		rows, err = s.db.Query(`
			SELECT day_tick, slot, ts_ms, global_cpi, idr_per_krm, krm_per_idr, trade_units, active_routes, storms
			FROM currency_intraday WHERE world_id=$1 AND ts_ms >= $2
			ORDER BY ts_ms DESC LIMIT $3
		`, worldID, sinceMS, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT day_tick, slot, ts_ms, global_cpi, idr_per_krm, krm_per_idr, trade_units, active_routes, storms
			FROM currency_intraday WHERE world_id=$1
			ORDER BY ts_ms DESC LIMIT $2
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

func (s *PostgresStore) GetMeta(worldID, key string) (string, bool, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM world_meta WHERE world_id=$1 AND key=$2`, worldID, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func (s *PostgresStore) SetMeta(worldID, key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO world_meta(world_id,key,value,updated_at) VALUES($1,$2,$3,$4)
		 ON CONFLICT (world_id,key) DO UPDATE SET value=EXCLUDED.value,updated_at=EXCLUDED.updated_at`,
		worldID, key, value, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

func (s *PostgresStore) ResetWorld(worldID string) error {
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
		if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE world_id=$1", worldID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *PostgresStore) GetEvents(worldID string, limit int) ([]sim.WorldEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, tick, date, kind, scope, target, cause_event_id, severity, message, metrics_json
		FROM world_events WHERE world_id=$1 ORDER BY tick DESC LIMIT $2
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

func (s *PostgresStore) GetNewsForRegion(worldID, regionID string, limit int) ([]sim.NewsDelivery, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if regionID == "" {
		rows, err = s.db.Query(`
			SELECT event_id, origin_region, target_region, published_tick, arrived_tick, latency_days, headline
			FROM news_deliveries WHERE world_id=$1 ORDER BY arrived_tick DESC LIMIT $2
		`, worldID, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT event_id, origin_region, target_region, published_tick, arrived_tick, latency_days, headline
			FROM news_deliveries WHERE world_id=$1 AND target_region=$2 ORDER BY arrived_tick DESC LIMIT $3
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

func (s *PostgresStore) GetDeltas(worldID, entityType string, limit int) ([]sim.StateDelta, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if entityType == "" {
		rows, err = s.db.Query(`
			SELECT entity_type, entity_id, field, value, valid_from_tick, valid_to_tick
			FROM state_deltas WHERE world_id=$1 ORDER BY valid_from_tick DESC LIMIT $2
		`, worldID, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT entity_type, entity_id, field, value, valid_from_tick, valid_to_tick
			FROM state_deltas WHERE world_id=$1 AND entity_type=$2 ORDER BY valid_from_tick DESC LIMIT $3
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

func (s *PostgresStore) Stats(worldID string) (map[string]int64, error) {
	tables := []string{"market_daily", "market_ohlc", "weather_daily", "monetary_daily", "currency_intraday", "route_daily", "resource_weekly", "demography_monthly", "state_deltas", "world_events", "news_deliveries"}
	res := make(map[string]int64, len(tables))
	for _, tbl := range tables {
		var n int64
		if err := s.db.QueryRow("SELECT COUNT(*) FROM "+tbl+" WHERE world_id=$1", worldID).Scan(&n); err == nil {
			res[tbl] = n
		}
	}
	return res, nil
}
