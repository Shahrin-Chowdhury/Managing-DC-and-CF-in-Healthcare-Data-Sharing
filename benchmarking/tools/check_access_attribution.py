#!/usr/bin/env python3
"""Check that every decision a stage wrote belongs to the right patient.

    python3 -I tools/check_access_attribution.py <stage dir> <requestID prefix> \
        <patient>=<requester>[,<referenceID>,<decisionID>] ...

Read-only. Queries data_access.ListAccessDecisionsForPatient as
compliance_admin1 for each patient, keeps the decisions whose requestID
starts with the prefix and whose timestamp falls inside the stage's
launched to ended window (RUN_PROVENANCE.txt), and checks each one:
the record's patientID is the patient queried, the requestID names that
patient, the requester is that patient's own requester, the decision was
approved, and, when given, the referenceID and emergencyDecisionRequestID
are that patient's own. Writes <stage dir>/attribution_check.txt with the
counts per patient and every mismatch, and compares the counts with
access_outcomes_per_round.csv.
"""
import csv
import json
import os
import subprocess
import sys
from collections import Counter
from datetime import datetime
from pathlib import Path

R = '/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric'
ORG2 = f'{R}/org2/crypto-config-ca/peerOrganizations/org2.example.com'


def query(patient):
    env = dict(os.environ,
               PATH=f'{R}/bin:' + os.environ.get('PATH', ''), FABRIC_CFG_PATH=f'{R}/config',
               CORE_PEER_TLS_ENABLED='true', CORE_PEER_LOCALMSPID='Org2MSP',
               CORE_PEER_ADDRESS='localhost:19051',
               CORE_PEER_TLS_ROOTCERT_FILE=f'{ORG2}/peers/peer0.org2.example.com/tls/ca.crt',
               CORE_PEER_MSPCONFIGPATH=f'{ORG2}/users/compliance_admin1@org2.example.com/msp')
    ctor = json.dumps({'Args': ['ListAccessDecisionsForPatient', patient]})
    out = subprocess.run(['peer', 'chaincode', 'query', '-C', 'mychannel', '-n', 'data_access', '-c', ctor],
                         env=env, capture_output=True, text=True, timeout=300)
    if out.returncode != 0:
        raise SystemExit(f'query failed for {patient}: {out.stderr.strip()[-300:]}')
    return json.loads(out.stdout.strip().splitlines()[-1])


def window(stage):
    prov = {}
    for line in open(stage / 'RUN_PROVENANCE.txt'):
        if ':' in line:
            k, v = line.split(':', 1)
            prov[k.strip()] = v.strip()
    ts = lambda s: int(datetime.strptime(s.rsplit(' ', 1)[0], '%Y-%m-%d %H:%M:%S').timestamp())
    return ts(prov['launched']), ts(prov['ended'])


def main(stage, prefix, specs):
    stage = Path(stage)
    start, end = window(stage)
    lines, total_bad = [f'attribution check, {datetime.now():%Y-%m-%d %H:%M:%S}, read-only',
                        f'stage window {start} to {end}, requestID prefix {prefix}'], 0
    found = {}
    for spec in specs:
        patient, rest = spec.split('=', 1)
        parts = rest.split(',')
        requester = parts[0]
        ref = parts[1] if len(parts) > 1 else None
        dec = parts[2] if len(parts) > 2 else None
        recs = [d for d in query(patient)
                if d.get('requestID', '').startswith(prefix) and start <= int(d.get('timestamp', 0)) <= end]
        bad = []
        for d in recs:
            why = []
            if d.get('patientID') != patient:
                why.append(f"patientID {d.get('patientID')}")
            if patient not in d['requestID']:
                why.append('requestID names another patient')
            if d.get('requesterID') != requester:
                why.append(f"requester {d.get('requesterID')}")
            if not d.get('approved'):
                why.append(f"not approved: {d.get('reason')}")
            if ref is not None and d.get('referenceID') != ref:
                why.append(f"referenceID {d.get('referenceID')}")
            if dec is not None and d.get('emergencyDecisionRequestID') != dec:
                why.append(f"decision {d.get('emergencyDecisionRequestID')}")
            if why:
                bad.append(f"  {d['requestID']}: {'; '.join(why)}")
        found[patient] = len(recs)
        total_bad += len(bad)
        kinds = Counter((d.get('reason'), d.get('overrideUsed'), d.get('lawfulBasis')) for d in recs)
        lines.append(f'{patient}: {len(recs)} decisions, {len(bad)} mismatches')
        lines += [f'  reason={k[0]!r} overrideUsed={k[1]} lawfulBasis={k[2]}: {n}' for k, n in kinds.items()]
        lines += bad[:50]
    acc = stage / 'access_outcomes_per_round.csv'
    if acc.exists():
        committed = Counter()
        for r in csv.DictReader(open(acc)):
            committed[r['path']] += int(r['committed'])
        for p, n in found.items():
            lines.append(f'{p}: workload counted {committed.get(p, 0)} committed, ledger holds {n}'
                         + ('' if committed.get(p, 0) == n else '  MISMATCH'))
            if committed.get(p, 0) != n:
                total_bad += 1
    lines.append(f'RESULT: {"PASS" if total_bad == 0 else "FAIL"} ({total_bad} problems)')
    (stage / 'attribution_check.txt').write_text('\n'.join(lines) + '\n')
    print('\n'.join(lines))


if __name__ == '__main__':
    main(sys.argv[1], sys.argv[2], sys.argv[3:])
