#!/usr/bin/env python3
"""SSI demo wallet: Ed25519 key generation, did:key derivation, and
consent-envelope signing. Format is defined in DID_VC_FORMAT.md — this
script is the reference implementation of the wallet side of that spec.

Also generates and holds "document" kind keypairs (X25519, not Ed25519)
for clinical-document DEK unwrapping (Phase 4) — a third, purpose-specific
key following the exact identity/consent separation DID_VC_FORMAT.md
section 7 already establishes: don't reuse one key for unrelated
purposes, both for cryptographic hygiene (Ed25519 is a signing key,
X25519 is an ECDH key exchange key — not interchangeable) and to avoid
correlating a stakeholder's document access with their other on-chain
activity. Never touches the BFF — same self-custody boundary as every
other key this wallet holds.
"""
import argparse
import base64
import hashlib
import json
import sys
import time
from pathlib import Path

from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
from cryptography.exceptions import InvalidTag
from cryptography.hazmat.primitives.asymmetric.x25519 import X25519PrivateKey, X25519PublicKey
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from cryptography.hazmat.primitives.kdf.hkdf import HKDF
from cryptography.hazmat.primitives import hashes, serialization

KEYS_DIR = Path(__file__).parent / "keys"
# Must match src/documents/crypto.ts's WRAP_INFO exactly — HKDF's info
# parameter is context-binding, not secret, but both sides deriving the
# same key from the same ECDH secret requires byte-identical input.
DOCUMENT_WRAP_INFO = b"healthchain-document-dek-wrap-v1"

_B58_ALPHABET = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"


def b58encode(data: bytes) -> str:
    n = int.from_bytes(data, "big")
    out = ""
    while n > 0:
        n, rem = divmod(n, 58)
        out = _B58_ALPHABET[rem] + out
    n_leading_zeros = len(data) - len(data.lstrip(b"\x00"))
    return "1" * n_leading_zeros + out


def did_key_from_pubkey(pubkey_bytes: bytes) -> str:
    multicodec_prefix = bytes([0xED, 0x01])  # ed25519-pub, varint-encoded
    return "did:key:z" + b58encode(multicodec_prefix + pubkey_bytes)


def wallet_path(name: str) -> Path:
    return KEYS_DIR / f"{name}.json"


def _load_wallet(name: str) -> dict:
    path = wallet_path(name)
    if not path.exists():
        print(f"error: no wallet named '{name}' (run: wallet.py generate {name})", file=sys.stderr)
        sys.exit(1)
    return json.loads(path.read_text())


def cmd_generate(args):
    KEYS_DIR.mkdir(parents=True, exist_ok=True)
    path = wallet_path(args.name)
    if path.exists() and not args.force:
        print(f"error: wallet '{args.name}' already exists at {path} (use --force to overwrite)", file=sys.stderr)
        sys.exit(1)

    if args.kind == "document":
        # X25519 (ECDH key exchange), not Ed25519 (signing) — the right
        # tool for wrapping/unwrapping a document DEK. No did:key: this
        # key is never used to sign or self-identify on-chain, only to
        # unwrap a document key someone else wrapped for it — a did:key
        # string has no role to play here.
        private_key = X25519PrivateKey.generate()
        public_key = private_key.public_key()
        priv_bytes = private_key.private_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PrivateFormat.Raw,
            encryption_algorithm=serialization.NoEncryption(),
        )
        pub_bytes = public_key.public_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PublicFormat.Raw,
        )
        wallet = {
            "name": args.name,
            "kind": args.kind,
            "did": None,
            "publicKeyB64": base64.b64encode(pub_bytes).decode(),
            "privateKeyB64": base64.b64encode(priv_bytes).decode(),
            "createdAt": int(time.time()),
        }
    else:
        private_key = Ed25519PrivateKey.generate()
        public_key = private_key.public_key()
        priv_bytes = private_key.private_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PrivateFormat.Raw,
            encryption_algorithm=serialization.NoEncryption(),
        )
        pub_bytes = public_key.public_bytes(
            encoding=serialization.Encoding.Raw,
            format=serialization.PublicFormat.Raw,
        )
        did = did_key_from_pubkey(pub_bytes)

        wallet = {
            "name": args.name,
            "kind": args.kind,
            "did": did,
            "publicKeyB64": base64.b64encode(pub_bytes).decode(),
            "privateKeyB64": base64.b64encode(priv_bytes).decode(),
            "createdAt": int(time.time()),
        }
    path.write_text(json.dumps(wallet, indent=2))
    path.chmod(0o600)

    print(f"Generated wallet '{args.name}'")
    print(f"  Kind:       {wallet['kind']}")
    print(f"  DID:        {wallet['did']}")
    print(f"  Public key: {wallet['publicKeyB64']}")
    print(f"  Saved to:   {path}  (demo-only: raw private key on disk, mode 600)")


