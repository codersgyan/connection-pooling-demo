# Connection Pooling Demo

A minimal Go HTTP server that demonstrates the difference between three database connection strategies — by hitting the same backend (Postgres) over three endpoints that differ only in pool configuration.

- `GET /pool`    — `MaxOpenConns=20`, `MaxIdleConns=20`  (properly tuned pool)
- `GET /default` — no `Set*` calls                       (Go defaults: unlimited open, 2 idle)
- `GET /nopool`  — `MaxIdleConns=0`                      (pooling effectively off)

Same driver, same `database/sql` API, same handler function. **Only the pool config differs.**

---

## Setup

```bash
docker compose up -d   # start Postgres on port 5433
go mod tidy            # fetch deps (pgx/v5)
go run .               # start HTTP server on :8080
```

You should see:
```
listening on :8080
  GET /nopool   - MaxIdleConns=0, fresh handshake per query
  GET /pool     - reused, MaxOpenConns/MaxIdleConns=20
  GET /default  - no Set* calls (Go defaults)
```

Smoke test (in another terminal):

```bash
curl http://localhost:8080/pool      # → {"result":1}
curl http://localhost:8080/default   # → {"result":1}
curl http://localhost:8080/nopool    # → {"result":1}
```

---

## The 3-terminal demo

Three terminals side by side. Each does one thing.

### Terminal 1 — Postgres CPU + memory, live

```bash
docker stats pool-demo-pg
```

Shows the container's `CPU %` and `MEM USAGE`, refreshing ~1s. This is the visual proof of database stress.

### Terminal 2 — Postgres backend count, live

```bash
while true; do
  docker exec pool-demo-pg psql -U demo -t -c \
    "SELECT now()::time, count(*) FROM pg_stat_activity WHERE application_name='pool_demo';"
  sleep 0.5
done
```

Counts how many Postgres connections your Go app is currently holding. Pool side stays flat; nopool side bounces chaotically.

### Terminal 3 — fire load against each endpoint

Run each command for 30 seconds and watch terminals 1 and 2.

```bash
# Properly tuned pool
ab -t 30 -c 20 -n 1000000 http://localhost:8080/pool

# Wait ~30s for things to settle, then:

# Go defaults
ab -t 30 -c 20 -n 1000000 http://localhost:8080/default

# Wait ~30s again, then:

# No pool
ab -t 30 -c 20 -n 1000000 http://localhost:8080/nopool
```

---

## What you'll see

| Endpoint   | Backend count            | Postgres CPU       | Outcome                                            |
|------------|--------------------------|--------------------|----------------------------------------------------|
| `/pool`    | jumps to 20, stays flat  | low and stable     | finishes cleanly, ~30k+ requests done              |
| `/default` | oscillates 2 ↔ 20        | medium, spiky      | finishes but slow due to handshake churn           |
| `/nopool`  | chaotic 0–20             | high, very spiky   | often aborts with `EAGAIN` from port exhaustion    |

That three-way comparison is the entire pooling story in one frame.

---

## Optional — Postgres log waterfall

A fourth terminal that prints every connection event from your Go app:

```bash
docker compose logs --tail=0 -f postgres | grep "application_name=pool_demo"
```

- During `/pool`: silent after the first ~20 lines (pool grew once, then reuses)
- During `/default`: steady drip (defaults open/close all but 2 connections per burst)
- During `/nopool`: scrolling waterfall (every request is a new connect + disconnect)

---

## Bonus — live "inverted-U" pool-size sweep

Watch throughput climb, peak, and crash *in real time* as the pool grows from 1 → 2000 connections. Two charts (throughput + p99 latency) update live in the browser as each measurement completes.

### One-time setup

Raise Postgres `max_connections` so the pool can grow past 100. Already wired into `docker-compose.yml`:

```yaml
command:
  - postgres
  - -c
  - max_connections=2048
```

Make sure your env has the tools the sweep uses:

```bash
brew install vegeta jq
```

### Layout while recording

```
┌──────────────────────────────────────────────────────────┐
│   Browser fullscreen — http://localhost:9000/live.html   │
│   (two charts: throughput + p99 latency, log X axis)     │
├────────────────────────────┬─────────────────────────────┤
│  Terminal A: static server │  Terminal B: live-sweep.sh  │
└──────────────────────────────────────────────────────────┘
```

### Steps

**1. Start Postgres** (if not already running):

```bash
docker compose up -d
```

**2. Terminal A — serve the live chart page** (leave running):

```bash
python3 -m http.server 9000
```

**3. Browser** — open before the sweep so you can see "waiting for data…":

```
http://localhost:9000/live.html
```

**4. Terminal B — run the sweep** (~3 minutes total):

```bash
./live-sweep.sh
```

The script:
- Builds the server binary to `/tmp/pool-server`
- Loops over pool sizes `1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 768, 1024, 1536, 2000`
- For each: starts the server with `POOL_SIZE=$size`, warms up for 2s, then attacks with `vegeta` at 2000 concurrent workers for 8s
- Appends a row to `pool-size-sweep.tsv` after each measurement → the live page picks it up within 500 ms

### What you'll see

- **Throughput chart** climbs sharply 1 → ~256 (peak around 25k req/s on M2 Pro), then drops, then often shows a cliff in the 1024–1536 range where it can crash by 80–90%.
- **p99 latency chart** falls fast 1 → ~128, plateaus, then spikes vertically at the cliff.
- The **PEAK** label updates live, shifting right as the sweep finds a better pool size, then locking in once the curve starts to descend.

### Customising

Open `live-sweep.sh` and edit:

- `SIZES` — pool sizes to test
- `DURATION` — how long each measurement runs (default 8s)
- `WORKERS` — vegeta concurrency (default 2000); should be higher than your largest pool size
- `OUT` — output TSV path (`live.html` reads `pool-size-sweep.tsv` from the same dir)

For a faster sweep (less footage), shrink `SIZES`:

```bash
SIZES=(1 4 16 64 256 1024 2000)
```

### Output

After the sweep finishes, `pool-size-sweep.tsv` contains every data point as tab-separated rows — paste directly into Google Sheets for slide-ready charts. Header: `pool_size  throughput_req_s  p50_ms  p95_ms  p99_ms  max_ms`.

### Stopping the static server when done

```bash
# Ctrl+C in Terminal A, or:
kill %1
```

---

## Teardown

```bash
docker compose down
```
