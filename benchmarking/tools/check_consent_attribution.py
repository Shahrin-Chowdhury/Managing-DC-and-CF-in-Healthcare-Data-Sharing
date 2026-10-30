#!/usr/bin/env python3
"""Check that every consent a stage created belongs to the right pair.

    python3 -I tools/check_consent_attribution.py <stage dir> <consentID prefix> \
        <patient>=<requester> ...

<requester> ending in "*" is a prefix: patient_bob=cmcc_a_* accepts every
requester whose ID starts with cmcc_a_ (Tier_2/concurrent-multipatient-consent
advance2, where each patient has many requesters). Read-only. Queries consent.ListConsentsForPatient as compliance_admin1 for
each patient, keeps the consents whose ID starts with the prefix and whose
createdAt falls inside the stage's launched to ended window
(RUN_PROVENANCE.txt), and checks each one: the record's patientID is the
patient queried, the consent ID names that patient, the requester is that
patient's own requester, and the status matches the arm named in the
consent ID: single -> ACTIVE; multi -> PENDING or SUPERSEDED, because each
PENDING consent the patient creates supersedes the pair's earlier PENDING
consent with the same request (supersedeConflictingConsents,
consent_chaincode.go:5469). So each (patient, requester) pair that created
multi consents in this stage must hold exactly one still PENDING, which is
checked too (with one requester per patient this is one per patient). Writes
<stage dir>/attribution_check.txt with the counts per patient and arm and
every mismatch, and compares the counts with consent_outcomes_per_round.csv.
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
EXPECTED = {'single': {'ACTIVE'}, 'multi': {'PENDING', 'SUPERSEDED'}}


def query(patient):
    env = dict(os.environ,
               PATH=f'{R}/bin:' + os.environ.get('PATH', ''), FABRIC_CFG_PATH=f'{R}/config',
               CORE_PEER_TLS_ENABLED='true', CORE_PEER_LOCALMSPID='Org2MSP',
               CORE_PEER_ADDRESS='localhost:19051',
               CORE_PEER_TLS_ROOTCERT_FILE=f'{ORG2}/peers/peer0.org2.example.com/tls/ca.crt',
               CORE_PEER_MSPCONFIGPATH=f'{ORG2}/users/compliance_admin1@org2.example.com/msp')
    ctor = json.dumps({'Args': ['ListConsentsForPatient', patient, '']})
    out = subprocess.run(['peer', 'chaincode', 'query', '-C', 'mychannel', '-n', 'consent', '-c', ctor],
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


def arm_of(consent_id, prefix):
    return consent_id[len(prefix):].split('-', 1)[0]


def main(stage, prefix, specs):
    stage = Path(stage)
    start, end = window(stage)
    lines, total_bad = [f'consent attribution check, {datetime.now():%Y-%m-%d %H:%M:%S}, read-only',
                        f'stage window {start} to {end}, consentID prefix {prefix}'], 0
    found = Counter()
    for spec in specs:
        patient, requester = spec.split('=', 1)
        recs = [c for c in query(patient)
                if c.get('consentID', '').startswith(prefix) and start <= int(c.get('createdAt', 0)) <= end]
        bad = []
        for c in recs:
            why = []
            arm = arm_of(c['consentID'], prefix)
            if c.get('patientID') != patient:
                why.append(f"patientID {c.get('patientID')}")
            if f'-{patient}-' not in c['consentID']:
                why.append('consent ID names another patient')
            rq = c.get('requesterID', '')
            if not (rq.startswith(requester[:-1]) if requester.endswith('*') else rq == requester):
                why.append(f"requester {rq}")
            elif f'-{rq}-' not in c['consentID'] and requester.endswith('*'):
                why.append('consent ID names another requester')
            if c.get('status') not in EXPECTED.get(arm, set()):
                why.append(f"status {c.get('status')} for arm {arm}")
            if why:
                bad.append(f"  {c['consentID']}: {'; '.join(why)}")
            found[(patient, arm)] += 1
        kinds = Counter((arm_of(c['consentID'], prefix), c.get('status')) for c in recs)
        per_pair = Counter()
        for c in recs:
            if arm_of(c['consentID'], prefix) == 'multi':
                per_pair[c.get('requesterID')] += 0
                if c.get('status') == 'PENDING':
                    per_pair[c.get('requesterID')] += 1
        wrong = {rq: n for rq, n in per_pair.items() if n != 1}
        if wrong:
            bad.append(f"  {len(wrong)} of {len(per_pair)} pairs do not hold exactly 1 PENDING multi consent: "
                       + ', '.join(f'{rq}={n}' for rq, n in sorted(wrong.items())[:10]))
        total_bad += len(bad)
        lines.append(f'{patient}: {len(recs)} consents, {len(bad)} mismatches')
        lines += [f'  arm={k[0]} status={k[1]}: {n}' for k, n in sorted(kinds.items())]
        lines += bad[:50]
    out = stage / 'consent_outcomes_per_round.csv'
    if out.exists():
        committed = Counter()
        for r in csv.DictReader(open(out)):
            committed[(r['patient'], r['arm'])] += int(r['committed'])
        for key in sorted(set(committed) | set(found)):
            ok = committed.get(key, 0) == found.get(key, 0)
            lines.append(f'{key[0]} {key[1]}: workload counted {committed.get(key, 0)} committed, '
                         f'ledger holds {found.get(key, 0)}' + ('' if ok else '  MISMATCH'))
            if not ok:
                total_bad += 1
    lines.append(f'RESULT: {"PASS" if total_bad == 0 else "FAIL"} ({total_bad} problems)')
    (stage / 'attribution_check.txt').write_text('\n'.join(lines) + '\n')
    print('\n'.join(lines))


if __name__ == '__main__':
    main(sys.argv[1], sys.argv[2], sys.argv[3:])
