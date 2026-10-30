#!/usr/bin/env bash
# Enroll Fabric CA identities with the new sub-role attributes
# the updated chaincodes require:
#   - identity_admin / lifecycle_admin / compliance_admin / emergency_admin
#   - authorized_clinician / nurse / researcher / patient
#
# Identities are enrolled into the existing Org1 / Org2 MSPs under
# crypto-config-ca/.../users/<name>@orgN.example.com/msp.
#
# Pattern mirrors the original org1/1_enrollOrg1AdminAndUsers.sh and
# org2/1_enrollAdminAndMSP.sh — CA admin is assumed already enrolled at
# setup time; this script only registers + enrolls NEW identities with
# the sub-role attributes.

set -e

FABRIC_ROOT="${PWD}/../.."
export PATH="${FABRIC_ROOT}/bin:${PATH}"

# Helper: register + enroll one identity with a given role attribute.
#   $1 = enrollment ID (e.g. "identity_admin1")
#   $2 = role attribute (e.g. "identity_admin")
#   $3 = org number (1 or 2)
enrollIdentity() {
  local id="$1"
  local role="$2"
  local org="$3"

  local org_dir="${FABRIC_ROOT}/org${org}"
  local ca_name="ca.org${org}.example.com"
  # The running ca.org{1,2}.example.com containers are bind-mounted from
  # the OLD, unrelated Calliper_test_version_11 project's fabric-ca
  # directory (confirmed via `docker inspect`), not this project's own —
  # a pre-existing infrastructure quirk from before this project was
  # forked, not something introduced here. The old project's peers/
  # orderers/couchdb were confirmed unused and stopped earlier, but its
  # two CA containers are the actual, real CA servers still serving BOTH
  # projects' enrollment needs, so their TLS cert must be read from
  # their real source path, not this project's (nonexistent) copy.
  local tls_cert="/home/shahrin/Calliper_test_version_11/Hyperledger-Fabric/org${org}/fabric-ca/org${org}/tls-cert.pem"
  # Same root cause as the TLS-cert path above: these ARE the old
  # project's CA containers (docker inspect confirmed), so they're
  # exposed on the old project's port scheme (7054/8054), not this
  # project's usual 1x054 convention — confirmed directly via
  # `docker ps`, not assumed.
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
  # Same old-project port scheme as ca_url above (7054/8054, not 1x054).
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

  # Copy NodeOU config so this identity is recognised in the org MSP
  if [ -f "${FABRIC_CA_CLIENT_HOME}msp/config.yaml" ]; then
    cp "${FABRIC_CA_CLIENT_HOME}msp/config.yaml" "${msp_path}/config.yaml" 2>/dev/null || true
  fi
}

echo "=== Enrolling admin sub-roles ==="
enrollIdentity "identity_admin1"    "identity_admin"   1
enrollIdentity "lifecycle_admin1"   "lifecycle_admin"  1
enrollIdentity "compliance_admin1"  "compliance_admin" 2
enrollIdentity "emergency_admin1"   "emergency_admin"  2

echo ""
echo "=== Enrolling clinicians (authorized_clinician role) ==="
enrollIdentity "dr_smith"   "authorized_clinician" 1
enrollIdentity "dr_jones"   "authorized_clinician" 1
enrollIdentity "dr_patel"   "authorized_clinician" 2

echo ""
echo "=== Enrolling other healthcare roles ==="
enrollIdentity "nurse_brown"      "nurse"      1
enrollIdentity "researcher_uni1"  "researcher" 2

echo ""
echo "=== Enrolling patients ==="
enrollIdentity "patient_alice"  "patient" 1
enrollIdentity "patient_bob"    "patient" 1
enrollIdentity "patient_carol"  "patient" 1
enrollIdentity "patient_dan"    "patient" 1
enrollIdentity "patient_eve"    "patient" 1

echo ""
echo "=== Enrolling Scenario4 specialist referral identity ==="
# dr_reyes — the specialist cardiologist in Scenario4 (Emergency -
# Unconscious, Second Cardiac Arrest, Specialist Referral). Enrolled as
# a real Fabric CA/MSP identity (required to sign RequestAccess calls
# at all) but deliberately NEVER registered via
# registration.RegisterParticipant — staying unregistered is the whole
# point of this scenario: data_access.RequestAccess's pre-flight
# registration.IsParticipantActive check must return false for this
# identity, forcing the referenceID/clinical-endorsement path rather
# than the ordinary registered-participant path. See
# updated_calliper_benchmarks/benchmark_scenarios/Scenario4/.
enrollIdentity "dr_reyes" "authorized_clinician" 1

echo ""
echo "=== Enrolling account_recovery system identity ==="
# recovery_portal_service — the backend service identity that submits
# recovery-workflow transactions on a locked-out stakeholder's behalf
# (SubmitRecoveryRequest, RecordNotificationSent, ConfirmStakeholderRecovery,
# RecordPasswordResetCompleted). Deliberately not a clinical or admin
# role, so it can never satisfy account_recovery's requiredApproverPair
# or be mistaken for an approver. See
# update_chaincodes/account_recovery/account_recovery_chaincode.go.
enrollIdentity "recovery_portal_service" "recovery_portal_service" 1

echo ""
echo "=== Enrolling consent-authority system identity ==="
# consent_authority1 — provisioning_authority's dedicated identity for
# relaying patient-initiated CreateConsent calls (see
# latest_updated_chaincodes/provisioning_authority/src/consentIntent.ts).
# Deliberately its own role, not recovery_portal_service or
# identity_admin — narrowest possible privilege, and its InvokerRole on
# every ConsentAudit row makes clear a dedicated process acted, not the
# BFF or a general admin identity. See
# latest_updated_chaincodes/chaincodes/consent/consent_chaincode.go's
# RoleConsentAuthorityService const.
enrollIdentity "consent_authority1" "consent_authority_service" 1

echo ""
echo "=== All identities enrolled ==="
echo "MSPs under org1/crypto-config-ca/.../users/ and org2/.../users/"
