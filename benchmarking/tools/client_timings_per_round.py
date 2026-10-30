#!/usr/bin/env python3
"""Pool the client-side SSI timings per Caliper round.

    python3 -I tools/client_timings_per_round.py <stage dir>

ssi-cost-under-load/workloads/_ssiCostWorkload.js prints one line per worker
per round from cleanupWorkloadModule:
  SSI_COST_ROUND round=<index> worker=<n> path=<name> sent=<n> committed=<n>
    failed=<n> sign_us=<list> build_us=<list> submit_us=<list>
This reads those lines from <stage dir>/run.log, pools the workers' raw
microsecond lists for each round, takes the round label from Caliper's
"Started round <index + 1> (<label>)" line, and writes
<stage dir>/client_timings_per_round.csv with mean, median and 95th
percentile in milliseconds for sign, build and submit-to-commit. A stage
without SSI_COST_ROUND lines writes nothing and exits 0.
"""
import csv
import re
import statistics
import sys
from pathlib import Path

ANSI = re.compile(r'\x1b\[[0-9;]*m')
ROUND = re.compile(r'\[round-orchestrator\]\s+Started round (\d+) \((.*?)\)')
LINE = re.compile(r'SSI_COST_ROUND (.*)$')
METRICS = ['sign', 'build', 'submit']


def p95(values):
    s = sorted(values)
    return s[min(len(s) - 1, max(0, round(0.95 * len(s)) - 1))]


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
        idx = int(f['round']) + 1
        e = rounds.setdefault(idx, {'path': f['path'], 'workers': 0, 'sent': 0, 'committed': 0, 'failed': 0,
                                    **{k: [] for k in METRICS}})
        e['workers'] += 1
        for k in ('sent', 'committed', 'failed'):
            e[k] += int(f[k])
        for k in METRICS:
            e[k] += [int(v) for v in f.get(f'{k}_us', '').split(',') if v]
    if not rounds:
        return
    head = ['round', 'label', 'path', 'workers', 'sent', 'committed', 'failed']
    for k in METRICS:
        head += [f'{k}_ms_mean', f'{k}_ms_median', f'{k}_ms_p95']
    with open(stage / 'client_timings_per_round.csv', 'w', newline='') as out:
        w = csv.writer(out)
        w.writerow(head)
        for idx in sorted(rounds):
            e = rounds[idx]
            row = [idx, labels.get(idx, ''), e['path'], e['workers'], e['sent'], e['committed'], e['failed']]
            for k in METRICS:
                v = e[k]
                row += ([f'{statistics.mean(v) / 1000:.3f}', f'{statistics.median(v) / 1000:.3f}', f'{p95(v) / 1000:.3f}']
                        if v else ['', '', ''])
            w.writerow(row)


if __name__ == '__main__':
    main(sys.argv[1])
