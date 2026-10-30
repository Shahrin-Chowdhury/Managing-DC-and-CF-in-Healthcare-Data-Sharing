// Build a Word results report for one Last_benchmarking stage.
//   node tools/make_report.js <stage dir> [title] [output .docx]
// Called automatically by run_stage.sh after every run.
const fs = require('fs');
const path = require('path');
const {
  Document, Packer, Paragraph, TextRun, Table, TableRow, TableCell, WidthType,
  HeadingLevel, AlignmentType, ShadingType, PageOrientation, BorderStyle,
} = require('docx');

// Title and output name are derived from the stage path when not given, e.g.
// Last_benchmarking/ssi-did-overhead/initial ->
//   "SSI/DID Verification Overhead: Initial Stage Results",
//   ssi-did-overhead/initial/ssi-did-overhead_initial_results.docx
const EXPERIMENTS = {
  'ssi-did-overhead': 'SSI/DID Verification Overhead',
  'two-ssi-did-overhead': 'Two SSI-DID Overhead',
  'multisig-governance-overhead': 'Multi-signature Governance Overhead',
  'consent-capacity': 'Consent Capacity',
  'ssi-cost-under-load': 'SSI Cost Under Load',
  'emergency-vs-standard-latency': 'Emergency Path versus Standard Path Latency',
  'concurrent-critical-access': 'Concurrent Critical Access',
  'concurrent-unconscious-access': 'Concurrent Unconscious Emergency Access',
  'concurrent-multipatient-consent': 'Concurrent Multi-patient Consent Creation',
  'same-record-contention': 'Same-record Contention',
  'revocation-access-race': 'Revocation under a Concurrent Access Race',
  'revocation-staleness-window': 'Revocation Staleness Window',
  'standing-rule-overhead': 'Standing-rule Overhead under Load',
};
const stage = path.resolve(process.argv[2]);
// A tiered experiment (Tier_2/emergency-vs-standard-latency/initial) is named
// after its own folder, the part just before initial or advance.
const relAll = path.relative(path.resolve(__dirname, '..'), stage).split(path.sep);
// A second run of a stage in its own folder (advance2 or advance_2) is named
// "Advance Stage 2".
const stageAt = Math.max(1, relAll.findIndex(s => /^(initial|advance)_?\d*$/.test(s)));
const rel = [relAll[stageAt - 1], ...relAll.slice(stageAt)];
const stageName = rel.slice(1).map(s => s === 'Worker_2' ? '(2 workers)'
  : s.replace(/^(initial|advance)_?(\d+)$/, '$1 $2').replace(/^./, ch => ch.toUpperCase())).join(' ');
