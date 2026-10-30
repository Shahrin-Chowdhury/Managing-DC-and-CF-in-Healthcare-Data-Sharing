#!/usr/bin/env bash
# Enrolls ONE new patient identity approved through online registration
# (Phase 3b) — same CA registration + enrollment mechanism as
# enroll-identities.sh (enrollIdentity function duplicated here rather
# than sourced, since the original defines it inline and then calls it
# immediately for its own fixed roster; this script needs the function
# alone, called once, for an id chosen at runtime).
#
# Usage: ./enroll-onboarded-patient.sh <stakeholder_id>
#   e.g. ./enroll-onboarded-patient.sh patient_hollins_a3f9e21c
#
# Run this BEFORE scripts/provisionApprovedApplication.ts in the BFF —
# that script checks for this identity's MSP directory on disk and
# refuses to proceed on-chain until it exists.

set -e

if [ -z "$1" ]; then
  echo "Usage: $0 <stakeholder_id>"
  exit 1
fi

FABRIC_ROOT="${PWD}/../.."
export PATH="${FABRIC_ROOT}/bin:${PATH}"

enrollIdentity() {
  local id="$1"
  local role="$2"
  local org="$3"

  local org_dir="${FABRIC_ROOT}/org${org}"
  local ca_name="ca.org${org}.example.com"
  # Same CA containers (bind-mounted from the old Calliper_test_version_11
  # project) as enroll-identities.sh uses — see that script's comment for
  # why the TLS cert path and port scheme (7054/8054) point there.
  local tls_cert="/home/shahrin/Calliper_test_version_11/Hyperledger-Fabric/org${org}/fabric-ca/org${org}/tls-cert.pem"
  local ca_url=""
  if [ "$org" = "1" ]; then ca_url="https://admin:adminpw@localhost:7054"; fi
  if [ "$org" = "2" ]; then ca_url="https://admin:adminpw@localhost:8054"; fi

  export FABRIC_CA_CLIENT_HOME="${org_dir}/crypto-config-ca/peerOrganizations/org${org}.example.com/"
  local msp_path="${FABRIC_CA_CLIENT_HOME}users/${id}@org${org}.example.com/msp"

  echo "  Registering ${id} (role=${role}) on org${org}..."
  fabric-ca-client register \
    --caname "${ca_name}" \
    --tls.certfiles "${tls_cert}" \
    --id.name "${id}" --id.secret "${id}pw" --id.type client \
    --id.attrs "role=${role}:ecert" \
    2>&1 | grep -v "Configuration file location" || true

  echo "  Enrolling ${id}..."
  local enroll_url="https://${id}:${id}pw@localhost:7054"
  if [ "$org" = "2" ]; then enroll_url="https://${id}:${id}pw@localhost:8054"; fi
  mkdir -p "${msp_path}"
  fabric-ca-client enroll \
    -u "${enroll_url}" \
    --caname "${ca_name}" \
    --tls.certfiles "${tls_cert}" \
    --enrollment.attrs "role,hf.EnrollmentID" \
    -M "${msp_path}" \
    2>&1 | grep -v "Configuration file location" || true

  if [ -f "${FABRIC_CA_CLIENT_HOME}msp/config.yaml" ]; then
    cp "${FABRIC_CA_CLIENT_HOME}msp/config.yaml" "${msp_path}/config.yaml" 2>/dev/null || true
  fi
}

echo "=== Enrolling onboarded patient: $1 ==="
enrollIdentity "$1" "patient" 1
echo "=== Done — MSP at org1/crypto-config-ca/.../users/$1@org1.example.com/msp ==="
