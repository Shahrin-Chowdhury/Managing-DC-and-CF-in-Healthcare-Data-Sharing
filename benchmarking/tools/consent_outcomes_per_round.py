#!/usr/bin/env python3
"""Consent-creation outcomes per Caliper round and patient, with failure types.

    python3 -I tools/consent_outcomes_per_round.py <stage dir>

Tier_2/concurrent-multipatient-consent/workloads/_cmccWorkload.js prints one
line per worker per round from cleanupWorkloadModule:
  CONSENT_ROUND round=<index> worker=<n> path=<patient> arm=<single|multi>
    sent=<n> committed=<n> failed=<n>
Caliper 0.4.2's gateway connector logs one line per failed transaction
(fabric-gateway.js:503):
  "Failed to perform submit transaction [CreateConsent] using arguments
   [<consentID>,<patientID>,...], with error: ..."
This reads both from <stage dir>/run.log. The counts come from the
CONSENT_ROUND lines; each failure line is placed in its round by the
"Started round" / "Finished round" window, attributed to a patient by the
second argument, and classified with the same types as
tools/failures_per_round.py. Writes <stage dir>/consent_outcomes_per_round.csv
with one row per round and patient. A stage without CONSENT_ROUND lines
writes nothing and exits 0.
"""
import csv
import re
import sys
from pathlib import Path

ANSI = re.compile(r'\x1b\[[0-9;]*m')
STAMP = re.compile(r'^(\d{4}\.\d{2}\.\d{2}-\d{2}:\d{2}:\d{2}\.\d{3})\s')
ROUND = re.compile(r'\[round-orchestrator\]\s+(Started|Finished) round (\d+) \((.*?)\)')
LINE = re.compile(r'CONSENT_ROUND (.*)$')
FAIL = re.compile(r'Failed to perform submit transaction \[CreateConsent\] using arguments \[([^,\]]*),([^,\]]*),.*?with error: (.*)$')
COUNTS = ['sent', 'committed', 'failed']
TYPES = ['mvcc', 'phantom', 'endorsement', 'timeout', 'other']


# Same classification as tools/failures_per_round.py (python -I cannot
# import it from this directory, so it is repeated here).
def classify(msg):
    if 'MVCC_READ_CONFLICT' in msg:
        return 'mvcc'
    if 'PHANTOM_READ_CONFLICT' in msg:
        return 'phantom'
    if 'ENDORSEMENT_POLICY_FAILURE' in msg or 'No valid responses' in msg:
        return 'endorsement'
    if re.search(r'timeout|timed out|deadline', msg, re.I):
        return 'timeout'
    return 'other'


def main(stage):
    stage = Path(stage)
    labels, rows, types = {}, {}, {}
    current = None
    for raw in open(stage / 'run.log', errors='ignore'):
        line = ANSI.sub('', raw.rstrip('\n'))
        r = ROUND.search(line)
        if r:
            idx = int(r.group(2))
            labels[idx] = r.group(3)
            current = idx if r.group(1) == 'Started' else None
            continue
        m = LINE.search(line)
        if m:
            f = dict(kv.split('=', 1) for kv in m.group(1).split())
            key = (int(f['round']) + 1, f['path'])
            e = rows.setdefault(key, {'arm': f['arm'], 'workers': 0, **{k: 0 for k in COUNTS}})
            e['workers'] += 1
            for k in COUNTS:
                e[k] += int(f.get(k, 0))
            continue
        fm = FAIL.search(line)
        if fm and current is not None:
            t = types.setdefault((current, fm.group(2).strip()), {k: 0 for k in TYPES})
            t[classify(fm.group(3))] += 1
    if not rows:
        return
    with open(stage / 'consent_outcomes_per_round.csv', 'w', newline='') as out:
        w = csv.writer(out)
        w.writerow(['round', 'label', 'patient', 'arm', 'workers'] + COUNTS + TYPES)
        for idx, patient in sorted(rows):
            e = rows[(idx, patient)]
            t = types.get((idx, patient), {k: 0 for k in TYPES})
            w.writerow([idx, labels.get(idx, ''), patient, e['arm'], e['workers']]
                       + [e[k] for k in COUNTS] + [t[k] for k in TYPES])


if __name__ == '__main__':
    main(sys.argv[1])
