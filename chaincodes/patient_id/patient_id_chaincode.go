package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type UserIdentityContract struct {
	contractapi.Contract
}

const (
	RolePatient    = "patient"
	RoleDoctor     = "doctor"
	RoleNurse      = "nurse"
	RoleResearcher = "researcher"

	RoleIdentityAdmin   = "identity_admin"
	RoleLifecycleAdmin  = "lifecycle_admin"
	RoleComplianceAdmin = "compliance_admin"
	RoleEmergencyAdmin  = "emergency_admin"

	RoleAuthorizedClinician = "authorized_clinician"

	RolePortalService = "recovery_portal_service"

	RoleConsentAuthorityService = "consent_authority_service"

	registrationCC = "registration"
	channel        = "mychannel"
)

func invokeBool(
	ctx contractapi.TransactionContextInterface,
	cc string,
	fn string,
	args ...string,
) (bool, error) {
	fullArgs := [][]byte{[]byte(fn)}
	for _, a := range args {
		fullArgs = append(fullArgs, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, fullArgs, channel)
	if resp.Status != 200 {
		return false, fmt.Errorf("%s", string(resp.Message))
	}
	return strings.EqualFold(strings.Trim(string(resp.Payload), "\" "), "true"), nil
}

func invokeString(
	ctx contractapi.TransactionContextInterface,
	cc string,
	fn string,
	args ...string,
) (string, error) {
	fullArgs := [][]byte{[]byte(fn)}
	for _, a := range args {
		fullArgs = append(fullArgs, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, fullArgs, channel)
	if resp.Status != 200 {
		return "", fmt.Errorf("%s", string(resp.Message))
	}
	return string(resp.Payload), nil
}

func stripJSONString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func resolveOnBehalfOfAnyRole(
	ctx contractapi.TransactionContextInterface,
	callerRole string,
	onBehalfOfEnrollmentID string,
	allowedRoles ...string,
) (string, error) {
	if callerRole != RolePortalService {
		return getEnrollmentID(ctx)
	}
	onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
	if onBehalfOfEnrollmentID == "" {
		return "", fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
	}
	claimedRole, err := invokeString(ctx, registrationCC, "GetParticipantRolePublic", onBehalfOfEnrollmentID)
	if err != nil {
		return "", fmt.Errorf("could not verify onBehalfOf role: %v", err)
	}
	actual := normalize(stripJSONString(claimedRole))
	for _, r := range allowedRoles {
		if actual == r {
			return onBehalfOfEnrollmentID, nil
		}
	}
	return "", fmt.Errorf("onBehalfOf party does not hold a permitted role")
}

func isAdminRole(role string) bool {
	r := normalize(role)
	return r == RoleIdentityAdmin ||
		r == RoleLifecycleAdmin ||
		r == RoleComplianceAdmin ||
		r == RoleEmergencyAdmin
}

type Patient struct {
	InternalID string `json:"internalId"`
	ExternalID string `json:"externalId"`

	OwnerEnrollmentID string `json:"ownerEnrollmentId"`
	OwnerMSP          string `json:"ownerMsp"`
	OwnerCertHash     string `json:"ownerCertHash"`

	DataHash string `json:"dataHash"`
	SSNHash  string `json:"ssnHash"`

	Status string `json:"status"`

	ConsentEnabled   bool `json:"consentEnabled"`
	EmergencyEnabled bool `json:"emergencyEnabled"`

	PatientClass string `json:"patientClass"`

	DateOfBirth int64 `json:"dateOfBirth"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	RevokedAt int64 `json:"revokedAt"`
	Version   int64 `json:"version"`

	Provisional                bool   `json:"provisional"`
	IntakeReason               string `json:"intakeReason"`
	IntakeLocation             string `json:"intakeLocation"`
	IntakeTime                 int64  `json:"intakeTime"`
	ReconciledTo               string `json:"reconciledTo"`
	ReconciledAt               int64  `json:"reconciledAt"`
	ReconciledBy               string `json:"reconciledBy"`
	ReconciliationEvidenceHash string `json:"reconciliationEvidenceHash"`

	LinkedProvisionalRecords []string `json:"linkedProvisionalRecords"`

	PatientDID          string `json:"patientDID"`
	PatientDIDPublicKey string `json:"patientDIDPublicKey"`
	DIDBindingAt        int64  `json:"didBindingAt"`
	DIDBindingEvidence  string `json:"didBindingEvidence"`

	PatientConsentDID          string `json:"patientConsentDID"`
	PatientConsentDIDPublicKey string `json:"patientConsentDIDPublicKey"`
	ConsentDIDBindingAt        int64  `json:"consentDIDBindingAt"`
	ConsentDIDBindingEvidence  string `json:"consentDIDBindingEvidence"`
}

type PatientAudit struct {
	EventID   string `json:"eventId"`
	PatientID string `json:"patientId"`
	Action    string `json:"action"`

	InvokerEnrollmentID string `json:"invokerEnrollmentId"`
	InvokerMSP          string `json:"invokerMsp"`
	InvokerRole         string `json:"invokerRole"`
	InvokerCertHash     string `json:"invokerCertHash"`

	Timestamp int64  `json:"timestamp"`
	Details   string `json:"details"`
	TxID      string `json:"txId"`
	Version   int64  `json:"version"`
}

type PatientPublicView struct {
	InternalID string `json:"internalId"`
	ExternalID string `json:"externalId"`
	Status     string `json:"status"`

	ConsentEnabled   bool `json:"consentEnabled"`
	EmergencyEnabled bool `json:"emergencyEnabled"`

	PatientClass string `json:"patientClass"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	RevokedAt int64 `json:"revokedAt"`
	Version   int64 `json:"version"`
}

type PatientDIDView struct {
	InternalID          string `json:"internalId"`
	PatientDID          string `json:"patientDID"`
	PatientDIDPublicKey string `json:"patientDIDPublicKey"`
	DIDBindingAt        int64  `json:"didBindingAt"`
}

type PatientConsentDIDView struct {
	InternalID                 string `json:"internalId"`
	PatientConsentDID          string `json:"patientConsentDID"`
	PatientConsentDIDPublicKey string `json:"patientConsentDIDPublicKey"`
	ConsentDIDBindingAt        int64  `json:"consentDIDBindingAt"`
}

type GuardianAttestation struct {
	AttestationID string `json:"attestationID"`
	PatientID     string `json:"patientID"`
	GuardianID    string `json:"guardianID"`

	GuardianType string `json:"guardianType"`

	EvidenceType string `json:"evidenceType"`
	EvidenceHash string `json:"evidenceHash"`

	CoAttesterID   string `json:"coAttesterID"`
	CoAttesterRole string `json:"coAttesterRole"`

	Scope []string `json:"scope"`

	TriggerCondition string `json:"triggerCondition"`

	ValidFrom  int64 `json:"validFrom"`
	ValidUntil int64 `json:"validUntil"`

	Status string `json:"status"`

	CreatedBy string `json:"createdBy"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	RevokedAt int64  `json:"revokedAt"`
	Version   int64  `json:"version"`
}

type CapacityAssessment struct {
	AssessmentID string `json:"assessmentID"`
	PatientID    string `json:"patientID"`

	AssessedBy     string `json:"assessedBy"`
	AssessedByCert string `json:"assessedByCert"`

	Domain   string `json:"domain"`
	Decision string `json:"decision"`

	EvidenceHash string `json:"evidenceHash"`
	Notes        string `json:"notes"`

	ValidFrom     int64 `json:"validFrom"`
	ValidUntil    int64 `json:"validUntil"`
	NextReviewDue int64 `json:"nextReviewDue"`

	CreatedAt int64 `json:"createdAt"`
	Version   int64 `json:"version"`
}

type PendingAction struct {
	ActionID        string     `json:"actionID"`
	Action          string     `json:"action"`
	ParamsJSON      string     `json:"paramsJSON"`
	RequestedBy     string     `json:"requestedBy"`
	RequestedByRole string     `json:"requestedByRole"`
	RequestedAt     int64      `json:"requestedAt"`
	Reason          string     `json:"reason"`
	Approvals       []Approval `json:"approvals"`
	Status          string     `json:"status"`
	ExpiresAt       int64      `json:"expiresAt"`
}

type Approval struct {
	ApproverEnrollmentID string `json:"approverEnrollmentID"`
	ApproverRole         string `json:"approverRole"`
	Decision             string `json:"decision"`
	Timestamp            int64  `json:"timestamp"`
	CertHash             string `json:"certHash"`
	Reason               string `json:"reason"`
}

const (
	StatusActive      = "ACTIVE"
	StatusSuspended   = "SUSPENDED"
	StatusDeactivated = "DEACTIVATED"
	StatusRevoked     = "REVOKED"
	StatusLegalHold   = "LEGAL_HOLD"
	StatusReconciled  = "RECONCILED"

	PatientClassAdultCompetent   = "adult_competent"
	PatientClassMinor            = "minor"
	PatientClassIncapacitated    = "incapacitated"
	PatientClassUnconscious      = "unconscious"
	PatientClassUnknownEmergency = "unknown_emergency"

	GuardianTypeParent                  = "parent"
	GuardianTypeLegalGuardian           = "legal_guardian"
	GuardianTypeConservator             = "conservator"
	GuardianTypeMedicalProxy            = "medical_proxy"
	GuardianTypeNominatedRepresentative = "nominated_representative"
	GuardianTypeCaregiver               = "caregiver"

	GuardianTypeEmergencyContact = "emergency_contact"

	GuardianScopeReadRecord         = "read_record"
	GuardianScopeManageConsent      = "manage_consent"
	GuardianScopeManageDemographics = "manage_demographics"
	GuardianScopeEmergencyDecision  = "emergency_decision"
	GuardianScopeManageGovernance   = "manage_governance"

	GuardianStatusActive  = "ACTIVE"
	GuardianStatusRevoked = "REVOKED"
	GuardianStatusExpired = "EXPIRED"

	TriggerAlways       = "always"
	TriggerCapacityLoss = "capacity_loss"
	TriggerUnconscious  = "unconscious"
	TriggerCourtOrder   = "court_order"
	TriggerMatureMinor  = "mature_minor"

	CapacityHasCapacity   = "HAS_CAPACITY"
	CapacityLacksCapacity = "LACKS_CAPACITY"
	CapacityFluctuating   = "FLUCTUATING"

	CapacityDomainMedical     = "medical"
	CapacityDomainFinancial   = "financial"
	CapacityDomainDailyLiving = "daily_living"

	AuditCreate                = "CREATE"
	AuditUpdateHashes          = "UPDATE_HASHES"
	AuditUpdateFlags           = "UPDATE_FLAGS"
	AuditBackfillOwnerMSP      = "BACKFILL_OWNER_MSP"
	AuditRequestDeactivation   = "REQUEST_DEACTIVATION"
	AuditDeactivate            = "DEACTIVATE"
	AuditSuspend               = "SUSPEND"
	AuditLegalHold             = "LEGAL_HOLD"
	AuditLegalHoldReleased     = "LEGAL_HOLD_RELEASED"
	AuditRevoke                = "REVOKE"
	AuditReactivate            = "REACTIVATE"
	AuditAppointGuardian       = "APPOINT_GUARDIAN"
	AuditRevokeGuardian        = "REVOKE_GUARDIAN"
	AuditAssessCapacity        = "ASSESS_CAPACITY"
	AuditReadByAdmin           = "READ_BY_ADMIN"
	AuditPatientCapacityAssert = "PATIENT_CAPACITY_ASSERTION"
	AuditProvisionalRegister   = "PROVISIONAL_REGISTER"
	AuditReconcileProvisional  = "RECONCILE_PROVISIONAL"
	AuditDIDBind               = "DID_BIND"
	AuditDIDRotate             = "DID_ROTATE"
	AuditConsentDIDBind        = "CONSENT_DID_BIND"
	AuditConsentDIDRotate      = "CONSENT_DID_ROTATE"

	ActionRevokePatient = "REVOKE_PATIENT"
	ActionLegalHold     = "PUT_ON_LEGAL_HOLD"

	ActionReleaseLegalHold = "RELEASE_FROM_LEGAL_HOLD"

	PendingActionPending  = "PENDING"
	PendingActionExecuted = "EXECUTED"
	PendingActionRejected = "REJECTED"
	PendingActionExpired  = "EXPIRED"

	ApprovalApprove = "APPROVE"
	ApprovalReject  = "REJECT"

	pendingActionTTLSeconds int64 = 86400
	requiredApprovals       int   = 2

	yearsToSeconds int64 = 31556952

	EvidenceCourtOrderHealthcare = "court_order_healthcare"

	counterPrefix        = "PATIENT_COUNTER"
	counterShards        = 100
	counterPerShardLimit = 9999
)

func clean(s string) string {
	return strings.TrimSpace(s)
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func normalizeUpper(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func txUnix(ctx contractapi.TransactionContextInterface) (int64, error) {
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return 0, err
	}
	return ts.Seconds, nil
}

func txYear(ctx contractapi.TransactionContextInterface) (int, error) {
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return 0, err
	}
	return time.Unix(ts.Seconds, 0).UTC().Year(), nil
}

func patientKey(id string) string {
	return "PATIENT_" + clean(id)
}

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

func base58btcEncode(input []byte) string {
	if len(input) == 0 {
		return ""
	}

	digits := []byte{0}
	for _, b := range input {
		carry := int(b)
		for i := 0; i < len(digits); i++ {
			carry += int(digits[i]) << 8
			digits[i] = byte(carry % 58)
			carry /= 58
		}
		for carry > 0 {
			digits = append(digits, byte(carry%58))
			carry /= 58
		}
	}

	out := make([]byte, 0, len(digits)+1)
	for _, b := range input {
		if b != 0 {
			break
		}
		out = append(out, base58Alphabet[0])
	}
	for i := len(digits) - 1; i >= 0; i-- {
		out = append(out, base58Alphabet[digits[i]])
	}
	return string(out)
}

func didKeyForEd25519(pubKey []byte) string {
	return "did:key:z" + base58btcEncode(append([]byte{0xed, 0x01}, pubKey...))
}

func externalIndexKey(ctx contractapi.TransactionContextInterface, externalID string) (string, error) {
	return ctx.GetStub().CreateCompositeKey("external", []string{clean(externalID)})
}

func ssnIndexKey(ctx contractapi.TransactionContextInterface, ssnHash string) (string, error) {
	return ctx.GetStub().CreateCompositeKey("ssn", []string{clean(ssnHash)})
}

func didIndexKey(ctx contractapi.TransactionContextInterface, did string) (string, error) {
	return ctx.GetStub().CreateCompositeKey("did", []string{clean(did)})
}

func consentDidIndexKey(ctx contractapi.TransactionContextInterface, did string) (string, error) {
	return ctx.GetStub().CreateCompositeKey("consentDid", []string{clean(did)})
}

func auditKey(ctx contractapi.TransactionContextInterface, patientID, txID, action string) (string, error) {
	return ctx.GetStub().CreateCompositeKey(
		"patientAudit",
		[]string{clean(patientID), clean(txID), clean(action)},
	)
}

func guardianKey(patientID, attestationID string) string {
	return "GUARDIAN_" + normalize(patientID) + "_" + clean(attestationID)
}

func capacityKey(patientID, assessmentID string) string {
	return "CAPACITY_" + normalize(patientID) + "_" + clean(assessmentID)
}

func pendingActionKey(actionID string) string {
	return "PENDING_" + clean(actionID)
}

func shardForInternalID(internalID string) int {
	sum := sha256.Sum256([]byte(clean(internalID)))
	return int(sum[0]) % counterShards
}

func counterKeyForShard(year int, shard int) string {
	return fmt.Sprintf("%s_%d_%02d", counterPrefix, year, shard)
}

func getEnrollmentID(ctx contractapi.TransactionContextInterface) (string, error) {
	enrollmentID, found, err := ctx.GetClientIdentity().GetAttributeValue("hf.EnrollmentID")
	if err != nil {
		return "", fmt.Errorf("failed to read hf.EnrollmentID: %v", err)
	}
	if !found || clean(enrollmentID) == "" {
		return "", fmt.Errorf("hf.EnrollmentID not found")
	}
	return normalize(enrollmentID), nil
}

func getMSP(ctx contractapi.TransactionContextInterface) (string, error) {
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", fmt.Errorf("failed to get MSP: %v", err)
	}
	return clean(msp), nil
}

func getRole(ctx contractapi.TransactionContextInterface) (string, error) {
	role, found, err := ctx.GetClientIdentity().GetAttributeValue("role")
	if err != nil {
		return "", fmt.Errorf("failed to read role attribute: %v", err)
	}
	if !found || clean(role) == "" {
		return "", fmt.Errorf("role attribute not found")
	}
	r := normalize(role)
	if r == "admin" {
		return "", fmt.Errorf("legacy 'admin' role no longer accepted; use identity_admin / lifecycle_admin / compliance_admin / emergency_admin")
	}
	return r, nil
}

func requireOneOf(ctx contractapi.TransactionContextInterface, allowed ...string) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	for _, a := range allowed {
		if role == normalize(a) {
			return nil
		}
	}
	return fmt.Errorf("unauthorized role: %s", role)
}

func getCreatorHash(ctx contractapi.TransactionContextInterface) (string, error) {
	creatorBytes, err := ctx.GetStub().GetCreator()
	if err != nil {
		return "", fmt.Errorf("failed to get creator bytes: %v", err)
	}
	sum := sha256.Sum256(creatorBytes)
	return hex.EncodeToString(sum[:]), nil
}

func toPublicView(p *Patient) *PatientPublicView {
	return &PatientPublicView{
		InternalID:       p.InternalID,
		ExternalID:       p.ExternalID,
		Status:           p.Status,
		ConsentEnabled:   p.ConsentEnabled,
		EmergencyEnabled: p.EmergencyEnabled,
		PatientClass:     p.PatientClass,
		CreatedAt:        p.CreatedAt,
		UpdatedAt:        p.UpdatedAt,
		RevokedAt:        p.RevokedAt,
		Version:          p.Version,
	}
}

func (c *UserIdentityContract) getPatient(ctx contractapi.TransactionContextInterface, internalID string) (*Patient, error) {
	internalID = clean(internalID)
	if internalID == "" {
		return nil, fmt.Errorf("internalID is required")
	}

	b, err := ctx.GetStub().GetState(patientKey(internalID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("patient not found")
	}

	var p Patient
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}

	if p.LinkedProvisionalRecords == nil {
		p.LinkedProvisionalRecords = []string{}
	}
	return &p, nil
}

func (c *UserIdentityContract) savePatient(ctx contractapi.TransactionContextInterface, p *Patient) error {
	if p.LinkedProvisionalRecords == nil {
		p.LinkedProvisionalRecords = []string{}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(patientKey(p.InternalID), b)
}

func (c *UserIdentityContract) writeAudit(ctx contractapi.TransactionContextInterface, patientID string, action string, details string, version int64) error {
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	msp, err := getMSP(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	certHash, err := getCreatorHash(ctx)
	if err != nil {
		return err
	}

	txID := ctx.GetStub().GetTxID()
	k, err := auditKey(ctx, patientID, txID, action)
	if err != nil {
		return err
	}

	existing, err := ctx.GetStub().GetState(k)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("audit collision: key already exists")
	}

	audit := PatientAudit{
		EventID:             txID + ":" + action,
		PatientID:           patientID,
		Action:              action,
		InvokerEnrollmentID: enrollmentID,
		InvokerMSP:          msp,
		InvokerRole:         role,
		InvokerCertHash:     certHash,
		Timestamp:           now,
		Details:             clean(details),
		TxID:                txID,
		Version:             version,
	}
	b, err := json.Marshal(audit)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(k, b)
}

func (c *UserIdentityContract) isOwnerInternal(ctx contractapi.TransactionContextInterface, p *Patient) (bool, error) {
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return false, err
	}
	if enrollmentID != normalize(p.OwnerEnrollmentID) {
		return false, nil
	}

	if clean(p.OwnerMSP) == "" {
		return false, nil
	}
	msp, err := getMSP(ctx)
	if err != nil {
		return false, err
	}
	if msp != p.OwnerMSP {
		return false, nil
	}
	return true, nil
}

func (c *UserIdentityContract) isActiveGuardian(
	ctx contractapi.TransactionContextInterface,
	patientID, requiredScope string,
) (bool, error) {
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return false, err
	}
	return c.isActiveGuardianFor(ctx, patientID, requiredScope, enrollmentID)
}

func (c *UserIdentityContract) isActiveGuardianFor(
	ctx contractapi.TransactionContextInterface,
	patientID, requiredScope, enrollmentID string,
) (bool, error) {
	enrollmentID = normalize(enrollmentID)
	now, err := txUnix(ctx)
	if err != nil {
		return false, err
	}

	iter, err := ctx.GetStub().GetStateByRange(
		"GUARDIAN_"+normalize(patientID)+"_",
		"GUARDIAN_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return false, err
	}
	defer iter.Close()

	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return false, err
		}
		var g GuardianAttestation
		if err := json.Unmarshal(res.Value, &g); err != nil {
			continue
		}

		if normalize(g.PatientID) != normalize(patientID) {
			continue
		}
		if normalize(g.GuardianID) != enrollmentID {
			continue
		}
		if g.Status != GuardianStatusActive {
			continue
		}
		if g.ValidUntil > 0 && g.ValidUntil <= now {
			continue
		}

		triggered, err := c.isTriggerConditionSatisfied(ctx, patientID, g.TriggerCondition)
		if err != nil {
			return false, err
		}
		if !triggered {
			continue
		}
		if requiredScope == "" {
			return true, nil
		}
		for _, s := range g.Scope {
			if normalize(s) == normalize(requiredScope) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (c *UserIdentityContract) IsActiveGuardianOf(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	guardianEnrollmentID string,
	requiredScope string,
) (bool, error) {
	if err := requireOneOf(ctx, RolePortalService, RoleConsentAuthorityService); err != nil {
		return false, err
	}
	return c.isActiveGuardianFor(ctx, patientID, requiredScope, guardianEnrollmentID)
}

func (c *UserIdentityContract) isTriggerConditionSatisfied(
	ctx contractapi.TransactionContextInterface,
	patientID, trigger string,
) (bool, error) {
	t := normalize(trigger)
	if t == "" || t == TriggerAlways || t == TriggerCourtOrder || t == TriggerMatureMinor {
		return true, nil
	}
	if t == TriggerCapacityLoss {
		decision, err := c.getCurrentCapacityInternal(ctx, patientID, CapacityDomainMedical)
		if err != nil {
			return false, nil
		}
		return decision == CapacityLacksCapacity || decision == CapacityFluctuating, nil
	}
	if t == TriggerUnconscious {
		p, err := c.getPatient(ctx, patientID)
		if err != nil {
			return false, nil
		}
		pc := normalize(p.PatientClass)
		if pc == PatientClassUnconscious || pc == PatientClassIncapacitated {
			return true, nil
		}
		return false, nil
	}
	return false, nil
}

func (c *UserIdentityContract) getCurrentCapacityInternal(
	ctx contractapi.TransactionContextInterface,
	patientID, domain string,
) (string, error) {
	domain = normalize(domain)
	now, err := txUnix(ctx)
	if err != nil {
		return "", err
	}
	iter, err := ctx.GetStub().GetStateByRange(
		"CAPACITY_"+normalize(patientID)+"_",
		"CAPACITY_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return "", err
	}
	defer iter.Close()

	var newest *CapacityAssessment
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return "", err
		}
		var a CapacityAssessment
		if err := json.Unmarshal(res.Value, &a); err != nil {
			continue
		}

		if normalize(a.PatientID) != normalize(patientID) {
			continue
		}
		if a.Domain != domain {
			continue
		}
		if a.ValidUntil > 0 && a.ValidUntil <= now {
			continue
		}
		if newest == nil || a.CreatedAt > newest.CreatedAt {
			newest = &a
		}
	}
	if newest == nil {
		return CapacityHasCapacity, nil
	}
	return newest.Decision, nil
}

func (c *UserIdentityContract) canReadFullPatient(ctx contractapi.TransactionContextInterface, p *Patient) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RoleIdentityAdmin || role == RoleComplianceAdmin {
		return nil
	}
	if role == RolePatient {
		ok, err := c.isOwnerInternal(ctx, p)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		isGuardian, err := c.isActiveGuardian(ctx, p.InternalID, GuardianScopeReadRecord)
		if err != nil {
			return err
		}
		if isGuardian {
			return nil
		}
	}
	return fmt.Errorf("not authorized to read full patient record")
}

func (c *UserIdentityContract) canReadAudit(ctx contractapi.TransactionContextInterface, p *Patient) error {
	return c.canReadFullPatient(ctx, p)
}

func (c *UserIdentityContract) canReadFullPatientOrPortalService(ctx contractapi.TransactionContextInterface, p *Patient) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RolePortalService {
		return nil
	}
	return c.canReadFullPatient(ctx, p)
}

func (c *UserIdentityContract) generateExternalID(ctx contractapi.TransactionContextInterface, internalID string) (string, error) {
	year, err := txYear(ctx)
	if err != nil {
		return "", err
	}
	shard := shardForInternalID(internalID)
	key := counterKeyForShard(year, shard)

	counterBytes, err := ctx.GetStub().GetState(key)
	if err != nil {
		return "", err
	}

	var localCounter int
	if counterBytes == nil {
		localCounter = 1
	} else {
		localCounter, err = strconv.Atoi(string(counterBytes))
		if err != nil {
			return "", fmt.Errorf("invalid counter state")
		}
		localCounter++
	}

	if localCounter > counterPerShardLimit {
		return "", fmt.Errorf("counter exhausted")
	}

	if err := ctx.GetStub().PutState(key, []byte(strconv.Itoa(localCounter))); err != nil {
		return "", err
	}

	suffix := (shard * 10000) + localCounter
	return fmt.Sprintf("P%d-%06d", year, suffix), nil
}

func (c *UserIdentityContract) RegisterPatient(ctx contractapi.TransactionContextInterface, dataHash string, ssnHash string) (string, error) {
	if err := requireOneOf(ctx, RolePatient); err != nil {
		return "", err
	}

	dataHash = clean(dataHash)
	ssnHash = clean(ssnHash)

	if dataHash == "" || ssnHash == "" {
		return "", fmt.Errorf("dataHash and ssnHash are required")
	}

	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return "", err
	}
	msp, err := getMSP(ctx)
	if err != nil {
		return "", err
	}
	certHash, err := getCreatorHash(ctx)
	if err != nil {
		return "", err
	}

	internalID := enrollmentID
	existing, err := ctx.GetStub().GetState(patientKey(internalID))
	if err != nil {
		return "", err
	}
	if existing != nil {
		return "", fmt.Errorf("patient already exists")
	}

	ssnKey, err := ssnIndexKey(ctx, ssnHash)
	if err != nil {
		return "", err
	}
	existingSSN, err := ctx.GetStub().GetState(ssnKey)
	if err != nil {
		return "", err
	}
	if existingSSN != nil {
		return "", fmt.Errorf("ssn already used")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return "", err
	}
	externalID, err := c.generateExternalID(ctx, internalID)
	if err != nil {
		return "", err
	}

	p := Patient{
		InternalID:        internalID,
		ExternalID:        externalID,
		OwnerEnrollmentID: enrollmentID,
		OwnerMSP:          msp,
		OwnerCertHash:     certHash,
		DataHash:          dataHash,
		SSNHash:           ssnHash,
		Status:            StatusActive,
		ConsentEnabled:    true,
		EmergencyEnabled:  true,
		PatientClass:      PatientClassAdultCompetent,
		CreatedAt:         now,
		UpdatedAt:         now,
		RevokedAt:         0,
		Version:           1,
	}

	if err := c.savePatient(ctx, &p); err != nil {
		return "", err
	}
	if err := ctx.GetStub().PutState(ssnKey, []byte(internalID)); err != nil {
		return "", err
	}
	extKey, err := externalIndexKey(ctx, externalID)
	if err != nil {
		return "", err
	}

	existingExt, err := ctx.GetStub().GetState(extKey)
	if err != nil {
		return "", err
	}
	if existingExt != nil {
		return "", fmt.Errorf("externalID already used")
	}
	if err := ctx.GetStub().PutState(extKey, []byte(internalID)); err != nil {
		return "", err
	}

	if err := c.writeAudit(ctx, internalID, AuditCreate, "Patient self-registered", p.Version); err != nil {
		return "", err
	}

	eventBytes, _ := json.Marshal(toPublicView(&p))
	_ = ctx.GetStub().SetEvent("PatientRegistered", eventBytes)
	return externalID, nil
}

func (c *UserIdentityContract) RegisterPatientByAdmin(
	ctx contractapi.TransactionContextInterface,
	patientEnrollmentID string,
	externalID string,
	dataHash string,
	ssnHash string,
	patientClass string,
	dateOfBirth int64,
) (string, error) {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return "", err
	}

	patientEnrollmentID = normalize(patientEnrollmentID)
	externalID = clean(externalID)
	dataHash = clean(dataHash)
	ssnHash = clean(ssnHash)
	patientClass = normalize(patientClass)

	if patientEnrollmentID == "" || externalID == "" || dataHash == "" || ssnHash == "" || patientClass == "" {
		return "", fmt.Errorf("patientEnrollmentID, externalID, dataHash, ssnHash and patientClass are required")
	}
	if patientClass != PatientClassAdultCompetent &&
		patientClass != PatientClassMinor &&
		patientClass != PatientClassIncapacitated &&
		patientClass != PatientClassUnconscious {
		return "", fmt.Errorf("invalid patient class")
	}
	if patientClass == PatientClassMinor && dateOfBirth <= 0 {
		return "", fmt.Errorf("dateOfBirth required for minor")
	}

	existing, err := ctx.GetStub().GetState(patientKey(patientEnrollmentID))
	if err != nil {
		return "", err
	}
	if existing != nil {
		return "", fmt.Errorf("patient already exists")
	}

	extKey, err := externalIndexKey(ctx, externalID)
	if err != nil {
		return "", err
	}
	existingExt, err := ctx.GetStub().GetState(extKey)
	if err != nil {
		return "", err
	}
	if existingExt != nil {
		return "", fmt.Errorf("externalID already used")
	}

	ssnKey, err := ssnIndexKey(ctx, ssnHash)
	if err != nil {
		return "", err
	}
	existingSSN, err := ctx.GetStub().GetState(ssnKey)
	if err != nil {
		return "", err
	}
	if existingSSN != nil {
		return "", fmt.Errorf("ssn already used")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return "", err
	}

	ownerMSP, err := getMSP(ctx)
	if err != nil {
		return "", err
	}

	p := Patient{
		InternalID:        patientEnrollmentID,
		ExternalID:        externalID,
		OwnerEnrollmentID: patientEnrollmentID,
		OwnerMSP:          ownerMSP,
		OwnerCertHash:     "",
		DataHash:          dataHash,
		SSNHash:           ssnHash,
		Status:            StatusActive,
		ConsentEnabled:    true,
		EmergencyEnabled:  true,
		PatientClass:      patientClass,
		DateOfBirth:       dateOfBirth,
		CreatedAt:         now,
		UpdatedAt:         now,
		RevokedAt:         0,
		Version:           1,
	}

	if err := c.savePatient(ctx, &p); err != nil {
		return "", err
	}
	if err := ctx.GetStub().PutState(ssnKey, []byte(patientEnrollmentID)); err != nil {
		return "", err
	}
	if err := ctx.GetStub().PutState(extKey, []byte(patientEnrollmentID)); err != nil {
		return "", err
	}

	if err := c.writeAudit(ctx, patientEnrollmentID, AuditCreate, "Patient registered by admin class="+patientClass, p.Version); err != nil {
		return "", err
	}

	eventBytes, _ := json.Marshal(toPublicView(&p))
	_ = ctx.GetStub().SetEvent("PatientRegistered", eventBytes)
	return externalID, nil
}

func (c *UserIdentityContract) RegisterProvisionalPatient(
	ctx contractapi.TransactionContextInterface,
	provisionalID string,
	intakeReason string,
	intakeLocation string,
) (string, error) {
	provisionalID = clean(provisionalID)
	intakeReason = clean(intakeReason)
	intakeLocation = clean(intakeLocation)

	if provisionalID == "" || intakeReason == "" || intakeLocation == "" {
		return "", fmt.Errorf("provisionalID, intakeReason and intakeLocation required")
	}

	role, err := getRole(ctx)
	if err != nil {
		return "", err
	}
	if role != RoleIdentityAdmin {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return "", err
		}
		canEmerg, err := invokeBool(ctx, registrationCC, "CanInitiateEmergency", enroll)
		if err != nil {
			return "", fmt.Errorf("emergency-authority check failed: %v", err)
		}

		if role != RoleAuthorizedClinician {
			return "", fmt.Errorf("only identity_admin or an authorized_clinician with CanInitiateEmergency may register a provisional patient (role=%s)", role)
		}
		if !canEmerg {
			return "", fmt.Errorf("only identity_admin or an authorized_clinician with CanInitiateEmergency may register a provisional patient")
		}
	}

	existing, err := ctx.GetStub().GetState(patientKey(provisionalID))
	if err != nil {
		return "", err
	}
	if existing != nil {
		return "", fmt.Errorf("patient ID already in use")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return "", err
	}

	dummyDataHash := "PROVISIONAL_PENDING_IDENT_" + provisionalID
	dummySSNHash := "PROVISIONAL_PENDING_IDENT_" + provisionalID
	dummyExternalID := "PROVISIONAL-" + provisionalID

	extKey, err := externalIndexKey(ctx, dummyExternalID)
	if err != nil {
		return "", err
	}
	if exExt, _ := ctx.GetStub().GetState(extKey); exExt != nil {
		return "", fmt.Errorf("dummy external ID collision (re-call with a different provisionalID)")
	}
	ssnKey, err := ssnIndexKey(ctx, dummySSNHash)
	if err != nil {
		return "", err
	}
	if exSSN, _ := ctx.GetStub().GetState(ssnKey); exSSN != nil {
		return "", fmt.Errorf("dummy SSN collision (re-call with a different provisionalID)")
	}

	enrollerID, _ := getEnrollmentID(ctx)

	ownerMSP, err := getMSP(ctx)
	if err != nil {
		return "", err
	}

	p := Patient{
		InternalID:        provisionalID,
		ExternalID:        dummyExternalID,
		OwnerEnrollmentID: provisionalID,
		OwnerMSP:          ownerMSP,
		OwnerCertHash:     "",
		DataHash:          dummyDataHash,
		SSNHash:           dummySSNHash,
		Status:            StatusActive,
		ConsentEnabled:    false,
		EmergencyEnabled:  true,
		PatientClass:      PatientClassUnknownEmergency,
		DateOfBirth:       0,
		CreatedAt:         now,
		UpdatedAt:         now,
		RevokedAt:         0,
		Version:           1,
		Provisional:       true,
		IntakeReason:      intakeReason,
		IntakeLocation:    intakeLocation,
		IntakeTime:        now,
	}

	if err := c.savePatient(ctx, &p); err != nil {
		return "", err
	}
	if err := ctx.GetStub().PutState(ssnKey, []byte(provisionalID)); err != nil {
		return "", err
	}
	if err := ctx.GetStub().PutState(extKey, []byte(provisionalID)); err != nil {
		return "", err
	}

	if err := c.writeAudit(ctx, provisionalID, AuditProvisionalRegister,
		fmt.Sprintf("Provisional patient registered by %s; reason=%s location=%s", enrollerID, intakeReason, intakeLocation),
		p.Version); err != nil {
		return "", err
	}

	eventBytes, _ := json.Marshal(toPublicView(&p))
	_ = ctx.GetStub().SetEvent("ProvisionalPatientRegistered", eventBytes)
	return dummyExternalID, nil
}

func (c *UserIdentityContract) ReconcileProvisionalPatient(
	ctx contractapi.TransactionContextInterface,
	provisionalID string,
	realInternalID string,
	evidenceHash string,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return err
	}

	provisionalID = clean(provisionalID)
	realInternalID = clean(realInternalID)
	evidenceHash = clean(evidenceHash)

	if provisionalID == "" || realInternalID == "" || evidenceHash == "" {
		return fmt.Errorf("provisionalID, realInternalID and evidenceHash required")
	}
	if provisionalID == realInternalID {
		return fmt.Errorf("provisional and real IDs must differ")
	}

	prov, err := c.getPatient(ctx, provisionalID)
	if err != nil {
		return fmt.Errorf("provisional record not found: %v", err)
	}
	if !prov.Provisional {
		return fmt.Errorf("source record is not a provisional patient")
	}

	if prov.Status == StatusReconciled || clean(prov.ReconciledTo) != "" {
		return fmt.Errorf("provisional record already reconciled to %s", prov.ReconciledTo)
	}

	real, err := c.getPatient(ctx, realInternalID)
	if err != nil {
		return fmt.Errorf("real patient record not found: %v", err)
	}
	if real.Provisional {
		return fmt.Errorf("target record is itself provisional")
	}
	if real.Status == StatusRevoked || real.Status == StatusLegalHold {
		return fmt.Errorf("target patient is REVOKED or on LEGAL_HOLD; cannot reconcile")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	reconciler, _ := getEnrollmentID(ctx)

	prov.OwnerEnrollmentID = real.OwnerEnrollmentID
	prov.OwnerMSP = real.OwnerMSP
	prov.OwnerCertHash = real.OwnerCertHash
	prov.Status = StatusReconciled
	prov.ReconciledTo = realInternalID
	prov.ReconciledAt = now
	prov.ReconciledBy = reconciler
	prov.ReconciliationEvidenceHash = evidenceHash
	prov.UpdatedAt = now
	prov.Version++
	if err := c.savePatient(ctx, prov); err != nil {
		return err
	}

	already := false
	for _, lid := range real.LinkedProvisionalRecords {
		if lid == provisionalID {
			already = true
			break
		}
	}
	if !already {
		real.LinkedProvisionalRecords = append(real.LinkedProvisionalRecords, provisionalID)
	}
	real.UpdatedAt = now
	real.Version++
	if err := c.savePatient(ctx, real); err != nil {
		return err
	}

	if err := c.writeAudit(ctx, provisionalID, AuditReconcileProvisional,
		fmt.Sprintf("Reconciled to real ID %s by %s; evidenceHash=%s", realInternalID, reconciler, evidenceHash),
		prov.Version); err != nil {
		return err
	}
	if err := c.writeAudit(ctx, realInternalID, AuditReconcileProvisional,
		fmt.Sprintf("Linked provisional %s reconciled by %s", provisionalID, reconciler),
		real.Version); err != nil {
		return err
	}

	eventBytes, _ := json.Marshal(map[string]interface{}{
		"provisionalID":  provisionalID,
		"realInternalID": realInternalID,
		"reconciledBy":   reconciler,
		"reconciledAt":   now,
		"evidenceHash":   evidenceHash,
	})
	_ = ctx.GetStub().SetEvent("ProvisionalPatientReconciled", eventBytes)
	return nil
}

func defaultScopeForGuardianType(gtype string, customScope []string) []string {
	switch normalize(gtype) {
	case GuardianTypeParent, GuardianTypeLegalGuardian, GuardianTypeConservator:

		return []string{GuardianScopeReadRecord, GuardianScopeManageConsent,
			GuardianScopeManageDemographics, GuardianScopeManageGovernance}
	case GuardianTypeMedicalProxy:

		base := []string{GuardianScopeReadRecord, GuardianScopeManageConsent}
		for _, cs := range customScope {
			if normalize(cs) == GuardianScopeEmergencyDecision {
				base = append(base, GuardianScopeEmergencyDecision)
				break
			}
		}
		return base
	case GuardianTypeNominatedRepresentative:
		if len(customScope) > 0 {
			return customScope
		}
		return []string{GuardianScopeReadRecord}
	case GuardianTypeCaregiver, GuardianTypeEmergencyContact:
		return []string{GuardianScopeReadRecord}
	}
	return []string{}
}

func defaultTriggerForGuardianType(gtype string) string {
	switch normalize(gtype) {
	case GuardianTypeParent, GuardianTypeMatureMinorWrap():
		return TriggerAlways
	case GuardianTypeLegalGuardian, GuardianTypeConservator:
		return TriggerCourtOrder
	case GuardianTypeMedicalProxy, GuardianTypeNominatedRepresentative:
		return TriggerCapacityLoss
	case GuardianTypeCaregiver, GuardianTypeEmergencyContact:
		return TriggerAlways
	}
	return TriggerAlways
}

func GuardianTypeMatureMinorWrap() string { return "__mature_minor__" }

func withoutScope(scope []string, drop string) []string {
	out := make([]string, 0, len(scope))
	for _, s := range scope {
		if normalize(s) != normalize(drop) {
			out = append(out, s)
		}
	}
	return out
}

func isValidTriggerForType(gtype, trigger string) bool {
	t := normalize(trigger)
	g := normalize(gtype)

	if g == GuardianTypeNominatedRepresentative || g == GuardianTypeMedicalProxy {
		return t == TriggerCapacityLoss || t == TriggerUnconscious
	}

	if g == GuardianTypeLegalGuardian || g == GuardianTypeConservator {
		return t == TriggerCourtOrder || t == TriggerCapacityLoss
	}

	if g == GuardianTypeParent || g == GuardianTypeCaregiver || g == GuardianTypeEmergencyContact {
		return t == TriggerAlways
	}
	return false
}

func (c *UserIdentityContract) AppointGuardian(
	ctx contractapi.TransactionContextInterface,
	attestationID string,
	patientID string,
	guardianID string,
	guardianType string,
	evidenceType string,
	evidenceHash string,
	coAttesterID string,
	coAttesterRole string,
	customScopeJSON string,
	triggerCondition string,
	validUntil int64,
	onBehalfOfEnrollmentID string,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin, RolePortalService); err != nil {
		return err
	}

	attestationID = clean(attestationID)
	patientID = clean(patientID)
	guardianID = normalize(guardianID)
	guardianType = normalize(guardianType)
	evidenceType = normalize(evidenceType)
	evidenceHash = clean(evidenceHash)
	coAttesterID = normalize(coAttesterID)
	coAttesterRole = normalize(coAttesterRole)
	triggerCondition = normalize(triggerCondition)

	if attestationID == "" || patientID == "" || guardianID == "" || guardianType == "" || evidenceType == "" || evidenceHash == "" {
		return fmt.Errorf("missing required fields")
	}
	if coAttesterID == "" || coAttesterRole == "" {
		return fmt.Errorf("co-attester required (institutional verification)")
	}

	guardianIsParticipant, err := invokeBool(ctx, registrationCC, "IsParticipantActive", guardianID)
	if err != nil {
		return fmt.Errorf("guardian registration check failed: %v", err)
	}
	if !guardianIsParticipant {
		guardianIsPatient, _ := c.VerifyPatientId(ctx, guardianID)
		if !guardianIsPatient {
			return fmt.Errorf("guardian must be a registered active participant or a valid registered patient")
		}
	}

	if triggerCondition == "" {
		triggerCondition = defaultTriggerForGuardianType(guardianType)
	}
	if !isValidTriggerForType(guardianType, triggerCondition) {
		return fmt.Errorf("trigger condition %s not valid for guardian type %s", triggerCondition, guardianType)
	}

	callerRole, err := getRole(ctx)
	if err != nil {
		return err
	}
	enrollmentID, err := resolveOnBehalfOfAnyRole(ctx, callerRole, onBehalfOfEnrollmentID, RoleIdentityAdmin)
	if err != nil {
		return err
	}
	if coAttesterID == enrollmentID {
		return fmt.Errorf("co-attester must be a distinct identity from the appointing admin")
	}

	p, err := c.getPatient(ctx, patientID)
	if err != nil {
		return err
	}
	if p.Status == StatusRevoked {
		return fmt.Errorf("cannot appoint guardian on revoked patient")
	}

	var customScope []string
	if strings.TrimSpace(customScopeJSON) != "" {
		if err := json.Unmarshal([]byte(customScopeJSON), &customScope); err != nil {
			return fmt.Errorf("invalid customScope JSON")
		}
		for i := range customScope {
			customScope[i] = normalize(customScope[i])
		}
	}

	for _, cs := range customScope {
		switch normalize(cs) {
		case GuardianScopeReadRecord, GuardianScopeManageConsent,
			GuardianScopeManageDemographics, GuardianScopeEmergencyDecision,
			GuardianScopeManageGovernance:
		default:
			return fmt.Errorf("unknown guardian scope %q", cs)
		}

		if normalize(cs) == GuardianScopeManageGovernance &&
			guardianType != GuardianTypeParent &&
			guardianType != GuardianTypeLegalGuardian &&
			guardianType != GuardianTypeConservator {
			return fmt.Errorf("manage_governance scope is not available to guardian type %s", guardianType)
		}
	}

	scope := defaultScopeForGuardianType(guardianType, customScope)

	for _, s := range scope {
		if normalize(s) == GuardianScopeEmergencyDecision {
			if guardianType != GuardianTypeMedicalProxy {
				return fmt.Errorf("emergency_decision scope only allowed for medical_proxy")
			}
			ok, err := c.hasMedicalIncapacityAssessment(ctx, patientID)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("emergency_decision scope requires a valid medical LACKS_CAPACITY assessment")
			}
		}

		if normalize(s) == GuardianScopeManageConsent &&
			guardianType == GuardianTypeNominatedRepresentative {
			return fmt.Errorf("manage_consent scope not allowed for nominated_representative (HSE Part One 6.3.1: EPA personal-care authority excludes healthcare decisions)")
		}
	}

	if guardianType == GuardianTypeLegalGuardian || guardianType == GuardianTypeConservator {
		if evidenceType != EvidenceCourtOrderHealthcare {
			scope = withoutScope(scope, GuardianScopeManageConsent)
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	if guardianType == GuardianTypeParent && p.PatientClass == PatientClassMinor && validUntil <= 0 && p.DateOfBirth > 0 {
		validUntil = p.DateOfBirth + 18*yearsToSeconds
	}

	if strings.HasPrefix(clean(attestationID), "~") {
		return fmt.Errorf("attestationID must not begin with '~'")
	}

	gKey := guardianKey(patientID, attestationID)
	existing, err := ctx.GetStub().GetState(gKey)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("attestation already exists")
	}

	g := GuardianAttestation{
		AttestationID:    attestationID,
		PatientID:        clean(patientID),
		GuardianID:       guardianID,
		GuardianType:     guardianType,
		EvidenceType:     evidenceType,
		EvidenceHash:     evidenceHash,
		CoAttesterID:     coAttesterID,
		CoAttesterRole:   coAttesterRole,
		Scope:            scope,
		TriggerCondition: triggerCondition,
		ValidFrom:        now,
		ValidUntil:       validUntil,
		Status:           GuardianStatusActive,
		CreatedBy:        enrollmentID,
		CreatedAt:        now,
		UpdatedAt:        now,
		Version:          1,
	}

	gb, err := json.Marshal(g)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(gKey, gb); err != nil {
		return err
	}

	guardianIdxKey, err := ctx.GetStub().CreateCompositeKey("GUARDIAN_BY_GUARDIANID", []string{normalize(g.GuardianID), g.AttestationID})
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(guardianIdxKey, gb); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(g)
	_ = ctx.GetStub().SetEvent("GuardianAppointed", evBytes)

	return c.writeAudit(ctx, patientID, AuditAppointGuardian,
		fmt.Sprintf("attestationID=%s type=%s guardianID=%s co-attester=%s evidence=%s",
			attestationID, guardianType, guardianID, coAttesterID, evidenceType),
		p.Version)
}

func (c *UserIdentityContract) RevokeGuardian(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	attestationID string,
	reason string,
	onBehalfOfEnrollmentID string,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin, RoleLifecycleAdmin, RolePortalService); err != nil {
		return err
	}
	callerRole, err := getRole(ctx)
	if err != nil {
		return err
	}

	actingEnroll, err := resolveOnBehalfOfAnyRole(ctx, callerRole, onBehalfOfEnrollmentID, RoleIdentityAdmin, RoleLifecycleAdmin)
	if err != nil {
		return err
	}

	gKey := guardianKey(patientID, attestationID)
	b, err := ctx.GetStub().GetState(gKey)
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("attestation not found")
	}
	var g GuardianAttestation
	if err := json.Unmarshal(b, &g); err != nil {
		return err
	}
	if g.Status == GuardianStatusRevoked {
		return fmt.Errorf("attestation already revoked")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	g.Status = GuardianStatusRevoked
	g.RevokedAt = now
	g.UpdatedAt = now
	g.Version++

	out, err := json.Marshal(g)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(gKey, out); err != nil {
		return err
	}

	guardianIdxKey, err := ctx.GetStub().CreateCompositeKey("GUARDIAN_BY_GUARDIANID", []string{normalize(g.GuardianID), g.AttestationID})
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(guardianIdxKey, out); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(g)
	_ = ctx.GetStub().SetEvent("GuardianRevoked", evBytes)

	detail := fmt.Sprintf("attestationID=%s reason=%s", attestationID, clean(reason))
	if callerRole == RolePortalService {
		detail = fmt.Sprintf("%s (via portal-service on behalf of %s)", detail, actingEnroll)
	}
	return c.writeAudit(ctx, patientID, AuditRevokeGuardian, detail, 1)
}

func (c *UserIdentityContract) GetGuardianAttestations(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*GuardianAttestation, error) {
	p, err := c.getPatient(ctx, patientID)
	if err != nil {
		return nil, err
	}
	if err := c.canReadFullPatientOrPortalService(ctx, p); err != nil {
		return nil, err
	}

	iter, err := ctx.GetStub().GetStateByRange(
		"GUARDIAN_"+normalize(patientID)+"_",
		"GUARDIAN_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*GuardianAttestation
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var g GuardianAttestation
		if err := json.Unmarshal(res.Value, &g); err != nil {
			continue
		}

		if normalize(g.PatientID) != normalize(patientID) {
			continue
		}
		out = append(out, &g)
	}
	return out, nil
}

func (c *UserIdentityContract) ListWardsForGuardian(ctx contractapi.TransactionContextInterface, guardianID string) ([]*GuardianAttestation, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(guardianID) != enroll {
			return nil, fmt.Errorf("unauthorized")
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return nil, err
	}

	iter, err := ctx.GetStub().GetStateByPartialCompositeKey("GUARDIAN_BY_GUARDIANID", []string{normalize(guardianID)})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*GuardianAttestation
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var g GuardianAttestation
		if err := json.Unmarshal(res.Value, &g); err != nil {
			continue
		}
		if g.Status != GuardianStatusActive {
			continue
		}
		if g.ValidUntil > 0 && g.ValidUntil <= now {
			continue
		}
		triggered, err := c.isTriggerConditionSatisfied(ctx, g.PatientID, g.TriggerCondition)
		if err != nil || !triggered {
			continue
		}
		out = append(out, &g)
	}
	return out, nil
}

func (c *UserIdentityContract) BackfillGuardianIndex(ctx contractapi.TransactionContextInterface) (int, error) {
	if err := requireOneOf(ctx, RoleIdentityAdmin, RolePortalService); err != nil {
		return 0, err
	}

	iter, err := ctx.GetStub().GetStateByRange("GUARDIAN_", "GUARDIAN_~")
	if err != nil {
		return 0, err
	}
	defer iter.Close()

	count := 0
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return count, err
		}
		var g GuardianAttestation
		if err := json.Unmarshal(res.Value, &g); err != nil {
			continue
		}
		guardianIdxKey, err := ctx.GetStub().CreateCompositeKey("GUARDIAN_BY_GUARDIANID", []string{normalize(g.GuardianID), g.AttestationID})
		if err != nil {
			continue
		}
		if err := ctx.GetStub().PutState(guardianIdxKey, res.Value); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (c *UserIdentityContract) MigrateNominatedRepresentativeType(ctx contractapi.TransactionContextInterface) (int, error) {
	if err := requireOneOf(ctx, RoleIdentityAdmin, RolePortalService); err != nil {
		return 0, err
	}

	const oldPOAValue = "poa"

	iter, err := ctx.GetStub().GetStateByRange("GUARDIAN_", "GUARDIAN_~")
	if err != nil {
		return 0, err
	}
	defer iter.Close()

	count := 0
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return count, err
		}
		var g GuardianAttestation
		if err := json.Unmarshal(res.Value, &g); err != nil {
			continue
		}
		if normalize(g.GuardianType) != oldPOAValue {
			continue
		}
		g.GuardianType = GuardianTypeNominatedRepresentative
		b, err := json.Marshal(g)
		if err != nil {
			return count, err
		}
		if err := ctx.GetStub().PutState(res.Key, b); err != nil {
			return count, err
		}

		mirrorKey, mErr := ctx.GetStub().CreateCompositeKey("GUARDIAN_BY_GUARDIANID",
			[]string{normalize(g.GuardianID), g.AttestationID})
		if mErr != nil {
			return count, mErr
		}
		if err := ctx.GetStub().PutState(mirrorKey, b); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (c *UserIdentityContract) IsPatientRepresentative(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	requiredScope string,
) (bool, error) {
	p, err := c.getPatient(ctx, patientID)
	if err != nil {
		return false, nil
	}
	owner, err := c.isOwnerInternal(ctx, p)
	if err != nil {
		return false, err
	}
	if owner {
		return true, nil
	}
	return c.isActiveGuardian(ctx, patientID, requiredScope)
}

func (c *UserIdentityContract) AssessCapacity(
	ctx contractapi.TransactionContextInterface,
	assessmentID string,
	patientID string,
	domain string,
	decision string,
	evidenceHash string,
	notes string,
	validForDays int64,
	onBehalfOfEnrollmentID string,
) error {
	if err := requireOneOf(ctx, RoleAuthorizedClinician, RolePortalService); err != nil {
		return err
	}

	assessmentID = clean(assessmentID)
	patientID = clean(patientID)
	domain = normalize(domain)
	decision = normalizeUpper(decision)

	switch domain {
	case CapacityDomainMedical, CapacityDomainFinancial, CapacityDomainDailyLiving:
	default:
		return fmt.Errorf("invalid capacity domain %q (expected %s, %s or %s)",
			domain, CapacityDomainMedical, CapacityDomainFinancial, CapacityDomainDailyLiving)
	}
	if assessmentID == "" || patientID == "" || domain == "" || decision == "" {
		return fmt.Errorf("missing required fields")
	}
	if decision != CapacityHasCapacity && decision != CapacityLacksCapacity && decision != CapacityFluctuating {
		return fmt.Errorf("invalid capacity decision")
	}

	_, err := c.getPatient(ctx, patientID)
	if err != nil {
		return err
	}

	if validForDays <= 0 {
		validForDays = 365
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	validUntil := now + (validForDays * 86400)

	assessedBy, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RolePortalService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
		}

		claimedRole, err := invokeString(ctx, registrationCC, "GetParticipantRolePublic", onBehalfOfEnrollmentID)
		if err != nil {
			return fmt.Errorf("could not verify onBehalfOf clinician role: %v", err)
		}
		if normalize(stripJSONString(claimedRole)) != RoleAuthorizedClinician {
			return fmt.Errorf("onBehalfOf party does not hold authorized_clinician role")
		}
		assessedBy = onBehalfOfEnrollmentID
	}
	certHash, err := getCreatorHash(ctx)
	if err != nil {
		return err
	}

	cKey := capacityKey(patientID, assessmentID)
	existing, err := ctx.GetStub().GetState(cKey)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("assessment already exists")
	}

	a := CapacityAssessment{
		AssessmentID:   assessmentID,
		PatientID:      patientID,
		AssessedBy:     assessedBy,
		AssessedByCert: certHash,
		Domain:         domain,
		Decision:       decision,
		EvidenceHash:   clean(evidenceHash),
		Notes:          clean(notes),
		ValidFrom:      now,
		ValidUntil:     validUntil,
		NextReviewDue:  validUntil,
		CreatedAt:      now,
		Version:        1,
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(cKey, b); err != nil {
		return err
	}

	return c.writeAudit(ctx, patientID, AuditAssessCapacity,
		fmt.Sprintf("assessmentID=%s domain=%s decision=%s clinician=%s",
			assessmentID, domain, decision, assessedBy), 1)
}

func (c *UserIdentityContract) hasMedicalIncapacityAssessment(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (bool, error) {
	now, err := txUnix(ctx)
	if err != nil {
		return false, err
	}
	iter, err := ctx.GetStub().GetStateByRange(
		"CAPACITY_"+normalize(patientID)+"_",
		"CAPACITY_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return false, err
	}
	defer iter.Close()

	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return false, err
		}
		var a CapacityAssessment
		if err := json.Unmarshal(res.Value, &a); err != nil {
			continue
		}

		if normalize(a.PatientID) != normalize(patientID) {
			continue
		}
		if a.Domain != CapacityDomainMedical {
			continue
		}
		if a.Decision != CapacityLacksCapacity {
			continue
		}
		if a.ValidUntil > 0 && a.ValidUntil <= now {
			continue
		}
		return true, nil
	}
	return false, nil
}

func (c *UserIdentityContract) GetCurrentCapacity(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	domain string,
) (string, error) {
	domain = normalize(domain)

	p, err := c.getPatient(ctx, patientID)
	if err != nil {
		return "", err
	}
	if err := c.canReadFullPatientOrPortalService(ctx, p); err != nil {
		return "", err
	}

	now, err := txUnix(ctx)
	if err != nil {
		return "", err
	}
	iter, err := ctx.GetStub().GetStateByRange(
		"CAPACITY_"+normalize(patientID)+"_",
		"CAPACITY_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return "", err
	}
	defer iter.Close()

	var newest *CapacityAssessment
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return "", err
		}
		var a CapacityAssessment
		if err := json.Unmarshal(res.Value, &a); err != nil {
			continue
		}

		if normalize(a.PatientID) != normalize(patientID) {
			continue
		}
		if a.Domain != domain {
			continue
		}
		if a.ValidUntil > 0 && a.ValidUntil <= now {
			continue
		}
		if newest == nil || a.CreatedAt > newest.CreatedAt {
			newest = &a
		}
	}
	if newest == nil {
		return CapacityHasCapacity, nil
	}
	return newest.Decision, nil
}

func (c *UserIdentityContract) CanPatientSelfConsent(ctx contractapi.TransactionContextInterface, patientID string) (bool, error) {
	p, err := c.getPatient(ctx, patientID)
	if err != nil {
		return false, err
	}
	switch normalize(p.PatientClass) {
	case PatientClassAdultCompetent:

	case PatientClassMinor:

		if p.DateOfBirth <= 0 {
			return false, nil
		}
		now, err := txUnix(ctx)
		if err != nil {
			return false, err
		}
		if now < p.DateOfBirth+16*yearsToSeconds {
			return false, nil
		}
	default:
		return false, nil
	}
	decision, err := c.getCurrentCapacityInternal(ctx, patientID, CapacityDomainMedical)
	if err != nil {
		return false, err
	}
	return decision != CapacityLacksCapacity && decision != CapacityFluctuating, nil
}

func (c *UserIdentityContract) VerifyPatientId(ctx contractapi.TransactionContextInterface, internalID string) (bool, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return false, err
	}
	if p.Status == StatusRevoked || p.Status == StatusSuspended {
		return false, fmt.Errorf("patient is not available")
	}
	if clean(p.InternalID) == "" || clean(p.ExternalID) == "" {
		return false, fmt.Errorf("patient identity missing")
	}
	return true, nil
}

func (c *UserIdentityContract) ValidatePatientForAccess(ctx contractapi.TransactionContextInterface, internalID string) (bool, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return false, err
	}

	if p.Status == StatusRevoked || p.Status == StatusSuspended ||
		p.Status == StatusDeactivated || p.Status == StatusReconciled {
		return false, nil
	}
	return true, nil
}

func (c *UserIdentityContract) IsEmergencyEnabled(ctx contractapi.TransactionContextInterface, internalID string) (bool, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return false, err
	}

	return p.EmergencyEnabled && p.Status != StatusRevoked &&
		p.Status != StatusSuspended && p.Status != StatusReconciled, nil
}

func (c *UserIdentityContract) IsConsentEnabled(ctx contractapi.TransactionContextInterface, internalID string) (bool, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return false, err
	}
	return p.ConsentEnabled && p.Status == StatusActive, nil
}

func (c *UserIdentityContract) GetPatientStatus(ctx contractapi.TransactionContextInterface, internalID string) (string, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return "", err
	}
	if err := c.canReadFullPatient(ctx, p); err != nil {
		return "", err
	}
	return p.Status, nil
}

func (c *UserIdentityContract) IsPatientOwner(ctx contractapi.TransactionContextInterface, internalID string) (bool, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return false, err
	}
	return c.isOwnerInternal(ctx, p)
}

func (c *UserIdentityContract) IsPatientOwnerOf(
	ctx contractapi.TransactionContextInterface,
	internalID string,
	ownerEnrollmentID string,
) (bool, error) {
	if err := requireOneOf(ctx, RoleConsentAuthorityService); err != nil {
		return false, err
	}
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return false, err
	}
	return normalize(ownerEnrollmentID) == normalize(p.OwnerEnrollmentID), nil
}

func (c *UserIdentityContract) GetInternalIDByExternalID(ctx contractapi.TransactionContextInterface, externalID string) (string, error) {
	externalID = clean(externalID)
	if externalID == "" {
		return "", fmt.Errorf("externalID is required")
	}
	extKey, err := externalIndexKey(ctx, externalID)
	if err != nil {
		return "", err
	}
	internalIDBytes, err := ctx.GetStub().GetState(extKey)
	if err != nil {
		return "", err
	}
	if internalIDBytes == nil {
		return "", fmt.Errorf("externalID not found")
	}
	return string(internalIDBytes), nil
}

func (c *UserIdentityContract) GetInternalIDByPatientDID(ctx contractapi.TransactionContextInterface, did string) (string, error) {
	did = clean(did)
	if did == "" {
		return "", fmt.Errorf("did is required")
	}
	didKey, err := didIndexKey(ctx, did)
	if err != nil {
		return "", err
	}
	internalIDBytes, err := ctx.GetStub().GetState(didKey)
	if err != nil {
		return "", err
	}
	if internalIDBytes == nil {
		return "", fmt.Errorf("did not found")
	}
	return string(internalIDBytes), nil
}

func (c *UserIdentityContract) GetInternalIDByPatientConsentDID(ctx contractapi.TransactionContextInterface, did string) (string, error) {
	did = clean(did)
	if did == "" {
		return "", fmt.Errorf("did is required")
	}
	didKey, err := consentDidIndexKey(ctx, did)
	if err != nil {
		return "", err
	}
	internalIDBytes, err := ctx.GetStub().GetState(didKey)
	if err != nil {
		return "", err
	}
	if internalIDBytes == nil {
		return "", fmt.Errorf("consent did not found")
	}
	return string(internalIDBytes), nil
}

func (c *UserIdentityContract) GetPatient(ctx contractapi.TransactionContextInterface, internalID string) (*Patient, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return nil, err
	}
	if err := c.canReadFullPatientOrPortalService(ctx, p); err != nil {
		return nil, err
	}
	role, _ := getRole(ctx)
	if isAdminRole(role) {
		_ = c.writeAudit(ctx, internalID, AuditReadByAdmin, "GetPatient", p.Version)
	}
	return p, nil
}

func (c *UserIdentityContract) BackfillOwnerMSP(
	ctx contractapi.TransactionContextInterface,
	internalID string,
	ownerMSP string,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return err
	}
	ownerMSP = clean(ownerMSP)
	if ownerMSP == "" {
		return fmt.Errorf("ownerMSP is required")
	}

	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}
	if clean(p.OwnerMSP) != "" {
		return fmt.Errorf("ownerMSP is already bound to %s and cannot be changed", p.OwnerMSP)
	}
	switch normalizeUpper(p.Status) {
	case StatusRevoked, StatusLegalHold, StatusReconciled:
		return fmt.Errorf("patient record is %s; ownerMSP cannot be backfilled", p.Status)
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	p.OwnerMSP = ownerMSP
	p.UpdatedAt = now
	p.Version++

	if err := c.savePatient(ctx, p); err != nil {
		return err
	}
	return c.writeAudit(ctx, p.InternalID, AuditBackfillOwnerMSP,
		fmt.Sprintf("ownerMSP backfilled to %s", ownerMSP), p.Version)
}

func (c *UserIdentityContract) GetPatientPublic(ctx contractapi.TransactionContextInterface, internalID string) (*PatientPublicView, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return nil, err
	}
	if err := c.canReadFullPatientOrPortalService(ctx, p); err != nil {
		return nil, err
	}
	role, _ := getRole(ctx)
	if isAdminRole(role) {
		_ = c.writeAudit(ctx, internalID, AuditReadByAdmin, "GetPatientPublic", p.Version)
	}
	return toPublicView(p), nil
}

func (c *UserIdentityContract) PatientExists(ctx contractapi.TransactionContextInterface, internalID string) (bool, error) {
	internalID = clean(internalID)
	if internalID == "" {
		return false, fmt.Errorf("internalID is required")
	}
	b, err := ctx.GetStub().GetState(patientKey(internalID))
	if err != nil {
		return false, err
	}
	return b != nil, nil
}

func (c *UserIdentityContract) UpdatePatientHashes(ctx contractapi.TransactionContextInterface, internalID string, dataHash string, ssnHash string) error {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}

	switch normalizeUpper(p.Status) {
	case StatusRevoked, StatusLegalHold, StatusDeactivated, StatusReconciled:
		return fmt.Errorf("patient record is %s; identity hashes cannot be updated", p.Status)
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RolePatient {
		owner, err := c.isOwnerInternal(ctx, p)
		if err != nil {
			return err
		}
		if !owner {
			isGuardian, err := c.isActiveGuardian(ctx, internalID, GuardianScopeManageDemographics)
			if err != nil {
				return err
			}
			if !isGuardian {
				return fmt.Errorf("unauthorized")
			}
		}
	} else if role != RoleIdentityAdmin {
		return fmt.Errorf("unauthorized role: %s", role)
	}

	dataHash = clean(dataHash)
	ssnHash = clean(ssnHash)
	if dataHash == "" || ssnHash == "" {
		return fmt.Errorf("dataHash and ssnHash are required")
	}

	if ssnHash != p.SSNHash {
		ssnKey, err := ssnIndexKey(ctx, ssnHash)
		if err != nil {
			return err
		}
		existingSSN, err := ctx.GetStub().GetState(ssnKey)
		if err != nil {
			return err
		}
		if existingSSN != nil {
			return fmt.Errorf("ssn already used")
		}
		oldKey, err := ssnIndexKey(ctx, p.SSNHash)
		if err != nil {
			return err
		}
		if err := ctx.GetStub().DelState(oldKey); err != nil {
			return err
		}
		if err := ctx.GetStub().PutState(ssnKey, []byte(p.InternalID)); err != nil {
			return err
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	p.DataHash = dataHash
	p.SSNHash = ssnHash
	p.UpdatedAt = now
	p.Version++

	if err := c.savePatient(ctx, p); err != nil {
		return err
	}
	return c.writeAudit(ctx, p.InternalID, AuditUpdateHashes, "Patient hashes updated", p.Version)
}

func (c *UserIdentityContract) RegisterPatientDID(ctx contractapi.TransactionContextInterface, internalID string, did string, publicKeyB64 string, evidenceHash string) error {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}

	owner, err := c.isOwnerInternal(ctx, p)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("unauthorized: only the patient's own enrolled identity may bind a DID")
	}

	did = clean(did)
	publicKeyB64 = clean(publicKeyB64)
	evidenceHash = clean(evidenceHash)
	if !strings.HasPrefix(did, "did:key:z") {
		return fmt.Errorf("did must be a did:key (expected prefix 'did:key:z')")
	}
	pubKeyBytes, err := base64.StdEncoding.DecodeString(publicKeyB64)
	if err != nil {
		return fmt.Errorf("publicKeyB64 is not valid base64: %v", err)
	}
	if len(pubKeyBytes) != 32 {
		return fmt.Errorf("publicKeyB64 must decode to exactly 32 bytes (Ed25519), got %d", len(pubKeyBytes))
	}

	if expected := didKeyForEd25519(pubKeyBytes); did != expected {
		return fmt.Errorf("did does not match the supplied public key (expected %s)", expected)
	}

	if p.PatientConsentDID != "" && did == p.PatientConsentDID {
		return fmt.Errorf("identity DID must differ from the registered consent DID")
	}

	switch normalizeUpper(p.Status) {
	case StatusRevoked, StatusLegalHold, StatusDeactivated, StatusReconciled:
		return fmt.Errorf("patient record is %s; a DID cannot be bound or rotated", p.Status)
	}

	if did != p.PatientDID {
		newKey, err := didIndexKey(ctx, did)
		if err != nil {
			return err
		}
		existing, err := ctx.GetStub().GetState(newKey)
		if err != nil {
			return err
		}
		if existing != nil && string(existing) != p.InternalID {
			return fmt.Errorf("did already registered to a different patient")
		}
		if p.PatientDID != "" {
			oldKey, err := didIndexKey(ctx, p.PatientDID)
			if err != nil {
				return err
			}
			if err := ctx.GetStub().DelState(oldKey); err != nil {
				return err
			}
		}
		if err := ctx.GetStub().PutState(newKey, []byte(p.InternalID)); err != nil {
			return err
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	action := AuditDIDBind
	details := "DID bound: " + did
	if p.PatientDID != "" {
		action = AuditDIDRotate
		details = "DID rotated: " + p.PatientDID + " -> " + did
	}

	p.PatientDID = did
	p.PatientDIDPublicKey = publicKeyB64
	p.DIDBindingAt = now
	p.DIDBindingEvidence = evidenceHash
	p.UpdatedAt = now
	p.Version++

	if err := c.savePatient(ctx, p); err != nil {
		return err
	}
	return c.writeAudit(ctx, p.InternalID, action, details, p.Version)
}

func (c *UserIdentityContract) GetPatientDID(ctx contractapi.TransactionContextInterface, internalID string) (*PatientDIDView, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return nil, err
	}
	if p.PatientDID == "" {
		return nil, fmt.Errorf("no DID registered for patient %s", internalID)
	}
	return &PatientDIDView{
		InternalID:          p.InternalID,
		PatientDID:          p.PatientDID,
		PatientDIDPublicKey: p.PatientDIDPublicKey,
		DIDBindingAt:        p.DIDBindingAt,
	}, nil
}

func (c *UserIdentityContract) RegisterPatientConsentDID(ctx contractapi.TransactionContextInterface, internalID string, did string, publicKeyB64 string, evidenceHash string) error {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}

	owner, err := c.isOwnerInternal(ctx, p)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("unauthorized: only the patient's own enrolled identity may bind a consent DID")
	}

	did = clean(did)
	publicKeyB64 = clean(publicKeyB64)
	evidenceHash = clean(evidenceHash)
	if !strings.HasPrefix(did, "did:key:z") {
		return fmt.Errorf("did must be a did:key (expected prefix 'did:key:z')")
	}
	if did == p.PatientDID {
		return fmt.Errorf("consent DID must differ from the registered identity DID")
	}
	pubKeyBytes, err := base64.StdEncoding.DecodeString(publicKeyB64)
	if err != nil {
		return fmt.Errorf("publicKeyB64 is not valid base64: %v", err)
	}
	if len(pubKeyBytes) != 32 {
		return fmt.Errorf("publicKeyB64 must decode to exactly 32 bytes (Ed25519), got %d", len(pubKeyBytes))
	}

	if expected := didKeyForEd25519(pubKeyBytes); did != expected {
		return fmt.Errorf("did does not match the supplied public key (expected %s)", expected)
	}

	switch normalizeUpper(p.Status) {
	case StatusRevoked, StatusLegalHold, StatusDeactivated, StatusReconciled:
		return fmt.Errorf("patient record is %s; a consent DID cannot be bound or rotated", p.Status)
	}

	if did != p.PatientConsentDID {
		newKey, err := consentDidIndexKey(ctx, did)
		if err != nil {
			return err
		}
		existing, err := ctx.GetStub().GetState(newKey)
		if err != nil {
			return err
		}
		if existing != nil && string(existing) != p.InternalID {
			return fmt.Errorf("consent did already registered to a different patient")
		}
		if p.PatientConsentDID != "" {
			oldKey, err := consentDidIndexKey(ctx, p.PatientConsentDID)
			if err != nil {
				return err
			}
			if err := ctx.GetStub().DelState(oldKey); err != nil {
				return err
			}
		}
		if err := ctx.GetStub().PutState(newKey, []byte(p.InternalID)); err != nil {
			return err
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	action := AuditConsentDIDBind
	details := "Consent DID bound: " + did
	if p.PatientConsentDID != "" {
		action = AuditConsentDIDRotate
		details = "Consent DID rotated: " + p.PatientConsentDID + " -> " + did
	}

	p.PatientConsentDID = did
	p.PatientConsentDIDPublicKey = publicKeyB64
	p.ConsentDIDBindingAt = now
	p.ConsentDIDBindingEvidence = evidenceHash
	p.UpdatedAt = now
	p.Version++

	if err := c.savePatient(ctx, p); err != nil {
		return err
	}
	return c.writeAudit(ctx, p.InternalID, action, details, p.Version)
}

func (c *UserIdentityContract) GetPatientConsentDID(ctx contractapi.TransactionContextInterface, internalID string) (*PatientConsentDIDView, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return nil, err
	}
	if p.PatientConsentDID == "" {
		return nil, fmt.Errorf("no consent DID registered for patient %s", internalID)
	}
	return &PatientConsentDIDView{
		InternalID:                 p.InternalID,
		PatientConsentDID:          p.PatientConsentDID,
		PatientConsentDIDPublicKey: p.PatientConsentDIDPublicKey,
		ConsentDIDBindingAt:        p.ConsentDIDBindingAt,
	}, nil
}

func (c *UserIdentityContract) UpdatePatientGovernanceFlags(ctx contractapi.TransactionContextInterface, internalID string, consentEnabled bool, emergencyEnabled bool) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return err
	}

	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	p.ConsentEnabled = consentEnabled
	p.EmergencyEnabled = emergencyEnabled
	p.UpdatedAt = now
	p.Version++

	if err := c.savePatient(ctx, p); err != nil {
		return err
	}
	return c.writeAudit(ctx, p.InternalID, AuditUpdateFlags, "Patient governance flags updated", p.Version)
}

func (c *UserIdentityContract) RequestPatientDeactivation(ctx contractapi.TransactionContextInterface, internalID string, reason string) error {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}
	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}
	owner, err := c.isOwnerInternal(ctx, p)
	if err != nil {
		return err
	}
	if !owner {
		isGuardian, err := c.isActiveGuardian(ctx, internalID, GuardianScopeManageGovernance)
		if err != nil {
			return err
		}
		if !isGuardian {
			return fmt.Errorf("unauthorized")
		}
	}
	return c.writeAudit(ctx, p.InternalID, AuditRequestDeactivation, "Patient deactivation requested: "+clean(reason), p.Version)
}

func onBehalfOfStatusChangeDetail(ctx contractapi.TransactionContextInterface, onBehalfOfEnrollmentID, baseDetail string) (string, error) {
	role, err := getRole(ctx)
	if err != nil {
		return "", err
	}
	if role != RolePortalService {
		return baseDetail, nil
	}
	actingEnroll, err := resolveOnBehalfOfAnyRole(ctx, role, onBehalfOfEnrollmentID, RoleLifecycleAdmin)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s (via portal-service on behalf of %s)", baseDetail, actingEnroll), nil
}

func (c *UserIdentityContract) DeactivatePatient(ctx contractapi.TransactionContextInterface, internalID string, reason string, onBehalfOfEnrollmentID string) error {
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RolePortalService); err != nil {
		return err
	}
	detail, err := onBehalfOfStatusChangeDetail(ctx, onBehalfOfEnrollmentID, "Patient deactivated: "+clean(reason))
	if err != nil {
		return err
	}
	return c.setStatus(ctx, internalID, StatusDeactivated, AuditDeactivate, detail, false)
}

func (c *UserIdentityContract) SuspendPatient(ctx contractapi.TransactionContextInterface, internalID string, reason string, onBehalfOfEnrollmentID string) error {
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RolePortalService); err != nil {
		return err
	}
	detail, err := onBehalfOfStatusChangeDetail(ctx, onBehalfOfEnrollmentID, "Patient suspended: "+clean(reason))
	if err != nil {
		return err
	}
	return c.setStatus(ctx, internalID, StatusSuspended, AuditSuspend, detail, false)
}

func (c *UserIdentityContract) PutPatientOnLegalHold(ctx contractapi.TransactionContextInterface, internalID string, reason string) error {
	return fmt.Errorf("direct call rejected — PutPatientOnLegalHold requires multi-sig; use RequestSensitiveAction(PUT_ON_LEGAL_HOLD)")
}

func (c *UserIdentityContract) RevokePatient(ctx contractapi.TransactionContextInterface, internalID string, reason string) error {
	return fmt.Errorf("direct call rejected — RevokePatient requires multi-sig; use RequestSensitiveAction(REVOKE_PATIENT)")
}

func (c *UserIdentityContract) ReactivatePatient(ctx contractapi.TransactionContextInterface, internalID string, onBehalfOfEnrollmentID string) error {
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RolePortalService); err != nil {
		return err
	}
	detail, err := onBehalfOfStatusChangeDetail(ctx, onBehalfOfEnrollmentID, "Patient reactivated")
	if err != nil {
		return err
	}
	return c.setStatus(ctx, internalID, StatusActive, AuditReactivate, detail, false)
}

func (c *UserIdentityContract) setStatus(ctx contractapi.TransactionContextInterface, internalID string, status string, auditAction string, details string, viaMultiSig bool) error {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return err
	}
	status = normalizeUpper(status)
	if status != StatusActive && status != StatusSuspended && status != StatusDeactivated && status != StatusRevoked && status != StatusLegalHold {
		return fmt.Errorf("invalid status")
	}

	if normalizeUpper(p.Status) == StatusRevoked && status != StatusRevoked {
		return fmt.Errorf("revoked patients cannot be reactivated or transitioned")
	}

	if normalizeUpper(p.Status) == StatusLegalHold && status != StatusLegalHold && !viaMultiSig {
		return fmt.Errorf("patient is on LEGAL_HOLD; use RequestSensitiveAction(%s) with two approvals to release", ActionReleaseLegalHold)
	}

	if normalizeUpper(p.Status) == StatusReconciled && status != StatusReconciled {
		return fmt.Errorf("reconciled provisional records cannot be reactivated or transitioned")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	p.Status = status
	p.UpdatedAt = now
	if status == StatusRevoked {
		p.RevokedAt = now
	}
	if status == StatusActive {
		p.RevokedAt = 0
	}
	p.Version++

	if err := c.savePatient(ctx, p); err != nil {
		return err
	}

	if status == StatusRevoked {
		if ssnK, err := ssnIndexKey(ctx, p.SSNHash); err == nil {
			_ = ctx.GetStub().DelState(ssnK)
		}
		if extK, err := externalIndexKey(ctx, p.ExternalID); err == nil {
			_ = ctx.GetStub().DelState(extK)
		}
		if p.PatientDID != "" {
			if didK, err := didIndexKey(ctx, p.PatientDID); err == nil {
				_ = ctx.GetStub().DelState(didK)
			}
		}
		if p.PatientConsentDID != "" {
			if cdidK, err := consentDidIndexKey(ctx, p.PatientConsentDID); err == nil {
				_ = ctx.GetStub().DelState(cdidK)
			}
		}
	}

	if err := c.writeAudit(ctx, p.InternalID, auditAction, details, p.Version); err != nil {
		return err
	}

	eventBytes, _ := json.Marshal(toPublicView(p))
	_ = ctx.GetStub().SetEvent("PatientStatusUpdated", eventBytes)
	return nil
}

func (c *UserIdentityContract) getPendingAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
) (*PendingAction, error) {
	b, err := ctx.GetStub().GetState(pendingActionKey(actionID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("pending action not found")
	}
	var pa PendingAction
	if err := json.Unmarshal(b, &pa); err != nil {
		return nil, err
	}
	return &pa, nil
}

func (c *UserIdentityContract) savePendingAction(
	ctx contractapi.TransactionContextInterface,
	pa *PendingAction,
) error {
	b, err := json.Marshal(pa)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(pendingActionKey(pa.ActionID), b)
}

type revokeParams struct {
	InternalID string `json:"internalID"`
	Reason     string `json:"reason"`
}

func (c *UserIdentityContract) RequestSensitiveAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
	action string,
	paramsJSON string,
	reason string,
) error {
	actionID = clean(actionID)
	action = normalizeUpper(action)
	paramsJSON = strings.TrimSpace(paramsJSON)

	if actionID == "" || action == "" || paramsJSON == "" || reason == "" {
		return fmt.Errorf("missing required fields")
	}
	if action != ActionRevokePatient && action != ActionLegalHold && action != ActionReleaseLegalHold {
		return fmt.Errorf("unsupported sensitive action: %s", action)
	}
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RoleIdentityAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
		return err
	}

	existing, err := ctx.GetStub().GetState(pendingActionKey(actionID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("pending action with this ID already exists")
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	pa := PendingAction{
		ActionID:        actionID,
		Action:          action,
		ParamsJSON:      paramsJSON,
		RequestedBy:     enroll,
		RequestedByRole: role,
		RequestedAt:     now,
		Reason:          clean(reason),
		Approvals:       []Approval{},
		Status:          PendingActionPending,
		ExpiresAt:       now + pendingActionTTLSeconds,
	}
	if err := c.savePendingAction(ctx, &pa); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(pa)
	_ = ctx.GetStub().SetEvent("SensitiveActionRequested", evBytes)
	return nil
}

func (c *UserIdentityContract) ApproveAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
	decision string,
	reason string,
) error {
	actionID = clean(actionID)
	decision = normalizeUpper(decision)
	if decision != ApprovalApprove && decision != ApprovalReject {
		return fmt.Errorf("decision must be APPROVE or REJECT")
	}
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RoleIdentityAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
		return err
	}

	pa, err := c.getPendingAction(ctx, actionID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if pa.Status != PendingActionPending {
		return fmt.Errorf("action is not pending (status=%s)", pa.Status)
	}
	if pa.ExpiresAt <= now {
		pa.Status = PendingActionExpired
		_ = c.savePendingAction(ctx, pa)
		return fmt.Errorf("pending action expired")
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	certHash, err := getCreatorHash(ctx)
	if err != nil {
		return err
	}

	if enroll == pa.RequestedBy {
		return fmt.Errorf("requester cannot also approve")
	}
	if role == pa.RequestedByRole {
		return fmt.Errorf("approver must hold a different sub-role from requester")
	}
	for _, a := range pa.Approvals {
		if a.ApproverEnrollmentID == enroll {
			return fmt.Errorf("approver already voted")
		}
	}

	pa.Approvals = append(pa.Approvals, Approval{
		ApproverEnrollmentID: enroll,
		ApproverRole:         role,
		Decision:             decision,
		Timestamp:            now,
		CertHash:             certHash,
		Reason:               clean(reason),
	})

	if decision == ApprovalReject {
		pa.Status = PendingActionRejected
		return c.savePendingAction(ctx, pa)
	}

	approveCount := 0
	roles := map[string]bool{}
	for _, a := range pa.Approvals {
		if a.Decision == ApprovalApprove {
			approveCount++
			roles[a.ApproverRole] = true
		}
	}

	if approveCount >= requiredApprovals && len(roles) >= 2 {
		if err := c.executeApprovedAction(ctx, pa); err != nil {
			return err
		}
		pa.Status = PendingActionExecuted
	}
	return c.savePendingAction(ctx, pa)
}

func (c *UserIdentityContract) executeApprovedAction(
	ctx contractapi.TransactionContextInterface,
	pa *PendingAction,
) error {
	var params revokeParams
	if err := json.Unmarshal([]byte(pa.ParamsJSON), &params); err != nil {
		return fmt.Errorf("invalid params: %v", err)
	}
	switch pa.Action {
	case ActionRevokePatient:
		return c.setStatus(ctx, params.InternalID, StatusRevoked, AuditRevoke, "Patient revoked via multi-sig "+pa.ActionID+": "+clean(params.Reason), true)
	case ActionLegalHold:
		return c.setStatus(ctx, params.InternalID, StatusLegalHold, AuditLegalHold, "Legal hold via multi-sig "+pa.ActionID+": "+clean(params.Reason), true)
	case ActionReleaseLegalHold:

		p, err := c.getPatient(ctx, params.InternalID)
		if err != nil {
			return err
		}
		if normalizeUpper(p.Status) != StatusLegalHold {
			return fmt.Errorf("patient is not on LEGAL_HOLD (status=%s)", p.Status)
		}
		return c.setStatus(ctx, params.InternalID, StatusActive, AuditLegalHoldReleased, "Legal hold released via multi-sig "+pa.ActionID+": "+clean(params.Reason), true)
	}
	return fmt.Errorf("unknown action: %s", pa.Action)
}

func (c *UserIdentityContract) GetPendingAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
) (*PendingAction, error) {
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RoleIdentityAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
		return nil, err
	}
	return c.getPendingAction(ctx, actionID)
}

func (c *UserIdentityContract) GetPatientAuditTrail(ctx contractapi.TransactionContextInterface, internalID string) ([]*PatientAudit, error) {
	p, err := c.getPatient(ctx, internalID)
	if err != nil {
		return nil, err
	}

	if err := c.canReadFullPatientOrPortalService(ctx, p); err != nil {
		return nil, err
	}

	role, _ := getRole(ctx)
	if isAdminRole(role) {
		_ = c.writeAudit(ctx, internalID, AuditReadByAdmin, "GetPatientAuditTrail", p.Version)
	}

	iter, err := ctx.GetStub().GetStateByPartialCompositeKey("patientAudit", []string{p.InternalID})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*PatientAudit
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var a PatientAudit
		if err := json.Unmarshal(res.Value, &a); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, nil
}

func main() {
	cc, err := contractapi.NewChaincode(new(UserIdentityContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
