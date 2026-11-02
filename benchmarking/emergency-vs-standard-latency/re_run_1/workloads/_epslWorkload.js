'use strict';

const { WorkloadModuleBase } = require('@hyperledger/caliper-core');
const { buildRequest } = require('./_caliperHelpers');

/**
 * Emergency path versus standard path latency (EPSL-1): one
 * data_access.RequestAccess branch per workload file, both built from this
 * module so they differ only in the branch under test.
 *
 *   standard   researcher_uni1 (researcherUni1, Org2) for patient_alice,
 *              HealthState NORMAL, consent branch against the one consent
 *              consent_bench_epsl_standard
 *   emergency  dr_jones (drJones, Org1) for bench_epsl_critical_patient,
 *              HealthState CRITICAL, break-glass branch (CanInitiateEmergency)
 * Both objects are created once by setup/setup_epsl.sh and reused by every
 * transaction. Neither branch reads a key range, and every write (the
 * decision record, the PACCESS_ index entry, the consent or emergency audit
 * row) is keyed by the requestID or the txID, so reusing them adds no
 * contention. Only the requestID varies, and it is unique per transaction
 * because RequestAccess rejects a requestID that already has a decision.
 *
 * One call per transaction, no retry. In Caliper 0.4.2 sendRequests does not
 * throw on a failed transaction (fabric-gateway.js:503 logs the error and
 * returns a TxStatus marked failed), so this module reads the returned status.
 * A refused access is not a failed transaction: RequestAccess commits the
 * decision record and returns false. So the returned value is read too, and
 * a committed transaction is counted as approved or denied. The value is
 * read from status.result: the gateway connector sets that property
 * directly (fabric-gateway.js:497), while TxStatus.GetResult() reads
 * status.status.result, which the connector leaves null. GetResult() is
 * only the fallback. A committed transaction whose value is neither true
 * nor false is counted as unknown, never as denied.
 * Printed once per round from cleanupWorkloadModule:
 *   EPSL_ROUND round=<index> worker=<n> path=<name> sent=<n> committed=<n>
 *     failed=<n> approved=<n> denied=<n> unknown=<n>
 * tools/access_outcomes_per_round.py pools the workers per round.
 * Nothing is printed per transaction.
 */
const PATHS = {
    'standard': {
        invoker: 'researcherUni1', requester: 'researcher_uni1', patient: 'patient_alice',
        purpose: 'diabetes_research', category: 'lab_results', consentID: 'consent_bench_epsl_standard_r1'
    },
    'emergency': {
        invoker: 'drJones', requester: 'dr_jones', patient: 'bench_epsl_critical_patient',
        purpose: 'emergency_care', category: 'cardiac', consentID: ''
    },
};

class EpslWorkload extends WorkloadModuleBase {

    constructor(pathName) {
        super();
        this.pathName = pathName;
        this.path = PATHS[pathName];
    }

    async initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext) {
        await super.initializeWorkloadModule(workerIndex, totalWorkers, roundIndex, roundArguments, sutAdapter, sutContext);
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
        const p = this.path;
        const requestID = `req-epsl-${this.pathName}-r${this.roundIndex}-w${this.workerIndex}-${Date.now()}-n${seq}`;

        // 9 arguments: requestID, requesterID, patientID, purpose,
        // dataCategory, consentID, referenceID, emergencyDecisionRequestID,
        // sessionID. No session, so the emergency branch takes the per-grant
        // path, which also fires NotifyCriticalAccess.
        const request = buildRequest('data_access', 'RequestAccess',
            [requestID, p.requester, p.patient, p.purpose, p.category, p.consentID, '', '', ''],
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
        console.log(`EPSL_ROUND round=${this.roundIndex} worker=${this.workerIndex} path=${this.pathName} ` +
            `sent=${this.txIndex} committed=${this.committed} failed=${this.failed} ` +
            `approved=${this.approved} denied=${this.denied} unknown=${this.unknown}`);
    }
}

module.exports = { EpslWorkload };
