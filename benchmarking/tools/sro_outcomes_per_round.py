#!/usr/bin/env python3
"""Fatigue outcomes per Caliper round, with failure types (row 2.7).

    python3 -I tools/sro_outcomes_per_round.py <stage dir>

Tier_2/standing-rule-overhead/workloads/_sroWorkload.js prints one line per
worker per round from cleanupWorkloadModule:
  SRO_ROUND round=<index> worker=<n> arm=<arm> sent=<n> committed=<n>
    failed=<n> tier_<TIER>=<n> ...
This sums the workers per round, adds the failure types of the round from
Caliper's own error lines (placed by the "Started round" / "Finished round"
window, classified as in tools/failures_per_round.py), takes the round label
from Caliper's "Started round" line, and writes
<stage dir>/sro_outcomes_per_round.csv. A stage without SRO_ROUND lines writes
nothing and exits 0.
"""
import csv
import re
import sys
from pathlib import Path

ANSI = re.compile(r'\x1b\[[0-9;]*m')
ROUND = re.compile(r'\[round-orchestrator\]\s+(Started|Finished) round (\d+) \((.*?)\)')
LINE = re.compile(r'SRO_ROUND (.*)$')
FAIL = re.compile(r'Failed to perform submit transaction \[(\w+)\].*?with error: (.*)$')
COUNTS = ['sent', 'committed', 'failed']
TYPES = ['mvcc', 'phantom', 'endorsement', 'timeout', 'other']
TIERS = ['ALLOW', 'AUTO_APPROVED', 'BLOCKED_COOLDOWN', 'BLACKLISTED', 'MANDATORY_BYPASS', 'CREATED', 'UNKNOWN']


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
            idx = int(f['round']) + 1
            e = rows.setdefault(idx, {'arm': f['arm'], 'workers': 0, **{k: 0 for k in COUNTS + TIERS}})
            e['workers'] += 1
            for k in COUNTS:
                e[k] += int(f.get(k, 0))
            for k, v in f.items():
                if k.startswith('tier_'):
                    t = k[5:]
                    e[t if t in TIERS else 'UNKNOWN'] += int(v)
            continue
        fm = FAIL.search(line)
        if fm and current is not None:
            t = types.setdefault(current, {k: 0 for k in TYPES})
            t[classify(fm.group(2))] += 1
    if not rows:
        return
    with open(stage / 'sro_outcomes_per_round.csv', 'w', newline='') as out:
        w = csv.writer(out)
        w.writerow(['round', 'label', 'arm', 'workers'] + COUNTS + [t.lower() for t in TIERS] + TYPES)
        for idx in sorted(rows):
            e = rows[idx]
            t = types.get(idx, {k: 0 for k in TYPES})
            w.writerow([idx, labels.get(idx, ''), e['arm'], e['workers']] + [e[k] for k in COUNTS]
                       + [e[k] for k in TIERS] + [t[k] for k in TYPES])


if __name__ == '__main__':
    main(sys.argv[1])
