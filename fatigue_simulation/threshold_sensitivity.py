"""Threshold sensitivity and per-prompt score, Section V-E of the paper.

Replays the same 10 seeds and four arms as run_sim.py and prints, per arm:
- needed requests per run and those that never passed within the window;
- the mean score C_p per prompt;
- the share of patients with C_p above theta_C = 45, 60 and 75.

Run from this folder:  python3 threshold_sensitivity.py
The printed lines are also written to threshold_sensitivity.txt.
"""
import copy, statistics, workload
from arms import ARMS, run_arm

need = {a: [] for a in ARMS}; never = {a: [] for a in ARMS}
C = {a: [] for a in ARMS}; P = {a: [] for a in ARMS}
for s in range(10):
    pts, ctx = workload.build(s)
    for a in ARMS:
        res = run_arm(copy.deepcopy(pts), ctx, a)
        need[a].append(sum(r['need_requests'] for r in res)); never[a].append(sum(r['never_passed'] for r in res))
        C[a].extend(r['C'] for r in res); P[a].extend(r['prompts'] for r in res)

lines = []
for a in ARMS:
    lines.append(' '.join([
        a, 'need/run', str(statistics.mean(need[a])), 'never', str(statistics.mean(never[a])),
        'share %.3f%%' % (100 * sum(never[a]) / sum(need[a])),
        'C per prompt %.2f' % (sum(C[a]) / sum(P[a])),
        ' '.join('thC=%d:%.0f%%' % (th, 100 * sum(c > th for c in C[a]) / len(C[a])) for th in (45, 60, 75))]))

for line in lines:
    print(line)
with open('threshold_sensitivity.txt', 'w') as f:
    f.write('\n'.join(lines) + '\n')
