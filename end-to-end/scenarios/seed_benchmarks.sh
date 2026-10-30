#!/usr/bin/env bash
# seed_benchmarks.sh — one-time ledger seed for benchmark Scenarios 1 to 5
# on the fresh ver_13 network. Idempotent: safe to re-run.
#
# Creates only what the workloads do not create themselves:
#   - dr_jones, dr_patel: authorised clinicians with emergency authority (multi-sig)
#   - dr_smith: ordinary doctor, no emergency authority
#   - patient_alice: registered in patient_id, emergency governance with
#     dr_jones as authorised clinician, health state NORMAL
#   - consent_bench_scenario2_checkup: patient_alice -> dr_smith,
#     regular_checkup / medical_history, ACTIVE, 90-day expiry
# dr_reyes is deliberately NOT registered (Scenario 4 depends on it).

export FABRIC_ROOT="/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric"
SCEN="${FABRIC_ROOT}/end-to-end/scenarios"
source "${SCEN}/_lib.sh"

echo "=== [1] dr_jones and dr_patel (authorised clinicians, emergency authority) ==="
bash "${SCEN}/_setup_clinicians.sh"

echo
echo "=== [2] dr_smith (authorised clinician by certificate role; NO emergency authority) ==="
# dr_smith's certificate role is authorized_clinician (privileged), so
# self-registration is refused; register through the multi-sig path, as for
# dr_jones, but do NOT grant emergency authority (Scenario 5 needs it false).
setIdentity "identity_admin1" 1
out=$(query "registration" "IsParticipantActive" "dr_smith" 2>&1)
if echo "$out" | grep -q "true"; then
  echo "    (already registered)"
else
  ACTION_ID="reg_dr_smith_$(date +%s)"
  PARAMS="{\\\"participantID\\\":\\\"dr_smith\\\",\\\"role\\\":\\\"authorized_clinician\\\",\\\"participantType\\\":\\\"authorized_clinician\\\",\\\"organization\\\":\\\"City Hospital\\\",\\\"department\\\":\\\"General Practice\\\",\\\"specialization\\\":\\\"Family Medicine\\\",\\\"jurisdiction\\\":\\\"IE\\\"}"
  invoke "registration" "RequestSensitiveAction" \
    "${ACTION_ID}" "REGISTER_PRIVILEGED_PARTICIPANT" \
    "${PARAMS}" "Register dr_smith as authorized_clinician" > /dev/null 2>&1
  sleep 2
  setIdentity "lifecycle_admin1" 1
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 1" > /dev/null 2>&1
  sleep 2
  setIdentity "compliance_admin1" 2
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 2 - executes" > /dev/null 2>&1
  sleep 2
  echo "    registration complete"
fi

echo
echo "=== [3] patient_alice in patient_id ==="
setIdentity "identity_admin1" 1
DATA_HASH=$(printf 'demo:patient_alice' | sha256sum | cut -d' ' -f1)
SSN_HASH=$(printf 'ssn:patient_alice' | sha256sum | cut -d' ' -f1)
out=$(invoke "patient_id" "RegisterPatientByAdmin" \
  "patient_alice" "ext_patient_alice" "${DATA_HASH}" "${SSN_HASH}" "adult_competent" "0" 2>&1)
echo "$out" | grep -q "Chaincode invoke successful" && echo "    OK" || echo "    RESULT (may already exist): $out"
sleep 2

echo
echo "=== [4] patient_alice emergency governance (authorised clinician dr_jones) ==="
setIdentity "identity_admin1" 1
out=$(invoke "emergency_governance" "RegisterEmergencyGovernance" \
  "patient_alice" "dr_jones" "family_contact_patient_alice" 2>&1)
echo "$out" | grep -q "Chaincode invoke successful" && echo "    OK" || echo "    RESULT (may already exist): $out"
sleep 2

echo
echo "=== [5] consent_bench_scenario2_checkup (patient_alice -> dr_smith) ==="
EXPIRY_AT=$(( $(date +%s) + 90*86400 ))
setIdentity "patient_alice" 1
out=$(invoke "consent" "CreateConsent" \
  "consent_bench_scenario2_checkup" "patient_alice" "dr_smith" \
  '[\"regular_checkup\"]' '[\"medical_history\"]' \
  "explicit_consent" "none" "policydoc_hash_v1" \
  "ALLOW" "0" "$EXPIRY_AT" \
  "[]" "0" "false" "" "" "" "" 2>&1)
echo "$out" | grep -q "Chaincode invoke successful" && echo "    OK" || echo "    RESULT (may already exist): $out"
sleep 2

echo
echo "=== [6] Verification ==="
setIdentity "identity_admin1" 1
echo "dr_jones  active / emergency:  $(query registration IsParticipantActive dr_jones 2>&1 | tr -d '\n') / $(query registration CanInitiateEmergency dr_jones 2>&1 | tr -d '\n')"
echo "dr_patel  active / emergency:  $(query registration IsParticipantActive dr_patel 2>&1 | tr -d '\n') / $(query registration CanInitiateEmergency dr_patel 2>&1 | tr -d '\n')"
echo "dr_smith  active / emergency:  $(query registration IsParticipantActive dr_smith 2>&1 | tr -d '\n') / $(query registration CanInitiateEmergency dr_smith 2>&1 | tr -d '\n')"
echo "dr_reyes  active (must be false): $(query registration IsParticipantActive dr_reyes 2>&1 | tr -d '\n')"
echo "patient_alice health state:     $(query emergency_governance GetHealthState patient_alice 2>&1 | tr -d '\n')"
setIdentity "dr_smith" 1
echo "Scenario 2 consent status:      $(query consent GetConsentStatus consent_bench_scenario2_checkup dr_smith regular_checkup medical_history 2>&1 | tr -d '\n' | cut -c1-200)"
echo "=== Seed complete ==="
