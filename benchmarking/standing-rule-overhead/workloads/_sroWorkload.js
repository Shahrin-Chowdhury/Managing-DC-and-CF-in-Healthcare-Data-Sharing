'use strict';

const { WorkloadModuleBase } = require('@hyperledger/caliper-core');
const { buildRequest } = require('./_caliperHelpers');

/**
 * Standing-rule overhead under load (row 2.7): the cost of the consent-fatigue
 * mitigation by outcome, against consent creation with no fatigue logic.
 *
 * The ver_13 fatigue check cannot be switched off: RequestConsent and
 * RequestConsentWithFatigueCheck both run checkConsentFatigue
 * (consent_chaincode.go:1474 and :5200). So the arms are the mitigation's
 * outcomes, each on its own pool of (patient, requester) pairs so that no
 * arm's ledger state reaches another:
 *   allow      RequestConsentWithFatigueCheck, patient_dan and patient_carol x
 *              bench_req_01..15, a fresh purpose allowbench.<n> each time, so
 *              no cooldown applies and no standing rule matches -> ALLOW
 *   blocked    the same call, patient_eve x bench_req_16..30, purpose
 *              blockedbench, already requested in setup -> BLOCKED_COOLDOWN
 *   auto       the same call, patient_bob and patient_jack (one ACTIVE standing
 *              rule each, purpose fatiguebench.*) x bench_req_31..40, a fresh
 *              purpose fatiguebench.<n> each time -> AUTO_APPROVED
 *   reference  consent.CreateConsent by patient_alice x bench_req_01..10,
 *              single-signatory, no fatigue logic
 * The fatigue path range-scans the pair's request history and writes a row
 * into it, so each worker cycles through its own share of the arm's pairs and
 * a pair is reused only after the whole share has been used once. Standing
 * rules are read per patient and the matched rule's TriggerCount is written,
 * so in the auto arm two approvals for the same patient in one block conflict.
 * All fatigue-path calls are sent as researcher_uni1; the reference arm as
 * patient_alice.
 *
 * One call per transaction, no retry. Caliper 0.4.2's sendRequests does not
 * throw on a failed transaction (fabric-gateway.js:503), so the returned
 * status is read. The tier string is read from status.result, the property
 * the gateway connector sets (fabric-gateway.js:497).
 * Printed once per worker per round from cleanupWorkloadModule:
 *   SRO_ROUND round=<index> worker=<n> arm=<arm> sent=<n> committed=<n>
 *     failed=<n> tier_<TIER>=<n> ...
 * tools/sro_outcomes_per_round.py sums the workers per round.
 */
const range = (a, b) => Array.from({ length: b - a + 1 }, (_, i) => `bench_req_${String(a + i).padStart(2, '0')}`);
const ARMS = {
    allow: { patients: ['patient_dan', 'patient_carol'], requesters: range(1, 15), purpose: n => `allowbench.${n}` },
    blocked: { patients: ['patient_eve'], requesters: range(16, 30), purpose: () => 'blockedbench' },
    auto: { patients: ['patient_bob', 'patient_jack'], requesters: range(31, 40), purpose: n => `fatiguebench.${n}` },
    reference: { patients: ['patient_alice'], requesters: range(1, 10), purpose: () => 'refbench' },
};
const CATEGORIES = ['labs'];
const LAWFUL_BASIS = 'explicit_consent';
const POLICY_HASH = 'bench_policydoc_hash_v1';

class SroWorkload extends WorkloadModuleBase {

    constructor(arm) {
        super();
        this.arm = arm;
        this.def = ARMS[arm];
    }

    async initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext) {
        await super.initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext);
        const all = [];
        for (const p of this.def.patients) {
            for (const r of this.def.requesters) {
                all.push([p, r]);
            }
        }
        // Interleave patients so consecutive calls of one worker alternate
        // between patients, then give each worker its own share.
        all.sort((x, y) => x[1].localeCompare(y[1]) || x[0].localeCompare(y[0]));
        this.pairs = all.filter((_, i) => i % totalWorkers === workerIndex);
        this.txIndex = 0;
        this.roundIndex = roundIndex;
        this.committed = 0;
        this.failed = 0;
        this.tiers = {};
    }

    async submitTransaction() {
        const seq = (this.txIndex += 1);
        const [patient, requester] = this.pairs[(seq - 1) % this.pairs.length];
        const tag = `r${this.roundIndex}w${this.workerIndex}n${seq}t${Date.now()}`;
        const consentID = `consent-sro-${this.arm}-${patient}-${requester}-${tag}`;
        const purposes = JSON.stringify([this.def.purpose(tag)]);
        const expiryAt = String(Math.floor(Date.now() / 1000) + 30 * 86400);

        let request;
        if (this.arm === 'reference') {
            // 18 arguments, single-signatory, the 18th empty: the caller is
            // the patient's own identity.
            request = buildRequest('consent', 'CreateConsent', [
                consentID, patient, requester, purposes, JSON.stringify(CATEGORIES),
                LAWFUL_BASIS, 'none', POLICY_HASH, 'ALLOW', '0', expiryAt,
                '[]', '0', 'false', '', '', '', ''
            ], 'patientAlice');
        } else {
            // 11 arguments: consentID, patientID, requesterID, purposes,
            // dataCategories, lawfulBasis, specialCategory, policyDocHash,
            // projectHash, notBefore, expiryAt.
            request = buildRequest('consent', 'RequestConsentWithFatigueCheck', [
                consentID, patient, requester, purposes, JSON.stringify(CATEGORIES),
                LAWFUL_BASIS, 'none', POLICY_HASH, '', '0', expiryAt
            ], 'researcherUni1');
        }

        const status = await this.sutAdapter.sendRequests(request);
        if (status && typeof status.IsCommitted === 'function' && status.IsCommitted()) {
            this.committed += 1;
            let tier = 'CREATED';
            if (this.arm !== 'reference') {
                const raw = status.result !== undefined && status.result !== null ? status.result : status.GetResult();
                tier = String(raw === undefined || raw === null ? '' : raw).trim().replace(/^"|"$/g, '') || 'UNKNOWN';
            }
            this.tiers[tier] = (this.tiers[tier] || 0) + 1;
        } else {
            this.failed += 1;
        }
    }

    async cleanupWorkloadModule() {
        const tiers = Object.entries(this.tiers).map(([k, v]) => `tier_${k}=${v}`).join(' ');
        console.log(`SRO_ROUND round=${this.roundIndex} worker=${this.workerIndex} arm=${this.arm} ` +
            `sent=${this.txIndex} committed=${this.committed} failed=${this.failed} ${tiers}`);
    }
}

module.exports = { SroWorkload };
