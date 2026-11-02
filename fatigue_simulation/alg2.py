"""Algorithm 2 (consent fatigue quantification), as in conference_ICC_ver_4.tex,
Section III-C and Table II.

Input: the request history rows of one window W (as written by alg1.submit),
each prompt's response delay, and patient capacity. Output per patient:
cumulative score C_p, burden index B_p and fatigue class.
"""
import math

DAY = 86400

# Reference bounds b_i, fixed before evaluation (f1, f6, f7, f9); binary
# factors f2, f3, f4, f8 keep 0/1; f5 already lies in [0, 1].
BOUNDS = {'f1': 30, 'f6': 10, 'f7': 5, 'f9': 7}
WEIGHTS = {f'f{i}': 1.0 for i in range(1, 10)}
# Thresholds fixed before any run: theta_C is one prompt per day of moderate
# burden (2 factor units) over 30 days; theta_B corresponds to R_j of about 3.
THETA_C = 60.0
THETA_B = 0.95


def is_prompt(row):
    # I_p: ALLOWED (allow or notice) or BYPASSED, and no standing rule approved it
    return row['outcome'] in ('ALLOWED', 'BYPASSED') and not row['matched_template']


def factors(row, rows_p, prompts_p, w_end, capacity_low, critical):
    """Raw f1..f9 for one prompt r_j of patient p (Table II)."""
    t = row['requested_at']
    f1 = sum(1 for r in rows_p if r['requested_at'] < t)
    f2 = 1 if critical else 0
    f3 = 1 if row['lawful_basis'].lower() == 'vital_interests' else 0
    f4 = 1 if capacity_low else 0
    # f5: days since t*, the last earlier similar request not BLOCKED or BLACKLISTED
    prev = [r for r in rows_p if r['requested_at'] < t and r['requester'] == row['requester']
            and r['signature'] == row['signature'] and r['outcome'] not in ('BLOCKED', 'BLACKLISTED')]
    if prev:
        delta = (t - max(r['requested_at'] for r in prev)) / DAY
        f5 = 1.0 / (1.0 + delta)
    else:
        f5 = 0.0
    f6 = len(row['purposes']) + len(row['categories'])
    f7 = sum(1 for q in prompts_p if q is not row and q['requested_at'] < t <= q['answered_at'])
    f8 = 1 if row['special'] and row['special'] != 'none' else 0
    f9 = (min(row['answered_at'], w_end) - t) / DAY
    return {'f1': f1, 'f2': f2, 'f3': f3, 'f4': f4, 'f5': f5,
            'f6': f6, 'f7': f7, 'f8': f8, 'f9': f9}


def scale(raw):
    x = dict(raw)
    for k, b in BOUNDS.items():
        x[k] = min(raw[k] / b, 1.0)
    return x


def quantify(rows_p, w_end, capacity_low, critical_times, weights=WEIGHTS,
             theta_c=THETA_C, theta_b=THETA_B):
    """Algorithm 2 for one patient. critical_times(t) -> bool gives the health
    state at t. Returns (C_p, B_p, class, per-prompt factor list)."""
    prompts = [r for r in rows_p if is_prompt(r)]
    if not prompts:
        return 0.0, 0.0, 'low', []
    per = []
    c = 0.0
    sig_sum = 0.0
    for r in prompts:
        x = scale(factors(r, rows_p, prompts, w_end, capacity_low, critical_times(r['requested_at'])))
        per.append(x)
        c += sum(x.values())
        risk = sum(weights[k] * x[k] for k in x)
        sig_sum += 1.0 / (1.0 + math.exp(-risk))
    b = sig_sum / len(prompts)
    if c > theta_c and b > theta_b:
        cls = 'high'
    elif c > theta_c or b > theta_b:
        cls = 'moderate'
    else:
        cls = 'low'
    return c, b, cls, per