def cmd_show(args):
    wallet = _load_wallet(args.name)
    print(json.dumps(
        {
            "name": wallet["name"],
            "kind": wallet.get("kind", "identity"),
            "did": wallet["did"],
            "publicKeyB64": wallet["publicKeyB64"],
        },
        indent=2,
    ))


def _canonical_string(envelope: dict) -> str:
    # Exact field order — must match the chaincode's verification side
    # byte-for-byte. See DID_VC_FORMAT.md section 3.
    fields = [
        envelope["did"],
        envelope["consentID"],
        envelope["patientID"],
        envelope["requesterID"],
        ",".join(envelope["purposes"]),
        ",".join(envelope["dataCategories"]),
        envelope["lawfulBasis"],
        envelope["policyDocHash"],
        str(envelope["notBefore"]),
        str(envelope["expiryAt"]),
        str(envelope["issuedAt"]),
    ]
    return "\n".join(fields)


def cmd_sign_consent(args):
    wallet = _load_wallet(args.wallet)
    private_key = Ed25519PrivateKey.from_private_bytes(base64.b64decode(wallet["privateKeyB64"]))

    purposes = [p.strip() for p in args.purposes.split(",") if p.strip()]
    data_categories = [c.strip() for c in args.data_categories.split(",") if c.strip()]
    for tok in purposes + data_categories:
        if "," in tok:
            print(f"error: token '{tok}' contains a comma, not allowed (see DID_VC_FORMAT.md)", file=sys.stderr)
            sys.exit(1)

    envelope = {
        "did": wallet["did"],
        "consentID": args.consent_id,
        "patientID": args.patient_id,
        "requesterID": args.requester_id,
        "purposes": purposes,
        "dataCategories": data_categories,
        "lawfulBasis": args.lawful_basis,
        "policyDocHash": args.policy_doc_hash,
        "notBefore": args.not_before,
        "expiryAt": args.expiry_at,
        "issuedAt": int(time.time()),
    }

    canonical = _canonical_string(envelope)
    signature = private_key.sign(canonical.encode("utf-8"))
    envelope["signature"] = base64.b64encode(signature).decode()

    output = json.dumps(envelope)
    if args.out:
        Path(args.out).write_text(output)
        print(f"Wrote signed envelope to {args.out}", file=sys.stderr)
    print(output)


# ---- Envelope shapes added for the 19 patient-self-action WithVC
# functions (consent/patient_id/emergency_governance chaincodes). Each
# canonical-string function MUST match its chaincode counterpart
# field-for-field, in the same order — see DID_VC_FORMAT.md section 8.

def _canonical_string_patient_action(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["actionType"], e["targetID"], str(e["issuedAt"])])


def _canonical_string_patient_action_hash(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["actionType"], e["targetID"], e["contentHash"], str(e["issuedAt"])])


def _canonical_string_update_consent(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["consentID"], e["decision"], str(e["expiryAt"]), str(e["issuedAt"])])


def _canonical_string_update_consent_scope(e: dict) -> str:
    return "\n".join([
        e["did"], e["patientID"], e["consentID"],
        ",".join(e["purposes"]), ",".join(e["dataCategories"]),
        str(e["issuedAt"]),
    ])


def _canonical_string_renew_consent(e: dict) -> str:
    return "\n".join([
        e["did"], e["patientID"], e["oldConsentID"], e["newConsentID"], str(e["newExpiryAt"]),
        ",".join(e["purposes"]), ",".join(e["dataCategories"]),
        str(e["issuedAt"]),
    ])


def _canonical_string_appoint_delegate(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["consentID"], e["delegateID"], str(e["expiresAt"]), str(e["issuedAt"])])


def _canonical_string_set_fatigue_prefs(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["prefsHash"], str(e["issuedAt"])])


def _canonical_string_update_patient_hashes(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["dataHash"], e["ssnHash"], str(e["issuedAt"])])


