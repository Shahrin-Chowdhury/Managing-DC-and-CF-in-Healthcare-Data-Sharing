#!/usr/bin/env bash
# B1 precheck. Read only: peer chaincode query (simulated, never committed) and docker ps.
#     ./Additional_benchmark/auto-approval-retry/precheck.sh      (from Last_benchmarking/)
# Passes when both standing rules still approve, as in Tier_2/standing-rule-overhead/re_run_2/precheck.log,
# and every container in sut_containers.txt is running.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
. "$HERE/../_peer.sh"
WS=$R/Last_benchmarking
OUT=$HERE/precheck.log
ok=1
{
  echo "B1 precheck (queries only, nothing committed), $(date '+%Y-%m-%d %H:%M:%S %Z')"
  as researcher_uni1 2
  NOW=$(date +%s); EXP=$((NOW + 30 * 86400))
  for pr in "patient_bob bench_req_31" "patient_jack bench_req_40"; do
    set -- $pr
    tag=precheck-$NOW-$1-$2
    got=$(query consent RequestConsentWithFatigueCheck "consent-arr-$tag" "$1" "$2" "[\"fatiguebench.$tag\"]" '["labs"]' \
          explicit_consent none bench_policydoc_hash_v1 '' 0 "$EXP" | tr -d '"')
    echo "auto $1 x $2: $got"
    [ "$got" = AUTO_APPROVED ] || ok=0
  done
  CONTAINERS=$(grep -v '^#' "$WS/sut_containers.txt" | grep -v '^\s*$')
  missing=$(comm -23 <(echo "$CONTAINERS" | sort) <(docker ps --format '{{.Names}}' | sort))
  if [ -n "$missing" ]; then echo "containers not running:"; echo "$missing"; ok=0
  else echo "containers: all $(echo "$CONTAINERS" | wc -l) in sut_containers.txt running"; fi
  echo "channel $(height)"
  [ $ok = 1 ] && echo "PRECHECK: PASS" || echo "PRECHECK: FAIL, do not run B1"
} 2>&1 | tee "$OUT"
