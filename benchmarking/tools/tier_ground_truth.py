#!/usr/bin/env python3
"""Ledger check for row 2.8 (Tier_2/outcome-tier-coverage). Read-only.

    python3 -I tools/tier_ground_truth.py Tier_2/outcome-tier-coverage/functional

The cases are read from <stage>/run.log, not cases.csv: the run of 22 October
2026 wrote cases.csv with two faults of run_tiers.sh (transaction IDs with
every "d" stripped by `tr -d 'txid []'`, and descriptions containing commas
left unquoted), while run.log holds each invoke's full output. cases.csv is
kept as the run wrote it.

For every case in run.log that has a transaction ID, fetches its
block (qscc GetBlockByTxID, decoded with configtxlator) and reads the
validation code, the value the chaincode returned and the chaincode event.
Then reads the patients' request history (consent.ListRequestHistoryForPatient
as compliance_admin1) and finds each case's history row by its HistoryID,
which saveRequestHistory sets to the transaction ID (consent_chaincode.go:4093).

Checks per case, against the tier the case expects:
  ALLOW              VALID, returned ALLOW, history ALLOWED, event ConsentRequested
  ALLOW_WITH_NOTICE  case 3 only: as ALLOW, plus event ConsentRequestNearFatigue
                     in place of ConsentRequested (the notice is an event only, line 5298; case 4 must not
                     carry it)
  BLOCKED_COOLDOWN   VALID, returned it, history BLOCKED, event
                     ConsentRequestBlocked, no consent record
  BLACKLISTED        VALID, returned it, history BLACKLISTED, no consent record
  MANDATORY_BYPASS   VALID, returned it, history BYPASSED with the expected
                     bypass basis, event MandatoryBypassUsed, consent record
  ERROR (case 15)    no transaction ID, nothing committed, no history row
Writes <stage>/ledger_check.txt and <stage>/ledger_check.csv.
"""
import base64
import csv
import json
import re
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from race_ground_truth import env, query  # noqa: E402  (same peer env and qscc helper)
import subprocess  # noqa: E402
import tempfile  # noqa: E402

