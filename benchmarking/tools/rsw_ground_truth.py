#!/usr/bin/env python3
"""Check every RSW-1 trial of a stage against the ledger.

    python3 -I tools/rsw_ground_truth.py <stage dir>

Read-only. Tier_2/revocation-staleness-window/workloads/rswTrial.js prints one
RSW_TRIAL line per round with the trial's transaction IDs, the times at which
each DID lookup was last found and first not found on each organisation's
peer, and the outcome of the control and attack consents. For each trial
this reads, through the peer CLI:
  - block number, position and validation code of the revocation request,
    both approvals, the control consent and the attack consent (qscc
    GetBlockByTxID, decoded with configtxlator), as Admin@org1,
  - the patient's state after the stage: ValidatePatientForAccess and both
    DID lookups (GetPatientDID / GetPatientConsentDID give the DIDs,
    GetInternalIDByPatientDID / GetInternalIDByPatientConsentDID must fail),
  - whether the control and attack consents exist (ListConsentsForPatient as
    compliance_admin1),
  - Caliper's error line for the attack consent, if any, from run.log.
Checks: the second approval VALID; the control consent VALID and on the
ledger; the attack consent not committed and not on the ledger; the patient
no longer valid for access; both lookups "not found"; no lookup "found" after
the revocation's commit was reported. Writes <stage dir>/rsw_trials.csv and
prints each trial and a PASS or FAIL line.
"""
import base64
import csv
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

R = '/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric'
ORG1 = f'{R}/org1/crypto-config-ca/peerOrganizations/org1.example.com'
ORG2 = f'{R}/org2/crypto-config-ca/peerOrganizations/org2.example.com'
CODES = {0: 'VALID', 10: 'ENDORSEMENT_POLICY_FAILURE', 11: 'MVCC_READ_CONFLICT', 12: 'PHANTOM_READ_CONFLICT'}
ANSI = re.compile(r'\x1b\[[0-9;]*m')
LINE = re.compile(r'RSW_TRIAL round=(\d+) (.*)$')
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
        err = (out.stderr.strip().splitlines() or [''])[-1]
        return None, err
    return out.stdout.strip().splitlines()[-1], ''


def locate(txid):
    if not txid or txid == '-':
        return ('', '', 'NO_TXID')
    h, _ = query(1, 'qscc', ['GetBlockByTxID', 'mychannel', txid], hexout=True)
    if not h:
        return ('', '', 'NOT_ON_LEDGER')
    with tempfile.TemporaryDirectory() as d:
        pb, js = Path(d) / 'b.pb', Path(d) / 'b.json'
        pb.write_bytes(bytes.fromhex(h))
        subprocess.run(['configtxlator', 'proto_decode', '--type', 'common.Block', '--input', str(pb),
                        '--output', str(js)], env=env(1), check=True, capture_output=True)
        b = json.loads(js.read_text())
    ids = [x['payload']['header']['channel_header']['tx_id'] for x in b['data']['data']]
    flags = list(base64.b64decode(b['metadata']['metadata'][2]))
    i = ids.index(txid)
    return (int(b['header']['number']), i, CODES.get(flags[i], flags[i]))


