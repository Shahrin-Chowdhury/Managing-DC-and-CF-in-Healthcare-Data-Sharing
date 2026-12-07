#!/usr/bin/env python3
"""B2 ledger check. Read only: qscc and peer queries, no invoke.

    python3 -I Additional_benchmark/access-refusal-coverage/readback_b2.py <functional dir>

For every case in <functional>/cases.csv:
  committed case  block and validation code of its txid (qscc GetBlockByTxID,
                  decoded with configtxlator, reusing tools/tier_ground_truth.block_of),
                  and its decision record (data_access.GetAccessDecision as a query by
                  compliance_admin1; a query writes no read-audit row, DA:234-248)
  GRANTED         VALID, approved true, invoker = caller
  DENIED          VALID, approved false, reason = the expected reason, overrideUsed false,
                  invoker = caller
  ERROR           no txid, and the requestID has no decision of its own
                  ("decision not found"); for case 2, whose requestID is C0's,
                  C0's record must be unchanged (still the record C0 wrote)
Writes <functional>/ledger_check.txt and ledger_check.csv and prints the summary.
"""
import csv
import json
import subprocess
import sys
from pathlib import Path

sys.dont_write_bytecode = True   # never write __pycache__ into Last_benchmarking/tools
WS = Path(__file__).resolve().parents[2]          # Last_benchmarking
sys.path.insert(0, str(WS / 'tools'))
from race_ground_truth import env  # noqa: E402
from tier_ground_truth import block_of  # noqa: E402

CODES = {0: 'VALID', 10: 'ENDORSEMENT_POLICY_FAILURE', 11: 'MVCC_READ_CONFLICT', 12: 'PHANTOM_READ_CONFLICT'}


def decision(request_id):
    """(record dict or None, error text)"""
    cmd = ['peer', 'chaincode', 'query', '-C', 'mychannel', '-n', 'data_access',
           '-c', json.dumps({'Args': ['GetAccessDecision', request_id]})]
    p = subprocess.run(cmd, env=env(2), capture_output=True, text=True, timeout=120)
    if p.returncode != 0:
        return None, (p.stderr.strip().splitlines() or [''])[-1]
    return json.loads(p.stdout.strip().splitlines()[-1]), ''


def main(fdir):
    fdir = Path(fdir).resolve()
    cases = list(csv.DictReader(open(fdir / 'cases.csv', newline='')))
    c0 = next((c for c in cases if c['case'] == 'C0'), None)
    c0_block = block_of(c0['txid']) if c0 and c0['txid'] else None
    table, problems = [], 0
    for c in cases:
        kind, want, notes = c['expected_kind'], c['expected_text'], []
        rec, err = decision(c['requestID'])
        row = {'case': c['case'], 'expected_kind': kind, 'txid': c['txid'], 'block': '', 'validation': '',
               'approved': '', 'reason': '', 'overrideUsed': '', 'invoker': '', 'invokerRole': '', 'notes': ''}
        if kind in ('GRANTED', 'DENIED'):
            b = block_of(c['txid']) if c['txid'] else None
            if not b:
                notes.append('transaction not found on the ledger')
            else:
                row['block'], row['validation'] = b['block'], CODES.get(b['flag'], b['flag'])
                if b['flag'] != 0:
                    notes.append(f"validation {row['validation']}")
            if rec is None:
                notes.append(f'no decision record ({err})')
            else:
                row.update(approved=rec.get('approved'), reason=rec.get('reason'), overrideUsed=rec.get('overrideUsed'),
                           invoker=rec.get('invokerEnrollmentID'), invokerRole=rec.get('invokerRole'))
                if rec.get('approved') is not (kind == 'GRANTED'):
                    notes.append(f"approved={rec.get('approved')}")
                if kind == 'DENIED' and rec.get('reason') != want:
                    notes.append(f"reason '{rec.get('reason')}' not '{want}'")
                if rec.get('overrideUsed'):
                    notes.append('overrideUsed true')
                if (rec.get('invokerEnrollmentID') or '').lower() != c['caller'].lower():
                    notes.append(f"invoker {rec.get('invokerEnrollmentID')} not {c['caller']}")
        else:  # ERROR
            if c['txid']:
                notes.append('an ERROR case has a txid')
            if want not in c['payload']:
                notes.append(f"error text does not contain '{want}'")
            if c['case'] == '2':
                # same requestID as C0: the record must still be C0's, written in C0's block
                if rec is None or rec.get('approved') is not True or (rec.get('invokerEnrollmentID') or '').lower() != 'dr_smith':
                    notes.append("C0's record changed or missing")
                row.update(approved=rec and rec.get('approved'), reason=rec and rec.get('reason'),
                           invoker=rec and rec.get('invokerEnrollmentID'))
                row['block'] = c0_block['block'] if c0_block else ''
            elif rec is not None:
                notes.append('a decision record exists for an ERROR case')
            elif 'decision not found' not in err:
                notes.append(f'unexpected query error: {err}')
        row['notes'] = '; '.join(notes)
        row['result'] = 'FAIL' if notes or c['result'] != 'PASS' else 'PASS'
        problems += row['result'] == 'FAIL'
        table.append(row)

    with open(fdir / 'ledger_check.csv', 'w', newline='') as f:
        w = csv.DictWriter(f, fieldnames=list(table[0]))
        w.writeheader()
        w.writerows(table)
    lines = ['B2 access refusal coverage, ledger check, read only']
    for r in table:
        lines.append(f"case {r['case']:<3} {r['expected_kind']:<8} block {str(r['block']):<7} "
                     f"{str(r['validation']):<6} approved={r['approved']!s:<5} {r['result']}  {r['reason'] or ''}"
                     + (f"  [{r['notes']}]" if r['notes'] else ''))
    lines.append(f"RESULT: {'PASS' if problems == 0 else 'FAIL'} ({problems} case(s) with problems)")
    (fdir / 'ledger_check.txt').write_text('\n'.join(lines) + '\n')
    print('\n'.join(lines))


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: readback_b2.py <functional dir>')
    main(sys.argv[1])
