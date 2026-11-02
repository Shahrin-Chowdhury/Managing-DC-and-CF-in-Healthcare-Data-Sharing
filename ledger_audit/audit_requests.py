#!/usr/bin/env python3
"""Off-ledger audit of consent requests. Read-only: peer queries and qscc
block reads only, no invoke, no chaincode change.

    python3 -I audit_requests.py patient_dan patient_crita_twoscenario

Check 1, requester identity. The consent chaincode takes the requester of a
consent request as an argument and checks only the caller's role. Fabric
records the submitting certificate in every transaction, so each request
history row (historyID = transaction ID, consent_chaincode.go:4093) is
matched to its block and the submitter's enrollment ID (certificate CN) is
compared with the requester named in the row.

Check 2, exemption grounds. A request bypassed on a declared vital-interests
or legal-obligation basis is compared with the patient's health state on the
ledger (emergency_governance record: healthState, healthStateSetAt) and with
emergency decisions and sessions for the patient within 24 h. A bypass with
no recorded emergency is flagged for review.

Writes audit_report.txt and audit_flags.csv next to this script.
"""
import base64
import csv
import json
import os
import subprocess
import sys
import tempfile
from collections import Counter
from pathlib import Path

from cryptography import x509
from cryptography.x509.oid import NameOID

R = '/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric'
ORG1 = f'{R}/org1/crypto-config-ca/peerOrganizations/org1.example.com'
ORG2 = f'{R}/org2/crypto-config-ca/peerOrganizations/org2.example.com'
OUT = Path(__file__).resolve().parent
DAY = 86400


def env(org):
    # Same identities as Last_benchmarking/tools/race_ground_truth.py:
    # Admin@org1 for qscc, compliance_admin1@org2 for chaincode queries.
    base = ORG1 if org == 1 else ORG2
    user = 'Admin@org1.example.com' if org == 1 else 'compliance_admin1@org2.example.com'
    e = dict(os.environ)
    e.update(PATH=f'{R}/bin:' + e.get('PATH', ''), FABRIC_CFG_PATH=f'{R}/config',
             CORE_PEER_TLS_ENABLED='true', CORE_PEER_LOCALMSPID=f'Org{org}MSP',
             CORE_PEER_ADDRESS='localhost:17051' if org == 1 else 'localhost:19051',
             CORE_PEER_TLS_ROOTCERT_FILE=f'{base}/peers/peer0.org{org}.example.com/tls/ca.crt',
             CORE_PEER_MSPCONFIGPATH=f'{base}/users/{user}/msp')
    return e


def query(org, cc, args, hexout=False):
    cmd = ['peer', 'chaincode', 'query', '-C', 'mychannel', '-n', cc, '-c', json.dumps({'Args': args})]
    if hexout:
        cmd.append('--hex')
    p = subprocess.run(cmd, env=env(org), capture_output=True, text=True)
    return p.stdout.strip() if p.returncode == 0 else None


def cn(pem_b64):
    cert = x509.load_pem_x509_certificate(base64.b64decode(pem_b64))
    return cert.subject.get_attributes_for_oid(NameOID.COMMON_NAME)[0].value


_cache = {}


def tx_info(txid):
    """Submitter, chaincode function and validation code of a transaction,
    from its block. Every transaction of a fetched block is cached."""
    if txid in _cache:
        return _cache[txid]
    h = query(1, 'qscc', ['GetBlockByTxID', 'mychannel', txid], hexout=True)
    if not h:
        return None
    with tempfile.TemporaryDirectory() as d:
        pb, js = Path(d) / 'b.pb', Path(d) / 'b.json'
        pb.write_bytes(bytes.fromhex(h))
        subprocess.run(['configtxlator', 'proto_decode', '--type', 'common.Block', '--input', str(pb),
                        '--output', str(js)], env=env(1), check=True, capture_output=True)
        b = json.loads(js.read_text())
    flags = list(base64.b64decode(b['metadata']['metadata'][2]))
    for i, x in enumerate(b['data']['data']):
        hdr = x['payload']['header']
        t = hdr['channel_header']['tx_id']
        creator = hdr['signature_header']['creator']
        try:
            spec = x['payload']['data']['actions'][0]['payload']['chaincode_proposal_payload']['input']['chaincode_spec']
            args = [base64.b64decode(a).decode('utf8', 'replace') for a in spec['input']['args']]
            fn = args[0] if args else ''
        except (KeyError, IndexError, TypeError):
            fn = ''
        _cache[t] = {'block': int(b['header']['number']), 'flag': flags[i], 'msp': creator['mspid'],
                     'submitter': cn(creator['id_bytes']), 'function': fn}
    return _cache.get(txid)


