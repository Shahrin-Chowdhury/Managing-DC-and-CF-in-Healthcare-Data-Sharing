'use strict';

const { WorkloadModuleBase } = require('@hyperledger/caliper-core');
const { buildRequest } = require('./_caliperHelpers');
// Loaded from ssi-cost-under-load, unchanged: ssiSigning.js resolves the
// wallet directory relative to its own location, so a copy one folder
// deeper would look in the wrong place.
const { loadWallet, signConsentEnvelope } = require('../../../ssi-cost-under-load/workloads/ssiSigning');

/**
 * Revocation staleness window (RSW-1, row 2.1). One round per patient, one
 * trial per round, 1 worker. The patient's Consent DID key is treated as
 * stolen.
 *
 *   1. control  the stolen key creates a consent through
 *               consent.CreateConsentWithVCByConsentDID, which must succeed
 *   2. revoke   identity_admin1 patient_id.RequestSensitiveAction(REVOKE_PATIENT),
 *               compliance_admin1 ApproveAction, lifecycle_admin1 ApproveAction.
 *               The second approval runs setStatus in the same transaction,
 *               which marks the patient REVOKED and deletes both DID index
 *               entries (patient_id_chaincode.go:3585 to 3601)
 *   3. window   from the moment the second approval is sent, both lookups
 *               (GetInternalIDByPatientDID, GetInternalIDByPatientConsentDID)
 *               are read every 50 ms on each organisation's peer: Org1 as
 *               identity_admin1, Org2 as compliance_admin1, until each
 *               returns "not found" (or 15 s pass)
 *   4. attack   the stolen key tries another consent the same way, which
 *               must be rejected
 * The trial starts 10 s after the round's first transaction slot, so that the
 * background traffic of a loaded round is already running. Every slot sends
 * one background call: a read of patient_alice's health state in an
 * unloaded round, or a standard-path data_access.RequestAccess for the
 * Tier_2/emergency-vs-standard-latency setup consent in a loaded round. The
 * round lasts txDuration seconds and cleanupWorkloadModule waits for the
 * trial to end before printing, so the trial is never cut off by the round.
 *
 * Round arguments: patient, invoker (the patient's Caliper identity),
 * consentWallet (wallet file name), background ("read" or "access").
 * Printed once per round, nothing per call:
 *   RSW_TRIAL round=<index> patient=<id> background=<read|access> key=value ...
 * Times are milliseconds from the moment the second approval was sent.
 * tools/rsw_ground_truth.py checks every transaction ID on the ledger.
 */
const REQUESTER = 'researcher_uni1';
const PURPOSES = ['rsw_benchmark'];
const CATEGORIES = ['labs'];
const LAWFUL_BASIS = 'explicit_consent';
const POLICY_HASH = 'bench_policydoc_hash_v1';
const POLL_MS = 50;
const POLL_LIMIT_MS = 15000;

const sleep = ms => new Promise(r => setTimeout(r, ms));
const committed = s => !!(s && typeof s.IsCommitted === 'function' && s.IsCommitted());
const txid = s => (s && typeof s.GetID === 'function' && s.GetID()) || '-';

class RswTrial extends WorkloadModuleBase {

