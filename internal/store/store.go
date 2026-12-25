package store

import (
	"morneven.com/gemora-world-pulse/internal/sim"
)

// OHLCRecord aggregates daily commodity prices into weekly/monthly OHLCV candles.
type OHLCRecord struct {
	Bucket      string  `json:"bucket" parquet:"bucket"`
	Granularity string  `json:"granularity" parquet:"granularity"` // "weekly" | "monthly"
	StartTick   int64   `json:"start_tick" parquet:"start_tick"`
	EndTick     int64   `json:"end_tick" parquet:"end_tick"`
	RegionID    string  `json:"region_id" parquet:"region_id"`
	CommodityID string  `json:"commodity_id" parquet:"commodity_id"`
	OpenKRM     float64 `json:"open_krm" parquet:"open_krm"`
	HighKRM     float64 `json:"high_krm" parquet:"high_krm"`
	LowKRM      float64 `json:"low_krm" parquet:"low_krm"`
	CloseKRM    float64 `json:"close_krm" parquet:"close_krm"`
	Volume      float64 `json:"volume" parquet:"volume"`
}

// MarketPoint is a daily price point returned by history endpoints.
type MarketPoint struct {
	Tick     int64   `json:"tick" parquet:"tick"`
	RegionID string  `json:"region_id" parquet:"region_id"`
	CmdID    string  `json:"commodity_id" parquet:"commodity_id"`
	PriceKRM float64 `json:"price_krm" parquet:"price_krm"`
	Stock    float64 `json:"stock" parquet:"stock"`
	Demand   float64 `json:"demand" parquet:"demand"`
	Volume   float64 `json:"volume" parquet:"volume"`
}

// MonetaryPoint stores single-currency Kron (KRM) global or per-faction daily telemetry.
type MonetaryPoint struct {
	Tick                  int64   `json:"tick" parquet:"tick"`
	FactionID             string  `json:"faction_id" parquet:"faction_id"`
	GlobalCPI             float64 `json:"global_cpi" parquet:"global_cpi"`
	GlobalPurchasingPower float64 `json:"global_purchasing_power" parquet:"global_purchasing_power"`
	TotalSupplyKRM        float64 `json:"total_supply_krm" parquet:"total_supply_krm"`
	TotalReserveKRM       float64 `json:"total_reserve_krm" parquet:"total_reserve_krm"`
	ReserveBackingRatio   float64 `json:"reserve_backing_ratio" parquet:"reserve_backing_ratio"`
	FactionReserveKRM     float64 `json:"faction_reserve_krm" parquet:"faction_reserve_krm"`
	FactionLiquidityKRM   float64 `json:"faction_liquidity_krm" parquet:"faction_liquidity_krm"`
	TradeBalanceKRM       float64 `json:"trade_balance_krm" parquet:"trade_balance_krm"`
	LocalCPI              float64 `json:"local_cpi" parquet:"local_cpi"`
	PurchasingPower       float64 `json:"purchasing_power" parquet:"purchasing_power"`
	SovereignSpread       float64 `json:"sovereign_spread" parquet:"sovereign_spread"`
	IDRPerKRM             float64 `json:"idr_per_krm" parquet:"idr_per_krm"`
	LocalIDRPerKRM        float64 `json:"local_idr_per_krm" parquet:"local_idr_per_krm"`
}

// IntradayPoint stores a permanent 30-minute Gemora Kron (KRM) observation.
type IntradayPoint struct {
	DayTick      int64   `json:"day_tick" parquet:"day_tick"`
	Slot         int     `json:"slot" parquet:"slot"`
	TimestampMS  int64   `json:"ts_ms" parquet:"ts_ms"`
	GlobalCPI    float64 `json:"global_cpi" parquet:"global_cpi"`
	IDRPerKRM    float64 `json:"idr_per_krm" parquet:"idr_per_krm"`
	KRMPerIDR    float64 `json:"krm_per_idr" parquet:"krm_per_idr"`
	TradeUnits   float64 `json:"trade_units" parquet:"trade_units"`
	ActiveRoutes int     `json:"active_routes" parquet:"active_routes"`
	Storms       int     `json:"storms" parquet:"storms"`
}

// DemographyPoint stores monthly region population & social metrics.
type DemographyPoint struct {
	Tick         int64   `json:"tick" parquet:"tick"`
	RegionID     string  `json:"region_id" parquet:"region_id"`
	Population   float64 `json:"population" parquet:"population"`
	NetMigration float64 `json:"net_migration" parquet:"net_migration"`
	Sentiment    float64 `json:"sentiment" parquet:"sentiment"`
	FoodSecurity float64 `json:"food_security" parquet:"food_security"`
}

// EventParquetRow is a flat representation of WorldEvent suitable for Parquet analytics.
type EventParquetRow struct {
	ID           string `json:"id" parquet:"id"`
	Tick         int64  `json:"tick" parquet:"tick"`
	Date         string `json:"date" parquet:"date"`
	Kind         string `json:"kind" parquet:"kind"`
	Scope        string `json:"scope" parquet:"scope"`
	Target       string `json:"target" parquet:"target"`
	CauseEventID string `json:"cause_event_id" parquet:"cause_event_id"`
	Severity     string `json:"severity" parquet:"severity"`
	Message      string `json:"message" parquet:"message"`
}

// CompactReport summarizes OHLC downsampling, pruning, and Parquet archival.
type CompactReport struct {
	RolledUpMarketRows int64 `json:"rolled_up_market_rows"`
	CreatedOHLCCandles int64 `json:"created_ohlc_candles"`
	PrunedDailyRows    int64 `json:"pruned_daily_rows"`
	ArchivedFiles      int   `json:"archived_files"`
}

// Store abstracts persistence so SQLite WAL can later be swapped for PostgreSQL/TimescaleDB.
type Store interface {
	Close() error
	SaveTickBatch(worldID string, results []sim.TickResult) error
	CommitPulse(worldID string, results []sim.TickResult, tick int64, payload []byte) error
	CommitIntraday(worldID string, step sim.IntradayStepResult, tick int64, payload []byte) error
	CommitIntradayBatch(worldID string, steps []sim.IntradayStepResult, tick int64, payload []byte) error
	SaveCheckpoint(worldID string, tick int64, payload []byte) error
	LoadLatestCheckpoint(worldID string) (tick int64, payload []byte, found bool, err error)
	CompactHistory(worldID string, currentTick int64, keepDailyDays int, archiveDir string) (CompactReport, error)
	ExportAllParquet(worldID string, outDir string) ([]string, error)
	GetMarketHistory(worldID, regionID, commodityID string, limit int) ([]MarketPoint, error)
	GetMarketOHLC(worldID, regionID, commodityID string, limit int) ([]OHLCRecord, error)
	GetMonetaryHistory(worldID, factionID string, limit int) ([]MonetaryPoint, error)
	GetCurrencyIntraday(worldID string, sinceMS int64, limit int) ([]IntradayPoint, error)
	GetEvents(worldID string, limit int) ([]sim.WorldEvent, error)
	GetNewsForRegion(worldID, regionID string, limit int) ([]sim.NewsDelivery, error)
	GetDeltas(worldID, entityType string, limit int) ([]sim.StateDelta, error)
	GetMeta(worldID, key string) (string, bool, error)
	SetMeta(worldID, key, value string) error
	ResetWorld(worldID string) error
	Stats(worldID string) (map[string]int64, error)
}
