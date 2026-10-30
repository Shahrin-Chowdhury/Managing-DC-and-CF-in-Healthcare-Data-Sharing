#!/usr/bin/env python3
"""Summarise docker_stats.csv per Caliper round.

    python3 -I resource_per_round.py <stage dir>

Reads <stage dir>/docker_stats.csv (written by run_stage.sh, one row per
container per docker stats sample) and the round boundaries in
<stage dir>/run.log ("Started round N (label)" and "Finished round N (label)"
lines from Caliper's round-orchestrator). Writes
<stage dir>/resource_per_round.csv with one row per round per container.

Columns
  cpu_avg_pct, cpu_max_pct   docker stats CPU %, where 100 means one full core
  mem_avg_mib, mem_max_mib   container memory in use
  net_in_mb, net_out_mb      network traffic during the round (last sample
  disk_read_mb, disk_write_mb   minus first sample, since docker reports totals)

A round's window runs from its "Started round" line to its "Finished round"
line, so it includes the workload's untimed initialisation. Samples are
about 2 s apart, because one docker stats read of 25 containers takes about
2 s on this host. A round with fewer than two samples gets empty traffic and
disk columns rather than a misleading zero.
"""
import csv
import re
import sys
from datetime import datetime
from pathlib import Path

UNITS = {
    'b': 1, 'kb': 1e3, 'mb': 1e6, 'gb': 1e9, 'tb': 1e12,
    'kib': 1024, 'mib': 1024 ** 2, 'gib': 1024 ** 3, 'tib': 1024 ** 4,
}


def to_bytes(text):
    m = re.fullmatch(r'\s*([0-9.]+)\s*([a-zA-Z]+)\s*', text)
    if not m:
        return None
    return float(m.group(1)) * UNITS[m.group(2).lower()]


def pair(text):
    a, _, b = text.partition('/')
    return to_bytes(a), to_bytes(b)


def log_ms(stamp):
    return datetime.strptime(stamp, '%Y.%m.%d-%H:%M:%S.%f').timestamp() * 1000


def rounds(log_path):
    ansi = re.compile(r'\x1b\[[0-9;]*m')
    line_re = re.compile(r'^(\S+)\s.*\[round-orchestrator\]\s+(Started|Finished) round (\d+) \((.*?)\)')
    out = {}
    for line in open(log_path, errors='ignore'):
        m = line_re.match(ansi.sub('', line))
        if not m:
            continue
        stamp, kind, num, label = m.groups()
        r = out.setdefault(int(num), {'label': label})
        r['start' if kind == 'Started' else 'end'] = log_ms(stamp)
    return [dict(round=n, **r) for n, r in sorted(out.items()) if 'start' in r and 'end' in r]


def main(stage):
    stage = Path(stage)
    samples = []
    with open(stage / 'docker_stats.csv') as f:
        for row in csv.DictReader(f):
            mem, _ = pair(row['mem_usage'])
            net_in, net_out = pair(row['net_io'])
            disk_r, disk_w = pair(row['block_io'])
            samples.append({
                'ms': float(row['epoch_ms']), 'name': row['container'],
                'cpu': float(row['cpu_pct'].rstrip('%')),
                'mem': mem, 'net_in': net_in, 'net_out': net_out,
                'disk_r': disk_r, 'disk_w': disk_w,
            })

    fields = ['round', 'label', 'container', 'samples', 'cpu_avg_pct', 'cpu_max_pct',
              'mem_avg_mib', 'mem_max_mib', 'net_in_mb', 'net_out_mb',
              'disk_read_mb', 'disk_write_mb']
    with open(stage / 'resource_per_round.csv', 'w', newline='') as f:
        w = csv.DictWriter(f, fieldnames=fields)
        w.writeheader()
        for r in rounds(stage / 'run.log'):
            inside = [s for s in samples if r['start'] <= s['ms'] <= r['end']]
            for name in sorted({s['name'] for s in inside}):
                ss = sorted((s for s in inside if s['name'] == name), key=lambda s: s['ms'])
                cpu = [s['cpu'] for s in ss]
                mem = [s['mem'] for s in ss if s['mem'] is not None]

                def delta(key):
                    if len(ss) < 2 or ss[0][key] is None or ss[-1][key] is None:
                        return ''
                    return round((ss[-1][key] - ss[0][key]) / 1e6, 3)

                w.writerow({
                    'round': r['round'], 'label': r['label'], 'container': name,
                    'samples': len(ss),
                    'cpu_avg_pct': round(sum(cpu) / len(cpu), 2),
                    'cpu_max_pct': round(max(cpu), 2),
                    'mem_avg_mib': round(sum(mem) / len(mem) / 1024 ** 2, 1) if mem else '',
                    'mem_max_mib': round(max(mem) / 1024 ** 2, 1) if mem else '',
                    'net_in_mb': delta('net_in'), 'net_out_mb': delta('net_out'),
                    'disk_read_mb': delta('disk_r'), 'disk_write_mb': delta('disk_w'),
                })
    print(f'wrote {stage / "resource_per_round.csv"}')


if __name__ == '__main__':
    main(sys.argv[1])
