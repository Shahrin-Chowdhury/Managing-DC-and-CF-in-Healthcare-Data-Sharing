'use strict';

const { WorkloadModuleBase } = require('@hyperledger/caliper-core');
const { buildRequest } = require('./_caliperHelpers');

/**
 * Concurrent critical access across two unrelated patients (CMCAC-1).
 *
 * Two workers, each bound by its index to one (patient, clinician, org)
 * pair that shares nothing with the other:
 *   worker 0  patient_crita_twoscenario  dr_jones (drJones, Org1)
 *   worker 1  patient_critb_twoscenario  dr_patel (drPatel, Org2)
 * Both patients are CRITICAL (setup/setup_cmcac.sh), so every call takes
 * data_access.RequestAccess's break-glass branch: CanInitiateEmergency on
 * the caller, then NotifyCriticalAccess. No call reads a key range, and
 * every write (the decision record, the PACCESS_ index entry, the emergency
 * audit row) is keyed by the requestID or the txID and the patient. Any
 * interference between the two patients can therefore only come from the
 * shared ledger itself. The requestID is unique per transaction.
 *
 * One call per transaction, no retry. In Caliper 0.4.2 sendRequests does not
 * throw on a failed transaction (fabric-gateway.js:503 logs the error and
 * returns a TxStatus marked failed), so this module reads the returned status.
 * A refused access commits and returns false, so the returned value is read
 * too, from status.result: the gateway connector sets that property directly
 * (fabric-gateway.js:497), while TxStatus.GetResult() reads
 * status.status.result, which the connector leaves null. A committed
 * transaction whose value is neither true nor false is counted as unknown.
 * Printed once per round from cleanupWorkloadModule:
 *   ACCESS_ROUND round=<index> worker=<n> path=<patient> sent=<n>
 *     committed=<n> failed=<n> approved=<n> denied=<n> unknown=<n>
 * tools/access_outcomes_per_round.py sums the workers per round.
 * Nothing is printed per transaction.
 */
const PAIRS = [
    { patientID: 'patient_crita_twoscenario', clinicianID: 'dr_jones', invoker: 'drJones' },
    { patientID: 'patient_critb_twoscenario', clinicianID: 'dr_patel', invoker: 'drPatel' },
];
const PURPOSE = 'cardiac_emergency';
const DATA_CATEGORY = 'cardiac';

class ConcurrentCriticalAccessWorkload extends WorkloadModuleBase {

    async initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext) {
        await super.initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext);
        this.pair = PAIRS[workerIndex % PAIRS.length];
        this.txIndex = 0;
        this.roundIndex = roundIndex;
        this.committed = 0;
        this.failed = 0;
        this.approved = 0;
        this.denied = 0;
        this.unknown = 0;
    }

    async submitTransaction() {
        const seq = (this.txIndex += 1);
        const p = this.pair;
        const requestID = `req-cmcac-${p.patientID}-r${this.roundIndex}-w${this.workerIndex}-${Date.now()}-n${seq}`;

        // 9 arguments: requestID, requesterID, patientID, purpose,
        // dataCategory, consentID, referenceID, emergencyDecisionRequestID,
        // sessionID. No session, so the per-grant break-glass path is taken.
        const request = buildRequest('data_access', 'RequestAccess',
            [requestID, p.clinicianID, p.patientID, PURPOSE, DATA_CATEGORY, '', '', '', ''],
            p.invoker);

        const status = await this.sutAdapter.sendRequests(request);
        if (status && typeof status.IsCommitted === 'function' && status.IsCommitted()) {
            this.committed += 1;
            const raw = (status.result !== undefined && status.result !== null) ? status.result : status.GetResult();
            const value = (raw === undefined || raw === null) ? '' : String(raw).trim();
            if (value === 'true') {
                this.approved += 1;
            } else if (value === 'false') {
                this.denied += 1;
            } else {
                this.unknown += 1;
            }
        } else {
            this.failed += 1;
        }
    }

    async cleanupWorkloadModule() {
        console.log(`ACCESS_ROUND round=${this.roundIndex} worker=${this.workerIndex} path=${this.pair.patientID} ` +
            `sent=${this.txIndex} committed=${this.committed} failed=${this.failed} ` +
            `approved=${this.approved} denied=${this.denied} unknown=${this.unknown}`);
    }
}

module.exports.createWorkloadModule = () => new ConcurrentCriticalAccessWorkload();
