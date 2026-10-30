#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Run ONE benchmark stage from Last_benchmarking/, ONE attempt, and stop.
#
#   ./run_stage.sh <stage dir relative to Last_benchmarking>
#
#   e.g. ./run_stage.sh ssi-did-overhead/initial
#        ./run_stage.sh multisig-governance-overhead/advance/Worker_2
#        ./run_stage.sh Tier_2/emergency-vs-standard-latency/initial
#
# Reads <stage dir>/config.yaml and the experiment's own
# networks/network-config.yaml. Writes report.html, run.log and
# RUN_PROVENANCE.txt into <stage dir>.
#
# Rules this runner enforces, because each one cost a run before:
#   - one launch is one attempt. There is no retry loop. A stall stops the
#     run and is reported, it is never silently restarted.
#   - stall = the "Transaction Info" counts frozen for STALL_SECONDS, judged
#     on the counts only (the observer re-prints the same counts every 5 s
#     with a new timestamp, so the timestamp is stripped first).
#   - on a stall, workers are killed before the manager, by PID, so no
#     orphaned worker survives into the next launch.
#   - the whole run sits inside systemd-inhibit --what=sleep:idle, because
#     idle suspend corrupted three rounds on 18 and 19 October. Closing the
#     lid still suspends.
#   - Caliper is the pinned 0.4.2 in Last_benchmarking/node_modules (copied
#     on 25 October 2026 from updated_calliper_benchmarks, the ver_12 folder,
#     which is left untouched), never npx,
#     under nvm node 18.19.1. HFC_LOGGING is left unset (debug tracing taints
#     latencies). invokeorquery is NOT passed, so Last_benchmarking/caliper.yaml
#     stays the single source for the 45 s commit deadline.
#   - refuses to start if the config has no monitors block, if another
#     Caliper process is running, or if the stage already holds a report.
# ---------------------------------------------------------------------------
set -u

ROOT=/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric
WORKSPACE=$ROOT/Last_benchmarking
CALIPER=$WORKSPACE/node_modules/.bin/caliper
STALL_SECONDS=600
CHECK_INTERVAL=15

STAGE=${1:?stage dir relative to Last_benchmarking}
STAGE=${STAGE%/}
# The experiment is everything before /initial or /advance, so a tiered
# experiment (Tier_2/emergency-vs-standard-latency/initial) resolves the same
# way as a top-level one (ssi-did-overhead/initial,
# multisig-governance-overhead/advance/Worker_2).
EXPERIMENT=$(echo "$STAGE" | sed -E 's#/(initial|advance)_?[0-9]*(/.*)?$##')
OUT=$WORKSPACE/$STAGE
BENCH=$OUT/config.yaml
NETWORK=$WORKSPACE/$EXPERIMENT/networks/network-config.yaml
LOG=$OUT/run.log
PROV=$OUT/RUN_PROVENANCE.txt

[ -f "$BENCH" ]   || { echo "no such config: $BENCH"; exit 2; }
[ -f "$NETWORK" ] || { echo "no such network config: $NETWORK"; exit 2; }
[ -x "$CALIPER" ] || { echo "caliper not found: $CALIPER"; exit 2; }
grep -q '^monitors:' "$BENCH" || { echo "config has no monitors block: $BENCH"; exit 2; }
if pgrep -f "caliper.*launch" >/dev/null; then
  echo "another Caliper process is running, refusing to start:"; pgrep -af "caliper.*launch"; exit 2
fi
[ -e "$OUT/report.html" ] && { echo "stage already holds a report, refusing to overwrite: $OUT"; exit 2; }

export NVM_DIR="$HOME/.nvm"
. "$NVM_DIR/nvm.sh" >/dev/null
nvm use 18.19.1 >/dev/null || { echo "nvm could not select node 18.19.1"; exit 2; }
unset HFC_LOGGING
# Workloads `require('@hyperledger/caliper-core')`, which must resolve to the
# pinned 0.4.2 install in Last_benchmarking/node_modules. Node finds it from the
# workload's own path; NODE_PATH names it explicitly as well.
export NODE_PATH=$WORKSPACE/node_modules

