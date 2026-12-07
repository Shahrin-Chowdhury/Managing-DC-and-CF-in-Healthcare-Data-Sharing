#!/usr/bin/env python3
"""B1 ledger check. Read only: peer queries as compliance_admin1, no invoke.

    python3 -I Additional_benchmark/auto-approval-retry/readback_b1.py <run dir>

Reads <run>/requests.csv (one row per attempt) and the request history of
patient_bob and patient_jack (consent.ListRequestHistoryForPatient, the query
tools/tier_ground_truth.py uses). A history row's historyID is the transaction
ID that wrote it (consent_chaincode.go:4093), so each attempt can be matched.

Checks:
  every VALID attempt     has its history row, outcome APPROVED, linkedConsentID = its consentID
  every failed attempt    has no history row (an invalidated transaction writes nothing)
  every consentID         has at most one history row, so a retry never approved twice
  per round               committed on the ledger = committed reported by the client
Timeouts are resolved here: a TIMEOUT attempt with a history row did commit.
Writes <run>/ledger_check.txt and prints it.
"""
import csv
import json
import sys
from collections import Counter, defaultdict
from pathlib import Path

sys.dont_write_bytecode = True   # never write __pycache__ into Last_benchmarking/tools
WS = Path(__file__).resolve().parents[2]          # Last_benchmarking
sys.path.insert(0, str(WS / 'tools'))
from race_ground_truth import query  # noqa: E402  (peer env as Admin@org1 / compliance_admin1@org2)

PATIENTS = ('patient_bob', 'patient_jack')


def main(run):
    run = Path(run).resolve()
    attempts = list(csv.DictReader(open(run / 'requests.csv', newline='')))
    hist = {}
    for p in PATIENTS:
        out = query(2, 'consent', ['ListRequestHistoryForPatient', p])
        if out is None:
            sys.exit(f'query ListRequestHistoryForPatient {p} failed')
        hist.update({h['historyID']: h for h in json.loads(out or '[]')})
    mine = {cid for cid in (a['consentID'] for a in attempts)}
    rows_per_consent = Counter(h.get('linkedConsentID') for h in hist.values() if h.get('linkedConsentID') in mine)

    problems = []
    per_round = defaultdict(lambda: Counter())
    timeouts_committed = 0
    for a in attempts:
        h = hist.get(a['txid'])
        rnd = a['round_label']
        if a['code'] == 'VALID':
            per_round[rnd]['client_committed'] += 1
            if not h:
                problems.append(f"{a['txid']} VALID at the client but no history row")
            elif h.get('outcome') != 'APPROVED' or h.get('linkedConsentID') != a['consentID']:
                problems.append(f"{a['txid']} history outcome={h.get('outcome')} linked={h.get('linkedConsentID')}")
            else:
                per_round[rnd]['ledger_committed'] += 1
        elif h:
            if a['code'] == 'TIMEOUT':
                timeouts_committed += 1
                per_round[rnd]['ledger_committed'] += 1
                per_round[rnd]['timeout_but_committed'] += 1
            else:
                problems.append(f"{a['txid']} {a['code']} at the client but a history row exists")
    dup = [c for c, n in rows_per_consent.items() if n > 1]
    for c in dup:
        problems.append(f'{c} has {rows_per_consent[c]} history rows')

    lines = [f'B1 ledger check, read only, {run.name}',
             f'attempts in requests.csv: {len(attempts)}',
             f'consentIDs: {len(mine)}, with a history row: {len(rows_per_consent)}, with more than one: {len(dup)}',
             f'timed out at the client but committed: {timeouts_committed}', '',
             'round           client_committed  ledger_committed']
    for rnd, c in per_round.items():
        lines.append(f"{rnd:<15} {c['client_committed']:>16}  {c['ledger_committed']:>16}")
    lines += [''] + (problems[:50] or ['no problems'])
    lines.append(f"RESULT: {'PASS' if not problems else 'FAIL'} ({len(problems)} problem(s))")
    (run / 'ledger_check.txt').write_text('\n'.join(lines) + '\n')
    print('\n'.join(lines))


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit('usage: readback_b1.py <run dir>')
    main(sys.argv[1])
