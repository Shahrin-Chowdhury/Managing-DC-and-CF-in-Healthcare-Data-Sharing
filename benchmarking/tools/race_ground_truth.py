#!/usr/bin/env python3
"""Judge every revocation race of a stage from the ledger.

    python3 -I tools/race_ground_truth.py <stage dir>

Read-only. Tier_2/revocation-access-race/workloads/revocationRaceTrial.js
prints one RACE_ROUND line per round with every trial's consent ID, request
ID, the transaction IDs of its RevokeConsent and RequestAccess, and what
Caliper reported. For each trial this reads, through the peer CLI as
Admin@org1 and compliance_admin1:
  - the block number, position in the block and validation code of both
    transactions (qscc GetBlockByTxID, decoded with configtxlator),
  - the access decision record (data_access.ListAccessDecisionsForPatient),
  - the consent's final status (consent.ListConsentsForPatient),
and puts the trial in one class:
  approved_before_revoke  access valid and approved, ordered before the revoke
  rejected_<code>         access invalidated at commit (e.g. MVCC_READ_CONFLICT)
  denied_after_revoke     access valid and denied, ordered after the revoke
  VIOLATION               access valid and approved, ordered after a valid revoke
  anomaly_<what>          anything else (missing transaction, failed revoke,
                          denied before the revoke), listed in full
It also counts trials where Caliper's report disagrees with the ledger.
Writes <stage dir>/race_trials.csv (one row per trial) and
<stage dir>/race_summary.csv (one row per offset), and prints the summary.
"""
import base64
import csv
import json
import os
import re
import subprocess
import sys
import tempfile
from collections import Counter, OrderedDict
from pathlib import Path

R = '/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric'
ORG1 = f'{R}/org1/crypto-config-ca/peerOrganizations/org1.example.com'
ORG2 = f'{R}/org2/crypto-config-ca/peerOrganizations/org2.example.com'
PATIENT = 'patient_jack'
CODES = {0: 'VALID', 10: 'ENDORSEMENT_POLICY_FAILURE', 11: 'MVCC_READ_CONFLICT', 12: 'PHANTOM_READ_CONFLICT'}
ANSI = re.compile(r'\x1b\[[0-9;]*m')
LINE = re.compile(r'RACE_ROUND round=(\d+) worker=\d+ offset=(-?\d+) trials=\d+(.*)$')
ROUND = re.compile(r'\[round-orchestrator\]\s+Started round (\d+) \((.*?)\)')


def env(org):
    base = ORG1 if org == 1 else ORG2
    user = 'Admin@org1.example.com' if org == 1 else 'compliance_admin1@org2.example.com'
    return dict(os.environ, PATH=f'{R}/bin:' + os.environ.get('PATH', ''), FABRIC_CFG_PATH=f'{R}/config',
                CORE_PEER_TLS_ENABLED='true', CORE_PEER_LOCALMSPID=f'Org{org}MSP',
                CORE_PEER_ADDRESS='localhost:17051' if org == 1 else 'localhost:19051',
                CORE_PEER_TLS_ROOTCERT_FILE=f'{base}/peers/peer0.org{org}.example.com/tls/ca.crt',
                CORE_PEER_MSPCONFIGPATH=f'{base}/users/{user}/msp')


def query(org, cc, args, hexout=False):
    cmd = ['peer', 'chaincode', 'query'] + (['--hex'] if hexout else []) + \
          ['-C', 'mychannel', '-n', cc, '-c', json.dumps({'Args': args})]
    out = subprocess.run(cmd, env=env(org), capture_output=True, text=True, timeout=300)
    if out.returncode != 0:
        return None
    return out.stdout.strip().splitlines()[-1]


blocks = {}


def locate(txid):
    """(block number, position, validation code) of a transaction, or None."""
    if not txid or txid == '-':
        return None
    for num, b in blocks.items():
        if txid in b['ids']:
            i = b['ids'].index(txid)
            return num, i, b['flags'][i]
    h = query(1, 'qscc', ['GetBlockByTxID', 'mychannel', txid], hexout=True)
    if not h:
        return None
    with tempfile.TemporaryDirectory() as d:
        pb, js = Path(d) / 'b.pb', Path(d) / 'b.json'
        pb.write_bytes(bytes.fromhex(h))
        subprocess.run(['configtxlator', 'proto_decode', '--type', 'common.Block', '--input', str(pb),
                        '--output', str(js)], env=env(1), check=True, capture_output=True)
        b = json.loads(js.read_text())
    num = int(b['header']['number'])
    ids = [x['payload']['header']['channel_header']['tx_id'] for x in b['data']['data']]
    flags = list(base64.b64decode(b['metadata']['metadata'][2]))
    blocks[num] = {'ids': ids, 'flags': flags}
    i = ids.index(txid)
    return num, i, flags[i]