def main(stage):
    stage = Path(stage)
    labels, trials, log = {}, [], []
    for raw in open(stage / 'run.log', errors='ignore'):
        line = ANSI.sub('', raw.rstrip('\n'))
        log.append(line)
        r = ROUND.search(line)
        if r:
            labels[int(r.group(1))] = r.group(2)
            continue
        m = LINE.search(line)
        if m:
            t = dict(kv.split('=', 1) for kv in m.group(2).split())
            t['round'] = int(m.group(1)) + 1
            t['label'] = labels.get(t['round'], '')
            trials.append(t)
    if not trials:
        print('no RSW_TRIAL lines')
        return
    all_ok = True
    for t in trials:
        p = t['patient']
        for k in ('request', 'approve1', 'approve2', 'control', 'attack'):
            t[f'{k}_block'], t[f'{k}_pos'], t[f'{k}_code'] = locate(t.get(f'{k}_tx', '-'))
        v, err = query(1, 'patient_id', ['ValidatePatientForAccess', p])
        t['valid_for_access_after'] = v if v is not None else f'error:{err[-80:]}'
        for kind, getter, field, finder in (('id', 'GetPatientDID', 'patientDID', 'GetInternalIDByPatientDID'),
                                            ('consent', 'GetPatientConsentDID', 'patientConsentDID',
                                             'GetInternalIDByPatientConsentDID')):
            g, _ = query(1, 'patient_id', [getter, p])
            did = json.loads(g)[field] if g else ''
            for org in (1, 2):
                res, err = query(org, 'patient_id', [finder, did]) if did else (None, 'no did')
                t[f'{kind}_lookup_after_org{org}'] = 'found' if res else ('not_found' if 'not found' in err else f'error:{err[-60:]}')
        cons, _ = query(2, 'consent', ['ListConsentsForPatient', p, ''])
        ids = {c['consentID']: c.get('status') for c in json.loads(cons or '[]')}
        t['control_on_ledger'] = ids.get(t.get('control_consent', ''), 'absent')
        t['attack_on_ledger'] = ids.get(t.get('attack_consent', ''), 'absent')
        fail = [l for l in log if 'Failed to perform submit transaction [CreateConsentWithVCByConsentDID]'
                in l and t.get('attack_consent', '#') in l]
        t['attack_error'] = re.sub(r'\s+', ' ', fail[0].split('with error:', 1)[-1])[:200] if fail else ''
        stale = sum(int(t.get(f'{k}_stale_after_commit', 0)) for k in ('id_org1', 'id_org2', 'consent_org1', 'consent_org2'))
        checks = {
            'approve2 VALID': t['approve2_code'] == 'VALID',
            'control VALID and on ledger': t['control_code'] == 'VALID' and t['control_on_ledger'] != 'absent',
            'attack not committed': t.get('attack_committed') == '0' and t['attack_code'] != 'VALID'
                                    and t['attack_on_ledger'] == 'absent',
            'patient not valid for access': t['valid_for_access_after'] != 'true',
            'lookups not found after': all(t[f'{k}_lookup_after_org{o}'] == 'not_found'
                                           for k in ('id', 'consent') for o in (1, 2)),
            'no stale read after commit': stale == 0,
        }
        t['stale_reads_after_commit'] = stale
        t['result'] = 'PASS' if all(checks.values()) else 'FAIL: ' + '; '.join(k for k, ok in checks.items() if not ok)
        all_ok = all_ok and all(checks.values())
    head = list(dict.fromkeys(['round', 'label', 'patient', 'background', 'result', 'revoke_commit_ms',
                               'id_org1_last_found_ms', 'id_org1_not_found_ms', 'id_org2_last_found_ms',
                               'id_org2_not_found_ms', 'consent_org1_last_found_ms', 'consent_org1_not_found_ms',
                               'consent_org2_last_found_ms', 'consent_org2_not_found_ms',
                               'stale_reads_after_commit', 'attack_ms', 'attack_error']
                              + [k for t in trials for k in t]))
    with open(stage / 'rsw_trials.csv', 'w', newline='') as out:
        w = csv.DictWriter(out, fieldnames=head)
        w.writeheader()
        w.writerows(trials)
    for t in trials:
        print(f"{t['label']} {t['patient']}: {t['result']}")
        print(f"  revocation committed (client) at {t.get('revoke_commit_ms')} ms after the second approval was sent; "
              f"approve2 block {t['approve2_block']} pos {t['approve2_pos']} {t['approve2_code']}")
        for k in ('id_org1', 'id_org2', 'consent_org1', 'consent_org2'):
            print(f"  {k}: last found {t.get(k + '_last_found_ms')} ms, first not found {t.get(k + '_not_found_ms')} ms, "
                  f"stale after commit {t.get(k + '_stale_after_commit')}, polls {t.get(k + '_polls')}")
        print(f"  control {t['control_code']} ({t['control_on_ledger']}); attack committed={t.get('attack_committed')} "
              f"ledger={t['attack_on_ledger']} code={t['attack_code']} error: {t['attack_error'][:120]}")
        print(f"  after: valid_for_access={t['valid_for_access_after']} id lookups {t['id_lookup_after_org1']}/{t['id_lookup_after_org2']} "
              f"consent lookups {t['consent_lookup_after_org1']}/{t['consent_lookup_after_org2']}")
    print('RESULT:', 'PASS' if all_ok else 'FAIL')


if __name__ == '__main__':
    main(sys.argv[1])
