package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type DataAccessContract struct {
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
)

func isAdminRole(role string) bool {
	r := normalize(role)
	return r == RoleIdentityAdmin ||
		r == RoleLifecycleAdmin ||
		r == RoleComplianceAdmin ||
		r == RoleEmergencyAdmin
}

const (
	patientCC             = "patient_id"
	registrationCC        = "registration"
	consentCC             = "consent"
	endorsementCC         = "clinical_endorsement"
	emergencyGovernanceCC = "emergency_governance"

	channel = "mychannel"

	HealthNormal               = "NORMAL"
	HealthEmergencyConscious   = "EMERGENCY_CONSCIOUS"
	HealthEmergencyUnconscious = "EMERGENCY_UNCONSCIOUS"
	HealthCritical             = "CRITICAL"

	DecisionApproved = "APPROVED"

	criticalAccessTTL             int64 = 3600
	emergencyUnconsciousAccessTTL int64 = 14400
	consentAccessTTL              int64 = 86400

	SessionStatusValid = "VALID"

	ActionReadByAdmin = "READ_BY_ADMIN"
)

type DataAccessDecisionRecord struct {
	RequestID string `json:"requestID"`

	RequesterID string `json:"requesterID"`
	PatientID   string `json:"patientID"`

	Purpose      string `json:"purpose"`
	DataCategory string `json:"dataCategory"`

	HealthState string `json:"healthState"`

	ConsentID   string `json:"consentID"`
	ReferenceID string `json:"referenceID"`

	EmergencyDecisionRequestID string `json:"emergencyDecisionRequestID"`

	LawfulBasis string `json:"lawfulBasis"`

	Approved bool `json:"approved"`

	Reason string `json:"reason"`

	OverrideUsed   bool   `json:"overrideUsed"`
	OverrideReason string `json:"overrideReason"`

	InvokerEnrollmentID string `json:"invokerEnrollmentID"`
	InvokerMSP          string `json:"invokerMSP"`
	InvokerRole         string `json:"invokerRole"`
	InvokerCertHash     string `json:"invokerCertHash"`

	Timestamp int64 `json:"timestamp"`

	AccessGrantExpiresAt int64 `json:"accessGrantExpiresAt"`

	ParentDecisionID string `json:"parentDecisionID"`
	DataDestination  string `json:"dataDestination"`
	OnwardSharingOK  bool   `json:"onwardSharingOK"`

	SessionID           string `json:"sessionID"`
	SessionExpiresAt    int64  `json:"sessionExpiresAt"`
	IsSessionBound      bool   `json:"isSessionBound"`
	SessionRejectReason string `json:"sessionRejectReason"`
}

type OnwardSharingRecord struct {
	SharingID        string `json:"sharingID"`
	ParentDecisionID string `json:"parentDecisionID"`
	RegisteredBy     string `json:"registeredBy"`
	NewRecipient     string `json:"newRecipient"`
	Basis            string `json:"basis"`
	Timestamp        int64  `json:"timestamp"`
	TxID             string `json:"txID"`
}

