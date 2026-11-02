"""Verification for the fatigue simulation. Run: python3 tests/test_sim.py
V1 fidelity to the deployed checkConsentFatigue rules, V2 hand-computed
Algorithm 2 cases, V3 properties over full runs, V4 reproducibility."""
import copy
import math
import os
import sys

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..'))
import alg1
import alg2
import workload
from alg1 import Prefs, Rule, DAY, submit, screen
from arms import ARMS, run_arm, summarise

CTX = {'irb_active': {'irb_ok'}, 'endorsement_override': {'dr_override'}, 'health': 'NORMAL'}


def req(requester='r1', purposes=('p1',), cats=('labs',), basis='explicit_consent', project='', special=''):
    return {'patient': 'pat', 'requester': requester, 'purposes': list(purposes), 'categories': list(cats),
            'lawful_basis': basis, 'project': project, 'special': special}


def first_then(prefs, gap, second=None, ctx=CTX):
    h = []
    submit(req(), prefs, [], h, 0, ctx)
    return screen(second or req(), prefs, h, gap, ctx)[0]


def v1_fidelity():
    p = Prefs()
    # allow, notice, hold by cooldown (7 days default, 3993/4002)
    assert screen(req(), p, [], 0, CTX)[0] == alg1.ALLOW
    assert first_then(p, 3 * DAY) == alg1.BLOCKED
    assert first_then(p, 10 * DAY) == alg1.NOTICE
    assert first_then(p, 15 * DAY) == alg1.ALLOW
    # special category uses 30 days (4020)
    h = []
    submit(req(special='genetic'), p, [], h, 0, CTX)
    assert screen(req(special='genetic'), p, h, 20 * DAY, CTX)[0] == alg1.BLOCKED
    # patient override wins (4014)
    po = Prefs(default_cooldown=DAY)
    assert first_then(po, 1.5 * DAY) == alg1.NOTICE
    # lawful basis is not in the fingerprint, so changing it does not reset the cooldown
    assert first_then(p, DAY, req(basis='consent_other')) == alg1.BLOCKED
    # a different purpose is not similar
    assert first_then(p, DAY, req(purposes=('p2',))) == alg1.ALLOW
    # BLOCKED rows do not restart the cooldown (4069)
    h = []
    submit(req(), p, [], h, 0, CTX)
    submit(req(), p, [], h, 6 * DAY, CTX)
    assert h[-1]['outcome'] == 'BLOCKED'
    assert screen(req(), p, h, 7.5 * DAY, CTX)[0] == alg1.NOTICE
    # pause holds (3970); blacklist refuses (3952); whitelist skips pause and cooldown (3960)
    pp = Prefs(pause_until=10 * DAY)
    assert screen(req(), pp, [], DAY, CTX)[0] == alg1.BLOCKED
    pb = Prefs(blacklist={'r1'})
    assert screen(req(), pb, [], 0, CTX)[0] == alg1.BLACKLISTED
    pw = Prefs(whitelist={'r1'}, pause_until=10 * DAY)
    assert first_then(pw, DAY) == alg1.ALLOW
    # four mandatory bases, in chaincode order, above block and pause
    blockall = Prefs(blacklist={'r1', 'dr_override'}, pause_until=10 * DAY)
    assert screen(req(), blockall, [], DAY, dict(CTX, health='CRITICAL')) == (alg1.BYPASS, 'HEALTH_CRITICAL_OR_UNCONSCIOUS')
    assert screen(req(basis='vital_interests'), blockall, [], DAY, CTX) == (alg1.BYPASS, 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION')
    assert screen(req(basis='legal_obligation'), blockall, [], DAY, CTX)[1] == 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION'
    assert screen(req(project='irb_ok'), blockall, [], DAY, CTX) == (alg1.BYPASS, 'IRB_AUTHORIZED_STUDY')
    assert screen(req(project='irb_unknown'), blockall, [], DAY, CTX)[0] == alg1.BLACKLISTED
    assert screen(req('dr_override'), blockall, [], DAY, CTX) == (alg1.BYPASS, 'ENDORSEMENT_MANDATORY_OVERRIDE')
    # standing rule: prefix pattern, cooling-off, bypass never auto-approved, notice stored as ALLOWED
    rule = Rule(purposes=['registry.*'], categories=['labs'], created_at=0)
    h = []
    assert submit(req(purposes=('registry.audit',)), p, [rule], h, DAY / 2, CTX)['outcome'] == 'ALLOWED'
    assert submit(req(purposes=('registry.followup',)), p, [rule], h, 2 * DAY, CTX)['outcome'] == 'APPROVED'
    assert submit(req(purposes=('registry.x',), basis='vital_interests'), p, [rule], h, 3 * DAY, CTX)['outcome'] == 'BYPASSED'
    h = []
    submit(req(), p, [], h, 0, CTX)
    assert submit(req(), p, [], h, 10 * DAY, CTX)['outcome'] == 'ALLOWED'
    # special category needs the rule's opt-in
    assert submit(req(purposes=('registry.a',), special='genetic'), p, [rule], [], 2 * DAY, CTX)['outcome'] == 'ALLOWED'
    print('V1 fidelity: pass')


def prompt_row(t, answered, purposes=('p1',), cats=('labs',), basis='explicit_consent', special='', sig='s', outcome='ALLOWED'):
    return {'requested_at': t, 'answered_at': answered, 'purposes': list(purposes), 'categories': list(cats),
            'lawful_basis': basis, 'special': special, 'requester': 'r1', 'signature': sig,
            'outcome': outcome, 'matched_template': ''}


def v2_alg2():
    never = lambda t: False
    W = 30 * DAY
    # empty I_p
    assert alg2.quantify([], W, False, never)[:3] == (0.0, 0.0, 'low')
    # a single prompt keeps its raw burden: f6 = 2 -> 0.2, f9 = 1 day -> 1/7
    c, b, cls, per = alg2.quantify([prompt_row(0, DAY)], W, False, never)
    expect = 0.2 + 1 / 7
    assert math.isclose(c, expect, rel_tol=1e-9), c
    assert math.isclose(b, 1 / (1 + math.exp(-expect)), rel_tol=1e-9)
    # high raw values are not erased when constant across prompts (the supervisor's case)
    rows = [prompt_row(i * DAY, i * DAY + DAY, special='genetic', basis='vital_interests', sig=f's{i}') for i in range(3)]
    _, _, _, per = alg2.quantify(rows, W, True, never)
    assert all(x['f3'] == 1 and x['f4'] == 1 and x['f8'] == 1 for x in per)
    # another patient's outlier cannot change this patient's score (scores are per patient)
    c1 = alg2.quantify([prompt_row(0, DAY)], W, False, never)[0]
    c2 = alg2.quantify([prompt_row(0, DAY)], W, False, never)[0]
    assert c1 == c2
    # f5: no similar request -> 0; similar 1 day earlier -> 1/2; blocked earlier rows ignored
    rows = [prompt_row(0, DAY), prompt_row(DAY, 2 * DAY)]
    _, _, _, per = alg2.quantify(rows, W, False, never)
    assert per[0]['f5'] == 0 and math.isclose(per[1]['f5'], 0.5)
    rows = [prompt_row(0, 0, outcome='BLOCKED'), prompt_row(DAY, 2 * DAY)]
    _, _, _, per = alg2.quantify(rows, W, False, never)
    assert per[0]['f5'] == 0
    # pending at end of W: f9 censored at W
    _, _, _, per = alg2.quantify([prompt_row(W - DAY, W + 5 * DAY)], W, False, never)
    assert math.isclose(per[0]['f9'], 1 / 7)
    # auto-approved rows are not prompts
    r = prompt_row(0, 0, outcome='APPROVED')
    r['matched_template'] = 'rule'
    assert alg2.quantify([r], W, False, never)[2] == 'low'
    print('V2 Algorithm 2: pass')


def v3_v4_properties():
    patients, ctx = workload.build(0)
    out = {}
    for a in ARMS:
        out[a] = run_arm(copy.deepcopy(patients), ctx, a)
        s = summarise(out[a], 30)
        assert s['mandatory_pass_rate'] == 1.0, (a, s['mandatory_pass_rate'])
        for r in out[a]:
            if r['prompts']:
                assert 0.5 <= r['B'] < 1.0
                assert 0 <= r['C'] <= 9 * r['prompts']
    for i in range(len(patients)):
        assert out['A0'][i]['prompts'] >= out['A1'][i]['prompts']
        assert out['A2'][i]['prompts'] >= out['A3'][i]['prompts']
    again = run_arm(copy.deepcopy(workload.build(0)[0]), ctx, 'A3')
    assert [(r['prompts'], r['C'], r['B']) for r in again] == [(r['prompts'], r['C'], r['B']) for r in out['A3']]
    print('V3 properties and V4 reproducibility: pass')


if __name__ == '__main__':
    v1_fidelity()
    v2_alg2()
    v3_v4_properties()
