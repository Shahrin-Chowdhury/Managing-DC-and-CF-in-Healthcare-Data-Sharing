#!/usr/bin/env bash
# _setup_clinicians.sh — one-time setup that grants CanInitiateEmergency
# to specific clinicians. Used by scenarios S12+ that need an
# authorized_clinician with emergency authority. Idempotent.

source "$(dirname "$0")/_lib.sh"
echo "=== Setting up clinicians with emergency authority ==="

NOW=$(date +%s)

# ---- Step 1: register dr_jones as authorized_clinician via multi-sig ----
setIdentity "identity_admin1" 1
echo ""
echo "[1] checking if dr_jones is registered as participant..."
out=$(query "registration" "IsParticipantActive" "dr_jones" 2>&1)
if echo "$out" | grep -q "true"; then
  echo "    (already registered)"
else
  echo "    not registered yet — running multi-sig registration"
  ACTION_ID="reg_dr_jones_${NOW}"
  PARAMS="{\\\"participantID\\\":\\\"dr_jones\\\",\\\"role\\\":\\\"authorized_clinician\\\",\\\"participantType\\\":\\\"authorized_clinician\\\",\\\"organization\\\":\\\"City Hospital\\\",\\\"department\\\":\\\"Emergency\\\",\\\"specialization\\\":\\\"Trauma\\\",\\\"jurisdiction\\\":\\\"IE\\\"}"
  invoke "registration" "RequestSensitiveAction" \
    "${ACTION_ID}" "REGISTER_PRIVILEGED_PARTICIPANT" \
    "${PARAMS}" "Register dr_jones as authorized_clinician" > /dev/null 2>&1
  sleep 2
  setIdentity "lifecycle_admin1" 1
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 1" > /dev/null 2>&1
  sleep 2
  setIdentity "compliance_admin1" 2
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 2 — executes" > /dev/null 2>&1
  sleep 2
  echo "    registration complete"
fi

# ---- Step 2: grant CanInitiateEmergency to dr_jones via multi-sig ----
setIdentity "identity_admin1" 1
echo ""
echo "[2] checking if dr_jones has emergency authority..."
out=$(query "registration" "CanInitiateEmergency" "dr_jones" 2>&1)
if echo "$out" | grep -q "true"; then
  echo "    (already has emergency authority)"
else
  echo "    not granted yet — running multi-sig grant"
  ACTION_ID="grant_dr_jones_${NOW}"
  PARAMS="{\\\"participantID\\\":\\\"dr_jones\\\",\\\"endorsedBy\\\":\\\"identity_admin1\\\",\\\"trustLevel\\\":\\\"emergency_authorized\\\",\\\"institutionVerified\\\":true}"
  invoke "registration" "RequestSensitiveAction" \
    "${ACTION_ID}" "GRANT_EMERGENCY_AUTHORITY" \
    "${PARAMS}" "Grant emergency authority to dr_jones" > /dev/null 2>&1
  sleep 2
  setIdentity "lifecycle_admin1" 1
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 1" > /dev/null 2>&1
  sleep 2
  setIdentity "compliance_admin1" 2
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 2 — executes grant" > /dev/null 2>&1
  sleep 2
  echo "    grant complete"
fi

# ---- Step 3: register dr_patel as authorized_clinician via multi-sig ----
setIdentity "identity_admin1" 1
echo ""
echo "[3] checking if dr_patel is registered as participant..."
out=$(query "registration" "IsParticipantActive" "dr_patel" 2>&1)
if echo "$out" | grep -q "true"; then
  echo "    (already registered)"
else
  echo "    not registered yet — running multi-sig registration"
  ACTION_ID="reg_dr_patel_${NOW}"
  PARAMS="{\\\"participantID\\\":\\\"dr_patel\\\",\\\"role\\\":\\\"authorized_clinician\\\",\\\"participantType\\\":\\\"authorized_clinician\\\",\\\"organization\\\":\\\"City Hospital\\\",\\\"department\\\":\\\"Surgery\\\",\\\"specialization\\\":\\\"Cardiothoracic\\\",\\\"jurisdiction\\\":\\\"IE\\\"}"
  invoke "registration" "RequestSensitiveAction" \
    "${ACTION_ID}" "REGISTER_PRIVILEGED_PARTICIPANT" \
    "${PARAMS}" "Register dr_patel as authorized_clinician" > /dev/null 2>&1
  sleep 2
  setIdentity "lifecycle_admin1" 1
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 1" > /dev/null 2>&1
  sleep 2
  setIdentity "compliance_admin1" 2
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 2 — executes" > /dev/null 2>&1
  sleep 2
  echo "    registration complete"
fi

# ---- Step 4: grant CanInitiateEmergency to dr_patel via multi-sig ----
setIdentity "identity_admin1" 1
echo ""
echo "[4] checking if dr_patel has emergency authority..."
out=$(query "registration" "CanInitiateEmergency" "dr_patel" 2>&1)
if echo "$out" | grep -q "true"; then
  echo "    (already has emergency authority)"
else
  echo "    not granted yet — running multi-sig grant"
  ACTION_ID="grant_dr_patel_${NOW}"
  PARAMS="{\\\"participantID\\\":\\\"dr_patel\\\",\\\"endorsedBy\\\":\\\"identity_admin1\\\",\\\"trustLevel\\\":\\\"emergency_authorized\\\",\\\"institutionVerified\\\":true}"
  invoke "registration" "RequestSensitiveAction" \
    "${ACTION_ID}" "GRANT_EMERGENCY_AUTHORITY" \
    "${PARAMS}" "Grant emergency authority to dr_patel" > /dev/null 2>&1
  sleep 2
  setIdentity "lifecycle_admin1" 1
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 1" > /dev/null 2>&1
  sleep 2
  setIdentity "compliance_admin1" 2
  invoke "registration" "ApproveAction" "${ACTION_ID}" "APPROVE" "vote 2 — executes grant" > /dev/null 2>&1
  sleep 2
  echo "    grant complete"
fi

echo ""
echo "=== Verification ==="
setIdentity "identity_admin1" 1
echo "dr_jones  IsParticipantActive:    $(query registration IsParticipantActive dr_jones 2>&1 | tr -d '\n')"
echo "dr_jones  CanInitiateEmergency:   $(query registration CanInitiateEmergency dr_jones 2>&1 | tr -d '\n')"
echo "dr_patel  IsParticipantActive:    $(query registration IsParticipantActive dr_patel 2>&1 | tr -d '\n')"
echo "dr_patel  CanInitiateEmergency:   $(query registration CanInitiateEmergency dr_patel 2>&1 | tr -d '\n')"
echo "=== Setup complete ==="
