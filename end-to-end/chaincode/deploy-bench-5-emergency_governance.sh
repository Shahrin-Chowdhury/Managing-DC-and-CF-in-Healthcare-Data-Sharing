#!/usr/bin/env bash
# Deploy chaincode #1: registration
# Full lifecycle for ONE chaincode only — package, install, approve, commit.

set -e

# ----- chaincode-specific config -----
export CC_NAME="emergency_governance"
export CC_VERSION="bench-1"
export CC_SEQUENCE="1"
export CC_SRC_PATH="${PWD}/../../benchmarking_chaincodes/chaincodes/emergency_governance"

# ----- common Fabric config (mirrors deployChaincode/deployOrg1_GO.sh) -----
export CHANNEL_NAME="mychannel"
export CC_RUNTIME_LANGUAGE="golang"
export CORE_PEER_TLS_ENABLED=true
export FABRIC_CFG_PATH="${PWD}/../../config"

FABRIC_ROOT="${PWD}/../.."
export ORDERER_CA="${FABRIC_ROOT}/orderer/crypto-config-ca/ordererOrganizations/example.com/orderers/orderer.example.com/msp/tlscacerts/tlsca.example.com-cert.pem"
export PEER0_ORG1_CA="${FABRIC_ROOT}/org1/crypto-config-ca/peerOrganizations/org1.example.com/peers/peer0.org1.example.com/tls/ca.crt"
export PEER0_ORG2_CA="${FABRIC_ROOT}/org2/crypto-config-ca/peerOrganizations/org2.example.com/peers/peer0.org2.example.com/tls/ca.crt"

setOrg1() {
  export CORE_PEER_LOCALMSPID="Org1MSP"
  export CORE_PEER_TLS_ROOTCERT_FILE=$PEER0_ORG1_CA
  export CORE_PEER_MSPCONFIGPATH="${FABRIC_ROOT}/org1/crypto-config-ca/peerOrganizations/org1.example.com/users/Admin@org1.example.com/msp"
  export CORE_PEER_ADDRESS=localhost:17051
}

setOrg2() {
  export CORE_PEER_LOCALMSPID="Org2MSP"
  export CORE_PEER_TLS_ROOTCERT_FILE=$PEER0_ORG2_CA
  export CORE_PEER_MSPCONFIGPATH="${FABRIC_ROOT}/org2/crypto-config-ca/peerOrganizations/org2.example.com/users/Admin@org2.example.com/msp"
  export CORE_PEER_ADDRESS=localhost:19051
}

# ----- step 1: vendor Go deps -----
echo "[1/5] Vendoring Go dependencies for ${CC_NAME}..."
pushd "${CC_SRC_PATH}" > /dev/null
GO111MODULE=on go mod vendor
popd > /dev/null

# ----- step 2: package -----
echo "[2/5] Packaging ${CC_NAME} v${CC_VERSION}..."
rm -f "${CC_SRC_PATH}/${CC_NAME}.tar.gz"
peer lifecycle chaincode package "${CC_SRC_PATH}/${CC_NAME}.tar.gz" \
  --path "${CC_SRC_PATH}" \
  --lang "${CC_RUNTIME_LANGUAGE}" \
  --label "${CC_NAME}_${CC_VERSION}"

# ----- step 3: install on org1 + org2 -----
echo "[3/5] Installing ${CC_NAME} on Org1 peer0..."
setOrg1
peer lifecycle chaincode install "${CC_SRC_PATH}/${CC_NAME}.tar.gz"

echo "[3/5] Installing ${CC_NAME} on Org2 peer0..."
setOrg2
peer lifecycle chaincode install "${CC_SRC_PATH}/${CC_NAME}.tar.gz"

# ----- step 4: query package ID + approve for each org -----
setOrg1
peer lifecycle chaincode queryinstalled >& install_log.txt
PACKAGE_ID=$(sed -n "/${CC_NAME}_${CC_VERSION}/{s/^Package ID: //; s/, Label:.*$//; p;}" install_log.txt)
echo "Package ID: ${PACKAGE_ID}"

echo "[4/5] Approving ${CC_NAME} for Org1..."
peer lifecycle chaincode approveformyorg \
  -o localhost:17050 --ordererTLSHostnameOverride orderer.example.com \
  --tls --cafile "$ORDERER_CA" \
  --channelID "$CHANNEL_NAME" \
  --name "${CC_NAME}" --version "${CC_VERSION}" \
  --package-id "${PACKAGE_ID}" \
  --sequence "${CC_SEQUENCE}"

echo "[4/5] Approving ${CC_NAME} for Org2..."
setOrg2
peer lifecycle chaincode approveformyorg \
  -o localhost:17050 --ordererTLSHostnameOverride orderer.example.com \
  --tls --cafile "$ORDERER_CA" \
  --channelID "$CHANNEL_NAME" \
  --name "${CC_NAME}" --version "${CC_VERSION}" \
  --package-id "${PACKAGE_ID}" \
  --sequence "${CC_SEQUENCE}"

# ----- step 5: commit to channel -----
echo "[5/5] Committing ${CC_NAME} to channel ${CHANNEL_NAME}..."
setOrg1
peer lifecycle chaincode commit \
  -o localhost:17050 --ordererTLSHostnameOverride orderer.example.com \
  --tls --cafile "$ORDERER_CA" \
  --channelID "$CHANNEL_NAME" \
  --name "${CC_NAME}" --version "${CC_VERSION}" \
  --sequence "${CC_SEQUENCE}" \
  --peerAddresses localhost:17051 --tlsRootCertFiles "$PEER0_ORG1_CA" \
  --peerAddresses localhost:19051 --tlsRootCertFiles "$PEER0_ORG2_CA"

echo ""
echo "=== ${CC_NAME} deployed successfully ==="
