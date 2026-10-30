#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# CMUAC-1 untimed setup, run once just before the initial stage. Invokes
# deployed chaincode only, no chaincode change. Stops at the first failed
# step.
#
# Two unrelated patients, each with their own treating clinician and
# specialist:
#   alpha  patient_unc_alpha  treating dr_jones (Org1)  specialist dr_reyes (Org1)
#   beta   patient_unc_beta   treating dr_patel (Org2)  specialist dr_smith (Org1)
# For each:
#   1. identity_admin1  patient_id.RegisterPatientByAdmin
#   2. identity_admin1  emergency_governance.RegisterEmergencyGovernance
#                       (treating clinician as lead clinician)
#   3. treating         emergency_governance.UpdateHealthState  EMERGENCY_UNCONSCIOUS
#   4. treating         clinical_endorsement.CreateClinicalEndorsement
#                       naming the specialist; purpose specialist_review;
#                       category and access scope neurological_assessment
#                       (ver_13 requires the access scope to contain the
#                       requested category); expires in 7 days
#   5. treating         emergency_governance.CreateEmergencyDecision
#                       expires in 71 hours (ver_13 maximum 72 hours)
#   6. treating         emergency_governance.DecideEmergency  APPROVED
#
# Both stages must run before the decisions expire, 71 hours after this
# script. Then read-only checks, and one simulated RequestAccess per patient
# (a query, not committed). The output is written to setup/setup_cmuac.log.
# ---------------------------------------------------------------------------
set -u

R=/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric
export PATH=$R/bin:$PATH FABRIC_CFG_PATH=$R/config CORE_PEER_TLS_ENABLED=true
ORDERER_CA=$R/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem
CA1=$R/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt
CA2=$R/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt

PURPOSE=specialist_review
CATEGORY=neurological_assessment
# patient  treating  treating-org  specialist  specialist-org  external-ID  tag
PAIRS="patient_unc_alpha dr_jones 1 dr_reyes 1 EXT-BENCH-CMUAC-ALPHA-V13 alpha
patient_unc_beta dr_patel 2 dr_smith 1 EXT-BENCH-CMUAC-BETA-V13 beta"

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
endorse_expiry=$((now + 7 * 86400))
decision_expiry=$((now + 71 * 3600))
echo "setup started $(date '+%Y-%m-%d %H:%M:%S %Z'); decisions expire $(date -d @$decision_expiry '+%Y-%m-%d %H:%M:%S %Z')"

while read -r patient treating torg specialist sorg ext tag; do
  as identity_admin1 1
  step "RegisterPatientByAdmin $patient" patient_id RegisterPatientByAdmin \
    $patient $ext \
    "$(echo -n "cmuac-v13-data-$patient-$now" | sha256sum | cut -d' ' -f1)" \
    "$(echo -n "cmuac-v13-ssn-$patient-$now" | sha256sum | cut -d' ' -f1)" \
    adult_competent 0
  step "RegisterEmergencyGovernance $patient ($treating)" emergency_governance RegisterEmergencyGovernance \
    $patient $treating patient_alice
  as $treating $torg
  step "UpdateHealthState $patient EMERGENCY_UNCONSCIOUS ($treating)" emergency_governance UpdateHealthState \
    $patient EMERGENCY_UNCONSCIOUS "Unresponsive after head injury; GCS 6; specialist review needed (CMUAC-1 benchmark)" ''
  step "CreateClinicalEndorsement endorsement_cmuac1_$tag ($treating names $specialist)" clinical_endorsement CreateClinicalEndorsement \
    endorsement_cmuac1_$tag $patient "[\"$specialist\"]" bench_cmuac1_project_hash \
    "[\"$PURPOSE\"]" "[\"$CATEGORY\"]" "[\"$CATEGORY\"]" $endorse_expiry \
    "Neurological assessment by specialist during unconscious emergency (CMUAC-1 benchmark)" false ''
  step "CreateEmergencyDecision req_cmuac1_$tag" emergency_governance CreateEmergencyDecision \
    req_cmuac1_$tag $patient $decision_expiry
  step "DecideEmergency req_cmuac1_$tag APPROVED ($treating)" emergency_governance DecideEmergency \
    req_cmuac1_$tag $patient APPROVED
done <<< "$PAIRS"

echo "== read-only checks"
while read -r patient treating torg specialist sorg ext tag; do
  as $specialist $sorg
  echo "GetHealthState $patient: $(query emergency_governance GetHealthState $patient)"
  echo "ValidatePatientForAccess $patient: $(query patient_id ValidatePatientForAccess $patient)"
  echo "IsParticipantActive $specialist: $(query registration IsParticipantActive $specialist)"
  echo "ValidateEndorsementWithCategory endorsement_cmuac1_$tag: $(query clinical_endorsement ValidateEndorsementWithCategory endorsement_cmuac1_$tag $specialist $patient $PURPOSE $CATEGORY)"
  echo "IsEmergencyApprovedForPatient req_cmuac1_$tag: $(query emergency_governance IsEmergencyApprovedForPatient req_cmuac1_$tag $patient)"
  echo "simulated RequestAccess $patient as $specialist: $(query data_access RequestAccess req-cmuac-probe-$patient $specialist $patient $PURPOSE $CATEGORY '' endorsement_cmuac1_$tag req_cmuac1_$tag '')"
done <<< "$PAIRS"
echo "channel height: $(peer channel getinfo -c mychannel 2>&1 | grep -o '"height":[0-9]*')"
echo "setup complete"
