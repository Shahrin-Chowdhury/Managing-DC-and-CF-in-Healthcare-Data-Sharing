'use strict';

const { WorkloadModuleBase } = require('@hyperledger/caliper-core');
const { buildRequest } = require('./_caliperHelpers');

/**
 * Revocation under a concurrent access race (row 2.2).
 *
 * One trial per submitTransaction, for the pair patient_jack + researcher_uni1:
 *   1. patient_jack creates a fresh single-signatory consent
 *      (consent.CreateConsent, starts ACTIVE) and the trial waits for it to
 *      commit.
 *   2. patient_jack revokes it (consent.RevokeConsent) and researcher_uni1
 *      requests access under it (data_access.RequestAccess, consent branch),
 *      the access sent offsetMs after the revoke (negative: access first).
 * RevokeConsent reads the consent record and writes it back REVOKED
 * (consent_chaincode.go:2325). The consent branch of RequestAccess reads the
 * same record through GetConsentStatus, GetConsentPatientID and
 * GetConsentLawfulBasis, so the record is in both transactions' read sets
 * and Fabric's version check decides every race. The ledger, not Caliper,
 * is the ground truth: tools/race_ground_truth.py reads the block, position
 * and validation code of both transactions of every trial, and the decision
 * record, after the stage.
 *
 * One call per step, no retry. Caliper 0.4.2's sendRequests does not throw on
 * a failed transaction (fabric-gateway.js:503), so the returned status is
 * read. The access result is read from status.result, the property the
 * gateway connector sets (fabric-gateway.js:497).
 * Printed once per round from cleanupWorkloadModule, nothing per trial:
 *   RACE_ROUND round=<index> worker=<n> offset=<ms> trials=<n>
 *     t=<consentID>|<requestID>|<revokeTxID>|<accessTxID>|<createOK>|<revokeOK>|<accessOK>|<accessValue> ...
 */
const PATIENT = 'patient_jack';
const REQUESTER = 'researcher_uni1';
const PURPOSE = 'diabetes_research';
const CATEGORY = 'lab_results';
const LAWFUL_BASIS = 'explicit_consent';
const POLICY_HASH = 'bench_policydoc_hash_v1';

const sleep = ms => new Promise(r => setTimeout(r, ms));
const committed = s => !!(s && typeof s.IsCommitted === 'function' && s.IsCommitted());
const txid = s => (s && typeof s.GetID === 'function' && s.GetID()) || '';

class RevocationRaceTrial extends WorkloadModuleBase {

    async initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext) {
        await super.initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext);
        this.offsetMs = Number(roundArguments && roundArguments.offsetMs) || 0;
        this.txIndex = 0;
        this.roundIndex = roundIndex;
        this.trials = [];
    }

    async submitTransaction() {
        const seq = (this.txIndex += 1);
        const ts = Date.now();
        const tag = `r${this.roundIndex}-w${this.workerIndex}-${ts}-n${seq}`;
        const consentID = `consent-race-${tag}`;
        const requestID = `req-race-${tag}`;
        const trial = { consentID, requestID, revokeTx: '', accessTx: '', createOK: 0, revokeOK: 0, accessOK: 0, value: '' };
        this.trials.push(trial);

        // 18 arguments, single-signatory, the 18th empty: the caller is the
        // patient's own identity.
        const create = await this.sutAdapter.sendRequests(buildRequest('consent', 'CreateConsent', [
            consentID, PATIENT, REQUESTER,
            JSON.stringify([PURPOSE]), JSON.stringify([CATEGORY]),
            LAWFUL_BASIS, 'none', POLICY_HASH,
            'ALLOW', '0', String(Math.floor(ts / 1000) + 3600),
            '[]', '0', 'false', '', '', '', ''
        ], 'patientJack'));
        if (!committed(create)) {
            return;
        }
        trial.createOK = 1;

        const revoke = () => this.sutAdapter.sendRequests(buildRequest('consent', 'RevokeConsent',
            [consentID, 'revocation race benchmark', ''], 'patientJack'));
        const access = () => this.sutAdapter.sendRequests(buildRequest('data_access', 'RequestAccess',
            [requestID, REQUESTER, PATIENT, PURPOSE, CATEGORY, consentID, '', '', ''], 'researcherUni1'));
        const d = this.offsetMs;
        const [rs, as] = await Promise.all([
            (async () => { if (d < 0) await sleep(-d); return revoke(); })(),
            (async () => { if (d > 0) await sleep(d); return access(); })(),
        ]);
        trial.revokeTx = txid(rs);
        trial.accessTx = txid(as);
        trial.revokeOK = committed(rs) ? 1 : 0;
        trial.accessOK = committed(as) ? 1 : 0;
        const raw = as && as.result !== undefined && as.result !== null ? as.result : '';
        trial.value = String(raw).trim() || '-';
    }

    async cleanupWorkloadModule() {
        const list = this.trials.map(t =>
            `t=${t.consentID}|${t.requestID}|${t.revokeTx || '-'}|${t.accessTx || '-'}|${t.createOK}|${t.revokeOK}|${t.accessOK}|${t.value}`);
        console.log(`RACE_ROUND round=${this.roundIndex} worker=${this.workerIndex} offset=${this.offsetMs} ` +
            `trials=${this.trials.length} ${list.join(' ')}`);
    }
}

module.exports.createWorkloadModule = () => new RevocationRaceTrial();
