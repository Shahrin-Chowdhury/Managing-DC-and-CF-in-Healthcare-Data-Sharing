'use strict';

// Reference: end-to-end/ssi_wallet/DID_VC_FORMAT.md (the shared contract
// between the Python wallet and the consent chaincode's verifyVC /
// verifyVCConsentDID) and end-to-end/ssi_wallet/wallet.py (the Python
// reference implementation). This is the same signing logic, replicated
// in Node so a fresh signed envelope can be produced per transaction at
// benchmark load without shelling out to wallet.py. Identical to
// ../ssi-did-overhead/workloads/ssiSigning.js — generic with respect to
// which DID type (Identity or Consent) the loaded wallet represents.

const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

// Fixed ASN.1/DER prefix for a PKCS8-wrapped Ed25519 private key (version=0,
// AlgorithmIdentifier=OID 1.3.101.112, then a 32-byte OCTET STRING wrapping
// the raw seed). This prefix never varies — only the trailing 32 seed bytes
// differ per key — so a raw 32-byte seed can be loaded into a Node KeyObject
// by simple concatenation, with no external crypto dependency.
const ED25519_PKCS8_DER_PREFIX_HEX = '302e020100300506032b657004220420';

// Wallet JSON files live in end-to-end/ssi_wallet/keys/, three levels up
// from this file (workloads/ -> two-ssi-did-overhead/ -> updated_calliper_benchmarks/
// -> Hyperledger-Fabric/), then down into end-to-end/ssi_wallet/keys/.
const WALLET_KEYS_DIR = path.join(__dirname, '..', '..', '..', 'end-to-end', 'ssi_wallet', 'keys');

function loadWallet(walletName) {
    const walletPath = path.join(WALLET_KEYS_DIR, `${walletName}.json`);
    const wallet = JSON.parse(fs.readFileSync(walletPath, 'utf8'));
    const seed = Buffer.from(wallet.privateKeyB64, 'base64');
    const der = Buffer.concat([Buffer.from(ED25519_PKCS8_DER_PREFIX_HEX, 'hex'), seed]);
    wallet.privateKeyObject = crypto.createPrivateKey({ key: der, format: 'der', type: 'pkcs8' });
    return wallet;
}

// Exact field order per DID_VC_FORMAT.md section 3 — must match the
// chaincode's server-side reconstruction byte-for-byte.
function canonicalString(envelope) {
    return [
        envelope.did,
        envelope.consentID,
        envelope.patientID,
        envelope.requesterID,
        envelope.purposes.join(','),
        envelope.dataCategories.join(','),
        envelope.lawfulBasis,
        envelope.policyDocHash,
        String(envelope.notBefore),
        String(envelope.expiryAt),
        String(envelope.issuedAt)
    ].join('\n');
}

// fields.patientID is always the patient's own internal ID (e.g.
// "patient_alice"), even when building the envelope for
// CreateConsentWithVCByDID / CreateConsentWithVCByConsentDID —
// DID_VC_FORMAT.md sections 6-7 are explicit that only the chaincode
// *argument* carries the DID; the envelope's own patientID field is
// unchanged, since verifyVC's/verifyVCConsentDID's env.PatientID !=
// patientID check runs against the internalID the chaincode just
// resolved from the DID.
function signConsentEnvelope(wallet, fields) {
    const envelope = {
        did: wallet.did,
        consentID: fields.consentID,
        patientID: fields.patientID,
        requesterID: fields.requesterID,
        purposes: fields.purposes,
        dataCategories: fields.dataCategories,
        lawfulBasis: fields.lawfulBasis,
        policyDocHash: fields.policyDocHash,
        notBefore: fields.notBefore,
        expiryAt: fields.expiryAt,
        issuedAt: Math.floor(Date.now() / 1000)
    };
    const canonical = canonicalString(envelope);
    const signature = crypto.sign(null, Buffer.from(canonical, 'utf8'), wallet.privateKeyObject);
    envelope.signature = signature.toString('base64');
    return envelope;
}

module.exports = { loadWallet, signConsentEnvelope };
