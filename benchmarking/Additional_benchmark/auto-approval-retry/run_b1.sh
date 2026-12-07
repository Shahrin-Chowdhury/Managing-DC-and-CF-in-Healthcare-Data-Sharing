#!/usr/bin/env bash
# B1, auto-approval with client retries. One run per call, one attempt, no relaunch.
#     cd Last_benchmarking && ./Additional_benchmark/auto-approval-retry/run_b1.sh run_1
# then run_2 and run_3. Refuses to start if <run>/requests.csv exists.
# Writes into Additional_benchmark/auto-approval-retry/<run>/ only:
#   run.log, RUN_PROVENANCE.txt, docker_stats.csv, requests.csv, summary.csv,
#   and ledger_check.txt from readback_b1.py at the end.
# Sends consent.RequestConsentWithFatigueCheck transactions only; no chaincode change.
set -u
RUN=${1:-}
[[ "$RUN" =~ ^run_[0-9]+$ ]] || { echo "usage: $0 run_<N>"; exit 2; }
HERE=$(cd "$(dirname "$0")" && pwd)
. "$HERE/../_peer.sh"
WS=$R/Last_benchmarking
OUT=$HERE/$RUN
LOG=$OUT/run.log
PROV=$OUT/RUN_PROVENANCE.txt
[ -e "$OUT/requests.csv" ] && { echo "$OUT/requests.csv already exists, refusing to run again"; exit 2; }
grep -q 'PRECHECK: PASS' "$HERE/precheck.log" 2>/dev/null || { echo "run precheck.sh first (needs PRECHECK: PASS)"; exit 2; }
pgrep -f 'caliper.*launch|retry_run.js' >/dev/null && { echo "another Caliper or B1 run is active"; exit 2; }
mkdir -p "$OUT"

export NVM_DIR="$HOME/.nvm"; . "$NVM_DIR/nvm.sh" >/dev/null; nvm use 18.19.1 >/dev/null || { echo "nvm use 18.19.1 failed"; exit 2; }
unset HFC_LOGGING

CONTAINERS=$(grep -v '^#' "$WS/sut_containers.txt" | grep -v '^\s*$')
missing=$(comm -23 <(echo "$CONTAINERS" | sort) <(docker ps --format '{{.Names}}' | sort))
[ -n "$missing" ] && { echo "containers in sut_containers.txt not running:"; echo "$missing"; exit 2; }

as researcher_uni1 2
{
  echo "B1 auto-approval-retry $RUN, single attempt, Additional_benchmark/auto-approval-retry/run_b1.sh"
  echo "launched: $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "node: $(node --version)"
  echo "channel height before run: $(height)"
  echo "md5 run_b1.sh: $(md5sum "$0" | cut -d' ' -f1)"
  echo "md5 retry_run.js: $(md5sum "$HERE/retry_run.js" | cut -d' ' -f1)"
  echo "md5 network-config.yaml: $(md5sum "$HERE/networks/network-config.yaml" | cut -d' ' -f1)"
  echo "precheck: $(grep -E '^auto|PRECHECK' "$HERE/precheck.log" | tr '\n' ';')"
} > "$PROV"
cat "$PROV"

# docker stats for the whole run, as run_stage.sh does
STATS=$OUT/docker_stats.csv
echo "epoch_ms,container,cpu_pct,mem_usage,mem_pct,net_io,block_io,pids" > "$STATS"
(
  while true; do
    ts=$(date +%s%3N)
    docker stats --no-stream --format '{{.Name}},{{.CPUPerc}},{{.MemUsage}},{{.MemPerc}},{{.NetIO}},{{.BlockIO}},{{.PIDs}}' $CONTAINERS 2>/dev/null \
      | sed "s|^|$ts,|" >> "$STATS"
  done
) &
SAMPLER=$!

cd "$WS" || exit 2
systemd-inhibit --what=sleep:idle --who=B1 --why="B1 $RUN" node "$HERE/retry_run.js" "$OUT" > "$LOG" 2>&1
RC=$?
kill $SAMPLER 2>/dev/null; wait $SAMPLER 2>/dev/null

grep -E '^(Started|Finished) round|^ARR_ROUND|^B1 ' "$LOG"
{
  echo "ended:    $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "channel height after run: $(height)"
  if [ $RC = 0 ] && [ -s "$OUT/summary.csv" ]; then echo "outcome:  COMPLETE (exit 0), ledger check below"
  else echo "outcome:  FAILED (exit $RC), see run.log"; fi
} >> "$PROV"
tail -3 "$PROV"
[ $RC = 0 ] || exit 1

python3 -I "$HERE/readback_b1.py" "$OUT"