func clean(s string) string {
	return strings.TrimSpace(s)
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func normalizeUpper(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func decisionKey(requestID string) string {
	return "ACCESS_" + clean(requestID)
}

const correctionAuditPrefix = "CORRECTION_"

func correctionAuditKey(requestID string) string {
	return "ACCESS_" + correctionAuditPrefix + clean(requestID)
}

func (d *DataAccessContract) writeReadAudit(
	ctx contractapi.TransactionContextInterface,
	subject string,
) {
	role, err := getRole(ctx)
	if err != nil || (role != RoleComplianceAdmin && role != RolePortalService) {
		return
	}
	enroll, _ := getEnrollmentID(ctx)
	now, _ := txUnix(ctx)
	key := "RDAUDIT_" + clean(subject) + "_" + ctx.GetStub().GetTxID()
	entry := fmt.Sprintf("action=%s subject=%q by=%q role=%q at=%d",
		ActionReadByAdmin, subject, enroll, role, now)
	_ = ctx.GetStub().PutState(key, []byte(entry))
}

func validateRequestID(requestID string) error {
	id := clean(requestID)
	if id == "" {
		return fmt.Errorf("requestID is required")
	}
	if strings.HasPrefix(strings.ToUpper(id), correctionAuditPrefix) {
		return fmt.Errorf("requestID must not begin with %s: that prefix is reserved for correction audit records", correctionAuditPrefix)
	}
	if strings.ContainsRune(id, '\x00') {
		return fmt.Errorf("requestID must not contain a null byte")
	}
	return nil
}

func patientAccessIndexKey(patientID, requestID string) string {
	return "PACCESS_" + normalize(patientID) + "_" + clean(requestID)
}

func onwardKey(sharingID string) string {
	return "ONWARD_" + clean(sharingID)
}

func getEnrollmentID(ctx contractapi.TransactionContextInterface) (string, error) {
	enroll, found, err := ctx.GetClientIdentity().GetAttributeValue("hf.EnrollmentID")
	if err != nil {
		return "", err
	}
	if !found || clean(enroll) == "" {
		return "", fmt.Errorf("enrollmentID missing")
	}
	return normalize(enroll), nil
}

func getRole(ctx contractapi.TransactionContextInterface) (string, error) {
	role, found, err := ctx.GetClientIdentity().GetAttributeValue("role")
	if err != nil {
		return "", err
	}
	if !found || clean(role) == "" {
		return "", fmt.Errorf("role missing")
	}
	r := normalize(role)
	if r == "admin" {
		return "", fmt.Errorf("legacy 'admin' role no longer accepted; use sub-roles")
	}
	return r, nil
}

func getMSP(ctx contractapi.TransactionContextInterface) (string, error) {
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", err
	}
	return clean(msp), nil
}

func getCertHash(ctx contractapi.TransactionContextInterface) (string, error) {
	b, err := ctx.GetStub().GetCreator()
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func txUnix(ctx contractapi.TransactionContextInterface) (int64, error) {
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return 0, err
	}
	return ts.Seconds, nil
}

func min64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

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

func invokeNoReturn(
	ctx contractapi.TransactionContextInterface,
	cc string,
	fn string,
	args ...string,
) error {
	fullArgs := [][]byte{[]byte(fn)}
	for _, a := range args {
		fullArgs = append(fullArgs, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, fullArgs, channel)
	if resp.Status != 200 {
		return fmt.Errorf("%s", string(resp.Message))
	}
	return nil
}

func stripJSONString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func (d *DataAccessContract) validateRequesterRegistration(
	ctx contractapi.TransactionContextInterface,
	requesterID string,
) (bool, error) {
	return invokeBool(ctx, registrationCC, "IsParticipantActive", requesterID)
}

func (d *DataAccessContract) validateRequesterCanInitiateEmergency(
	ctx contractapi.TransactionContextInterface,
	requesterID string,
) (bool, error) {
	return invokeBool(ctx, registrationCC, "CanInitiateEmergency", requesterID)
}

func (d *DataAccessContract) validateReference(
	ctx contractapi.TransactionContextInterface,
	referenceID string,
	requesterID string,
	patientID string,
	purpose string,
	dataCategory string,
) (bool, error) {
	if clean(dataCategory) != "" {
		return invokeBool(
			ctx,
			endorsementCC,
			"ValidateEndorsementWithCategory",
			referenceID, requesterID, patientID, purpose, dataCategory,
		)
	}
	return invokeBool(
		ctx,
		endorsementCC,
		"ValidateEndorsementForParticipantPatientAndPurpose",
		referenceID, requesterID, patientID, purpose,
	)
}

func (d *DataAccessContract) validateConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	requesterID string,
	patientID string,
	purpose string,
	dataCategory string,
) (bool, string, string, error) {
	rawStatus, err := invokeString(
		ctx, consentCC, "GetConsentStatus",
		consentID, requesterID, purpose, dataCategory,
	)
	if err != nil {
		return false, "", "", err
	}
	status := normalizeUpper(stripJSONString(rawStatus))

	if status == "PENDING" {
		return false, status, "", nil
	}
	if status != "APPROVED" {
		return false, status, "", nil
	}

	consentPatientIDRaw, err := invokeString(ctx, consentCC, "GetConsentPatientID", consentID)
	if err != nil {
		return false, "", "", err
	}

	if normalize(stripJSONString(consentPatientIDRaw)) != normalize(patientID) {
		return false, "PATIENT_BINDING_MISMATCH", "", nil
	}

	lawfulBasisRaw, _ := invokeString(ctx, consentCC, "GetConsentLawfulBasis", consentID)
	lawfulBasis := stripJSONString(lawfulBasisRaw)

	return true, status, lawfulBasis, nil
}

func (d *DataAccessContract) getHealthState(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (string, error) {
	raw, err := invokeString(ctx, emergencyGovernanceCC, "GetHealthState", patientID)
	if err != nil {
		return "", err
	}
	return stripJSONString(raw), nil
}

func (d *DataAccessContract) validateEmergencyDecision(
	ctx contractapi.TransactionContextInterface,
	emergencyDecisionRequestID string,
	patientID string,
) (bool, error) {
	return invokeBool(ctx, emergencyGovernanceCC, "IsEmergencyApprovedForPatient", emergencyDecisionRequestID, patientID)
}

func (d *DataAccessContract) validateEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	patientID string,
	requesterID string,
	dataCategory string,
) (string, int64, error) {
	raw, err := invokeString(
		ctx, emergencyGovernanceCC, "IsEmergencySessionActive",
		sessionID, patientID, requesterID, dataCategory,
	)
	if err != nil {
		return "", 0, err
	}
	status := normalizeUpper(stripJSONString(raw))
	if status != SessionStatusValid {
		return status, 0, nil
	}

	sraw, err := invokeString(ctx, emergencyGovernanceCC, "GetEmergencySession", sessionID)
	if err != nil {
		return "", 0, fmt.Errorf("session bounds lookup failed: %v", err)
	}
	var sv struct {
		HardExpiryAt int64 `json:"hardExpiryAt"`
	}
	if err := json.Unmarshal([]byte(sraw), &sv); err != nil {
		return "", 0, fmt.Errorf("malformed GetEmergencySession response: %v", err)
	}
	return status, sv.HardExpiryAt, nil
}

func (d *DataAccessContract) RequestAccess(
	ctx contractapi.TransactionContextInterface,
	requestID string,
	requesterID string,
	patientID string,
	purpose string,
	dataCategory string,
	consentID string,
	referenceID string,
	emergencyDecisionRequestID string,
	sessionID string,
) (bool, error) {
	requestID = clean(requestID)
	requesterID = normalize(requesterID)
	patientID = clean(patientID)
	purpose = normalize(purpose)
	dataCategory = normalize(dataCategory)
	sessionID = clean(sessionID)

	if requestID == "" || requesterID == "" || patientID == "" || purpose == "" {
		return false, fmt.Errorf("missing required fields")
	}

	if err := validateRequestID(requestID); err != nil {
		return false, err
	}

	role, err := getRole(ctx)
	if err != nil {
		return false, err
	}
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return false, err
	}

	if normalize(requesterID) != normalize(enrollmentID) {
		return false, fmt.Errorf("identity mismatch: admin-as-requester is rejected")
	}

	existing, err := ctx.GetStub().GetState(decisionKey(requestID))
	if err != nil {
		return false, err
	}
	if existing != nil {
		return false, fmt.Errorf("requestID %s already has an access decision", requestID)
	}

	msp, err := getMSP(ctx)
	if err != nil {
		return false, err
	}
	certHash, err := getCertHash(ctx)
	if err != nil {
		return false, err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return false, err
	}

	patientOK, err := invokeBool(ctx, patientCC, "ValidatePatientForAccess", patientID)
	if err != nil {
		return false, fmt.Errorf("patient validation failed: %v", err)
	}
	if !patientOK {
		return false, fmt.Errorf("patient not available for access")
	}

	requesterRegistered, err := d.validateRequesterRegistration(ctx, requesterID)
	if err != nil {
		return false, err
	}
	if !requesterRegistered && clean(referenceID) == "" {
		return false, fmt.Errorf("unregistered requester requires reference")
	}

	healthState, err := d.getHealthState(ctx, patientID)
	if err != nil {
		return false, err
	}
	healthState = strings.ToUpper(clean(healthState))

	approved := false
	reason := ""
	lawfulBasis := ""
	grantExpiresAt := int64(0)
	isSessionBound := false
	sessionRejectReason := ""

	sessionExpiresAt := int64(0)

	switch healthState {
	case HealthCritical:

		if sessionID != "" {
			status, sessionHardExpiry, err := d.validateEmergencySession(ctx, sessionID, patientID, requesterID, dataCategory)
			if err != nil {
				return false, fmt.Errorf("session validation failed: %v", err)
			}
			if status == SessionStatusValid {
				approved = true
				reason = "session-bound CRITICAL access"
				lawfulBasis = "vital_interests"

				grantExpiresAt = now + criticalAccessTTL
				if sessionHardExpiry > 0 {
					grantExpiresAt = min64(grantExpiresAt, sessionHardExpiry)
				}
				sessionExpiresAt = sessionHardExpiry
				isSessionBound = true

				break
			}
			sessionRejectReason = status
		}

		authorisedClinician, err := d.validateRequesterCanInitiateEmergency(ctx, requesterID)
		if err != nil {
			return false, err
		}
		if authorisedClinician {
			approved = true
			reason = "critical emergency access"
			lawfulBasis = "vital_interests"
			grantExpiresAt = now + criticalAccessTTL
		} else if clean(referenceID) != "" {
			refOK, err := d.validateReference(ctx, referenceID, requesterID, patientID, purpose, dataCategory)
			if err != nil {
				return false, err
			}
			if refOK {
				approved = true
				reason = "critical emergency access (endorsement)"
				lawfulBasis = "vital_interests"
				grantExpiresAt = now + criticalAccessTTL
			} else {
				reason = "critical access denied: endorsement invalid"
			}
		} else {
			reason = "critical access denied: not an authorised clinician and no endorsement"
		}
		if sessionRejectReason != "" {
			reason = reason + " (session rejected: " + sessionRejectReason + ")"
		}

		if approved && !isSessionBound {
			_ = invokeNoReturn(ctx, emergencyGovernanceCC, "NotifyCriticalAccess",
				patientID, requesterID, reason)
		}

	case HealthEmergencyUnconscious:

		if sessionID != "" {
			status, sessionHardExpiry, err := d.validateEmergencySession(ctx, sessionID, patientID, requesterID, dataCategory)
			if err != nil {
				return false, fmt.Errorf("session validation failed: %v", err)
			}
			if status == SessionStatusValid {
				approved = true
				reason = "session-bound EMERGENCY_UNCONSCIOUS access"
				lawfulBasis = "vital_interests"

				grantExpiresAt = now + emergencyUnconsciousAccessTTL
				if sessionHardExpiry > 0 {
					grantExpiresAt = min64(grantExpiresAt, sessionHardExpiry)
				}
				sessionExpiresAt = sessionHardExpiry
				isSessionBound = true
				break
			}
			sessionRejectReason = status
		}

		if clean(referenceID) != "" {
			refOK, err := d.validateReference(ctx, referenceID, requesterID, patientID, purpose, dataCategory)
			if err != nil {
				return false, err
			}
			if !refOK {
				reason = "reference invalid"
				break
			}
		}
		ok, err := d.validateEmergencyDecision(ctx, emergencyDecisionRequestID, patientID)
		if err != nil {
			return false, err
		}
		if ok {
			approved = true
			reason = "emergency-governance approved"
			lawfulBasis = "vital_interests"
			grantExpiresAt = now + emergencyUnconsciousAccessTTL
		} else {
			reason = "emergency-governance rejected"
		}
		if sessionRejectReason != "" {
			reason = reason + " (session rejected: " + sessionRejectReason + ")"
		}

	case HealthNormal, HealthEmergencyConscious:

		if sessionID != "" {
			sessionRejectReason = "SESSION_NOT_APPLICABLE_TO_HEALTH_STATE"
		}

		referralOK := true
		if clean(referenceID) != "" {
			ok, err := d.validateReference(ctx, referenceID, requesterID, patientID, purpose, dataCategory)
			if err != nil {
				return false, err
			}
			if !ok {
				referralOK = false
				reason = "referral endorsement invalid"
			}
		}
		if referralOK {
			if clean(consentID) == "" {
				reason = "consent required"
			} else {
				ok, status, basis, err := d.validateConsent(ctx, consentID, requesterID, patientID, purpose, dataCategory)
				if err != nil {
					return false, err
				}
				if ok {
					approved = true
					lawfulBasis = basis
					grantExpiresAt = now + consentAccessTTL
					if clean(referenceID) != "" {
						reason = "consent approved (with referral endorsement)"
					} else {
						reason = "consent approved"
					}
				} else {
					reason = "consent " + strings.ToLower(status)
				}
			}
		}

	default:
		return false, fmt.Errorf("invalid health state: %s", healthState)
	}

	overrideUsed := approved &&
		(healthState == HealthCritical || healthState == HealthEmergencyUnconscious)
	overrideReason := ""
	if overrideUsed {
		overrideReason = reason
	}

	rec := DataAccessDecisionRecord{
		RequestID:                  requestID,
		RequesterID:                requesterID,
		PatientID:                  patientID,
		Purpose:                    purpose,
		DataCategory:               dataCategory,
		HealthState:                healthState,
		ConsentID:                  consentID,
		ReferenceID:                referenceID,
		EmergencyDecisionRequestID: emergencyDecisionRequestID,
		LawfulBasis:                lawfulBasis,
		Approved:                   approved,
		Reason:                     reason,
		OverrideUsed:               overrideUsed,
		OverrideReason:             overrideReason,
		InvokerEnrollmentID:        enrollmentID,
		InvokerMSP:                 msp,
		InvokerRole:                role,
		InvokerCertHash:            certHash,
		Timestamp:                  now,
		AccessGrantExpiresAt:       grantExpiresAt,
		OnwardSharingOK:            false,
		SessionID:                  sessionID,
		SessionExpiresAt:           sessionExpiresAt,
		IsSessionBound:             isSessionBound,
		SessionRejectReason:        sessionRejectReason,
	}

	b, err := json.Marshal(rec)
	if err != nil {
		return false, err
	}
	if err := ctx.GetStub().PutState(decisionKey(requestID), b); err != nil {
		return false, err
	}
	if err := ctx.GetStub().PutState(patientAccessIndexKey(patientID, requestID), []byte(requestID)); err != nil {
		return false, err
	}
	return approved, nil
}

