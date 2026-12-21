# Gemora World Pulse API

Deterministic 4-layer world simulation backend and REST/SSE API for Gemora, built in pure Go (`CGO_ENABLED=0`) with dual-tier SQLite WAL / PostgreSQL + Zstd Parquet storage, optional S3 archival, and a Google Colab Pro analytics lab.

## Canonical Rules

- **Single Currency:** Gemora Kron (`KRM`). Every region and faction transacts in `KRM` and tracks fiscal health (`reserve_assets_krm`, `liquidity_krm`, `trade_balance_krm`, `local_cpi`, `purchasing_power`, `sovereign_spread`).
- **Calendar:** Gemora `28/13` (13 months x 28 days = 364 days/year + festival/leap days).
- **Decoupled World Pack:** Regions, climate zones, commodities, routes, and factions live in declarative YAML/JSON (`worldpacks/*`).

## CLI Usage

```powershell
# Generate starter-mvp and benchmark-medium draft world packs
worldpulse init-packs

# Validate a world pack
worldpulse validate --world worldpacks/benchmark-medium

# Run a 10-year headless simulation with compaction and Parquet export
worldpulse sim --world worldpacks/benchmark-medium --years 10 --seed 2813 `
  --db data/bench10y.db --parquet-out data/bench10y-parquet --compact --vacuum --summary-json data/bench10y-summary.json

# Run a parallel multi-seed sweep (in-memory)
worldpulse sim --world worldpacks/benchmark-medium --years 5 --sweep-seeds 16 --workers 8

# Start local HTTP/SSE API server
worldpulse serve --world worldpacks/starter-mvp --dev-open-read --admin-key change-me --listen 127.0.0.1:8190
```

## HIVE Deployment Readiness

- **Container:** `Dockerfile` runs as UID/GID `10001:10001`, compatible with HIVE `--read-only` rootfs and `/tmp` 32 MB tmpfs (`GOMEMLIMIT=192MiB`).
- **Env Config:** See `deploy/hive-example.env` (`PORT` auto-binds `0.0.0.0:$PORT`; `DATABASE_URL` switches to `PostgresStore`; `WORLDPULSE_S3_*` uploads Parquet archives to Garage S3 via SigV4 and optionally deletes local copies; `WORLDPULSE_SQLITE_VACUUM=1` reclaims freed SQLite pages post-compaction).
- **SSE Reconnect:** `/v1/stream` emits `id: <seq>`, `retry: 3000`, and replays missed frames from a 512-entry ring buffer on `Last-Event-ID` or `?last_event_id=`.

## Endpoints

- `GET /healthz`, `GET /openapi.yaml`
- `GET /v1/pulse`, `GET /v1/calendar`, `GET /v1/lore` (ETag `W/"tick-<id>"`)
- `GET /v1/regions`, `GET /v1/regions/{id}`
- `GET /v1/markets`, `GET /v1/markets/{region}/{commodity}/history?granularity=auto|daily|monthly`
- `GET /v1/routes`, `GET /v1/currency`, `GET /v1/currency/history?faction_id=`
- `GET /v1/factions`, `GET /v1/diplomacy`, `GET /v1/events`, `GET /v1/news?region_id=`
- `GET /v1/stream?region_id=&topics=tick,shock,news` (SSE with `Last-Event-ID` replay)
- `POST /v1/admin/tick`, `POST /v1/admin/fast-forward`, `POST /v1/admin/shocks`, `POST /v1/admin/world/reload`, `POST /v1/admin/compact` (Admin API key required)
