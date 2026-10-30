#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Row 2.8, outcome tier coverage. Functional, not a load test. ONE attempt:
# refuses to start if functional/cases.csv already exists.
#
# Invokes deployed chaincode only, no chaincode change. Every call is a
# `peer chaincode invoke --waitForEvent`, and the returned tier is read from
# the payload. The cases depend on order and timing (a 20 s cooldown set by
# the patient), so they run in sequence from one clock, t0 = case 1.
#
#   prefs  patient_dan  SetPatientFatiguePreferences: cooldown 20 s,
#                       blacklist bench_req_02, whitelist bench_req_03
#   1-4    cooldown chain (bench_req_01): ALLOW, BLOCKED_COOLDOWN,
#          ALLOW_WITH_NOTICE (returns ALLOW, ConsentRequestNearFatigue
#          event), ALLOW
#   5      blacklisted requester           BLACKLISTED
#   6a,6b  whitelisted requester, twice    ALLOW, ALLOW
#   7      lawful basis vital_interests    MANDATORY_BYPASS
#   8      blacklisted + vital_interests   MANDATORY_BYPASS
#   9      CRITICAL patient                MANDATORY_BYPASS
#   10     IRB-authorised projectHash      MANDATORY_BYPASS
#   11     same, after the IRB is revoked  BLOCKED_COOLDOWN
#   12     endorsement mandatory override  MANDATORY_BYPASS
#   13     patient paused                  BLOCKED_COOLDOWN
#   14     paused + vital_interests        MANDATORY_BYPASS
#   15     blacklisted via RequestConsent  error, nothing committed
#   cleanup  RevokeEndorsement (after 12), ResetPatientFatiguePreferences
#
# Fatigue-checked requests are sent as researcher_uni1, as in row 2.7.
# Writes functional/run.log, functional/cases.csv, functional/RUN_PROVENANCE.txt.
# The ledger check is tools/tier_ground_truth.py, run afterwards.
# ---------------------------------------------------------------------------
set -u

R=/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric
OUT=$R/Last_benchmarking/Tier_2/outcome-tier-coverage/functional
CSV=$OUT/cases.csv
LOG=$OUT/run.log
PROV=$OUT/RUN_PROVENANCE.txt
[ -e "$CSV" ] && { echo "cases.csv already exists, refusing to run again: $OUT"; exit 2; }

export PATH=$R/bin:$PATH FABRIC_CFG_PATH=$R/config CORE_PEER_TLS_ENABLED=true
ORDERER_CA=$R/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem
CA1=$R/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt
CA2=$R/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt

as() {  # as <enrollmentID> <org number>
  export CORE_PEER_LOCALMSPID=Org$2MSP CORE_PEER_ADDRESS=localhost:$([ "$2" = 1 ] && echo 17051 || echo 19051)
  export CORE_PEER_TLS_ROOTCERT_FILE=$R/org$2/crypto-config-ca/peerOrganizations/org$2.example.com/peers/peer0.org$2.example.com/tls/ca.crt
  export CORE_PEER_MSPCONFIGPATH=$R/org$2/crypto-config-ca/peerOrganizations/org$2.example.com/users/$1@org$2.example.com/msp
}
ctor() { python3 -I -c 'import json,sys; print(json.dumps({"Args": sys.argv[1:]}))' "$@"; }
invoke() {  # invoke <cc> <fn> [args...]
  local cc=$1; shift
  peer chaincode invoke -o localhost:17050 --ordererTLSHostnameOverride orderer.example.com \
    --tls --cafile "$ORDERER_CA" -C mychannel -n "$cc" \
    --peerAddresses localhost:17051 --tlsRootCertFiles "$CA1" \
    --peerAddresses localhost:19051 --tlsRootCertFiles "$CA2" \
    -c "$(ctor "$@")" --waitForEvent 2>&1
}
height() { peer channel getinfo -c mychannel 2>/dev/null | grep -o '"height":[0-9]*'; }
since() { python3 -I -c "import time; print(f'{time.time() - $T0:.1f}')"; }
wait_until() {  # wait_until <seconds after t0>
  local left
  left=$(python3 -I -c "import time; print(max(0.0, $T0 + $1 - time.time()))")
  sleep "$left"
}

