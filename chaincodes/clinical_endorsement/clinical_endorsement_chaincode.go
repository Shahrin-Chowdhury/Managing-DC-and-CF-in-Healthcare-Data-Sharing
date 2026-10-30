package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

type ClinicalEndorsementContract struct {
	contractapi.Contract
}

const (
	registrationCC = "registration"
	patientCC      = "patient_id"
	channel        = "mychannel"

	maxEndorsementDurationSeconds = int64(30 * 24 * 3600)

	ActionCreateEndorsement       = "CREATE_ENDORSEMENT"
	ActionRevokeEndorsement       = "REVOKE_ENDORSEMENT"
	ActionCorrectJustification    = "CORRECT_JUSTIFICATION"
	ActionCorrectDataCategories   = "CORRECT_DATA_CATEGORIES"
	ActionAttestMandatoryOverride = "ATTEST_MANDATORY_OVERRIDE"
	ActionReadByAdmin             = "READ_BY_ADMIN"
)

const (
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

type ClinicalEndorsementRecord struct {
	EndorsementID string `json:"endorsementID"`

	PatientID string `json:"patientID"`

	AuthorizedClinicianID string `json:"authorizedClinicianID"`

	EndorsedParticipants []string `json:"endorsedParticipants"`

	Approved bool `json:"approved"`

	ProjectHash string `json:"projectHash"`

	AllowedPurposes []string `json:"allowedPurposes"`

	AccessScope []string `json:"accessScope"`

	AllowedDataCategories []string `json:"allowedDataCategories"`

	AccessExpiry int64 `json:"accessExpiry"`

	ClinicalJustification string `json:"clinicalJustification"`

	MandatoryOverride bool `json:"mandatoryOverride"`

	CoEndorserID string `json:"coEndorserID"`

	MandatoryOverrideAttestedBy string `json:"mandatoryOverrideAttestedBy"`
	MandatoryOverrideAttestedAt int64  `json:"mandatoryOverrideAttestedAt"`

	Revoked      bool   `json:"revoked"`
	RevokedAt    int64  `json:"revokedAt"`
	RevokedBy    string `json:"revokedBy"`
	RevokeReason string `json:"revokeReason"`

	CreatedAt int64 `json:"createdAt"`
	Version   int64 `json:"version"`
}

type EndorsementAudit struct {
	AuditID       string `json:"auditID"`
	EndorsementID string `json:"endorsementID"`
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

func normalizeUpper(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

func endorsementKey(endorsementID string) string {
	return "ENDORSEMENT_" + clean(endorsementID)
}

func patientEndorsementIndexKey(patientID, endorsementID string) string {
	return "PENDORSE_" + normalize(patientID) + "_" + clean(endorsementID)
}

func auditKey(endorsementID, txID, action string) string {
	return "ENDAUDIT_" + clean(endorsementID) + "_" + clean(txID) + "_" + normalize(action)
}

func contains(list []string, target string) bool {
	target = normalize(target)
	for _, v := range list {
		if normalize(v) == target {
			return true
		}
	}
	return false
}

func containsPurpose(purposes []string, purpose string) bool {
	purpose = normalize(purpose)
	for _, p := range purposes {
		if normalize(p) == purpose {
			return true
		}
	}
	return false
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
	return ts.GetSeconds(), nil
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

func canEndorse(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (bool, error) {
	return invokeBool(ctx, registrationCC, "CanInitiateEmergency", participantID)
}

func isParticipantActive(
	ctx contractapi.TransactionContextInterface,
	participantID string,
) (bool, error) {
	return invokeBool(ctx, registrationCC, "IsParticipantActive", participantID)
}

func (c *ClinicalEndorsementContract) writeAudit(
	ctx contractapi.TransactionContextInterface,
	endorsementID, action, details string,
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
	a := EndorsementAudit{
		AuditID:             txID + ":" + action,
		EndorsementID:       clean(endorsementID),
		Action:              normalizeUpper(action),
		InvokerEnrollmentID: enroll,
		InvokerMSP:          msp,
		InvokerRole:         role,
		InvokerCertHash:     certHash,
		Timestamp:           now,
		Details:             clean(details),
		TxID:                txID,
	}
	key := auditKey(endorsementID, txID, action)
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

func (c *ClinicalEndorsementContract) CreateClinicalEndorsement(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	patientID string,
	endorsedParticipantsJSON string,
	projectHash string,
	allowedPurposesJSON string,
	accessScopeJSON string,
	allowedDataCategoriesJSON string,
	accessExpiry int64,
	clinicalJustification string,
	mandatoryOverride bool,
	coEndorserID string,
) error {
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	authorised, err := canEndorse(ctx, caller)
	if err != nil {
		return fmt.Errorf("endorser validation failed: %v", err)
	}
	if !authorised {
		return fmt.Errorf("caller is not an authorised endorsing clinician")
	}

	endorsementID = clean(endorsementID)
	patientID = clean(patientID)
	projectHash = clean(projectHash)
	clinicalJustification = clean(clinicalJustification)
	coEndorserID = normalize(coEndorserID)

	if endorsementID == "" || patientID == "" {
		return fmt.Errorf("missing required fields")
	}
	if clean(clinicalJustification) == "" {
		return fmt.Errorf("clinicalJustification required for endorsement audit trail")
	}

	nowCheck, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if accessExpiry <= nowCheck {
		return fmt.Errorf("accessExpiry must be an absolute unix timestamp in the future (got %d, now %d)", accessExpiry, nowCheck)
	}
	if accessExpiry > nowCheck+maxEndorsementDurationSeconds {
		return fmt.Errorf("accessExpiry exceeds the maximum endorsement duration of %d seconds", maxEndorsementDurationSeconds)
	}

	patientOK, err := invokeBool(ctx, patientCC, "ValidatePatientForAccess", patientID)
	if err != nil {
		return fmt.Errorf("patient validation failed: %v", err)
	}
	if !patientOK {
		return fmt.Errorf("patient %s does not exist or is not available for access", patientID)
	}

	if mandatoryOverride {
		if coEndorserID == "" {
			return fmt.Errorf("mandatoryOverride=true requires coEndorserID (two-clinician attestation)")
		}
		if coEndorserID == caller {
			return fmt.Errorf("co-endorser must be a distinct identity from the endorsing clinician")
		}
		coAuth, err := canEndorse(ctx, coEndorserID)
		if err != nil {
			return fmt.Errorf("co-endorser authority check failed: %v", err)
		}
		if !coAuth {
			return fmt.Errorf("co-endorser does not hold emergency-clinical authority")
		}
	}

	existing, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("endorsement already exists")
	}

	var endorsedParticipants []string
	if err := json.Unmarshal([]byte(endorsedParticipantsJSON), &endorsedParticipants); err != nil {
		return fmt.Errorf("invalid endorsed-participants JSON")
	}
	if len(endorsedParticipants) == 0 {
		return fmt.Errorf("at least one endorsed participant required")
	}
	for i := range endorsedParticipants {
		endorsedParticipants[i] = normalize(endorsedParticipants[i])
	}

	var allowedPurposes []string
	if clean(allowedPurposesJSON) != "" {
		if err := json.Unmarshal([]byte(allowedPurposesJSON), &allowedPurposes); err != nil {
			return fmt.Errorf("invalid allowed purposes JSON")
		}
		for i := range allowedPurposes {
			allowedPurposes[i] = normalize(allowedPurposes[i])
		}
	}

	var accessScope []string
	if clean(accessScopeJSON) != "" {
		if err := json.Unmarshal([]byte(accessScopeJSON), &accessScope); err != nil {
			return fmt.Errorf("invalid access scope JSON")
		}
		for i := range accessScope {
			accessScope[i] = normalize(accessScope[i])
		}
	}

	var allowedDataCategories []string
	if clean(allowedDataCategoriesJSON) != "" {
		if err := json.Unmarshal([]byte(allowedDataCategoriesJSON), &allowedDataCategories); err != nil {
			return fmt.Errorf("invalid allowed data categories JSON")
		}
		for i := range allowedDataCategories {
			allowedDataCategories[i] = normalize(allowedDataCategories[i])
		}
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}

	rec := ClinicalEndorsementRecord{
		EndorsementID:         endorsementID,
		PatientID:             patientID,
		AuthorizedClinicianID: caller,
		EndorsedParticipants:  endorsedParticipants,
		Approved:              true,
		ProjectHash:           projectHash,
		AllowedPurposes:       allowedPurposes,
		AccessScope:           accessScope,
		AllowedDataCategories: allowedDataCategories,
		AccessExpiry:          accessExpiry,
		ClinicalJustification: clinicalJustification,

		MandatoryOverride: false,
		CoEndorserID:      coEndorserID,
		CreatedAt:         now,
		Version:           1,
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(endorsementKey(endorsementID), b); err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(patientEndorsementIndexKey(patientID, endorsementID), []byte(endorsementID)); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(rec)
	_ = ctx.GetStub().SetEvent("EndorsementCreated", evBytes)

	return c.writeAudit(ctx, endorsementID, ActionCreateEndorsement,
		fmt.Sprintf("patient=%s participants=%d purposes=%d categories=%d expiry=%d",
			patientID, len(endorsedParticipants), len(allowedPurposes), len(allowedDataCategories), accessExpiry))
}

func (c *ClinicalEndorsementContract) AttestMandatoryOverride(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	attestationJustification string,
) error {
	endorsementID = clean(endorsementID)
	attestationJustification = clean(attestationJustification)
	if endorsementID == "" {
		return fmt.Errorf("endorsementID required")
	}
	if attestationJustification == "" {
		return fmt.Errorf("attestationJustification required for the audit trail")
	}

	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}

	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("endorsement not found")
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}

	if rec.CoEndorserID == "" {
		return fmt.Errorf("this endorsement names no co-endorser, so no override can be attested")
	}
	if caller != normalize(rec.CoEndorserID) {
		return fmt.Errorf("only the named co-endorser may attest the mandatory override")
	}
	if caller == normalize(rec.AuthorizedClinicianID) {
		return fmt.Errorf("co-endorser must be a distinct identity from the endorsing clinician")
	}
	if rec.MandatoryOverride {
		return fmt.Errorf("mandatory override already attested by %s", rec.MandatoryOverrideAttestedBy)
	}
	if rec.Revoked {
		return fmt.Errorf("endorsement is revoked")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	if rec.AccessExpiry > 0 && now >= rec.AccessExpiry {
		return fmt.Errorf("endorsement has expired")
	}

	authorised, err := canEndorse(ctx, caller)
	if err != nil {
		return fmt.Errorf("co-endorser authority check failed: %v", err)
	}
	if !authorised {
		return fmt.Errorf("co-endorser no longer holds emergency-clinical authority")
	}

	rec.MandatoryOverride = true
	rec.MandatoryOverrideAttestedBy = caller
	rec.MandatoryOverrideAttestedAt = now
	rec.Version++

	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(endorsementKey(endorsementID), out); err != nil {
		return err
	}

	evBytes, _ := json.Marshal(rec)
	_ = ctx.GetStub().SetEvent("MandatoryOverrideAttested", evBytes)

	return c.writeAudit(ctx, endorsementID, ActionAttestMandatoryOverride,
		fmt.Sprintf("patient=%s endorsedBy=%s attestedBy=%s justification=%s",
			rec.PatientID, rec.AuthorizedClinicianID, caller, attestationJustification))
}

func (c *ClinicalEndorsementContract) ReindexEndorsementForPatient(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if !isAdminRole(role) {
		return fmt.Errorf("unauthorized: admin role required")
	}
	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("endorsement not found")
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}
	return ctx.GetStub().PutState(patientEndorsementIndexKey(rec.PatientID, endorsementID), []byte(endorsementID))
}

func (c *ClinicalEndorsementContract) ListEndorsementsForPatient(
	ctx contractapi.TransactionContextInterface,
	patientID string,
) ([]*ClinicalEndorsementRecord, error) {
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

	iter, err := ctx.GetStub().GetStateByRange(
		"PENDORSE_"+normalize(patientID)+"_",
		"PENDORSE_"+normalize(patientID)+"_~",
	)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	out := []*ClinicalEndorsementRecord{}
	for iter.HasNext() {
		res, err := iter.Next()
		if err != nil {
			return nil, err
		}
		endorsementID := string(res.Value)
		b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
		if err != nil || b == nil {
			continue
		}
		var rec ClinicalEndorsementRecord
		if err := json.Unmarshal(b, &rec); err != nil {
			continue
		}

		if rec.EndorsedParticipants == nil {
			rec.EndorsedParticipants = []string{}
		}
		if rec.AllowedPurposes == nil {
			rec.AllowedPurposes = []string{}
		}
		if rec.AccessScope == nil {
			rec.AccessScope = []string{}
		}
		if rec.AllowedDataCategories == nil {
			rec.AllowedDataCategories = []string{}
		}
		out = append(out, &rec)
	}
	return out, nil
}

func (c *ClinicalEndorsementContract) RevokeEndorsement(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	reason string,
) error {
	endorsementID = clean(endorsementID)
	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("endorsement not found")
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}
	if rec.Revoked {
		return fmt.Errorf("endorsement already revoked")
	}

	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	caller, err := getEnrollmentID(ctx)
	if err != nil {
		return err
	}
	if role != RoleComplianceAdmin && caller != normalize(rec.AuthorizedClinicianID) {
		return fmt.Errorf("only endorsing clinician or compliance_admin may revoke")
	}

	now, err := txUnix(ctx)
	if err != nil {
		return err
	}
	rec.Revoked = true
	rec.RevokedAt = now
	rec.RevokedBy = caller
	rec.RevokeReason = clean(reason)
	rec.Version++

	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(endorsementKey(endorsementID), out); err != nil {
		return err
	}

	return c.writeAudit(ctx, endorsementID, ActionRevokeEndorsement,
		fmt.Sprintf("reason=%s by=%s", reason, caller))
}

func (c *ClinicalEndorsementContract) CorrectClinicalJustification(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	newJustification string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if !isAdminRole(role) {
		return fmt.Errorf("unauthorized: admin role required")
	}
	newJustification = clean(newJustification)
	if newJustification == "" {
		return fmt.Errorf("newJustification required")
	}

	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("endorsement not found")
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}

	if rec.Revoked {
		return fmt.Errorf("endorsement is revoked")
	}
	if rec.AccessExpiry > 0 {
		now, err := txUnix(ctx)
		if err != nil {
			return err
		}
		if now >= rec.AccessExpiry {
			return fmt.Errorf("endorsement has expired")
		}
	}

	oldJustification := rec.ClinicalJustification
	rec.ClinicalJustification = newJustification
	rec.Version++

	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(endorsementKey(endorsementID), out); err != nil {
		return err
	}

	return c.writeAudit(ctx, endorsementID, ActionCorrectJustification,
		fmt.Sprintf("old=%q new=%q", oldJustification, newJustification))
}

func (c *ClinicalEndorsementContract) CorrectAllowedDataCategories(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	newAllowedDataCategoriesJSON string,
) error {
	role, err := getRole(ctx)
	if err != nil {
		return err
	}
	if !isAdminRole(role) {
		return fmt.Errorf("unauthorized: admin role required")
	}
	var newCategories []string
	if err := json.Unmarshal([]byte(newAllowedDataCategoriesJSON), &newCategories); err != nil {
		return fmt.Errorf("newAllowedDataCategoriesJSON must be a JSON array of strings")
	}
	if len(newCategories) == 0 {
		return fmt.Errorf("newAllowedDataCategoriesJSON must not be empty")
	}

	for i := range newCategories {
		newCategories[i] = normalize(newCategories[i])
	}

	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return err
	}
	if b == nil {
		return fmt.Errorf("endorsement not found")
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return err
	}

	if rec.Revoked {
		return fmt.Errorf("endorsement is revoked")
	}
	if rec.AccessExpiry > 0 {
		now, err := txUnix(ctx)
		if err != nil {
			return err
		}
		if now >= rec.AccessExpiry {
			return fmt.Errorf("endorsement has expired")
		}
	}

	if len(rec.AllowedDataCategories) > 0 {
		for _, nc := range newCategories {
			if !contains(rec.AllowedDataCategories, nc) {
				return fmt.Errorf("category %q is not on this endorsement; categories can be narrowed but not widened, create a new endorsement to add one", nc)
			}
		}
	}

	oldCategories := rec.AllowedDataCategories
	rec.AllowedDataCategories = newCategories
	rec.Version++

	out, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(endorsementKey(endorsementID), out); err != nil {
		return err
	}

	return c.writeAudit(ctx, endorsementID, ActionCorrectDataCategories,
		fmt.Sprintf("old=%v new=%v", oldCategories, newCategories))
}

func (c *ClinicalEndorsementContract) validateEndorsementInternal(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	participantID string,
	patientID string,
	purpose string,
	dataCategory string,
	requirePurpose bool,
) (bool, error) {
	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return false, err
	}
	if b == nil {
		return false, nil
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return false, err
	}
	if !rec.Approved || rec.Revoked {
		return false, nil
	}
	if rec.AccessExpiry > 0 {
		now, err := txUnix(ctx)
		if err != nil {
			return false, err
		}
		if now >= rec.AccessExpiry {
			return false, nil
		}
	}
	if clean(patientID) != "" && clean(rec.PatientID) != clean(patientID) {
		return false, nil
	}
	if clean(participantID) != "" && !contains(rec.EndorsedParticipants, participantID) {
		return false, nil
	}

	if clean(participantID) != "" {
		participantOK, err := isParticipantActive(ctx, participantID)
		if err != nil {
			return false, err
		}
		if !participantOK {
			return false, nil
		}
	}
	if clean(rec.AuthorizedClinicianID) == "" {
		return false, nil
	}
	clinicianOK, err := canEndorse(ctx, rec.AuthorizedClinicianID)
	if err != nil {
		return false, err
	}
	if !clinicianOK {
		return false, nil
	}
	if requirePurpose {
		if clean(purpose) == "" {
			return false, nil
		}
		if len(rec.AllowedPurposes) > 0 && !containsPurpose(rec.AllowedPurposes, purpose) {
			return false, nil
		}
	}
	if clean(dataCategory) != "" && len(rec.AllowedDataCategories) > 0 && !contains(rec.AllowedDataCategories, dataCategory) {
		return false, nil
	}

	if clean(dataCategory) != "" && len(rec.AccessScope) > 0 && !contains(rec.AccessScope, dataCategory) {
		return false, nil
	}
	return true, nil
}

