#!/usr/bin/env python3
"""Count failed transactions per Caliper round, by failure type.

    python3 -I tools/failures_per_round.py <stage dir>

Caliper 0.4.2's v2 gateway connector does not put the error text on the
status it returns (fabric-gateway.js:503); it logs one line per failure:
  "Failed to perform submit transaction [<fn>] using arguments [...], with error: ..."
This reads those lines from <stage dir>/run.log, places each in the round
whose "Started round" / "Finished round" window contains it, and writes
<stage dir>/failures_per_round.csv. Rounds with no failure are listed with
zeros, so the file always has one row per round.

Types: mvcc (MVCC_READ_CONFLICT), phantom (PHANTOM_READ_CONFLICT),
endorsement (ENDORSEMENT_POLICY_FAILURE, no valid responses), timeout,
other. The first "other" message of each round is kept as a sample.
"""
import csv
import re
import sys
from datetime import datetime
from pathlib import Path

ANSI = re.compile(r'\x1b\[[0-9;]*m')
STAMP = re.compile(r'^(\d{4}\.\d{2}\.\d{2}-\d{2}:\d{2}:\d{2}\.\d{3})\s')
ROUND = re.compile(r'\[round-orchestrator\]\s+(Started|Finished) round (\d+) \((.*?)\)')
FAIL = re.compile(r'Failed to perform (submit|query) transaction \[(\w+)\].*?with error: (.*)$')
TYPES = ['mvcc', 'phantom', 'endorsement', 'timeout', 'other']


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


def ms(stamp):
    return datetime.strptime(stamp, '%Y.%m.%d-%H:%M:%S.%f').timestamp() * 1000


def main(stage):
    stage = Path(stage)
    rounds, fails = {}, []
    for raw in open(stage / 'run.log', errors='ignore'):
        line = ANSI.sub('', raw.rstrip('\n'))
        s = STAMP.match(line)
        if not s:
            continue
        t = ms(s.group(1))
        r = ROUND.search(line)
        if r:
            kind, num, label = r.groups()
            entry = rounds.setdefault(int(num), {'label': label})
            entry['start' if kind == 'Started' else 'end'] = t
            continue
        f = FAIL.search(line)
        if f:
            fails.append((t, classify(f.group(3)), f.group(3)[:300]))

    out = stage / 'failures_per_round.csv'
    with open(out, 'w', newline='') as fh:
        w = csv.writer(fh)
        w.writerow(['round', 'label', 'failed'] + TYPES + ['other_sample'])
        for num in sorted(rounds):
            r = rounds[num]
            if 'start' not in r:
                continue
            end = r.get('end', float('inf'))
            inside = [f for f in fails if r['start'] <= f[0] <= end]
            counts = {k: sum(1 for f in inside if f[1] == k) for k in TYPES}
            sample = next((f[2] for f in inside if f[1] == 'other'), '')
            w.writerow([num, r['label'], len(inside)] + [counts[k] for k in TYPES] + [sample])
    print(f'wrote {out} ({len(fails)} failures in log)')


if __name__ == '__main__':
    main(sys.argv[1])
