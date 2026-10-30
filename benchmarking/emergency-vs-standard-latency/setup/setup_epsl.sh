#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# EPSL-1 untimed setup, run once before the initial stage. Invokes deployed
# chaincode only, no chaincode change. Stops at the first failed step.
#
#   1. patient_alice    consent.CreateConsent            standard-path consent
#                       for researcher_uni1 (diabetes_research, lab_results)
#   2. identity_admin1  patient_id.RegisterPatientByAdmin  bench_epsl_critical_patient
#   3. identity_admin1  emergency_governance.RegisterEmergencyGovernance
#                       lead clinician dr_jones, contact patient_alice
#   4. dr_jones         emergency_governance.UpdateHealthState  CRITICAL
#
# Then read-only checks of everything RequestAccess needs. The output is
# written to setup/setup_epsl.log.
# ---------------------------------------------------------------------------
set -u

R=/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric
export PATH=$R/bin:$PATH FABRIC_CFG_PATH=$R/config CORE_PEER_TLS_ENABLED=true
ORDERER_CA=$R/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem
CA1=$R/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt
CA2=$R/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt

CONSENT_ID=consent_bench_epsl_standard
STD_PATIENT=patient_alice
STD_REQUESTER=researcher_uni1
CRIT_PATIENT=bench_epsl_critical_patient
CRIT_CLINICIAN=dr_jones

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
expiry=$((now + 7 * 86400))

as $STD_PATIENT 1
step "1 CreateConsent $CONSENT_ID" consent CreateConsent \
  $CONSENT_ID $STD_PATIENT $STD_REQUESTER '["diabetes_research"]' '["lab_results"]' \
  explicit_consent none bench_policydoc_hash_v1 ALLOW 0 $expiry '[]' 0 false '' '' '' ''

as identity_admin1 1
step "2 RegisterPatientByAdmin $CRIT_PATIENT" patient_id RegisterPatientByAdmin \
  $CRIT_PATIENT EXT-BENCH-EPSL-V13 \
  "$(echo -n "epsl-v13-data-$now" | sha256sum | cut -d' ' -f1)" \
  "$(echo -n "epsl-v13-ssn-$now" | sha256sum | cut -d' ' -f1)" \
  adult_competent 0

step "3 RegisterEmergencyGovernance $CRIT_PATIENT" emergency_governance RegisterEmergencyGovernance \
  $CRIT_PATIENT $CRIT_CLINICIAN $STD_PATIENT

as $CRIT_CLINICIAN 1
step "4 UpdateHealthState $CRIT_PATIENT CRITICAL" emergency_governance UpdateHealthState \
  $CRIT_PATIENT CRITICAL "Cardiac arrest; resuscitation underway; immediate break-glass needed (EPSL-1 benchmark)" ''

echo "== read-only checks"
as $STD_REQUESTER 2
echo "GetConsentStatus $CONSENT_ID as $STD_REQUESTER: $(query consent GetConsentStatus $CONSENT_ID $STD_REQUESTER diabetes_research lab_results)"
as $CRIT_CLINICIAN 1
echo "GetHealthState $STD_PATIENT: $(query emergency_governance GetHealthState $STD_PATIENT)"
echo "GetHealthState $CRIT_PATIENT: $(query emergency_governance GetHealthState $CRIT_PATIENT)"
echo "ValidatePatientForAccess $CRIT_PATIENT: $(query patient_id ValidatePatientForAccess $CRIT_PATIENT)"
echo "CanInitiateEmergency $CRIT_CLINICIAN: $(query registration CanInitiateEmergency $CRIT_CLINICIAN)"
echo "channel height: $(peer channel getinfo -c mychannel 2>&1 | grep -o '"height":[0-9]*')"
echo "setup complete"
