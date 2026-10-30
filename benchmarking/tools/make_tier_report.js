#!/usr/bin/env node
// Word results report for row 2.8 (Tier_2/outcome-tier-coverage), the one
// functional stage with no Caliper output, so make_report.js cannot build it.
// Same page, fonts and table style as make_report.js.
//
//   node tools/make_tier_report.js Tier_2/outcome-tier-coverage/functional
//
// Reads RUN_PROVENANCE.txt, run.log and ledger_check.csv (written by
// tools/tier_ground_truth.py) from the stage folder and writes
// outcome-tier-coverage_functional_results.docx into it.
const fs = require('fs');
const path = require('path');
const {
  Document, Packer, Paragraph, TextRun, Table, TableRow, TableCell, WidthType,
  HeadingLevel, ShadingType, PageOrientation, BorderStyle,
} = require('docx');

const stage = path.resolve(process.argv[2]);
const outFile = path.join(stage, 'outcome-tier-coverage_functional_results.docx');
const prov = fs.readFileSync(path.join(stage, 'RUN_PROVENANCE.txt'), 'utf8').split('\n');
const log = fs.readFileSync(path.join(stage, 'run.log'), 'utf8').replace(/\x1b\[[0-9;]*m/g, '');
const ledgerText = fs.readFileSync(path.join(stage, 'ledger_check.txt'), 'utf8');
const csvRows = fs.readFileSync(path.join(stage, 'ledger_check.csv'), 'utf8').trim().split('\n');
const head = csvRows[0].split(',');
const ledger = csvRows.slice(1).map(l => {
  // ledger_check.csv quotes only fields that contain a comma
  const f = l.match(/("([^"]|"")*"|[^,]*)(,|$)/g).map(x => x.replace(/,$/, '').replace(/^"|"$/g, '').replace(/""/g, '"'));
  return Object.fromEntries(head.map((h, i) => [h, f[i] || '']));
});

// What each case sent, from functional/run_tiers.sh
const REQUEST = {
  '1': 'patient_dan x bench_req_01, tierbench.cooldown',
  '2': 'the same, inside the 20 s cooldown',
  '3': 'the same, between 1x and 2x the cooldown',
  '4': 'the same, after 2x the cooldown from case 3',
  '5': 'patient_dan x bench_req_02 (blacklisted)',
  '6a': 'patient_dan x bench_req_03 (whitelisted)',
  '6b': 'the same, 7 s later',
  '7': 'patient_dan x bench_req_04, lawful basis vital_interests',
  '8': 'bench_req_02 (blacklisted), vital_interests',
  '9': 'patient_crita_twoscenario (CRITICAL) x bench_req_05',
  '10': 'bench_req_01 with an IRB-authorised projectHash',
  '11': 'the same, after the IRB authorisation was revoked',
  '12': 'bench_req_06, named in an attested override endorsement',
  '13': 'bench_req_05, patient paused',
  '14': 'the same, vital_interests',
  '15': 'bench_req_02 through plain RequestConsent',
};

const FONT = 'Calibri';
const txt = (t, o = {}) => new TextRun({ text: String(t), font: FONT, size: o.size || 20, bold: o.bold, color: o.color });
const para = (t, o = {}) => new Paragraph({ children: [txt(t, o)], spacing: { after: 120 } });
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
const height = k => provVal(k).replace('"height":', '');
const ledgerResult = (ledgerText.match(/^RESULT: .*$/m) || ['RESULT: not found'])[0];

// Client clock per case, from each case's summary line in run.log
const tClient = {};
for (const m of log.matchAll(/^case (\S+)\s+t0\+(\S+)\s/gm)) tClient[m[1]] = m[2];

// Setup steps inside the run, from run.log
const setups = [];
for (const blk of log.split(/^== /m).slice(1)) {
  const m = blk.match(/^setup (.*)$/m);
  if (!m) continue;
  const s = blk.match(/committed with status \((\w+)\)/);
  setups.push([m[1], s ? s[1] : 'not committed']);
}

const body = [];
body.push(new Paragraph({ heading: HeadingLevel.TITLE, children: [new TextRun({ text: 'Outcome Tier Coverage: Functional Stage Results', font: FONT })] }));
body.push(para('Stage folder: Last_benchmarking/Tier_2/outcome-tier-coverage/functional'));
body.push(para(`Launched ${provVal('launched:')}, ended ${provVal('ended:')}. One attempt. Outcome: ${provVal('outcome:')}`));
body.push(para(`Ledger check (tools/tier_ground_truth.py, read-only): ${ledgerResult.replace('RESULT: ', '')}. Channel height ${height('channel height before run:')} before and ${height('channel height after run:')} after the run.`));
body.push(para('A functional test, not a load test: each case was invoked once with peer chaincode invoke --waitForEvent, in a fixed order on fixed timings, so there are no throughput or latency figures.'));

body.push(heading('1. Case results from the ledger', HeadingLevel.HEADING_1));
body.push(table(
  ['Case', 'Request', 'Expected tier', 'Block', 'Valid', 'Returned', 'Chaincode event', 'History', 'Bypass basis or block reason', 'Consent', 'Result'],
  ledger.map(r => [
    r.case, REQUEST[r.case] || '', r.expected_tier, r.block || 'none',
    r.validation_code === '' ? '' : (r.validation_code === '0' ? 'yes' : `code ${r.validation_code}`),
    r.case === '15' ? 'error, not committed' : r.returned, r.event || 'none', r.history_outcome || 'no row',
    r.bypass_basis || r.block_reason, r.linked_consent ? 'yes' : 'no', r.result,
  ]),
  [600, 2500, 1500, 800, 600, 1500, 1800, 1000, 2700, 900, 700]));

body.push(heading('2. Cooldown chain timing', HeadingLevel.HEADING_1));
body.push(para('Patient cooldown 20 s. A notice is due between 1x and 2x the cooldown after the last request that reached the patient. Times are the client clock after case 1, from run.log.'));
body.push(table(
  ['Case', 'Client time after case 1 (s)', 'Tier', 'Why'],
  [
    ['1', tClient['1'], 'ALLOW', 'no earlier request with this signature'],
    ['2', tClient['2'], 'BLOCKED_COOLDOWN', 'inside 20 s of case 1'],
    ['3', tClient['3'], 'ALLOW_WITH_NOTICE', 'between 20 and 40 s after case 1. Measured from case 2 it would have been blocked, so the refusal did not move the cooldown'],
    ['4', tClient['4'], 'ALLOW', 'more than 40 s after case 3, the new anchor, so no notice'],
  ],
  [800, 2600, 2200, 9000]));

body.push(heading('3. Setup steps inside the run', HeadingLevel.HEADING_1));
body.push(table(['Step', 'Status'], setups, [12600, 2000]));

body.push(heading('4. Notes', HeadingLevel.HEADING_1));
for (const n of [
  'ALLOW_WITH_NOTICE has no return value of its own. Case 3 returned ALLOW and its history row reads ALLOWED. The notice exists only as the ConsentRequestNearFatigue chaincode event, which replaces the ConsentRequested event a plain ALLOW carries (consent_chaincode.go, lines 5273 and 5298).',
  'Case 15 used the plain RequestConsent, which returns an error for a blacklisted requester, so nothing was committed and no history row was written (consent_chaincode.go, line 1433).',
  'Cleanup, read-only checks after the run: patient_dan has no fatigue preferences, the endorsement reads revoked, and the IRB authorisation was revoked in a VALID transaction (no query function reads it back; case 11 shows it no longer applies).',
  'cases.csv, written by run_tiers.sh, has two recording faults in the script, not in the system: transaction IDs lost every letter d, and descriptions containing commas are unquoted. The returned values in it are correct. The ledger check takes the full transaction IDs from run.log.',
  'Rows 2.7 (standing-rule-overhead) and 2.8 together cover every outcome checkConsentFatigue defines: ALLOW, ALLOW_WITH_NOTICE, BLOCKED_COOLDOWN (repeat and pause), BLACKLISTED, AUTO_APPROVED and MANDATORY_BYPASS on all four bases.',
]) body.push(para(n));

const doc = new Document({
  sections: [{
    properties: { page: { size: { width: 11906, height: 16838, orientation: PageOrientation.LANDSCAPE }, margin: { top: 1000, bottom: 1000, left: 1000, right: 1000 } } },
    children: body,
  }],
});
Packer.toBuffer(doc).then(b => { fs.writeFileSync(outFile, b); console.log('wrote', outFile, b.length, 'bytes'); });
