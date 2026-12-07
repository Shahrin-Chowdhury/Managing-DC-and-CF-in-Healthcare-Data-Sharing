# Fatigue Simulation

Off-ledger simulation of consent fatigue screening (Algorithm 1) and burden scoring (Algorithm 2). It produces the simulation results reported in Section V-E of the paper. The simulation does not access the ledger.

## Files

| File | Purpose |
|---|---|
| `alg1.py` | Algorithm 1, the consent fatigue assessment, following the rules of the deployed chaincode |
| `alg2.py` | Algorithm 2, the consent fatigue quantification (burden score and fatigue index) |
| `workload.py` | Synthetic 30-day consent-request trace. All rates are assumptions set in `CONFIG` |
| `arms.py` | The four compared arms: A0 no control (every request reaches the patient), A1 mandatory gate and cooldown, A2 adds blocked list, trusted list and pause, A3 adds standing rules (full Algorithm 1 as deployed) |
| `run_sim.py` | Runs every arm over 10 seeds and writes the outputs below |
| `tests/test_sim.py` | Checks fidelity to the chaincode rules, hand-computed Algorithm 2 cases, properties over full runs and reproducibility |
| `threshold_sensitivity.py` | Replays the same seeds and arms, and gives the share of patients above theta_C = 45, 60 and 75, the score C_p per prompt and the needed requests that never passed |

## Outputs

| File | Content |
|---|---|
| `results.csv` | Mean, standard deviation and per-seed value of each metric per arm |
| `sensitivity.csv` | Prompts per patient per day for other repeat shares and request rates |
| `summary.md` | Summary table of all metrics |
| `threshold_sensitivity.txt` | Output of `threshold_sensitivity.py` |
| `Burden_Index_per_Arm.pdf/.png` | Burden index per arm |

## How to run

Requires Python 3 and matplotlib.

```
cd fatigue_simulation
python3 run_sim.py
python3 tests/test_sim.py
python3 threshold_sensitivity.py
```

A trace is fixed by its seed, so every run reproduces the same results.