# setup step: must commit VALID, otherwise the run stops (the chain of cases
# after it would be meaningless)
setup() {  # setup <label> <cc> <fn> [args...]
  local label=$1; shift
  local out; out=$(invoke "$@")
  echo "== setup $label" >> "$LOG"; echo "$out" | tail -2 >> "$LOG"
  if ! echo "$out" | grep -q "committed with status (VALID)"; then
    echo "STOPPED at setup: $label" | tee -a "$LOG"; echo "$out" | tail -3
    echo "outcome:  STOPPED at setup $label" >> "$PROV"; exit 1
  fi
  echo "setup $label: VALID"
}

# case: record whatever happens, never retried
case_() {  # case_ <id> <expected> <description> <cc> <fn> [args...]
  local id=$1 exp=$2 desc=$3; shift 3
  local t; t=$(since)
  local out; out=$(invoke "$@")
  echo "== case $id (t0+${t}s) $desc" >> "$LOG"; echo "$out" | tail -3 >> "$LOG"
  local txid status payload
  txid=$(echo "$out" | grep -oE 'txid \[[0-9a-f]+\]' | tail -1 | tr -d 'txid []')
  status=$(echo "$out" | grep -oE 'committed with status \([A-Z_]+\)' | tail -1 | grep -oE '\([A-Z_]+\)' | tr -d '()')
  payload=$(echo "$out" | grep -o 'payload:"[^"]*"' | tail -1 | sed 's/payload:"\(.*\)"/\1/')
  if [ -z "$status" ]; then
    status=ERROR
    payload=$(echo "$out" | grep -oE 'message:"[^"]*"|Error: .*' | tail -1 | tr ',' ';' | cut -c1-200)
  fi
  local got=$payload; [ "$status" = ERROR ] && got=ERROR
  local pass=FAIL; [ "$got" = "$exp" ] && pass=PASS
  echo "$id,$t,$desc,$exp,$status,$got,$pass,$txid,\"$payload\"" >> "$CSV"
  printf 'case %-3s t0+%-6s %-44s expected %-17s got %-17s %s\n' "$id" "$t" "$desc" "$exp" "$got" "$pass" | tee -a "$LOG"
}

NOW=$(date +%s)
EXP=$((NOW + 30 * 86400))
TS=$NOW
POL=bench_policydoc_hash_v1
FC=RequestConsentWithFatigueCheck
fc() {  # fc <case id> <expected> <description> <patient> <requester> <purpose> <lawful basis> [projectHash]
  # an array, so an empty projectHash is still passed as its own argument
  local args=(consent $FC consent-tier-$1-$TS $4 $5 "[\"$6\"]" '["labs"]' $7 none $POL "${8:-}" 0 $EXP)
  case_ "$1" "$2" "$3" "${args[@]}"
}
PREFS='{"defaultCooldownSeconds":20,"blacklist":["bench_req_02"],"whitelist":["bench_req_03"]}'
IRB_ID=irb-tierbench-$TS
IRB_HASH=tierbench_irb_project_$TS
END_ID=end-tierbench-$TS

as researcher_uni1 2
{
  echo "ver_13 row 2.8 outcome tier coverage, single attempt, functional/run_tiers.sh"
  echo "launched: $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "channel height before run: $(height)"
  echo "script md5: $(md5sum "$0" | cut -d' ' -f1)"
} > "$PROV"
cat "$PROV" | tee "$LOG"
echo "case,t_after_t0_s,description,expected,status,got,result,txid,payload" > "$CSV"

as patient_dan 1
setup "patient_dan SetPatientFatiguePreferences (cooldown 20 s, blacklist bench_req_02, whitelist bench_req_03)" \
  consent SetPatientFatiguePreferences patient_dan "$PREFS"

as researcher_uni1 2
T0=$(python3 -I -c 'import time; print(time.time())')
fc 1 ALLOW "first request" patient_dan bench_req_01 tierbench.cooldown explicit_consent
wait_until 12
fc 2 BLOCKED_COOLDOWN "repeat inside cooldown" patient_dan bench_req_01 tierbench.cooldown explicit_consent
wait_until 25
fc 3 ALLOW "repeat after 1x cooldown (notice)" patient_dan bench_req_01 tierbench.cooldown explicit_consent
T3=$(since)

