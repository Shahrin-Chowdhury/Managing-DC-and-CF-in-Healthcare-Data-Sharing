#!/usr/bin/env python3
"""Commits per block, per round, from the ledger. Read-only.

    python3 -I tools/block_commits_per_round.py <stage dir>

Fetches every block written during the stage (channel heights before and
after the run, from RUN_PROVENANCE.txt) with qscc GetBlockByNumber, decodes
it with configtxlator, and assigns each transaction to its Caliper round by
the round index in its consent ID ("-r<index>-", 0 = the first round, as the
workloads write it). Transactions without that tag are ignored.

Per round: transactions on the ledger, valid, invalid by validation code
(11 MVCC_READ_CONFLICT, 12 PHANTOM_READ_CONFLICT, other), the blocks holding
any of the round's transactions, how many of those were full (10, the
MaxMessageCount), and how many held 0, 1 or 2 or more valid transactions of
the round. Writes <stage dir>/block_commits_per_round.csv for make_report.js.
"""
import base64
import csv
import json
import re
import subprocess
import sys
import tempfile
from collections import defaultdict
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from race_ground_truth import env, query  # noqa: E402  (same peer env and qscc helper)

MAX_MESSAGE_COUNT = 10
ANSI = re.compile(r'\x1b\[[0-9;]*m')
TAG = re.compile(r'-r(\d+)-')


def heights(stage):
    prov = (stage / 'RUN_PROVENANCE.txt').read_text()
    h = [int(x) for x in re.findall(r'channel height (?:before|after) run: "height":(\d+)', prov)]
    if len(h) != 2:
        sys.exit('RUN_PROVENANCE.txt has no before and after channel height')
    return h


def labels(stage):
    log = ANSI.sub('', (stage / 'run.log').read_text(errors='replace'))
    return {int(n): l for n, l in re.findall(r'Started round (\d+) \((.*?)\)', log)}


def block(n):
    h = query(1, 'qscc', ['GetBlockByNumber', 'mychannel', str(n)], hexout=True)
    if not h:
        sys.exit(f'block {n} could not be read')
    with tempfile.TemporaryDirectory() as d:
        pb, js = Path(d) / 'b.pb', Path(d) / 'b.json'
        pb.write_bytes(bytes.fromhex(h))
        subprocess.run(['configtxlator', 'proto_decode', '--type', 'common.Block', '--input', str(pb),
                        '--output', str(js)], env=env(1), check=True, capture_output=True)
        return json.loads(js.read_text())


def main(stage):
    stage = Path(stage).resolve()
    lo, hi = heights(stage)
    names = labels(stage)
    per_round = defaultdict(lambda: {'flags': [], 'blocks': defaultdict(lambda: [0, 0])})
    for n in range(lo, hi):
        b = block(n)
        flags = list(base64.b64decode(b['metadata']['metadata'][2]))
        size = len(b['data']['data'])
        for i, x in enumerate(b['data']['data']):
            try:
                spec = x['payload']['data']['actions'][0]['payload']['chaincode_proposal_payload']['input']['chaincode_spec']
                first = base64.b64decode(spec['input']['args'][1]).decode('utf8', 'replace')
            except (KeyError, IndexError):
                continue
            m = TAG.search(first)
            if not m:
                continue
            r = per_round[int(m.group(1)) + 1]
            r['flags'].append(flags[i])
            r['blocks'][n][0] = size
            r['blocks'][n][1] += flags[i] == 0
    rows = []
    for rnd in sorted(per_round):
        r = per_round[rnd]
        valid_per_block = [v for _, v in r['blocks'].values()]
        rows.append({
            'round': rnd, 'label': names.get(rnd, ''), 'on_ledger': len(r['flags']),
            'valid': r['flags'].count(0), 'mvcc': r['flags'].count(11), 'phantom': r['flags'].count(12),
            'other_invalid': sum(1 for f in r['flags'] if f not in (0, 11, 12)),
            'blocks': len(r['blocks']),
            'full_blocks': sum(1 for s, _ in r['blocks'].values() if s == MAX_MESSAGE_COUNT),
            'blocks_0_valid': valid_per_block.count(0), 'blocks_1_valid': valid_per_block.count(1),
            'blocks_2plus_valid': sum(1 for v in valid_per_block if v >= 2),
            'max_valid_per_block': max(valid_per_block) if valid_per_block else 0,
        })
    out = stage / 'block_commits_per_round.csv'
    with open(out, 'w', newline='') as f:
        w = csv.DictWriter(f, fieldnames=list(rows[0]))
        w.writeheader()
        w.writerows(rows)
    print(f'blocks {lo} to {hi - 1}, wrote {out}')
    for row in rows:
        print(','.join(str(v) for v in row.values()))


if __name__ == '__main__':
    main(sys.argv[1])
