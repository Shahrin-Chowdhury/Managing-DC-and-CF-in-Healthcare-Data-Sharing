"""Synthetic 30-day consent-request trace. All rates are assumptions in CONFIG
and are reported as such. A trace is fixed by its seed, so every arm sees
exactly the same requests, patient settings and response delays."""
import random
from alg1 import Prefs, Rule, DAY

CONFIG = {
    'patients': 100,
    'days': 30,
    'requesters': 20,
    'rate_per_day': 1.5,          # requests per patient per day
    'mix': {'repeat': 0.40, 'new': 0.45, 'mandatory': 0.05, 'blocked': 0.05, 'trusted': 0.05},
    'special_share': 0.15,
    'capacity_low_share': 0.10,
    'blacklist_share': 0.30,
    'whitelist_share': 0.30,
    'pause_share': 0.20,
    'pause_days': 3,
    'rule_share': 0.40,
    'critical_share': 0.05,
    'reply_median_days': 1.0,     # lognormal response delay
    'reply_sigma': 0.8,
    'resubmit_days': 2,           # a held request that is still needed is sent again
    'resubmit_max': 5,
}

PURPOSES = ['diabetes_research', 'cardio_study', 'registry.audit', 'registry.followup',
            'quality_review', 'genomics_study', 'care_coordination']
CATEGORIES = ['labs', 'imaging', 'medications', 'notes']
SPECIAL = ['mental_health', 'genetic']


def build(seed, cfg=CONFIG):
    rng = random.Random(seed)
    W = cfg['days'] * DAY
    reqs = [f'req_{i:02d}' for i in range(cfg['requesters'])]
    patients = []
    rid = 0
    for i in range(cfg['patients']):
        pid = f'patient_{i:03d}'
        prefs = Prefs()
        bl = rng.choice(reqs) if rng.random() < cfg['blacklist_share'] else None
        wl = None
        if rng.random() < cfg['whitelist_share']:
            wl = rng.choice([r for r in reqs if r != bl])
        if bl:
            prefs.blacklist.add(bl)
        if wl:
            prefs.whitelist.add(wl)
        if rng.random() < cfg['pause_share']:
            start = rng.uniform(5, cfg['days'] - cfg['pause_days'] - 5) * DAY
            prefs.pause_from, prefs.pause_until = int(start), int(start + cfg['pause_days'] * DAY)
        rule_args = None
        if rng.random() < cfg['rule_share']:
            rule_args = dict(purposes=['registry.*'], categories=['labs'], created_at=-2 * DAY)
        crit = None
        if rng.random() < cfg['critical_share']:
            s = rng.uniform(0, cfg['days'] - 1) * DAY
            crit = (s, s + DAY)
        capacity_low = rng.random() < cfg['capacity_low_share']
        others = [r for r in reqs if r not in (bl, wl)]

        def fresh(requester):
            k = rng.choice([1, 2])
            special = rng.choice(SPECIAL) if rng.random() < cfg['special_share'] else ''
            return {'requester': requester,
                    'purposes': rng.sample(PURPOSES, k),
                    'categories': rng.sample(CATEGORIES, rng.choice([1, 2])),
                    'special': special, 'project': '', 'lawful_basis': 'explicit_consent'}

        trace = []
        t = 0.0
        while True:
            t += rng.expovariate(cfg['rate_per_day']) * DAY
            if t >= W:
                break
            kind = rng.choices(list(cfg['mix']), weights=list(cfg['mix'].values()))[0]
            label = 'need'
            past = [q for q in trace if q['kind'] in ('new', 'repeat', 'trusted')]
            if kind == 'repeat' and past:
                base = rng.choice(past)
                body = {k: base[k] for k in ('requester', 'purposes', 'categories', 'special', 'project', 'lawful_basis')}
                label = 'redundant'
            elif kind == 'mandatory':
                body = fresh(rng.choice(others))
                body['special'] = ''
                if rng.random() < 0.5:
                    body['lawful_basis'] = 'vital_interests'
                else:
                    body['project'] = f'irb_{rng.randrange(5)}'
            elif kind == 'blocked' and bl:
                body = fresh(bl)
                label = 'unwanted'
            elif kind == 'trusted' and wl:
                body = fresh(wl)
            else:
                kind = 'new'
                body = fresh(rng.choice(others))
            body.update(patient=pid, id=rid, t=int(t), kind=kind, label=label,
                        reply=[rng.lognormvariate(0, cfg['reply_sigma']) * cfg['reply_median_days'] * DAY
                               for _ in range(cfg['resubmit_max'] + 1)])
            rid += 1
            trace.append(body)
        patients.append({'id': pid, 'prefs': prefs, 'rule_args': rule_args, 'critical': crit,
                         'capacity_low': capacity_low, 'trace': trace})
    return patients, {'irb_active': {f'irb_{k}' for k in range(5)}, 'W': W, 'cfg': cfg}