BASIS = {'7': 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION', '8': 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION',
         '9': 'HEALTH_CRITICAL_OR_UNCONSCIOUS', '10': 'IRB_AUTHORIZED_STUDY',
         '12': 'ENDORSEMENT_MANDATORY_OVERRIDE', '14': 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION'}
PATIENT = {'9': 'patient_crita_twoscenario'}
HISTORY = {'ALLOW': 'ALLOWED', 'BLOCKED_COOLDOWN': 'BLOCKED', 'BLACKLISTED': 'BLACKLISTED',
           'MANDATORY_BYPASS': 'BYPASSED'}
# A plain ALLOW carries requestConsentInternal's ConsentRequested event. The
# notice event of case 3 replaces it, since Fabric keeps one event per
# transaction (comment at consent_chaincode.go:5273).
EVENT = {'ALLOW': 'ConsentRequested', 'BLOCKED_COOLDOWN': 'ConsentRequestBlocked',
         'BLACKLISTED': '', 'MANDATORY_BYPASS': 'MandatoryBypassUsed'}


def block_of(txid):
    h = query(1, 'qscc', ['GetBlockByTxID', 'mychannel', txid], hexout=True)
    if not h:
        return None
    with tempfile.TemporaryDirectory() as d:
        pb, js = Path(d) / 'b.pb', Path(d) / 'b.json'
        pb.write_bytes(bytes.fromhex(h))
        subprocess.run(['configtxlator', 'proto_decode', '--type', 'common.Block', '--input', str(pb),
                        '--output', str(js)], env=env(1), check=True, capture_output=True)
        b = json.loads(js.read_text())
    flags = list(base64.b64decode(b['metadata']['metadata'][2]))
    for i, x in enumerate(b['data']['data']):
        ch = x['payload']['header']['channel_header']
        if ch['tx_id'] != txid:
            continue
        ext = x['payload']['data']['actions'][0]['payload']['action']['proposal_response_payload']['extension']
        ev = ext.get('events') or {}
        resp = base64.b64decode(ext.get('response', {}).get('payload') or b'').decode('utf8', 'replace')
        return {'block': int(b['header']['number']), 'pos': i, 'flag': flags[i], 'ts': ch['timestamp'],
                'event': ev.get('event_name', ''), 'returned': resp}
    return None


def history(patient):
    out = query(2, 'consent', ['ListRequestHistoryForPatient', patient])
    return {h['historyID']: h for h in json.loads(out or '[]')}


def cases_from_log(log):
    """[{case, expected, txid}] in run order, from the summary line each case
    prints and the invoke output logged under its "== case <id>" header."""
    text = re.sub(r'\x1b\[[0-9;]*m', '', log.read_text())
    txids = {}
    for block in re.split(r'^== ', text, flags=re.M)[1:]:
        m = re.match(r'case (\S+) ', block)
        if m:
            t = re.findall(r'txid \[([0-9a-f]{64})\] committed', block)
            txids[m.group(1)] = t[-1] if t else ''
    rows = []
    for m in re.finditer(r'^case (\S+)\s+t0\+\S+\s+.*?expected (\S+)\s+got (\S+)\s+(PASS|FAIL)$', text, flags=re.M):
        rows.append({'case': m.group(1), 'expected': m.group(2), 'txid': txids.get(m.group(1), '')})
    return rows


def main(stage):
    stage = Path(stage).resolve()
    rows = cases_from_log(stage / 'run.log')
    hist = {p: history(p) for p in ('patient_dan', 'patient_crita_twoscenario')}
    report, table, problems = [], [], 0
    for r in rows:
        cid, exp = r['case'], r['expected']
        exp_tier = 'ALLOW_WITH_NOTICE' if cid == '3' else exp
        notes = []
        b = block_of(r['txid']) if r['txid'] else None
        h = hist[PATIENT.get(cid, 'patient_dan')].get(r['txid']) if r['txid'] else None
        consent_id = None
        if exp == 'ERROR':
            if r['txid'] or b:
                notes.append('a transaction was committed')
            hrows = [x for x in hist['patient_dan'].values() if 'tierbench.plain' in (x.get('purposes') or [])]
            if hrows:
                notes.append(f'{len(hrows)} history row(s) for tierbench.plain')
        else:
            if not b:
                notes.append('transaction not found on the ledger')
            else:
                if b['flag'] != 0:
                    notes.append(f'validation code {b["flag"]}')
                if b['returned'] != exp:
                    notes.append(f'ledger returned {b["returned"]!r}')
                want_event = 'ConsentRequestNearFatigue' if cid == '3' else EVENT.get(exp, '')
                if b['event'] != want_event:
                    notes.append(f'event {b["event"]!r}, expected {want_event!r}')
            if not h:
                notes.append('no history row with this transaction ID')
            else:
                if h['outcome'] != HISTORY[exp]:
                    notes.append(f'history outcome {h["outcome"]}')
                if cid in BASIS and h.get('bypassBasis') != BASIS[cid]:
                    notes.append(f'bypass basis {h.get("bypassBasis")!r}')
                consent_id = h.get('linkedConsentID') or None
            makes_consent = exp in ('ALLOW', 'MANDATORY_BYPASS')
            if makes_consent and not consent_id:
                notes.append('no linked consent')
            if not makes_consent and consent_id:
                notes.append(f'linked consent {consent_id} on a refused request')
        ok = not notes
        problems += 0 if ok else 1
        table.append({'case': cid, 'expected_tier': exp_tier, 'block': b['block'] if b else '',
                      'validation_code': b['flag'] if b else '', 'returned': b['returned'] if b else '',
                      'event': b['event'] if b else '', 'history_outcome': h['outcome'] if h else '',
                      'block_reason': h.get('blockReason', '') if h else '',
                      'bypass_basis': h.get('bypassBasis', '') if h else '',
                      'linked_consent': consent_id or '', 'result': 'PASS' if ok else 'FAIL',
                      'notes': '; '.join(notes)})
        report.append(f'case {cid:<3} {exp_tier:<18} {"PASS" if ok else "FAIL"}'
                      + (f'  ({"; ".join(notes)})' if notes else ''))
    with open(stage / 'ledger_check.csv', 'w', newline='') as f:
        w = csv.DictWriter(f, fieldnames=list(table[0]))
        w.writeheader()
        w.writerows(table)
    text = '\n'.join(['row 2.8 ledger check, read-only', *report,
                      f'RESULT: {"PASS" if problems == 0 else "FAIL"} ({problems} case(s) with problems)'])
    (stage / 'ledger_check.txt').write_text(text + '\n')
    print(text)


if __name__ == '__main__':
    main(sys.argv[1])
