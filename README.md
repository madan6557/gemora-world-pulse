# Gemora World Pulse API

Deterministic 4-layer world simulation backend and REST/SSE API for Gemora, built in pure Go (`CGO_ENABLED=0`) with dual-tier SQLite WAL / PostgreSQL + Zstd Parquet storage, optional S3 archival, and a Google Colab Pro analytics lab.

## Gemora 64 YAR

[Open the offline atlas](docs/Gemora-Atlas-64.html) · [Read the annual chronicle](worldpacks/gemora/chronicle.md)

Earth 6557 marks 0 YAR. The Pact dates to 2 YAR, the Institute to 5 YAR and the Charter to 16 YAR. The War of Light ended on 16 Halwen in 14 YAR. The first live survey is the fiftieth anniversary. Day of Light falls inside the civil calendar, with silence at 14:00 local time and a procession at 19:00. The archive uses modern names for earlier dates.

Run `go run ./cmd/worldpulse chronicle` to regenerate the 51 surveys, spanning 18,200 elapsed days, and the initial `present.gz` checkpoint. Run `go test ./...` before publishing. Restart an existing world with the exact same pack and its persistent database. Back up the database before changing the pack. Old or mismatched checkpoints require explicit migration. The synthetic test packs have their own calendar rules.

### HIVE and Morneven

Use a single replica with health path `/healthz` or `/health`. Attach a writable persistent volume at `/data` for SQLite. A PostgreSQL DATABASE_URL takes precedence over WORLDPULSE_DB. The archive export directory still needs writable storage. S3 stores exports and cannot serve as the SQLite file.

Set `WORLDPULSE_READ_KEYS` on Pulse using comma-separated `service=key` pairs. Generate distinct random secrets per service in the secret manager. Give the Morneven backend its own matching `WORLDPULSE_READ_KEY` and set `WORLDPULSE_URL` to the Pulse origin. Keep the admin credential separate. The server stores a UTC anchor and advances once per 26 real hours. Downtime is replayed in transactions of up to 28 days.

Public clients can fetch `/api/map/pulse` and listen for refresh messages at `/api/map/pulse/stream` on the website backend without a Morneven session. Unpublished proposals and reserves are excluded. The backend shares one upstream SSE connection and reconciles via snapshots. Trusted services can send their own key in X-API-Key to GET /v1/atlas or /v1/stream. Do not embed a service secret in a distributed app. Revoke a service by removing only its pair and restarting Pulse. HIVE project tokens are separate deployment credentials.

GET /v1/admin/proposals lists pending escalations. POST the exact id, tick and boolean approve to the same endpoint with the admin credential. A stale decision returns 409.

## Canonical Rules

- **Single Currency:** Gemora Kron (`KRM`). Every region and faction transacts in `KRM` and tracks fiscal health (`reserve_assets_krm`, `liquidity_krm`, `trade_balance_krm`, `local_cpi`, `purchasing_power`, `sovereign_spread`).
- **Calendar:** Gemora `28/13` (13 months x 28 days = 364 days/year, 52 weeks, no extra days).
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
worldpulse serve --world worldpacks/gemora --dev-open-read --listen 127.0.0.1:8190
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
