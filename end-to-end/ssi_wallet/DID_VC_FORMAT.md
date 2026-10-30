# SSI identifier and credential format

Shared contract between the Python wallet (`end-to-end/ssi_wallet/`) and the
`patient_id`/`consent` chaincodes. Both sides must produce byte-identical
canonical strings for Ed25519 signing/verification to work.

## 1. DID method — `did:key`

Standard `did:key` construction for an Ed25519 public key:

```
raw_pubkey        = 32 raw bytes (Ed25519 public key)
multicodec_prefix = 0xed 0x01        # varint-encoded multicodec code for ed25519-pub (0xed = 237)
multibase_payload  = multicodec_prefix + raw_pubkey        # 34 bytes
did                = "did:key:z" + base58btc(multibase_payload)
```

Example shape: `did:key:z6Mkf5rGMoatrSj1f4CyvuHBeXJELe9RPdzo2PKGNCKVtZxP`

**Where this is computed:** only in the Python wallet, at key-generation
time. The chaincode never re-derives a public key by parsing the DID
string — see §3.

## 2. Patient DID registration (`patient_id` chaincode)

`RegisterPatientDID(ctx, patientInternalID, did, publicKeyB64, evidenceHash)`

- `did` — the `did:key:z...` string (stored as an opaque, informational identifier)
- `publicKeyB64` — the raw 32-byte Ed25519 public key, `encoding/base64`
  standard encoding. **This field, not the DID string, is what every
  future signature verification actually uses.**