fc 5 BLACKLISTED "blacklisted requester" patient_dan bench_req_02 tierbench.blacklist explicit_consent
fc 6a ALLOW "whitelisted requester, first" patient_dan bench_req_03 tierbench.whitelist explicit_consent
sleep 5
fc 6b ALLOW "whitelisted requester, repeat" patient_dan bench_req_03 tierbench.whitelist explicit_consent
fc 7 MANDATORY_BYPASS "lawful basis vital_interests" patient_dan bench_req_04 tierbench.vital vital_interests
fc 8 MANDATORY_BYPASS "blacklisted + vital_interests" patient_dan bench_req_02 tierbench.blacklist vital_interests

wait_until "$(python3 -I -c "print($T3 + 45)")"
fc 4 ALLOW "repeat after 2x cooldown (no notice)" patient_dan bench_req_01 tierbench.cooldown explicit_consent

fc 9 MANDATORY_BYPASS "CRITICAL patient" patient_crita_twoscenario bench_req_05 tierbench.critical explicit_consent

as compliance_admin1 2
setup "compliance_admin1 RegisterIRBAuthorization $IRB_ID" \
  consent RegisterIRBAuthorization $IRB_ID $IRB_HASH "Tier benchmark study" IRB-TB-$TS 0 $((NOW + 86400))
as researcher_uni1 2
fc 10 MANDATORY_BYPASS "IRB-authorised projectHash" patient_dan bench_req_01 tierbench.irb explicit_consent $IRB_HASH
as compliance_admin1 2
setup "compliance_admin1 RevokeIRBAuthorization $IRB_ID" \
  consent RevokeIRBAuthorization $IRB_ID "row 2.8 benchmark, study authorisation withdrawn"
as researcher_uni1 2
fc 11 BLOCKED_COOLDOWN "same IRB request after revocation" patient_dan bench_req_01 tierbench.irb explicit_consent $IRB_HASH

as dr_jones 1
setup "dr_jones CreateClinicalEndorsement $END_ID (mandatoryOverride, co-endorser dr_patel)" \
  clinical_endorsement CreateClinicalEndorsement $END_ID patient_dan '["bench_req_06"]' '' '' '' '' \
  $((NOW + 86400)) "row 2.8 benchmark, mandatory override for fatigue tier coverage" true dr_patel
as dr_patel 2
setup "dr_patel AttestMandatoryOverride $END_ID" \
  clinical_endorsement AttestMandatoryOverride $END_ID "row 2.8 benchmark, co-endorser attestation"
as researcher_uni1 2
fc 12 MANDATORY_BYPASS "endorsement mandatory override" patient_dan bench_req_06 tierbench.endorse explicit_consent
as dr_jones 1
setup "dr_jones RevokeEndorsement $END_ID" \
  clinical_endorsement RevokeEndorsement $END_ID "row 2.8 benchmark complete"

as patient_dan 1
PAUSE=$(( $(date +%s) + 60 ))
setup "patient_dan SetPatientFatiguePreferences (as before, pauseUntil now + 60 s)" \
  consent SetPatientFatiguePreferences patient_dan \
  "{\"defaultCooldownSeconds\":20,\"blacklist\":[\"bench_req_02\"],\"whitelist\":[\"bench_req_03\"],\"pauseUntil\":$PAUSE}"
as researcher_uni1 2
fc 13 BLOCKED_COOLDOWN "patient paused" patient_dan bench_req_05 tierbench.pause explicit_consent
fc 14 MANDATORY_BYPASS "paused + vital_interests" patient_dan bench_req_05 tierbench.pause vital_interests
case_ 15 ERROR "blacklisted via plain RequestConsent" \
  consent RequestConsent consent-tier-15-$TS patient_dan bench_req_02 '["tierbench.plain"]' '["labs"]' \
  explicit_consent none $POL 0 $EXP

as patient_dan 1
setup "patient_dan ResetPatientFatiguePreferences" consent ResetPatientFatiguePreferences patient_dan

as researcher_uni1 2
pass=$(grep -c ',PASS,' "$CSV"); total=$(( $(wc -l < "$CSV") - 1 ))
{
  echo "ended:    $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "outcome:  COMPLETE: $pass of $total cases returned the expected tier (ledger check still to run)"
  echo "channel height after run: $(height)"
  echo "ids: consentID suffix $TS, IRB $IRB_ID, endorsement $END_ID"
} >> "$PROV"
tail -4 "$PROV"
