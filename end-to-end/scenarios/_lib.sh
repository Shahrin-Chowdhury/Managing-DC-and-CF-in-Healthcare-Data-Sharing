#!/usr/bin/env bash
# Shared helpers for scenario scripts.
# Source this file from each scenario:    source "$(dirname "$0")/_lib.sh"

# ---- paths ----
FABRIC_ROOT="${FABRIC_ROOT:-/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric}"
export PATH="${FABRIC_ROOT}/bin:${PATH}"
export FABRIC_CFG_PATH="${FABRIC_ROOT}/config"
export CORE_PEER_TLS_ENABLED=true
export ORDERER_CA="${FABRIC_ROOT}/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem"
export PEER0_ORG1_CA="${FABRIC_ROOT}/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt"
export PEER0_ORG2_CA="${FABRIC_ROOT}/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt"
export CHANNEL="${CHANNEL:-mychannel}"

# ---- counters used by assertions ----
ASSERT_PASS=0
ASSERT_FAIL=0
SCENARIO_OK=1
SCENARIO_ID=""
SCENARIO_TITLE=""
SCENARIO_START_TS=""

# Auto-detect the scenario's own folder. Each scenario lives in
# scenarios/scenario_N/sNN_*.sh and writes output to scenarios/scenario_N/output/.
# BASH_SOURCE[1] is the script that sourced this file.
_SCENARIO_SCRIPT="${BASH_SOURCE[1]:-$0}"
_SCENARIO_DIR="$(cd "$(dirname "$_SCENARIO_SCRIPT")" && pwd)"
OUTPUT_DIR="${OUTPUT_DIR:-${_SCENARIO_DIR}/output}"
mkdir -p "${OUTPUT_DIR}"

# Per-scenario state dump file (populated by dumpState calls)
STATE_FILE=""
STATE_FIRST=1

# ---- identity switching ----
# setIdentity <enrollmentID> <org>
#   org = 1 or 2
setIdentity() {
  local id="$1"
  local org="$2"
  local org_lower="org${org}"
  local OrgUpper="Org${org}MSP"
  local peer_port="17051"
  if [ "$org" = "2" ]; then peer_port="19051"; fi

  export CORE_PEER_LOCALMSPID="${OrgUpper}"
  export CORE_PEER_TLS_ROOTCERT_FILE="${FABRIC_ROOT}/${org_lower}/crypto-config-ca/peerOrganizations/${org_lower}.example.com/peers/peer0.${org_lower}.example.com/tls/ca.crt"
  export CORE_PEER_MSPCONFIGPATH="${FABRIC_ROOT}/${org_lower}/crypto-config-ca/peerOrganizations/${org_lower}.example.com/users/${id}@${org_lower}.example.com/msp"
  export CORE_PEER_ADDRESS="localhost:${peer_port}"
}

# ---- chaincode invoke / query ----
# invoke <chaincode> <fn> [args...]
#   For write transactions. Returns peer command output.
invoke() {
  local cc="$1"; shift
  local fn="$1"; shift
  local args_json='"'"${fn}"'"'
  for a in "$@"; do
    args_json="${args_json},\"${a}\""
  done

  peer chaincode invoke \
    -o localhost:17050 --ordererTLSHostnameOverride orderer.example.com \
    --tls --cafile "${ORDERER_CA}" \
    -C "${CHANNEL}" -n "${cc}" \
    --peerAddresses localhost:17051 --tlsRootCertFiles "${PEER0_ORG1_CA}" \
    --peerAddresses localhost:19051 --tlsRootCertFiles "${PEER0_ORG2_CA}" \
    -c "{\"Args\":[${args_json}]}" \
    --waitForEvent 2>&1
}

# query <chaincode> <fn> [args...]
#   For read transactions. Returns the chaincode's response payload only.
query() {
  local cc="$1"; shift
  local fn="$1"; shift
  local args_json='"'"${fn}"'"'
  for a in "$@"; do
    args_json="${args_json},\"${a}\""
  done

  peer chaincode query \
    -C "${CHANNEL}" -n "${cc}" \
    -c "{\"Args\":[${args_json}]}" 2>&1
}

# ---- assertions ----
# assertSuccess <description> <output>
#   Pass if the output does NOT contain "Error" / "FAILED" / non-200 status.
assertSuccess() {
  local desc="$1"
  local out="$2"
  if echo "$out" | grep -qiE "^Error|FAILED|status:[^2]"; then
    echo "    ❌ $desc"
    echo "       $out" | head -3
    ASSERT_FAIL=$((ASSERT_FAIL + 1))
    SCENARIO_OK=0
    return 1
  else
    echo "    ✓ $desc"
    ASSERT_PASS=$((ASSERT_PASS + 1))
    return 0
  fi
}

