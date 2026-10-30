'use strict';

const { WorkloadModuleBase } = require('@hyperledger/caliper-core');
const { buildRequest } = require('./_caliperHelpers');

/**
 * Concurrent unconscious emergency access across two unrelated patients
 * (CMUAC-1).
 *
 * Two workers, each bound by its index to one patient and that patient's
 * own specialist, endorsement and emergency decision, sharing nothing with
 * the other:
 *   worker 0  patient_unc_alpha  dr_reyes (drReyes, Org1)
 *             endorsement_cmuac1_alpha, decision req_cmuac1_alpha
 *   worker 1  patient_unc_beta   dr_smith (drSmith, Org1)
 *             endorsement_cmuac1_beta,  decision req_cmuac1_beta
 * Both patients are EMERGENCY_UNCONSCIOUS (setup/setup_cmuac.sh), so every
 * call takes data_access.RequestAccess's two-gate branch: the endorsement
 * (clinical_endorsement.ValidateEndorsementWithCategory) and the approved
 * decision (emergency_governance.IsEmergencyApprovedForPatient). Both gates
 * are single-key reads. The only writes are the decision record and the
 * PACCESS_ index entry, keyed by the requestID and the patient. Any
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
 * tools/access_outcomes_per_round.py writes one row per round and patient.
 * Nothing is printed per transaction.
 */
const PAIRS = [
    {
        patientID: 'patient_unc_alpha', specialistID: 'dr_reyes', invoker: 'drReyes',
        endorsementID: 'endorsement_cmuac1_alpha', decisionID: 'req_cmuac1_alpha'
    },
    {
        patientID: 'patient_unc_beta', specialistID: 'dr_smith', invoker: 'drSmith',
        endorsementID: 'endorsement_cmuac1_beta', decisionID: 'req_cmuac1_beta'
    },
];
const PURPOSE = 'specialist_review';
const DATA_CATEGORY = 'neurological_assessment';

class ConcurrentUnconsciousAccessWorkload extends WorkloadModuleBase {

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
        const requestID = `req-cmuac-${p.patientID}-r${this.roundIndex}-w${this.workerIndex}-${Date.now()}-n${seq}`;

        // 9 arguments: requestID, requesterID, patientID, purpose,
        // dataCategory, consentID, referenceID, emergencyDecisionRequestID,
        // sessionID. No consent and no session.
        const request = buildRequest('data_access', 'RequestAccess',
            [requestID, p.specialistID, p.patientID, PURPOSE, DATA_CATEGORY, '', p.endorsementID, p.decisionID, ''],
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

module.exports.createWorkloadModule = () => new ConcurrentUnconsciousAccessWorkload();
