package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type ConsentContract struct {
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
)

func isAdminRole(role string) bool {
	r := normalize(role)
	return r == RoleIdentityAdmin ||
		r == RoleLifecycleAdmin ||
		r == RoleComplianceAdmin ||
		r == RoleEmergencyAdmin
}

const (
	channelName           = "mychannel"
	patientChaincode      = "patient_id"
	registrationChaincode = "registration"

	ConsentActive  = "ACTIVE"
	ConsentRevoked = "REVOKED"
	ConsentExpired = "EXPIRED"
	ConsentPending = "PENDING"

	DecisionAllow = "ALLOW"
	DecisionDeny  = "DENY"

	ConsentStatusApproved         = "APPROVED"
	ConsentStatusDenied           = "DENIED"
	ConsentStatusMismatch         = "MISMATCH"
	ConsentStatusExpired          = "EXPIRED"
	ConsentStatusRevoked          = "REVOKED"
	ConsentStatusNotFound         = "NOT_FOUND"
	ConsentStatusPending          = "PENDING"
	ConsentStatusCategoryMismatch = "CATEGORY_MISMATCH"
	ConsentStatusNotYetValid      = "NOT_YET_VALID"

	LawfulBasisExplicitConsent     = "explicit_consent"
	LawfulBasisVitalInterests      = "vital_interests"
	LawfulBasisPublicHealth        = "public_health"
	LawfulBasisScientificResearch  = "scientific_research"
	LawfulBasisLegalObligation     = "legal_obligation"
	LawfulBasisLegitimateInterests = "legitimate_interests"

	ActionCreateConsent     = "CREATE_CONSENT"
	ActionRequestConsent    = "REQUEST_CONSENT"
	ActionApproveRequest    = "APPROVE_REQUEST"
	ActionDenyRequest       = "DENY_REQUEST"
	ActionUpdateConsent     = "UPDATE_CONSENT"
	ActionUpdateScope       = "UPDATE_SCOPE"
	ActionRevokeConsent     = "REVOKE_CONSENT"
	ActionRevokeByDelegate  = "REVOKE_BY_DELEGATE"
	ActionRenewConsent      = "RENEW_CONSENT"
	ActionMarkExpired       = "MARK_EXPIRED"
	ActionDelegateAppointed = "DELEGATE_APPOINTED"
	ActionDelegateRevoked   = "DELEGATE_REVOKED"
	ActionReadByAdmin       = "READ_BY_ADMIN"
	ActionAddSignoff        = "ADD_SIGNOFF"
)