def _canonical_string_register_emergency_governance(e: dict) -> str:
    return "\n".join([e["did"], e["patientID"], e["authorizedClinicianID"], e["emergencyContactID"], str(e["issuedAt"])])


# Content-hash recipes for the patient_action_hash shape — each mirrors one
# chaincode's own <actionType>ContentString() function byte-for-byte. Keyed
# by the actionType string the chaincode expects.
def _content_string_approve_consent_request(f: dict) -> str:
    return "\n".join([
        f["patientID"], f["requesterID"], f["consentID"],
        ",".join(f["purposes"]), ",".join(f["dataCategories"]),
        f["lawfulBasis"], f["policyDocHash"],
        str(f["notBefore"]), str(f["expiryAt"]),
        f["decision"].strip().upper(), f["reason"].strip(),
    ])


def _content_string_create_trust_profile(f: dict) -> str:
    return "\n".join([
        f["profileName"], f["defaultEndorsementID"], f["defaultJurisdiction"],
        ",".join(f["purposes"]), ",".join(f["dataCategories"]),
        str(f["defaultMaxDurationCap"]), str(f["defaultMaxTriggers"]),
        "true" if f["specialCategoryAllowed"] else "false",
    ])


def _content_string_create_consent_template(f: dict) -> str:
    return "\n".join([
        f["requesterID"], f["endorsementID"], f["projectHash"],
        ",".join(f["purposes"]), ",".join(f["categories"]),
        "true" if f["specialCategoryOptIn"] else "false",
        ",".join(f["specialCategories"]), f["witnessID"],
        str(f["maxDurationDays"]), str(f["maxTriggers"]), f["profileID"],
        "true" if f["notifyOnTrigger"] else "false",
    ])


CONTENT_HASH_RECIPES = {
    "APPROVE_CONSENT_REQUEST": _content_string_approve_consent_request,
    "CREATE_TRUST_PROFILE": _content_string_create_trust_profile,
    "CREATE_CONSENT_TEMPLATE": _content_string_create_consent_template,
}

# shape name -> (required --fields keys, canonical-string function). Fields
# not listed here (did, issuedAt, signature) are always filled in by
# cmd_sign_envelope itself.
SHAPES = {
    "patient_action": (["patientID", "actionType", "targetID"], _canonical_string_patient_action),
    "patient_action_hash": (["patientID", "actionType", "targetID", "content"], _canonical_string_patient_action_hash),
    "update_consent": (["patientID", "consentID", "decision", "expiryAt"], _canonical_string_update_consent),
    "update_consent_scope": (["patientID", "consentID", "purposes", "dataCategories"], _canonical_string_update_consent_scope),
    "renew_consent": (["patientID", "oldConsentID", "newConsentID", "newExpiryAt", "purposes", "dataCategories"], _canonical_string_renew_consent),
    "appoint_delegate": (["patientID", "consentID", "delegateID", "expiresAt"], _canonical_string_appoint_delegate),
    "set_fatigue_prefs": (["patientID", "prefsJSON"], _canonical_string_set_fatigue_prefs),
    "update_patient_hashes": (["patientID", "dataHash", "ssnHash"], _canonical_string_update_patient_hashes),
    "register_emergency_governance": (["patientID", "authorizedClinicianID", "emergencyContactID"], _canonical_string_register_emergency_governance),
}

# Several WithVC functions normalize a field (via the chaincode's own
# normalize()/normalizeUpper()/clean()) AFTER the caller supplies it but
# BEFORE comparing it against the VC envelope — so the envelope must carry
# the already-normalized form, or the equality check inside verify*VC
# fails even though the signature itself would have been valid. Traced
# directly from each WithVC function's source, field by field — not every
# echoed field gets normalized (e.g. purposes/dataCategories arrays never
# do), so this list is deliberately narrow rather than blanket-applied.
FIELD_NORMALIZERS = {
    "update_consent": {"decision": lambda s: s.strip().upper()},          # UpdateConsentWithVC: decision = normalizeUpper(decision)
    "appoint_delegate": {"delegateID": lambda s: s.strip().lower()},      # AppointConsentDelegateWithVC: delegateID = normalize(delegateID)
    "register_emergency_governance": {                                   # RegisterEmergencyGovernanceWithVC:
        "patientID": lambda s: s.strip(),                                 #   patientID = clean(patientID)
        "authorizedClinicianID": lambda s: s.strip().lower(),             #   authorizedClinicianID = normalize(...)
        "emergencyContactID": lambda s: s.strip().lower(),                #   emergencyContactID = normalize(...)
    },
    "update_patient_hashes": {                                           # UpdatePatientHashesWithVC:
        "dataHash": lambda s: s.strip(),                                  #   dataHash = clean(dataHash)
        "ssnHash": lambda s: s.strip(),                                   #   ssnHash = clean(ssnHash)
    },
    "patient_action_hash": {"targetID": lambda s: s.strip()},             # CreateTrustProfileWithVC/CreateConsentTemplateWithVC: profileID/templateID = clean(...)
}


