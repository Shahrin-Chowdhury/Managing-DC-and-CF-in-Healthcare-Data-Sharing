package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type EmergencyGovernanceContract struct {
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

const (
	channel        = "mychannel"
	patientCC      = "patient_id"
	registrationCC = "registration"

	HealthNormal               = "NORMAL"
	HealthEmergencyConscious   = "EMERGENCY_CONSCIOUS"
	HealthEmergencyUnconscious = "EMERGENCY_UNCONSCIOUS"
	HealthCritical             = "CRITICAL"

	DecisionApproved = "APPROVED"
	DecisionRejected = "REJECTED"
	DecisionPending  = "PENDING"
	DecisionExpired  = "EXPIRED"

	healthStateReviewThresholdSeconds int64 = 7200

	SessionStatusOpen      = "OPEN"
	SessionStatusSuspended = "SUSPENDED"
	SessionStatusClosed    = "CLOSED"
	SessionStatusExpired   = "EXPIRED"

	ClinicianRoleLead       = "lead"
	ClinicianRoleCoAttester = "co_attester"
	ClinicianRoleActive     = "active"

	defaultMaxDurationHours  int64 = 24
	absoluteMaxDurationHours int64 = 72

	reAffirmIntervalSeconds         int64 = 30
	reAffirmGraceSeconds            int64 = 5
	maxConcurrentSessionsPerPatient       = 3

	SessionValid                = "VALID"
	SessionNotFound             = "NOT_FOUND"
	SessionNotOpen              = "NOT_OPEN"
	SessionHardExpired          = "HARD_EXPIRED"
	SessionReAffirmDue          = "REAFFIRM_DUE"
	SessionClinicianNotOnRoster = "CLINICIAN_NOT_ON_ROSTER"
	SessionClinicianLostAuth    = "CLINICIAN_LOST_AUTHORITY"
	SessionStateDegraded        = "PATIENT_STATE_DEGRADED"
	SessionCategoryOutOfScope   = "CATEGORY_OUT_OF_SCOPE"
	SessionPatientMismatch      = "PATIENT_MISMATCH"

	ActionRegisterGovernance   = "REGISTER_GOVERNANCE"
	ActionUpdateGovernance     = "UPDATE_GOVERNANCE"
	ActionNotifyContact        = "NOTIFY_CONTACT"
	ActionUpdateHealthState    = "UPDATE_HEALTH_STATE"
	ActionCreateDecision       = "CREATE_DECISION"
	ActionDecideEmergency      = "DECIDE_EMERGENCY"
	ActionDecideEmergencyAdHoc = "DECIDE_EMERGENCY_AD_HOC"
	ActionReadByAdmin          = "READ_BY_ADMIN"
	ActionCriticalNotification = "CRITICAL_NOTIFICATION"
	ActionOpenSession          = "OPEN_SESSION"
	ActionCloseSession         = "CLOSE_SESSION"
	ActionReAffirmSession      = "REAFFIRM_SESSION"
	ActionExtendSession        = "EXTEND_SESSION"
	ActionSuspendSession       = "SUSPEND_SESSION"
	ActionResumeSession        = "RESUME_SESSION"
	ActionAddClinician         = "ADD_CLINICIAN"
	ActionRemoveClinician      = "REMOVE_CLINICIAN"
	ActionPromoteClinician     = "PROMOTE_CLINICIAN"
	ActionForceCloseSession    = "FORCE_CLOSE_SESSION"

	ActionExtendEmergencySession       = "EXTEND_EMERGENCY_SESSION"
	pendingActionTTLSeconds      int64 = 86400
	requiredApprovals                  = 2
	PendingActionPending               = "PENDING"
	PendingActionExecuted              = "EXECUTED"
	PendingActionRejected              = "REJECTED"
	PendingActionExpired               = "EXPIRED"
	ApprovalApprove                    = "APPROVE"
	ApprovalReject                     = "REJECT"
)

func validHealthState(s string) bool {
	s = normalizeUpper(s)
	return s == HealthNormal ||
		s == HealthEmergencyConscious ||
		s == HealthEmergencyUnconscious ||
		s == HealthCritical
}

type EmergencyGovernanceRecord struct {
	PatientID string `json:"patientID"`

	AuthorizedClinicianID string `json:"authorizedClinicianID"`

	EmergencyContactID string `json:"emergencyContactID"`

	Active bool `json:"active"`

	HealthState string `json:"healthState"`

	HealthStateSetAt int64 `json:"healthStateSetAt"`

	Version int64 `json:"version"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`

	LastStateChangeReason string `json:"lastStateChangeReason"`
	LastStateChangeBy     string `json:"lastStateChangeBy"`

	MedicalProxyEmergencyEnabled bool `json:"medicalProxyEmergencyEnabled"`
}

type EmergencyDecision struct {
	RequestID string `json:"requestID"`
	PatientID string `json:"patientID"`

	ClinicianDecision  string `json:"clinicianDecision"`
	FamilyConsultation string `json:"familyConsultation"`
	ProxyDecision      string `json:"proxyDecision"`

	FinalStatus  string `json:"finalStatus"`
	AuthorizedBy string `json:"authorizedBy"`

	ExpiresAt int64 `json:"expiresAt"`

	Version int64 `json:"version"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
}

type EmergencyGovernanceAudit struct {
	AuditID   string `json:"auditID"`
	PatientID string `json:"patientID"`
	Action    string `json:"action"`

	InvokerEnrollmentID string `json:"invokerEnrollmentID"`
	InvokerMSP          string `json:"invokerMSP"`
	InvokerRole         string `json:"invokerRole"`
	InvokerCertHash     string `json:"invokerCertHash"`

	Timestamp int64  `json:"timestamp"`
	Details   string `json:"details"`
	TxID      string `json:"txID"`
}

type HealthStateOverrideEvent struct {
	PatientID     string `json:"patientID"`
	PreviousState string `json:"previousState"`
	NewState      string `json:"newState"`
	DeclaredBy    string `json:"declaredBy"`
	Reason        string `json:"reason"`
	Timestamp     int64  `json:"timestamp"`
}

type HealthStateReviewDueEvent struct {
	PatientID         string `json:"patientID"`
	CurrentState      string `json:"currentState"`
	StateSetAt        int64  `json:"stateSetAt"`
	StateAgeSeconds   int64  `json:"stateAgeSeconds"`
	ThresholdSeconds  int64  `json:"thresholdSeconds"`
	LastStateChangeBy string `json:"lastStateChangeBy"`
	CheckedBy         string `json:"checkedBy"`
	Timestamp         int64  `json:"timestamp"`
}

type CriticalAccessNotificationEvent struct {
	PatientID          string `json:"patientID"`
	EmergencyContactID string `json:"emergencyContactID"`
	ClinicianID        string `json:"clinicianID"`
	SessionID          string `json:"sessionID"`
	Reason             string `json:"reason"`
	Timestamp          int64  `json:"timestamp"`
}

type EmergencySession struct {
	SessionID string `json:"sessionID"`
	PatientID string `json:"patientID"`

	LeadClinicianID string `json:"leadClinicianID"`
	CoAttesterID    string `json:"coAttesterID"`

	ActiveClinicians []ClinicianRosterEntry `json:"activeClinicians"`

	AllowedDataCategories []string `json:"allowedDataCategories"`

	ScopeJustification string `json:"scopeJustification"`

	Status string `json:"status"`

	OpenedAt    int64 `json:"openedAt"`
	ClosedAt    int64 `json:"closedAt"`
	SuspendedAt int64 `json:"suspendedAt"`

	MaxDurationCap      int64 `json:"maxDurationCap"`
	HardExpiryAt        int64 `json:"hardExpiryAt"`
	AbsoluteMaxExpiryAt int64 `json:"absoluteMaxExpiryAt"`

	LastReAffirmedAt          int64  `json:"lastReAffirmedAt"`
	LastReAffirmedBy          string `json:"lastReAffirmedBy"`
	NextReAffirmationDueAt    int64  `json:"nextReAffirmationDueAt"`
	ReAffirmationCount        int64  `json:"reAffirmationCount"`
	ReAffirmationGraceSeconds int64  `json:"reAffirmationGraceSeconds"`

	ExtensionCount int64  `json:"extensionCount"`
	LastExtendedBy string `json:"lastExtendedBy"`
	LastExtendedAt int64  `json:"lastExtendedAt"`

	ClosureSummary string `json:"closureSummary"`
	ClosedBy       string `json:"closedBy"`

	Version int64 `json:"version"`
}

type ClinicianRosterEntry struct {
	ClinicianID string `json:"clinicianID"`
	Role        string `json:"role"`
	IsDeputy    bool   `json:"isDeputy"`
	AddedAt     int64  `json:"addedAt"`
	AddedBy     string `json:"addedBy"`
	RemovedAt   int64  `json:"removedAt"`
	RemovedBy   string `json:"removedBy"`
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

func clean(s string) string {
	return strings.TrimSpace(s)
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func normalizeUpper(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func validDecision(s string) bool {
	s = normalizeUpper(s)
	return s == DecisionApproved || s == DecisionRejected
}

func txUnix(ctx contractapi.TransactionContextInterface) (int64, error) {
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return 0, err
	}
	return ts.Seconds, nil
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

func getMSP(ctx contractapi.TransactionContextInterface) (string, error) {
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", err
	}
	return clean(msp), nil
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

func getCertHash(ctx contractapi.TransactionContextInterface) (string, error) {
	b, err := ctx.GetStub().GetCreator()
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func invokeBool(
	ctx contractapi.TransactionContextInterface,
	cc string,
	fn string,
	args ...string,
) (bool, error) {
	full := [][]byte{[]byte(fn)}
	for _, a := range args {
		full = append(full, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, full, channel)
	if resp.Status != 200 {
		return false, fmt.Errorf("%s.%s failed: %s", cc, fn, resp.Message)
	}
	return strings.EqualFold(strings.Trim(string(resp.Payload), "\" "), "true"), nil
}

func invokeString(
	ctx contractapi.TransactionContextInterface,
	cc string,
	fn string,
	args ...string,
) (string, error) {
	full := [][]byte{[]byte(fn)}
	for _, a := range args {
		full = append(full, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, full, channel)
	if resp.Status != 200 {
		return "", fmt.Errorf("%s.%s failed: %s", cc, fn, resp.Message)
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

func verifyOnBehalfOfClinicianAuthority(ctx contractapi.TransactionContextInterface, onBehalfOf string) error {
	claimedRole, err := invokeString(ctx, registrationCC, "GetParticipantRolePublic", onBehalfOf)
	if err != nil {
		return fmt.Errorf("could not verify onBehalfOf role: %v", err)
	}
	if normalize(stripJSONString(claimedRole)) != RoleAuthorizedClinician {
		return fmt.Errorf("onBehalfOf party does not hold authorized_clinician role")
	}
	auth, err := hasEmergencyAuthority(ctx, onBehalfOf)
	if err != nil {
		return fmt.Errorf("onBehalfOf authority check failed: %v", err)
	}
	if !auth {
		return fmt.Errorf("onBehalfOf party does not currently hold emergency authority")
	}
	return nil
}

func verifyOnBehalfOfEmergencyAdmin(ctx contractapi.TransactionContextInterface, onBehalfOf string) error {
	claimedRole, err := invokeString(ctx, registrationCC, "GetParticipantRolePublic", onBehalfOf)
	if err != nil {
		return fmt.Errorf("could not verify onBehalfOf role: %v", err)
	}
	if normalize(stripJSONString(claimedRole)) != RoleEmergencyAdmin {
		return fmt.Errorf("onBehalfOf party does not hold emergency_admin role")
	}
	return nil
}

func hasEmergencyAuthority(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (bool, error) {
	return invokeBool(ctx, registrationCC, "CanInitiateEmergency", participantID)
}

func requireClinicianOrEmergencyAdmin(ctx contractapi.TransactionContextInterface) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RoleEmergencyAdmin {
		return nil
	}
	if role != RoleAuthorizedClinician {
		return fmt.Errorf("authorized_clinician or emergency_admin required (admin bypass removed)")
	}
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	auth, err := hasEmergencyAuthority(ctx, caller)
	if err != nil {
		return fmt.Errorf("clinician authority check failed: %v", err)
	}
	if !auth {
		return fmt.Errorf("authorised-clinician authority required")
	}
	return nil
}

func containsString(list []string, target string) bool {
	t := normalize(target)
	for _, v := range list {
		if normalize(v) == t {
			return true
		}
	}
	return false
}

func emergencyGovernanceKey(patientID string) string {
	return "EMERGENCY_GOV_" + clean(patientID)
}

func decisionKey(requestID string) string {
	return "DECISION_" + clean(requestID)
}

func auditKey(patientID, txID, action string) string {
	return "EMGAUDIT_" + normalize(patientID) + "_" + clean(txID) + "_" + normalize(action)
}

func sessionKey(sessionID string) string {
	return "EMGSESSION_" + clean(sessionID)
}

func patientSessionIndexKey(patientID, sessionID string) string {
	return "PSESS_" + normalize(patientID) + "_" + clean(sessionID)
}

func decisionPatientIndexKey(patientID, requestID string) string {
	return "PDECISION_" + normalize(patientID) + "_" + clean(requestID)
}

func pendingActionKey(actionID string) string {
	return "PENDING_" + clean(actionID)
}

func (c *EmergencyGovernanceContract) writeAudit(
	ctx contractapi.TransactionContextInterface,
	patientID, action, details string,
) error {
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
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
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}
	txID := ctx.GetStub().GetTxID()
	a := EmergencyGovernanceAudit{
		AuditID:             txID + ":" + action,
		PatientID:           normalize(patientID),
		Action:              normalizeUpper(action),
		InvokerEnrollmentID: enroll,
		InvokerMSP:          msp,
		InvokerRole:         role,
		InvokerCertHash:     certHash,
		Timestamp:           now,
		Details:             clean(details),
		TxID:                txID,
	}
	key := auditKey(patientID, txID, action)
	existing, err := ctx.GetStub().GetState(key)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("audit collision: key already exists")
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(key, b)
}

func (c *EmergencyGovernanceContract) getEmergencyGovernance(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (*EmergencyGovernanceRecord, error) {
	b, err := ctx.GetStub().GetState(emergencyGovernanceKey(patientID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("emergency governance record not found")
	}
	var rec EmergencyGovernanceRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (c *EmergencyGovernanceContract) getDecision(
	ctx contractapi.TransactionContextInterface,
	requestID string,
) (*EmergencyDecision, error) {
	b, err := ctx.GetStub().GetState(decisionKey(requestID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("decision not found")
	}
	var d EmergencyDecision
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func (c *EmergencyGovernanceContract) saveDecision(
	ctx contractapi.TransactionContextInterface,
	d *EmergencyDecision,
) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(decisionKey(d.RequestID), b)
}

func (c *EmergencyGovernanceContract) getSession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
) (*EmergencySession, error) {
	b, err := ctx.GetStub().GetState(sessionKey(sessionID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("session not found")
	}
	var s EmergencySession
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (c *EmergencyGovernanceContract) saveSession(
	ctx contractapi.TransactionContextInterface,
	s *EmergencySession,
) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(sessionKey(s.SessionID), b)
}

func (c *EmergencyGovernanceContract) RegisterEmergencyGovernance(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	authorizedClinicianID string,
	emergencyContactID string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != RolePatient && role != RoleIdentityAdmin && role != RolePortalService {
		return fmt.Errorf("only patient, identity_admin, or the portal service can register emergency governance")
	}

	patientID = clean(patientID)
	authorizedClinicianID = normalize(authorizedClinicianID)
	emergencyContactID = normalize(emergencyContactID)

	if patientID == "" || authorizedClinicianID == "" || emergencyContactID == "" {
		return fmt.Errorf("missing required fields")
	}

	if role == RoleIdentityAdmin || role == RolePortalService {
		exists, err := invokeBool(ctx, patientCC, "VerifyPatientId", patientID)
		if err != nil {
			return fmt.Errorf("invalid patient: %v", err)
		}
		if !exists {
			return fmt.Errorf("invalid patient")
		}
	} else {
		owner, err := invokeBool(ctx, patientCC, "IsPatientOwner", patientID)
		if err != nil {
			return err
		}
		if !owner {
			isRep, err := invokeBool(ctx, patientCC, "IsPatientRepresentative", patientID, "manage_governance")
			if err != nil {
				return err
			}
			if !isRep {
				return fmt.Errorf("not patient owner or active guardian")
			}
		}
	}

	existing, err := ctx.GetStub().GetState(emergencyGovernanceKey(patientID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("emergency governance record already exists")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	if clean(authorizedClinicianID) != "" {
		clinOK, cerr := hasEmergencyAuthority(ctx, authorizedClinicianID)
		if cerr != nil {
			return fmt.Errorf("authorised clinician check failed: %v", cerr)
		}
		if !clinOK {
			return fmt.Errorf("authorizedClinicianID %s does not hold emergency authority", authorizedClinicianID)
		}
	}

	rec := EmergencyGovernanceRecord{
		PatientID:             patientID,
		AuthorizedClinicianID: authorizedClinicianID,
		EmergencyContactID:    emergencyContactID,
		Active:                true,
		HealthState:           HealthNormal,
		HealthStateSetAt:      now,
		Version:               1,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(emergencyGovernanceKey(patientID), b); err != nil {
		return err
	}
	return c.writeAudit(ctx, patientID, ActionRegisterGovernance,
		fmt.Sprintf("clinician=%s contact=%s", authorizedClinicianID, emergencyContactID))
}

func (c *EmergencyGovernanceContract) UpdateEmergencyGovernance(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	newAuthorizedClinicianID string,
	newEmergencyContactID string,
	reason string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != RolePatient && role != RoleIdentityAdmin && role != RolePortalService {
		return fmt.Errorf("only patient, identity_admin, or the portal service can update emergency governance")
	}

	patientID = clean(patientID)
	newAuthorizedClinicianID = normalize(newAuthorizedClinicianID)
	newEmergencyContactID = normalize(newEmergencyContactID)
	reason = clean(reason)

	if patientID == "" {
		return fmt.Errorf("patientID required")
	}
	if newAuthorizedClinicianID == "" && newEmergencyContactID == "" {
		return fmt.Errorf("nothing to update: provide a new authorizedClinicianID and/or emergencyContactID")
	}

	if role == RoleIdentityAdmin || role == RolePortalService {
		exists, err := invokeBool(ctx, patientCC, "VerifyPatientId", patientID)
		if err != nil {
			return fmt.Errorf("invalid patient: %v", err)
		}
		if !exists {
			return fmt.Errorf("invalid patient")
		}
	} else {
		owner, err := invokeBool(ctx, patientCC, "IsPatientOwner", patientID)
		if err != nil {
			return err
		}
		if !owner {
			isRep, err := invokeBool(ctx, patientCC, "IsPatientRepresentative", patientID, "manage_governance")
			if err != nil {
				return err
			}
			if !isRep {
				return fmt.Errorf("not patient owner or active guardian")
			}
		}
	}

	rec, err := c.getEmergencyGovernance(ctx, patientID)
	if err != nil {
		return err
	}

	oldClinician := rec.AuthorizedClinicianID
	oldContact := rec.EmergencyContactID

	if newAuthorizedClinicianID != "" {
		rec.AuthorizedClinicianID = newAuthorizedClinicianID
	}
	if newEmergencyContactID != "" {
		rec.EmergencyContactID = newEmergencyContactID
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	rec.Version++
	rec.UpdatedAt = now

	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(emergencyGovernanceKey(patientID), b); err != nil {
		return err
	}
	return c.writeAudit(ctx, patientID, ActionUpdateGovernance,
		fmt.Sprintf("oldClinician=%s newClinician=%s oldContact=%s newContact=%s reason=%s",
			oldClinician, rec.AuthorizedClinicianID, oldContact, rec.EmergencyContactID, reason))
}

func (c *EmergencyGovernanceContract) GetEmergencyGovernance(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (*EmergencyGovernanceRecord, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(patientID) != enroll {
			return nil, fmt.Errorf("unauthorized")
		}
	}
	b, err := ctx.GetStub().GetState(emergencyGovernanceKey(clean(patientID)))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, nil
	}
	var rec EmergencyGovernanceRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (c *EmergencyGovernanceContract) SetMedicalProxyEmergencyEnabled(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	enabled bool,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return err
	}
	rec, err := c.getEmergencyGovernance(ctx, patientID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	rec.MedicalProxyEmergencyEnabled = enabled
	rec.Version++
	rec.UpdatedAt = now
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(emergencyGovernanceKey(patientID), b); err != nil {
		return err
	}
	return c.writeAudit(ctx, patientID, "SET_MEDICAL_PROXY_EMERGENCY",
		fmt.Sprintf("enabled=%v", enabled))
}

func (c *EmergencyGovernanceContract) UpdateHealthState(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	healthState string,
	reason string,
	onBehalfOfEnrollmentID string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RolePortalService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
		}
		if err := verifyOnBehalfOfClinicianAuthority(ctx, onBehalfOfEnrollmentID); err != nil {
			return err
		}
	} else if err := requireClinicianOrEmergencyAdmin(ctx); err != nil {
		return err
	}

	healthState = normalizeUpper(healthState)
	if !validHealthState(healthState) {
		return fmt.Errorf("invalid health state")
	}
	reason = clean(reason)
	isOverride := healthState == HealthCritical || healthState == HealthEmergencyUnconscious
	if isOverride && reason == "" {
		return fmt.Errorf("a clinical justification is required to declare %s", healthState)
	}

	var rec *EmergencyGovernanceRecord
	existing, err := ctx.GetStub().GetState(emergencyGovernanceKey(patientID))
	if err != nil {
		return err
	}
	createdByBreakGlass := false
	if existing == nil {
		if !isOverride {
			return fmt.Errorf("emergency governance record not found")
		}
		enabled, err := invokeBool(ctx, patientCC, "IsEmergencyEnabled", patientID)
		if err != nil {
			return fmt.Errorf("patient emergency-eligibility check failed: %v", err)
		}
		if !enabled {
			return fmt.Errorf("patient does not exist or does not have emergency access enabled")
		}
		rec = &EmergencyGovernanceRecord{
			PatientID:   clean(patientID),
			Active:      true,
			HealthState: HealthNormal,
		}
		createdByBreakGlass = true
	} else {
		rec, err = c.getEmergencyGovernance(ctx, patientID)
		if err != nil {
			return err
		}
	}
	declaredBy, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	if role == RolePortalService {
		declaredBy = onBehalfOfEnrollmentID
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if createdByBreakGlass {
		rec.CreatedAt = now
	}
	prevState := normalizeUpper(rec.HealthState)

	wasOverride := prevState == HealthCritical || prevState == HealthEmergencyUnconscious
	if wasOverride && !isOverride {
		if reason == "" {
			return fmt.Errorf("a clinical justification is required to stand down from %s", prevState)
		}
		openCount, err := c.countOpenSessionsForPatient(ctx, patientID)
		if err != nil {
			return err
		}
		if openCount > 0 {
			return fmt.Errorf("patient still has %d open emergency session(s); close them before standing down from %s", openCount, prevState)
		}
	}

	rec.HealthState = healthState
	rec.HealthStateSetAt = now
	rec.Version++
	rec.UpdatedAt = now
	rec.LastStateChangeReason = reason
	rec.LastStateChangeBy = declaredBy

	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(emergencyGovernanceKey(patientID), b); err != nil {
		return err
	}

	if isOverride {
		ev := HealthStateOverrideEvent{
			PatientID:     clean(patientID),
			PreviousState: prevState,
			NewState:      healthState,
			DeclaredBy:    declaredBy,
			Reason:        reason,
			Timestamp:     now,
		}
		evBytes, _ := json.Marshal(ev)
		_ = ctx.GetStub().SetEvent("HealthStateOverrideDeclared", evBytes)
	}

	auditDetail := fmt.Sprintf("prev=%s new=%s reason=%s declaredBy=%s", prevState, healthState, reason, declaredBy)
	if createdByBreakGlass {
		auditDetail += " governanceRecordCreatedByBreakGlass=true"
	}
	return c.writeAudit(ctx, patientID, ActionUpdateHealthState, auditDetail)
}

func (c *EmergencyGovernanceContract) CreateEmergencyDecision(
	ctx contractapi.TransactionContextInterface,
	requestID string,
	patientID string,
	expiresAt int64,
) error {
	if err := requireClinicianOrEmergencyAdmin(ctx); err != nil {
		return err
	}

	requestID = clean(requestID)
	patientID = clean(patientID)
	if requestID == "" || patientID == "" {
		return fmt.Errorf("missing required fields")
	}

	rec, err := c.getEmergencyGovernance(ctx, patientID)
	if err != nil {
		return err
	}
	if normalizeUpper(rec.HealthState) != HealthEmergencyUnconscious {
		return fmt.Errorf("emergency decision only allowed when patient is EMERGENCY_UNCONSCIOUS")
	}

	existing, err := ctx.GetStub().GetState(decisionKey(requestID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("decision already exists")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	maxExpiry := now + absoluteMaxDurationHours*3600
	if expiresAt <= now {
		return fmt.Errorf("expiresAt must be in the future")
	}
	if expiresAt > maxExpiry {
		return fmt.Errorf("expiresAt exceeds the maximum emergency window of %d hours", absoluteMaxDurationHours)
	}

	dec := EmergencyDecision{
		RequestID:          requestID,
		PatientID:          patientID,
		ClinicianDecision:  "",
		FamilyConsultation: "",
		ProxyDecision:      "",
		FinalStatus:        DecisionPending,
		AuthorizedBy:       "",
		ExpiresAt:          expiresAt,
		Version:            1,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := c.saveDecision(ctx, &dec); err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(decisionPatientIndexKey(patientID, requestID), []byte(requestID)); err != nil {
		return err
	}
	return c.writeAudit(ctx, patientID, ActionCreateDecision,
		fmt.Sprintf("requestID=%s expires=%d", requestID, expiresAt))
}

func (c *EmergencyGovernanceContract) DecideEmergency(
	ctx contractapi.TransactionContextInterface,
	requestID string,
	patientID string,
	decision string,
) error {
	decision = normalizeUpper(decision)
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}

	rec, err := c.getEmergencyGovernance(ctx, patientID)
	if err != nil {
		return err
	}

	if !rec.Active {
		return fmt.Errorf("emergency governance record inactive")
	}
	if normalizeUpper(rec.HealthState) != HealthEmergencyUnconscious {
		return fmt.Errorf("emergency decision only allowed in EMERGENCY_UNCONSCIOUS state")
	}

	dec, err := c.getDecision(ctx, requestID)
	if err != nil {
		return err
	}

	if clean(dec.PatientID) != clean(patientID) {
		return fmt.Errorf("emergency decision %s does not belong to patient %s", requestID, patientID)
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if dec.ExpiresAt > 0 && dec.ExpiresAt <= now {
		dec.FinalStatus = DecisionExpired
		dec.Version++
		dec.UpdatedAt = now
		_ = c.saveDecision(ctx, dec)
		return fmt.Errorf("emergency decision expired")
	}

	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	isPreRegisteredClinician := caller == normalize(rec.AuthorizedClinicianID)
	isFamily := caller == normalize(rec.EmergencyContactID)
	isAdHocClinician := false
	if !isPreRegisteredClinician && !isFamily {
		role, _ := getRole(ctx)
		if role == RoleAuthorizedClinician {
			auth, err := hasEmergencyAuthority(ctx, caller)
			if err == nil && auth {
				isAdHocClinician = true
			}
		}
	}

	isProxy := false
	if !isPreRegisteredClinician && !isFamily && !isAdHocClinician && rec.MedicalProxyEmergencyEnabled {
		ok, err := invokeBool(ctx, patientCC, "IsPatientRepresentative", patientID, "emergency_decision")
		if err != nil {
			return err
		}
		if ok {
			if normalize(caller) == normalize(patientID) {
				return fmt.Errorf("the patient cannot act as their own medical proxy for an emergency decision")
			}
			isProxy = true
		}
	}

	if !isPreRegisteredClinician && !isAdHocClinician && !isFamily && !isProxy {
		return fmt.Errorf("unauthorized: caller is not the pre-registered authorised clinician, an on-scene qualified clinician, the emergency contact, or a verified medical proxy")
	}

	isClinician := isPreRegisteredClinician || isAdHocClinician

	if isClinician {
		if isPreRegisteredClinician {
			auth, err := hasEmergencyAuthority(ctx, caller)
			if err != nil {
				return fmt.Errorf("clinician authority check failed: %v", err)
			}
			if !auth {
				return fmt.Errorf("pre-registered clinician no longer holds emergency authority")
			}
		}

		if dec.ClinicianDecision != "" {
			adHocPriorDecision := dec.AuthorizedBy != rec.AuthorizedClinicianID && dec.AuthorizedBy != ""
			if !(isPreRegisteredClinician && adHocPriorDecision) {
				return fmt.Errorf("clinician already made final decision")
			}
		}

		dec.ClinicianDecision = decision
		dec.FinalStatus = decision
		if isPreRegisteredClinician {
			dec.AuthorizedBy = rec.AuthorizedClinicianID
		} else {
			dec.AuthorizedBy = "ad_hoc_clinician:" + caller
		}
	} else if isProxy {
		dec.ProxyDecision = decision
		if dec.ClinicianDecision == "" && (now-dec.CreatedAt) > 86400 {
			dec.FinalStatus = decision
			dec.AuthorizedBy = "medical_proxy:" + caller
		}
	} else {
		dec.FamilyConsultation = decision
	}

	dec.Version++
	dec.UpdatedAt = now

	if err := c.saveDecision(ctx, dec); err != nil {
		return err
	}

	action := ActionDecideEmergency
	if isAdHocClinician {
		action = ActionDecideEmergencyAdHoc

		ev, _ := json.Marshal(map[string]interface{}{
			"requestID":              requestID,
			"patientID":              patientID,
			"adHocClinicianID":       caller,
			"preRegisteredClinician": rec.AuthorizedClinicianID,
			"decision":               decision,
			"timestamp":              now,
		})
		_ = ctx.GetStub().SetEvent("EmergencyDecisionByAdHocClinician", ev)
	}

	return c.writeAudit(ctx, patientID, action,
		fmt.Sprintf("requestID=%s decision=%s actingAs=%s finalStatus=%s",
			requestID, decision, classifyActor(isPreRegisteredClinician, isAdHocClinician, isFamily, isProxy), dec.FinalStatus))
}

func classifyActor(isPreRegistered, isAdHoc, isFamily, isProxy bool) string {
	switch {
	case isPreRegistered:
		return "pre_registered_clinician"
	case isAdHoc:
		return "ad_hoc_clinician"
	case isProxy:
		return "medical_proxy"
	case isFamily:
		return "emergency_contact"
	}
	return "unknown"
}

func (c *EmergencyGovernanceContract) IsEmergencyApproved(
	ctx contractapi.TransactionContextInterface,
	requestID string,
) (bool, error) {
	dec, err := c.getDecision(ctx, requestID)
	if err != nil {
		return false, nil
	}
	rec, err := c.getEmergencyGovernance(ctx, dec.PatientID)
	if err != nil {
		return false, nil
	}
	if normalizeUpper(rec.HealthState) != HealthEmergencyUnconscious {
		return false, nil
	}
	now, err := txUnix(ctx)
	if err != nil {
		return false, err
	}
	if dec.ExpiresAt > 0 && dec.ExpiresAt <= now {
		return false, nil
	}
	return dec.FinalStatus == DecisionApproved, nil
}

func (c *EmergencyGovernanceContract) IsEmergencyApprovedForPatient(
	ctx contractapi.TransactionContextInterface,
	requestID string,
	patientID string,
) (bool, error) {
	dec, err := c.getDecision(ctx, requestID)
	if err != nil {
		return false, nil
	}
	if clean(dec.PatientID) != clean(patientID) {
		return false, nil
	}
	return c.IsEmergencyApproved(ctx, requestID)
}

func (c *EmergencyGovernanceContract) GetHealthState(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (string, error) {
	b, err := ctx.GetStub().GetState(emergencyGovernanceKey(patientID))
	if err != nil {
		return "", err
	}
	if b == nil {
		return HealthNormal, nil
	}
	var rec EmergencyGovernanceRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return "", err
	}
	if clean(rec.HealthState) == "" {
		return HealthNormal, nil
	}
	return rec.HealthState, nil
}

func (c *EmergencyGovernanceContract) NotifyCriticalAccess(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	clinicianID string,
	reason string,
) error {
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	if caller != normalize(clinicianID) {
		return fmt.Errorf("caller may only record a critical-access notification under their own identity")
	}
	hs, err := c.GetHealthState(ctx, patientID)
	if err != nil {
		return err
	}
	hsUp := normalizeUpper(hs)
	if hsUp != HealthCritical && hsUp != HealthEmergencyUnconscious {
		return fmt.Errorf("critical-access notification only applies to a CRITICAL or EMERGENCY_UNCONSCIOUS patient (currently %s)", hs)
	}
	return c.notifyCriticalAccessInternal(ctx, patientID, clinicianID, "", reason)
}

func (c *EmergencyGovernanceContract) notifyCriticalAccessInternal(
	ctx contractapi.TransactionContextInterface,
	patientID, clinicianID, sessionID, reason string,
) error {
	patientID = clean(patientID)
	if patientID == "" {
		return fmt.Errorf("patientID required")
	}

	b, err := ctx.GetStub().GetState(emergencyGovernanceKey(patientID))
	if err != nil {
		return err
	}
	var contact string
	if b != nil {
		var rec EmergencyGovernanceRecord
		if err := json.Unmarshal(b, &rec); err == nil {
			contact = rec.EmergencyContactID
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	ev := CriticalAccessNotificationEvent{
		PatientID:          patientID,
		EmergencyContactID: contact,
		ClinicianID:        clean(clinicianID),
		SessionID:          clean(sessionID),
		Reason:             clean(reason),
		Timestamp:          now,
	}
	evBytes, _ := json.Marshal(ev)
	_ = ctx.GetStub().SetEvent("CriticalAccessNotification", evBytes)

	return c.writeAudit(ctx, patientID, ActionCriticalNotification,
		fmt.Sprintf("contact=%s clinician=%s session=%s reason=%s", contact, clinicianID, sessionID, reason))
}

func (c *EmergencyGovernanceContract) CheckHealthStateReview(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (bool, error) {
	patientID = clean(patientID)
	if patientID == "" {
		return false, fmt.Errorf("patientID required")
	}
	b, err := ctx.GetStub().GetState(emergencyGovernanceKey(patientID))
	if err != nil {
		return false, err
	}
	if b == nil {
		return false, nil
	}
	var rec EmergencyGovernanceRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return false, err
	}

	hs := normalizeUpper(rec.HealthState)
	if hs != HealthCritical && hs != HealthEmergencyUnconscious {
		return false, nil
	}
	now, err := txUnix(ctx)
	if err != nil {
		return false, err
	}

	setAt := rec.HealthStateSetAt
	if setAt == 0 {
		setAt = rec.UpdatedAt
	}
	age := now - setAt
	if age <= healthStateReviewThresholdSeconds {
		return false, nil
	}
	checkedBy, err := getEnrollmentID(ctx)
	if err != nil {
		checkedBy = ""
	}
	ev := HealthStateReviewDueEvent{
		PatientID:         rec.PatientID,
		CurrentState:      rec.HealthState,
		StateSetAt:        rec.UpdatedAt,
		StateAgeSeconds:   age,
		ThresholdSeconds:  healthStateReviewThresholdSeconds,
		LastStateChangeBy: rec.LastStateChangeBy,
		CheckedBy:         checkedBy,
		Timestamp:         now,
	}
	evBytes, err := json.Marshal(ev)
	if err != nil {
		return false, err
	}
	if err := ctx.GetStub().SetEvent("HealthStateReviewDue", evBytes); err != nil {
		return false, err
	}
	return true, nil
}

func (c *EmergencyGovernanceContract) OpenEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	patientID string,
	coAttesterID string,
	allowedDataCategoriesJSON string,
	scopeJustification string,
	maxDurationHours int64,
	onBehalfOfEnrollmentID string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != RolePortalService {
		if err := requireClinicianOrEmergencyAdmin(ctx); err != nil {
			return err
		}
	}

	sessionID = clean(sessionID)
	patientID = clean(patientID)
	coAttesterID = normalize(coAttesterID)
	scopeJustification = clean(scopeJustification)

	if sessionID == "" || patientID == "" || coAttesterID == "" || scopeJustification == "" {
		return fmt.Errorf("sessionID, patientID, coAttesterID and scopeJustification required")
	}

	lead, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	if role == RolePortalService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
		}
		if err := verifyOnBehalfOfClinicianAuthority(ctx, onBehalfOfEnrollmentID); err != nil {
			return err
		}
		lead = onBehalfOfEnrollmentID
	}
	if coAttesterID == lead {
		return fmt.Errorf("co-attester must be a distinct identity from the lead clinician")
	}

	leadAuth, err := hasEmergencyAuthority(ctx, lead)
	if err != nil {
		return fmt.Errorf("lead authority check failed: %v", err)
	}
	if !leadAuth {
		return fmt.Errorf("lead clinician does not hold emergency authority")
	}
	coAuth, err := hasEmergencyAuthority(ctx, coAttesterID)
	if err != nil {
		return fmt.Errorf("co-attester authority check failed: %v", err)
	}
	if !coAuth {
		return fmt.Errorf("co-attester does not hold emergency authority")
	}

	hs, err := c.GetHealthState(ctx, patientID)
	if err != nil {
		return err
	}
	hs = normalizeUpper(hs)
	if hs != HealthCritical && hs != HealthEmergencyUnconscious {
		return fmt.Errorf("session may only be opened when patient is CRITICAL or EMERGENCY_UNCONSCIOUS (currently %s)", hs)
	}

	openCount, err := c.countOpenSessionsForPatient(ctx, patientID)
	if err != nil {
		return err
	}
	if openCount >= maxConcurrentSessionsPerPatient {
		return fmt.Errorf("patient already has %d open sessions (max %d)", openCount, maxConcurrentSessionsPerPatient)
	}

	existing, err := ctx.GetStub().GetState(sessionKey(sessionID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("session already exists")
	}

	var categories []string
	if clean(allowedDataCategoriesJSON) != "" {
		if err := json.Unmarshal([]byte(allowedDataCategoriesJSON), &categories); err != nil {
			return fmt.Errorf("invalid allowedDataCategories JSON")
		}
		for i := range categories {
			categories[i] = normalize(categories[i])
		}
	}

	if maxDurationHours <= 0 {
		maxDurationHours = defaultMaxDurationHours
	}
	if maxDurationHours > defaultMaxDurationHours {
		maxDurationHours = defaultMaxDurationHours
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	session := EmergencySession{
		SessionID:       sessionID,
		PatientID:       patientID,
		LeadClinicianID: lead,
		CoAttesterID:    coAttesterID,
		ActiveClinicians: []ClinicianRosterEntry{
			{ClinicianID: lead, Role: ClinicianRoleLead, IsDeputy: false, AddedAt: now, AddedBy: lead},
			{ClinicianID: coAttesterID, Role: ClinicianRoleCoAttester, IsDeputy: true, AddedAt: now, AddedBy: lead},
		},
		AllowedDataCategories:     categories,
		ScopeJustification:        scopeJustification,
		Status:                    SessionStatusOpen,
		OpenedAt:                  now,
		MaxDurationCap:            maxDurationHours * 3600,
		HardExpiryAt:              now + (maxDurationHours * 3600),
		AbsoluteMaxExpiryAt:       now + (absoluteMaxDurationHours * 3600),
		NextReAffirmationDueAt:    now + reAffirmIntervalSeconds,
		ReAffirmationGraceSeconds: reAffirmGraceSeconds,
		Version:                   1,
	}

	if err := c.saveSession(ctx, &session); err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(patientSessionIndexKey(patientID, sessionID), []byte(sessionID)); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(session)
	_ = ctx.GetStub().SetEvent("EmergencySessionOpened", evBytes)

	_ = c.notifyCriticalAccessInternal(ctx, patientID, lead, sessionID,
		"emergency session opened: "+scopeJustification)

	return c.writeAudit(ctx, patientID, ActionOpenSession,
		fmt.Sprintf("sessionID=%s lead=%s coAttester=%s categories=%d maxHours=%d justification=%s",
			sessionID, lead, coAttesterID, len(categories), maxDurationHours, scopeJustification))
}

func (c *EmergencyGovernanceContract) CloseEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	summary string,
	onBehalfOfEnrollmentID string,
) error {
	summary = clean(summary)
	if summary == "" {
		return fmt.Errorf("clinical summary required at session close")
	}

	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status == SessionStatusClosed {
		return fmt.Errorf("session already closed")
	}

	caller, err := getEnrollmentID(ctx)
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
		caller = onBehalfOfEnrollmentID
	}

	authorised := false
	if role == RoleComplianceAdmin {
		authorised = true
	} else if normalize(caller) == normalize(session.LeadClinicianID) {
		authorised = true
	}
	if !authorised {
		return fmt.Errorf("only lead clinician or compliance_admin may close session")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	session.Status = SessionStatusClosed
	session.ClosedAt = now
	session.ClosedBy = caller
	session.ClosureSummary = summary
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(session)
	_ = ctx.GetStub().SetEvent("EmergencySessionClosed", evBytes)

	return c.writeAudit(ctx, session.PatientID, ActionCloseSession,
		fmt.Sprintf("sessionID=%s closedBy=%s summary=%s", sessionID, caller, summary))
}

func (c *EmergencyGovernanceContract) SuspendEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	reason string,
	onBehalfOfEnrollmentID string,
) error {
	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open (status=%s)", session.Status)
	}

	caller, err := getEnrollmentID(ctx)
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
		caller = onBehalfOfEnrollmentID
		if verifyOnBehalfOfEmergencyAdmin(ctx, onBehalfOfEnrollmentID) == nil {
			role = RoleEmergencyAdmin
		}
	}
	if role != RoleEmergencyAdmin && normalize(caller) != normalize(session.LeadClinicianID) {
		return fmt.Errorf("only lead clinician or emergency_admin may suspend session")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	session.Status = SessionStatusSuspended
	session.SuspendedAt = now
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(session)
	_ = ctx.GetStub().SetEvent("EmergencySessionSuspended", evBytes)

	return c.writeAudit(ctx, session.PatientID, ActionSuspendSession,
		fmt.Sprintf("sessionID=%s reason=%s by=%s", sessionID, clean(reason), caller))
}

func (c *EmergencyGovernanceContract) ResumeEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
) error {
	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusSuspended {
		return fmt.Errorf("session is not suspended (status=%s)", session.Status)
	}

	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}

	if role != RoleEmergencyAdmin {
		if normalize(caller) != normalize(session.LeadClinicianID) {
			return fmt.Errorf("only lead clinician or emergency_admin may resume session")
		}
		auth, err := hasEmergencyAuthority(ctx, normalize(caller))
		if err != nil {
			return fmt.Errorf("lead authority check failed: %v", err)
		}
		if !auth {
			return fmt.Errorf("lead clinician no longer holds emergency authority")
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if session.HardExpiryAt > 0 && now >= session.HardExpiryAt {
		return fmt.Errorf("session has hit hard expiry; open a new session")
	}

	hs, err := c.GetHealthState(ctx, session.PatientID)
	if err != nil {
		return err
	}
	hs = normalizeUpper(hs)
	if hs != HealthCritical && hs != HealthEmergencyUnconscious {
		return fmt.Errorf("patient is no longer in CRITICAL or EMERGENCY_UNCONSCIOUS state")
	}

	session.Status = SessionStatusOpen
	session.SuspendedAt = 0
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	return c.writeAudit(ctx, session.PatientID, ActionResumeSession,
		fmt.Sprintf("sessionID=%s by=%s", sessionID, caller))
}

func (c *EmergencyGovernanceContract) ReAffirmEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	justification string,
) error {
	justification = clean(justification)
	if justification == "" {
		return fmt.Errorf("justification required for re-affirmation")
	}

	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open (status=%s)", session.Status)
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if session.HardExpiryAt > 0 && now >= session.HardExpiryAt {
		return fmt.Errorf("session has hit hard expiry; re-affirmation cannot extend past it (use RequestSensitiveAction(EXTEND_EMERGENCY_SESSION) plus approvals)")
	}

	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	allowed := false
	for _, r := range session.ActiveClinicians {
		if r.RemovedAt != 0 {
			continue
		}
		if normalize(r.ClinicianID) != normalize(caller) {
			continue
		}
		if r.Role == ClinicianRoleLead || r.Role == ClinicianRoleCoAttester || r.IsDeputy {
			allowed = true
			break
		}
	}
	if !allowed {
		return fmt.Errorf("caller is not lead, co-attester, or deputy on this session")
	}

	auth, err := hasEmergencyAuthority(ctx, caller)
	if err != nil {
		return fmt.Errorf("caller authority check failed: %v", err)
	}
	if !auth {
		return fmt.Errorf("caller no longer holds emergency authority")
	}

	session.LastReAffirmedAt = now
	session.LastReAffirmedBy = caller
	session.NextReAffirmationDueAt = now + reAffirmIntervalSeconds
	session.ReAffirmationCount++
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(session)
	_ = ctx.GetStub().SetEvent("EmergencySessionReAffirmed", evBytes)

	return c.writeAudit(ctx, session.PatientID, ActionReAffirmSession,
		fmt.Sprintf("sessionID=%s by=%s justification=%s count=%d",
			sessionID, caller, justification, session.ReAffirmationCount))
}

func (c *EmergencyGovernanceContract) AddClinicianToSession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	clinicianID string,
	isDeputy bool,
	onBehalfOfEnrollmentID string,
) error {
	clinicianID = normalize(clinicianID)
	if clinicianID == "" {
		return fmt.Errorf("clinicianID required")
	}

	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open (status=%s)", session.Status)
	}

	caller, err := getEnrollmentID(ctx)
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
		caller = onBehalfOfEnrollmentID
	}

	if role != RoleEmergencyAdmin && normalize(session.LeadClinicianID) != normalize(caller) {
		return fmt.Errorf("only the session lead or an emergency_admin may add clinicians")
	}

	for _, r := range session.ActiveClinicians {
		if normalize(r.ClinicianID) == clinicianID && r.RemovedAt == 0 {
			return fmt.Errorf("clinician already on roster")
		}
	}

	auth, err := hasEmergencyAuthority(ctx, clinicianID)
	if err != nil {
		return fmt.Errorf("clinician authority check failed: %v", err)
	}
	if !auth {
		return fmt.Errorf("clinician does not hold emergency authority")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	session.ActiveClinicians = append(session.ActiveClinicians, ClinicianRosterEntry{
		ClinicianID: clinicianID,
		Role:        ClinicianRoleActive,
		IsDeputy:    isDeputy,
		AddedAt:     now,
		AddedBy:     caller,
	})
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	ev, _ := json.Marshal(map[string]interface{}{
		"sessionID":   sessionID,
		"clinicianID": clinicianID,
		"isDeputy":    isDeputy,
		"addedBy":     caller,
		"timestamp":   now,
	})
	_ = ctx.GetStub().SetEvent("ClinicianAddedToSession", ev)

	return c.writeAudit(ctx, session.PatientID, ActionAddClinician,
		fmt.Sprintf("sessionID=%s clinician=%s deputy=%v addedBy=%s",
			sessionID, clinicianID, isDeputy, caller))
}

func (c *EmergencyGovernanceContract) RemoveClinicianFromSession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	clinicianID string,
	onBehalfOfEnrollmentID string,
) error {
	clinicianID = normalize(clinicianID)
	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open (status=%s)", session.Status)
	}
	caller, err := getEnrollmentID(ctx)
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
		caller = onBehalfOfEnrollmentID
	}
	if normalize(caller) != normalize(session.LeadClinicianID) {
		return fmt.Errorf("only lead clinician may remove roster members")
	}
	if clinicianID == normalize(session.LeadClinicianID) {
		return fmt.Errorf("lead cannot remove themselves; use PromoteClinicianToLead first")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	found := false
	for i := range session.ActiveClinicians {
		if normalize(session.ActiveClinicians[i].ClinicianID) == clinicianID && session.ActiveClinicians[i].RemovedAt == 0 {
			session.ActiveClinicians[i].RemovedAt = now
			session.ActiveClinicians[i].RemovedBy = caller
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("clinician not on active roster")
	}
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	ev, _ := json.Marshal(map[string]interface{}{
		"sessionID":   sessionID,
		"clinicianID": clinicianID,
		"removedBy":   caller,
		"timestamp":   now,
	})
	_ = ctx.GetStub().SetEvent("ClinicianRemovedFromSession", ev)

	return c.writeAudit(ctx, session.PatientID, ActionRemoveClinician,
		fmt.Sprintf("sessionID=%s clinician=%s removedBy=%s", sessionID, clinicianID, caller))
}

func (c *EmergencyGovernanceContract) PromoteClinicianToLead(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	newLeadClinicianID string,
	onBehalfOfEnrollmentID string,
) error {
	newLead := normalize(newLeadClinicianID)
	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open (status=%s)", session.Status)
	}

	caller, err := getEnrollmentID(ctx)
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
		caller = onBehalfOfEnrollmentID
	}
	authorized := false
	if role == RoleEmergencyAdmin {
		authorized = true
	} else if normalize(caller) == normalize(session.CoAttesterID) {
		authorized = true
	}
	if !authorized {
		return fmt.Errorf("only co-attester or emergency_admin may promote lead")
	}

	if role != RoleEmergencyAdmin && newLead == normalize(caller) {
		return fmt.Errorf("the co-attester may not promote themselves to lead")
	}

	onRoster := false
	for i := range session.ActiveClinicians {
		if normalize(session.ActiveClinicians[i].ClinicianID) == newLead && session.ActiveClinicians[i].RemovedAt == 0 {
			onRoster = true
			break
		}
	}
	if !onRoster {
		return fmt.Errorf("new lead must be on the active roster")
	}
	auth, err := hasEmergencyAuthority(ctx, newLead)
	if err != nil {
		return fmt.Errorf("new lead authority check failed: %v", err)
	}
	if !auth {
		return fmt.Errorf("new lead does not hold emergency authority")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	priorLead := session.LeadClinicianID
	session.LeadClinicianID = newLead

	for i := range session.ActiveClinicians {
		if normalize(session.ActiveClinicians[i].ClinicianID) == newLead {
			session.ActiveClinicians[i].Role = ClinicianRoleLead
		} else if normalize(session.ActiveClinicians[i].ClinicianID) == normalize(priorLead) {
			session.ActiveClinicians[i].Role = ClinicianRoleActive
		}
	}
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	return c.writeAudit(ctx, session.PatientID, ActionPromoteClinician,
		fmt.Sprintf("sessionID=%s priorLead=%s newLead=%s by=%s now=%d", sessionID, priorLead, newLead, caller, now))
}

func (c *EmergencyGovernanceContract) callerIsActiveRosterMember(session *EmergencySession, caller string) bool {
	for _, r := range session.ActiveClinicians {
		if r.RemovedAt != 0 {
			continue
		}
		if normalize(r.ClinicianID) == normalize(caller) {
			return true
		}
	}
	return false
}

func (c *EmergencyGovernanceContract) IsEmergencySessionActive(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	patientID string,
	clinicianID string,
	dataCategory string,
) (string, error) {
	sessionID = clean(sessionID)
	clinicianID = normalize(clinicianID)
	dataCategory = normalize(dataCategory)

	b, err := ctx.GetStub().GetState(sessionKey(sessionID))
	if err != nil {
		return "", err
	}
	if b == nil {
		return SessionNotFound, nil
	}
	var session EmergencySession
	if err := json.Unmarshal(b, &session); err != nil {
		return "", err
	}

	if clean(patientID) != clean(session.PatientID) {
		return SessionPatientMismatch, nil
	}

	if session.Status != SessionStatusOpen {
		return SessionNotOpen, nil
	}

	now, err := txUnix(ctx)
	if err != nil {
		return "", err
	}

	if session.HardExpiryAt > 0 && now >= session.HardExpiryAt {
		return SessionHardExpired, nil
	}

	if session.NextReAffirmationDueAt > 0 && now > (session.NextReAffirmationDueAt+session.ReAffirmationGraceSeconds) {
		return SessionReAffirmDue, nil
	}

	onRoster := false
	for _, r := range session.ActiveClinicians {
		if r.RemovedAt != 0 {
			continue
		}
		if normalize(r.ClinicianID) == clinicianID {
			onRoster = true
			break
		}
	}
	if !onRoster {
		return SessionClinicianNotOnRoster, nil
	}

	auth, err := hasEmergencyAuthority(ctx, clinicianID)
	if err != nil {
		return "", err
	}
	if !auth {
		return SessionClinicianLostAuth, nil
	}

	hs, err := c.GetHealthState(ctx, session.PatientID)
	if err != nil {
		return "", err
	}
	hsUp := normalizeUpper(hs)
	if hsUp != HealthCritical && hsUp != HealthEmergencyUnconscious {
		return SessionStateDegraded, nil
	}

	if dataCategory != "" && len(session.AllowedDataCategories) > 0 && !containsString(session.AllowedDataCategories, dataCategory) {
		return SessionCategoryOutOfScope, nil
	}

	return SessionValid, nil
}

func (c *EmergencyGovernanceContract) GetEmergencySession(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
) (*EmergencySession, error) {
	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return nil, err
	}

	if role == RoleComplianceAdmin {
		_ = c.writeAudit(ctx, session.PatientID, ActionReadByAdmin, "GetEmergencySession sessionID="+sessionID)
		return session, nil
	}

	if role == RolePortalService {
		return session, nil
	}
	if normalize(caller) == normalize(session.PatientID) {
		return session, nil
	}
	for _, r := range session.ActiveClinicians {
		if normalize(r.ClinicianID) == normalize(caller) {
			return session, nil
		}
	}
	return nil, fmt.Errorf("unauthorized")
}

func (c *EmergencyGovernanceContract) GetEmergencyDecision(
	ctx contractapi.TransactionContextInterface,
	requestID string,
) (*EmergencyDecision, error) {
	dec, err := c.getDecision(ctx, requestID)
	if err != nil {
		return nil, err
	}

	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role == RoleComplianceAdmin {
		_ = c.writeAudit(ctx, dec.PatientID, ActionReadByAdmin, "GetEmergencyDecision requestID="+requestID)
		return dec, nil
	}

	if role == RolePortalService || role == RoleAuthorizedClinician || role == RoleEmergencyAdmin {
		return dec, nil
	}
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return nil, err
	}
	if normalize(caller) == normalize(dec.PatientID) {
		return dec, nil
	}
	return nil, fmt.Errorf("unauthorized")
}

func (c *EmergencyGovernanceContract) ListEmergencyDecisionsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*EmergencyDecision, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService && role != RoleAuthorizedClinician && role != RoleEmergencyAdmin {
		caller, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(caller) != normalize(patientID) {
			return nil, fmt.Errorf("unauthorized")
		}
	}

	iter, err := ctx.GetStub().GetStateByRange(
		"PDECISION_"+normalize(patientID)+"_",
		"PDECISION_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*EmergencyDecision{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		requestID := string(res.Value)
		dec, err := c.getDecision(ctx, requestID)
		if err != nil {
			continue
		}

		if clean(dec.PatientID) != clean(patientID) {
			continue
		}
		out = append(out, dec)
	}
	return out, nil
}

func (c *EmergencyGovernanceContract) RecordEmergencyContactNotified(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	requestID string,
	method string,
	notes string,
) error {
	if err := requireOneOf(ctx, RoleEmergencyAdmin, RoleComplianceAdmin); err != nil {
		return err
	}

	patientID = clean(patientID)
	requestID = clean(requestID)
	method = normalize(method)
	notes = clean(notes)

	if patientID == "" || requestID == "" || method == "" {
		return fmt.Errorf("patientID, requestID, and method are required")
	}

	dec, err := c.getDecision(ctx, requestID)
	if err != nil {
		return err
	}
	if normalize(dec.PatientID) != normalize(patientID) {
		return fmt.Errorf("requestID does not belong to patientID")
	}

	return c.writeAudit(ctx, patientID, ActionNotifyContact,
		fmt.Sprintf("requestID=%s method=%s notes=%s", requestID, method, notes))
}

func (c *EmergencyGovernanceContract) ListNotificationsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*EmergencyGovernanceAudit, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService && role != RoleAuthorizedClinician && role != RoleEmergencyAdmin {
		caller, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(caller) != normalize(patientID) {
			return nil, fmt.Errorf("unauthorized")
		}
	}

	iter, err := ctx.GetStub().GetStateByRange(
		"EMGAUDIT_"+normalize(patientID)+"_",
		"EMGAUDIT_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*EmergencyGovernanceAudit{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var a EmergencyGovernanceAudit
		if err := json.Unmarshal(res.Value, &a); err != nil {
			continue
		}

		if clean(a.PatientID) != clean(patientID) {
			continue
		}
		if a.Action == ActionNotifyContact {
			out = append(out, &a)
		}
	}
	return out, nil
}

func (c *EmergencyGovernanceContract) GetSessionRoster(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
) ([]ClinicianRosterEntry, error) {
	session, err := c.GetEmergencySession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return session.ActiveClinicians, nil
}

func (c *EmergencyGovernanceContract) ListOpenSessionsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*EmergencySession, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return nil, err
	}

	out, err := c.allSessionsForPatient(ctx, patientID)
	if err != nil {
		return nil, err
	}
	var filtered []*EmergencySession
	for _, s := range out {
		if s.Status != SessionStatusOpen {
			continue
		}
		if role == RoleComplianceAdmin || role == RolePortalService || normalize(caller) == normalize(patientID) {
			filtered = append(filtered, s)
			continue
		}
		for _, r := range s.ActiveClinicians {
			if normalize(r.ClinicianID) == normalize(caller) {
				filtered = append(filtered, s)
				break
			}
		}
	}
	return filtered, nil
}

func (c *EmergencyGovernanceContract) ListSessionHistoryForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*EmergencySession, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		caller, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(caller) != normalize(patientID) {
			return nil, fmt.Errorf("unauthorized")
		}
	}
	return c.allSessionsForPatient(ctx, patientID)
}

func (c *EmergencyGovernanceContract) allSessionsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*EmergencySession, error) {
	iter, err := ctx.GetStub().GetStateByRange(
		"PSESS_"+normalize(patientID)+"_",
		"PSESS_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var out []*EmergencySession
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		sessionID := string(res.Value)
		s, err := c.getSession(ctx, sessionID)
		if err != nil {
			continue
		}

		if clean(s.PatientID) != clean(patientID) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func (c *EmergencyGovernanceContract) countOpenSessionsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (int, error) {
	all, err := c.allSessionsForPatient(ctx, patientID)
	if err != nil {
		return 0, err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, s := range all {
		if s.Status != SessionStatusOpen {
			continue
		}

		if s.HardExpiryAt > 0 && now >= s.HardExpiryAt {
			continue
		}
		count++
	}
	return count, nil
}

func (c *EmergencyGovernanceContract) getPendingAction(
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

func (c *EmergencyGovernanceContract) savePendingAction(
	ctx contractapi.TransactionContextInterface,
	pa *PendingAction,
) error {
	b, err := json.Marshal(pa)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(pendingActionKey(pa.ActionID), b)
}

type extendSessionParams struct {
	SessionID       string `json:"sessionID"`
	AdditionalHours int64  `json:"additionalHours"`
}

func (c *EmergencyGovernanceContract) RequestExtendSession(
	ctx contractapi.TransactionContextInterface,
	actionID string,
	sessionID string,
	additionalHours int64,
	reason string,
) error {
	actionID = clean(actionID)
	sessionID = clean(sessionID)
	reason = clean(reason)
	if actionID == "" || sessionID == "" || reason == "" {
		return fmt.Errorf("missing required fields")
	}
	if additionalHours <= 0 {
		return fmt.Errorf("additionalHours must be positive")
	}

	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open")
	}

	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if normalize(caller) != normalize(session.LeadClinicianID) {
		return fmt.Errorf("only lead clinician may request extension")
	}

	existing, err := ctx.GetStub().GetState(pendingActionKey(actionID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("pending action with this ID already exists")
	}

	params := extendSessionParams{SessionID: sessionID, AdditionalHours: additionalHours}
	pj, _ := json.Marshal(params)

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	pa := PendingAction{
		ActionID:        actionID,
		Action:          ActionExtendEmergencySession,
		ParamsJSON:      string(pj),
		RequestedBy:     caller,
		RequestedByRole: role,
		RequestedAt:     now,
		Reason:          reason,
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

func (c *EmergencyGovernanceContract) ApproveAction(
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

	if err := requireOneOf(ctx, RoleEmergencyAdmin, RoleIdentityAdmin, RoleComplianceAdmin, RoleLifecycleAdmin); err != nil {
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
	certHash, err := getCertHash(ctx)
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

	if approveCount >= requiredApprovals && len(roles) >= 2 && roles[RoleEmergencyAdmin] {
		if err := c.executeApprovedAction(ctx, pa); err != nil {
			return err
		}
		pa.Status = PendingActionExecuted
	}
	return c.savePendingAction(ctx, pa)
}

func (c *EmergencyGovernanceContract) executeApprovedAction(
	ctx contractapi.TransactionContextInterface,
	pa *PendingAction,
) error {
	if pa.Action != ActionExtendEmergencySession {
		return fmt.Errorf("unknown action: %s", pa.Action)
	}
	var params extendSessionParams
	if err := json.Unmarshal([]byte(pa.ParamsJSON), &params); err != nil {
		return fmt.Errorf("invalid params: %v", err)
	}
	return c.applyExtension(ctx, params.SessionID, params.AdditionalHours, "multi-sig "+pa.ActionID)
}

func (c *EmergencyGovernanceContract) applyExtension(
	ctx contractapi.TransactionContextInterface,
	sessionID string,
	additionalHours int64,
	detail string,
) error {
	session, err := c.getSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if session.Status != SessionStatusOpen {
		return fmt.Errorf("session is not open")
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	addSeconds := additionalHours * 3600
	newExpiry := session.HardExpiryAt + addSeconds
	if newExpiry > session.AbsoluteMaxExpiryAt {
		newExpiry = session.AbsoluteMaxExpiryAt
	}
	if newExpiry <= session.HardExpiryAt {
		return fmt.Errorf("extension would not advance hardExpiryAt (already at absolute max)")
	}

	caller, _ := getEnrollmentID(ctx)
	session.HardExpiryAt = newExpiry
	session.MaxDurationCap = newExpiry - session.OpenedAt
	session.ExtensionCount++
	session.LastExtendedBy = caller
	session.LastExtendedAt = now
	session.Version++

	if err := c.saveSession(ctx, session); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(session)
	_ = ctx.GetStub().SetEvent("EmergencySessionExtended", evBytes)

	return c.writeAudit(ctx, session.PatientID, ActionExtendSession,
		fmt.Sprintf("sessionID=%s addedHours=%d newHardExpiry=%d %s",
			sessionID, additionalHours, newExpiry, detail))
}

func (c *EmergencyGovernanceContract) GetPendingAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
) (*PendingAction, error) {
	if err := requireOneOf(ctx, RoleEmergencyAdmin, RoleIdentityAdmin, RoleComplianceAdmin, RoleLifecycleAdmin, RoleAuthorizedClinician); err != nil {
		return nil, err
	}
	return c.getPendingAction(ctx, actionID)
}

func main() {
	cc, err := contractapi.NewChaincode(new(EmergencyGovernanceContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
