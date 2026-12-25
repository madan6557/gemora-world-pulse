package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"morneven.com/gemora-world-pulse/internal/api"
	"morneven.com/gemora-world-pulse/internal/sim"
	"morneven.com/gemora-world-pulse/internal/store"
	"morneven.com/gemora-world-pulse/internal/worldpack"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "chronicle":
		err = cmdChronicle(os.Args[2:])
	case "serve":
		err = cmdServe(os.Args[2:])
	case "sim":
		err = cmdSim(os.Args[2:])
	case "validate":
		err = cmdValidate(os.Args[2:])
	case "export":
		err = cmdExport(os.Args[2:])
	case "init-packs":
		err = cmdInitPacks(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown subcommand %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "worldpulse error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`Gemora World Pulse CLI (single currency: KRM)

Commands:
  chronicle   Build the 14–64 YAR annual atlas and resumable present checkpoint
  serve       Run HTTP/SSE API server with snapshot cache and scoped API keys
  sim         Run headless batch simulation (with optional multi-seed sweep & Parquet export)
  validate    Validate a declarative WorldPack directory
  export      Export existing SQLite/Postgres database tables to Zstd Parquet archives
  init-packs  Generate draft starter-mvp and benchmark-medium world packs`)
}

func envStr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch raw {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

// resolveListenAddr prefers explicit flag, then WORLDPULSE_LISTEN, then 0.0.0.0:$PORT, else 127.0.0.1:8190.
func resolveListenAddr(explicitFlag string, getenv func(string) string) string {
	if v := strings.TrimSpace(explicitFlag); v != "" {
		return v
	}
	if v := strings.TrimSpace(getenv("WORLDPULSE_LISTEN")); v != "" {
		return v
	}
	if port := strings.TrimSpace(getenv("PORT")); port != "" {
		if strings.Contains(port, ":") {
			return port
		}
		return "0.0.0.0:" + port
	}
	return "127.0.0.1:8190"
}

// resolveDBTarget prefers explicit flag, then DATABASE_URL, then WORLDPULSE_DB, else data/worldpulse.db.
func resolveDBTarget(explicitFlag string, getenv func(string) string) string {
	if explicitFlag != "" {
		return explicitFlag
	}
	if v := strings.TrimSpace(getenv("DATABASE_URL")); v != "" {
		return v
	}
	if v := strings.TrimSpace(getenv("WORLDPULSE_DB")); v != "" {
		return v
	}
	return "data/worldpulse.db"
}

func cmdInitPacks(args []string) error {
	fs := flag.NewFlagSet("init-packs", flag.ContinueOnError)
	outDir := fs.String("out", "worldpacks", "output root directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	for _, preset := range []string{"starter-mvp", "benchmark-medium"} {
		pack, err := worldpack.GenerateDraftPack(preset)
		if err != nil {
			return err
		}
		dir := filepath.Join(*outDir, preset)
		if err := worldpack.Save(dir, pack); err != nil {
			return err
		}
		fmt.Printf("initialized %s at %s (%d regions, %d commodities, %d factions, %d routes, currency=%s)\n",
			preset, dir, len(pack.Regions), len(pack.Commodities), len(pack.Factions), len(pack.Routes), pack.World.Currency.Code)
	}
	return nil
}

func cmdValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	worldDir := fs.String("world", envStr("WORLDPULSE_WORLD", "worldpacks/gemora"), "path to world pack directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pack, err := worldpack.Load(*worldDir)
	if err != nil {
		return err
	}
	fmt.Printf("valid world pack: id=%s status=%s currency=%s regions=%d commodities=%d factions=%d routes=%d\n",
		pack.World.ID, pack.World.Status, pack.World.Currency.Code,
		len(pack.Regions), len(pack.Commodities), len(pack.Factions), len(pack.Routes))
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	worldDir := fs.String("world", envStr("WORLDPULSE_WORLD", "worldpacks/gemora"), "world pack directory")
	listen := fs.String("listen", "", "HTTP listen address (default: $WORLDPULSE_LISTEN, 0.0.0.0:$PORT, or 127.0.0.1:8190)")
	dbPath := fs.String("db", "", "SQLite file path or postgres:// DSN (default: $DATABASE_URL, $WORLDPULSE_DB, or data/worldpulse.db)")
	noDB := fs.Bool("no-db", false, "disable database persistence")
	archiveDir := fs.String("parquet-out", envStr("WORLDPULSE_PARQUET_OUT", "data/parquet"), "Parquet archive directory for compaction")
	seed := fs.Uint64("seed", 0, "deterministic seed (0 = pack default)")
	keepDaily := fs.Int("keep-daily", envInt("WORLDPULSE_KEEP_DAILY", 364), "number of daily ticks kept hot in DB")
	vacuum := fs.Bool("vacuum", envBool("WORLDPULSE_SQLITE_VACUUM", false), "run SQLite VACUUM after compaction prunes rows")
	adminKey := fs.String("admin-key", os.Getenv("WORLDPULSE_ADMIN_KEY"), "admin control API key")
	readKeys := fs.String("read-keys", os.Getenv("WORLDPULSE_READ_KEYS"), "comma-separated service=key pairs")
	devOpenRead := fs.Bool("dev-open-read", envBool("WORLDPULSE_DEV_OPEN_READ", false), "allow unauthenticated read endpoints")
	rpm := fs.Int("rate-limit-rpm", envInt("WORLDPULSE_RATE_LIMIT_RPM", 120), "requests per minute per read service key")
	resetEpoch := fs.String("reset-epoch", envStr("WORLDPULSE_RESET_EPOCH", ""), "idempotent world reset marker")
	if err := fs.Parse(args); err != nil {
		return err
	}

	listenAddr := resolveListenAddr(*listen, os.Getenv)
	dbTarget := ""
	if !*noDB {
		dbTarget = resolveDBTarget(*dbPath, os.Getenv)
	}

	pack, err := worldpack.Load(*worldDir)
	if err != nil {
		return err
	}
	eng, err := sim.NewEngine(pack, *seed)
	if err != nil {
		return err
	}

	var st store.Store
	if dbTarget != "" {
		opened, err := store.OpenAuto(dbTarget, *vacuum)
		if err != nil {
			return err
		}
		defer opened.Close()
		st = opened
		if *resetEpoch != "" {
			curEpoch, _, err := st.GetMeta(pack.World.ID, "reset_epoch")
			if err != nil {
				return fmt.Errorf("failed reading reset_epoch: %w", err)
			}
			if curEpoch != *resetEpoch {
				log.Printf("resetting world=%s for epoch=%q (previous=%q)", pack.World.ID, *resetEpoch, curEpoch)
				if err := st.ResetWorld(pack.World.ID); err != nil {
					return fmt.Errorf("reset world failed: %w", err)
				}
				if err := st.SetMeta(pack.World.ID, "reset_epoch", *resetEpoch); err != nil {
					return fmt.Errorf("set reset_epoch failed: %w", err)
				}
			}
		}
		tick, payload, found, err := st.LoadLatestCheckpoint(pack.World.ID)
		if err != nil {
			return err
		}
		if found {
			if err := eng.LoadCheckpoint(payload); err != nil {
				return fmt.Errorf("cannot restore %s at %d: %w", pack.World.ID, tick, err)
			}
			if eng.Tick() != tick || (pack.World.ID == worldpack.CanonID && (eng.Anchor() <= 0 || tick <= sim.PresentTick)) {
				return fmt.Errorf("inconsistent live clock checkpoint")
			}
			log.Printf("restored checkpoint world=%s tick=%d slot=%d", pack.World.ID, tick, eng.Slot())
			if pts, err := st.GetCurrencyIntraday(pack.World.ID, 0, 1); err == nil && len(pts) == 0 {
				seedStep := sim.IntradayStepResult{Intraday: eng.CurrentIntradayRecord(time.Now().UnixMilli())}
				if err := st.CommitIntraday(pack.World.ID, seedStep, eng.Tick(), nil); err != nil {
					log.Printf("warning: initial intraday seed failed: %v", err)
				}
			}
		}
	}
	if pack.World.ID == worldpack.CanonID && eng.Anchor() == 0 {
		if *seed != 0 && *seed != pack.World.DefaultSeed {
			return fmt.Errorf("use sim for alternate seeds")
		}
		cp, err := os.ReadFile(filepath.Join(*worldDir, "present.gz"))
		if err != nil {
			return fmt.Errorf("missing chronicle: %w", err)
		}
		if err = eng.LoadCheckpoint(cp); err != nil {
			return err
		}
		if eng.Tick() != sim.PresentTick+1 {
			return fmt.Errorf("chronicle must end at the 50th anniversary")
		}
		eng.SetAnchor(time.Now().UnixMilli())
		if st != nil {
			cp, err = eng.SaveCheckpoint()
			if err != nil {
				return err
			}
			seedStep := sim.IntradayStepResult{Intraday: eng.CurrentIntradayRecord(eng.Anchor())}
			if err = st.CommitIntraday(pack.World.ID, seedStep, eng.Tick(), cp); err != nil {
				return err
			}
		}
	}

	s3Cfg := store.S3ArchiveConfig{
		Endpoint:    envStr("WORLDPULSE_S3_ENDPOINT", ""),
		Bucket:      envStr("WORLDPULSE_S3_BUCKET", ""),
		Region:      envStr("WORLDPULSE_S3_REGION", "garage"),
		AccessKey:   envStr("WORLDPULSE_S3_ACCESS_KEY", ""),
		SecretKey:   envStr("WORLDPULSE_S3_SECRET_KEY", ""),
		Prefix:      envStr("WORLDPULSE_S3_PREFIX", pack.World.ID),
		DeleteLocal: envBool("WORLDPULSE_S3_DELETE_LOCAL", false),
	}

	keyMap := parseReadKeys(*readKeys)
	srv, err := api.NewServer(eng, st, api.Config{
		WorldDir:      *worldDir,
		Seed:          *seed,
		KeepDailyDays: *keepDaily,
		ArchiveDir:    *archiveDir,
		S3Archive:     s3Cfg,
		Auth: api.AuthConfig{
			DevOpenRead:     *devOpenRead,
			AdminKey:        *adminKey,
			ReadKeys:        keyMap,
			RateLimitPerMin: *rpm,
		},
	})
	if err != nil {
		return err
	}

	httpSrv := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if pack.World.ID == worldpack.CanonID {
		go srv.RunClock(ctx)
	}

	go func() {
		log.Printf("gemora-world-pulse listening on http://%s (world=%s currency=%s dev_open_read=%v s3=%v)",
			listenAddr, pack.World.ID, pack.World.Currency.Code, *devOpenRead, s3Cfg.Enabled())
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server failed: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return httpSrv.Shutdown(shutdownCtx)
}

type simSummary struct {
	WorldID          string              `json:"world_id"`
	CurrencyCode     string              `json:"currency_code"`
	Seed             uint64              `json:"seed"`
	Years            int                 `json:"years"`
	TotalTicks       int                 `json:"total_ticks"`
	Regions          int                 `json:"regions"`
	Commodities      int                 `json:"commodities"`
	Factions         int                 `json:"factions"`
	Routes           int                 `json:"routes"`
	SimDurationSec   float64             `json:"sim_duration_sec"`
	DBWriteSec       float64             `json:"db_write_sec"`
	CompactSec       float64             `json:"compact_sec"`
	TotalDurationSec float64             `json:"total_duration_sec"`
	TicksPerSecond   float64             `json:"ticks_per_second"`
	PeakHeapAllocMB  float64             `json:"peak_heap_alloc_mb"`
	PeakSysMB        float64             `json:"peak_sys_mb"`
	SQLiteBytes      int64               `json:"sqlite_bytes"`
	ParquetBytes     int64               `json:"parquet_bytes"`
	CompressionRatio float64             `json:"compression_ratio"`
	EventsTotal      int                 `json:"events_total"`
	NewsDelivered    int                 `json:"news_delivered"`
	FinalCPI         float64             `json:"final_global_cpi"`
	FinalPP          float64             `json:"final_global_purchasing_power"`
	BaseIDRPerKRM    float64             `json:"base_idr_per_krm"`
	FinalIDRPerKRM   float64             `json:"final_idr_per_krm"`
	FinalPop         float64             `json:"final_total_population"`
	FinalStateHash   string              `json:"final_state_hash"`
	CompactReport    store.CompactReport `json:"compact_report"`
	SweepResults     []sweepRow          `json:"sweep_results,omitempty"`
}

type sweepRow struct {
	Seed           uint64  `json:"seed"`
	FinalCPI       float64 `json:"final_global_cpi"`
	FinalPP        float64 `json:"final_global_purchasing_power"`
	FinalIDRPerKRM float64 `json:"final_idr_per_krm"`
	FinalPop       float64 `json:"final_total_population"`
	Events         int     `json:"events"`
	Hash           string  `json:"state_hash"`
	DurSec         float64 `json:"duration_sec"`
}

func cmdSim(args []string) error {
	fs := flag.NewFlagSet("sim", flag.ContinueOnError)
	worldDir := fs.String("world", "worldpacks/benchmark-medium", "world pack directory")
	seed := fs.Uint64("seed", 2813, "deterministic simulation seed")
	years := fs.Int("years", 10, "simulated Gemora years (364 days each)")
	dbPath := fs.String("db", "", "optional SQLite path or postgres:// DSN")
	parquetOut := fs.String("parquet-out", "", "optional Parquet Zstd export directory")
	compact := fs.Bool("compact", false, "compact daily rows older than 364 days into 28-day OHLC candles")
	keepDaily := fs.Int("keep-daily", 364, "days retained hot in market_daily after compact")
	vacuum := fs.Bool("vacuum", false, "run SQLite VACUUM after compaction prunes rows")
	deferRollup := fs.Bool("defer-rollup", false, "write all daily rows before compaction for comparative benchmarks")
	batchSize := fs.Int("batch-size", 28, "ticks per DB transaction batch")
	summaryOut := fs.String("summary-json", "", "optional JSON summary output path")
	sweepSeeds := fs.Int("sweep-seeds", 0, "run parallel multi-seed sweep (in-memory) with N seeds")
	workers := fs.Int("workers", runtime.NumCPU(), "parallel worker count for --sweep-seeds")
	if err := fs.Parse(args); err != nil {
		return err
	}

	pack, err := worldpack.Load(*worldDir)
	if err != nil {
		return err
	}
	if *years < 1 || *batchSize < 1 || *keepDaily < 0 {
		return fmt.Errorf("invalid years, batch size or retention")
	}
	days := *years * pack.World.Calendar.MonthsPerYear * pack.World.Calendar.DaysPerMonth

	if *sweepSeeds > 0 {
		return runSweep(pack, *seed, *sweepSeeds, *workers, *years, days, *summaryOut)
	}

	tStart := time.Now()
	eng, err := sim.NewEngine(pack, *seed)
	if err != nil {
		return err
	}

	isPostgres := strings.HasPrefix(strings.ToLower(*dbPath), "postgres://") || strings.HasPrefix(strings.ToLower(*dbPath), "postgresql://")
	var st store.Store
	if *dbPath != "" {
		if !isPostgres {
			if _, err := os.Stat(*dbPath); !os.IsNotExist(err) {
				return fmt.Errorf("choose a new simulation database path: %s already exists or is unavailable", *dbPath)
			}
		}
		st, err = store.OpenAuto(*dbPath, *vacuum)
		if err != nil {
			return err
		}
		defer st.Close()
	}

	var cold store.CompactReport
	var simDur, dbDur, compactDur time.Duration
	var totalEvents, totalNews int
	var batch []sim.TickResult
	if st != nil {
		batch = make([]sim.TickResult, 0, *batchSize)
	}

	for d := 0; d < days; d++ {
		ts := time.Now()
		res := eng.StepDay()
		simDur += time.Since(ts)
		totalEvents += len(res.Events)
		totalNews += len(res.DeliveredNews)

		if st != nil {
			batch = append(batch, res)
			// At the anniversary start a partial month must go through the daily table.
			align := *compact && !*deferRollup && *batchSize == 28 && (res.Date.Tick+1)%28 == 0
			if align || len(batch) >= *batchSize || d == days-1 {
				tw := time.Now()
				var writeErr error
				if sql, ok := st.(*store.SQLiteStore); ok && *compact && !*deferRollup && len(batch) == 28 && batch[0].Date.Tick%28 == 0 && d+1 <= days-*keepDaily {
					cr, err := sql.SaveColdMonth(pack.World.ID, batch)
					writeErr = err
					cold.RolledUpMarketRows += cr.RolledUpMarketRows
					cold.CreatedOHLCCandles += cr.CreatedOHLCCandles
				} else {
					writeErr = st.SaveTickBatch(pack.World.ID, batch)
				}
				if err := writeErr; err != nil {
					return err
				}
				dbDur += time.Since(tw)
				batch = batch[:0]
			}
		}
	}

	var rep store.CompactReport
	if st != nil {
		cp, err := eng.SaveCheckpoint()
		if err != nil {
			return err
		}
		if err = st.SaveCheckpoint(pack.World.ID, eng.Tick(), cp); err != nil {
			return err
		}
		tc := time.Now()
		if *compact {
			rep, err = st.CompactHistory(pack.World.ID, eng.Tick(), *keepDaily, *parquetOut)
			rep.RolledUpMarketRows += cold.RolledUpMarketRows
			rep.CreatedOHLCCandles += cold.CreatedOHLCCandles
			if err != nil {
				return err
			}
		} else if *parquetOut != "" {
			files, err := st.ExportAllParquet(pack.World.ID, *parquetOut)
			if err != nil {
				return err
			}
			rep.ArchivedFiles = len(files)
		}
		compactDur = time.Since(tc)
		_ = st.Close()
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	snap := eng.Snapshot()
	totalDur := time.Since(tStart)

	var dbBytes, pqBytes int64
	if *dbPath != "" && !isPostgres {
		dbBytes = fileSize(*dbPath) + fileSize(*dbPath+"-wal")
	}
	if *parquetOut != "" {
		pqBytes = dirSize(*parquetOut)
	}
	ratio := 0.0
	if pqBytes > 0 && dbBytes > 0 {
		ratio = float64(dbBytes) / float64(pqBytes)
	}

	sum := simSummary{
		WorldID:          pack.World.ID,
		CurrencyCode:     pack.World.Currency.Code,
		Seed:             *seed,
		Years:            *years,
		TotalTicks:       days,
		Regions:          len(pack.Regions),
		Commodities:      len(pack.Commodities),
		Factions:         len(pack.Factions),
		Routes:           len(pack.Routes),
		SimDurationSec:   round3(simDur.Seconds()),
		DBWriteSec:       round3(dbDur.Seconds()),
		CompactSec:       round3(compactDur.Seconds()),
		TotalDurationSec: round3(totalDur.Seconds()),
		TicksPerSecond:   round2(float64(days) / maxFloat(simDur.Seconds(), 0.0001)),
		PeakHeapAllocMB:  round2(float64(ms.HeapAlloc) / (1024 * 1024)),
		PeakSysMB:        round2(float64(ms.Sys) / (1024 * 1024)),
		SQLiteBytes:      dbBytes,
		ParquetBytes:     pqBytes,
		CompressionRatio: round2(ratio),
		EventsTotal:      totalEvents,
		NewsDelivered:    totalNews,
		FinalCPI:         snap.GlobalCPI,
		FinalPP:          snap.GlobalPurchasingPower,
		BaseIDRPerKRM:    snap.BaseIDRPerKRM,
		FinalIDRPerKRM:   snap.IDRPerKRM,
		FinalPop:         snap.TotalPopulation,
		FinalStateHash:   eng.StateHash(),
		CompactReport:    rep,
	}

	outJSON, _ := json.MarshalIndent(sum, "", "  ")
	if *summaryOut != "" {
		if err := os.MkdirAll(filepath.Dir(*summaryOut), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(*summaryOut, outJSON, 0o644); err != nil {
			return err
		}
	}
	fmt.Println(string(outJSON))
	return nil
}

func runSweep(pack *worldpack.WorldPack, baseSeed uint64, count, workers, years, days int, summaryOut string) error {
	if workers <= 0 {
		workers = 1
	}
	tStart := time.Now()
	jobs := make(chan int, count)
	rows := make([]sweepRow, count)
	var wg sync.WaitGroup
	var firstErr error
	var errOnce sync.Once

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				s := baseSeed + uint64(idx)*7919
				ts := time.Now()
				eng, err := sim.NewEngine(pack, s)
				if err != nil {
					errOnce.Do(func() { firstErr = err })
					return
				}
				evCount := 0
				for d := 0; d < days; d++ {
					res := eng.StepDay()
					evCount += len(res.Events)
				}
				snap := eng.Snapshot()
				rows[idx] = sweepRow{
					Seed:           s,
					FinalCPI:       snap.GlobalCPI,
					FinalPP:        snap.GlobalPurchasingPower,
					FinalIDRPerKRM: snap.IDRPerKRM,
					FinalPop:       snap.TotalPopulation,
					Events:         evCount,
					Hash:           eng.StateHash()[:16],
					DurSec:         round3(time.Since(ts).Seconds()),
				}
			}
		}()
	}
	for i := 0; i < count; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	sum := simSummary{
		WorldID:          pack.World.ID,
		CurrencyCode:     pack.World.Currency.Code,
		Seed:             baseSeed,
		Years:            years,
		TotalTicks:       days * count,
		Regions:          len(pack.Regions),
		Commodities:      len(pack.Commodities),
		Factions:         len(pack.Factions),
		Routes:           len(pack.Routes),
		TotalDurationSec: round3(time.Since(tStart).Seconds()),
		TicksPerSecond:   round2(float64(days*count) / maxFloat(time.Since(tStart).Seconds(), 0.0001)),
		SweepResults:     rows,
	}
	outJSON, _ := json.MarshalIndent(sum, "", "  ")
	if summaryOut != "" {
		if err := os.MkdirAll(filepath.Dir(summaryOut), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(summaryOut, outJSON, 0o644); err != nil {
			return err
		}
	}
	fmt.Println(string(outJSON))
	return nil
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	worldID := fs.String("world-id", "gemora-benchmark-medium", "world_id inside database")
	dbPath := fs.String("db", resolveDBTarget("", os.Getenv), "SQLite path or postgres:// DSN")
	outDir := fs.String("out", "data/parquet", "Parquet output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := store.OpenAuto(*dbPath, false)
	if err != nil {
		return err
	}
	defer st.Close()
	files, err := st.ExportAllParquet(*worldID, *outDir)
	if err != nil {
		return err
	}
	for _, f := range files {
		fmt.Printf("exported %s (%d bytes)\n", f, fileSize(f))
	}
	return nil
}

func parseReadKeys(raw string) map[string]string {
	out := make(map[string]string)
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if eq := strings.IndexByte(part, '='); eq > 0 {
			svc := strings.TrimSpace(part[:eq])
			key := strings.TrimSpace(part[eq+1:])
			if svc != "" && key != "" {
				out[key] = svc
			}
		} else {
			out[part] = "service"
		}
	}
	return out
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

func dirSize(dir string) int64 {
	var total int64
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

func round2(v float64) float64 { return float64(int64(v*100+0.5)) / 100 }
func round3(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }
func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
