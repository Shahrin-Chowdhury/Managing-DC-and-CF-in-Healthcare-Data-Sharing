"""Off-ledger simulation of prompt reduction (Algorithm 1) and burden scores
(Algorithm 2). Writes results.csv, sensitivity.csv, summary.md and the figure
Burden_Index_per_Arm.pdf/.png into this folder. No ledger access."""
import csv
import copy
import statistics
import matplotlib.pyplot as plt
import workload
from arms import ARMS, run_arm, summarise

plt.rcParams['pdf.fonttype'] = 42
plt.rcParams['ps.fonttype'] = 42

SEEDS = range(10)
KEYS = ['prompts_per_patient_day', 'prompt_fraction', 'redundant_prompts', 'unwanted_prompts',
        'auto_approved', 'mandatory_pass_rate', 'need_held_share', 'need_held_mean_delay_days',
        'need_never_passed', 'mean_C', 'mean_B', 'share_high', 'share_moderate']


def run(cfg, seeds):
    per_arm = {a: [] for a in ARMS}
    b_values = {a: [] for a in ARMS}
    for s in seeds:
        patients, ctx = workload.build(s, cfg)
        for a in ARMS:
            res = run_arm(copy.deepcopy(patients), ctx, a)
            per_arm[a].append(summarise(res, cfg['days']))
            b_values[a].extend(r['B'] for r in res if r['prompts'] > 0)
    return per_arm, b_values


def mean_sd(vals):
    return statistics.mean(vals), (statistics.stdev(vals) if len(vals) > 1 else 0.0)


def main():
    cfg = workload.CONFIG
    per_arm, b_values = run(cfg, SEEDS)
    a0 = [r['prompts_per_patient_day'] for r in per_arm['A0']]

    with open('results.csv', 'w', newline='') as f:
        w = csv.writer(f)
        w.writerow(['arm', 'metric', 'mean', 'sd'] + [f'seed{s}' for s in SEEDS])
        for a in ARMS:
            for k in KEYS:
                vals = [r[k] for r in per_arm[a]]
                m, sd = mean_sd(vals)
                w.writerow([a, k, f'{m:.4f}', f'{sd:.4f}'] + [f'{v:.4f}' for v in vals])
            red = [1 - r['prompts_per_patient_day'] / b for r, b in zip(per_arm[a], a0)]
            m, sd = mean_sd(red)
            w.writerow([a, 'reduction_vs_A0', f'{m:.4f}', f'{sd:.4f}'] + [f'{v:.4f}' for v in red])

    # Sensitivity: repeat share and request rate, 5 seeds each, A0 against A3
    with open('sensitivity.csv', 'w', newline='') as f:
        w = csv.writer(f)
        w.writerow(['repeat_share', 'rate_per_day', 'A0_prompts_day', 'A3_prompts_day',
                    'reduction', 'A0_mean_B', 'A3_mean_B', 'A0_share_high', 'A3_share_high',
                    'A3_mandatory_pass_rate'])
        for rep in (0.2, 0.4, 0.6):
            for rate in (1.0, 1.5, 3.0):
                c = copy.deepcopy(cfg)
                c['rate_per_day'] = rate
                c['mix'] = dict(c['mix'], repeat=rep, new=0.85 - rep)
                pa, _ = run(c, range(5))
                g = lambda arm, k: statistics.mean(r[k] for r in pa[arm])
                w.writerow([rep, rate, f"{g('A0', 'prompts_per_patient_day'):.3f}",
                            f"{g('A3', 'prompts_per_patient_day'):.3f}",
                            f"{1 - g('A3', 'prompts_per_patient_day') / g('A0', 'prompts_per_patient_day'):.3f}",
                            f"{g('A0', 'mean_B'):.3f}", f"{g('A3', 'mean_B'):.3f}",
                            f"{g('A0', 'share_high'):.3f}", f"{g('A3', 'share_high'):.3f}",
                            f"{g('A3', 'mandatory_pass_rate'):.3f}"])

    with open('summary.md', 'w') as f:
        f.write(f'# Simulation summary ({len(SEEDS)} seeds, {cfg["patients"]} patients, {cfg["days"]} days)\n\n')
        f.write('| Metric | ' + ' | '.join(ARMS) + ' |\n|---|' + '---|' * len(ARMS) + '\n')
        for k in KEYS:
            cells = []
            for a in ARMS:
                m, sd = mean_sd([r[k] for r in per_arm[a]])
                cells.append(f'{m:.3f} ± {sd:.3f}')
            f.write(f'| {k} | ' + ' | '.join(cells) + ' |\n')
        cells = []
        for a in ARMS:
            m, sd = mean_sd([1 - r['prompts_per_patient_day'] / b for r, b in zip(per_arm[a], a0)])
            cells.append(f'{m:.3f} ± {sd:.3f}')
        f.write('| reduction_vs_A0 | ' + ' | '.join(cells) + ' |\n')

    labels = {'A0': 'No control', 'A1': 'Cooldown', 'A2': 'Cooldown +\npreferences', 'A3': 'Full\n(+ rules)'}
    plt.figure(figsize=(3.5, 2.4))
    plt.boxplot([b_values[a] for a in ARMS], labels=[labels[a] for a in ARMS], showfliers=False)
    plt.title('Burden index per patient', fontsize=8)
    plt.ylabel('Burden index $B_p$', fontsize=8)
    plt.grid(True, axis='y', linestyle='--', alpha=0.5)
    plt.xticks(fontsize=7)
    plt.yticks(fontsize=7)
    plt.tight_layout()
    plt.savefig('Burden_Index_per_Arm.png', dpi=600, bbox_inches='tight')
    plt.savefig('Burden_Index_per_Arm.pdf', bbox_inches='tight')


if __name__ == '__main__':
    main()