    async initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext) {
        await super.initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext);
        this.args = roundArguments;
        this.roundIndex = roundIndex;
        this.wallet = loadWallet(roundArguments.consentWallet);
        this.trial = null;
        this.out = { patient: roundArguments.patient, background: roundArguments.background };
        this.bgSent = 0;
    }

    vcConsent(label) {
        const ts = Date.now();
        const consentID = `consent-rsw-${label}-${this.args.patient}-r${this.roundIndex}-${ts}`;
        const expiryAt = Math.floor(ts / 1000) + 3600;
        const envelope = signConsentEnvelope(this.wallet, {
            consentID, patientID: this.args.patient, requesterID: REQUESTER,
            purposes: PURPOSES, dataCategories: CATEGORIES, lawfulBasis: LAWFUL_BASIS,
            policyDocHash: POLICY_HASH, notBefore: 0, expiryAt
        });
        // 12 arguments, the same order as ssi-cost-under-load's VC paths.
        return {
            consentID,
            request: buildRequest('consent', 'CreateConsentWithVCByConsentDID', [
                consentID, this.wallet.did, REQUESTER,
                JSON.stringify(PURPOSES), JSON.stringify(CATEGORIES),
                LAWFUL_BASIS, '', POLICY_HASH, 'ALLOW', '0', String(expiryAt),
                JSON.stringify(envelope)
            ], this.args.invoker)
        };
    }

    async lookup(fn, value, invoker) {
        const s = await this.sutAdapter.sendRequests(buildRequest('patient_id', fn, [value], invoker, true));
        if (!committed(s)) {
            return 'not_found';
        }
        const v = String(s.result === undefined || s.result === null ? '' : s.result).trim();
        return v === this.args.patient ? 'found' : `other:${v}`;
    }

    async runTrial() {
        const o = this.out;
        const p = this.args.patient;
        const identityDID = (await this.idDid()) || '';
        o.identityDID = identityDID ? 'resolved' : 'unresolved';

        // 1. control
        const control = this.vcConsent('control');
        const cs = await this.sutAdapter.sendRequests(control.request);
        o.control_ok = committed(cs) ? 1 : 0;
        o.control_tx = txid(cs);
        o.control_consent = control.consentID;

        // 2. revoke
        const actionID = `rsw-revoke-${p}-r${this.roundIndex}-${Date.now()}`;
        o.action = actionID;
        const params = JSON.stringify({ internalID: p, reason: 'compromised consent key (RSW-1 benchmark)' });
        const rq = await this.sutAdapter.sendRequests(buildRequest('patient_id', 'RequestSensitiveAction',
            [actionID, 'REVOKE_PATIENT', params, 'consent key reported stolen (RSW-1 benchmark)'], 'identityAdmin1'));
        o.request_ok = committed(rq) ? 1 : 0;
        o.request_tx = txid(rq);
        const a1 = await this.sutAdapter.sendRequests(buildRequest('patient_id', 'ApproveAction',
            [actionID, 'APPROVE', 'first approval (RSW-1 benchmark)'], 'complianceAdmin1'));
        o.approve1_ok = committed(a1) ? 1 : 0;
        o.approve1_tx = txid(a1);

        // 3. window: polling starts as the second approval is sent.
        const t0 = Date.now();
        const watch = [
            ['id', 'GetInternalIDByPatientDID', this.idDidValue, 'identityAdmin1', 'org1'],
            ['id', 'GetInternalIDByPatientDID', this.idDidValue, 'complianceAdmin1', 'org2'],
            ['consent', 'GetInternalIDByPatientConsentDID', this.wallet.did, 'identityAdmin1', 'org1'],
            ['consent', 'GetInternalIDByPatientConsentDID', this.wallet.did, 'complianceAdmin1', 'org2'],
        ].filter(w => w[2]);
        const state = {};
        let commitAt = null;
        const polls = Promise.all(watch.map(async ([kind, fn, value, invoker, org]) => {
            const k = `${kind}_${org}`;
            state[k] = { last_found: -1, first_not_found: -1, stale_after_commit: 0, polls: 0 };
            while (Date.now() - t0 < POLL_LIMIT_MS) {
                const sent = Date.now() - t0;
                const r = await this.lookup(fn, value, invoker);
                state[k].polls += 1;
                if (r === 'found') {
                    state[k].last_found = sent;
                    if (commitAt !== null && sent > commitAt) {
                        state[k].stale_after_commit += 1;
                    }
                } else if (r === 'not_found') {
                    state[k].first_not_found = sent;
                    break;
                }
                await sleep(POLL_MS);
            }
        }));
        const a2 = await this.sutAdapter.sendRequests(buildRequest('patient_id', 'ApproveAction',
            [actionID, 'APPROVE', 'second approval, executes the revocation (RSW-1 benchmark)'], 'lifecycleAdmin1'));
        commitAt = Date.now() - t0;
        o.approve2_ok = committed(a2) ? 1 : 0;
        o.approve2_tx = txid(a2);
        o.revoke_commit_ms = commitAt;
        await polls;
        for (const [k, v] of Object.entries(state)) {
            o[`${k}_last_found_ms`] = v.last_found;
            o[`${k}_not_found_ms`] = v.first_not_found;
            o[`${k}_stale_after_commit`] = v.stale_after_commit;
            o[`${k}_polls`] = v.polls;
        }

        // 4. attack
        const attack = this.vcConsent('attack');
        const at = await this.sutAdapter.sendRequests(attack.request);
        o.attack_ms = Date.now() - t0;
        o.attack_committed = committed(at) ? 1 : 0;
        o.attack_tx = txid(at);
        o.attack_consent = attack.consentID;
    }

    // The Identity DID is read from the ledger (GetPatientDID) before the
    // revocation, so the lookup that is polled is the one actually indexed.
    async idDid() {
        const s = await this.sutAdapter.sendRequests(buildRequest('patient_id', 'GetPatientDID', [this.args.patient], 'identityAdmin1', true));
        if (!committed(s)) {
            return null;
        }
        try {
            this.idDidValue = JSON.parse(String(s.result)).patientDID;
        } catch (e) {
            this.idDidValue = null;
        }
        return this.idDidValue;
    }

    async submitTransaction() {
        if (!this.trial) {
            this.trial = (async () => { await sleep(10000); await this.runTrial(); })()
                .catch(e => { this.out.error = String(e && e.message || e).replace(/\s+/g, '_').slice(0, 200); });
        }
        this.bgSent += 1;
        if (this.args.background === 'access') {
            const requestID = `req-rsw-bg-r${this.roundIndex}-${Date.now()}-n${this.bgSent}`;
            await this.sutAdapter.sendRequests(buildRequest('data_access', 'RequestAccess',
                [requestID, REQUESTER, 'patient_alice', 'diabetes_research', 'lab_results',
                    'consent_bench_epsl_standard', '', '', ''], 'researcherUni1'));
        } else {
            await this.sutAdapter.sendRequests(buildRequest('emergency_governance', 'GetHealthState',
                ['patient_alice'], 'identityAdmin1', true));
        }
    }

    async cleanupWorkloadModule() {
        if (this.trial) {
            await this.trial;
        }
        this.out.background_sent = this.bgSent;
        const kv = Object.entries(this.out).map(([k, v]) => `${k}=${v}`).join(' ');
        console.log(`RSW_TRIAL round=${this.roundIndex} ${kv}`);
    }
}

module.exports.createWorkloadModule = () => new RswTrial();
