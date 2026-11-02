"""Algorithm 1 (consent fatigue screen), reimplemented off the ledger.

Mirrors the deployed consent chaincode,
Hyperledger-Fabric/benchmarking_chaincodes/chaincodes/consent/consent_chaincode.go:
checkConsentFatigue (3869-4008), cooldownForCategory (4010-4026),
computeRequestSignature (3582), findLastSimilarRequest (4028-4078),
matchStandingRule (4876-4984) and RequestConsentWithFatigueCheck (5156-5301).
No ledger access: history is a list of dicts with the fields of
saveRequestHistory (4080).
"""
import hashlib
from dataclasses import dataclass, field

DAY = 86400
DEFAULT_COOLDOWN = 7 * DAY          # defaultCooldownSeconds (3173)
SPECIAL_COOLDOWN = 30 * DAY         # specialCategoryCooldownSeconds (3174)
RULE_COOLING_OFF = DAY              # production value named at 3183 (demo build uses 5 s)

ALLOW = 'ALLOW'
NOTICE = 'ALLOW_WITH_NOTICE'
BLOCKED = 'BLOCKED_COOLDOWN'
BLACKLISTED = 'BLACKLISTED'
BYPASS = 'MANDATORY_BYPASS'
AUTO = 'AUTO_APPROVED'


@dataclass
class Prefs:
    blacklist: set = field(default_factory=set)
    whitelist: set = field(default_factory=set)
    pause_until: int = 0
    pause_from: int = 0                 # simulation only: when the pause was set
    default_cooldown: int = 0
    cooldown_override: dict = field(default_factory=dict)


@dataclass
class Rule:
    purposes: list
    categories: list
    requester: str = ''
    created_at: int = 0
    valid_until: int = 0
    max_triggers: int = 0
    trigger_count: int = 0
    special_opt_in: bool = False
    special_categories: list = field(default_factory=list)


def signature(req):
    # computeRequestSignature (3582): requester | sorted purposes | sorted categories | projectHash
    parts = [req['requester'].strip().lower(),
             ','.join(sorted(p.lower() for p in req['purposes'])),
             ','.join(sorted(c.lower() for c in req['categories'])),
             req.get('project', '').strip().lower()]
    return hashlib.sha256('|'.join(parts).encode()).hexdigest()


def cooldown(prefs, special):
    # cooldownForCategory (4010-4026)
    if prefs is not None:
        if prefs.cooldown_override.get(special, 0) > 0:
            return prefs.cooldown_override[special]
        if prefs.default_cooldown > 0:
            return prefs.default_cooldown
    if special and special != 'none':
        return SPECIAL_COOLDOWN
    return DEFAULT_COOLDOWN


def last_similar(req, history):
    # findLastSimilarRequest (4028-4078): same patient and requester, same
    # signature, BLOCKED and BLACKLISTED rows skipped, latest requestedAt.
    sig = signature(req)
    best = None
    for row in history:
        if row['patient'] != req['patient'] or row['requester'] != req['requester']:
            continue
        if row['signature'] != sig or row['outcome'] in ('BLOCKED', 'BLACKLISTED'):
            continue
        if best is None or row['requested_at'] > best['requested_at']:
            best = row
    return best


def mandatory_basis(req, ctx):
    # checkConsentFatigue (3900-3948), in this order
    if ctx.get('health') in ('CRITICAL', 'EMERGENCY_UNCONSCIOUS'):
        return 'HEALTH_CRITICAL_OR_UNCONSCIOUS'
    if req.get('lawful_basis', '').lower() in ('vital_interests', 'legal_obligation'):
        return 'VITAL_INTERESTS_OR_LEGAL_OBLIGATION'
    if req.get('project') and req['project'] in ctx.get('irb_active', set()):
        return 'IRB_AUTHORIZED_STUDY'
    if req['requester'] in ctx.get('endorsement_override', set()):
        return 'ENDORSEMENT_MANDATORY_OVERRIDE'
    return ''


def screen(req, prefs, history, now, ctx, use_cooldown=True, use_prefs=True):
    """Returns (tier, basis). use_* switch controls off for the comparison arms."""
    basis = mandatory_basis(req, ctx)
    if basis:
        return BYPASS, basis
    if use_prefs and prefs is not None:
        if req['requester'] in prefs.blacklist:
            return BLACKLISTED, ''
        if req['requester'] in prefs.whitelist:
            return ALLOW, ''
        if prefs.pause_until > 0 and now < prefs.pause_until and now >= prefs.pause_from:
            return BLOCKED, ''
    if use_cooldown:
        last = last_similar(req, history)
        if last is not None:
            age = now - last['requested_at']
            k = cooldown(prefs if use_prefs else None, req.get('special', ''))
            if age < k:
                return BLOCKED, ''
            if age < 2 * k:
                return NOTICE, ''
    return ALLOW, ''


def _scope(patterns, values):
    # matchScope (3520): exact, '*', or 'prefix.*'; empty pattern list matches all
    if not patterns:
        return True
    for v in values:
        v = v.lower()
        ok = False
        for p in patterns:
            p = p.lower()
            if p == '*' or p == v or (p.endswith('.*') and (v == p[:-2] or v.startswith(p[:-1]))):
                ok = True
                break
        if not ok:
            return False
    return True


def match_rule(req, rules, now):
    # matchStandingRule (4876-4984), first matching rule wins
    for r in rules:
        if now < r.created_at + RULE_COOLING_OFF:
            continue
        if r.valid_until > 0 and now >= r.valid_until:
            continue
        if r.requester and r.requester != req['requester']:
            continue
        special = req.get('special', '')
        if special and special != 'none':
            if not r.special_opt_in or special not in r.special_categories:
                continue
        if not _scope(r.purposes, req['purposes']) or not _scope(r.categories, req['categories']):
            continue
        if r.max_triggers > 0 and r.trigger_count >= r.max_triggers:
            continue
        return r
    return None


def submit(req, prefs, rules, history, now, ctx, use_cooldown=True, use_prefs=True, use_rules=True):
    """RequestConsentWithFatigueCheck (5156-5301). Appends the history row and
    returns it. Stored outcomes as saveRequestHistory: BLACKLISTED, BLOCKED,
    BYPASSED, APPROVED (rule) or ALLOWED (allow and notice)."""
    tier, basis = screen(req, prefs, history, now, ctx, use_cooldown, use_prefs)
    rule = None
    if tier == BLACKLISTED:
        outcome = 'BLACKLISTED'
    elif tier == BLOCKED:
        outcome = 'BLOCKED'
    elif tier == BYPASS:
        outcome = 'BYPASSED'
    else:
        rule = match_rule(req, rules, now) if use_rules else None
        if rule is not None:
            rule.trigger_count += 1
            outcome = 'APPROVED'
        else:
            outcome = 'ALLOWED'
    row = {
        'patient': req['patient'], 'requester': req['requester'],
        'signature': signature(req), 'purposes': list(req['purposes']),
        'categories': list(req['categories']), 'special': req.get('special', ''),
        'project': req.get('project', ''), 'lawful_basis': req.get('lawful_basis', ''),
        'requested_at': now, 'outcome': outcome, 'tier': AUTO if rule else tier,
        'bypass_basis': basis, 'matched_template': 'rule' if rule else '',
    }
    history.append(row)
    return row
