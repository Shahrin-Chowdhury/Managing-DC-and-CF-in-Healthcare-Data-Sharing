"""Run one trace under the four arms and collect per-patient results.

A0  no control: every request reaches the patient (plain dynamic consent)
A1  mandatory gate and cooldown only
A2  A1 plus blocked list, trusted list and pause
A3  A2 plus standing rules (full Algorithm 1 as deployed)
"""
import heapq
import statistics
from alg1 import Rule, submit, mandatory_basis, DAY
import alg2

ARMS = {
    'A0': dict(use_cooldown=False, use_prefs=False, use_rules=False),
    'A1': dict(use_cooldown=True, use_prefs=False, use_rules=False),
    'A2': dict(use_cooldown=True, use_prefs=True, use_rules=False),
    'A3': dict(use_cooldown=True, use_prefs=True, use_rules=True),
}


def run_patient(p, ctx, flags):
    W = ctx['W']
    rules = [Rule(**p['rule_args'])] if p['rule_args'] else []
    crit = p['critical']
    health = (lambda t: crit is not None and crit[0] <= t < crit[1])
    history = []
    held_need = []        # (first submit time, pass time or None)
    queue = [(q['t'], q['id'], 0, q) for q in p['trace']]
    heapq.heapify(queue)
    first_t = {}
    while queue:
        t, _, attempt, q = heapq.heappop(queue)
        c = dict(ctx, health='CRITICAL' if health(t) else 'NORMAL')
        row = submit(q, p['prefs'], rules, history, t, c, **flags)
        row.update(req_id=q['id'], label=q['label'], kind=q['kind'], attempt=attempt,
                   mandatory=bool(mandatory_basis(q, c)))
        row['answered_at'] = t + q['reply'][attempt] if alg2.is_prompt(row) else t
        first_t.setdefault(q['id'], t)
        if row['outcome'] == 'BLOCKED' and q['label'] == 'need':
            if attempt < len(q['reply']) - 1 and t + ctx['cfg']['resubmit_days'] * DAY < W:
                heapq.heappush(queue, (t + ctx['cfg']['resubmit_days'] * DAY, q['id'], attempt + 1, q))
            else:
                held_need.append((first_t[q['id']], None))
        elif attempt > 0:
            held_need.append((first_t[q['id']], t))
        elif row['outcome'] == 'BLOCKED':
            pass
    c_p, b_p, cls, _ = alg2.quantify(history, W, p['capacity_low'], health)
    prompts = [r for r in history if alg2.is_prompt(r)]
    first_rows = [r for r in history if r['attempt'] == 0]
    return {
        'patient': p['id'],
        'requests': len(first_rows),
        'rows': len(history),
        'prompts': len(prompts),
        'redundant_prompts': sum(1 for r in prompts if r['label'] == 'redundant'),
        'unwanted_prompts': sum(1 for r in prompts if r['label'] == 'unwanted'),
        'auto_approved': sum(1 for r in history if r['outcome'] == 'APPROVED'),
        'mandatory': sum(1 for r in first_rows if r['mandatory']),
        'mandatory_passed': sum(1 for r in first_rows if r['mandatory'] and r['outcome'] == 'BYPASSED'),
        'need_first_held': sum(1 for r in first_rows if r['label'] == 'need' and r['outcome'] == 'BLOCKED'),
        'need_requests': sum(1 for r in first_rows if r['label'] == 'need'),
        'held_delays_days': [(e - s) / DAY for s, e in held_need if e is not None],
        'never_passed': sum(1 for s, e in held_need if e is None),
        'C': c_p, 'B': b_p, 'class': cls,
    }


def run_arm(patients, ctx, arm):
    return [run_patient(p, ctx, ARMS[arm]) for p in patients]


def summarise(res, days):
    n = len(res)
    tot = lambda k: sum(r[k] for r in res)
    delays = [d for r in res for d in r['held_delays_days']]
    prompting = [r for r in res if r['prompts'] > 0]
    return {
        'prompts_per_patient_day': tot('prompts') / (n * days),
        'prompt_fraction': tot('prompts') / tot('rows'),
        'redundant_prompts': tot('redundant_prompts'),
        'unwanted_prompts': tot('unwanted_prompts'),
        'auto_approved': tot('auto_approved'),
        'mandatory_pass_rate': tot('mandatory_passed') / tot('mandatory') if tot('mandatory') else float('nan'),
        'need_held_share': tot('need_first_held') / tot('need_requests'),
        'need_held_mean_delay_days': statistics.mean(delays) if delays else 0.0,
        'need_never_passed': tot('never_passed'),
        'mean_C': statistics.mean(r['C'] for r in res),
        'mean_B': statistics.mean(r['B'] for r in prompting) if prompting else 0.0,
        'share_high': sum(1 for r in res if r['class'] == 'high') / n,
        'share_moderate': sum(1 for r in res if r['class'] == 'moderate') / n,
    }
