#!/usr/bin/env bash
# Live pool-size sweep — writes to pool-size-sweep.tsv incrementally
# so live.html can re-render after each measurement.
set -e
cd "$(dirname "$0")"
SIZES=(1 2 4 8 16 32 64 128 256 512 768 1024 1536 2000)
DURATION=8s
WORKERS=2000
OUT="$PWD/pool-size-sweep.tsv"
BIN=/tmp/pool-server
echo "building server..."
go build -o "$BIN" .
echo "writing to $OUT"
printf 'pool_size\tthroughput_req_s\tp50_ms\tp95_ms\tp99_ms\tmax_ms\n' > "$OUT"
for size in "${SIZES[@]}"; do
  echo ""
  echo "=== pool_size=$size ==="
  POOL_SIZE=$size "$BIN" > /tmp/server.log 2>&1 &
  pid=$!
  for i in {1..60}; do
    if curl -fs http://localhost:8080/healthz >/dev/null 2>&1; then break; fi
    sleep 0.2
  done
  echo "warming..."
  echo "GET http://localhost:8080/pool" | \
    vegeta attack -duration=2s -rate=0 -max-workers=$size > /dev/null 2>&1 || true
  echo "measuring ($DURATION at $WORKERS workers)..."
  res=$(echo "GET http://localhost:8080/pool" | \
    vegeta attack -duration=$DURATION -rate=0 -max-workers=$WORKERS 2>/dev/null | \
    vegeta report -type=json)
  thr=$(echo "$res" | jq -r '.throughput | floor')
  p50=$(echo "$res" | jq -r '(.latencies."50th" / 1e6 * 100 | floor) / 100')
  p95=$(echo "$res" | jq -r '(.latencies."95th" / 1e6 * 100 | floor) / 100')
  p99=$(echo "$res" | jq -r '(.latencies."99th" / 1e6 * 100 | floor) / 100')
  mx=$(echo  "$res" | jq -r '(.latencies.max    / 1e6 * 100 | floor) / 100')
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$size" "$thr" "$p50" "$p95" "$p99" "$mx" | tee -a "$OUT"
  kill $pid 2>/dev/null || true
  wait $pid 2>/dev/null || true
  sleep 2
done

echo ""
echo "=== CSV for Google Sheets (copy below) ==="
echo "pool_size,throughput_req_s,p50_ms,p95_ms,p99_ms,max_ms"
tail -n +2 "$OUT" | tr '\t' ','
echo "=== end CSV ==="

echo ""
echo "done. Final TSV: $OUT"