def cmd_sign_envelope(args):
    wallet = _load_wallet(args.wallet)
    private_key = Ed25519PrivateKey.from_private_bytes(base64.b64decode(wallet["privateKeyB64"]))

    fields = json.loads(args.fields)
    for key, normalize_fn in FIELD_NORMALIZERS.get(args.shape, {}).items():
        if key in fields:
            fields[key] = normalize_fn(fields[key])

    required, canonical_fn = SHAPES[args.shape]
    for key in required:
        if key not in fields:
            print(f"error: shape '{args.shape}' requires field '{key}' in --fields JSON", file=sys.stderr)
            sys.exit(1)

    envelope = {"did": wallet["did"]}
    if args.shape == "patient_action_hash":
        action_type = fields["actionType"]
        if action_type not in CONTENT_HASH_RECIPES:
            print(
                f"error: no content-hash recipe for actionType '{action_type}' "
                f"(choices: {', '.join(CONTENT_HASH_RECIPES)})",
                file=sys.stderr,
            )
            sys.exit(1)
        content_hash = hashlib.sha256(CONTENT_HASH_RECIPES[action_type](fields["content"]).encode("utf-8")).hexdigest()
        envelope.update(patientID=fields["patientID"], actionType=action_type, targetID=fields["targetID"], contentHash=content_hash)
    elif args.shape == "set_fatigue_prefs":
        prefs_hash = hashlib.sha256(fields["prefsJSON"].encode("utf-8")).hexdigest()
        envelope.update(patientID=fields["patientID"], prefsHash=prefs_hash)
    else:
        envelope.update({k: fields[k] for k in required})

    envelope["issuedAt"] = int(time.time())
    canonical = canonical_fn(envelope)
    signature = private_key.sign(canonical.encode("utf-8"))
    envelope["signature"] = base64.b64encode(signature).decode()

    output = json.dumps(envelope)
    if args.out:
        Path(args.out).write_text(output)
        print(f"Wrote signed envelope to {args.out}", file=sys.stderr)
    print(output)


def cmd_unwrap_document(args):
    """Unwraps a per-recipient wrapped DEK, then decrypts a document
    ciphertext blob with it. Both inputs are local files — this tool
    only does crypto, never network I/O (fetch the ciphertext blob from
    IPFS and the wrapped-key JSON from wherever the BFF exposes it, as a
    separate step, same as sign-consent never submits its own output).

    Wire format (must match src/documents/crypto.ts byte-for-byte):
      wrapped-key JSON: {ephemeralPublicKeyB64, ivB64, wrappedKeyB64}
        wrappedKeyB64 decodes to AES-256-GCM(dek) with the 16-byte tag
        appended (the AESGCM.encrypt() convention this library already
        uses natively — Node's crypto keeps ciphertext/tag separate and
        concatenates them to match this before writing wrappedKeyB64).
      ciphertext blob (raw bytes, not JSON): ivB64-equivalent 12 raw
        bytes, then AES-256-GCM(document)+tag appended — self-contained,
        no separate metadata needed to decrypt it once you have the DEK.
    """
    wallet = _load_wallet(args.wallet)
    if wallet.get("kind") != "document":
        print(f"error: wallet '{args.wallet}' is kind={wallet.get('kind')!r}, not 'document'", file=sys.stderr)
        sys.exit(1)
    private_key = X25519PrivateKey.from_private_bytes(base64.b64decode(wallet["privateKeyB64"]))

    wrapped = json.loads(Path(args.wrapped_key).read_text())
    if wrapped["algorithm"] != "x25519-hkdf-sha256-aes256gcm-v1":
        print(f"error: unsupported algorithm {wrapped['algorithm']!r}", file=sys.stderr)
        sys.exit(1)

    ephemeral_public_key = X25519PublicKey.from_public_bytes(base64.b64decode(wrapped["ephemeralPublicKeyB64"]))
    shared_secret = private_key.exchange(ephemeral_public_key)
    wrap_key = HKDF(algorithm=hashes.SHA256(), length=32, salt=None, info=DOCUMENT_WRAP_INFO).derive(shared_secret)

    wrap_iv = base64.b64decode(wrapped["ivB64"])
    try:
        dek = AESGCM(wrap_key).decrypt(wrap_iv, base64.b64decode(wrapped["wrappedKeyB64"]), None)
    except InvalidTag:
        print(
            f"error: wallet '{args.wallet}' could not unwrap this key — it wasn't wrapped for this "
            "wallet's public key (wrong wallet, or the wrapped-key file belongs to a different document)",
            file=sys.stderr,
        )
        sys.exit(1)

    envelope = Path(args.ciphertext).read_bytes()
    doc_iv, doc_ciphertext = envelope[:12], envelope[12:]
    plaintext = AESGCM(dek).decrypt(doc_iv, doc_ciphertext, None)

    Path(args.out).write_bytes(plaintext)
    print(f"Decrypted {len(plaintext)} bytes to {args.out}", file=sys.stderr)