- `evidenceHash` — SHA-256 of whatever out-of-band binding evidence exists
  (kept consistent with the framework's existing `*Hash` field convention)
- Caller must pass the existing `isOwnerInternal`/enrollment check (only the
  patient's own already-enrolled MSP identity may bind a DID to their
  record) — reuses the existing ownership pattern, no new authz primitive.
- Writes through the existing `writeAudit` helper with new constants
  `AuditDIDBind` / `AuditDIDRotate`, following the exact pattern of
  `AuditCreate`, `AuditUpdateFlags`, etc.

**Documented simplification:** registration does not itself verify that the
`did` string's internal base58/multicodec encoding matches `publicKeyB64`
(that would require a base58 decoder on the Go side, at additive cost for a
check that has no bearing on runtime security — verification only ever
reads `publicKeyB64` directly). Ownership of the *patient record* is what's
protected, by the same MSP-based owner/guardian gate as every other
patient_id write. Worth flagging explicitly in the write-up as a scoped
limitation, not an oversight.

## 3. Signed envelope ("VC") for consent creation

Not W3C VC-JWT or VC-JSON-LD — a minimal, hand-rolled envelope. JSON is the
transport format, but the **signature covers a canonical newline-joined
string**, not the JSON serialization itself (JSON key-order/whitespace is
not guaranteed stable across languages; a fixed-order string is).

### Envelope (what gets passed as a single chaincode string argument)

```json
{
  "did": "did:key:z6Mk...",
  "consentID": "ssi2_consent_...",
  "patientID": "patient_alice",
  "requesterID": "researcher_uni1",
  "purposes": ["cardio_research"],
  "dataCategories": ["labs"],
  "lawfulBasis": "consent",
  "policyDocHash": "sha256:...",
  "notBefore": 1782960000,
  "expiryAt": 1782963600,
  "issuedAt": 1782960000,
  "signature": "base64-64-bytes"
}
```

### Canonical signing string (exact field order, `\n`-joined, UTF-8 bytes)

```
did
consentID
patientID
requesterID
purposes[0],purposes[1],...        (comma-joined, in array order — see constraint below)
dataCategories[0],dataCategories[1],...
lawfulBasis
policyDocHash
notBefore                          (decimal string, e.g. strconv.FormatInt / str(int))
expiryAt
issuedAt
```

`signature = base64(Ed25519_Sign(privateKey, UTF8(canonical_string)))` —
signs the raw string bytes directly; Ed25519/EdDSA already hashes
internally (SHA-512), so no separate pre-hash step.

**Constraint:** individual `purposes`/`dataCategories` tokens must not
contain a comma (chaincode rejects on registration if one does — controlled
vocabulary tokens like `cardio_research`, `labs` already never do).

### Verification (`consent` chaincode)

1. `json.Unmarshal` the envelope string.
2. Cross-CC call `patient_id.GetPatientDID(patientID)` → `publicKeyB64`.
3. Rebuild the canonical string server-side from the unmarshaled fields, in
   the *exact* order above (never re-sort/dedupe first).
4. `ed25519.Verify(base64Decode(publicKeyB64), []byte(canonical), base64Decode(signature))`.
5. Reject if `expiryAt` has passed (freshness window) or `patientID` in the
   envelope doesn't match the patient record being acted on.
6. On success, treat as `actingAs = "vc_owner"` — a third outcome alongside
   the existing `"owner"` / `"guardian"` results from `verifyOwnerOrGuardian`.

## 4. Integration point (correction from the original design note)

`CreateConsent`'s existing 17-argument signature cannot gain a new
trailing `vcJSON` parameter without breaking all 50 currently-passing
scenario scripts (Fabric dispatches by exact function name + arg count).
Instead: extract `CreateConsent`'s post-ownership-check body into a shared
private helper (e.g. `createConsentInternal(ctx, ..., actingAs string)`).
`CreateConsent` becomes a thin wrapper calling the existing
`verifyOwnerOrGuardian` then the shared helper — byte-identical behavior,
zero regression risk. A new `CreateConsentWithVC(ctx, ...same core
fields..., vcJSON string) error` wraps the VC-verification step above, then
calls the *same* shared helper. One implementation, two authenticated
front doors — matches the original design intent without violating
Fabric's signature-stability constraint.

## 5. No new dependencies

- Go: `crypto/ed25519` (stdlib since 1.13) + `encoding/json` +
  `encoding/base64` — all already imported elsewhere in this codebase.
  No base58 decoder needed (see §2).
- Python: `cryptography` (or `pynacl`) for Ed25519 + stdlib `json`/`base64`.
  A small pure-Python base58 encoder (~20 lines) for DID construction only.

## 6. Cross-institution DID-only consent creation

Everything in §2-4 assumes the caller already knows the patient's
InternalID. The cross-institution case — "Hospital B" holds only the
patient's DID, no InternalID/ExternalID — needed one addition: a reverse
index from DID to InternalID.

`didIndexKey(ctx, did)` (`patient_id_chaincode.go`) is a Fabric composite
key, `CreateCompositeKey("did", []string{clean(did)})` — mirroring the
existing `externalIndexKey`/`ssnIndexKey` pattern exactly, not a CouchDB
rich query (no CouchDB index infrastructure exists anywhere in this
project). Uses `clean()` (trim only), never `normalize()` — `did:key`
strings are case-sensitive base58; folding case would corrupt distinct
DIDs into false collisions.

`RegisterPatientDID` maintains this index as an internal side effect
(signature unchanged): on first bind, writes `did -> internalID`; on
rotation, deletes the *old* DID's index entry before writing the new
one, so a superseded DID stops resolving (proven by SSI4's rotation
sub-test); rejects if the DID is already bound to a *different* patient.

`GetInternalIDByPatientDID(ctx, did) (string, error)` — new read
function, unrestricted (no role gate), mirroring
`GetInternalIDByExternalID` exactly.

`CreateConsentWithVCByDID(ctx, consentID, patientDID, requesterID, ...,
vcJSON) error` — new consent-chaincode function, added *alongside*
`CreateConsentWithVC` (not modifying it, per the same signature-stability
constraint as §4). Resolves `patientDID` to an `internalID` via a
cross-CC call to `GetInternalIDByPatientDID`, then calls the exact same
`verifyVC` + `createConsentInternal` used by `CreateConsentWithVC`. Zero
changes to the envelope format, canonical string, `verifyVC`, or
`wallet.py` — the patient still signs with `--patient-id` set to their
own known InternalID (they always know their own identity; it's the
*caller* of `CreateConsentWithVCByDID` who doesn't need to), and
`verifyVC`'s existing `env.PatientID != patientID` cross-check still
closes the loop using the newly-resolved `internalID`.

The submitting identity must still hold `role=patient`
(`requireOneOf(RolePatient)`, unchanged) — this addition only removes
the need for the submitter to already know the patient's
InternalID/ExternalID; it does not let a non-patient-role identity (e.g.
a researcher or hospital service account) submit on the patient's
behalf. See `scenarios/SSI Integration evaluation/ssi_4_cross_institution_did_consent/`
for the full witness, including the negative controls (unregistered DID,
superseded-DID-after-rotation).

## 7. Consent DID (identity/consent separation)

Every consent §2-6 creates is signed by the *same* DID as every other
consent that patient authors. An observer with legitimate query access
to consent records can correlate all of a patient's DID-signed consents
together purely from DID reuse, without ever learning who the patient
actually is — the standard linkability risk pairwise-pseudonymous DIDs
address in the SSI literature. This section adds a second, independent
DID — a **Consent DID** — used only for consent-authoring, so that
activity is no longer linkable to whatever the patient's original
**Identity DID** (§1-2) might be used for elsewhere. This is a bounded
version of the pairwise principle: one extra DID, not a distinct DID
per consent (full pairwise unlinkability between a patient's *own*
consents is future work, not attempted here).

**Zero changes** to `did:key` construction (§1, reused verbatim),
`vcEnvelope`, `vcCanonicalString`, `verifyVC`, `CreateConsentWithVC`,
`CreateConsentWithVCByDID`, or `wallet.py`'s `sign-consent` command.
Everything below is additive, following the exact pattern §6 already
established for the Identity DID's own reverse-index/resolution
machinery.

**Registration** — `RegisterPatientConsentDID(ctx, internalID, did,
publicKeyB64, evidenceHash) error` (`patient_id_chaincode.go`): same
owner-only gate, same `did:key:z` prefix + 32-byte-pubkey validation,
same rotation/index-cleanup logic as `RegisterPatientDID`, writing to a
separate `PatientConsentDID`/`PatientConsentDIDPublicKey` field pair.
One rule beyond pure mirroring: rejects `did == PatientDID` — reusing
the Identity DID's own string as the Consent DID would silently defeat
the point of the split.

**Indexing** — `consentDidIndexKey(ctx, did)` is
`CreateCompositeKey("consentDid", []string{clean(did)})` — a
*different* composite-key object type from `didIndexKey`'s `"did"`.
Fabric composite keys embed the object type directly in the physical
key, so the two namespaces can never collide, even for the pathological
case of registering the identical `did:key` string as both an Identity
DID and a Consent DID on two different patients (rejected anyway by the
rule above, for the *same* patient).

**Reading** — `GetPatientConsentDID(ctx, internalID)` and
`GetInternalIDByPatientConsentDID(ctx, did)` mirror `GetPatientDID` /
`GetInternalIDByPatientDID` exactly (unrestricted reads, same
rationale).

**Consent creation** — `CreateConsentWithVCByConsentDID(ctx, consentID,
patientConsentDID, requesterID, ..., vcJSON) error`
(`consent_chaincode.go`) mirrors `CreateConsentWithVCByDID`: resolves
the Consent DID to an `internalID` via `GetInternalIDByPatientConsentDID`,
then calls `verifyVCConsentDID` (a parallel `verifyVC` that checks
against the patient's registered *Consent* DID/public key, via
`GetPatientConsentDID` instead of `GetPatientDID`) + the same shared
`createConsentInternal`. `CreateConsentWithVCByDID` remains available,
unchanged, for callers still authenticating with the Identity DID.

**Wallet** — `wallet.py generate <name> --kind {identity,consent}`
(default `identity`, so every existing invocation is unaffected) labels
which role a keypair plays; `sign-consent` needs no changes since it
already just signs with whichever wallet name it's given:

```
python3 wallet.py generate patient_carol           --kind identity --force
python3 wallet.py generate patient_carol_consent   --kind consent  --force
python3 wallet.py sign-consent patient_carol_consent --consent-id ... --patient-id patient_carol ...
```

**Enforceability is unaffected** — resolving the Consent DID to the
real `internalID` happens *before* `validatePatient`/`validateRequester`
run, so every existing role/health-state/status check applies
identically regardless of which DID authenticated the call.
Disaggregation targets what an external observer can correlate, not
the system's own ability to enforce policy — MSP-based ownership
(`isOwnerInternal`) still governs revocation, guardian actions, and
emergency overrides, exactly as before; neither DID ever overrides it.

See `scenarios/SSI Integration evaluation/ssi_5_consent_did_separation/`
for the full witness, including both negative controls: signing with
the wrong DID for the target registry, and submitting a Consent DID
through the Identity-DID resolution path (rejected by namespace
isolation, not just a key mismatch).

## 8. Patient self-action VC envelopes (20 WithVC functions, 3 chaincodes)

`test_chaincodes/chaincodes_supports_full_SSI_DID/` (a separate working
copy — see that folder's own notes; never the live, deployed
`consent`/`patient_id`/`emergency_governance`) extends VC verification
from consent *creation* (§3-7) to every function where the **patient
acts on their own record directly** — approving/revoking/updating their
own consents, pausing/revoking their own trust profiles and consent
templates, updating their own record hashes, deactivating their own
account, registering their own emergency-governance contact. Scope is
**patient-only, confirmed**: no delegate DID, no guardian DID — a
delegate/guardian's MSP signature already proves "this specific,
already-appointed party acted" as directly as a DID signature would;
verifying someone genuinely *is* a legitimate guardian is a different,
separate problem already solved by `AppointGuardian`'s institutional
co-attestation, not by DID/VC. Every function below therefore rejects
any acting-as branch except the patient/owner's own — see each
function's own comment for the specific rejection.

All nine envelope shapes below share the same verification skeleton as
§3: JSON-transport, newline-joined canonical signing string, freshness
window (600s, `checkVCFreshness`/`patientActionVCFreshnessWindowSeconds`
depending on chaincode), Ed25519 verify against a DID's registered
public key. What differs per shape is which fields are *bound into the
signature* versus passed as plain (unsigned) chaincode arguments.

### 8.1 `patient_action` — simple toggle actions

For functions with no meaningful content beyond "this patient authorized
this specific state transition on this specific record":

```json
{
  "did": "did:key:z6Mk...",
  "patientID": "patient_alice",
  "actionType": "REVOKE_CONSENT",
  "targetID": "ssi2_consent_...",
  "issuedAt": 1782960000,
  "signature": "base64-64-bytes"
}
```

Canonical string: `did`, `patientID`, `actionType`, `targetID`,
`issuedAt` — 5 fields, `\n`-joined. `targetID` is `""` when the action
has no single target record (e.g. resetting fatigue preferences).

| Function | Chaincode | actionType | targetID |
|---|---|---|---|
| `RevokeConsentWithVC` | consent | `REVOKE_CONSENT` | consentID |
| `RevokeConsentDelegateWithVC` | consent | `REVOKE_CONSENT_DELEGATE` | consentID |
| `ResetPatientFatiguePreferencesWithVC` | consent | `RESET_FATIGUE_PREFERENCES` | `""` |
| `PauseTrustProfileWithVC` | consent | `PAUSE_TRUST_PROFILE` | profileID |
| `ResumeTrustProfileWithVC` | consent | `RESUME_TRUST_PROFILE` | profileID |
| `RevokeTrustProfileWithVC` | consent | `REVOKE_TRUST_PROFILE` | profileID |
| `PauseConsentTemplateWithVC` | consent | `PAUSE_CONSENT_TEMPLATE` | templateID |
| `ResumeConsentTemplateWithVC` | consent | `RESUME_CONSENT_TEMPLATE` | templateID |
| `RevokeConsentTemplateWithVC` | consent | `REVOKE_CONSENT_TEMPLATE` | templateID |
| `RequestPatientDeactivationWithVC` | patient_id | `REQUEST_PATIENT_DEACTIVATION` | `""` |

All ten check against the Identity DID only — no `ByConsentDID` variant
exists for any of them (unlike §8.2's `APPROVE_CONSENT_REQUEST`).

### 8.2 `patient_action_hash` — content-bearing actions, generic shape

For functions with too many content fields to bind individually. A
`contentHash` (sha256 hex) stands in for the content; the SIGNED
canonical string only ever has 6 fixed fields, but the hash itself is
computed by the signer from a function-specific field set (below):

```json
{
  "did": "did:key:z6Mk...",
  "patientID": "patient_alice",
  "actionType": "APPROVE_CONSENT_REQUEST",
  "targetID": "ssi2_consent_...",
  "contentHash": "sha256-hex",
  "issuedAt": 1782960000,
  "signature": "base64-64-bytes"
}
```

Canonical string: `did`, `patientID`, `actionType`, `targetID`,
`contentHash`, `issuedAt` — 6 fields, `\n`-joined.

| Function | actionType | targetID | Identity DID | Consent DID |
|---|---|---|---|---|
| `ApproveConsentRequestWithVC` / `ApproveConsentRequestWithVCByConsentDID` | `APPROVE_CONSENT_REQUEST` | consentID | yes | yes |
| `CreateTrustProfileWithVC` | `CREATE_TRUST_PROFILE` | profileID | yes | no |
| `CreateConsentTemplateWithVC` | `CREATE_CONSENT_TEMPLATE` | templateID | yes | no |

`APPROVE_CONSENT_REQUEST` is the only shape-8.2 (and only §8 shape at
all) with a `ByConsentDID` variant — it's the function the
`consent-approval-ssi-did-overhead` benchmark exists to measure (the
real `RequestConsentWithFatigueCheck` → `ApproveConsentRequest`
pathway, unlike `CreateConsent*` which the live application never
calls), so both DID registries are exercised the same way §6-7 already
exercise consent creation.

**Content-hash recipes** (each is a `\n`-joined string, sha256'd to hex,
placed in `contentHash`):

`APPROVE_CONSENT_REQUEST` — binds the consent's own stored terms *plus*
the decision being cast, closing the gap a plain reuse of §3's envelope
would have left open (that envelope has no `decision` field, so a
captured VC could otherwise be replayed with the opposite outcome):

```
patientID
requesterID
consentID
purposes[0],purposes[1],...
dataCategories[0],dataCategories[1],...
lawfulBasis
policyDocHash
notBefore
expiryAt
decision                            (normalized: trimmed, UPPERCASE)
reason                              (trimmed)
```

`CREATE_TRUST_PROFILE`:

```
profileName
defaultEndorsementID
defaultJurisdiction
purposes[0],purposes[1],...
dataCategories[0],dataCategories[1],...
defaultMaxDurationCap
defaultMaxTriggers
specialCategoryAllowed              ("true" / "false")
```

`CREATE_CONSENT_TEMPLATE`:

```
requesterID
endorsementID
projectHash
purposes[0],purposes[1],...
categories[0],categories[1],...
specialCategoryOptIn                ("true" / "false")
specialCategories[0],specialCategories[1],...
witnessID
maxDurationDays
maxTriggers
profileID
notifyOnTrigger                     ("true" / "false")
```

### 8.3 Bespoke envelopes (consent chaincode)

Five functions bind their own specific fields directly rather than via
`patient_action`/`patient_action_hash` — same "duplicate rather than
parameterize per action" precedent §3's own comment already establishes
for `verifyVC`/`verifyVCConsentDID`.

| Shape | Function | Canonical string fields (`\n`-joined) |
|---|---|---|
| `update_consent` | `UpdateConsentWithVC` | `did`, `patientID`, `consentID`, `decision`\*, `expiryAt`, `issuedAt` |
| `update_consent_scope` | `UpdateConsentScopeWithVC` | `did`, `patientID`, `consentID`, `purposes` (joined), `dataCategories` (joined), `issuedAt` |
| `renew_consent` | `RenewConsentWithVC` | `did`, `patientID`, `oldConsentID`, `newConsentID`, `newExpiryAt`, `purposes` (joined), `dataCategories` (joined), `issuedAt` |
| `appoint_delegate` | `AppointConsentDelegateWithVC` | `did`, `patientID`, `consentID`, `delegateID`\*, `expiresAt`, `issuedAt` |
| `set_fatigue_prefs` | `SetPatientFatiguePreferencesWithVC` | `did`, `patientID`, `prefsHash`, `issuedAt` — `prefsHash` = sha256 hex of the *exact* `prefsJSON` string submitted (same precedent as `policyDocHash` in §3, not decomposed field-by-field) |

\* See §8.5 — these two fields are normalized by the chaincode
*before* the envelope comparison, so the signer must embed the
already-normalized form.

### 8.4 Bespoke envelopes (patient_id, emergency_governance)

| Shape | Chaincode | Function | Canonical string fields |
|---|---|---|---|
| `update_patient_hashes` | patient_id | `UpdatePatientHashesWithVC` | `did`, `patientID`, `dataHash`, `ssnHash`, `issuedAt` |
| `register_emergency_governance` | emergency_governance | `RegisterEmergencyGovernanceWithVC` | `did`, `patientID`, `authorizedClinicianID`\*, `emergencyContactID`\*, `issuedAt` |

`emergency_governance` had zero prior DID/VC infrastructure; it
cross-invokes `patient_id.GetPatientDID` the same way `consent`'s own
`verifyVC` does (§3.100), rather than a local method call.

### 8.5 Field normalization — a real, found-and-fixed gap

Several WithVC functions normalize a field (via the chaincode's own
`normalize()` = trim+lowercase, `normalizeUpper()` = trim+uppercase, or
`clean()` = trim-only) *after* the caller supplies it but *before*
comparing it against the VC envelope. If the signer embeds the raw,
un-normalized form, the equality check inside `verify*VC` fails even
though the Ed25519 signature itself would have been perfectly valid —
traced directly from each function's source, not assumed:

| Shape | Field | Chaincode transform | Signer must embed |
|---|---|---|---|
| `update_consent` | `decision` | `normalizeUpper` | trimmed, UPPERCASE |
| `appoint_delegate` | `delegateID` | `normalize` | trimmed, lowercase |
| `register_emergency_governance` | `patientID` | `clean` | trimmed |
| `register_emergency_governance` | `authorizedClinicianID`, `emergencyContactID` | `normalize` | trimmed, lowercase |
| `update_patient_hashes` | `dataHash`, `ssnHash` | `clean` | trimmed |
| `patient_action_hash` | `targetID` (only for `CREATE_TRUST_PROFILE`/`CREATE_CONSENT_TEMPLATE`, since `CreateTrustProfileWithVC`/`CreateConsentTemplateWithVC` `clean()` their `profileID`/`templateID`) | `clean` | trimmed |

Not every echoed field gets normalized — `purposes`/`dataCategories`
arrays never do, for example — so this is deliberately a narrow,
per-field list traced from the actual Go source, not a blanket
trim-everything rule. Both `wallet.py` (`FIELD_NORMALIZERS`) and
`ssiSigning.js` (`FIELD_NORMALIZERS`) apply this table identically
before building the envelope.

### 8.6 Signing tools

`wallet.py sign-envelope <wallet> --shape <shape> --fields '<json>' [--out file]`
— one generic command for all 9 shapes above (§3's `sign-consent`
remains its own separate command, unchanged). `--fields` is a JSON
object of the shape's required fields (see `SHAPES` in `wallet.py`);
`did`/`issuedAt`/`signature` are filled in automatically. For
`patient_action_hash`, `--fields` additionally nests a `content` object
holding that `actionType`'s content-hash recipe inputs (§8.2).

```
python3 wallet.py sign-envelope patient_alice --shape patient_action \
  --fields '{"patientID":"patient_alice","actionType":"REVOKE_CONSENT","targetID":"ssi2_consent_..."}'

python3 wallet.py sign-envelope patient_alice --shape patient_action_hash \
  --fields '{"patientID":"patient_alice","actionType":"APPROVE_CONSENT_REQUEST","targetID":"ssi2_consent_...",
             "content":{"patientID":"patient_alice","requesterID":"researcher_uni1","consentID":"ssi2_consent_...",
                        "purposes":["cardio_research"],"dataCategories":["labs"],"lawfulBasis":"consent",
                        "policyDocHash":"sha256:...","notBefore":1782960000,"expiryAt":1782963600,
                        "decision":"allow","reason":"looks fine"}}'
```

`ssiSigning.js` — a new canonical copy lives at
`end-to-end/ssi_wallet/ssiSigning.js` (alongside `wallet.py`, not under
any single benchmark scenario's `workloads/`, since no scenario for
these 20 functions exists yet — see the framework's own benchmark
notes). Exports `signEnvelope(wallet, shape, fields)`, mirroring
`sign-envelope` field-for-field, plus the pre-existing
`loadWallet`/`canonicalString`/`signConsentEnvelope` for §3's shape
unchanged. The five frozen per-scenario copies of the old
`ssiSigning.js` (tied to already-completed `CreateConsent*` benchmark
runs) are untouched — a new benchmark workload folder for these 20
functions should copy this new canonical file in, not one of those.

Both `wallet.py` and `ssiSigning.js` were cross-verified byte-for-byte
against the actual Go canonical-string/content-hash functions (not just
against each other) before being treated as correct.
