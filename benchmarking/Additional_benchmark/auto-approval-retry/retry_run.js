'use strict';
/*
 * B1, auto-approval with client retries. Run by run_b1.sh, not by hand:
 *     node Additional_benchmark/auto-approval-retry/retry_run.js <out dir>
 *
 * The requests are those of the auto arm of Tier_2/standing-rule-overhead
 * (workloads/_sroWorkload.js:46, 81-104): consent.RequestConsentWithFatigueCheck
 * with the same 11 arguments, sent as researcher_uni1 (Org2), for patient_bob
 * and patient_jack with requesters bench_req_31 to bench_req_40. Their standing
 * rules tpl_sro_patient_bob and tpl_sro_patient_jack approve the requests.
 *
 * Why not Caliper: with Caliper 0.4.2's legacy gateway connector a failed
 * transaction reaches the workload only as "failed" (fabric-gateway.js:503-508),
 * so an MVCC conflict cannot be told apart from any other failure, and every
 * resend would count as a new transaction in fixed-rate control
 * (rate-control/fixedRate.js:53-55), lowering the rate of new requests. So this
 * script uses fabric-network 2.2.20 directly, the SDK Caliper itself runs on, with
 * Caliper's own gateway settings (discovery off, asLocalhost, msp_any commit
 * strategy, 45 s commit timeout from caliper.yaml) and the same connection
 * profile. There, err.transactionCode gives MVCC_READ_CONFLICT exactly
 * (fabric-network lib/impl/event/transactioneventhandler.js:110-115).
 *
 * Load, as in the original: rounds of 0.5, 1, 2 and 3 TPS, 30 s each, two
 * senders (one per patient, as the two Caliper workers were), each open loop
 * at half the rate. A sender sends floor(rate * 30 / 2) requests: 7, 15, 30 and
 * 45, so 14, 30, 60 and 90 per round, as Caliper split them.
 *
 * The one change, the retry: a request whose transaction is invalidated with
 * MVCC_READ_CONFLICT is sent again at once with the same consentID and the same
 * arguments, up to 5 attempts in all. An invalidated transaction writes nothing
 * (no CONSENT_<id>, no history row), so the consentID is still free
 * (consent_chaincode.go:5356-5362). Any other failure (an endorsement error, a
 * timeout) is recorded and not retried; whether a timed-out transaction
 * committed is settled by readback_b1.py.
 *
 * Writes <out>/requests.csv (one row per attempt) and <out>/summary.csv (one
 * row per round), and prints one ARR_ROUND line per round to stdout.
 */
const fs = require('fs');
const path = require('path');

const WS = path.resolve(__dirname, '..', '..');            // Last_benchmarking
const { Gateway, Wallets, DefaultEventHandlerStrategies, DefaultQueryHandlerStrategies } =
    require(path.join(WS, 'node_modules', 'fabric-network'));
const yaml = require(path.join(WS, 'node_modules', 'js-yaml'));

const OUT = path.resolve(process.argv[2] || '');
if (!process.argv[2] || !fs.existsSync(OUT)) { console.error('usage: retry_run.js <existing out dir>'); process.exit(2); }
if (fs.existsSync(path.join(OUT, 'requests.csv'))) { console.error(`requests.csv already exists in ${OUT}, refusing to run again`); process.exit(2); }

const RUN = path.basename(OUT);                             // run_1, run_2, run_3
const ROUNDS = [0.5, 1, 2, 3];                              // offered TPS, as the auto rounds of the original
const DURATION_S = 30;
const PAUSE_S = 10;                                         // between rounds
const MAX_ATTEMPTS = 5;
const COMMIT_TIMEOUT_S = 45;                                // caliper.yaml, caliper.fabric.timeout.invokeorquery
const FN = 'RequestConsentWithFatigueCheck';
const SENDERS = ['patient_bob', 'patient_jack'];
const REQUESTERS = Array.from({ length: 10 }, (_, i) => `bench_req_${31 + i}`);
const CATEGORIES = JSON.stringify(['labs']);
const LAWFUL_BASIS = 'explicit_consent';
const POLICY_HASH = 'bench_policydoc_hash_v1';
const LAUNCH = Date.now();