func (c *ClinicalEndorsementContract) ValidateEndorsement(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
) (bool, error) {
	return c.validateEndorsementInternal(ctx, endorsementID, "", "", "", "", false)
}

func (c *ClinicalEndorsementContract) ValidateEndorsementForParticipantAndPatient(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	participantID string,
	patientID string,
) (bool, error) {
	return c.validateEndorsementInternal(ctx, endorsementID, participantID, patientID, "", "", false)
}

func (c *ClinicalEndorsementContract) ValidateEndorsementForParticipantPatientAndPurpose(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	participantID string,
	patientID string,
	purpose string,
) (bool, error) {
	return c.validateEndorsementInternal(ctx, endorsementID, participantID, patientID, purpose, "", true)
}

func (c *ClinicalEndorsementContract) ValidateEndorsementWithCategory(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	participantID string,
	patientID string,
	purpose string,
	dataCategory string,
) (bool, error) {
	return c.validateEndorsementInternal(ctx, endorsementID, participantID, patientID, purpose, dataCategory, true)
}

func (c *ClinicalEndorsementContract) HasMandatoryOverride(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
	participantID string,
	patientID string,
) (bool, error) {
	ok, err := c.validateEndorsementInternal(ctx, endorsementID, participantID, patientID, "", "", false)
	if err != nil || !ok {
		return false, err
	}
	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil || b == nil {
		return false, err
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return false, err
	}
	return rec.MandatoryOverride, nil
}