func (d *DataAccessContract) ReindexAccessDecisionForPatient(
	ctx contractapi.TransactionContextInterface,
	requestID string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if !isAdminRole(role) {
		return fmt.Errorf("unauthorized: admin role required")
	}
	b, err := ctx.GetStub().GetState(decisionKey(requestID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("decision not found")
	}
	var rec DataAccessDecisionRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}
	return ctx.GetStub().PutState(patientAccessIndexKey(rec.PatientID, requestID), []byte(requestID))
}

func (d *DataAccessContract) CorrectDataCategory(
	ctx contractapi.TransactionContextInterface,
	requestID string,
	newDataCategory string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if !isAdminRole(role) {
		return fmt.Errorf("unauthorized: admin role required")
	}
	newDataCategory = normalize(newDataCategory)
	if newDataCategory == "" {
		return fmt.Errorf("newDataCategory required")
	}

	if err := validateRequestID(requestID); err != nil {
		return err
	}

	b, err := ctx.GetStub().GetState(decisionKey(requestID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("decision not found")
	}
	var rec DataAccessDecisionRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}

	oldDataCategory := rec.DataCategory
	rec.DataCategory = newDataCategory

	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(decisionKey(requestID), out); err != nil {
		return err
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	auditKey := correctionAuditKey(requestID)
	auditEntry := fmt.Sprintf("old=%q new=%q by=%q at=%d", oldDataCategory, newDataCategory, enrollmentID, now)
	return ctx.GetStub().PutState(auditKey, []byte(auditEntry))
}

func (d *DataAccessContract) ListAccessDecisionsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*DataAccessDecisionRecord, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		caller, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if caller != normalize(patientID) {
			return nil, fmt.Errorf("unauthorized")
		}
	}
	d.writeReadAudit(ctx, "patient:"+normalize(patientID))

	iter, err := ctx.GetStub().GetStateByRange(
		"PACCESS_"+normalize(patientID)+"_",
		"PACCESS_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*DataAccessDecisionRecord{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		requestID := string(res.Value)
		b, err := ctx.GetStub().GetState(decisionKey(requestID))
		if err != nil || b == nil {
			continue
		}
		var rec DataAccessDecisionRecord
		if err := json.Unmarshal(b, &rec); err != nil {
			continue
		}

		if normalize(rec.PatientID) != normalize(patientID) {
			continue
		}
		out = append(out, &rec)
	}
	return out, nil
}

