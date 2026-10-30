First initial run, 21 October 2026, 20:37:58 to 20:39:33 IST. Files kept
unchanged. COMPLETE, 2 of 2 rounds, 300 of 300 transactions committed, 0 failed.

Superseded because the workload misread RequestAccess's returned value: it
read TxStatus.GetResult(), which the gateway connector leaves null, so every
committed call was counted as denied (approved=0 denied=150 per round, in
run.log, access_outcomes_per_round.csv and the Word report). The ledger
shows all 300 decisions approved (ListAccessDecisionsForPatient as
compliance_admin1, read-only): 150 for patient_alice "consent approved",
150 for bench_epsl_critical_patient "critical emergency access",
overrideUsed true. The workload was fixed and the initial stage re-run in
the parent folder.