def main(stage):
    stage = Path(stage)
    labels, trials = {}, []
    for raw in open(stage / 'run.log', errors='ignore'):
        line = ANSI.sub('', raw.rstrip('\n'))
        r = ROUND.search(line)
        if r:
            labels[int(r.group(1))] = r.group(2)
            continue
        m = LINE.search(line)
        if not m:
            continue
        idx, off = int(m.group(1)) + 1, int(m.group(2))
        for tok in m.group(3).split():
            if not tok.startswith('t='):
                continue
            f = tok[2:].split('|')
            trials.append({'round': idx, 'label': labels.get(idx, ''), 'offset': off, 'consentID': f[0],
                           'requestID': f[1], 'revokeTx': f[2], 'accessTx': f[3], 'createOK': f[4],
                           'revokeOK': f[5], 'accessOK': f[6], 'value': f[7]})
    if not trials:
        print('no RACE_ROUND lines')
        return
    dec = {d['requestID']: d for d in json.loads(query(2, 'data_access', ['ListAccessDecisionsForPatient', PATIENT]) or '[]')}
    con = {c['consentID']: c for c in json.loads(query(2, 'consent', ['ListConsentsForPatient', PATIENT, '']) or '[]')}
    for t in trials:
        rv, ac = locate(t['revokeTx']), locate(t['accessTx'])
        d = dec.get(t['requestID'])
        t['consent_status'] = con.get(t['consentID'], {}).get('status', 'NOT_FOUND')
        t['revoke_block'], t['revoke_pos'], t['revoke_code'] = rv if rv else ('', '', 'NOT_ON_LEDGER')
        t['access_block'], t['access_pos'], t['access_code'] = ac if ac else ('', '', 'NOT_ON_LEDGER')
        t['revoke_code'] = CODES.get(t['revoke_code'], t['revoke_code'])
        t['access_code'] = CODES.get(t['access_code'], t['access_code'])
        t['decision'] = '' if d is None else ('approved' if d.get('approved') else 'denied')
        t['reason'] = '' if d is None else d.get('reason', '')
        if t['createOK'] != '1':
            cls = 'anomaly_create_failed'
        elif t['revoke_code'] != 'VALID':
            cls = f"anomaly_revoke_{t['revoke_code']}"
        elif t['access_code'] == 'NOT_ON_LEDGER':
            cls = 'anomaly_access_not_on_ledger'
        elif t['access_code'] != 'VALID':
            cls = f"rejected_{t['access_code']}"
        else:
            before = (t['access_block'], t['access_pos']) < (t['revoke_block'], t['revoke_pos'])
            if t['decision'] == 'approved':
                cls = 'approved_before_revoke' if before else 'VIOLATION'
            elif t['decision'] == 'denied':
                cls = 'denied_after_revoke' if not before else 'anomaly_denied_before_revoke'
            else:
                cls = 'anomaly_valid_access_without_decision'
        t['class'] = cls
        ledger_ok = t['access_code'] == 'VALID'
        t['caliper_agrees'] = int((t['accessOK'] == '1') == ledger_ok)
    head = ['round', 'label', 'offset', 'consentID', 'requestID', 'class', 'revoke_block', 'revoke_pos',
            'revoke_code', 'access_block', 'access_pos', 'access_code', 'decision', 'reason',
            'consent_status', 'createOK', 'revokeOK', 'accessOK', 'value', 'caliper_agrees', 'revokeTx', 'accessTx']
    with open(stage / 'race_trials.csv', 'w', newline='') as out:
        w = csv.DictWriter(out, fieldnames=head, extrasaction='ignore')
        w.writeheader()
        w.writerows(trials)
    by = OrderedDict()
    for t in trials:
        by.setdefault((t['round'], t['label'], t['offset']), []).append(t)
    classes = sorted({t['class'] for t in trials})
    with open(stage / 'race_summary.csv', 'w', newline='') as out:
        w = csv.writer(out)
        w.writerow(['round', 'label', 'offset_ms', 'trials'] + classes + ['caliper_disagrees'])
        for (rnd, lab, off), ts in by.items():
            c = Counter(t['class'] for t in ts)
            w.writerow([rnd, lab, off, len(ts)] + [c.get(k, 0) for k in classes]
                       + [sum(1 for t in ts if not t['caliper_agrees'])])
    print(open(stage / 'race_summary.csv').read().strip())
    total = Counter(t['class'] for t in trials)
    print('TOTAL', dict(total), 'caliper_disagrees', sum(1 for t in trials if not t['caliper_agrees']))
    print('VIOLATIONS', total.get('VIOLATION', 0))
    for t in trials:
        if t['class'].startswith('anomaly') or t['class'] == 'VIOLATION':
            print('  ', t['class'], t['consentID'], t['revoke_code'], t['access_code'], t['decision'], t['reason'])


if __name__ == '__main__':
    main(sys.argv[1])