height() { docker exec peer0.org1.example.com-ssi peer channel getinfo -c mychannel 2>/dev/null | grep -o '"height":[0-9]*'; }

{
  echo "ver_13 benchmark stage, single attempt, run by Last_benchmarking/run_stage.sh"
  echo "stage:    $STAGE"
  echo "network:  $EXPERIMENT/networks/network-config.yaml"
  echo "node:     $(node --version)   caliper: 0.4.2 (Last_benchmarking/node_modules)"
  echo "monitors: Caliper process monitor (monitors_block.yaml); network containers via docker stats (sut_containers.txt)"
  echo "workers:  $(grep -A1 'workers:' "$BENCH" | grep -o 'number: *[0-9]*')"
  echo "config md5: $(md5sum "$BENCH" | cut -d' ' -f1)"
  echo "channel height before run: $(height)"
  echo "launched: $(date '+%Y-%m-%d %H:%M:%S %Z')"
} > "$PROV"
cat "$PROV"

# Network resource sampling. Caliper's docker monitor fails on this install
# (see monitors_block.yaml), so docker stats is sampled here instead, for the
# containers in sut_containers.txt, for the whole life of the run. One read of
# 25 containers takes about 2 s, which sets the sample interval.
CONTAINERS=$(grep -v '^#' "$WORKSPACE/sut_containers.txt" | grep -v '^\s*$')
missing=$(comm -23 <(echo "$CONTAINERS" | sort) <(docker ps --format '{{.Names}}' | sort))
[ -n "$missing" ] && { echo "containers in sut_containers.txt not running:"; echo "$missing"; exit 2; }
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

cd "$WORKSPACE"
systemd-inhibit --what=sleep:idle --who=caliper --why="ver_13 benchmark $STAGE" \
  "$CALIPER" launch manager \
    --caliper-workspace "$WORKSPACE" \
    --caliper-benchconfig "$BENCH" \
    --caliper-networkconfig "$NETWORK" \
    --caliper-flow-only-test \
    --caliper-fabric-gateway-enabled \
    --caliper-fabric-gateway-discovery=false \
    --caliper-report-path "$OUT/report.html" \
    > "$LOG" 2>&1 &
RUNPID=$!

last=""; frozen=0; outcome=""
while kill -0 "$RUNPID" 2>/dev/null; do
  sleep "$CHECK_INTERVAL"
  cur=$(grep -o 'Transaction Info\].*' "$LOG" 2>/dev/null | tail -1)
  if [ -n "$cur" ] && [ "$cur" = "$last" ]; then
    frozen=$((frozen + CHECK_INTERVAL))
  else
    frozen=0
  fi
  last=$cur
  if [ "$frozen" -ge "$STALL_SECONDS" ]; then
    outcome="STALLED: counts frozen ${STALL_SECONDS}s at: $cur"
    for p in $(pgrep -f "caliper.*launch worker"); do kill -9 "$p" 2>/dev/null; done
    for p in $(pgrep -f "caliper.*launch manager"); do kill -9 "$p" 2>/dev/null; done
    kill "$RUNPID" 2>/dev/null
    break
  fi
done
wait "$RUNPID" 2>/dev/null; rc=$?
kill "$SAMPLER" 2>/dev/null; wait "$SAMPLER" 2>/dev/null
# A worker can log "Worker#0 is exiting" and still stay alive after the
# manager has gone (seen 2026-10-20, ssi-did-overhead initial). Remove any
# such leftover so it cannot block or overlap the next launch.
sleep 5
leftover=$(pgrep -f "caliper.*launch worker")
[ -n "$leftover" ] && kill -9 $leftover 2>/dev/null && echo "removed leftover worker process(es): $leftover" >> "$PROV"
python3 -I "$WORKSPACE/tools/failures_per_round.py" "$OUT" >/dev/null 2>&1 \
  || echo "failures_per_round.csv NOT written, run tools/failures_per_round.py by hand" >> "$PROV"