func (c *ClinicalEndorsementContract) HasMandatoryOverrideForParticipantAndPatient(
	ctx contractapi.TransactionContextInterface,
	participantID string,
	patientID string,
) (bool, error) {
	participantID = normalize(participantID)
	patientID = normalize(patientID)
	if participantID == "" || patientID == "" {
		return false, nil
	}

	iter, err := ctx.GetStub().GetStateByRange(
		"PENDORSE_"+patientID+"_",
		"PENDORSE_"+patientID+"_~",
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
		endorsementID := string(res.Value)
		if endorsementID == "" {
			continue
		}
		b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
		if err != nil || b == nil {
			continue
		}
		var rec ClinicalEndorsementRecord
		if err := json.Unmarshal(b, &rec); err != nil {
			continue
		}

		if !rec.MandatoryOverride {
			continue
		}
		ok, err := c.validateEndorsementInternal(ctx, endorsementID, participantID, patientID, "", "", false)
		if err != nil || !ok {
			continue
		}
		return true, nil
	}
	return false, nil
}

func (c *ClinicalEndorsementContract) GetEndorsement(
	ctx contractapi.TransactionContextInterface,
	endorsementID string,
) (*ClinicalEndorsementRecord, error) {
	b, err := ctx.GetStub().GetState(endorsementKey(endorsementID))
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("endorsement not found")
	}
	var rec ClinicalEndorsementRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}

	role, err := getRole(ctx)
	if err != nil {
		return nil, err
	}
	if !isAdminRole(role) {
		caller, err := getEnrollmentID(ctx)
		if err != nil {
			return nil, err
		}
		if caller != normalize(rec.PatientID) &&
			caller != normalize(rec.AuthorizedClinicianID) &&
			!contains(rec.EndorsedParticipants, caller) {
			return nil, fmt.Errorf("unauthorized")
		}
	} else {
		_ = c.writeAudit(ctx, endorsementID, ActionReadByAdmin, "GetEndorsement")
	}
	return &rec, nil
}

func main() {
	cc, err := contractapi.NewChaincode(new(ClinicalEndorsementContract))
	if err != nil {
		panic(err)
	}
	if err := cc.Start(); err != nil {
		panic(err)
	}
}