func (d *DataAccessContract) RegisterOnwardSharing(
	ctx contractapi.TransactionContextInterface,
	sharingID string,
	parentDecisionID string,
	newRecipient string,
	basis string,
) error {
	sharingID = clean(sharingID)
	parentDecisionID = clean(parentDecisionID)
	newRecipient = normalize(newRecipient)
	basis = clean(basis)

	if sharingID == "" || parentDecisionID == "" || newRecipient == "" || basis == "" {
		return fmt.Errorf("missing required fields")
	}

	parentB, err := ctx.GetStub().GetState(decisionKey(parentDecisionID))
	if err != nil {
		return err
	}
	if parentB == nil {
		return fmt.Errorf("parent decision not found")
	}
	var parent DataAccessDecisionRecord
	if err := json.Unmarshal(parentB, &parent); err != nil {
		return err
	}
	if !parent.Approved {
		return fmt.Errorf("parent decision was not approved")
	}

	if !parent.OnwardSharingOK {
		return fmt.Errorf("onward sharing is not enabled in this version (parent decision does not permit onward sharing)")
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	if enroll != normalize(parent.RequesterID) {
		return fmt.Errorf("only the original requester may register onward sharing")
	}

	existing, err := ctx.GetStub().GetState(onwardKey(sharingID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("sharingID %s is already registered", sharingID)
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	rec := OnwardSharingRecord{
		SharingID:        sharingID,
		ParentDecisionID: parentDecisionID,
		RegisteredBy:     enroll,
		NewRecipient:     newRecipient,
		Basis:            basis,
		Timestamp:        now,
		TxID:             ctx.GetStub().GetTxID(),
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(onwardKey(sharingID), b)
}

func (d *DataAccessContract) GetAccessDecision(
	ctx contractapi.TransactionContextInterface,
	requestID string,
) (*DataAccessDecisionRecord, error) {
	b, err := ctx.GetStub().GetState(decisionKey(requestID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("decision not found")
	}
	var rec DataAccessDecisionRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}

	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		caller, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if caller != normalize(rec.PatientID) && caller != normalize(rec.RequesterID) {
			return nil, fmt.Errorf("unauthorized")
		}
	}
	d.writeReadAudit(ctx, rec.RequestID)
	return &rec, nil
}

func main() {
	cc, err := contractapi.NewChaincode(new(DataAccessContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