if grep -q "SSI_COST_ROUND" "$LOG"; then
  python3 -I "$WORKSPACE/tools/client_timings_per_round.py" "$OUT" >/dev/null 2>&1 \
    || echo "client_timings_per_round.csv NOT written, run tools/client_timings_per_round.py by hand" >> "$PROV"
fi
if grep -qE "EPSL_ROUND|ACCESS_ROUND" "$LOG"; then
  python3 -I "$WORKSPACE/tools/access_outcomes_per_round.py" "$OUT" >/dev/null 2>&1 \
    || echo "access_outcomes_per_round.csv NOT written, run tools/access_outcomes_per_round.py by hand" >> "$PROV"
fi
if grep -q "CONSENT_ROUND" "$LOG"; then
  python3 -I "$WORKSPACE/tools/consent_outcomes_per_round.py" "$OUT" >/dev/null 2>&1 \
    || echo "consent_outcomes_per_round.csv NOT written, run tools/consent_outcomes_per_round.py by hand" >> "$PROV"
fi
if grep -q "SRO_ROUND" "$LOG"; then
  python3 -I "$WORKSPACE/tools/sro_outcomes_per_round.py" "$OUT" >/dev/null 2>&1 \
    || echo "sro_outcomes_per_round.csv NOT written, run tools/sro_outcomes_per_round.py by hand" >> "$PROV"
fi
if python3 -I "$WORKSPACE/resource_per_round.py" "$OUT" >/dev/null 2>&1; then
  res="docker_stats.csv $(($(wc -l < "$STATS") - 1)) rows; resource_per_round.csv $(($(wc -l < "$OUT/resource_per_round.csv") - 1)) rows"
else
  res="docker_stats.csv $(($(wc -l < "$STATS") - 1)) rows; resource_per_round.csv NOT written, run resource_per_round.py by hand"
fi

if [ -z "$outcome" ]; then
  # Caliper prints "Benchmark successfully finished" even when every round
  # failed, so success is judged on "Failed rounds: 0" instead.
  summary=$(grep -o 'Total rounds: [0-9]*\. Successful rounds: [0-9]*\. Failed rounds: [0-9]*' "$LOG" | tail -1)
  if [ -n "$summary" ] && echo "$summary" | grep -q 'Failed rounds: 0$'; then
    outcome="COMPLETE: $summary"
  elif [ -n "$summary" ]; then
    outcome="FAILED ROUNDS: $summary, see run.log"
  else
    outcome="ENDED WITHOUT SUCCESS (exit $rc), see run.log"
  fi
fi
grep -q 'Starting process monitor' "$LOG" && mon="process monitor started" || mon="process monitor NOT seen in log"
grep -q 'No resource monitors specified' "$LOG" && mon="$mon; WARNING Caliper reported no resource monitors"

{
  echo "ended:    $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "outcome:  $outcome"
  echo "monitors: $mon"
  echo "network resources: $res"
  echo "channel height after run: $(height)"
} >> "$PROV"

# Word results report (benchmark results, network CPU and memory per round,
# Caliper client CPU), written into the stage folder. Built from the files
# above, so it runs last.
if [ -f "$OUT/resource_per_round.csv" ] && node "$WORKSPACE/tools/make_report.js" "$OUT" >/dev/null 2>&1; then
  echo "word report: $(ls "$OUT"/*_results.docx 2>/dev/null | xargs -n1 basename)" >> "$PROV"
else
  echo "word report: NOT written, run node tools/make_report.js $STAGE by hand" >> "$PROV"
fi
tail -7 "$PROV"
case "$outcome" in COMPLETE*) exit 0;; *) exit 1;; esac