def main():
    parser = argparse.ArgumentParser(description="SSI demo wallet: did:key generation and consent-envelope signing.")
    sub = parser.add_subparsers(dest="command", required=True)

    p_gen = sub.add_parser("generate", help="Generate a new Ed25519 keypair and did:key")
    p_gen.add_argument("name", help="Wallet name (e.g. patient_alice)")
    p_gen.add_argument("--force", action="store_true", help="Overwrite an existing wallet")
    p_gen.add_argument(
        "--kind", choices=["identity", "consent", "document"], default="identity",
        help="Which role this keypair plays (default: identity). identity/consent "
             "are Ed25519 and generated identically — a label only, see "
             "DID_VC_FORMAT.md section 7. document is X25519 (ECDH, for wrapping "
             "clinical-document keys), a genuinely different algorithm.",
    )
    p_gen.set_defaults(func=cmd_generate)

    p_show = sub.add_parser("show", help="Show a wallet's DID and public key")
    p_show.add_argument("name")
    p_show.set_defaults(func=cmd_show)

    p_sign = sub.add_parser("sign-consent", help="Sign a consent-creation envelope")
    p_sign.add_argument("wallet", help="Wallet name to sign with")
    p_sign.add_argument("--consent-id", required=True)
    p_sign.add_argument("--patient-id", required=True)
    p_sign.add_argument("--requester-id", required=True)
    p_sign.add_argument("--purposes", required=True, help="Comma-separated")
    p_sign.add_argument("--data-categories", required=True, help="Comma-separated")
    p_sign.add_argument("--lawful-basis", required=True)
    p_sign.add_argument("--policy-doc-hash", required=True)
    p_sign.add_argument("--not-before", type=int, required=True)
    p_sign.add_argument("--expiry-at", type=int, required=True)
    p_sign.add_argument("--out", help="Optional file to also write the envelope JSON to")
    p_sign.set_defaults(func=cmd_sign_consent)

    p_env = sub.add_parser(
        "sign-envelope",
        help="Sign one of the 9 patient-action / bespoke VC envelope shapes (see DID_VC_FORMAT.md section 8)",
    )
    p_env.add_argument("wallet", help="Wallet name to sign with")
    p_env.add_argument("--shape", required=True, choices=list(SHAPES.keys()))
    p_env.add_argument("--fields", required=True, help="JSON object of shape-specific fields")
    p_env.add_argument("--out", help="Optional file to also write the envelope JSON to")
    p_env.set_defaults(func=cmd_sign_envelope)

    p_unwrap = sub.add_parser("unwrap-document", help="Unwrap a document DEK and decrypt a document ciphertext blob")
    p_unwrap.add_argument("wallet", help="Wallet name to unwrap with (must be --kind document)")
    p_unwrap.add_argument("--wrapped-key", required=True, help="Path to the wrapped-key JSON for this recipient")
    p_unwrap.add_argument("--ciphertext", required=True, help="Path to the downloaded IPFS ciphertext blob")
    p_unwrap.add_argument("--out", required=True, help="Path to write the decrypted plaintext to")
    p_unwrap.set_defaults(func=cmd_unwrap_document)

    args = parser.parse_args()
    args.func(args)


if __name__ == "__main__":
    main()