def jq(org, cc, args):
    out = query(org, cc, args)
    try:
        return json.loads(out) if out else None
    except json.JSONDecodeError:
        return None


def health_at(gov, t):
    """NORMAL, the emergency state, or UNKNOWN when the state changed after t
    and the earlier state is not kept in current state."""
    if gov is None:
        return 'NORMAL (no governance record)'
    state = (gov.get('healthState') or 'NORMAL').upper()
    set_at = gov.get('healthStateSetAt') or gov.get('updatedAt') or 0
    created = gov.get('createdAt') or 0
    if t < created:
        return 'NORMAL (before governance record)'
    if set_at <= t:
        return state
    return 'UNKNOWN (state changed after the request)'


def main(patients):
    rows_out, report = [], []
    totals = Counter()
    for p in patients:
        hist = jq(2, 'consent', ['ListRequestHistoryForPatient', p]) or []
        gov = jq(2, 'emergency_governance', ['GetEmergencyGovernance', p])
        decisions = jq(2, 'emergency_governance', ['ListEmergencyDecisionsForPatient', p]) or []
        sessions = jq(2, 'emergency_governance', ['ListSessionHistoryForPatient', p]) or []
        emerg_times = [d.get('createdAt', 0) for d in decisions] + \
                      [s.get('createdAt', s.get('startedAt', 0)) for s in sessions]
        report.append(f'{p}: {len(hist)} request history rows, governance record '
                      f'{"present" if gov else "absent"}, {len(decisions)} emergency decisions, '
                      f'{len(sessions)} sessions')
        for h in hist:
            totals['rows'] += 1
            txid = h['historyID']
            info = tx_info(txid)
            if info is None:
                totals['tx_not_found'] += 1
                rows_out.append([p, txid, h['requesterID'], '', '', h['outcome'], h.get('bypassBasis', ''),
                                 'TX_NOT_FOUND', ''])
                continue
            named = h['requesterID'].strip().lower()
            sub = info['submitter'].strip().lower()
            flags = []
            if named != sub:
                flags.append('REQUESTER_NOT_SUBMITTER')
                totals['identity_mismatch'] += 1
            detail = ''
            if h['outcome'] == 'BYPASSED' and h.get('bypassBasis') == 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION':
                totals['declared_basis_bypasses'] += 1
                t = h['requestedAt']
                state = health_at(gov, t)
                near = any(abs(t - e) <= DAY for e in emerg_times if e)
                detail = f'health at request: {state}; emergency decision or session within 24 h: {"yes" if near else "no"}'
                if state.startswith('NORMAL') and not near:
                    flags.append('EXEMPTION_UNCORROBORATED')
                    totals['exemption_uncorroborated'] += 1
                elif state.startswith('UNKNOWN') and not near:
                    flags.append('EXEMPTION_NOT_DETERMINABLE')
                    totals['exemption_not_determinable'] += 1
                else:
                    totals['exemption_corroborated'] += 1
            if flags:
                rows_out.append([p, txid, h['requesterID'], info['submitter'], info['function'], h['outcome'],
                                 h.get('bypassBasis', ''), ';'.join(flags), detail])

    with open(OUT / 'audit_flags.csv', 'w', newline='') as f:
        w = csv.writer(f)
        w.writerow(['patient', 'txid', 'named_requester', 'submitter', 'function', 'outcome',
                    'bypass_basis', 'flags', 'detail'])
        w.writerows(rows_out)
    sub_pairs = Counter((r[3], r[2]) for r in rows_out if 'REQUESTER_NOT_SUBMITTER' in r[7])
    lines = ['Off-ledger request audit (read-only: peer queries and qscc only)', ''] + report + ['',
             f'history rows audited: {totals["rows"]}',
             f'transactions not found: {totals["tx_not_found"]}',
             f'check 1, requester named is not the submitter: {totals["identity_mismatch"]}',
             '  by submitter -> named requester (top 10):'] + \
            [f'    {s} -> {n}: {c}' for (s, n), c in sub_pairs.most_common(10)] + ['',
             f'check 2, bypasses on a declared vital-interests or legal-obligation basis: {totals["declared_basis_bypasses"]}',
             f'  corroborated by a recorded emergency: {totals["exemption_corroborated"]}',
             f'  uncorroborated (patient NORMAL, no emergency decision or session within 24 h): {totals["exemption_uncorroborated"]}',
             f'  not determinable from current state: {totals["exemption_not_determinable"]}',
             '', 'flagged rows: audit_flags.csv']
    (OUT / 'audit_report.txt').write_text('\n'.join(lines) + '\n')
    print('\n'.join(lines))


if __name__ == '__main__':
    main(sys.argv[1:] or ['patient_dan', 'patient_crita_twoscenario'])
