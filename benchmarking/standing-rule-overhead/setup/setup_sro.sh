#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# Row 2.7 untimed setup, run once before the initial stage. Invokes deployed
# chaincode only, no chaincode change. Stops at the first failed step.
#
#   1. identity_admin1  registration.RegisterParticipant x 40
#                       bench_req_01 .. bench_req_40, role researcher
#   2. patient_bob, patient_jack  consent.CreateConsentTemplate x 2
#                       one standing rule each: any requester, purpose
#                       fatiguebench.*, category labs, unlimited triggers
#   3. wait out the 5 s cooling-off, then one RequestConsentWithFatigueCheck
#      per standing rule (as researcher_uni1) so the rule is promoted to
#      ACTIVE and the timed rounds do not carry that one-off write
#   4. researcher_uni1  consent.RequestConsentWithFatigueCheck x 15
#                       patient_eve x bench_req_16 .. 30, purpose blockedbench,
#                       so later repeats of the same request are blocked
#
# Then read-only checks. The output is written to setup/setup_sro.log.
# ---------------------------------------------------------------------------
set -u

R=/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric
export PATH=$R/bin:$PATH FABRIC_CFG_PATH=$R/config CORE_PEER_TLS_ENABLED=true
ORDERER_CA=$R/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem
CA1=$R/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt
CA2=$R/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt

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
step() {  # step <label> <cc> <fn> [args...]; prints the payload line
  local label=$1; shift
  out=$(invoke "$@")
  echo "$out" | grep -q "committed with status (VALID)" || { echo "== $label"; echo "$out" | tail -3; echo "STOPPED at: $label"; exit 1; }
  echo "== $label: VALID $(echo "$out" | grep -o 'payload:"[^"]*"')"
}

now=$(date +%s)
exp=$((now + 30 * 86400))
echo "setup started $(date '+%Y-%m-%d %H:%M:%S %Z')"

as identity_admin1 1
for i in $(seq -w 1 40); do
  step "RegisterParticipant bench_req_$i" registration RegisterParticipant \
    bench_req_$i researcher researcher "Benchmark Institute" "Fatigue Benchmark" "Consent requests" IE ''
done

for p in patient_bob patient_jack; do
  as $p 1
  step "CreateConsentTemplate tpl_sro_$p" consent CreateConsentTemplate \
    $p tpl_sro_$p '' '' '' '["fatiguebench.*"]' '["labs"]' false '[]' '' 0 0 '' false
done

echo "== waiting 8 s for the 5 s cooling-off"
sleep 8
as researcher_uni1 2
for p in patient_bob patient_jack; do
  step "promote tpl_sro_$p (RequestConsentWithFatigueCheck)" consent RequestConsentWithFatigueCheck \
    consent-sro-promote-$p-$now $p bench_req_31 '["fatiguebench.promote"]' '["labs"]' \
    explicit_consent none bench_policydoc_hash_v1 '' 0 $exp
done

for i in $(seq 16 30); do
  r=bench_req_$i
  step "seed blocked pool patient_eve x $r" consent RequestConsentWithFatigueCheck \
    consent-sro-seed-patient_eve-$r-$now patient_eve $r '["blockedbench"]' '["labs"]' \
    explicit_consent none bench_policydoc_hash_v1 '' 0 $exp
done

echo "== read-only checks"
as identity_admin1 1
echo "IsParticipantActive bench_req_01: $(query registration IsParticipantActive bench_req_01)"
echo "IsParticipantActive bench_req_40: $(query registration IsParticipantActive bench_req_40)"
for p in patient_bob patient_jack; do
  as $p 1
  echo "GetMyConsentTemplates $p: $(query consent GetMyConsentTemplates $p | python3 -I -c 'import json,sys; d=json.load(sys.stdin) or []; print([(t["templateID"], t["status"], t["triggerCount"]) for t in d])')"
done
echo "channel height: $(peer channel getinfo -c mychannel 2>&1 | grep -o '"height":[0-9]*')"
echo "setup complete"
