package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type RegistrationContract struct {
	contractapi.Contract
}

const (
	RolePatient             = "patient"
	RoleDoctor              = "doctor"
	RoleNurse               = "nurse"
	RoleResearcher          = "researcher"
	RoleAuthorizedClinician = "authorized_clinician"

	RoleIdentityAdmin   = "identity_admin"
	RoleLifecycleAdmin  = "lifecycle_admin"
	RoleComplianceAdmin = "compliance_admin"
	RoleEmergencyAdmin  = "emergency_admin"

	RolePortalService = "recovery_portal_service"
)

func isAdminRole(role string) bool {
	r := normalize(role)
	return r == RoleIdentityAdmin ||
		r == RoleLifecycleAdmin ||
		r == RoleComplianceAdmin ||
		r == RoleEmergencyAdmin
}

type Participant struct {
	ParticipantID string `json:"participantID"`

	Role string `json:"role"`

	ParticipantType string `json:"participantType"`

	Organization string `json:"organization"`
	Department   string `json:"department"`

	Specialization string `json:"specialization"`

	Jurisdiction string `json:"jurisdiction"`

	InstitutionVerified  bool   `json:"institutionVerified"`
	CanInitiateEmergency bool   `json:"canInitiateEmergency"`
	EndorsedBy           string `json:"endorsedBy"`
	TrustLevel           string `json:"trustLevel"`

	Active  bool  `json:"active"`
	Version int64 `json:"version"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
}

type ParticipantAudit struct {
	AuditID       string `json:"auditID"`
	ParticipantID string `json:"participantID"`
	Action        string `json:"action"`

	InvokerEnrollmentID string `json:"invokerEnrollmentID"`
	InvokerMSP          string `json:"invokerMSP"`
	InvokerRole         string `json:"invokerRole"`
	InvokerCertHash     string `json:"invokerCertHash"`

	Timestamp int64  `json:"timestamp"`
	Details   string `json:"details"`
	TxID      string `json:"txID"`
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
	defaultTrustLevel = "standard"

	ActionRegisterParticipant     = "REGISTER_PARTICIPANT"
	ActionSetGovernance           = "SET_GOVERNANCE"
	ActionDeactivateParticipant   = "DEACTIVATE_PARTICIPANT"
	ActionReactivateParticipant   = "REACTIVATE_PARTICIPANT"
	ActionGrantEmergencyAuthority = "GRANT_EMERGENCY_AUTHORITY"
	ActionRegisterPrivileged      = "REGISTER_PRIVILEGED_PARTICIPANT"
	ActionReadByAdmin             = "READ_BY_ADMIN"
	ActionUpdateParticipantRole   = "UPDATE_PARTICIPANT_ROLE"

	pendingActionTTLSeconds int64 = 86400
	requiredApprovals       int   = 2

	PendingActionPending  = "PENDING"
	PendingActionExecuted = "EXECUTED"
	PendingActionRejected = "REJECTED"
	PendingActionExpired  = "EXPIRED"

	ApprovalApprove = "APPROVE"
	ApprovalReject  = "REJECT"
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

func participantKey(participantID string) string {
	return "PARTICIPANT_" + normalize(participantID)
}

func auditKey(participantID, txID, action string) string {
	return "PARTAUDIT_" + normalize(participantID) + "_" + clean(txID) + "_" + normalize(action)
}

func pendingActionKey(actionID string) string {
	return "PENDING_" + clean(actionID)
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
		return "", fmt.Errorf("legacy 'admin' role no longer accepted; use identity_admin / lifecycle_admin / compliance_admin / emergency_admin")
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

func (c *RegistrationContract) writeAudit(
	ctx contractapi.TransactionContextInterface,
	participantID, action, details string,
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
	audit := ParticipantAudit{
		AuditID:             txID + ":" + action,
		ParticipantID:       normalize(participantID),
		Action:              normalizeUpper(action),
		InvokerEnrollmentID: enroll,
		InvokerMSP:          msp,
		InvokerRole:         role,
		InvokerCertHash:     certHash,
		Timestamp:           now,
		Details:             clean(details),
		TxID:                txID,
	}

	key := auditKey(participantID, txID, action)
	existing, err := ctx.GetStub().GetState(key)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("audit collision: key already exists")
	}

	b, err := json.Marshal(audit)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(key, b)
}

func (c *RegistrationContract) getParticipant(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (*Participant, error) {
	b, err := ctx.GetStub().GetState(participantKey(participantID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("participant not found")
	}
	var p Participant
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *RegistrationContract) resolveOnBehalfOfWithRole(
	ctx contractapi.TransactionContextInterface,
	callerRole string,
	onBehalfOfEnrollmentID string,
	requiredRole string,
) (string, error) {
	if callerRole != RolePortalService {
		return getEnrollmentID(ctx)
	}
	onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
	if onBehalfOfEnrollmentID == "" {
		return "", fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
	}
	p, err := c.getParticipant(ctx, onBehalfOfEnrollmentID)
	if err != nil {
		return "", fmt.Errorf("could not verify onBehalfOf party: %v", err)
	}
	if normalize(p.Role) != requiredRole {
		return "", fmt.Errorf("onBehalfOf party does not hold %s role", requiredRole)
	}

	if !p.Active {
		return "", fmt.Errorf("onBehalfOf party is deactivated and cannot act")
	}
	return onBehalfOfEnrollmentID, nil
}

func (c *RegistrationContract) getPendingAction(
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

func (c *RegistrationContract) savePendingAction(
	ctx contractapi.TransactionContextInterface,
	pa *PendingAction,
) error {
	b, err := json.Marshal(pa)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(pendingActionKey(pa.ActionID), b)
}

func (c *RegistrationContract) RequestSensitiveAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
	action string,
	paramsJSON string,
	reason string,
) error {
	actionID = clean(actionID)
	action = normalizeUpper(action)
	paramsJSON = strings.TrimSpace(paramsJSON)
	reason = clean(reason)

	if actionID == "" || action == "" || paramsJSON == "" || reason == "" {
		return fmt.Errorf("missing required fields")
	}

	if action != ActionGrantEmergencyAuthority && action != ActionRegisterPrivileged && action != ActionUpdateParticipantRole {
		return fmt.Errorf("unsupported sensitive action: %s", action)
	}

	if err := requireOneOf(ctx, RoleIdentityAdmin, RoleLifecycleAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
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

	if action == ActionGrantEmergencyAuthority {
		var params grantEmergencyAuthorityParams
		if err := json.Unmarshal([]byte(paramsJSON), &params); err != nil {
			return fmt.Errorf("invalid params: %v", err)
		}
		if normalize(params.ParticipantID) == normalize(enroll) {
			return fmt.Errorf("requester cannot name themselves as the subject of a %s request", ActionGrantEmergencyAuthority)
		}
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

func (c *RegistrationContract) ApproveAction(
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

	if err := requireOneOf(ctx, RoleIdentityAdmin, RoleLifecycleAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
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
		return fmt.Errorf("pending action expired (actionID=%s); call ExpireAction to record it", pa.ActionID)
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

	if approveCount >= requiredApprovals && len(roles) >= 2 {
		if err := c.executeApprovedAction(ctx, pa); err != nil {
			return err
		}
		pa.Status = PendingActionExecuted
	}

	return c.savePendingAction(ctx, pa)
}

func (c *RegistrationContract) executeApprovedAction(
	ctx contractapi.TransactionContextInterface,
	pa *PendingAction,
) error {
	switch pa.Action {
	case ActionGrantEmergencyAuthority:
		var params grantEmergencyAuthorityParams
		if err := json.Unmarshal([]byte(pa.ParamsJSON), &params); err != nil {
			return fmt.Errorf("invalid params: %v", err)
		}

		subject := normalize(params.ParticipantID)
		if subject == normalize(pa.RequestedBy) {
			return fmt.Errorf("requester cannot be the subject of an emergency-authority grant")
		}

		for _, ap := range pa.Approvals {
			if subject == normalize(ap.ApproverEnrollmentID) {
				return fmt.Errorf("an approver cannot be the subject of an emergency-authority grant")
			}
		}
		return c.applyGovernance(
			ctx,
			params.ParticipantID,
			params.EndorsedBy,
			params.TrustLevel,
			params.InstitutionVerified,
			true,
			"multi-sig executed: "+pa.ActionID,
		)
	case ActionRegisterPrivileged:
		var params registerPrivilegedParams
		if err := json.Unmarshal([]byte(pa.ParamsJSON), &params); err != nil {
			return fmt.Errorf("invalid params: %v", err)
		}
		return c.applyRegister(ctx, &params, "multi-sig executed: "+pa.ActionID)
	case ActionUpdateParticipantRole:
		var params updateParticipantRoleParams
		if err := json.Unmarshal([]byte(pa.ParamsJSON), &params); err != nil {
			return fmt.Errorf("invalid params: %v", err)
		}
		return c.applyUpdateParticipantRole(ctx, params.ParticipantID, params.NewRole, "multi-sig executed: "+pa.ActionID)
	}
	return fmt.Errorf("unknown action: %s", pa.Action)
}

type grantEmergencyAuthorityParams struct {
	ParticipantID       string `json:"participantID"`
	EndorsedBy          string `json:"endorsedBy"`
	TrustLevel          string `json:"trustLevel"`
	InstitutionVerified bool   `json:"institutionVerified"`
}

type registerPrivilegedParams struct {
	ParticipantID   string `json:"participantID"`
	Role            string `json:"role"`
	ParticipantType string `json:"participantType"`
	Organization    string `json:"organization"`
	Department      string `json:"department"`
	Specialization  string `json:"specialization"`
	Jurisdiction    string `json:"jurisdiction"`
}

type updateParticipantRoleParams struct {
	ParticipantID string `json:"participantID"`
	NewRole       string `json:"newRole"`
}

func (c *RegistrationContract) applyUpdateParticipantRole(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	newRole string,
	auditDetail string,
) error {
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return err
	}
	newRole = normalize(newRole)
	if newRole == "" {
		return fmt.Errorf("newRole is required")
	}
	oldRole := p.Role
	if oldRole == newRole {
		return fmt.Errorf("participant already has role %s", newRole)
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	p.Role = newRole
	p.Version++
	p.UpdatedAt = now

	clearedEmergency := false
	if !isPrivilegedRole(newRole) && p.CanInitiateEmergency {
		p.CanInitiateEmergency = false
		clearedEmergency = true
	}

	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(participantKey(p.ParticipantID), b); err != nil {
		return err
	}
	detail := fmt.Sprintf("%s: %s -> %s", auditDetail, oldRole, newRole)
	if clearedEmergency {
		detail += " (canInitiateEmergency cleared on demotion)"
	}
	return c.writeAudit(ctx, p.ParticipantID, ActionUpdateParticipantRole, detail)
}

func (c *RegistrationContract) UpdateParticipantRole(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	newRole string,
	reason string,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return err
	}
	if isPrivilegedRole(newRole) {
		return fmt.Errorf("updating to a privileged role requires multi-sig; use RequestSensitiveAction(%s)", ActionUpdateParticipantRole)
	}

	existing, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return err
	}
	if isPrivilegedRole(existing.Role) {
		return fmt.Errorf("changing a participant out of the privileged role %s requires multi-sig; use RequestSensitiveAction(%s)", existing.Role, ActionUpdateParticipantRole)
	}
	return c.applyUpdateParticipantRole(ctx, participantID, newRole, clean(reason))
}

func (c *RegistrationContract) ExpireAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin, RoleLifecycleAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
		return err
	}
	pa, err := c.getPendingAction(ctx, actionID)
	if err != nil {
		return err
	}
	if pa.Status != PendingActionPending {
		return fmt.Errorf("action is not pending (status=%s)", pa.Status)
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if pa.ExpiresAt > now {
		return fmt.Errorf("action has not expired yet (expiresAt=%d, now=%d)", pa.ExpiresAt, now)
	}
	pa.Status = PendingActionExpired
	return c.savePendingAction(ctx, pa)
}

func (c *RegistrationContract) GetPendingAction(
	ctx contractapi.TransactionContextInterface,
	actionID string,
) (*PendingAction, error) {
	if err := requireOneOf(ctx, RoleIdentityAdmin, RoleLifecycleAdmin, RoleComplianceAdmin, RoleEmergencyAdmin); err != nil {
		return nil, err
	}
	return c.getPendingAction(ctx, actionID)
}

func isPrivilegedRole(role string) bool {
	r := normalize(role)
	return isAdminRole(r) || r == RoleAuthorizedClinician
}

func (c *RegistrationContract) RegisterParticipant(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	role string,
	participantType string,
	organization string,
	department string,
	specialization string,
	jurisdiction string,
	onBehalfOfEnrollmentID string,
) error {
	participantID = normalize(participantID)
	role = normalize(role)
	participantType = normalize(participantType)
	organization = clean(organization)
	department = clean(department)
	specialization = clean(specialization)
	jurisdiction = normalizeUpper(jurisdiction)

	if participantID == "" || participantType == "" {
		return fmt.Errorf("missing required fields")
	}

	callerRole, err := getRole(ctx)
	if err != nil {
		return err
	}
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	if callerRole == RolePortalService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
		}
		actingParticipant, err := c.getParticipant(ctx, onBehalfOfEnrollmentID)
		if err != nil {
			return fmt.Errorf("could not verify onBehalfOf party: %v", err)
		}
		if normalize(actingParticipant.Role) != RoleIdentityAdmin {
			return fmt.Errorf("onBehalfOf party does not hold identity_admin role")
		}

		if !actingParticipant.Active {
			return fmt.Errorf("onBehalfOf party is deactivated and cannot act")
		}
		if role == "" {
			return fmt.Errorf("role required")
		}
		if isPrivilegedRole(role) {
			return fmt.Errorf("privileged role registration requires multi-sig; use RequestSensitiveAction(REGISTER_PRIVILEGED_PARTICIPANT)")
		}
	} else if !isAdminRole(callerRole) {
		if participantID != enrollmentID {
			return fmt.Errorf("identity mismatch")
		}
		role = callerRole
		if isPrivilegedRole(role) {
			return fmt.Errorf("privileged role registration requires admin + multi-sig")
		}
	} else {
		if callerRole != RoleIdentityAdmin {
			return fmt.Errorf("only identity_admin may register participants on behalf of others")
		}
		if role == "" {
			return fmt.Errorf("role required")
		}
		if isPrivilegedRole(role) {
			return fmt.Errorf("privileged role registration requires multi-sig; use RequestSensitiveAction(REGISTER_PRIVILEGED_PARTICIPANT)")
		}
	}

	params := registerPrivilegedParams{
		ParticipantID:   participantID,
		Role:            role,
		ParticipantType: participantType,
		Organization:    organization,
		Department:      department,
		Specialization:  specialization,
		Jurisdiction:    jurisdiction,
	}
	return c.applyRegister(ctx, &params, "self-registration")
}

func (c *RegistrationContract) applyRegister(
	ctx contractapi.TransactionContextInterface,
	params *registerPrivilegedParams,
	auditDetail string,
) error {
	participantID := normalize(params.ParticipantID)
	existing, err := ctx.GetStub().GetState(participantKey(participantID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("participant already registered")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	rec := Participant{
		ParticipantID:        participantID,
		Role:                 normalize(params.Role),
		ParticipantType:      normalize(params.ParticipantType),
		Organization:         clean(params.Organization),
		Department:           clean(params.Department),
		Specialization:       clean(params.Specialization),
		Jurisdiction:         normalizeUpper(params.Jurisdiction),
		InstitutionVerified:  false,
		CanInitiateEmergency: false,
		EndorsedBy:           "",
		TrustLevel:           defaultTrustLevel,
		Active:               true,
		Version:              1,
		CreatedAt:            now,
		UpdatedAt:            now,
	}

	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(participantKey(participantID), b); err != nil {
		return err
	}

	action := ActionRegisterParticipant
	if isPrivilegedRole(rec.Role) {
		action = ActionRegisterPrivileged
	}
	return c.writeAudit(ctx, participantID, action, auditDetail+" (role="+rec.Role+")")
}

func (c *RegistrationContract) SetParticipantGovernance(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	endorsedBy string,
	trustLevel string,
	institutionVerified bool,
	canInitiateEmergency bool,
) error {
	if err := requireOneOf(ctx, RoleIdentityAdmin); err != nil {
		return err
	}

	if canInitiateEmergency {
		return fmt.Errorf("granting canInitiateEmergency=true requires multi-sig; use RequestSensitiveAction(GRANT_EMERGENCY_AUTHORITY)")
	}

	return c.applyGovernance(ctx, participantID, endorsedBy, trustLevel, institutionVerified, false, "direct governance update")
}

func (c *RegistrationContract) applyGovernance(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	endorsedBy string,
	trustLevel string,
	institutionVerified bool,
	canInitiateEmergency bool,
	auditDetail string,
) error {
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return err
	}

	if canInitiateEmergency {
		caller, _ := getEnrollmentID(ctx)
		if caller == normalize(p.ParticipantID) {
			return fmt.Errorf("the approving identity cannot be the subject of an emergency-authority grant")
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	p.EndorsedBy = normalize(endorsedBy)
	if clean(trustLevel) == "" {
		p.TrustLevel = defaultTrustLevel
	} else {
		p.TrustLevel = normalize(trustLevel)
	}
	p.InstitutionVerified = institutionVerified
	p.CanInitiateEmergency = canInitiateEmergency
	p.Version++
	p.UpdatedAt = now

	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(participantKey(p.ParticipantID), b); err != nil {
		return err
	}

	action := ActionSetGovernance
	if canInitiateEmergency {
		action = ActionGrantEmergencyAuthority
	}
	return c.writeAudit(ctx, p.ParticipantID, action,
		fmt.Sprintf("%s canEmergency=%v institutionVerified=%v trustLevel=%s",
			auditDetail, canInitiateEmergency, institutionVerified, p.TrustLevel))
}

func (c *RegistrationContract) IsParticipantActive(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (bool, error) {
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return false, nil
	}
	return p.Active, nil
}

func (c *RegistrationContract) CanInitiateEmergency(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (bool, error) {
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return false, nil
	}
	return p.Active && p.CanInitiateEmergency, nil
}

func (c *RegistrationContract) GetParticipantJurisdiction(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (string, error) {
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return "", err
	}
	return p.Jurisdiction, nil
}

func (c *RegistrationContract) requireSelfOrAdmin(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (bool, error) {
	role, err := getRole(ctx)
	if err != nil {
		return false, err
	}
	if isAdminRole(role) {
		return true, nil
	}
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return false, err
	}
	if normalize(participantID) != enrollmentID {
		return false, fmt.Errorf("unauthorized")
	}
	return false, nil
}

func (c *RegistrationContract) GetParticipant(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (*Participant, error) {
	asAdmin, err := c.requireSelfOrAdmin(ctx, participantID)
	if err != nil {
		return nil, err
	}
	p, err := c.getParticipant(ctx, normalize(participantID))
	if err != nil {
		return nil, err
	}
	if asAdmin {
		_ = c.writeAudit(ctx, participantID, ActionReadByAdmin, "GetParticipant")
	}
	return p, nil
}

func (c *RegistrationContract) GetParticipantPublic(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (*Participant, error) {
	return c.GetParticipant(ctx, participantID)
}

func (c *RegistrationContract) GetParticipantRolePublic(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (string, error) {
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return "", nil
	}
	return p.Role, nil
}

func (c *RegistrationContract) DeactivateParticipant(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	reason string,
	onBehalfOfEnrollmentID string,
) error {
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RolePortalService); err != nil {
		return err
	}
	callerRole, err := getRole(ctx)
	if err != nil {
		return err
	}

	actingEnroll, err := c.resolveOnBehalfOfWithRole(ctx, callerRole, onBehalfOfEnrollmentID, RoleLifecycleAdmin)
	if err != nil {
		return err
	}
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return err
	}

	if normalize(actingEnroll) == normalize(p.ParticipantID) {
		return fmt.Errorf("a participant cannot deactivate their own account")
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	p.Active = false
	p.Version++
	p.UpdatedAt = now

	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(participantKey(p.ParticipantID), b); err != nil {
		return err
	}
	detail := clean(reason)
	if callerRole == RolePortalService {
		detail = fmt.Sprintf("%s (via portal-service on behalf of %s)", detail, actingEnroll)
	}
	return c.writeAudit(ctx, p.ParticipantID, ActionDeactivateParticipant, detail)
}

func (c *RegistrationContract) ReactivateParticipant(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	reason string,
	onBehalfOfEnrollmentID string,
) error {
	if err := requireOneOf(ctx, RoleLifecycleAdmin, RolePortalService); err != nil {
		return err
	}
	callerRole, err := getRole(ctx)
	if err != nil {
		return err
	}
	actingEnroll, err := c.resolveOnBehalfOfWithRole(ctx, callerRole, onBehalfOfEnrollmentID, RoleLifecycleAdmin)
	if err != nil {
		return err
	}
	p, err := c.getParticipant(ctx, participantID)
	if err != nil {
		return err
	}

	if normalize(actingEnroll) == normalize(p.ParticipantID) {
		return fmt.Errorf("a participant cannot reactivate their own account")
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	p.Active = true
	p.Version++
	p.UpdatedAt = now

	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(participantKey(p.ParticipantID), b); err != nil {
		return err
	}
	detail := clean(reason)
	if callerRole == RolePortalService {
		detail = fmt.Sprintf("%s (via portal-service on behalf of %s)", detail, actingEnroll)
	}
	return c.writeAudit(ctx, p.ParticipantID, ActionReactivateParticipant, detail)
}

func (c *RegistrationContract) GetParticipantAuditTrail(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) ([]*ParticipantAudit, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if enroll != normalize(participantID) {
			return nil, fmt.Errorf("unauthorized")
		}
	}

	iter, err := ctx.GetStub().GetStateByRange(
		"PARTAUDIT_"+normalize(participantID)+"_",
		"PARTAUDIT_"+normalize(participantID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*ParticipantAudit{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var a ParticipantAudit
		if err := json.Unmarshal(res.Value, &a); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, nil
}

func main() {
	cc, err := contractapi.NewChaincode(new(RegistrationContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