// connection profile: the standing-rule experiment's network config, with its
// workspace-relative paths made absolute
function absolutize(o) {
    if (Array.isArray(o)) { o.forEach(absolutize); return o; }
    if (o && typeof o === 'object') {
        for (const k of Object.keys(o)) {
            if (k === 'path' && typeof o[k] === 'string' && !o[k].startsWith('/') && !o[k].startsWith('/tmp')) {
                o[k] = path.resolve(WS, o[k]);
            } else { absolutize(o[k]); }
        }
    }
    return o;
}
const ccp = absolutize(yaml.safeLoad(fs.readFileSync(path.join(__dirname, 'networks', 'network-config.yaml'), 'utf8')));
const me = ccp.clients.researcherUni1.client;

const q = v => { const s = String(v ?? ''); return /[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s; };
const rows = [];   // one per attempt
// requests.csv is written row by row as attempts finish, so a crash keeps every row so far
const COLS = ['round', 'ri', 'w', 'seq', 'patient', 'requester', 'consentID', 'attempt', 'txid', 'sent', 'end', 'first', 'code', 'result', 'error'];
const REQ_CSV = path.join(OUT, 'requests.csv');
fs.writeFileSync(REQ_CSV, 'round_label,round_index,sender,seq,patient,requester,consentID,attempt,txid,sent_epoch_ms,end_epoch_ms,first_send_epoch_ms,code,returned,error\n');
function record(r) { rows.push(r); fs.appendFileSync(REQ_CSV, COLS.map(c => q(r[c])).join(',') + '\n'); }

async function sendOne(contract, round, ri, sender, w, seq) {
    const patient = sender;
    const requester = REQUESTERS[seq % REQUESTERS.length];
    const tag = `${RUN}t${LAUNCH}-r${ri}-w${w}n${seq}`;
    const consentID = `consent-arr-${tag}-${patient}-${requester}`;
    const purposes = JSON.stringify([`fatiguebench.${tag}`]);
    const expiryAt = String(Math.floor(Date.now() / 1000) + 30 * 86400);
    const args = [consentID, patient, requester, purposes, CATEGORIES, LAWFUL_BASIS, 'none', POLICY_HASH, '', '0', expiryAt];
    const first = Date.now();
    for (let a = 1; a <= MAX_ATTEMPTS; a++) {
        const tx = contract.createTransaction(FN);
        const txid = tx.getTransactionId();
        const sent = Date.now();
        try {
            const res = await tx.submit(...args);
            const tier = Buffer.from(res).toString('utf8').replace(/"/g, '');
            record({ round, ri, w, seq, patient, requester, consentID, attempt: a, txid, sent, end: Date.now(), first, code: 'VALID', result: tier, error: '' });
            return;
        } catch (e) {
            const code = e.transactionCode ? String(e.transactionCode) : (e.name === 'TimeoutError' ? 'TIMEOUT' : 'ERROR');
            const msg = String(e.message || e).split('\n')[0].slice(0, 300);
            record({ round, ri, w, seq, patient, requester, consentID, attempt: a, txid, sent, end: Date.now(), first, code, result: '', error: msg });
            if (code !== 'MVCC_READ_CONFLICT') { return; }
        }
    }
}

const sleep = ms => new Promise(r => setTimeout(r, ms));

async function main() {
    const wallet = await Wallets.newInMemoryWallet();
    await wallet.put('researcherUni1', {
        credentials: { certificate: fs.readFileSync(me.clientSignedCert.path, 'utf8'), privateKey: fs.readFileSync(me.clientPrivateKey.path, 'utf8') },
        mspId: 'Org2MSP', type: 'X.509',
    });
    const gateway = new Gateway();
    await gateway.connect(ccp, {
        identity: 'researcherUni1', wallet,
        discovery: { enabled: false, asLocalhost: true },
        eventHandlerOptions: { commitTimeout: COMMIT_TIMEOUT_S, strategy: DefaultEventHandlerStrategies.MSPID_SCOPE_ANYFORTX },
        queryHandlerOptions: { timeout: COMMIT_TIMEOUT_S, strategy: DefaultQueryHandlerStrategies.MSPID_SCOPE_ROUND_ROBIN },
    });
    const contract = (await gateway.getNetwork('mychannel')).getContract('consent');
    console.log(`B1 ${RUN} launched ${new Date(LAUNCH).toISOString()} rounds=${ROUNDS.join(',')} duration=${DURATION_S}s maxAttempts=${MAX_ATTEMPTS}`);

    const seqs = [0, 0];
    const summary = [];
    for (let ri = 0; ri < ROUNDS.length; ri++) {
        const rate = ROUNDS[ri];
        const round = `auto-${rate}tps`;
        const perSender = Math.floor(rate * DURATION_S / 2);
        const gapMs = 2000 / rate;
        const start = Date.now() + 500;
        console.log(`Started round ${ri + 1} (${round}) perSender=${perSender} at ${new Date(start).toISOString()}`);
        const jobs = [];
        for (let k = 0; k < perSender; k++) {
            for (let w = 0; w < SENDERS.length; w++) {
                jobs.push((async () => {
                    await sleep(Math.max(0, start + k * gapMs - Date.now()));
                    await sendOne(contract, round, ri, SENDERS[w], w, seqs[w]++);
                })());
            }
        }
        await Promise.all(jobs);
        const mine = rows.filter(r => r.ri === ri);
        const reqs = new Map();
        for (const r of mine) { (reqs.get(r.consentID) || reqs.set(r.consentID, []).get(r.consentID)).push(r); }
        let firstOk = 0, finalOk = 0, exhausted = 0, other = 0, attempts = 0, maxAtt = 0;
        const lat = [];
        const tiers = {};
        for (const list of reqs.values()) {
            list.sort((a, b) => a.attempt - b.attempt);
            const last = list[list.length - 1];
            attempts += list.length; maxAtt = Math.max(maxAtt, list.length);
            if (last.code === 'VALID') {
                finalOk++; if (last.attempt === 1) { firstOk++; }
                lat.push((last.end - last.first) / 1000);
                tiers[last.result] = (tiers[last.result] || 0) + 1;
            } else if (last.code === 'MVCC_READ_CONFLICT') { exhausted++; } else { other++; }
        }
        const mean = a => a.length ? a.reduce((x, y) => x + y, 0) / a.length : 0;
        const s = {
            round: ri + 1, label: round, offered_tps: rate, sent: reqs.size,
            committed_first_attempt: firstOk, committed_after_retries: finalOk,
            mvcc_after_max_attempts: exhausted, other_failure: other,
            attempts_mean: (attempts / (reqs.size || 1)).toFixed(2), attempts_max: maxAtt,
            latency_first_send_to_commit_mean_s: mean(lat).toFixed(2), latency_first_send_to_commit_max_s: (lat.length ? Math.max(...lat) : 0).toFixed(2),
            returned: Object.entries(tiers).map(([k, v]) => `${k}:${v}`).join(' '),
        };
        summary.push(s);
        console.log(`ARR_ROUND ${Object.entries(s).map(([k, v]) => `${k}=${String(v).replace(/ /g, '|')}`).join(' ')}`);
        console.log(`Finished round ${ri + 1} (${round})`);
        if (ri < ROUNDS.length - 1) { await sleep(PAUSE_S * 1000); }
    }
    gateway.disconnect();

    const sc = Object.keys(summary[0]);
    fs.writeFileSync(path.join(OUT, 'summary.csv'), [sc.join(',')].concat(summary.map(s => sc.map(c => q(s[c])).join(','))).join('\n') + '\n');
    console.log(`B1 ${RUN} finished ${new Date().toISOString()} attempts=${rows.length}`);
}

main().catch(e => { console.error(`B1 FAILED: ${e.stack || e}`); process.exit(1); });
