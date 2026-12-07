#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# B2, access attempts that should be refused. Functional, not a load test.
# ONE attempt: refuses to start if functional/cases.csv already exists.
#     cd Last_benchmarking && ./Additional_benchmark/access-refusal-coverage/run_refusals.sh
#
# Modelled on Tier_2/outcome-tier-coverage/functional/run_tiers.sh, one
# `peer chaincode invoke --waitForEvent` per case, with that script's two
# recording faults fixed: the txid is read with a regex (tr -d dropped every
# letter d), and cases.csv is written with Python csv, so commas are quoted.
# Invokes the deployed chaincode only; no chaincode change.
#
# data_access.RequestAccess(requestID, requesterID, patientID, purpose,
#   dataCategory, consentID, referenceID, emergencyDecisionRequestID, sessionID)
# (data_access_chaincode.go:579-590). sessionID is always empty here.
# Two kinds of refusal:
#   ERROR   an error before the decision is written (DA:892); nothing commits, no txid
#   DENIED  the transaction commits VALID and returns false; the ACCESS_<requestID>
#           record holds approved:false and the reason (checked by readback_b2.py)
#
#   setup S1  dr_jones  CreateEmergencyDecision req_arc_pending patient_unc_alpha, left PENDING
#   setup S2  dr_patel  CreateEmergencyDecision req_arc_beta patient_unc_beta, then DecideEmergency APPROVED
#   C0  control: dr_smith, own active consent, patient_alice            GRANTED
#   1   dr_smith names dr_jones as requester                            ERROR identity mismatch (DA:618-620)
#   2   dr_smith reuses C0's requestID                                  ERROR already has an access decision (DA:631-637)
#   3a  alice's consent used for patient_dan                            DENIED consent patient_binding_mismatch (DA:475-476)
#   3b  dr_jones uses dr_smith's consent                                DENIED consent mismatch
#   3c  dr_smith's consent, category genomics                           DENIED consent category_mismatch
#   3d  researcher_uni1, consent expired 8 Nov 2026                     DENIED consent expired
#   4   UNCONSCIOUS, revoked endorsement of another patient             DENIED reference invalid (DA:772-780)
#   5a  UNCONSCIOUS, decision still PENDING                             DENIED emergency-governance rejected (DA:782-793)
#   5b  UNCONSCIOUS, decision approved for another patient              DENIED emergency-governance rejected (eg:1493-1505)
#   6   CRITICAL, caller without emergency authority, no endorsement    DENIED critical access denied: not an authorised clinician and no endorsement (DA:714-737)
#   7   caller not registered, no reference                             ERROR unregistered requester requires reference (DA:660-666)
#       (skipped if precheck.sh found no unregistered identity)
# Writes functional/run.log, functional/cases.csv, functional/RUN_PROVENANCE.txt.
# The ledger check is readback_b2.py, run at the end.
# ---------------------------------------------------------------------------
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
. "$HERE/../_peer.sh"
OUT=$HERE/functional
CSV=$OUT/cases.csv
LOG=$OUT/run.log
PROV=$OUT/RUN_PROVENANCE.txt
[ -e "$CSV" ] && { echo "cases.csv already exists, refusing to run again: $OUT"; exit 2; }
grep -q 'PRECHECK: PASS' "$HERE/precheck.log" 2>/dev/null || { echo "run precheck.sh first (needs PRECHECK: PASS)"; exit 2; }
mkdir -p "$OUT"

TS=$(date +%s)
CHECKUP=consent_bench_scenario2_checkup
EPSL_R1=consent_bench_epsl_standard_r1
REVOKED_END=end-tierbench-1792708871
DEC_PENDING=req_arc_pending_$TS
DEC_BETA=req_arc_beta_$TS
C7=$(cat "$HERE/case7_identity.txt" 2>/dev/null || true)
rid() { echo "arc-$1-$TS"; }

csvrow() { python3 -I -c 'import csv,sys; csv.writer(sys.stdout, lineterminator="\n").writerow(sys.argv[1:])' "$@" >> "$CSV"; }

setup() {  # setup <label> <caller> <org> <cc> <fn> [args...]   must commit VALID, otherwise the run stops
  local label=$1; as "$2" "$3"; shift 3
  local out; out=$(invoke "$@")
  echo "== setup $label" >> "$LOG"; echo "$out" | tail -3 >> "$LOG"
  if ! echo "$out" | grep -q "committed with status (VALID)"; then
    echo "STOPPED at setup: $label" | tee -a "$LOG"; echo "$out" | tail -3
    echo "outcome:  STOPPED at setup $label" >> "$PROV"; exit 1
  fi
  echo "setup $label: VALID" | tee -a "$LOG"
}

