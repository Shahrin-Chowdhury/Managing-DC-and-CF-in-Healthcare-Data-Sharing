#!/usr/bin/env python3
"""Pool the access outcomes of the Tier 2 RequestAccess workloads per round.

    python3 -I tools/access_outcomes_per_round.py <stage dir>

The workloads print one line per worker per round from cleanupWorkloadModule:
  EPSL_ROUND round=<index> worker=<n> path=<name> sent=<n> committed=<n>
    failed=<n> approved=<n> denied=<n> unknown=<n>
(Tier_2/emergency-vs-standard-latency), or the same fields after
ACCESS_ROUND (Tier_2/concurrent-critical-access and later), where path is
the patient the worker is bound to.
This reads those lines from <stage dir>/run.log, sums the workers that share
a round and a path, takes the round label from Caliper's "Started round
<index + 1> (<label>)" line, and writes
<stage dir>/access_outcomes_per_round.csv with one row per round and path.
A refused access commits, so Caliper counts it as a success; approved and
denied here come from the value RequestAccess returned. A stage without
such lines writes nothing and exits 0.
"""
import csv
import re
import sys
from pathlib import Path

ANSI = re.compile(r'\x1b\[[0-9;]*m')
ROUND = re.compile(r'\[round-orchestrator\]\s+Started round (\d+) \((.*?)\)')
LINE = re.compile(r'(?:EPSL|ACCESS)_ROUND (.*)$')
COUNTS = ['sent', 'committed', 'failed', 'approved', 'denied', 'unknown']


def main(stage):
    stage = Path(stage)
    labels, rounds = {}, {}
    for raw in open(stage / 'run.log', errors='ignore'):
        line = ANSI.sub('', raw.rstrip('\n'))
        r = ROUND.search(line)
        if r:
            labels[int(r.group(1))] = r.group(2)
            continue
        m = LINE.search(line)
        if not m:
            continue
        f = dict(kv.split('=', 1) for kv in m.group(1).split())
        key = (int(f['round']) + 1, f['path'])
        e = rounds.setdefault(key, {'workers': 0, **{k: 0 for k in COUNTS}})
        e['workers'] += 1
        for k in COUNTS:
            e[k] += int(f.get(k, 0))
    if not rounds:
        return
    with open(stage / 'access_outcomes_per_round.csv', 'w', newline='') as out:
        w = csv.writer(out)
        w.writerow(['round', 'label', 'path', 'workers'] + COUNTS)
        for idx, path in sorted(rounds):
            e = rounds[(idx, path)]
            w.writerow([idx, labels.get(idx, ''), path, e['workers']] + [e[k] for k in COUNTS])


if __name__ == '__main__':
    main(sys.argv[1])
