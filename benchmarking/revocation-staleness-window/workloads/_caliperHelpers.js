'use strict';

// Shared by every workload module in this scenario folder only (not used
// by ssi-did-overhead or multisig-governance-overhead — kept local on
// purpose, see the top-level instruction to keep each benchmark scenario
// self-contained in its own folder). Mirrors the proven request/retry
// shape already used in caliper-benchmarks/scenarios/scenario1/workloads/scenario1.js
// and ../ssi-did-overhead/workloads/_caliperHelpers.js.

// readOnly added for the read-throughput rounds, same signature as ver_12's
// benchmark_scenarios/Scenario1/workloads/_caliperHelpers.js. It defaults to
// false, so every existing write workload behaves exactly as before; only the
// read workloads pass true, which makes Caliper evaluate rather than submit.
function buildRequest(contractId, contractFunction, contractArguments, invokerIdentity, readOnly = false) {
    return {
        contractId,
        contractFunction,
        invokerIdentity,
        readOnly,
        contractArguments: contractArguments.map(String)
    };
}

async function sendWithRetry(sutAdapter, label, request, retries = 3) {
    let lastError;
    for (let attempt = 1; attempt <= retries; attempt++) {
        try {
            await sutAdapter.sendRequests(request);
            return true;
        } catch (err) {
            lastError = err;
            const msg = (err && err.message) || String(err);
            if (msg.includes('already exists') || msg.includes('already registered')) {
                return true;
            }
            const retryable =
                msg.includes('MVCC_READ_CONFLICT') ||
                msg.includes('PHANTOM_READ_CONFLICT') ||
                msg.includes('ENDORSEMENT_POLICY_FAILURE') ||
                msg.includes('No valid responses') ||
                msg.includes('timeout');
            if (retryable && attempt < retries) {
                await new Promise(r => setTimeout(r, 300 * attempt));
                continue;
            }
            break;
        }
    }
    console.error(`[${label}] failed: ${lastError ? (lastError.message || lastError) : 'unknown'}`);
    return false;
}

module.exports = { buildRequest, sendWithRetry };