type Consent struct {
	ConsentID string `json:"consentID"`
	PatientID string `json:"patientID"`

	RequesterID string `json:"requesterID"`

	Purposes       []string `json:"purposes"`
	DataCategories []string `json:"dataCategories"`

	LawfulBasis     string `json:"lawfulBasis"`
	SpecialCategory string `json:"specialCategory"`

	PolicyDocHash string `json:"policyDocHash"`

	Status   string `json:"status"`
	Decision string `json:"decision"`

	NotBefore int64 `json:"notBefore"`
	ExpiryAt  int64 `json:"expiryAt"`

	OwnerEnrollmentID string `json:"ownerEnrollmentID"`
	OwnerMSP          string `json:"ownerMSP"`
	OwnerCertHash     string `json:"ownerCertHash"`

	Assisted         bool   `json:"assisted"`
	AssistedBy       string `json:"assistedBy"`
	AssistanceReason string `json:"assistanceReason"`

	WitnessID          string `json:"witnessID"`
	VerificationMethod string `json:"verificationMethod"`

	DelegateID          string `json:"delegateID"`
	DelegationExpiresAt int64  `json:"delegationExpiresAt"`
	DelegateAppointedAt int64  `json:"delegateAppointedAt"`

	Signatories       []string  `json:"signatories"`
	RequiredSignoffs  int       `json:"requiredSignoffs"`
	CollectedSignoffs []Signoff `json:"collectedSignoffs"`

	RenewedFromConsentID string `json:"renewedFromConsentID"`
	RenewalCount         int64  `json:"renewalCount"`

	Version int64 `json:"version"`

	CreatedAt  int64  `json:"createdAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	ApprovedAt int64  `json:"approvedAt"`
	ApprovedBy string `json:"approvedBy"`
}

type Signoff struct {
	Signatory string `json:"signatory"`
	Decision  string `json:"decision"`
	Timestamp int64  `json:"timestamp"`
	CertHash  string `json:"certHash"`
}

type ConsentAudit struct {
	ID        string `json:"id"`
	ConsentID string `json:"consentID"`
	Action    string `json:"action"`

	InvokerEnrollmentID string `json:"invokerEnrollmentID"`
	InvokerMSP          string `json:"invokerMSP"`
	InvokerRole         string `json:"invokerRole"`
	InvokerCertHash     string `json:"invokerCertHash"`

	ActingAs string `json:"actingAs"`

	Assisted         bool   `json:"assisted"`
	AssistedBy       string `json:"assistedBy"`
	AssistanceReason string `json:"assistanceReason"`

	WitnessID          string `json:"witnessID"`
	VerificationMethod string `json:"verificationMethod"`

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

func normalizeUpper(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func txTime(ctx contractapi.TransactionContextInterface) (int64, error) {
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

func consentKey(id string) string {
	return "CONSENT_" + clean(id)
}

func auditKey(id, txID, action string) string {
	return "AUDIT_" + clean(id) + "_" + clean(txID) + "_" + normalize(action)
}

func validDecision(decision string) bool {
	d := normalizeUpper(decision)
	return d == DecisionAllow || d == DecisionDeny
}

func validLawfulBasis(b string) bool {
	bb := normalize(b)
	return bb == LawfulBasisExplicitConsent ||
		bb == LawfulBasisVitalInterests ||
		bb == LawfulBasisPublicHealth ||
		bb == LawfulBasisScientificResearch ||
		bb == LawfulBasisLegalObligation ||
		bb == LawfulBasisLegitimateInterests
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

func ccCall(ctx contractapi.TransactionContextInterface, cc string, fn string, args ...string) (string, error) {
	var byteArgs [][]byte
	byteArgs = append(byteArgs, []byte(fn))
	for _, a := range args {
		byteArgs = append(byteArgs, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, byteArgs, channelName)
	if resp.Status != 200 {
		return "", fmt.Errorf("%s.%s failed: %s", cc, fn, resp.Message)
	}
	return clean(string(resp.Payload)), nil
}

func stripJSONString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func (c *ConsentContract) validatePatient(ctx contractapi.TransactionContextInterface, patientID string) error {
	patientID = clean(patientID)
	if patientID == "" {
		return fmt.Errorf("patientID required")
	}
	ok, err := ccCall(ctx, patientChaincode, "VerifyPatientId", patientID)
	if err != nil {
		return fmt.Errorf("invalid patient: %v", err)
	}
	if !strings.EqualFold(stripJSONString(ok), "true") {
		return fmt.Errorf("invalid patient")
	}
	return nil
}

func (c *ConsentContract) verifyOwnerOrGuardian(ctx contractapi.TransactionContextInterface, patientID string) (bool, string, error) {
	ok, err := ccCall(ctx, patientChaincode, "IsPatientOwner", patientID)
	if err != nil {
		return false, "", err
	}
	if strings.EqualFold(stripJSONString(ok), "true") {
		return true, "owner", nil
	}
	ok2, err := ccCall(ctx, patientChaincode, "IsPatientRepresentative", patientID, "manage_consent")
	if err != nil {
		return false, "", err
	}
	if strings.EqualFold(stripJSONString(ok2), "true") {
		return true, "guardian", nil
	}
	return false, "", nil
}

func (c *ConsentContract) validateRequester(ctx contractapi.TransactionContextInterface, requesterID string) error {
	requesterID = clean(requesterID)
	if requesterID == "" {
		return fmt.Errorf("requesterID required")
	}
	ok, err := ccCall(ctx, registrationChaincode, "IsParticipantActive", requesterID)
	if err != nil {
		return fmt.Errorf("requester validation failed: %v", err)
	}
	if !strings.EqualFold(stripJSONString(ok), "true") {
		return fmt.Errorf("requester not registered")
	}
	return nil
}

func (c *ConsentContract) getConsentInternal(ctx contractapi.TransactionContextInterface, consentID string) (*Consent, error) {
	consentID = clean(consentID)
	if consentID == "" {
		return nil, fmt.Errorf("consentID required")
	}
	b, err := ctx.GetStub().GetState(consentKey(consentID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("consent not found")
	}
	var obj Consent
	if err := json.Unmarshal(b, &obj); err != nil {
		return nil, err
	}
	return &obj, nil
}

func (c *ConsentContract) saveConsent(ctx contractapi.TransactionContextInterface, obj *Consent) error {
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(consentKey(obj.ConsentID), b); err != nil {
		return err
	}

	patientIdxKey, err := ctx.GetStub().CreateCompositeKey("CONSENT_BY_PATIENT", []string{normalize(obj.PatientID), obj.ConsentID})
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(patientIdxKey, b); err != nil {
		return err
	}
	requesterIdxKey, err := ctx.GetStub().CreateCompositeKey("CONSENT_BY_REQUESTER", []string{normalize(obj.RequesterID), obj.ConsentID})
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(requesterIdxKey, b)
}

func (c *ConsentContract) writeAudit(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	action string,
	details string,
	actingAs string,
	assisted bool,
	assistedBy string,
	assistanceReason string,
	witnessID string,
	verificationMethod string,
) error {
	now, err := txTime(ctx)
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
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}

	txID := ctx.GetStub().GetTxID()
	audit := ConsentAudit{
		ID:                  txID + ":" + action,
		ConsentID:           clean(consentID),
		Action:              normalizeUpper(action),
		InvokerEnrollmentID: enrollmentID,
		InvokerMSP:          msp,
		InvokerRole:         role,
		InvokerCertHash:     certHash,
		ActingAs:            normalize(actingAs),
		Assisted:            assisted,
		AssistedBy:          clean(assistedBy),
		AssistanceReason:    clean(assistanceReason),
		WitnessID:           clean(witnessID),
		VerificationMethod:  clean(verificationMethod),
		Timestamp:           now,
		Details:             clean(details),
		TxID:                txID,
	}
	key := auditKey(consentID, txID, action)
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

func parseStringArrayJSON(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, err
	}
	for i := range out {
		out[i] = normalize(out[i])
	}
	return out, nil
}

func (c *ConsentContract) CreateConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	decision string,
	notBefore int64,
	expiryAt int64,
	signatoriesJSON string,
	requiredSignoffs int,
	assisted bool,
	assistanceReason string,
	witnessID string,
	verificationMethod string,
	onBehalfOfEnrollmentID string,
) error {
	consentID = clean(consentID)
	patientID = clean(patientID)
	requesterID = normalize(requesterID)
	lawfulBasis = normalize(lawfulBasis)
	specialCategory = normalize(specialCategory)
	policyDocHash = clean(policyDocHash)
	decision = normalizeUpper(decision)

	if consentID == "" || patientID == "" || requesterID == "" {
		return fmt.Errorf("missing required fields")
	}
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}
	if !validLawfulBasis(lawfulBasis) {
		return fmt.Errorf("invalid or missing lawfulBasis")
	}
	if policyDocHash == "" {
		return fmt.Errorf("policyDocHash required (GDPR Art. 7(1))")
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != RolePatient && role != RoleConsentAuthorityService {
		return fmt.Errorf("unauthorized role: %s", role)
	}

	if err := c.validatePatient(ctx, patientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, requesterID); err != nil {
		return err
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	actingEnroll := enroll
	var authorized bool
	var actingAs string
	if role == RoleConsentAuthorityService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for consent-authority-service calls")
		}
		actingEnroll = onBehalfOfEnrollmentID

		ok, err := ccCall(ctx, patientChaincode, "IsPatientOwnerOf", patientID, actingEnroll)
		if err != nil {
			return err
		}
		if strings.EqualFold(stripJSONString(ok), "true") {
			authorized, actingAs = true, "owner"
		} else {
			ok2, err := ccCall(ctx, patientChaincode, "IsActiveGuardianOf", patientID, actingEnroll, "manage_consent")
			if err != nil {
				return err
			}
			if strings.EqualFold(stripJSONString(ok2), "true") {
				authorized, actingAs = true, "guardian"
			}
		}
	} else {
		authorized, actingAs, err = c.verifyOwnerOrGuardian(ctx, patientID)
		if err != nil {
			return err
		}
	}
	if !authorized {
		return fmt.Errorf("not patient owner or active guardian with manage_consent scope")
	}

	return c.createConsentInternal(ctx, consentID, patientID, requesterID,
		purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory, policyDocHash,
		decision, notBefore, expiryAt, signatoriesJSON, requiredSignoffs,
		assisted, assistanceReason, witnessID, verificationMethod, actingAs, actingEnroll)
}

func (c *ConsentContract) createConsentInternal(
	ctx contractapi.TransactionContextInterface,
	consentID, patientID, requesterID string,
	purposesJSON, dataCategoriesJSON string,
	lawfulBasis, specialCategory, policyDocHash string,
	decision string,
	notBefore, expiryAt int64,
	signatoriesJSON string,
	requiredSignoffs int,
	assisted bool,
	assistanceReason, witnessID, verificationMethod string,
	actingAs string,
	actingEnrollmentID string,
) error {
	if actingAs == "owner" || actingAs == "vc_owner" {
		canConsent, err := ccCall(ctx, patientChaincode, "CanPatientSelfConsent", patientID)
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(canConsent), "true") {
			return fmt.Errorf("patient lacks capacity to consent directly; a guardian with manage_consent scope must act instead")
		}
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON: %v", err)
	}
	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	dataCategories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON: %v", err)
	}

	if len(dataCategories) == 0 {
		return fmt.Errorf("at least one data category required")
	}
	signatories, err := parseStringArrayJSON(signatoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid signatories JSON: %v", err)
	}

	existing, err := ctx.GetStub().GetState(consentKey(consentID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("consent already exists")
	}

	now, err := txTime(ctx)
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

	assistedBy := ""
	if assisted {
		assistedBy = actingEnrollmentID
		if clean(assistanceReason) == "" {
			return fmt.Errorf("assistance reason required")
		}
		if clean(witnessID) == "" {
			return fmt.Errorf("witnessID required for assisted consent")
		}
		if clean(verificationMethod) == "" {
			return fmt.Errorf("verification method required for assisted consent")
		}
	}
	if actingAs == "guardian" {
		assisted = true
		assistedBy = actingEnrollmentID
		if assistanceReason == "" {
			assistanceReason = "guardian acting on behalf of patient"
		}
	}

	status := ConsentActive
	if expiryAt > 0 && expiryAt <= now {
		status = ConsentExpired
	}
	if len(signatories) > 0 && requiredSignoffs > 0 && requiredSignoffs > 1 {
		seen := map[string]bool{}
		for _, s := range signatories {
			sig := normalize(s)
			if sig == "" {
				return fmt.Errorf("signatory list contains an empty entry")
			}
			if seen[sig] {
				return fmt.Errorf("signatory %s listed more than once", s)
			}
			seen[sig] = true
		}
		if requiredSignoffs > len(signatories) {
			return fmt.Errorf("requiredSignoffs (%d) exceeds the number of signatories (%d)",
				requiredSignoffs, len(signatories))
		}
		status = ConsentPending
	}

	obj := Consent{
		ConsentID:          consentID,
		PatientID:          patientID,
		RequesterID:        requesterID,
		Purposes:           purposes,
		DataCategories:     dataCategories,
		LawfulBasis:        lawfulBasis,
		SpecialCategory:    specialCategory,
		PolicyDocHash:      policyDocHash,
		Status:             status,
		Decision:           decision,
		NotBefore:          notBefore,
		ExpiryAt:           expiryAt,
		OwnerEnrollmentID:  actingEnrollmentID,
		OwnerMSP:           msp,
		OwnerCertHash:      certHash,
		Assisted:           assisted,
		AssistedBy:         assistedBy,
		AssistanceReason:   clean(assistanceReason),
		WitnessID:          clean(witnessID),
		VerificationMethod: clean(verificationMethod),

		Signatories:       normalizeAll(signatories),
		RequiredSignoffs:  requiredSignoffs,
		CollectedSignoffs: []Signoff{{Signatory: actingEnrollmentID, Decision: decision, Timestamp: now, CertHash: certHash}},
		Version:           1,
		CreatedAt:         now,
		UpdatedAt:         now,
		ApprovedAt:        now,
		ApprovedBy:        actingEnrollmentID,
	}

	if err := c.saveConsent(ctx, &obj); err != nil {
		return err
	}

	if status == ConsentPending {
		idxKey, err := ctx.GetStub().CreateCompositeKey("CONSENT_IDX", []string{normalize(patientID), normalize(requesterID), consentID})
		if err != nil {
			return err
		}
		if err := ctx.GetStub().PutState(idxKey, []byte{0x00}); err != nil {
			return err
		}
	}
	evBytes, _ := json.Marshal(obj)
	_ = ctx.GetStub().SetEvent("ConsentCreated", evBytes)

	if err := c.writeAudit(ctx, consentID, ActionCreateConsent,
		fmt.Sprintf("status=%s decision=%s purposes=%d categories=%d", status, decision, len(purposes), len(dataCategories)),
		actingAs, assisted, assistedBy, assistanceReason, witnessID, verificationMethod); err != nil {
		return err
	}

	if actingAs == "owner" || actingAs == "vc_owner" {
		_ = c.supersedeConflictingConsents(ctx, patientID, requesterID, purposes, dataCategories, consentID)
	}
	return nil
}

const vcFreshnessWindowSeconds = 600

type vcEnvelope struct {
	DID            string   `json:"did"`
	ConsentID      string   `json:"consentID"`
	PatientID      string   `json:"patientID"`
	RequesterID    string   `json:"requesterID"`
	Purposes       []string `json:"purposes"`
	DataCategories []string `json:"dataCategories"`
	LawfulBasis    string   `json:"lawfulBasis"`
	PolicyDocHash  string   `json:"policyDocHash"`
	NotBefore      int64    `json:"notBefore"`
	ExpiryAt       int64    `json:"expiryAt"`
	IssuedAt       int64    `json:"issuedAt"`
	Signature      string   `json:"signature"`
}

func vcCanonicalString(e vcEnvelope) string {
	fields := []string{
		e.DID,
		e.ConsentID,
		e.PatientID,
		e.RequesterID,
		strings.Join(e.Purposes, ","),
		strings.Join(e.DataCategories, ","),
		e.LawfulBasis,
		e.PolicyDocHash,
		strconv.FormatInt(e.NotBefore, 10),
		strconv.FormatInt(e.ExpiryAt, 10),
		strconv.FormatInt(e.IssuedAt, 10),
	}
	return strings.Join(fields, "\n")
}

func (c *ConsentContract) verifyVC(
	ctx contractapi.TransactionContextInterface,
	vcJSON string,
	consentID, patientID, requesterID string,
	purposes, dataCategories []string,
	lawfulBasis, policyDocHash string,
	notBefore, expiryAt int64,
) (bool, error) {
	var env vcEnvelope
	if err := json.Unmarshal([]byte(vcJSON), &env); err != nil {
		return false, fmt.Errorf("invalid VC envelope JSON: %v", err)
	}

	if env.ConsentID != consentID || env.PatientID != patientID ||
		env.RequesterID != requesterID || env.LawfulBasis != lawfulBasis ||
		env.PolicyDocHash != policyDocHash || env.NotBefore != notBefore ||
		env.ExpiryAt != expiryAt ||
		strings.Join(env.Purposes, ",") != strings.Join(purposes, ",") ||
		strings.Join(env.DataCategories, ",") != strings.Join(dataCategories, ",") {
		return false, fmt.Errorf("VC envelope does not match requested consent parameters")
	}

	now, err := txTime(ctx)
	if err != nil {
		return false, err
	}
	if env.IssuedAt <= 0 || now-env.IssuedAt > vcFreshnessWindowSeconds || env.IssuedAt > now {
		return false, fmt.Errorf("VC envelope is stale or has an invalid issuedAt")
	}

	pubKeyRaw, err := ccCall(ctx, patientChaincode, "GetPatientDID", patientID)
	if err != nil {
		return false, fmt.Errorf("no DID registered for patient %s: %v", patientID, err)
	}
	var didView struct {
		PatientDID          string `json:"patientDID"`
		PatientDIDPublicKey string `json:"patientDIDPublicKey"`
	}
	if err := json.Unmarshal([]byte(pubKeyRaw), &didView); err != nil {
		return false, fmt.Errorf("malformed GetPatientDID response: %v", err)
	}
	if didView.PatientDID != env.DID {
		return false, fmt.Errorf("VC signed by a DID that does not match the patient's registered DID")
	}

	pubKeyBytes, err := base64.StdEncoding.DecodeString(didView.PatientDIDPublicKey)
	if err != nil || len(pubKeyBytes) != ed25519.PublicKeySize {
		return false, fmt.Errorf("invalid registered public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return false, fmt.Errorf("invalid signature encoding")
	}

	if !ed25519.Verify(pubKeyBytes, []byte(vcCanonicalString(env)), sigBytes) {
		return false, fmt.Errorf("VC signature verification failed")
	}
	return true, nil
}

func (c *ConsentContract) verifyVCConsentDID(
	ctx contractapi.TransactionContextInterface,
	vcJSON string,
	consentID, patientID, requesterID string,
	purposes, dataCategories []string,
	lawfulBasis, policyDocHash string,
	notBefore, expiryAt int64,
) (bool, error) {
	var env vcEnvelope
	if err := json.Unmarshal([]byte(vcJSON), &env); err != nil {
		return false, fmt.Errorf("invalid VC envelope JSON: %v", err)
	}

	if env.ConsentID != consentID || env.PatientID != patientID ||
		env.RequesterID != requesterID || env.LawfulBasis != lawfulBasis ||
		env.PolicyDocHash != policyDocHash || env.NotBefore != notBefore ||
		env.ExpiryAt != expiryAt ||
		strings.Join(env.Purposes, ",") != strings.Join(purposes, ",") ||
		strings.Join(env.DataCategories, ",") != strings.Join(dataCategories, ",") {
		return false, fmt.Errorf("VC envelope does not match requested consent parameters")
	}

	now, err := txTime(ctx)
	if err != nil {
		return false, err
	}
	if env.IssuedAt <= 0 || now-env.IssuedAt > vcFreshnessWindowSeconds || env.IssuedAt > now {
		return false, fmt.Errorf("VC envelope is stale or has an invalid issuedAt")
	}

	pubKeyRaw, err := ccCall(ctx, patientChaincode, "GetPatientConsentDID", patientID)
	if err != nil {
		return false, fmt.Errorf("no consent DID registered for patient %s: %v", patientID, err)
	}
	var didView struct {
		PatientConsentDID          string `json:"patientConsentDID"`
		PatientConsentDIDPublicKey string `json:"patientConsentDIDPublicKey"`
	}
	if err := json.Unmarshal([]byte(pubKeyRaw), &didView); err != nil {
		return false, fmt.Errorf("malformed GetPatientConsentDID response: %v", err)
	}
	if didView.PatientConsentDID != env.DID {
		return false, fmt.Errorf("VC signed by a DID that does not match the patient's registered consent DID")
	}

	pubKeyBytes, err := base64.StdEncoding.DecodeString(didView.PatientConsentDIDPublicKey)
	if err != nil || len(pubKeyBytes) != ed25519.PublicKeySize {
		return false, fmt.Errorf("invalid registered public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(env.Signature)
	if err != nil {
		return false, fmt.Errorf("invalid signature encoding")
	}

	if !ed25519.Verify(pubKeyBytes, []byte(vcCanonicalString(env)), sigBytes) {
		return false, fmt.Errorf("VC signature verification failed")
	}
	return true, nil
}

func (c *ConsentContract) CreateConsentWithVC(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	decision string,
	notBefore int64,
	expiryAt int64,
	vcJSON string,
) error {
	consentID = clean(consentID)
	patientID = clean(patientID)
	requesterID = normalize(requesterID)
	lawfulBasis = normalize(lawfulBasis)
	specialCategory = normalize(specialCategory)
	policyDocHash = clean(policyDocHash)
	decision = normalizeUpper(decision)

	if consentID == "" || patientID == "" || requesterID == "" {
		return fmt.Errorf("missing required fields")
	}
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}
	if !validLawfulBasis(lawfulBasis) {
		return fmt.Errorf("invalid or missing lawfulBasis")
	}
	if policyDocHash == "" {
		return fmt.Errorf("policyDocHash required (GDPR Art. 7(1))")
	}

	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}
	if err := c.validatePatient(ctx, patientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, requesterID); err != nil {
		return err
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON: %v", err)
	}
	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	dataCategories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON: %v", err)
	}

	ok, err := c.verifyVC(ctx, vcJSON, consentID, patientID, requesterID,
		purposes, dataCategories, lawfulBasis, policyDocHash, notBefore, expiryAt)
	if err != nil {
		return fmt.Errorf("VC verification failed: %v", err)
	}
	if !ok {
		return fmt.Errorf("VC verification failed")
	}

	return c.createConsentInternal(ctx, consentID, patientID, requesterID,
		purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory, policyDocHash,
		decision, notBefore, expiryAt,
		"[]", 0,
		false, "", "", "",
		"vc_owner", patientID,
	)
}

func (c *ConsentContract) CreateConsentWithVCByDID(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientDID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	decision string,
	notBefore int64,
	expiryAt int64,
	vcJSON string,
) error {
	consentID = clean(consentID)
	patientDID = clean(patientDID)
	requesterID = normalize(requesterID)
	lawfulBasis = normalize(lawfulBasis)
	specialCategory = normalize(specialCategory)
	policyDocHash = clean(policyDocHash)
	decision = normalizeUpper(decision)

	if consentID == "" || patientDID == "" || requesterID == "" {
		return fmt.Errorf("missing required fields")
	}
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}
	if !validLawfulBasis(lawfulBasis) {
		return fmt.Errorf("invalid or missing lawfulBasis")
	}
	if policyDocHash == "" {
		return fmt.Errorf("policyDocHash required (GDPR Art. 7(1))")
	}

	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}

	patientID, err := ccCall(ctx, patientChaincode, "GetInternalIDByPatientDID", patientDID)
	if err != nil {
		return fmt.Errorf("could not resolve patientDID: %v", err)
	}
	patientID = clean(patientID)
	if patientID == "" {
		return fmt.Errorf("could not resolve patientDID to an internal patient")
	}

	if err := c.validatePatient(ctx, patientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, requesterID); err != nil {
		return err
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON: %v", err)
	}
	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	dataCategories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON: %v", err)
	}

	ok, err := c.verifyVC(ctx, vcJSON, consentID, patientID, requesterID,
		purposes, dataCategories, lawfulBasis, policyDocHash, notBefore, expiryAt)
	if err != nil {
		return fmt.Errorf("VC verification failed: %v", err)
	}
	if !ok {
		return fmt.Errorf("VC verification failed")
	}

	return c.createConsentInternal(ctx, consentID, patientID, requesterID,
		purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory, policyDocHash,
		decision, notBefore, expiryAt,
		"[]", 0,
		false, "", "", "",
		"vc_owner", patientID,
	)
}

func (c *ConsentContract) CreateConsentWithVCByConsentDID(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientConsentDID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	decision string,
	notBefore int64,
	expiryAt int64,
	vcJSON string,
) error {
	consentID = clean(consentID)
	patientConsentDID = clean(patientConsentDID)
	requesterID = normalize(requesterID)
	lawfulBasis = normalize(lawfulBasis)
	specialCategory = normalize(specialCategory)
	policyDocHash = clean(policyDocHash)
	decision = normalizeUpper(decision)

	if consentID == "" || patientConsentDID == "" || requesterID == "" {
		return fmt.Errorf("missing required fields")
	}
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}
	if !validLawfulBasis(lawfulBasis) {
		return fmt.Errorf("invalid or missing lawfulBasis")
	}
	if policyDocHash == "" {
		return fmt.Errorf("policyDocHash required (GDPR Art. 7(1))")
	}

	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}

	patientID, err := ccCall(ctx, patientChaincode, "GetInternalIDByPatientConsentDID", patientConsentDID)
	if err != nil {
		return fmt.Errorf("could not resolve patientConsentDID: %v", err)
	}
	patientID = clean(patientID)
	if patientID == "" {
		return fmt.Errorf("could not resolve patientConsentDID to an internal patient")
	}

	if err := c.validatePatient(ctx, patientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, requesterID); err != nil {
		return err
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON: %v", err)
	}
	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	dataCategories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON: %v", err)
	}

	ok, err := c.verifyVCConsentDID(ctx, vcJSON, consentID, patientID, requesterID,
		purposes, dataCategories, lawfulBasis, policyDocHash, notBefore, expiryAt)
	if err != nil {
		return fmt.Errorf("VC verification failed: %v", err)
	}
	if !ok {
		return fmt.Errorf("VC verification failed")
	}

	return c.createConsentInternal(ctx, consentID, patientID, requesterID,
		purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory, policyDocHash,
		decision, notBefore, expiryAt,
		"[]", 0,
		false, "", "", "",
		"vc_owner", patientID,
	)
}

func (c *ConsentContract) RequestConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	notBefore int64,
	expiryAt int64,
) error {
	if err := requireOneOf(ctx, RolePatient, RoleDoctor, RoleNurse, RoleResearcher, RoleAuthorizedClinician, RoleIdentityAdmin, RolePortalService); err != nil {
		return err
	}

	purposes, _ := parseStringArrayJSON(purposesJSON)
	categories, _ := parseStringArrayJSON(dataCategoriesJSON)
	signature := computeRequestSignature(requesterID, purposes, categories, "")

	outcome, err := c.checkConsentFatigue(ctx, patientID, requesterID,
		signature, specialCategory, lawfulBasis, "")
	if err != nil {
		return err
	}

	switch outcome.Tier {
	case FatigueTierBlacklisted:
		return fmt.Errorf("consent request refused: requester is on the patient's blacklist " +
			"(use RequestConsentWithFatigueCheck for a recorded outcome)")
	case FatigueTierBlockedCooldown:
		return fmt.Errorf("consent request refused: %s "+
			"(use RequestConsentWithFatigueCheck for a recorded outcome)", outcome.Reason)
	}

	if err := c.requestConsentInternal(ctx, consentID, patientID, requesterID,
		purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory,
		policyDocHash, notBefore, expiryAt); err != nil {
		return err
	}

	histOutcome := "ALLOWED"
	bypassBasis := ""
	if outcome.Tier == FatigueTierMandatoryBypass {
		histOutcome = "BYPASSED"
		bypassBasis = outcome.BypassBasis
	}
	_ = c.saveRequestHistory(ctx, patientID, requesterID, signature,
		purposes, categories, specialCategory, "", lawfulBasis,
		histOutcome, "", bypassBasis, consentID, "")

	if outcome.Tier == FatigueTierMandatoryBypass {
		_ = c.writeAudit(ctx, "fatigue:"+normalize(patientID), ActionMandatoryBypass,
			"basis="+outcome.BypassBasis, "system", false, "", "", "", "")
	}
	return nil
}

func (c *ConsentContract) requestConsentInternal(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	notBefore int64,
	expiryAt int64,
) error {
	consentID = clean(consentID)
	patientID = clean(patientID)
	requesterID = normalize(requesterID)
	lawfulBasis = normalize(lawfulBasis)
	specialCategory = normalize(specialCategory)
	policyDocHash = clean(policyDocHash)

	if consentID == "" || patientID == "" || requesterID == "" {
		return fmt.Errorf("missing required fields")
	}
	if !validLawfulBasis(lawfulBasis) {
		return fmt.Errorf("invalid or missing lawfulBasis")
	}
	if policyDocHash == "" {
		return fmt.Errorf("policyDocHash required (GDPR Art. 7(1))")
	}

	if err := requireOneOf(ctx, RolePatient, RoleDoctor, RoleNurse, RoleResearcher, RoleAuthorizedClinician, RoleIdentityAdmin, RolePortalService); err != nil {
		return err
	}

	if err := c.validatePatient(ctx, patientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, requesterID); err != nil {
		return err
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON: %v", err)
	}
	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	dataCategories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON: %v", err)
	}

	if len(dataCategories) == 0 {
		return fmt.Errorf("at least one data category required")
	}

	existing, err := ctx.GetStub().GetState(consentKey(consentID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("consent already exists")
	}

	now, err := txTime(ctx)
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
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}

	obj := Consent{
		ConsentID:         consentID,
		PatientID:         patientID,
		RequesterID:       requesterID,
		Purposes:          purposes,
		DataCategories:    dataCategories,
		LawfulBasis:       lawfulBasis,
		SpecialCategory:   specialCategory,
		PolicyDocHash:     policyDocHash,
		Status:            ConsentPending,
		Decision:          "",
		NotBefore:         notBefore,
		ExpiryAt:          expiryAt,
		OwnerEnrollmentID: patientID,
		OwnerMSP:          msp,
		OwnerCertHash:     certHash,

		Signatories:       []string{},
		CollectedSignoffs: []Signoff{},
		Version:           1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if idxKey, ierr := ctx.GetStub().CreateCompositeKey("CONSENT_IDX",
		[]string{normalize(obj.PatientID), normalize(obj.RequesterID), obj.ConsentID}); ierr == nil {
		if err := ctx.GetStub().PutState(idxKey, []byte(obj.ConsentID)); err != nil {
			return err
		}
	}

	if err := c.saveConsent(ctx, &obj); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(obj)
	_ = ctx.GetStub().SetEvent("ConsentRequested", evBytes)

	return c.writeAudit(ctx, consentID, ActionRequestConsent,
		fmt.Sprintf("staged by %s for requester=%s", enroll, requesterID),
		"requester", false, "", "", "", "")
}

func (c *ConsentContract) ApproveConsentRequest(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	decision string,
	reason string,
	onBehalfOfEnrollmentID string,
	modifiedExpiryAt int64,
) error {
	decision = normalizeUpper(decision)
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if isAdminRole(role) {
		return fmt.Errorf("admin cannot approve consent; only owner / delegate / guardian may approve")
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}
	if obj.Status != ConsentPending {
		return fmt.Errorf("consent is not pending (status=%s)", obj.Status)
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	actingEnroll := enroll
	if role == RolePortalService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
		}
		actingEnroll = onBehalfOfEnrollmentID
	}

	actingAs := ""

	if actingEnroll == normalize(obj.OwnerEnrollmentID) && actingEnroll == normalize(obj.PatientID) {
		canConsent, err := ccCall(ctx, patientChaincode, "CanPatientSelfConsent", obj.PatientID)
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(canConsent), "true") {
			return fmt.Errorf("patient lacks capacity to consent directly; a guardian with manage_consent scope must act instead")
		}
		actingAs = "owner"
	} else if obj.DelegateID != "" && actingEnroll == normalize(obj.DelegateID) {
		now2, _ := txTime(ctx)
		if obj.DelegationExpiresAt > 0 && obj.DelegationExpiresAt <= now2 {
			return fmt.Errorf("delegation expired")
		}
		actingAs = "delegate"
	} else if role == RolePortalService {
		ok, err := ccCall(ctx, patientChaincode, "IsActiveGuardianOf", obj.PatientID, actingEnroll, "manage_consent")
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(ok), "true") {
			return fmt.Errorf("not authorized to approve")
		}
		actingAs = "guardian"
	} else {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, obj.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("not authorized to approve")
		}
		actingAs = who
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}

	if len(obj.Signatories) > 0 && obj.RequiredSignoffs > 1 {
		isSignatory := false
		for _, s := range obj.Signatories {
			if normalize(s) == actingEnroll {
				isSignatory = true
				break
			}
		}
		if !isSignatory {
			return fmt.Errorf("not a named signatory on this consent")
		}
		for _, s := range obj.CollectedSignoffs {
			if normalize(s.Signatory) == actingEnroll {
				return fmt.Errorf("this signatory has already signed off")
			}
		}
	}

	obj.CollectedSignoffs = append(obj.CollectedSignoffs, Signoff{
		Signatory: actingEnroll,
		Decision:  decision,
		Timestamp: now,
		CertHash:  certHash,
	})

	expiryModified := false
	if decision == DecisionAllow && modifiedExpiryAt != 0 {
		if modifiedExpiryAt <= now {
			return fmt.Errorf("modified expiry must be in the future")
		}
		if obj.ExpiryAt > 0 && modifiedExpiryAt > obj.ExpiryAt {
			return fmt.Errorf("modified expiry cannot exceed the originally requested duration")
		}
		obj.ExpiryAt = modifiedExpiryAt
		expiryModified = true
	}

	finalize := false
	if len(obj.Signatories) > 0 && obj.RequiredSignoffs > 1 {
		counted := map[string]bool{}
		approveCount := 0
		for _, s := range obj.CollectedSignoffs {
			if normalizeUpper(s.Decision) != DecisionAllow {
				continue
			}
			sig := normalize(s.Signatory)
			if counted[sig] {
				continue
			}
			isSignatory := false
			for _, m := range obj.Signatories {
				if normalize(m) == sig {
					isSignatory = true
					break
				}
			}
			if !isSignatory {
				continue
			}
			counted[sig] = true
			approveCount++
		}
		if approveCount >= obj.RequiredSignoffs {
			finalize = true
		}
		if decision == DecisionDeny {
			obj.Decision = DecisionDeny
			obj.Status = ConsentRevoked
			finalize = true
		}
	} else {
		finalize = true
	}

	if finalize {
		obj.Decision = decision
		obj.ApprovedAt = now
		obj.ApprovedBy = actingEnroll
		if decision == DecisionAllow {
			if obj.ExpiryAt <= 0 {
				return fmt.Errorf("cannot activate a consent with no expiry; supply modifiedExpiryAt or re-request with an expiryAt")
			}
			obj.Status = ConsentActive
			if obj.ExpiryAt > 0 && obj.ExpiryAt <= now {
				obj.Status = ConsentExpired
			}
		} else {
			obj.Status = ConsentRevoked
		}
	}

	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}

	if finalize {
		idxKey, err := ctx.GetStub().CreateCompositeKey("CONSENT_IDX", []string{normalize(obj.PatientID), normalize(obj.RequesterID), consentID})
		if err == nil {
			_ = ctx.GetStub().DelState(idxKey)
		}
	}

	action := ActionApproveRequest
	eventName := "ConsentApproved"
	if decision == DecisionDeny {
		action = ActionDenyRequest
		eventName = "ConsentDenied"
	}
	evBytes, _ := json.Marshal(obj)
	_ = ctx.GetStub().SetEvent(eventName, evBytes)

	return c.writeAudit(ctx, consentID, action,
		fmt.Sprintf("decision=%s actingAs=%s reason=%s expiryModified=%v", decision, actingAs, clean(reason), expiryModified),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) GetConsentStatus(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	requesterID string,
	purpose string,
	dataCategory string,
) (string, error) {
	consentID = clean(consentID)
	requesterID = normalize(requesterID)
	purpose = normalize(purpose)
	dataCategory = normalize(dataCategory)

	if consentID == "" || requesterID == "" || purpose == "" {
		return ConsentStatusMismatch, nil
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return ConsentStatusNotFound, nil
	}

	if err := c.authorizedBindingReader(ctx, obj); err != nil {
		return ConsentStatusMismatch, nil
	}

	now, err := txTime(ctx)
	if err != nil {
		return "", err
	}

	switch normalizeUpper(obj.Status) {
	case ConsentRevoked:
		return ConsentStatusRevoked, nil
	case ConsentExpired:
		return ConsentStatusExpired, nil
	case ConsentPending:
		return ConsentStatusPending, nil
	case ConsentSuperseded:

		return ConsentStatusMismatch, nil
	}
	if obj.ExpiryAt > 0 && obj.ExpiryAt <= now {
		return ConsentStatusExpired, nil
	}
	if obj.NotBefore > 0 && obj.NotBefore > now {
		return ConsentStatusNotYetValid, nil
	}
	if normalize(obj.RequesterID) != requesterID {
		return ConsentStatusMismatch, nil
	}
	if !containsString(obj.Purposes, purpose) {
		return ConsentStatusMismatch, nil
	}
	if dataCategory != "" && len(obj.DataCategories) > 0 && !containsString(obj.DataCategories, dataCategory) {
		return ConsentStatusCategoryMismatch, nil
	}
	if normalizeUpper(obj.Decision) == DecisionDeny {
		return ConsentStatusDenied, nil
	}
	if normalizeUpper(obj.Decision) == DecisionAllow && normalizeUpper(obj.Status) == ConsentActive {
		_ = c.writeAudit(ctx, consentID, "CONSENT_ACCESSED",
			fmt.Sprintf("requester=%s purpose=%s category=%s", requesterID, purpose, dataCategory),
			"system", false, "", "", "", "")
		return ConsentStatusApproved, nil
	}
	return ConsentStatusDenied, nil
}

func (c *ConsentContract) authorizedBindingReader(
	ctx contractapi.TransactionContextInterface,
	obj *Consent,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role == RoleComplianceAdmin || role == RolePortalService {
		return nil
	}
	enrollmentID, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	if enrollmentID == normalize(obj.PatientID) {
		return nil
	}

	if enrollmentID == normalize(obj.OwnerEnrollmentID) && enrollmentID == normalize(obj.PatientID) {
		return nil
	}
	if enrollmentID == normalize(obj.RequesterID) {
		return nil
	}
	if obj.DelegateID != "" && enrollmentID == normalize(obj.DelegateID) {
		return nil
	}

	ok, err := ccCall(ctx, patientChaincode, "IsPatientRepresentative", obj.PatientID, "manage_consent")
	if err != nil {
		return err
	}
	if strings.EqualFold(stripJSONString(ok), "true") {
		return nil
	}
	return fmt.Errorf("unauthorized binding read")
}

func (c *ConsentContract) ListConsentsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	statusFilter string,
) ([]*Consent, error) {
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

	iter, err := ctx.GetStub().GetStateByPartialCompositeKey("CONSENT_BY_PATIENT", []string{normalize(patientID)})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	statusFilter = normalizeUpper(statusFilter)
	out := []*Consent{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var obj Consent
		if err := json.Unmarshal(res.Value, &obj); err != nil {
			continue
		}
		if statusFilter != "" && normalizeUpper(obj.Status) != statusFilter {
			continue
		}
		out = append(out, &obj)
	}
	return out, nil
}

func (c *ConsentContract) ListConsentsForRequester(
	ctx contractapi.TransactionContextInterface,
	requesterID string,
	statusFilter string,
) ([]*Consent, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(requesterID) != enroll {
			return nil, fmt.Errorf("unauthorized")
		}
	}

	iter, err := ctx.GetStub().GetStateByPartialCompositeKey("CONSENT_BY_REQUESTER", []string{normalize(requesterID)})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	statusFilter = normalizeUpper(statusFilter)
	out := []*Consent{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var obj Consent
		if err := json.Unmarshal(res.Value, &obj); err != nil {
			continue
		}
		if statusFilter != "" && normalizeUpper(obj.Status) != statusFilter {
			continue
		}
		out = append(out, &obj)
	}
	return out, nil
}

func (c *ConsentContract) ListAllConsentIDs(ctx contractapi.TransactionContextInterface) ([]string, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		return nil, fmt.Errorf("unauthorized")
	}

	iter, err := ctx.GetStub().GetStateByRange("CONSENT_", "CONSENT_~")
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	ids := []string{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var obj Consent
		if err := json.Unmarshal(res.Value, &obj); err != nil {
			continue
		}
		ids = append(ids, obj.ConsentID)
	}
	return ids, nil
}

func (c *ConsentContract) BackfillConsentIndexes(ctx contractapi.TransactionContextInterface, consentIDsJSON string) (int, error) {
	role, err := getRole(ctx)
	if err != nil {
		return 0, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		return 0, fmt.Errorf("unauthorized")
	}

	var ids []string
	if err := json.Unmarshal([]byte(consentIDsJSON), &ids); err != nil {
		return 0, fmt.Errorf("invalid consentIDs JSON: %w", err)
	}

	count := 0
	for _, id := range ids {
		obj, err := c.getConsentInternal(ctx, id)
		if err != nil {
			continue
		}
		b, err := json.Marshal(obj)
		if err != nil {
			continue
		}
		patientIdxKey, err := ctx.GetStub().CreateCompositeKey("CONSENT_BY_PATIENT", []string{normalize(obj.PatientID), obj.ConsentID})
		if err != nil {
			continue
		}
		if err := ctx.GetStub().PutState(patientIdxKey, b); err != nil {
			return count, err
		}
		requesterIdxKey, err := ctx.GetStub().CreateCompositeKey("CONSENT_BY_REQUESTER", []string{normalize(obj.RequesterID), obj.ConsentID})
		if err != nil {
			continue
		}
		if err := ctx.GetStub().PutState(requesterIdxKey, b); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (c *ConsentContract) GetConsentPatientID(ctx contractapi.TransactionContextInterface, consentID string) (string, error) {
	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return "", err
	}
	if err := c.authorizedBindingReader(ctx, obj); err != nil {
		return "", err
	}
	return clean(obj.PatientID), nil
}

func (c *ConsentContract) GetConsentRequesterID(ctx contractapi.TransactionContextInterface, consentID string) (string, error) {
	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return "", err
	}
	if err := c.authorizedBindingReader(ctx, obj); err != nil {
		return "", err
	}
	return clean(obj.RequesterID), nil
}

func (c *ConsentContract) GetConsentLawfulBasis(ctx contractapi.TransactionContextInterface, consentID string) (string, error) {
	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return "", err
	}
	if err := c.authorizedBindingReader(ctx, obj); err != nil {
		return "", err
	}
	return obj.LawfulBasis, nil
}

func (c *ConsentContract) RevokeConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	reason string,
	onBehalfOfEnrollmentID string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if isAdminRole(role) {
		return fmt.Errorf("admin cannot directly revoke consent; use multi-sig governance flow")
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	actingEnroll := enroll
	if role == RolePortalService {
		onBehalfOfEnrollmentID = normalize(onBehalfOfEnrollmentID)
		if onBehalfOfEnrollmentID == "" {
			return fmt.Errorf("onBehalfOfEnrollmentID required for portal-service calls")
		}
		actingEnroll = onBehalfOfEnrollmentID
	}

	actingAs := ""

	if actingEnroll == normalize(obj.OwnerEnrollmentID) && actingEnroll == normalize(obj.PatientID) {
		canConsent, err := ccCall(ctx, patientChaincode, "CanPatientSelfConsent", obj.PatientID)
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(canConsent), "true") {
			return fmt.Errorf("patient lacks capacity to consent directly; a guardian with manage_consent scope must act instead")
		}
		actingAs = "owner"
	} else if obj.DelegateID != "" && actingEnroll == normalize(obj.DelegateID) {
		now2, _ := txTime(ctx)
		if obj.DelegationExpiresAt > 0 && obj.DelegationExpiresAt <= now2 {
			return fmt.Errorf("delegation expired")
		}
		actingAs = "delegate"
	} else if role == RolePortalService {
		ok, err := ccCall(ctx, patientChaincode, "IsActiveGuardianOf", obj.PatientID, actingEnroll, "manage_consent")
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(ok), "true") {
			return fmt.Errorf("not authorized to revoke")
		}
		actingAs = "guardian"
	} else {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, obj.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("not authorized to revoke")
		}
		actingAs = who
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	obj.Status = ConsentRevoked
	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(obj)
	_ = ctx.GetStub().SetEvent("ConsentRevoked", evBytes)

	action := ActionRevokeConsent
	if actingAs == "delegate" {
		action = ActionRevokeByDelegate
	}
	return c.writeAudit(ctx, consentID, action,
		fmt.Sprintf("actingAs=%s basis=%s reason=%s", actingAs, obj.LawfulBasis, clean(reason)),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) UpdateConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	decision string,
	expiryAt int64,
) error {
	decision = normalizeUpper(decision)
	if !validDecision(decision) {
		return fmt.Errorf("invalid decision")
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if isAdminRole(role) {
		return fmt.Errorf("admin cannot directly update consent; use multi-sig governance flow")
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	switch normalizeUpper(obj.Status) {
	case ConsentRevoked:
		return fmt.Errorf("a revoked consent cannot be updated; the patient withdrew it")
	case ConsentExpired:
		return fmt.Errorf("an expired consent cannot be updated; use RenewConsent")
	case ConsentSuperseded:
		return fmt.Errorf("a superseded consent cannot be updated")
	case ConsentPending:
		return fmt.Errorf("a pending consent cannot be updated; use ApproveConsentRequest")
	}

	actingAs := ""

	if enroll == normalize(obj.OwnerEnrollmentID) && enroll == normalize(obj.PatientID) {
		canConsent, err := ccCall(ctx, patientChaincode, "CanPatientSelfConsent", obj.PatientID)
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(canConsent), "true") {
			return fmt.Errorf("patient lacks capacity to consent directly; a guardian with manage_consent scope must act instead")
		}
		actingAs = "owner"
	} else if obj.DelegateID != "" && enroll == normalize(obj.DelegateID) {
		now2, _ := txTime(ctx)
		if obj.DelegationExpiresAt > 0 && obj.DelegationExpiresAt <= now2 {
			return fmt.Errorf("delegation expired")
		}
		actingAs = "delegate"
	} else {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, obj.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("not authorized to update")
		}
		actingAs = who
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}

	if expiryAt <= 0 {
		return fmt.Errorf("an expiry is required; a consent cannot be made perpetual")
	}
	if obj.ExpiryAt > 0 && expiryAt > obj.ExpiryAt {
		return fmt.Errorf("expiry cannot exceed the originally requested duration")
	}

	obj.Decision = decision
	obj.ExpiryAt = expiryAt
	obj.Status = ConsentActive
	if expiryAt > 0 && expiryAt <= now {
		obj.Status = ConsentExpired
	}
	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}
	return c.writeAudit(ctx, consentID, ActionUpdateConsent,
		fmt.Sprintf("decision=%s expiry=%d actingAs=%s", decision, expiryAt, actingAs),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) UpdateConsentScope(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	purposesJSON string,
	dataCategoriesJSON string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if isAdminRole(role) {
		return fmt.Errorf("admin cannot update consent scope")
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	switch normalizeUpper(obj.Status) {
	case ConsentRevoked:
		return fmt.Errorf("a revoked consent's scope cannot be updated; the patient withdrew it")
	case ConsentExpired:
		return fmt.Errorf("an expired consent's scope cannot be updated; use RenewConsent")
	case ConsentSuperseded:
		return fmt.Errorf("a superseded consent's scope cannot be updated")
	case ConsentPending:
		return fmt.Errorf("a pending consent's scope cannot be updated while signoffs are being collected")
	}

	actingAs := ""

	if enroll == normalize(obj.OwnerEnrollmentID) && enroll == normalize(obj.PatientID) {
		canConsent, err := ccCall(ctx, patientChaincode, "CanPatientSelfConsent", obj.PatientID)
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(canConsent), "true") {
			return fmt.Errorf("patient lacks capacity to consent directly; a guardian with manage_consent scope must act instead")
		}
		actingAs = "owner"
	} else if obj.DelegateID != "" && enroll == normalize(obj.DelegateID) {
		now2, _ := txTime(ctx)
		if obj.DelegationExpiresAt > 0 && obj.DelegationExpiresAt <= now2 {
			return fmt.Errorf("delegation expired")
		}
		actingAs = "delegate"
	} else {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, obj.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("not authorized")
		}
		actingAs = who
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON")
	}
	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	categories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON")
	}

	if len(categories) == 0 {
		return fmt.Errorf("at least one data category required")
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	obj.Purposes = purposes
	obj.DataCategories = categories
	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(obj)
	_ = ctx.GetStub().SetEvent("ConsentScopeChanged", evBytes)

	return c.writeAudit(ctx, consentID, ActionUpdateScope,
		fmt.Sprintf("purposes=%d categories=%d actingAs=%s", len(purposes), len(categories), actingAs),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) RenewConsent(
	ctx contractapi.TransactionContextInterface,
	oldConsentID string,
	newConsentID string,
	newExpiryAt int64,
	purposesJSON string,
	dataCategoriesJSON string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if isAdminRole(role) {
		return fmt.Errorf("admin cannot renew consent")
	}

	old, err := c.getConsentInternal(ctx, oldConsentID)
	if err != nil {
		return err
	}

	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	switch normalizeUpper(old.Status) {
	case ConsentRevoked:
		return fmt.Errorf("a revoked consent cannot be renewed; the patient withdrew it")
	case ConsentSuperseded:
		return fmt.Errorf("a superseded consent cannot be renewed")
	case ConsentPending:
		return fmt.Errorf("a pending consent cannot be renewed; resolve it first")
	}
	if normalizeUpper(old.Decision) == DecisionDeny {
		return fmt.Errorf("a denied consent cannot be renewed into an approval")
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	if newExpiryAt <= now {
		return fmt.Errorf("renewal expiry must be in the future")
	}

	actingAs := ""

	if enroll == normalize(old.OwnerEnrollmentID) && enroll == normalize(old.PatientID) {
		canConsent, err := ccCall(ctx, patientChaincode, "CanPatientSelfConsent", old.PatientID)
		if err != nil {
			return err
		}
		if !strings.EqualFold(stripJSONString(canConsent), "true") {
			return fmt.Errorf("patient lacks capacity to consent directly; a guardian with manage_consent scope must act instead")
		}
		actingAs = "owner"
	} else if old.DelegateID != "" && enroll == normalize(old.DelegateID) {
		if old.DelegationExpiresAt > 0 && old.DelegationExpiresAt <= now {
			return fmt.Errorf("delegation expired")
		}
		actingAs = "delegate"
	} else {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, old.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("not authorized")
		}
		actingAs = who
	}

	if err := c.validatePatient(ctx, old.PatientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, old.RequesterID); err != nil {
		return err
	}

	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON")
	}
	if len(purposes) == 0 {
		purposes = old.Purposes
	}
	categories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid dataCategories JSON")
	}
	if len(categories) == 0 {
		categories = old.DataCategories
	}

	if err := c.validatePatient(ctx, old.PatientID); err != nil {
		return err
	}
	if err := c.validateRequester(ctx, old.RequesterID); err != nil {
		return err
	}

	existing, err := ctx.GetStub().GetState(consentKey(newConsentID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("new consent ID already exists")
	}

	msp, err := getMSP(ctx)
	if err != nil {
		return err
	}
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}

	newObj := Consent{
		ConsentID:            clean(newConsentID),
		PatientID:            old.PatientID,
		RequesterID:          old.RequesterID,
		Purposes:             purposes,
		DataCategories:       categories,
		LawfulBasis:          old.LawfulBasis,
		SpecialCategory:      old.SpecialCategory,
		PolicyDocHash:        old.PolicyDocHash,
		Status:               ConsentActive,
		Decision:             DecisionAllow,
		NotBefore:            now,
		ExpiryAt:             newExpiryAt,
		OwnerEnrollmentID:    old.OwnerEnrollmentID,
		OwnerMSP:             msp,
		OwnerCertHash:        certHash,
		DelegateID:           old.DelegateID,
		DelegationExpiresAt:  old.DelegationExpiresAt,
		RenewedFromConsentID: old.ConsentID,
		RenewalCount:         old.RenewalCount + 1,

		Signatories:       []string{},
		CollectedSignoffs: []Signoff{{Signatory: enroll, Decision: DecisionAllow, Timestamp: now, CertHash: certHash}},
		Version:           1,
		CreatedAt:         now,
		UpdatedAt:         now,
		ApprovedAt:        now,
		ApprovedBy:        enroll,
	}

	old.Status = ConsentExpired
	old.Version++
	old.UpdatedAt = now

	if err := c.saveConsent(ctx, &newObj); err != nil {
		return err
	}
	if err := c.saveConsent(ctx, old); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(newObj)
	_ = ctx.GetStub().SetEvent("ConsentRenewed", evBytes)

	if err := c.writeAudit(ctx, newConsentID, ActionRenewConsent,
		fmt.Sprintf("renewedFrom=%s actingAs=%s", old.ConsentID, actingAs),
		actingAs, false, "", "", "", ""); err != nil {
		return err
	}
	return c.writeAudit(ctx, old.ConsentID, ActionRenewConsent,
		fmt.Sprintf("renewedTo=%s actingAs=%s", newConsentID, actingAs),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) MarkExpiredConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
) error {
	_, err := getRole(ctx)
	if err != nil {
		return err
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	if obj.ExpiryAt == 0 {
		return fmt.Errorf("consent has no expiry")
	}
	if obj.ExpiryAt > now {
		return fmt.Errorf("consent not expired yet")
	}

	if obj.Status != ConsentActive && obj.Status != ConsentPending {
		return fmt.Errorf("only an ACTIVE or PENDING consent can be marked expired (current status %s)", obj.Status)
	}

	obj.Status = ConsentExpired
	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}
	return c.writeAudit(ctx, consentID, ActionMarkExpired, "marked expired by chain-time",
		"system", false, "", "", "", "")
}

func (c *ConsentContract) AppointConsentDelegate(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	delegateID string,
	expiresAt int64,
) error {
	delegateID = normalize(delegateID)
	if delegateID == "" {
		return fmt.Errorf("delegateID required")
	}

	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	actingAs := "owner"
	if enroll != normalize(obj.OwnerEnrollmentID) || enroll != normalize(obj.PatientID) {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, obj.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("only the patient or an active guardian with manage_consent scope may appoint a delegate")
		}
		actingAs = who
	}

	if err := c.validateRequester(ctx, delegateID); err != nil {
		return fmt.Errorf("delegate must be a registered participant: %v", err)
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	obj.DelegateID = delegateID
	obj.DelegationExpiresAt = expiresAt
	obj.DelegateAppointedAt = now
	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}
	return c.writeAudit(ctx, consentID, ActionDelegateAppointed,
		fmt.Sprintf("delegate=%s expires=%d", delegateID, expiresAt),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) RevokeConsentDelegate(
	ctx contractapi.TransactionContextInterface,
	consentID string,
) error {
	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	actingAs := "owner"
	if enroll != normalize(obj.OwnerEnrollmentID) || enroll != normalize(obj.PatientID) {
		ok, who, err := c.verifyOwnerOrGuardian(ctx, obj.PatientID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("only the patient or an active guardian with manage_consent scope may revoke a delegate")
		}
		actingAs = who
	}

	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	priorDelegate := obj.DelegateID
	obj.DelegateID = ""
	obj.DelegationExpiresAt = 0
	obj.DelegateAppointedAt = 0
	obj.Version++
	obj.UpdatedAt = now

	if err := c.saveConsent(ctx, obj); err != nil {
		return err
	}
	return c.writeAudit(ctx, consentID, ActionDelegateRevoked,
		fmt.Sprintf("priorDelegate=%s", priorDelegate),
		actingAs, false, "", "", "", "")
}

func (c *ConsentContract) GetConsent(
	ctx contractapi.TransactionContextInterface,
	consentID string,
) (*Consent, error) {
	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return nil, err
	}
	if err := c.authorizedBindingReader(ctx, obj); err != nil {
		return nil, err
	}

	role, _ := getRole(ctx)
	if isAdminRole(role) || role == RolePortalService {
		_ = c.writeAudit(ctx, consentID, ActionReadByAdmin, "GetConsent", role, false, "", "", "", "")
	}
	return obj, nil
}

func (c *ConsentContract) ListConsentAuditTrail(
	ctx contractapi.TransactionContextInterface,
	consentID string,
) ([]*ConsentAudit, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin && role != RolePortalService {
		return nil, fmt.Errorf("unauthorized: compliance_admin or portal service required")
	}
	consentID = clean(consentID)
	if consentID == "" {
		return nil, fmt.Errorf("consentID required")
	}
	prefix := "AUDIT_" + consentID + "_"
	iter, err := ctx.GetStub().GetStateByRange(prefix, prefix+"~")
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*ConsentAudit{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var a ConsentAudit
		if err := json.Unmarshal(res.Value, &a); err != nil {
			continue
		}
		if clean(a.ConsentID) != consentID {
			continue
		}
		out = append(out, &a)
	}
	return out, nil
}

func (c *ConsentContract) GetConsentLineage(
	ctx contractapi.TransactionContextInterface,
	consentID string,
) ([]*Consent, error) {
	obj, err := c.getConsentInternal(ctx, consentID)
	if err != nil {
		return nil, err
	}
	if err := c.authorizedBindingReader(ctx, obj); err != nil {
		return nil, err
	}
	var chain []*Consent
	cur := obj
	for cur != nil {
		chain = append(chain, cur)
		if cur.RenewedFromConsentID == "" {
			break
		}
		prev, err := c.getConsentInternal(ctx, cur.RenewedFromConsentID)
		if err != nil {
			break
		}
		cur = prev
	}
	return chain, nil
}

const (
	ConsentSuperseded = "SUPERSEDED"

	FatigueTierAllow           = "ALLOW"
	FatigueTierAllowWithNotice = "ALLOW_WITH_NOTICE"
	FatigueTierBlockedCooldown = "BLOCKED_COOLDOWN"
	FatigueTierMandatoryBypass = "MANDATORY_BYPASS"
	FatigueTierBlacklisted     = "BLACKLISTED"

	BypassHealthCriticalState = "HEALTH_CRITICAL_OR_UNCONSCIOUS"
	BypassLawfulBasisVital    = "VITAL_INTERESTS_OR_LEGAL_OBLIGATION"
	BypassEndorsementOverride = "ENDORSEMENT_MANDATORY_OVERRIDE"
	BypassIRBAuthorized       = "IRB_AUTHORIZED_STUDY"

	defaultCooldownSeconds         int64 = 604800
	specialCategoryCooldownSeconds int64 = 2592000
	lowSensitivityCooldownSeconds  int64 = 86400
	denialReplayCooldownSeconds    int64 = 2592000

	standardCoolingOffSeconds  int64 = 5
	specialCoolingOffSeconds   int64 = 10
	standardMaxDurationSeconds int64 = 31536000
	specialMaxDurationSeconds  int64 = 7776000
	specialReConfirmInterval   int64 = 7776000

	TemplateStatusPendingCoolOff = "PENDING_COOLOFF"
	TemplateStatusActive         = "ACTIVE"
	TemplateStatusPaused         = "PAUSED"
	TemplateStatusExpired        = "EXPIRED"
	TemplateStatusRevoked        = "REVOKED"

	ProfileStatusActive  = "ACTIVE"
	ProfileStatusPaused  = "PAUSED"
	ProfileStatusRevoked = "REVOKED"

	maxTemplatesPerPatient = 50
	maxProfilesPerPatient  = 10

	ActionRequestBlocked              = "REQUEST_BLOCKED"
	ActionRequestBlacklisted          = "REQUEST_BLACKLISTED"
	ActionMandatoryBypass             = "MANDATORY_BYPASS"
	ActionFatiguePrefsSet             = "FATIGUE_PREFS_SET"
	ActionFatiguePrefsReset           = "FATIGUE_PREFS_RESET"
	ActionSupersededByPatient         = "SUPERSEDED_BY_PATIENT"
	ActionTemplateCreated             = "TEMPLATE_CREATED"
	ActionTemplateActivated           = "TEMPLATE_ACTIVATED"
	ActionTemplateTriggered           = "TEMPLATE_TRIGGERED"
	ActionTemplatePaused              = "TEMPLATE_PAUSED"
	ActionTemplateResumed             = "TEMPLATE_RESUMED"
	ActionTemplateRevoked             = "TEMPLATE_REVOKED"
	ActionTemplateCascadeRevoked      = "TEMPLATE_CASCADE_REVOKED"
	ActionSpecialCatTemplateCreated   = "SPECIAL_CATEGORY_TEMPLATE_CREATED"
	ActionSpecialCatTemplateTriggered = "SPECIAL_CATEGORY_TEMPLATE_TRIGGERED"
	ActionProfileCreated              = "PROFILE_CREATED"
	ActionProfileUpdated              = "PROFILE_UPDATED"
	ActionProfilePaused               = "PROFILE_PAUSED"
	ActionProfileResumed              = "PROFILE_RESUMED"
	ActionProfileRevoked              = "PROFILE_REVOKED"
	ActionIRBAuthRegistered           = "IRB_AUTHORIZATION_REGISTERED"
	ActionIRBAuthRevoked              = "IRB_AUTHORIZATION_REVOKED"
)

type ConsentRequestHistory struct {
	HistoryID         string   `json:"historyID"`
	PatientID         string   `json:"patientID"`
	RequesterID       string   `json:"requesterID"`
	RequestSignature  string   `json:"requestSignature"`
	Purposes          []string `json:"purposes"`
	DataCategories    []string `json:"dataCategories"`
	SpecialCategory   string   `json:"specialCategory"`
	ProjectHash       string   `json:"projectHash"`
	LawfulBasis       string   `json:"lawfulBasis"`
	RequestedAt       int64    `json:"requestedAt"`
	Outcome           string   `json:"outcome"`
	BlockReason       string   `json:"blockReason"`
	BypassBasis       string   `json:"bypassBasis"`
	LinkedConsentID   string   `json:"linkedConsentID"`
	MatchedTemplateID string   `json:"matchedTemplateID"`
	Version           int64    `json:"version"`
}

type PatientFatiguePreferences struct {
	PatientID               string           `json:"patientID"`
	CooldownOverrideSeconds map[string]int64 `json:"cooldownOverrideSeconds"`
	DefaultCooldownSeconds  int64            `json:"defaultCooldownSeconds"`
	Whitelist               []string         `json:"whitelist"`
	Blacklist               []string         `json:"blacklist"`
	DoNotDisturbStart       string           `json:"doNotDisturbStart"`
	DoNotDisturbEnd         string           `json:"doNotDisturbEnd"`
	PauseUntil              int64            `json:"pauseUntil"`
	UpdatedAt               int64            `json:"updatedAt"`
	Version                 int64            `json:"version"`
}

type IRBAuthorization struct {
	AuthorizationID string `json:"authorizationID"`
	ProjectHash     string `json:"projectHash"`
	StudyName       string `json:"studyName"`
	IRBReference    string `json:"irbReference"`
	ValidFrom       int64  `json:"validFrom"`
	ValidUntil      int64  `json:"validUntil"`
	Status          string `json:"status"`
	RegisteredBy    string `json:"registeredBy"`
	RegisteredAt    int64  `json:"registeredAt"`
}

type ConsentTemplate struct {
	TemplateID string `json:"templateID"`
	PatientID  string `json:"patientID"`

	RequesterID    string   `json:"requesterID"`
	EndorsementID  string   `json:"endorsementID"`
	ProjectHash    string   `json:"projectHash"`
	Purposes       []string `json:"purposes"`
	DataCategories []string `json:"dataCategories"`

	SpecialCategoryOptIn bool     `json:"specialCategoryOptIn"`
	SpecialCategories    []string `json:"specialCategories"`
	WitnessID            string   `json:"witnessID"`

	ValidFrom      int64 `json:"validFrom"`
	ValidUntil     int64 `json:"validUntil"`
	MaxDurationCap int64 `json:"maxDurationCap"`
	MaxTriggers    int   `json:"maxTriggers"`
	TriggerCount   int   `json:"triggerCount"`

	CoolingOffEndsAt         int64 `json:"coolingOffEndsAt"`
	RequireActiveEndorsement bool  `json:"requireActiveEndorsement"`

	Status    string `json:"status"`
	CreatedAt int64  `json:"createdAt"`
	PausedAt  int64  `json:"pausedAt"`
	RevokedAt int64  `json:"revokedAt"`

	LastTriggeredAt        int64  `json:"lastTriggeredAt"`
	LastTriggeredConsentID string `json:"lastTriggeredConsentID"`

	NotifyOnTrigger bool `json:"notifyOnTrigger"`

	ProfileID string `json:"profileID"`

	LastReConfirmedAt int64 `json:"lastReConfirmedAt"`

	Version int64 `json:"version"`
}

type TrustProfile struct {
	ProfileID   string `json:"profileID"`
	PatientID   string `json:"patientID"`
	ProfileName string `json:"profileName"`

	DefaultEndorsementID string `json:"defaultEndorsementID"`
	DefaultJurisdiction  string `json:"defaultJurisdiction"`

	DefaultPurposes       []string `json:"defaultPurposes"`
	DefaultDataCategories []string `json:"defaultDataCategories"`
	DefaultMaxDurationCap int64    `json:"defaultMaxDurationCap"`
	DefaultMaxTriggers    int      `json:"defaultMaxTriggers"`

	SpecialCategoryAllowed bool   `json:"specialCategoryAllowed"`
	PauseAll               bool   `json:"pauseAll"`
	Status                 string `json:"status"`

	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	Version   int64 `json:"version"`
}

func normalizeAll(in []string) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = normalize(v)
	}
	return out
}

func requestHistoryKey(patientID, requesterID string, ts int64Sentinel, txID string) string {
	k := "REQHIST_" + normalize(patientID) + "_" + normalize(requesterID) + "_" + ts.format()
	if txID != "" {
		k += "_" + txID
	}
	return k
}

func invokeBool(
	ctx contractapi.TransactionContextInterface,
	cc string, fn string, args ...string,
) (bool, error) {
	full := [][]byte{[]byte(fn)}
	for _, a := range args {
		full = append(full, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, full, channelName)
	if resp.Status != 200 {
		return false, fmt.Errorf("%s.%s failed: %s", cc, fn, resp.Message)
	}
	return strings.EqualFold(strings.Trim(string(resp.Payload), "\" "), "true"), nil
}

func invokeString(
	ctx contractapi.TransactionContextInterface,
	cc string, fn string, args ...string,
) (string, error) {
	full := [][]byte{[]byte(fn)}
	for _, a := range args {
		full = append(full, []byte(a))
	}
	resp := ctx.GetStub().InvokeChaincode(cc, full, channelName)
	if resp.Status != 200 {
		return "", fmt.Errorf("%s.%s failed: %s", cc, fn, resp.Message)
	}
	return string(resp.Payload), nil
}

type int64Sentinel struct{ v int64 }

func (s int64Sentinel) format() string { return fmt.Sprintf("%020d", s.v) }
func ts64(v int64) int64Sentinel       { return int64Sentinel{v: v} }

func fatiguePrefsKey(patientID string) string {
	return "FATIGUE_PREFS_" + normalize(patientID)
}

func (c *ConsentContract) RevokeIRBAuthorization(
	ctx contractapi.TransactionContextInterface,
	authID string,
	reason string,
) error {
	if err := requireOneOf(ctx, RoleComplianceAdmin, RolePortalService); err != nil {
		return err
	}
	authID = clean(authID)
	if authID == "" || clean(reason) == "" {
		return fmt.Errorf("authID and reason are required")
	}
	b, err := ctx.GetStub().GetState(irbAuthKey(authID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("IRB authorization not found")
	}
	var rec IRBAuthorization
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}
	if rec.Status != "ACTIVE" {
		return fmt.Errorf("IRB authorization is already %s", rec.Status)
	}
	rec.Status = "REVOKED"
	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(irbAuthKey(authID), out); err != nil {
		return err
	}

	return c.writeAudit(ctx, "irb:"+authID, ActionIRBAuthRevoked,
		"reason="+clean(reason), "compliance_admin", false, "", "", "", "")
}

func irbAuthKey(authID string) string {
	return "IRB_AUTH_" + clean(authID)
}

func templateKey(templateID string) string {
	return "TEMPLATE_" + clean(templateID)
}

func patientTemplateIndexKey(patientID, templateID string) string {
	return "PTPL_" + normalize(patientID) + "_" + clean(templateID)
}

func profileKey(profileID string) string {
	return "PROFILE_" + clean(profileID)
}

func patientProfileIndexKey(patientID, profileID string) string {
	return "PPROF_" + normalize(patientID) + "_" + clean(profileID)
}

func matchScope(templatePattern, requestedScope string) bool {
	tp := normalize(templatePattern)
	rs := normalize(requestedScope)
	if tp == "" || rs == "" {
		return false
	}
	if tp == rs {
		return true
	}
	if tp == "*" {
		return true
	}
	if strings.HasSuffix(tp, ".*") {
		prefix := strings.TrimSuffix(tp, ".*")
		return rs == prefix || strings.HasPrefix(rs, prefix+".")
	}
	return false
}

func matchAnyScope(templatePatterns []string, requestedScope string) bool {
	if len(templatePatterns) == 0 {
		return true
	}
	for _, p := range templatePatterns {
		if matchScope(p, requestedScope) {
			return true
		}
	}
	return false
}

func validateWildcardDepth(pattern string) error {
	p := normalize(pattern)
	if p == "*" {
		return nil
	}
	if !strings.HasSuffix(p, ".*") {
		return nil
	}
	prefix := strings.TrimSuffix(p, ".*")

	if strings.Count(prefix, ".") > 2 {
		return fmt.Errorf("wildcard depth exceeds 3 levels: %s", pattern)
	}
	return nil
}

func computeRequestSignature(requesterID string, purposes, categories []string, projectHash string) string {
	canonical := func(items []string) string {
		out := make([]string, len(items))
		for i, v := range items {
			out[i] = normalize(v)
		}

		for i := 0; i < len(out); i++ {
			for j := i + 1; j < len(out); j++ {
				if out[i] > out[j] {
					out[i], out[j] = out[j], out[i]
				}
			}
		}
		return strings.Join(out, ",")
	}
	raw := strings.Join([]string{
		normalize(requesterID),
		canonical(purposes),
		canonical(categories),
		normalize(projectHash),
	}, "|")
	h := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(h[:])
}

func (c *ConsentContract) getPatientFatiguePrefs(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (*PatientFatiguePreferences, error) {
	b, err := ctx.GetStub().GetState(fatiguePrefsKey(patientID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, nil
	}
	var p PatientFatiguePreferences
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *ConsentContract) SetPatientFatiguePreferences(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	prefsJSON string,
) error {
	if err := requireOneOf(ctx, RolePatient, RolePortalService); err != nil {
		return err
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != RolePortalService {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return err
		}
		if normalize(patientID) != enroll {
			return fmt.Errorf("only patient may set their own fatigue preferences")
		}
	}
	var p PatientFatiguePreferences
	if err := json.Unmarshal([]byte(prefsJSON), &p); err != nil {
		return fmt.Errorf("invalid prefs JSON: %v", err)
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	p.PatientID = normalize(patientID)
	p.UpdatedAt = now

	if p.PauseUntil > now+(90*86400) {
		p.PauseUntil = now + (90 * 86400)
	}
	prev, _ := c.getPatientFatiguePrefs(ctx, patientID)
	if prev != nil {
		p.Version = prev.Version + 1
	} else {
		p.Version = 1
	}
	b, _ := json.Marshal(p)
	if err := ctx.GetStub().PutState(fatiguePrefsKey(patientID), b); err != nil {
		return err
	}
	return c.writeAudit(ctx, "fatigue:"+normalize(patientID), ActionFatiguePrefsSet,
		fmt.Sprintf("version=%d whitelist=%d blacklist=%d pauseUntil=%d", p.Version, len(p.Whitelist), len(p.Blacklist), p.PauseUntil),
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) ResetPatientFatiguePreferences(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) error {
	if err := requireOneOf(ctx, RolePatient, RolePortalService); err != nil {
		return err
	}
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if role != RolePortalService {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return err
		}
		if normalize(patientID) != enroll {
			return fmt.Errorf("only patient may reset their own fatigue preferences")
		}
	}
	if err := ctx.GetStub().DelState(fatiguePrefsKey(patientID)); err != nil {
		return err
	}
	return c.writeAudit(ctx, "fatigue:"+normalize(patientID), ActionFatiguePrefsReset,
		"preferences reset to framework defaults",
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) GetPatientFatiguePreferences(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (*PatientFatiguePreferences, error) {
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
	return c.getPatientFatiguePrefs(ctx, patientID)
}

func (c *ConsentContract) RegisterIRBAuthorization(
	ctx contractapi.TransactionContextInterface,
	authID string,
	projectHash string,
	studyName string,
	irbReference string,
	validFrom int64,
	validUntil int64,
) error {
	if err := requireOneOf(ctx, RoleComplianceAdmin, RolePortalService); err != nil {
		return err
	}
	authID = clean(authID)
	projectHash = clean(projectHash)
	if authID == "" || projectHash == "" || irbReference == "" {
		return fmt.Errorf("missing required fields")
	}
	existing, err := ctx.GetStub().GetState(irbAuthKey(authID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("IRB authorization with this ID already exists")
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	rec := IRBAuthorization{
		AuthorizationID: authID,
		ProjectHash:     projectHash,
		StudyName:       clean(studyName),
		IRBReference:    clean(irbReference),
		ValidFrom:       validFrom,
		ValidUntil:      validUntil,
		Status:          "ACTIVE",
		RegisteredBy:    enroll,
		RegisteredAt:    now,
	}
	b, _ := json.Marshal(rec)
	if err := ctx.GetStub().PutState(irbAuthKey(authID), b); err != nil {
		return err
	}

	idxKey, err := ctx.GetStub().CreateCompositeKey("IRB_AUTH_IDX", []string{normalize(projectHash), authID})
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(idxKey, []byte{0x00}); err != nil {
		return err
	}
	return c.writeAudit(ctx, "irb:"+authID, ActionIRBAuthRegistered,
		fmt.Sprintf("projectHash=%s irb=%s validUntil=%d", projectHash, irbReference, validUntil),
		"compliance_admin", false, "", "", "", "")
}

func (c *ConsentContract) isProjectIRBAuthorized(
	ctx contractapi.TransactionContextInterface,
	projectHash string,
) (bool, string, error) {
	if clean(projectHash) == "" {
		return false, "", nil
	}
	iter, err := ctx.GetStub().GetStateByPartialCompositeKey("IRB_AUTH_IDX", []string{normalize(projectHash)})
	if err != nil {
		return false, "", err
	}
	defer iter.Close()
	now, _ := txTime(ctx)
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return false, "", err
		}
		_, attrs, err := ctx.GetStub().SplitCompositeKey(res.Key)
		if err != nil || len(attrs) < 2 {
			continue
		}
		authID := attrs[1]
		b, err := ctx.GetStub().GetState(irbAuthKey(authID))
		if err != nil || b == nil {
			continue
		}
		var rec IRBAuthorization
		if err := json.Unmarshal(b, &rec); err != nil {
			continue
		}
		if rec.Status != "ACTIVE" {
			continue
		}

		if rec.ValidFrom > 0 && now < rec.ValidFrom {
			continue
		}
		if rec.ValidUntil > 0 && rec.ValidUntil <= now {
			continue
		}
		return true, rec.AuthorizationID, nil
	}
	return false, "", nil
}

type fatigueOutcome struct {
	Tier        string
	Reason      string
	BypassBasis string
}

func (c *ConsentContract) checkConsentFatigue(
	ctx contractapi.TransactionContextInterface,
	patientID, requesterID, signature, specialCategory, lawfulBasis, projectHash string,
) (fatigueOutcome, error) {
	now, err := txTime(ctx)
	if err != nil {
		return fatigueOutcome{}, err
	}

	prefs, err := c.getPatientFatiguePrefs(ctx, patientID)
	if err != nil {
		return fatigueOutcome{}, err
	}

	hsRaw, err := invokeString(ctx, "emergency_governance", "GetHealthState", patientID)
	if err != nil {
		return fatigueOutcome{}, fmt.Errorf("health-state lookup failed for patient %s: %v", patientID, err)
	}
	hs := normalizeUpper(stripJSONString(hsRaw))
	if hs == "CRITICAL" || hs == "EMERGENCY_UNCONSCIOUS" {
		return fatigueOutcome{Tier: FatigueTierMandatoryBypass, BypassBasis: BypassHealthCriticalState}, nil
	}

	if normalize(lawfulBasis) == LawfulBasisVitalInterests || normalize(lawfulBasis) == LawfulBasisLegalObligation {
		return fatigueOutcome{Tier: FatigueTierMandatoryBypass, BypassBasis: BypassLawfulBasisVital}, nil
	}

	if clean(projectHash) != "" {
		auth, _, err := c.isProjectIRBAuthorized(ctx, projectHash)
		if err == nil && auth {
			return fatigueOutcome{Tier: FatigueTierMandatoryBypass, BypassBasis: BypassIRBAuthorized}, nil
		}
	}

	if ovr, err := invokeBool(ctx, "clinical_endorsement",
		"HasMandatoryOverrideForParticipantAndPatient", requesterID, patientID); err == nil && ovr {
		return fatigueOutcome{Tier: FatigueTierMandatoryBypass, BypassBasis: BypassEndorsementOverride}, nil
	}

	if prefs != nil {
		for _, b := range prefs.Blacklist {
			if normalize(b) == normalize(requesterID) {
				return fatigueOutcome{Tier: FatigueTierBlacklisted, Reason: "requester is on patient blacklist"}, nil
			}
		}
	}

	if prefs != nil {
		for _, w := range prefs.Whitelist {
			if normalize(w) == normalize(requesterID) {
				return fatigueOutcome{Tier: FatigueTierAllow, Reason: "requester is on patient whitelist"}, nil
			}
		}
	}

	if prefs != nil && prefs.PauseUntil > 0 && now < prefs.PauseUntil {
		return fatigueOutcome{Tier: FatigueTierBlockedCooldown, Reason: "patient has paused all consent requests"}, nil
	}

	cooldown := c.cooldownForCategory(prefs, specialCategory)
	lastSimilar, err := c.findLastSimilarRequest(ctx, patientID, requesterID, signature)
	if err != nil {
		return fatigueOutcome{}, err
	}
	if lastSimilar != nil {
		ageSeconds := now - lastSimilar.RequestedAt

		effectiveCooldown := cooldown

		if normalizeUpper(lastSimilar.Outcome) == "DENIED" {
			effectiveCooldown = denialReplayCooldownSeconds
		}
		if ageSeconds < effectiveCooldown {
			return fatigueOutcome{
				Tier:   FatigueTierBlockedCooldown,
				Reason: fmt.Sprintf("similar request within cooldown window (age=%ds cooldown=%ds)", ageSeconds, effectiveCooldown),
			}, nil
		}

		if ageSeconds < effectiveCooldown*2 {
			return fatigueOutcome{Tier: FatigueTierAllowWithNotice, Reason: "approaching fatigue threshold"}, nil
		}
	}

	return fatigueOutcome{Tier: FatigueTierAllow}, nil
}

func (c *ConsentContract) cooldownForCategory(prefs *PatientFatiguePreferences, specialCategory string) int64 {
	sc := normalize(specialCategory)

	if prefs != nil {
		if v, ok := prefs.CooldownOverrideSeconds[sc]; ok && v > 0 {
			return v
		}
		if prefs.DefaultCooldownSeconds > 0 {
			return prefs.DefaultCooldownSeconds
		}
	}

	if sc != "" && sc != "none" {
		return specialCategoryCooldownSeconds
	}
	return defaultCooldownSeconds
}

func (c *ConsentContract) findLastSimilarRequest(
	ctx contractapi.TransactionContextInterface,
	patientID, requesterID, signature string,
) (*ConsentRequestHistory, error) {
	iter, err := ctx.GetStub().GetStateByRange(
		"REQHIST_"+normalize(patientID)+"_"+normalize(requesterID)+"_",
		"REQHIST_"+normalize(patientID)+"_"+normalize(requesterID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var newest *ConsentRequestHistory
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var h ConsentRequestHistory
		if err := json.Unmarshal(res.Value, &h); err != nil {
			continue
		}

		if normalize(h.PatientID) != normalize(patientID) {
			continue
		}
		if h.RequestSignature != signature {
			continue
		}

		switch normalizeUpper(h.Outcome) {
		case "BLOCKED", "BLACKLISTED":
			continue
		}
		if newest == nil || h.RequestedAt > newest.RequestedAt {
			newest = &h
		}
	}
	return newest, nil
}

func (c *ConsentContract) saveRequestHistory(
	ctx contractapi.TransactionContextInterface,
	patientID, requesterID, signature string,
	purposes, categories []string,
	specialCategory, projectHash, lawfulBasis string,
	outcome, blockReason, bypassBasis, linkedConsentID, matchedTemplateID string,
) error {
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	key := requestHistoryKey(patientID, requesterID, ts64(now), ctx.GetStub().GetTxID())
	h := ConsentRequestHistory{
		HistoryID:         ctx.GetStub().GetTxID(),
		PatientID:         normalize(patientID),
		RequesterID:       normalize(requesterID),
		RequestSignature:  signature,
		Purposes:          purposes,
		DataCategories:    categories,
		SpecialCategory:   normalize(specialCategory),
		ProjectHash:       clean(projectHash),
		LawfulBasis:       normalize(lawfulBasis),
		RequestedAt:       now,
		Outcome:           normalizeUpper(outcome),
		BlockReason:       clean(blockReason),
		BypassBasis:       clean(bypassBasis),
		LinkedConsentID:   clean(linkedConsentID),
		MatchedTemplateID: clean(matchedTemplateID),
		Version:           1,
	}
	b, _ := json.Marshal(h)
	return ctx.GetStub().PutState(key, b)
}

func (c *ConsentContract) ListRequestHistoryForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*ConsentRequestHistory, error) {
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

	prefix := "REQHIST_" + normalize(patientID) + "_"
	iter, err := ctx.GetStub().GetStateByRange(prefix, prefix+"~")
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*ConsentRequestHistory{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var h ConsentRequestHistory
		if err := json.Unmarshal(res.Value, &h); err != nil {
			continue
		}

		if normalize(h.PatientID) != normalize(patientID) {
			continue
		}
		if h.Purposes == nil {
			h.Purposes = []string{}
		}
		if h.DataCategories == nil {
			h.DataCategories = []string{}
		}
		out = append(out, &h)
	}
	return out, nil
}

func (c *ConsentContract) getProfile(
	ctx contractapi.TransactionContextInterface,
	profileID string,
) (*TrustProfile, error) {
	b, err := ctx.GetStub().GetState(profileKey(profileID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("profile not found")
	}
	var p TrustProfile
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *ConsentContract) CreateTrustProfile(
	ctx contractapi.TransactionContextInterface,
	profileID string,
	profileName string,
	defaultEndorsementID string,
	defaultJurisdiction string,
	defaultPurposesJSON string,
	defaultDataCategoriesJSON string,
	defaultMaxDurationCap int64,
	defaultMaxTriggers int,
	specialCategoryAllowed bool,
) error {
	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	profileID = clean(profileID)
	profileName = clean(profileName)
	if profileID == "" || profileName == "" {
		return fmt.Errorf("profileID and profileName required")
	}
	existing, err := ctx.GetStub().GetState(profileKey(profileID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("profile already exists")
	}
	purposes, err := parseStringArrayJSON(defaultPurposesJSON)
	if err != nil {
		return fmt.Errorf("invalid defaultPurposes JSON")
	}
	categories, err := parseStringArrayJSON(defaultDataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid defaultDataCategories JSON")
	}
	for _, p := range purposes {
		if err := validateWildcardDepth(p); err != nil {
			return err
		}
	}
	for _, ca := range categories {
		if err := validateWildcardDepth(ca); err != nil {
			return err
		}
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	rec := TrustProfile{
		ProfileID:              profileID,
		PatientID:              enroll,
		ProfileName:            profileName,
		DefaultEndorsementID:   normalize(defaultEndorsementID),
		DefaultJurisdiction:    normalizeUpper(defaultJurisdiction),
		DefaultPurposes:        purposes,
		DefaultDataCategories:  categories,
		DefaultMaxDurationCap:  defaultMaxDurationCap,
		DefaultMaxTriggers:     defaultMaxTriggers,
		SpecialCategoryAllowed: specialCategoryAllowed,
		PauseAll:               false,
		Status:                 ProfileStatusActive,
		CreatedAt:              now,
		UpdatedAt:              now,
		Version:                1,
	}
	b, _ := json.Marshal(rec)
	if err := ctx.GetStub().PutState(profileKey(profileID), b); err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(patientProfileIndexKey(enroll, profileID), []byte(profileID)); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(rec)
	_ = ctx.GetStub().SetEvent("TrustProfileCreated", evBytes)
	return c.writeAudit(ctx, "profile:"+profileID, ActionProfileCreated,
		fmt.Sprintf("name=%s endorsement=%s jurisdiction=%s", profileName, defaultEndorsementID, defaultJurisdiction),
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) PauseTrustProfile(
	ctx contractapi.TransactionContextInterface,
	profileID string,
) error {
	return c.toggleProfile(ctx, profileID, true, ActionProfilePaused, "TrustProfilePaused")
}

func (c *ConsentContract) ResumeTrustProfile(
	ctx contractapi.TransactionContextInterface,
	profileID string,
) error {
	return c.toggleProfile(ctx, profileID, false, ActionProfileResumed, "TrustProfileResumed")
}

func (c *ConsentContract) toggleProfile(
	ctx contractapi.TransactionContextInterface,
	profileID string,
	pause bool,
	action, eventName string,
) error {
	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	rec, err := c.getProfile(ctx, profileID)
	if err != nil {
		return err
	}
	if rec.PatientID != enroll {
		return fmt.Errorf("only owner may pause/resume profile")
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	rec.PauseAll = pause
	if pause {
		rec.Status = ProfileStatusPaused
	} else {
		rec.Status = ProfileStatusActive
	}
	rec.UpdatedAt = now
	rec.Version++
	b, _ := json.Marshal(rec)
	if err := ctx.GetStub().PutState(profileKey(profileID), b); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(rec)
	_ = ctx.GetStub().SetEvent(eventName, evBytes)
	return c.writeAudit(ctx, "profile:"+profileID, action, "",
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) RevokeTrustProfile(
	ctx contractapi.TransactionContextInterface,
	profileID string,
	reason string,
) error {
	if err := requireOneOf(ctx, RolePatient); err != nil {
		return err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	rec, err := c.getProfile(ctx, profileID)
	if err != nil {
		return err
	}
	if rec.PatientID != enroll {
		return fmt.Errorf("only owner may revoke profile")
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	rec.Status = ProfileStatusRevoked
	rec.UpdatedAt = now
	rec.Version++
	b, _ := json.Marshal(rec)
	if err := ctx.GetStub().PutState(profileKey(profileID), b); err != nil {
		return err
	}

	templates, _ := c.listPatientTemplates(ctx, enroll)
	for _, t := range templates {
		if t.ProfileID == profileID && t.Status != TemplateStatusRevoked {
			t.Status = TemplateStatusRevoked
			t.RevokedAt = now
			t.Version++
			tb, _ := json.Marshal(t)
			_ = ctx.GetStub().PutState(templateKey(t.TemplateID), tb)
			_ = c.writeAudit(ctx, "template:"+t.TemplateID, ActionTemplateCascadeRevoked,
				"cascade from profile="+profileID,
				"owner", false, "", "", "", "")
		}
	}
	evBytes, _ := json.Marshal(rec)
	_ = ctx.GetStub().SetEvent("TrustProfileRevoked", evBytes)
	return c.writeAudit(ctx, "profile:"+profileID, ActionProfileRevoked,
		clean(reason),
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) GetMyTrustProfiles(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*TrustProfile, error) {
	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if role != RoleComplianceAdmin {
		enroll, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if normalize(patientID) != enroll {
			return nil, fmt.Errorf("unauthorized")
		}
	}
	iter, err := ctx.GetStub().GetStateByRange(
		"PPROF_"+normalize(patientID)+"_",
		"PPROF_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()
	var out []*TrustProfile
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		p, err := c.getProfile(ctx, string(res.Value))

		if err == nil && normalize(p.PatientID) == normalize(patientID) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (c *ConsentContract) getTemplate(
	ctx contractapi.TransactionContextInterface,
	templateID string,
) (*ConsentTemplate, error) {
	b, err := ctx.GetStub().GetState(templateKey(templateID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("template not found")
	}
	var t ConsentTemplate
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (c *ConsentContract) listPatientTemplates(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*ConsentTemplate, error) {
	iter, err := ctx.GetStub().GetStateByRange(
		"PTPL_"+normalize(patientID)+"_",
		"PTPL_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()
	var out []*ConsentTemplate
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		t, err := c.getTemplate(ctx, string(res.Value))
		if err != nil {
			continue
		}

		if normalize(t.PatientID) != normalize(patientID) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func (c *ConsentContract) resolveTemplateOwner(ctx contractapi.TransactionContextInterface, patientID string) (string, error) {
	if err := requireOneOf(ctx, RolePatient, RolePortalService); err != nil {
		return "", err
	}
	role, err := getRole(ctx)
	if err != nil {
		return "", err
	}
	enroll, err := getEnrollmentID(ctx)
	if err != nil {
		return "", err
	}
	if role == RolePortalService {
		owner := normalize(patientID)
		if owner == "" {
			return "", fmt.Errorf("patientID required for portal-service calls")
		}

		if err := c.validatePatient(ctx, owner); err != nil {
			return "", err
		}
		return owner, nil
	}
	if clean(patientID) != "" && normalize(patientID) != enroll {
		return "", fmt.Errorf("patientID must match caller")
	}
	return enroll, nil
}

func (c *ConsentContract) CreateConsentTemplate(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	templateID string,
	requesterID string,
	endorsementID string,
	projectHash string,
	purposesJSON string,
	dataCategoriesJSON string,
	specialCategoryOptIn bool,
	specialCategoriesJSON string,
	witnessID string,
	maxDurationDays int64,
	maxTriggers int,
	profileID string,
	notifyOnTrigger bool,
) error {
	enroll, err := c.resolveTemplateOwner(ctx, patientID)
	if err != nil {
		return err
	}
	templateID = clean(templateID)
	if templateID == "" {
		return fmt.Errorf("templateID required")
	}
	existing, err := ctx.GetStub().GetState(templateKey(templateID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("template already exists")
	}

	existing_templates, _ := c.listPatientTemplates(ctx, enroll)
	if len(existing_templates) >= maxTemplatesPerPatient {
		return fmt.Errorf("template count would exceed soft cap of %d", maxTemplatesPerPatient)
	}
	purposes, err := parseStringArrayJSON(purposesJSON)
	if err != nil {
		return fmt.Errorf("invalid purposes JSON")
	}
	categories, err := parseStringArrayJSON(dataCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid categories JSON")
	}
	specialCats, err := parseStringArrayJSON(specialCategoriesJSON)
	if err != nil {
		return fmt.Errorf("invalid specialCategories JSON")
	}

	if specialCategoryOptIn {
		if clean(witnessID) == "" {
			return fmt.Errorf("witnessID required for special-category opt-in")
		}
		if len(specialCats) == 0 {
			return fmt.Errorf("specialCategories list required when SpecialCategoryOptIn=true")
		}
	}

	if maxTriggers < 0 {
		return fmt.Errorf("maxTriggers cannot be negative (use 0 for unlimited)")
	}

	inheritedCapSeconds := int64(0)
	var profile *TrustProfile
	if clean(profileID) != "" {
		profile, err = c.getProfile(ctx, profileID)
		if err != nil {
			return err
		}
		if profile.PatientID != enroll {
			return fmt.Errorf("profile belongs to another patient")
		}
		if profile.Status != ProfileStatusActive {
			return fmt.Errorf("profile is not active")
		}
		if specialCategoryOptIn && !profile.SpecialCategoryAllowed {
			return fmt.Errorf("profile does not allow special-category templates")
		}

		if len(purposes) == 0 {
			purposes = profile.DefaultPurposes
		}
		if len(categories) == 0 {
			categories = profile.DefaultDataCategories
		}
		if endorsementID == "" {
			endorsementID = profile.DefaultEndorsementID
		}

		if maxDurationDays <= 0 && profile.DefaultMaxDurationCap > 0 {
			inheritedCapSeconds = profile.DefaultMaxDurationCap
		}
		if maxTriggers == 0 {
			maxTriggers = profile.DefaultMaxTriggers
		}
	}

	for _, p := range purposes {
		if err := validateWildcardDepth(p); err != nil {
			return err
		}
	}
	for _, ca := range categories {
		if err := validateWildcardDepth(ca); err != nil {
			return err
		}

		if ca == "*" {
			return fmt.Errorf("universal wildcard not allowed in DataCategories")
		}
	}

	for _, p := range purposes {
		if p == "*" && !specialCategoryOptIn {
			return fmt.Errorf("universal-purpose wildcard requires SpecialCategoryOptIn=true")
		}
	}

	if len(purposes) == 0 {
		return fmt.Errorf("at least one purpose required")
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}

	coolingOff := standardCoolingOffSeconds
	maxCap := standardMaxDurationSeconds
	if specialCategoryOptIn {
		coolingOff = specialCoolingOffSeconds
		maxCap = specialMaxDurationSeconds
	}

	durationCap := maxDurationDays * 86400
	if durationCap <= 0 && inheritedCapSeconds > 0 {
		durationCap = inheritedCapSeconds
	}
	if durationCap <= 0 || durationCap > maxCap {
		durationCap = maxCap
	}
	t := ConsentTemplate{
		TemplateID:               templateID,
		PatientID:                enroll,
		RequesterID:              normalize(requesterID),
		EndorsementID:            normalize(endorsementID),
		ProjectHash:              clean(projectHash),
		Purposes:                 purposes,
		DataCategories:           categories,
		SpecialCategoryOptIn:     specialCategoryOptIn,
		SpecialCategories:        specialCats,
		WitnessID:                normalize(witnessID),
		ValidFrom:                now + coolingOff,
		ValidUntil:               now + coolingOff + durationCap,
		MaxDurationCap:           durationCap,
		MaxTriggers:              maxTriggers,
		TriggerCount:             0,
		CoolingOffEndsAt:         now + coolingOff,
		RequireActiveEndorsement: true,
		Status:                   TemplateStatusPendingCoolOff,
		CreatedAt:                now,
		NotifyOnTrigger:          notifyOnTrigger || specialCategoryOptIn,
		ProfileID:                clean(profileID),
		Version:                  1,
	}
	b, _ := json.Marshal(t)
	if err := ctx.GetStub().PutState(templateKey(templateID), b); err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(patientTemplateIndexKey(enroll, templateID), []byte(templateID)); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(t)

	createdEvent := "StandingRuleCreated"
	if specialCategoryOptIn {
		createdEvent = "SpecialCategoryStandingRuleCreated"
	}
	_ = ctx.GetStub().SetEvent(createdEvent, evBytes)
	if specialCategoryOptIn {
		_ = c.writeAudit(ctx, "template:"+templateID, ActionSpecialCatTemplateCreated,
			"witness="+witnessID, "owner", true, enroll, "special-category opt-in", witnessID, "explicit_opt_in")
	}
	return c.writeAudit(ctx, "template:"+templateID, ActionTemplateCreated,
		fmt.Sprintf("requester=%s purposes=%d categories=%d coolingOff=%ds profile=%s",
			requesterID, len(purposes), len(categories), coolingOff, profileID),
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) PauseConsentTemplate(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	templateID string,
) error {
	return c.toggleTemplate(ctx, patientID, templateID, TemplateStatusPaused, ActionTemplatePaused, "StandingRulePaused")
}

func (c *ConsentContract) ResumeConsentTemplate(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	templateID string,
) error {
	t, err := c.getTemplate(ctx, templateID)
	if err != nil {
		return err
	}
	if t.Status == TemplateStatusRevoked {
		return fmt.Errorf("a revoked standing rule cannot be resumed; create a new one")
	}
	return c.toggleTemplate(ctx, patientID, templateID, TemplateStatusActive, ActionTemplateResumed, "StandingRuleResumed")
}

func (c *ConsentContract) toggleTemplate(
	ctx contractapi.TransactionContextInterface,
	patientID, templateID, newStatus, action, eventName string,
) error {
	enroll, err := c.resolveTemplateOwner(ctx, patientID)
	if err != nil {
		return err
	}
	t, err := c.getTemplate(ctx, templateID)
	if err != nil {
		return err
	}
	if t.PatientID != enroll {
		return fmt.Errorf("only owner may toggle template")
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	t.Status = newStatus
	if newStatus == TemplateStatusPaused {
		t.PausedAt = now
	}
	t.Version++
	b, _ := json.Marshal(t)
	if err := ctx.GetStub().PutState(templateKey(templateID), b); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(t)
	_ = ctx.GetStub().SetEvent(eventName, evBytes)
	return c.writeAudit(ctx, "template:"+templateID, action, "",
		"owner", false, "", "", "", "")
}

func (c *ConsentContract) RevokeConsentTemplate(
	ctx contractapi.TransactionContextInterface,
	patientID string,
	templateID string,
	reason string,
) error {
	enroll, err := c.resolveTemplateOwner(ctx, patientID)
	if err != nil {
		return err
	}
	t, err := c.getTemplate(ctx, templateID)
	if err != nil {
		return err
	}
	if t.PatientID != enroll {
		return fmt.Errorf("only owner may revoke template")
	}
	now, err := txTime(ctx)
	if err != nil {
		return err
	}
	t.Status = TemplateStatusRevoked
	t.RevokedAt = now
	t.Version++
	b, _ := json.Marshal(t)
	if err := ctx.GetStub().PutState(templateKey(templateID), b); err != nil {
		return err
	}
	evBytes, _ := json.Marshal(t)
	_ = ctx.GetStub().SetEvent("StandingRuleRevoked", evBytes)
	return c.writeAudit(ctx, "template:"+templateID, ActionTemplateRevoked,
		clean(reason), "owner", false, "", "", "", "")
}

func (c *ConsentContract) GetMyConsentTemplates(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*ConsentTemplate, error) {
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
	return c.listPatientTemplates(ctx, patientID)
}

func (c *ConsentContract) matchStandingRule(
	ctx contractapi.TransactionContextInterface,
	patientID, requesterID string,
	purposes, categories []string,
	projectHash, specialCategory string,
) (*ConsentTemplate, error) {
	now, err := txTime(ctx)
	if err != nil {
		return nil, err
	}
	templates, err := c.listPatientTemplates(ctx, patientID)
	if err != nil {
		return nil, err
	}
	for _, t := range templates {
		if t.Status == TemplateStatusPendingCoolOff && now < t.CoolingOffEndsAt {
			continue
		}
		if t.Status != TemplateStatusActive && t.Status != TemplateStatusPendingCoolOff {
			continue
		}

		if t.Status == TemplateStatusPendingCoolOff && now >= t.CoolingOffEndsAt {
			t.Status = TemplateStatusActive
			tb, _ := json.Marshal(t)
			_ = ctx.GetStub().PutState(templateKey(t.TemplateID), tb)
			ev, _ := json.Marshal(t)
			_ = ctx.GetStub().SetEvent("StandingRuleActivated", ev)
		}

		if t.ValidUntil > 0 && now >= t.ValidUntil {
			continue
		}

		if t.ProfileID != "" {
			p, err := c.getProfile(ctx, t.ProfileID)
			if err != nil || p.Status != ProfileStatusActive || p.PauseAll {
				continue
			}
		}

		if t.RequesterID != "" && normalize(t.RequesterID) != normalize(requesterID) {
			continue
		}

		if t.ProjectHash != "" && normalize(t.ProjectHash) != normalize(projectHash) {
			continue
		}

		if t.EndorsementID != "" {
			ok, err := invokeBool(ctx, "clinical_endorsement", "ValidateEndorsementForParticipantAndPatient",
				t.EndorsementID, requesterID, patientID)
			if err != nil || !ok {
				continue
			}
		}

		if normalize(specialCategory) != "" && normalize(specialCategory) != "none" {
			if !t.SpecialCategoryOptIn {
				continue
			}
			if !containsString(t.SpecialCategories, specialCategory) {
				continue
			}

			if t.LastReConfirmedAt > 0 && now-t.LastReConfirmedAt > specialReConfirmInterval {
				continue
			}
			if t.LastReConfirmedAt == 0 && now-t.CreatedAt > specialReConfirmInterval {
				continue
			}
		}

		purposeOK := true
		for _, p := range purposes {
			if !matchAnyScope(t.Purposes, p) {
				purposeOK = false
				break
			}
		}
		if !purposeOK {
			continue
		}

		catOK := true
		for _, ca := range categories {
			if !matchAnyScope(t.DataCategories, ca) {
				catOK = false
				break
			}
		}
		if !catOK {
			continue
		}

		ok, _ := invokeBool(ctx, "registration", "IsParticipantActive", requesterID)
		if !ok {
			continue
		}

		if t.MaxTriggers > 0 && t.TriggerCount >= t.MaxTriggers {
			continue
		}

		return t, nil
	}
	return nil, nil
}

type ConsentDashboardSummary struct {
	PatientID            string `json:"patientID"`
	ActiveConsentsCount  int    `json:"activeConsentsCount"`
	RevokedThisYearCount int    `json:"revokedThisYearCount"`
	ActiveTemplatesCount int    `json:"activeTemplatesCount"`
	ActiveProfilesCount  int    `json:"activeProfilesCount"`
	RequestsLast30Days   int    `json:"requestsLast30Days"`
	BlockedLast30Days    int    `json:"blockedLast30Days"`
	BypassedLast30Days   int    `json:"bypassedLast30Days"`
	DistinctRequesters   int    `json:"distinctRequesters"`
	GeneratedAt          int64  `json:"generatedAt"`
}

func (c *ConsentContract) GetMyConsentDashboard(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) (*ConsentDashboardSummary, error) {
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
	now, _ := txTime(ctx)
	cutoff30d := now - (30 * 86400)
	cutoffYear := now - (365 * 86400)

	summary := &ConsentDashboardSummary{
		PatientID:   normalize(patientID),
		GeneratedAt: now,
	}

	templates, _ := c.listPatientTemplates(ctx, patientID)
	for _, t := range templates {
		if t.Status == TemplateStatusActive {
			summary.ActiveTemplatesCount++
		}
	}

	profIter, _ := ctx.GetStub().GetStateByRange(
		"PPROF_"+normalize(patientID)+"_",
		"PPROF_"+normalize(patientID)+"_~",
	)
	if profIter != nil {
		for profIter.HasNext() {
			res, err := profIter.Next()
			if err != nil {
				break
			}
			p, err := c.getProfile(ctx, string(res.Value))

			if err == nil && normalize(p.PatientID) == normalize(patientID) && p.Status == ProfileStatusActive {
				summary.ActiveProfilesCount++
			}
		}
		_ = profIter.Close()
	}

	histIter, _ := ctx.GetStub().GetStateByRange(
		"REQHIST_"+normalize(patientID)+"_",
		"REQHIST_"+normalize(patientID)+"_~",
	)
	if histIter != nil {
		requesterSet := map[string]bool{}
		for histIter.HasNext() {
			res, err := histIter.Next()
			if err != nil {
				break
			}
			var h ConsentRequestHistory
			if err := json.Unmarshal(res.Value, &h); err != nil {
				continue
			}

			if normalize(h.PatientID) != normalize(patientID) {
				continue
			}
			if h.RequestedAt < cutoff30d {
				continue
			}
			summary.RequestsLast30Days++
			requesterSet[h.RequesterID] = true
			switch normalizeUpper(h.Outcome) {
			case "BLOCKED", "BLACKLISTED":

				summary.BlockedLast30Days++
			case "BYPASSED":
				summary.BypassedLast30Days++
			}
		}
		summary.DistinctRequesters = len(requesterSet)
		_ = histIter.Close()
	}

	consIter, _ := ctx.GetStub().GetStateByPartialCompositeKey("CONSENT_BY_PATIENT", []string{normalize(patientID)})
	if consIter != nil {
		for consIter.HasNext() {
			res, err := consIter.Next()
			if err != nil {
				break
			}
			var obj Consent
			if err := json.Unmarshal(res.Value, &obj); err != nil {
				continue
			}
			if normalizeUpper(obj.Status) == ConsentActive {
				summary.ActiveConsentsCount++
			}
			if normalizeUpper(obj.Status) == ConsentRevoked && obj.UpdatedAt >= cutoffYear {
				summary.RevokedThisYearCount++
			}
		}
		_ = consIter.Close()
	}
	return summary, nil
}

func (c *ConsentContract) RequestConsentWithFatigueCheck(
	ctx contractapi.TransactionContextInterface,
	consentID string,
	patientID string,
	requesterID string,
	purposesJSON string,
	dataCategoriesJSON string,
	lawfulBasis string,
	specialCategory string,
	policyDocHash string,
	projectHash string,
	notBefore int64,
	expiryAt int64,
) (string, error) {
	if err := requireOneOf(ctx, RolePatient, RoleDoctor, RoleNurse, RoleResearcher,
		RoleAuthorizedClinician, RoleIdentityAdmin, RolePortalService,
		RoleConsentAuthorityService); err != nil {
		return "", err
	}

	purposes, _ := parseStringArrayJSON(purposesJSON)
	categories, _ := parseStringArrayJSON(dataCategoriesJSON)
	signature := computeRequestSignature(requesterID, purposes, categories, projectHash)

	outcome, err := c.checkConsentFatigue(ctx, patientID, requesterID, signature, specialCategory, lawfulBasis, projectHash)
	if err != nil {
		return "", err
	}

	if outcome.Tier == FatigueTierBlacklisted {
		_ = c.saveRequestHistory(ctx, patientID, requesterID, signature,
			purposes, categories, specialCategory, projectHash, lawfulBasis,
			"BLACKLISTED", outcome.Reason, "", "", "")
		_ = c.writeAudit(ctx, "fatigue:"+normalize(patientID), ActionRequestBlacklisted,
			outcome.Reason, "system", false, "", "", "", "")

		return FatigueTierBlacklisted, nil
	}

	if outcome.Tier == FatigueTierBlockedCooldown {
		_ = c.saveRequestHistory(ctx, patientID, requesterID, signature,
			purposes, categories, specialCategory, projectHash, lawfulBasis,
			"BLOCKED", outcome.Reason, "", "", "")
		ev, _ := json.Marshal(map[string]string{
			"patientID": patientID, "requesterID": requesterID, "reason": outcome.Reason,
		})
		_ = ctx.GetStub().SetEvent("ConsentRequestBlocked", ev)
		_ = c.writeAudit(ctx, "fatigue:"+normalize(patientID), ActionRequestBlocked,
			outcome.Reason, "system", false, "", "", "", "")

		return FatigueTierBlockedCooldown, nil
	}

	if outcome.Tier == FatigueTierMandatoryBypass {
		err := c.requestConsentInternal(ctx, consentID, patientID, requesterID,
			purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory,
			policyDocHash, notBefore, expiryAt)
		if err != nil {
			return "", err
		}
		_ = c.saveRequestHistory(ctx, patientID, requesterID, signature,
			purposes, categories, specialCategory, projectHash, lawfulBasis,
			"BYPASSED", "", outcome.BypassBasis, consentID, "")
		ev, _ := json.Marshal(map[string]string{
			"consentID": consentID, "basis": outcome.BypassBasis,
		})
		_ = ctx.GetStub().SetEvent("MandatoryBypassUsed", ev)
		_ = c.writeAudit(ctx, "fatigue:"+normalize(patientID), ActionMandatoryBypass,
			"basis="+outcome.BypassBasis, "system", false, "", "", "", "")
		return FatigueTierMandatoryBypass, nil
	}

	matched, err := c.matchStandingRule(ctx, patientID, requesterID, purposes, categories, projectHash, specialCategory)
	if err != nil {
		return "", err
	}
	if matched != nil {
		err := c.autoApproveViaTemplate(ctx, consentID, patientID, requesterID,
			purposes, categories, lawfulBasis, specialCategory, policyDocHash,
			notBefore, expiryAt, matched)
		if err != nil {
			return "", err
		}
		_ = c.saveRequestHistory(ctx, patientID, requesterID, signature,
			purposes, categories, specialCategory, projectHash, lawfulBasis,
			"APPROVED", "", "", consentID, matched.TemplateID)
		return "AUTO_APPROVED", nil
	}

	nearFatigue := outcome.Tier == FatigueTierAllowWithNotice

	err = c.requestConsentInternal(ctx, consentID, patientID, requesterID,
		purposesJSON, dataCategoriesJSON, lawfulBasis, specialCategory,
		policyDocHash, notBefore, expiryAt)
	if err != nil {
		return "", err
	}
	_ = c.saveRequestHistory(ctx, patientID, requesterID, signature,
		purposes, categories, specialCategory, projectHash, lawfulBasis,
		"ALLOWED", "", "", consentID, "")

	if nearFatigue {
		ev, _ := json.Marshal(map[string]string{
			"patientID": patientID, "requesterID": requesterID, "reason": outcome.Reason,
		})
		_ = ctx.GetStub().SetEvent("ConsentRequestNearFatigue", ev)
	}
	return FatigueTierAllow, nil
}

func (c *ConsentContract) autoApproveViaTemplate(
	ctx contractapi.TransactionContextInterface,
	consentID, patientID, requesterID string,
	purposes, categories []string,
	lawfulBasis, specialCategory, policyDocHash string,
	notBefore, expiryAt int64,
	t *ConsentTemplate,
) error {
	if len(categories) == 0 {
		return fmt.Errorf("at least one data category required")
	}

	if err := c.validatePatient(ctx, patientID); err != nil {
		return err
	}

	now, err := txTime(ctx)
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
	certHash, err := getCertHash(ctx)
	if err != nil {
		return err
	}

	existing, err := ctx.GetStub().GetState(consentKey(consentID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("consent already exists")
	}

	if t.MaxDurationCap > 0 {
		maxExpiry := now + t.MaxDurationCap
		if expiryAt <= 0 || expiryAt > maxExpiry {
			expiryAt = maxExpiry
		}
	}

	obj := Consent{
		ConsentID:         consentID,
		PatientID:         patientID,
		RequesterID:       requesterID,
		Purposes:          purposes,
		DataCategories:    categories,
		LawfulBasis:       lawfulBasis,
		SpecialCategory:   specialCategory,
		PolicyDocHash:     policyDocHash,
		Status:            ConsentActive,
		Decision:          DecisionAllow,
		NotBefore:         notBefore,
		ExpiryAt:          expiryAt,
		OwnerEnrollmentID: patientID,
		OwnerMSP:          msp,
		OwnerCertHash:     certHash,

		Signatories:       []string{},
		CollectedSignoffs: []Signoff{{Signatory: "template:" + t.TemplateID, Decision: DecisionAllow, Timestamp: now, CertHash: certHash}},
		Version:           1,
		CreatedAt:         now,
		UpdatedAt:         now,
		ApprovedAt:        now,
		ApprovedBy:        "template:" + t.TemplateID,
	}
	if err := c.saveConsent(ctx, &obj); err != nil {
		return err
	}

	t.TriggerCount++
	t.LastTriggeredAt = now
	t.LastTriggeredConsentID = consentID
	t.Version++
	tb, _ := json.Marshal(t)
	_ = ctx.GetStub().PutState(templateKey(t.TemplateID), tb)

	ev, _ := json.Marshal(t)
	_ = ctx.GetStub().SetEvent("StandingRuleTriggered", ev)
	action := ActionTemplateTriggered
	if t.SpecialCategoryOptIn {
		_ = ctx.GetStub().SetEvent("SpecialCategoryStandingRuleTriggered", ev)
		action = ActionSpecialCatTemplateTriggered
	}

	return c.writeAudit(ctx, "template:"+t.TemplateID, action,
		"consentID="+consentID, "template", true, enroll, "standing rule auto-approval", "", "")
}

func (c *ConsentContract) supersedeConflictingConsents(
	ctx contractapi.TransactionContextInterface,
	patientID, requesterID string,
	purposes, categories []string,
	excludeConsentID string,
) error {
	signature := computeRequestSignature(requesterID, purposes, categories, "")
	iter, err := ctx.GetStub().GetStateByPartialCompositeKey("CONSENT_IDX", []string{normalize(patientID), normalize(requesterID)})
	if err != nil {
		return err
	}
	defer iter.Close()
	now, _ := txTime(ctx)
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			break
		}
		_, attrs, err := ctx.GetStub().SplitCompositeKey(res.Key)
		if err != nil || len(attrs) < 3 {
			continue
		}
		candidateConsentID := attrs[2]

		if candidateConsentID == excludeConsentID {
			continue
		}
		obj, err := c.getConsentInternal(ctx, candidateConsentID)
		if err != nil {
			continue
		}
		if obj.Status != ConsentPending {
			continue
		}

		s := computeRequestSignature(obj.RequesterID, obj.Purposes, obj.DataCategories, "")
		if s != signature {
			continue
		}
		obj.Status = ConsentSuperseded
		obj.UpdatedAt = now
		obj.Version++
		_ = c.saveConsent(ctx, obj)
		_ = c.writeAudit(ctx, obj.ConsentID, ActionSupersededByPatient,
			"patient direct action superseded delegate/guardian-staged consent",
			"owner", false, "", "", "", "")
	}
	return nil
}

func main() {
	cc, err := contractapi.NewChaincode(new(ConsentContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