const title = process.argv[3] || `${EXPERIMENTS[rel[0]] || rel[0]}: ${stageName.replace(/^(Initial|Advance)/, '$1 Stage')} Results`;
const outFile = process.argv[4] || path.join(stage, `${rel.join('_')}_results.docx`);
const strip = s => s.replace(/\x1b\[[0-9;]*m/g, '');
const log = strip(fs.readFileSync(path.join(stage, 'run.log'), 'utf8')).split('\n');
const prov = fs.readFileSync(path.join(stage, 'RUN_PROVENANCE.txt'), 'utf8').split('\n');

// ---- benchmark result rows: first occurrence of each round label in the summary tables
const rounds = [];
const seen = new Set();
const rowRe = /^\|\s*([a-z][\w.-]*)\s*\|\s*(\d+)\s*\|\s*(\d+)\s*\|\s*([\d.]+)\s*\|\s*([\d.-]+)\s*\|\s*([\d.-]+)\s*\|\s*([\d.-]+)\s*\|\s*([\d.]+)\s*\|$/;
for (const l of log) {
  const m = l.trim().match(rowRe);
  if (m && !m[1].startsWith('node') && !seen.has(m[1])) {
    seen.add(m[1]);
    rounds.push(m.slice(1));
  }
}

// ---- committed TPS per round. Caliper's Throughput counts failed
// transactions as well as committed ones (it equals (Succ + Fail) / round
// time), so committed transactions per second is computed separately:
// Succ / the round's own duration from "Finished round <n> (<label>) in <s>
// seconds" (first occurrence of each label, as for the rows above).
const roundSecs = {};
for (const l of log) {
  const m = l.match(/Finished round \d+ \((.*?)\) in ([\d.]+) seconds/);
  if (m && !(m[1] in roundSecs)) roundSecs[m[1]] = Number(m[2]);
}
// Two decimals: at one, a round with a few commits over a minute (3 in 63.8 s,
// same-record-contention advance_2) printed 0.0, as if nothing committed.
const committedTps = r => (roundSecs[r[0]] > 0 ? (Number(r[1]) / roundSecs[r[0]]).toFixed(2) : '-');

// ---- Caliper client CPU: process-monitor rows, in round order (2 rows per round)
const proc = [];
for (const l of log) {
  const m = l.trim().match(/^\|\s*(node launch,(manager|worker)\(\w+\))\s*\|\s*([\d.]+)\s*\|\s*([\d.]+)\s*\|/);
  if (m) proc.push({ who: m[2], max: m[3], avg: m[4] });
}

// ---- network resources per round
const csv = fs.readFileSync(path.join(stage, 'resource_per_round.csv'), 'utf8').trim().split(/\r?\n/);
const head = csv[0].split(',');
const res = csv.slice(1).map(l => Object.fromEntries(l.split(',').map((v, i) => [head[i], v])));

const ccName = n => {
  const m = n.match(/^dev-peer0\.(org\d)\.example\.com-(\w+?)_bench/);
  return m ? `${m[2]} chaincode (${m[1]})` : n.replace(/-ssi$/, '').replace('.example.com', '');
};
const order = n => (n.startsWith('peer') ? 0 : n.startsWith('orderer') ? 1 : n.startsWith('couchdb') ? 2 : 3);

// ---- docx helpers
const FONT = 'Calibri';
const txt = (t, o = {}) => new TextRun({ text: String(t), font: FONT, size: o.size || 20, bold: o.bold, color: o.color });
const para = (t, o = {}) => new Paragraph({ children: [txt(t, o)], spacing: { after: 120 }, alignment: o.align });
const heading = (t, level) => new Paragraph({ heading: level, children: [new TextRun({ text: t, font: FONT })], spacing: { before: 240, after: 120 } });
const border = { style: BorderStyle.SINGLE, size: 4, color: 'A6A6A6' };
const borders = { top: border, bottom: border, left: border, right: border };

function table(headers, rows, widths) {
  const total = widths.reduce((a, b) => a + b, 0);
  const cell = (t, w, hdr, i) => new TableCell({
    width: { size: w, type: WidthType.DXA },
    borders,
    shading: hdr ? { type: ShadingType.CLEAR, fill: '1F4E79', color: 'auto' }
                 : (i % 2 ? { type: ShadingType.CLEAR, fill: 'F2F2F2', color: 'auto' } : undefined),
    margins: { top: 40, bottom: 40, left: 80, right: 80 },
    children: [new Paragraph({ children: [txt(t, { size: 17, bold: hdr, color: hdr ? 'FFFFFF' : undefined })] })],
  });
  return new Table({
    width: { size: total, type: WidthType.DXA },
    columnWidths: widths,
    rows: [
      new TableRow({ tableHeader: true, children: headers.map((h, j) => cell(h, widths[j], true, 0)) }),
      ...rows.map((r, i) => new TableRow({ children: r.map((v, j) => cell(v, widths[j], false, i)) })),
    ],
  });
}

const provVal = k => (prov.find(l => l.startsWith(k)) || '').slice(k.length).trim();

const body = [];
body.push(new Paragraph({ heading: HeadingLevel.TITLE, children: [new TextRun({ text: title, font: FONT })] }));
body.push(para(`Stage folder: Last_benchmarking/${provVal('stage:')}`));
body.push(para(`Launched ${provVal('launched:')}, ended ${provVal('ended:')}. Outcome: ${provVal('outcome:')}`));
body.push(para(`Workers: ${provVal('workers:').replace('number: ', '')}. Node ${provVal('node:').split(' ')[0]}, Caliper 0.4.2. Channel height ${provVal('channel height before run:').replace('"height":', '')} before and ${provVal('channel height after run:').replace('"height":', '')} after the run.`));

body.push(heading('1. Benchmark results', HeadingLevel.HEADING_1));
body.push(table(
  ['Round', 'Succ', 'Fail', 'Send rate (TPS)', 'Max latency (s)', 'Min latency (s)', 'Avg latency (s)', 'Throughput (TPS)', 'Committed TPS'],
  rounds.map(r => [...r, committedTps(r)]),
  [2900, 900, 900, 1500, 1500, 1500, 1500, 1600, 1600],
));
body.push(para('Throughput is Caliper\'s own figure and counts failed transactions as well as committed ones. Committed TPS is Succ divided by the round\'s duration from Caliper\'s log, and is the rate at which transactions were actually recorded on the ledger. The two differ only in rounds with failures.'));

body.push(heading('2. Network containers: CPU and memory per round', HeadingLevel.HEADING_1));
body.push(para('Sampled with docker stats about every 2 seconds for the whole run (docker_stats.csv), summarised per round in resource_per_round.csv. CPU 100 % means one full core. Network and disk figures are the amount used during the round.'));
const labels = [...new Set(res.map(r => r.label))];
for (const lab of labels) {
  const rs = res.filter(r => r.label === lab)
    .sort((a, b) => order(ccName(a.container)) - order(ccName(b.container)) || ccName(a.container).localeCompare(ccName(b.container)));
  body.push(heading(`Round ${rs[0].round}: ${lab}`, HeadingLevel.HEADING_2));
  body.push(table(
    ['Container', 'Samples', 'CPU avg (%)', 'CPU max (%)', 'Memory avg (MiB)', 'Memory max (MiB)', 'Net in (MB)', 'Net out (MB)', 'Disk read (MB)', 'Disk write (MB)'],
    rs.map(r => [ccName(r.container), r.samples, r.cpu_avg_pct, r.cpu_max_pct, r.mem_avg_mib, r.mem_max_mib, r.net_in_mb, r.net_out_mb, r.disk_read_mb, r.disk_write_mb]),
    [3500, 900, 1150, 1150, 1350, 1350, 1150, 1150, 1150, 1150],
  ));
}

body.push(heading('3. Caliper client: CPU per round', HeadingLevel.HEADING_1));
body.push(para('Recorded by the Caliper process monitor every second. Workers are averaged, so one saturated worker reads near 100 %.'));
const procRows = [];
for (let i = 0; i < rounds.length; i++) {
  const m = proc[2 * i], w = proc[2 * i + 1];
  if (m && w) procRows.push([rounds[i][0], m.avg, m.max, w.avg, w.max]);
}
body.push(table(['Round', 'Manager CPU avg (%)', 'Manager CPU max (%)', 'Worker CPU avg (%)', 'Worker CPU max (%)'],
  procRows, [3800, 2300, 2300, 2300, 2300]));

// Failures by type, from failures_per_round.csv (tools/failures_per_round.py).
// Only rounds with at least one failure are listed.
let notesNo = 4;
const failFile = path.join(stage, 'failures_per_round.csv');
if (fs.existsSync(failFile)) {
  const fl = fs.readFileSync(failFile, 'utf8').trim().split(/\r?\n/);
  const fh = fl[0].split(',');
  const fr = fl.slice(1).map(l => Object.fromEntries(l.split(',').slice(0, fh.length - 1).map((v, i) => [fh[i], v])))
    .filter(r => Number(r.failed) > 0);
  body.push(heading('4. Failed transactions by type', HeadingLevel.HEADING_1));
  body.push(para('Classified from Caliper\'s own error lines in run.log (one per failed transaction). mvcc and phantom are ledger read conflicts; endorsement means no valid endorsement was returned; timeout means the client gave up waiting.'));
  if (fr.length === 0) {
    body.push(para('No transaction failed in any round.'));
  } else {
    body.push(table(['Round', 'Failed', 'MVCC conflict', 'Phantom read', 'Endorsement', 'Timeout', 'Other'],
      fr.map(r => [r.label, r.failed, r.mvcc, r.phantom, r.endorsement, r.timeout, r.other]),
      [3800, 1400, 1700, 1700, 1700, 1400, 1300]));
  }
  notesNo = 5;
}

// Client-side SSI timings, from client_timings_per_round.csv
// (tools/client_timings_per_round.py). Only ssi-cost-under-load writes it.
const timeFile = path.join(stage, 'client_timings_per_round.csv');
if (fs.existsSync(timeFile)) {
  const tl = fs.readFileSync(timeFile, 'utf8').trim().split(/\r?\n/);
  const th = tl[0].split(',');
  const tr = tl.slice(1).map(l => Object.fromEntries(l.split(',').map((v, i) => [th[i], v])));
  const v = x => (x === '' || x === undefined ? '-' : x);
  body.push(heading(`${notesNo}. Client-side timings`, HeadingLevel.HEADING_1));
  body.push(para('Measured inside the workload for every transaction and pooled over the workers. Sign is building the canonical string and the Ed25519 signature (the baseline signs nothing). Build is the argument list and request object. Submit is sendRequests until it returns, for committed transactions only. All figures in milliseconds.'));
  body.push(table(['Round', 'Committed', 'Failed', 'Sign mean', 'Sign p95', 'Build mean', 'Submit mean', 'Submit median', 'Submit p95'],
    tr.map(r => [r.label, r.committed, r.failed, v(r.sign_ms_mean), v(r.sign_ms_p95), v(r.build_ms_mean),
      v(r.submit_ms_mean), v(r.submit_ms_median), v(r.submit_ms_p95)]),
    [3400, 1300, 1100, 1400, 1400, 1400, 1500, 1600, 1400]));
  notesNo += 1;
}

// Access outcomes, from access_outcomes_per_round.csv
// (tools/access_outcomes_per_round.py). Only emergency-vs-standard-latency writes it.
const accFile = path.join(stage, 'access_outcomes_per_round.csv');
if (fs.existsSync(accFile)) {
  const al = fs.readFileSync(accFile, 'utf8').trim().split(/\r?\n/);
  const ah = al[0].split(',');
  const ar = al.slice(1).map(l => Object.fromEntries(l.split(',').map((v, i) => [ah[i], v])));
  body.push(heading(`${notesNo}. Access decisions`, HeadingLevel.HEADING_1));
  body.push(para('Counted inside the workload from the value RequestAccess returned, summed over the workers. A refused access still commits its decision record, so Caliper counts it as a success; Approved, Denied and Unknown split the committed transactions. Unknown means the returned value could not be read.'));
  body.push(table(['Round', 'Path', 'Sent', 'Committed', 'Failed', 'Approved', 'Denied', 'Unknown'],
    ar.map(r => [r.label, r.path, r.sent, r.committed, r.failed, r.approved, r.denied, r.unknown || '']),
    [3000, 1600, 1300, 1500, 1300, 1500, 1300, 1300]));
  notesNo += 1;
}

// Consent outcomes per patient, from consent_outcomes_per_round.csv
// (tools/consent_outcomes_per_round.py). Only concurrent-multipatient-consent writes it.
const conFile = path.join(stage, 'consent_outcomes_per_round.csv');
if (fs.existsSync(conFile)) {
  const cl = fs.readFileSync(conFile, 'utf8').trim().split(/\r?\n/);
  const ch = cl[0].split(',');
  const cr = cl.slice(1).map(l => Object.fromEntries(l.split(',').map((v, i) => [ch[i], v])));
  body.push(heading(`${notesNo}. Consent outcomes per patient`, HeadingLevel.HEADING_1));
  body.push(para('Counted inside the workload per worker, one worker per (patient, requester) pair. Failure types come from Caliper\'s own error lines in run.log, attributed to the patient named in the transaction arguments.'));
  body.push(table(['Round', 'Patient', 'Arm', 'Sent', 'Committed', 'Failed', 'MVCC', 'Phantom', 'Endorsement', 'Timeout', 'Other'],
    cr.map(r => [r.label, r.patient, r.arm, r.sent, r.committed, r.failed, r.mvcc, r.phantom, r.endorsement, r.timeout, r.other]),
    [2400, 1600, 900, 900, 1200, 1000, 900, 1000, 1300, 1000, 900]));
  notesNo += 1;
}

// Commits per block from the ledger, from block_commits_per_round.csv
// (tools/block_commits_per_round.py, run by hand after the stage, then this
// script again). Written for same-record-contention advance_2.
const blkFile = path.join(stage, 'block_commits_per_round.csv');
if (fs.existsSync(blkFile)) {
  const bl = fs.readFileSync(blkFile, 'utf8').trim().split(/\r?\n/);
  const bh = bl[0].split(',');
  const br = bl.slice(1).map(l => Object.fromEntries(l.split(',').map((v, i) => [bh[i], v])));
  body.push(heading(`${notesNo}. Commits per block from the ledger`, HeadingLevel.HEADING_1));
  body.push(para('Every block written during the stage, read with qscc GetBlockByNumber and decoded with configtxlator (read-only). Each consent transaction is assigned to its round by the round number in its consent ID. A block is counted for a round when it holds at least one of that round\'s transactions. Full blocks hold 10 transactions, the MaxMessageCount, so they were cut on count rather than on the 2 s timeout. Transactions that were never endorsed do not reach the ledger.'));
  body.push(table(['Round', 'On ledger', 'Valid', 'MVCC', 'Phantom', 'Other invalid', 'Blocks', 'Full blocks', 'Blocks with 0 valid', 'Blocks with 1 valid', 'Blocks with 2+ valid', 'Most valid in a block'],
    br.map(r => [r.label, r.on_ledger, r.valid, r.mvcc, r.phantom, r.other_invalid, r.blocks, r.full_blocks,
      r.blocks_0_valid, r.blocks_1_valid, r.blocks_2plus_valid, r.max_valid_per_block]),
    [1600, 1000, 900, 900, 1000, 1100, 900, 1100, 1400, 1400, 1500, 1500]));
  notesNo += 1;
}

// Race outcomes judged from the ledger, from race_summary.csv
// (tools/race_ground_truth.py, run by hand after the stage, then this script
// again). Only revocation-access-race writes it.
const raceFile = path.join(stage, 'race_summary.csv');
if (fs.existsSync(raceFile)) {
  const rl = fs.readFileSync(raceFile, 'utf8').trim().split(/\r?\n/);
  const rh = rl[0].split(',');
  body.push(heading(`${notesNo}. Race outcomes from the ledger`, HeadingLevel.HEADING_1));
  body.push(para('Each trial judged from the block, position and validation code of its RevokeConsent and RequestAccess and from the access decision record. VIOLATION means an access approved and ordered after the valid revoke that withdrew the consent. caliper_disagrees counts trials where Caliper\'s report of the access did not match the ledger.'));
  const w = Math.floor(14000 / rh.length);
  body.push(table(rh, rl.slice(1).map(l => l.split(',')), rh.map(() => w)));
  notesNo += 1;
}

// Fatigue outcomes per round, from sro_outcomes_per_round.csv
// (tools/sro_outcomes_per_round.py). Only standing-rule-overhead writes it.
const sroFile = path.join(stage, 'sro_outcomes_per_round.csv');
if (fs.existsSync(sroFile)) {
  const ol = fs.readFileSync(sroFile, 'utf8').trim().split(/\r?\n/);
  const oh = ol[0].split(',');
  const or = ol.slice(1).map(l => Object.fromEntries(l.split(',').map((v, i) => [oh[i], v])));
  body.push(heading(`${notesNo}. Fatigue outcomes per round`, HeadingLevel.HEADING_1));
  body.push(para('Counted inside the workload from the tier string RequestConsentWithFatigueCheck returned (CREATED for the CreateConsent reference arm), summed over the workers. Failure types come from Caliper\'s own error lines in run.log.'));
  body.push(table(['Round', 'Arm', 'Sent', 'Committed', 'Failed', 'Allow', 'Auto-approved', 'Blocked', 'Created', 'MVCC', 'Phantom', 'Other'],
    or.map(r => [r.label, r.arm, r.sent, r.committed, r.failed, r.allow, r.auto_approved, r.blocked_cooldown, r.created,
      r.mvcc, r.phantom, String(Number(r.endorsement) + Number(r.timeout) + Number(r.other))]),
    [2000, 1100, 900, 1200, 900, 900, 1400, 1000, 1000, 900, 1000, 900]));
  notesNo += 1;
}

// RSW-1 trials judged from the ledger, from rsw_trials.csv
// (tools/rsw_ground_truth.py, run by hand after the stage, then this script
// again). Only revocation-staleness-window writes it.
const rswFile = path.join(stage, 'rsw_trials.csv');
if (fs.existsSync(rswFile)) {
  const parseCsv = s => s.trim().split(/\r?\n/).map(l => (l.match(/("([^"]|"")*"|[^,]*)(,|$)/g) || [])
    .map(c => c.replace(/,$/, '').replace(/^"|"$/g, '').replace(/""/g, '"')).slice(0, -1));
  const sl = parseCsv(fs.readFileSync(rswFile, 'utf8'));
  const sh = sl[0];
  const sr = sl.slice(1).map(r => Object.fromEntries(r.map((v, i) => [sh[i], v])));
  body.push(heading(`${notesNo}. Revocation trials from the ledger`, HeadingLevel.HEADING_1));
  body.push(para('Times in milliseconds from the moment the second approval was sent. Commit is when the client saw the revocation commit. Each lookup column gives the last time it still resolved the patient and the first time it returned "not found", on that organisation\'s peer. Stale counts lookups that still resolved after the commit was seen.'));
  const f = (r, k) => `${r[k + '_last_found_ms']} / ${r[k + '_not_found_ms']}`;
  body.push(table(['Patient', 'Background', 'Commit', 'Identity DID Org1', 'Identity DID Org2', 'Consent DID Org1', 'Consent DID Org2', 'Stale', 'Attack', 'Result'],
    sr.map(r => [r.patient, r.background, r.revoke_commit_ms, f(r, 'id_org1'), f(r, 'id_org2'), f(r, 'consent_org1'), f(r, 'consent_org2'),
      r.stale_reads_after_commit, r.attack_committed === '0' ? 'rejected' : 'COMMITTED', r.result.slice(0, 40)]),
    [1500, 1100, 900, 1500, 1500, 1500, 1500, 800, 1100, 1600]));
  notesNo += 1;
}

body.push(heading(`${notesNo}. Notes`, HeadingLevel.HEADING_1));
for (const n of [
  'Caliper client memory is not available. The process monitor in Caliper 0.4.2 returned no memory value on this host, the same gap ver_12 recorded.',
  'Network container figures come from docker stats, not from Caliper. Caliper\'s docker monitor fails on this install, so it was replaced by direct sampling in run_stage.sh.',
  'Network and disk deltas are coarse. Docker reports these totals rounded (for example 7.02GB or 2.9GB), so a round\'s network or disk figure moves in steps of about 1 to 10 MB, and a small round can show 0. CPU and memory are not affected.',
  'Each round window runs from Caliper\'s "Started round" to "Finished round" log lines, so it includes the workload\'s untimed initialisation.',
]) body.push(para(n));

const doc = new Document({
  sections: [{
    properties: { page: { size: { width: 11906, height: 16838, orientation: PageOrientation.LANDSCAPE }, margin: { top: 1000, bottom: 1000, left: 1000, right: 1000 } } },
    children: body,
  }],
});
Packer.toBuffer(doc).then(b => { fs.writeFileSync(outFile, b); console.log('wrote', outFile, b.length, 'bytes'); });