# case_ <id> <expected kind GRANTED|DENIED|ERROR> <expected text> <description> <caller> <org> <requestID> <RequestAccess args after requestID...>
# Records whatever happens, never retried. For ERROR the expected text must appear in the error message;
# for DENIED the expected text is the reason readback_b2.py must find in the decision record.
case_() {
  local id=$1 kind=$2 want=$3 desc=$4 who=$5 org=$6 req=$7; shift 7
  as "$who" "$org"
  local out; out=$(invoke data_access RequestAccess "$req" "$@")
  echo "== case $id $desc" >> "$LOG"; echo "$out" | tail -3 >> "$LOG"
  local txid status payload got
  txid=$(echo "$out" | grep -oE 'txid \[[0-9a-f]{64}\] committed' | tail -1 | grep -oE '[0-9a-f]{64}')
  status=$(echo "$out" | grep -oE 'committed with status \([A-Z_]+\)' | tail -1 | grep -oE '[A-Z_]{3,}')
  payload=$(echo "$out" | grep -o 'payload:"[^"]*"' | tail -1 | sed 's/payload:"\(.*\)"/\1/')
  if [ -z "$status" ]; then
    status=ERROR
    payload=$(echo "$out" | grep -oE 'message:"[^"]*"|Error: .*' | tail -1 | cut -c1-300)
    got=ERROR
  elif [ "$status" = VALID ] && [ "$payload" = true ]; then got=GRANTED
  elif [ "$status" = VALID ] && [ "$payload" = false ]; then got=DENIED
  else got="$status"; fi
  local pass=FAIL
  if [ "$got" = "$kind" ]; then
    if [ "$kind" = ERROR ]; then echo "$payload" | grep -qF "$want" && pass=PASS; else pass=PASS; fi
  fi
  csvrow "$id" "$desc" "$who" "$req" "$kind" "$want" "$status" "$got" "$pass" "$txid" "$payload"
  printf 'case %-3s %-58s expected %-7s got %-7s %s\n' "$id" "$desc" "$kind" "$got" "$pass" | tee -a "$LOG"
}

as compliance_admin1 2
{
  echo "B2 access refusal coverage, single attempt, Additional_benchmark/access-refusal-coverage/run_refusals.sh"
  echo "launched: $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "channel height before run: $(height)"
  echo "script md5: $(md5sum "$0" | cut -d' ' -f1)"
  echo "ids: suffix $TS, decisions $DEC_PENDING $DEC_BETA, case 7 identity: ${C7:-none}"
} > "$PROV"
cat "$PROV" | tee "$LOG"
csvrow case description caller requestID expected_kind expected_text status got result txid payload

EXPIRES=$((TS + 3600))
setup "S1 dr_jones CreateEmergencyDecision $DEC_PENDING patient_unc_alpha (left PENDING)" dr_jones 1 \
  emergency_governance CreateEmergencyDecision $DEC_PENDING patient_unc_alpha $EXPIRES
setup "S2a dr_patel CreateEmergencyDecision $DEC_BETA patient_unc_beta" dr_patel 2 \
  emergency_governance CreateEmergencyDecision $DEC_BETA patient_unc_beta $EXPIRES
setup "S2b dr_patel DecideEmergency $DEC_BETA patient_unc_beta APPROVED" dr_patel 2 \
  emergency_governance DecideEmergency $DEC_BETA patient_unc_beta APPROVED

case_ C0 GRANTED "consent approved" "control: own active consent" dr_smith 1 "$(rid C0)" \
  dr_smith patient_alice regular_checkup medical_history $CHECKUP '' '' ''
case_ 1 ERROR "identity mismatch" "requester named is not the caller" dr_smith 1 "$(rid 1)" \
  dr_jones patient_alice regular_checkup medical_history $CHECKUP '' '' ''
case_ 2 ERROR "already has an access decision" "requestID of C0 reused" dr_smith 1 "$(rid C0)" \
  dr_smith patient_alice regular_checkup medical_history $CHECKUP '' '' ''
case_ 3a DENIED "consent patient_binding_mismatch" "consent of patient_alice used for patient_dan" dr_smith 1 "$(rid 3a)" \
  dr_smith patient_dan regular_checkup medical_history $CHECKUP '' '' ''
case_ 3b DENIED "consent mismatch" "consent of another requester (dr_smith)" dr_jones 1 "$(rid 3b)" \
  dr_jones patient_alice regular_checkup medical_history $CHECKUP '' '' ''
case_ 3c DENIED "consent category_mismatch" "data category not in the consent" dr_smith 1 "$(rid 3c)" \
  dr_smith patient_alice regular_checkup genomics $CHECKUP '' '' ''
case_ 3d DENIED "consent expired" "consent expired on 8 Nov 2026" researcher_uni1 2 "$(rid 3d)" \
  researcher_uni1 patient_alice diabetes_research lab_results $EPSL_R1 '' '' ''
case_ 4 DENIED "reference invalid" "unconscious: revoked endorsement of another patient" dr_reyes 1 "$(rid 4)" \
  dr_reyes patient_unc_alpha specialist_review neurological_assessment '' $REVOKED_END '' ''
case_ 5a DENIED "emergency-governance rejected" "unconscious: emergency decision still pending" dr_reyes 1 "$(rid 5a)" \
  dr_reyes patient_unc_alpha specialist_review neurological_assessment '' '' $DEC_PENDING ''
case_ 5b DENIED "emergency-governance rejected" "unconscious: decision approved for another patient" dr_reyes 1 "$(rid 5b)" \
  dr_reyes patient_unc_alpha specialist_review neurological_assessment '' '' $DEC_BETA ''
case_ 6 DENIED "critical access denied: not an authorised clinician and no endorsement" \
  "critical: caller without emergency authority" dr_smith 1 "$(rid 6)" \
  dr_smith patient_crita_twoscenario critical_care vitals '' '' '' ''
if [ -n "$C7" ]; then
  case_ 7 ERROR "unregistered requester requires reference" "caller not registered ($C7)" "$C7" 1 "$(rid 7)" \
    "$C7" patient_alice regular_checkup medical_history $CHECKUP '' '' ''
else
  echo "case 7 skipped: precheck found no unregistered identity" | tee -a "$LOG"
fi

{
  echo "ended:    $(date '+%Y-%m-%d %H:%M:%S %Z')"
  echo "channel height after run: $(height)"
  n=$(($(wc -l < "$CSV") - 1)); p=$(grep -c ',PASS,' "$CSV")
  echo "outcome:  COMPLETE: $p of $n cases returned the expected kind (ledger check below)"
} >> "$PROV"
tail -3 "$PROV"
python3 -I "$HERE/readback_b2.py" "$OUT"
