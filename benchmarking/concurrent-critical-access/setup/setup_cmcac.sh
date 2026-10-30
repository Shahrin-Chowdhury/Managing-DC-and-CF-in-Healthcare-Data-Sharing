#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# CMCAC-1 untimed setup, run once before the initial stage. Invokes deployed
# chaincode only, no chaincode change. Stops at the first failed step.
#
# Two unrelated patients, each with their own clinician and org:
#   A  patient_crita_twoscenario  lead clinician dr_jones (Org1)
#   B  patient_critb_twoscenario  lead clinician dr_patel (Org2)
# For each:
#   1. identity_admin1  patient_id.RegisterPatientByAdmin
#   2. identity_admin1  emergency_governance.RegisterEmergencyGovernance
#   3. own clinician    emergency_governance.UpdateHealthState  CRITICAL
#
# Then read-only checks, and one simulated RequestAccess per patient (a
# query, not committed). The output is written to setup/setup_cmcac.log.
# ---------------------------------------------------------------------------
set -u

R=/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric
export PATH=$R/bin:$PATH FABRIC_CFG_PATH=$R/config CORE_PEER_TLS_ENABLED=true
ORDERER_CA=$R/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem
CA1=$R/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt
CA2=$R/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt

# patient  clinician  clinician-org  external-ID
PAIRS="patient_crita_twoscenario dr_jones 1 EXT-BENCH-CMCAC-A-V13
patient_critb_twoscenario dr_patel 2 EXT-BENCH-CMCAC-B-V13"

as() {  # as <enrollmentID> <org number>
  export CORE_PEER_LOCALMSPID=Org$2MSP CORE_PEER_ADDRESS=localhost:$([ "$2" = 1 ] && echo 17051 || echo 19051)
  export CORE_PEER_TLS_ROOTCERT_FILE=$R/org$2/crypto-config-ca/peerOrganizations/org$2.example.com/peers/peer0.org$2.example.com/tls/ca.crt
  export CORE_PEER_MSPCONFIGPATH=$R/org$2/crypto-config-ca/peerOrganizations/org$2.example.com/users/$1@org$2.example.com/msp
}
# Arguments are JSON-encoded by python, so array arguments keep their quotes.
ctor() { python3 -I -c 'import json,sys; print(json.dumps({"Args": sys.argv[1:]}))' "$@"; }
invoke() {  # invoke <cc> <fn> [args...]
  local cc=$1; shift
  peer chaincode invoke -o localhost:17050 --ordererTLSHostnameOverride orderer.example.com \
    --tls --cafile "$ORDERER_CA" -C mychannel -n "$cc" \
    --peerAddresses localhost:17051 --tlsRootCertFiles "$CA1" \
    --peerAddresses localhost:19051 --tlsRootCertFiles "$CA2" \
    -c "$(ctor "$@")" --waitForEvent 2>&1
}
query() { local cc=$1; shift; peer chaincode query -C mychannel -n "$cc" -c "$(ctor "$@")" 2>&1 | tail -1; }
step() {  # step <label> <cc> <fn> [args...]
  local label=$1; shift
  echo "== $label"
  out=$(invoke "$@"); echo "$out" | tail -3
  echo "$out" | grep -q "committed with status (VALID)" || { echo "STOPPED at: $label"; exit 1; }
}

now=$(date +%s)
while read -r patient clinician org ext; do
  as identity_admin1 1
  step "RegisterPatientByAdmin $patient" patient_id RegisterPatientByAdmin \
    $patient $ext \
    "$(echo -n "cmcac-v13-data-$patient-$now" | sha256sum | cut -d' ' -f1)" \
    "$(echo -n "cmcac-v13-ssn-$patient-$now" | sha256sum | cut -d' ' -f1)" \
    adult_competent 0
  step "RegisterEmergencyGovernance $patient ($clinician)" emergency_governance RegisterEmergencyGovernance \
    $patient $clinician patient_alice
  as $clinician $org
  step "UpdateHealthState $patient CRITICAL ($clinician)" emergency_governance UpdateHealthState \
    $patient CRITICAL "Cardiac arrest; resuscitation underway; immediate break-glass needed (CMCAC-1 benchmark)" ''
done <<< "$PAIRS"

echo "== read-only checks"
while read -r patient clinician org ext; do
  as $clinician $org
  echo "GetHealthState $patient: $(query emergency_governance GetHealthState $patient)"
  echo "ValidatePatientForAccess $patient: $(query patient_id ValidatePatientForAccess $patient)"
  echo "CanInitiateEmergency $clinician: $(query registration CanInitiateEmergency $clinician)"
  echo "simulated RequestAccess $patient as $clinician: $(query data_access RequestAccess req-cmcac-probe-$patient $clinician $patient cardiac_emergency cardiac '' '' '' '')"
done <<< "$PAIRS"
echo "channel height: $(peer channel getinfo -c mychannel 2>&1 | grep -o '"height":[0-9]*')"
echo "setup complete"
