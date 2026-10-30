package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type AccountRecoveryContract struct {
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

const (
	registrationCC = "registration"
	patientCC      = "patient_id"
	channel        = "mychannel"

	StatusInitiated        = "INITIATED"
	StatusSubmitted        = "SUBMITTED"
	StatusEvidenceRequired = "EVIDENCE_REQUIRED"
	StatusApproved         = "APPROVED"
	StatusNotified         = "NOTIFIED"
	StatusConfirmed        = "CONFIRMED"
	StatusCompleted        = "COMPLETED"
	StatusRejected         = "REJECTED"
	StatusExpired          = "EXPIRED"
	StatusCancelled        = "CANCELLED"

	ApprovalApprove = "APPROVE"
	ApprovalReject  = "REJECT"

	RecoveryTypeStandard   = "standard"
	RecoveryTypeCompromise = "cryptographic_compromise"

	EvidenceTriggerInitial        = "initial"
	EvidenceTriggerSelfCorrection = "self_correction"
	EvidenceTriggerAdminRequested = "admin_requested"

	EvidenceStatusCurrent    = "current"
	EvidenceStatusSuperseded = "superseded"
	EvidenceStatusApproved   = "approved"
	EvidenceStatusRejected   = "rejected"

	maxAdminRequestedRounds = 3
	maxEvidenceVersions     = 5
	maxMessages             = 20

	MessageFromStakeholder = "stakeholder"

	PolicyVersion int64 = 1

	submissionTTLSeconds   int64 = 86400
	confirmationTTLSeconds int64 = 259200

	ActionRegisterInitiated     = "REGISTER_RECOVERY_INITIATED"
	ActionSubmitEvidence        = "SUBMIT_EVIDENCE"
	ActionRequestAdditionalEvid = "REQUEST_ADDITIONAL_EVIDENCE"
	ActionPostMessage           = "POST_RECOVERY_MESSAGE"
	ActionApproveRequest        = "APPROVE_RECOVERY_REQUEST"
	ActionRejectRequest         = "REJECT_RECOVERY_REQUEST"
	ActionNotificationSent      = "RECORD_NOTIFICATION_SENT"
	ActionStakeholderConfirm    = "CONFIRM_STAKEHOLDER_RECOVERY"
	ActionResetCompleted        = "RECORD_PASSWORD_RESET_COMPLETED"
	ActionCancelRequest         = "CANCEL_RECOVERY_REQUEST"
	ActionExpired               = "RECOVERY_REQUEST_EXPIRED"
)

type Approval struct {
	ApproverEnrollmentID string `json:"approverEnrollmentID"`
	ApproverRole         string `json:"approverRole"`
	Decision             string `json:"decision"`
	Timestamp            int64  `json:"timestamp"`
	CertHash             string `json:"certHash"`
	Reason               string `json:"reason"`
	EvidenceVersion      int    `json:"evidenceVersion"`
	RecoveryTypeVote     string `json:"recoveryTypeVote"`
}

type EvidenceSubmission struct {
	Version          int    `json:"version"`
	EvidenceCID      string `json:"evidenceCID"`
	EvidenceHash     string `json:"evidenceHash"`
	EvidenceHashAlgo string `json:"evidenceHashAlgo"`
	SubmittedAt      int64  `json:"submittedAt"`
	Trigger          string `json:"trigger"`
	SupersededStatus string `json:"supersededStatus"`
}

type RecoveryMessage struct {
	From             string `json:"from"`
	Text             string `json:"text"`
	Timestamp        int64  `json:"timestamp"`
	EvidenceVersion  int    `json:"evidenceVersion"`
	RequiresResponse bool   `json:"requiresResponse"`
}

type RecoveryRequest struct {
	RecoveryID string `json:"recoveryID"`

	StakeholderID   string `json:"stakeholderID"`
	StakeholderRole string `json:"stakeholderRole"`

	EvidenceHistory []EvidenceSubmission `json:"evidenceHistory"`

	SelfCorrectionUsed       bool `json:"selfCorrectionUsed"`
	AdminRequestedRoundsUsed int  `json:"adminRequestedRoundsUsed"`
	EvidenceRequestPending   bool `json:"evidenceRequestPending"`

	RecoveryType string `json:"recoveryType"`

	Messages []RecoveryMessage `json:"messages"`

	SubmittedByEnrollmentID string `json:"submittedByEnrollmentID"`
	SubmittedByMSP          string `json:"submittedByMSP"`
	SubmittedAt             int64  `json:"submittedAt"`

	RequiredApproverRole1 string `json:"requiredApproverRole1"`
	RequiredApproverRole2 string `json:"requiredApproverRole2"`
	PolicyVersion         int64  `json:"policyVersion"`

	Approvals []Approval `json:"approvals"`

	Status string `json:"status"`
	Reason string `json:"reason"`

	NotificationChannel        string `json:"notificationChannel"`
	NotificationRecipientHash  string `json:"notificationRecipientHash"`
	NotificationSentAt         int64  `json:"notificationSentAt"`
	NotificationDeliveryStatus string `json:"notificationDeliveryStatus"`

	StakeholderConfirmed       bool   `json:"stakeholderConfirmed"`
	StakeholderConfirmedAt     int64  `json:"stakeholderConfirmedAt"`
	StakeholderConfirmationRef string `json:"stakeholderConfirmationRef"`

	ResetReceiptRef string `json:"resetReceiptRef"`

	WrappedDEKMetaJSON string `json:"wrappedDEKMetaJSON"`

	OldWalletRevocationRef string `json:"oldWalletRevocationRef"`

	EvidenceRetentionExpiresAt int64 `json:"evidenceRetentionExpiresAt"`

	ExpiresAt int64 `json:"expiresAt"`

	Outcome     string `json:"outcome"`
	FinalizedAt int64  `json:"finalizedAt"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	Version   int64 `json:"version"`
}

type RecoveryAudit struct {
	AuditID       string `json:"auditID"`
	StakeholderID string `json:"stakeholderID"`
	RecoveryID    string `json:"recoveryID"`
	Action        string `json:"action"`

	InvokerEnrollmentID string `json:"invokerEnrollmentID"`
	InvokerMSP          string `json:"invokerMSP"`
	InvokerRole         string `json:"invokerRole"`
	InvokerCertHash     string `json:"invokerCertHash"`

	Timestamp int64  `json:"timestamp"`
	Details   string `json:"details"`
	TxID      string `json:"txID"`
}

func clean(s string) string {
	return strings.TrimSpace(s)
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func recoveryKey(recoveryID string) string {
	return "RECOVERY_" + clean(recoveryID)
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

func invokeBool(ctx contractapi.TransactionContextInterface, cc string, fn string, args ...string) (bool, error) {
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

func invokeString(ctx contractapi.TransactionContextInterface, cc string, fn string, args ...string) (string, error) {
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

func normalizeRecoveryRequest(rr *RecoveryRequest) {
	if rr.EvidenceHistory == nil {
		rr.EvidenceHistory = []EvidenceSubmission{}
	}
	if rr.Messages == nil {
		rr.Messages = []RecoveryMessage{}
	}
	if rr.Approvals == nil {
		rr.Approvals = []Approval{}
	}
}

func (c *AccountRecoveryContract) getRecoveryRequest(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
) (*RecoveryRequest, error) {
	b, err := ctx.GetStub().GetState(recoveryKey(recoveryID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("recovery request not found: %s", recoveryID)
	}
	var rr RecoveryRequest
	if err := json.Unmarshal(b, &rr); err != nil {
		return nil, err
	}
	normalizeRecoveryRequest(&rr)
	return &rr, nil
}

func (c *AccountRecoveryContract) saveRecoveryRequest(
	ctx contractapi.TransactionContextInterface,
	rr *RecoveryRequest,
) error {
	b, err := json.Marshal(rr)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(recoveryKey(rr.RecoveryID), b)
}

func (c *AccountRecoveryContract) clearOpenMarker(
	ctx contractapi.TransactionContextInterface,
	stakeholderID, recoveryID string,
) {
	openKey, err := ctx.GetStub().CreateCompositeKey("RECOVERYOPEN", []string{stakeholderID, recoveryID})
	if err != nil {
		return
	}
	_ = ctx.GetStub().DelState(openKey)
}

func expireRecovery(rr *RecoveryRequest) error {
	return fmt.Errorf("recovery request expired (recoveryID=%s); call ExpireRecoveryRequest to record it, then retry", rr.RecoveryID)
}

func (c *AccountRecoveryContract) writeAudit(
	ctx contractapi.TransactionContextInterface,
	stakeholderID, recoveryID, action, details string,
) error {
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	msp, err := getMSP(ctx)
	if err != nil {
		return err
	}
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}
	txID := ctx.GetStub().GetTxID()

	auditID := txID + ":" + action
	auditKey := "RECAUDIT_" + normalize(stakeholderID) + "_" + txID + "_" + normalize(action)

	existing, err := ctx.GetStub().GetState(auditKey)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("audit record already exists")
	}

	audit := RecoveryAudit{
		AuditID:             auditID,
		StakeholderID:       normalize(stakeholderID),
		RecoveryID:          clean(recoveryID),
		Action:              normalize(action),
		InvokerEnrollmentID: enroll,
		InvokerMSP:          msp,
		InvokerRole:         role,
		InvokerCertHash:     certHash,
		Timestamp:           now,
		Details:             clean(details),
		TxID:                txID,
	}
	b, err := json.Marshal(audit)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(auditKey, b)
}

func requiredApproverPair(stakeholderRole string) (string, string, error) {
	switch normalize(stakeholderRole) {
	case RolePatient, RoleDoctor, RoleNurse, RoleResearcher:
		return RoleIdentityAdmin, RoleComplianceAdmin, nil
	case RoleAuthorizedClinician:
		return RoleIdentityAdmin, RoleEmergencyAdmin, nil
	case RoleIdentityAdmin:
		return RoleComplianceAdmin, RoleLifecycleAdmin, nil
	case RoleComplianceAdmin:
		return RoleIdentityAdmin, RoleLifecycleAdmin, nil
	case RoleLifecycleAdmin:
		return RoleIdentityAdmin, RoleComplianceAdmin, nil
	case RoleEmergencyAdmin:
		return RoleIdentityAdmin, RoleComplianceAdmin, nil
	default:
		return "", "", fmt.Errorf("no approver pair defined for role: %s", stakeholderRole)
	}
}

func hasRequiredQuorum(approvals []Approval, role1, role2 string) bool {
	got1, got2 := false, false
	for _, a := range approvals {
		if a.Decision != ApprovalApprove {
			continue
		}
		if a.ApproverRole == role1 {
			got1 = true
		}
		if a.ApproverRole == role2 {
			got2 = true
		}
	}
	return got1 && got2
}

func resolveStakeholderRole(
	ctx contractapi.TransactionContextInterface,
	stakeholderID, claimedRole string,
) (string, error) {
	claimed := normalize(claimedRole)
	participantModeled := claimed == RoleDoctor || claimed == RoleNurse || claimed == RoleResearcher ||
		claimed == RoleAuthorizedClinician || isAdminRole(claimed)

	if participantModeled {
		rawRole, err := invokeString(ctx, registrationCC, "GetParticipantRolePublic", stakeholderID)
		if err != nil {
			return "", fmt.Errorf("registration role lookup failed: %v", err)
		}
		actualRole := normalize(stripJSONString(rawRole))
		if actualRole == "" {
			return "", fmt.Errorf("no participant record for claimed role %s; if this is a patient recovery, submit with role=patient", claimed)
		}
		if actualRole != claimed {
			return "", fmt.Errorf("claimed role %s does not match the registered role for this identity", claimed)
		}

		active, err := invokeBool(ctx, registrationCC, "IsParticipantActive", stakeholderID)
		if err != nil {
			return "", fmt.Errorf("participant status lookup failed: %v", err)
		}
		if !active {
			return "", fmt.Errorf("participant account is deactivated; recovery cannot reinstate it, an administrator must reactivate the participant first")
		}
		return actualRole, nil
	}

	if claimed == RolePatient {
		isPatient, err := invokeBool(ctx, patientCC, "VerifyPatientId", stakeholderID)
		if err != nil {
			return "", fmt.Errorf("patient verification failed: %v", err)
		}
		if !isPatient {
			return "", fmt.Errorf("no valid registered patient found for this identity")
		}
		return RolePatient, nil
	}

	return "", fmt.Errorf("unrecognised claimed role: %s", claimedRole)
}

func (c *AccountRecoveryContract) RegisterRecoveryInitiated(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	stakeholderID string,
	claimedRole string,
	reason string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	recoveryID = clean(recoveryID)
	stakeholderID = normalize(stakeholderID)
	reason = clean(reason)

	if recoveryID == "" || stakeholderID == "" || reason == "" {
		return fmt.Errorf("missing required fields")
	}

	existing, err := ctx.GetStub().GetState(recoveryKey(recoveryID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("recovery request already exists")
	}

	openIter, err := ctx.GetStub().GetStateByPartialCompositeKey("RECOVERYOPEN", []string{stakeholderID})
	if err != nil {
		return err
	}
	hasOpen := openIter.HasNext()
	openIter.Close()
	if hasOpen {
		return fmt.Errorf("stakeholder already has an open recovery request")
	}

	stakeholderRole, err := resolveStakeholderRole(ctx, stakeholderID, claimedRole)
	if err != nil {
		return err
	}

	role1, role2, err := requiredApproverPair(stakeholderRole)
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
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	rr := RecoveryRequest{
		RecoveryID:              recoveryID,
		StakeholderID:           stakeholderID,
		StakeholderRole:         stakeholderRole,
		SubmittedByEnrollmentID: enroll,
		SubmittedByMSP:          msp,
		SubmittedAt:             now,
		RequiredApproverRole1:   role1,
		RequiredApproverRole2:   role2,
		PolicyVersion:           PolicyVersion,

		EvidenceHistory: []EvidenceSubmission{},
		Messages:        []RecoveryMessage{},
		Approvals:       []Approval{},
		Status:          StatusInitiated,
		RecoveryType:    RecoveryTypeStandard,
		Reason:          reason,
		ExpiresAt:       now + submissionTTLSeconds,
		CreatedAt:       now,
		UpdatedAt:       now,
		Version:         1,
	}

	if err := c.saveRecoveryRequest(ctx, &rr); err != nil {
		return err
	}

	openKey, err := ctx.GetStub().CreateCompositeKey("RECOVERYOPEN", []string{stakeholderID, recoveryID})
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(openKey, []byte{0x00}); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(rr)
	_ = ctx.GetStub().SetEvent("RecoveryRequested", evBytes)

	return c.writeAudit(ctx, stakeholderID, recoveryID, ActionRegisterInitiated,
		fmt.Sprintf("role=%s pair=%s+%s", stakeholderRole, role1, role2))
}

func currentEvidence(rr *RecoveryRequest) *EvidenceSubmission {
	for i := range rr.EvidenceHistory {
		if rr.EvidenceHistory[i].SupersededStatus == EvidenceStatusCurrent {
			return &rr.EvidenceHistory[i]
		}
	}
	return nil
}

func (c *AccountRecoveryContract) SubmitEvidence(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	evidenceCID string,
	evidenceHash string,
	evidenceHashAlgo string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	recoveryID = clean(recoveryID)
	evidenceCID = clean(evidenceCID)
	evidenceHash = clean(evidenceHash)
	evidenceHashAlgo = clean(evidenceHashAlgo)
	if recoveryID == "" || evidenceCID == "" || evidenceHash == "" || evidenceHashAlgo == "" {
		return fmt.Errorf("missing required fields")
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	switch rr.Status {
	case StatusInitiated, StatusSubmitted, StatusEvidenceRequired, StatusApproved:

	default:
		return fmt.Errorf("evidence can no longer be submitted for this request (status=%s)", rr.Status)
	}
	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	trigger := ""
	if rr.EvidenceRequestPending {
		if rr.AdminRequestedRoundsUsed >= maxAdminRequestedRounds {
			return fmt.Errorf("admin-requested evidence round limit reached")
		}
		trigger = EvidenceTriggerAdminRequested
		rr.EvidenceRequestPending = false
		rr.AdminRequestedRoundsUsed++

		rr.Approvals = []Approval{}
	} else if len(rr.EvidenceHistory) == 0 {
		trigger = EvidenceTriggerInitial
	} else {
		if rr.SelfCorrectionUsed {
			return fmt.Errorf("self-correction limit reached — wait for admin review")
		}
		trigger = EvidenceTriggerSelfCorrection
		rr.SelfCorrectionUsed = true

		rr.Approvals = []Approval{}
	}

	if len(rr.EvidenceHistory) >= maxEvidenceVersions {
		return fmt.Errorf("maximum evidence submissions reached")
	}

	if cur := currentEvidence(rr); cur != nil {
		cur.SupersededStatus = EvidenceStatusSuperseded
	}
	rr.EvidenceHistory = append(rr.EvidenceHistory, EvidenceSubmission{
		Version:          len(rr.EvidenceHistory) + 1,
		EvidenceCID:      evidenceCID,
		EvidenceHash:     evidenceHash,
		EvidenceHashAlgo: evidenceHashAlgo,
		SubmittedAt:      now,
		Trigger:          trigger,
		SupersededStatus: EvidenceStatusCurrent,
	})
	rr.Status = StatusSubmitted
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionSubmitEvidence,
		fmt.Sprintf("trigger=%s version=%d", trigger, len(rr.EvidenceHistory)))
}

func (c *AccountRecoveryContract) RequestAdditionalEvidence(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	message string,
) error {
	recoveryID = clean(recoveryID)
	message = clean(message)
	if recoveryID == "" || message == "" {
		return fmt.Errorf("missing required fields")
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != rr.RequiredApproverRole1 && role != rr.RequiredApproverRole2 {
		return fmt.Errorf("%s is not a required approver for this recovery — required: %s, %s", role, rr.RequiredApproverRole1, rr.RequiredApproverRole2)
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if rr.Status != StatusSubmitted {
		return fmt.Errorf("cannot request additional evidence unless evidence is currently under review (status=%s)", rr.Status)
	}
	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}
	if rr.AdminRequestedRoundsUsed >= maxAdminRequestedRounds {
		return fmt.Errorf("admin-requested evidence round limit already reached — reject the request instead")
	}

	version := 0
	if cur := currentEvidence(rr); cur != nil {
		version = cur.Version
	}

	rr.EvidenceRequestPending = true
	rr.Status = StatusEvidenceRequired
	rr.Messages = append(rr.Messages, RecoveryMessage{
		From:             role,
		Text:             message,
		Timestamp:        now,
		EvidenceVersion:  version,
		RequiresResponse: true,
	})
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionRequestAdditionalEvid,
		fmt.Sprintf("role=%s evidenceVersion=%d", role, version))
}

func (c *AccountRecoveryContract) PostRecoveryMessage(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	text string,
) error {
	recoveryID = clean(recoveryID)
	text = clean(text)
	if recoveryID == "" || text == "" {
		return fmt.Errorf("missing required fields")
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}

	var from string
	switch {
	case role == rr.RequiredApproverRole1 || role == rr.RequiredApproverRole2:
		from = role
	case role == normalize(RolePortalService):
		from = MessageFromStakeholder
	default:
		return fmt.Errorf("unauthorized: caller is neither a required approver nor the portal service")
	}

	if len(rr.Messages) >= maxMessages {
		return fmt.Errorf("message limit reached for this recovery request")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	switch rr.Status {
	case StatusCompleted, StatusRejected, StatusExpired, StatusCancelled:
		return fmt.Errorf("cannot post a message on a finalised recovery (status=%s)", rr.Status)
	}
	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	version := 0
	if cur := currentEvidence(rr); cur != nil {
		version = cur.Version
	}

	rr.Messages = append(rr.Messages, RecoveryMessage{
		From:             from,
		Text:             text,
		Timestamp:        now,
		EvidenceVersion:  version,
		RequiresResponse: false,
	})
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionPostMessage,
		fmt.Sprintf("from=%s", from))
}

func (c *AccountRecoveryContract) ApproveRecoveryRequest(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	decision string,
	recoveryTypeVote string,
	reason string,
) error {
	decision = strings.ToUpper(clean(decision))
	if decision != ApprovalApprove && decision != ApprovalReject {
		return fmt.Errorf("decision must be APPROVE or REJECT")
	}
	recoveryTypeVote = normalize(recoveryTypeVote)
	if recoveryTypeVote != RecoveryTypeStandard && recoveryTypeVote != RecoveryTypeCompromise {
		return fmt.Errorf("recoveryTypeVote must be %s or %s", RecoveryTypeStandard, RecoveryTypeCompromise)
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	switch {
	case rr.Status == StatusSubmitted:

	case rr.Status == StatusEvidenceRequired && decision == ApprovalReject:

	default:
		return fmt.Errorf("recovery request is not awaiting approval (status=%s)", rr.Status)
	}
	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}

	if enroll == rr.SubmittedByEnrollmentID {
		return fmt.Errorf("submitter cannot also approve")
	}

	if prole, perr := invokeString(ctx, registrationCC, "GetParticipantRolePublic", enroll); perr == nil {
		if clean(stripJSONString(prole)) != "" {
			active, aerr := invokeBool(ctx, registrationCC, "IsParticipantActive", enroll)
			if aerr != nil {
				return fmt.Errorf("approver status check failed: %v", aerr)
			}
			if !active {
				return fmt.Errorf("approver %s is a deactivated participant and cannot approve a recovery", enroll)
			}
		}
	}

	if role != rr.RequiredApproverRole1 && role != rr.RequiredApproverRole2 {
		return fmt.Errorf("%s is not a required approver for this recovery — required: %s, %s", role, rr.RequiredApproverRole1, rr.RequiredApproverRole2)
	}
	for _, a := range rr.Approvals {
		if a.ApproverEnrollmentID == enroll {
			return fmt.Errorf("this approver has already voted")
		}
	}

	evidenceVersion := 0
	if cur := currentEvidence(rr); cur != nil {
		evidenceVersion = cur.Version
	}

	rr.Approvals = append(rr.Approvals, Approval{
		ApproverEnrollmentID: enroll,
		ApproverRole:         role,
		Decision:             decision,
		Timestamp:            now,
		CertHash:             certHash,
		Reason:               clean(reason),
		EvidenceVersion:      evidenceVersion,
		RecoveryTypeVote:     recoveryTypeVote,
	})
	rr.UpdatedAt = now
	rr.Version++

	if decision == ApprovalReject {
		rr.Status = StatusRejected
		rr.Outcome = "DENIED"
		rr.FinalizedAt = now
		if cur := currentEvidence(rr); cur != nil {
			cur.SupersededStatus = EvidenceStatusRejected
		}
		if serr := c.saveRecoveryRequest(ctx, rr); serr != nil {
			return serr
		}
		c.clearOpenMarker(ctx, rr.StakeholderID, rr.RecoveryID)
		return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionRejectRequest,
			fmt.Sprintf("approver=%s role=%s", enroll, role))
	}

	if hasRequiredQuorum(rr.Approvals, rr.RequiredApproverRole1, rr.RequiredApproverRole2) {
		rr.Status = StatusApproved

		rr.ExpiresAt = now + confirmationTTLSeconds

		rr.RecoveryType = RecoveryTypeStandard
		for _, a := range rr.Approvals {
			if a.Decision == ApprovalApprove && a.RecoveryTypeVote == RecoveryTypeCompromise {
				rr.RecoveryType = RecoveryTypeCompromise
				break
			}
		}

		if cur := currentEvidence(rr); cur != nil {
			cur.SupersededStatus = EvidenceStatusApproved
		}
	}

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionApproveRequest,
		fmt.Sprintf("approver=%s role=%s newStatus=%s recoveryType=%s", enroll, role, rr.Status, rr.RecoveryType))
}

func (c *AccountRecoveryContract) RecordNotificationSent(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	channelType string,
	recipientHash string,
	deliveryStatus string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	priorStatus := rr.Status
	switch priorStatus {
	case StatusApproved, StatusNotified, StatusEvidenceRequired, StatusCancelled:

	default:
		return fmt.Errorf("cannot record notification in the current state (status=%s)", priorStatus)
	}

	if priorStatus != StatusCancelled && rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	rr.NotificationChannel = clean(channelType)
	rr.NotificationRecipientHash = clean(recipientHash)
	rr.NotificationSentAt = now
	rr.NotificationDeliveryStatus = clean(deliveryStatus)
	if priorStatus == StatusApproved {
		rr.Status = StatusNotified
	}
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionNotificationSent,
		fmt.Sprintf("channel=%s deliveryStatus=%s priorStatus=%s newStatus=%s", channelType, deliveryStatus, priorStatus, rr.Status))
}

func (c *AccountRecoveryContract) ConfirmStakeholderRecovery(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	confirmationRef string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if rr.Status != StatusNotified {
		return fmt.Errorf("cannot confirm unless stakeholder has been notified (status=%s)", rr.Status)
	}
	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	rr.StakeholderConfirmed = true
	rr.StakeholderConfirmedAt = now
	rr.StakeholderConfirmationRef = clean(confirmationRef)
	rr.Status = StatusConfirmed
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionStakeholderConfirm,
		fmt.Sprintf("confirmationRef=%s", confirmationRef))
}

func (c *AccountRecoveryContract) RecordPasswordResetCompleted(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	resetReceiptRef string,
	wrappedDEKMetaJSON string,
	oldWalletRevocationRef string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	resetReceiptRef = clean(resetReceiptRef)
	oldWalletRevocationRef = clean(oldWalletRevocationRef)
	if resetReceiptRef == "" || oldWalletRevocationRef == "" {
		return fmt.Errorf("missing required fields")
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if rr.Status != StatusConfirmed {
		return fmt.Errorf("cannot complete reset unless the recovery has been confirmed (status=%s)", rr.Status)
	}

	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	rr.ResetReceiptRef = resetReceiptRef
	rr.WrappedDEKMetaJSON = clean(wrappedDEKMetaJSON)
	rr.OldWalletRevocationRef = oldWalletRevocationRef
	rr.Status = StatusCompleted
	rr.Outcome = "RECOVERED"
	rr.FinalizedAt = now
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	c.clearOpenMarker(ctx, rr.StakeholderID, rr.RecoveryID)

	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionResetCompleted,
		fmt.Sprintf("resetReceiptRef=%s recoveryType=%s oldWalletRevocationRef=%s", resetReceiptRef, rr.RecoveryType, oldWalletRevocationRef))
}

func (c *AccountRecoveryContract) CancelRecoveryRequest(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
	reason string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	recoveryID = clean(recoveryID)
	reason = clean(reason)
	if recoveryID == "" || reason == "" {
		return fmt.Errorf("missing required fields")
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	switch rr.Status {
	case StatusInitiated, StatusSubmitted, StatusEvidenceRequired:

	default:
		return fmt.Errorf("this recovery request can no longer be cancelled (status=%s)", rr.Status)
	}
	if rr.ExpiresAt > 0 && rr.ExpiresAt <= now {
		return expireRecovery(rr)
	}

	adminEngaged := len(rr.Approvals) > 0

	rr.Status = StatusCancelled
	rr.Outcome = "CANCELLED"
	rr.FinalizedAt = now
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	c.clearOpenMarker(ctx, rr.StakeholderID, rr.RecoveryID)

	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionCancelRequest,
		fmt.Sprintf("reason=%s adminEngaged=%t", reason, adminEngaged))
}

func (c *AccountRecoveryContract) ExpireRecoveryRequest(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
) error {
	if err := requireOneOf(ctx, RolePortalService); err != nil {
		return err
	}

	recoveryID = clean(recoveryID)
	if recoveryID == "" {
		return fmt.Errorf("missing required fields")
	}

	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return err
	}
	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	priorStatus := rr.Status
	switch priorStatus {
	case StatusCompleted, StatusRejected, StatusExpired, StatusCancelled:
		return fmt.Errorf("recovery request is already terminal (status=%s)", priorStatus)
	}
	if rr.ExpiresAt == 0 || rr.ExpiresAt > now {
		return fmt.Errorf("recovery request has not expired yet (expiresAt=%d now=%d)", rr.ExpiresAt, now)
	}

	rr.Status = StatusExpired
	rr.Outcome = "EXPIRED"
	rr.FinalizedAt = now
	rr.UpdatedAt = now
	rr.Version++

	if err := c.saveRecoveryRequest(ctx, rr); err != nil {
		return err
	}
	c.clearOpenMarker(ctx, rr.StakeholderID, rr.RecoveryID)

	return c.writeAudit(ctx, rr.StakeholderID, recoveryID, ActionExpired,
		fmt.Sprintf("priorStatus=%s expiresAt=%d", priorStatus, rr.ExpiresAt))
}

func (c *AccountRecoveryContract) GetRecoveryRequest(
	ctx contractapi.TransactionContextInterface,
	recoveryID string,
) (*RecoveryRequest, error) {
	rr, err := c.getRecoveryRequest(ctx, recoveryID)
	if err != nil {
		return nil, err
	}

	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role == RoleComplianceAdmin || role == normalize(RolePortalService) {
		return rr, nil
	}
	if role == rr.RequiredApproverRole1 || role == rr.RequiredApproverRole2 {
		return rr, nil
	}
	return nil, fmt.Errorf("unauthorized")
}

func (c *AccountRecoveryContract) ListPendingRecoveryRequestsForRole(
	ctx contractapi.TransactionContextInterface,
	adminRole string,
) ([]*RecoveryRequest, error) {
	callerRole, err := getRole(ctx)
	if err != nil {
		return nil, err
	}

	if callerRole != normalize(adminRole) && callerRole != normalize(RolePortalService) {
		return nil, fmt.Errorf("unauthorized: caller must hold the role being queried")
	}

	iter, err := ctx.GetStub().GetStateByRange("RECOVERY_", "RECOVERY_~")
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*RecoveryRequest{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var rr RecoveryRequest
		if err := json.Unmarshal(res.Value, &rr); err != nil {
			continue
		}
		if rr.Status != StatusSubmitted {
			continue
		}
		if rr.RequiredApproverRole1 == normalize(adminRole) || rr.RequiredApproverRole2 == normalize(adminRole) {
			normalizeRecoveryRequest(&rr)
			out = append(out, &rr)
		}
	}
	return out, nil
}

func (c *AccountRecoveryContract) GetRecoveryAuditTrail(
	ctx contractapi.TransactionContextInterface,
	stakeholderID string,
) ([]*RecoveryAudit, error) {
	if err := requireOneOf(ctx, RoleComplianceAdmin, RolePortalService); err != nil {
		return nil, err
	}

	prefix := "RECAUDIT_" + normalize(stakeholderID) + "_"
	iter, err := ctx.GetStub().GetStateByRange(prefix, prefix+"~")
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*RecoveryAudit{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var a RecoveryAudit
		if err := json.Unmarshal(res.Value, &a); err != nil {
			continue
		}
		out = append(out, &a)
	}
	return out, nil
}

func main() {
	cc, err := contractapi.NewChaincode(new(AccountRecoveryContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
