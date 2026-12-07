#!/usr/bin/env bash
# B2 precheck. Read only: peer chaincode query (simulated on one peer, never committed).
#     ./Additional_benchmark/access-refusal-coverage/precheck.sh      (from Last_benchmarking/)
# 1. the health state and access check of every patient the cases use
# 2. registration and emergency authority of every caller
# 3. picks the identity for case 7: the first candidate whose simulated
#    RequestAccess returns "unregistered requester requires reference"
# 4. simulates every case that needs no setup and prints what it returns
# Writes precheck.log and case7_identity.txt next to this script. Changes nothing.
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
. "$HERE/../_peer.sh"
OUT=$HERE/precheck.log
ok=1
CHECKUP=consent_bench_scenario2_checkup
EPSL_R1=consent_bench_epsl_standard_r1
REVOKED_END=end-tierbench-1792708871
T=$(date +%s)

sim() {  # sim <id> <caller> <org> <requestAccess args...>  prints the simulated result of RequestAccess
  local id=$1 who=$2 org=$3; shift 3
  as "$who" "$org"
  local out; out=$(query data_access RequestAccess "precheck-$id-$T" "$@")
  echo "simulate $id as $who: $out"
}
expect() {  # expect <label> <got> <want>
  if [ "$2" = "$3" ]; then echo "  ok  $1 = $2"; else echo "  NO  $1 = $2 (want $3)"; ok=0; fi
}
{
  echo "B2 precheck (queries only, nothing committed), $(date '+%Y-%m-%d %H:%M:%S %Z')"
  as compliance_admin1 2
  echo "-- health state"
  for p in "patient_alice NORMAL" "patient_dan NORMAL" "patient_unc_alpha EMERGENCY_UNCONSCIOUS" \
           "patient_unc_beta EMERGENCY_UNCONSCIOUS" "patient_crita_twoscenario CRITICAL"; do
    set -- $p
    expect "GetHealthState $1" "$(query emergency_governance GetHealthState "$1" | tr -d '"')" "$2"
    expect "ValidatePatientForAccess $1" "$(query patient_id ValidatePatientForAccess "$1")" true
  done
  echo "-- callers"
  # dr_reyes holds emergency authority on the ledger; it does not matter here, since
  # his cases (4, 5a, 5b) are EMERGENCY_UNCONSCIOUS, where only the endorsement and the
  # emergency decision are checked (data_access_chaincode.go:763-790)
  for c in "dr_smith true false" "dr_reyes true true" "researcher_uni1 true false" "dr_jones true true" "dr_patel true true"; do
    set -- $c
    expect "IsParticipantActive $1" "$(query registration IsParticipantActive "$1")" "$2"
    expect "CanInitiateEmergency $1" "$(query registration CanInitiateEmergency "$1")" "$3"
  done
  echo "-- consents"
  echo "  GetConsentStatus $CHECKUP dr_smith: $(query consent GetConsentStatus $CHECKUP dr_smith regular_checkup medical_history)"
  echo "  GetConsentStatus $EPSL_R1 researcher_uni1: $(query consent GetConsentStatus $EPSL_R1 researcher_uni1 diabetes_research lab_results)"

  echo "-- case 7 identity (needs a role attribute and no active registration)"
  rm -f "$HERE/case7_identity.txt"
  for cand in nurse_brown dr_murphy bench-doctor bench-clinician; do
    out=$(sim c7 "$cand" 1 "$cand" patient_alice regular_checkup medical_history $CHECKUP '' '' '')
    echo "  $out"
    if echo "$out" | grep -q 'unregistered requester requires reference'; then
      echo "$cand" > "$HERE/case7_identity.txt"; echo "  case 7 identity: $cand"; break
    fi
  done
  [ -s "$HERE/case7_identity.txt" ] || echo "  no unregistered identity found: case 7 will be skipped"

  echo "-- simulated cases (no setup needed); expected in brackets"
  sim C0 dr_smith 1 dr_smith patient_alice regular_checkup medical_history $CHECKUP '' '' ''; echo "     [true]"
  sim 1  dr_smith 1 dr_jones patient_alice regular_checkup medical_history $CHECKUP '' '' ''; echo "     [identity mismatch]"
  sim 3a dr_smith 1 dr_smith patient_dan regular_checkup medical_history $CHECKUP '' '' ''; echo "     [false, consent patient_binding_mismatch]"
  sim 3b dr_jones 1 dr_jones patient_alice regular_checkup medical_history $CHECKUP '' '' ''; echo "     [false, consent mismatch]"
  sim 3c dr_smith 1 dr_smith patient_alice regular_checkup genomics $CHECKUP '' '' ''; echo "     [false, consent category_mismatch]"
  sim 3d researcher_uni1 2 researcher_uni1 patient_alice diabetes_research lab_results $EPSL_R1 '' '' ''; echo "     [false, consent expired]"
  sim 4  dr_reyes 1 dr_reyes patient_unc_alpha specialist_review neurological_assessment '' $REVOKED_END '' ''; echo "     [false, reference invalid]"
  sim 6  dr_smith 1 dr_smith patient_crita_twoscenario critical_care vitals '' '' '' ''; echo "     [false, critical access denied: not an authorised clinician and no endorsement]"
  echo "   (a simulated denial returns false; the reason is checked on the ledger after the run)"
  echo "channel $(height)"
  [ $ok = 1 ] && echo "PRECHECK: PASS" || echo "PRECHECK: FAIL, do not run B2"
} 2>&1 | tee "$OUT"