# assertFails <description> <output>
#   Pass if the output DOES contain an error (used for negative tests).
assertFails() {
  local desc="$1"
  local out="$2"
  if echo "$out" | grep -qiE "^Error|FAILED|status:[^2]"; then
    echo "    ✓ $desc (correctly rejected)"
    ASSERT_PASS=$((ASSERT_PASS + 1))
    return 0
  else
    echo "    ❌ $desc (should have been rejected but succeeded)"
    ASSERT_FAIL=$((ASSERT_FAIL + 1))
    SCENARIO_OK=0
    return 1
  fi
}

# assertContains <description> <output> <substring>
assertContains() {
  local desc="$1"
  local out="$2"
  local sub="$3"
  if echo "$out" | grep -q "$sub"; then
    echo "    ✓ $desc"
    ASSERT_PASS=$((ASSERT_PASS + 1))
    return 0
  else
    echo "    ❌ $desc (expected to contain '$sub')"
    echo "       got: $out" | head -3
    ASSERT_FAIL=$((ASSERT_FAIL + 1))
    SCENARIO_OK=0
    return 1
  fi
}

# scenarioBanner <id> <title>
scenarioBanner() {
  SCENARIO_ID="$1"
  SCENARIO_TITLE="$2"
  SCENARIO_START_TS=$(date +%s)
  local lower=$(echo "$1" | tr '[:upper:]' '[:lower:]')
  STATE_FILE="${OUTPUT_DIR}/${lower}_$(echo "$2" | tr ' ' '_' | tr -cd 'a-zA-Z0-9_' | head -c40 | tr '[:upper:]' '[:lower:]')_state.json"
  STATE_FIRST=1
  echo "" > "$STATE_FILE.tmp"
  echo "{ \"scenario\": \"${SCENARIO_ID}\", \"title\": \"${SCENARIO_TITLE}\", \"state\": [" > "$STATE_FILE.tmp"
  echo ""
  echo "======================================================"
  echo "  Scenario $1 — $2"
  echo "======================================================"
}

# dumpState <label> <chaincode> <function> [args...]
#   Captures the result of a chaincode query into the per-scenario
#   state JSON file. Each call appends one object.
dumpState() {
  local label="$1"; shift
  local cc="$1"; shift
  local fn="$1"; shift
  local out
  out=$(query "$cc" "$fn" "$@" 2>&1)
  # Escape for JSON: replace backslash/newline/quote
  local escaped=$(printf '%s' "$out" | sed 's/\\/\\\\/g; s/"/\\"/g' | tr '\n' ' ' | tr -d '\r')
  if [ "$STATE_FIRST" = "1" ]; then
    STATE_FIRST=0
  else
    echo "," >> "$STATE_FILE.tmp"
  fi
  cat >> "$STATE_FILE.tmp" <<EOF
  {
    "label": "${label}",
    "chaincode": "${cc}",
    "function": "${fn}",
    "result": "${escaped}"
  }
EOF
}

# scenarioFooter — finalises log + JSON summary + state file
scenarioFooter() {
  local end_ts=$(date +%s)
  local duration=$((end_ts - SCENARIO_START_TS))
  local status="PASSED"
  if [ "$SCENARIO_OK" != "1" ]; then status="FAILED"; fi

  # Finalise state file
  if [ -f "$STATE_FILE.tmp" ]; then
    echo "" >> "$STATE_FILE.tmp"
    echo "] }" >> "$STATE_FILE.tmp"
    mv "$STATE_FILE.tmp" "$STATE_FILE"
  fi

  echo ""
  if [ "$SCENARIO_OK" = "1" ]; then
    echo "  ✅ SCENARIO PASSED (${ASSERT_PASS} assertions in ${duration}s)"
  else
    echo "  ❌ SCENARIO FAILED (${ASSERT_PASS} passed, ${ASSERT_FAIL} failed, ${duration}s)"
  fi
  echo "======================================================"

  # JSON summary file (written by the runner wrapper so it knows the exit code)
  # We export key fields here so the wrapper can pick them up.
  export _SCENARIO_STATUS="$status"
  export _SCENARIO_ID="$SCENARIO_ID"
  export _SCENARIO_TITLE="$SCENARIO_TITLE"
  export _SCENARIO_PASS="$ASSERT_PASS"
  export _SCENARIO_FAIL="$ASSERT_FAIL"
  export _SCENARIO_DURATION="$duration"
  export _SCENARIO_STATE_FILE="$STATE_FILE"

  if [ "$SCENARIO_OK" = "1" ]; then
    exit 0
  else
    exit 1
  fi
}
