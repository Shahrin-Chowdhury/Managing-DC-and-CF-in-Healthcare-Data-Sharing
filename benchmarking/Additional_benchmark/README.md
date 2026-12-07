# Auto-approval with retries and refused access

This folder has two experiments reported in the paper:

- `auto-approval-retry/` for the auto-approval runs with retries in Section V-A. Auto-approval by a standing rule committed only 24 to 28 of 90 requests at 3 TPS with one attempt per request. These runs show what happens when the client resends at once a request whose transaction failed with an MVCC read conflict.
- `access-refusal-coverage/` for the 12 refused access requests in Section V-F. It exercises the refusal paths of `data_access.RequestAccess`.

Neither experiment changes a chaincode. The scripts send transactions and queries to the running network only, and they write only inside their own folders. Every script refuses to run a second time over its own results. The original results of each run are kept in the folders, so you can compare them with your own.

## Before you start

- The network and the chaincodes must be running as described in the main README, with the identities of `end-to-end/identities/enroll-identities.sh` enrolled.
- `auto-approval-retry` needs the patients, requesters and standing rules of `Tier_2/standing-rule-overhead/setup/setup_sro.sh`.
- `access-refusal-coverage` needs the consents and patients created by `end-to-end/scenarios/seed_benchmarks.sh` (the check-up consent of `dr_smith` for `patient_alice`), `Tier_2/emergency-vs-standard-latency/setup/setup_epsl.sh` (the consent of `researcher_uni1`), `Tier_2/concurrent-unconscious-access/setup/setup_cmuac.sh` (`patient_unc_alpha` and `patient_unc_beta`) and `Tier_2/concurrent-critical-access/setup/setup_cmcac.sh` (`patient_crita_twoscenario`). Its precheck lists anything that is missing.
- `_peer.sh` holds the peer CLI helpers that both experiments source. Its line 5 sets `R` to the path of the Fabric folder on our machine. Change it to the folder that holds `orderer/`, `org1/` and `org2/` on yours.
- Run every command from the Caliper workspace, renamed to `Last_benchmarking/` as the main README explains.

## Order

Both prechecks are read only. Each must end with `PRECHECK: PASS`. If one fails, stop and look at its `precheck.log`.

    ./Additional_benchmark/auto-approval-retry/precheck.sh
    ./Additional_benchmark/access-refusal-coverage/precheck.sh

Then run the experiments:

    ./Additional_benchmark/auto-approval-retry/run_b1.sh run_1
    ./Additional_benchmark/auto-approval-retry/run_b1.sh run_2
    ./Additional_benchmark/auto-approval-retry/run_b1.sh run_3
    ./Additional_benchmark/access-refusal-coverage/run_refusals.sh

Each auto-approval run takes about 3 minutes and the refusal run about 2 minutes. Each one ends with its ledger check. To repeat a run, give it a new folder name, because a script will not write over an existing result.

## Auto-approval with retries

**The requests are the same as the auto arm of `Tier_2/standing-rule-overhead`:**
- the same `consent.RequestConsentWithFatigueCheck` call and arguments, as `researcher_uni1`;
- the patients `patient_bob` and `patient_jack`, with requesters `bench_req_31` to `bench_req_40`;
- rounds of 0.5, 1, 2 and 3 TPS, 30 s each, so 14, 30, 60 and 90 requests;
- two senders, one per patient, as the two Caliper workers were.

**The one change is the retry.** A request whose transaction fails with `MVCC_READ_CONFLICT` is sent again at once with the same consentID, up to 5 attempts in all. Any other failure is recorded and not retried.

**Why `retry_run.js` and not Caliper.** In Caliper 0.4.2 a failed transaction reaches the workload only as "failed", so an MVCC conflict cannot be told apart from any other failure. Caliper also counts every resend as a new transaction, which would lower the rate of new requests. `retry_run.js` therefore uses fabric-network 2.2.20 directly, the library Caliper runs on, with Caliper's own settings:
- the same connection profile (`networks/network-config.yaml`, a copy);
- discovery off;
- the `msp_any` commit strategy;
- the 45 s commit timeout.

**Outputs, per run folder:**
- `requests.csv`: one row per attempt.
- `summary.csv`: one row per round, with the requests sent, those committed at the first attempt, those committed after retries, those still in conflict after 5 attempts, the attempts per request and the time from first send to final commit.
- `run.log`, `RUN_PROVENANCE.txt` and `docker_stats.csv`.
- `ledger_check.txt`, from `readback_b1.py`. It checks that every committed attempt has an APPROVED history row, that no failed attempt has one, and that no consent was approved twice.

## Refused access

One `peer chaincode invoke` per case, in the style of `Tier_2/outcome-tier-coverage/functional/run_tiers.sh`.

**Setup steps inside the run (each must commit, or the run stops):**
- a pending emergency decision for `patient_unc_alpha`;
- an approved one for `patient_unc_beta`.

**Cases:**

| Case | Attempt | Expected |
|---|---|---|
| C0 | control: dr_smith with an active consent | granted |
| 1 | the requester named is not the caller | error, identity mismatch |
| 2 | a requestID that already has a decision | error |
| 3a | a consent of another patient | denied, patient binding mismatch |
| 3b | a consent of another requester | denied, consent mismatch |
| 3c | a data category the consent does not cover | denied, category mismatch |
| 3d | an expired consent | denied, consent expired |
| 4 | unconscious patient, revoked endorsement of another patient | denied, reference invalid |
| 5a | unconscious patient, emergency decision still pending | denied |
| 5b | unconscious patient, decision approved for another patient | denied |
| 6 | critical patient, caller without emergency authority | denied |
| 7 | a caller who is not registered | error (skipped if the precheck finds no such identity) |

A denial commits a decision record with `approved:false` and the reason. An error commits nothing.

**Outputs, in `functional/`:**
- `cases.csv`, `run.log` and `RUN_PROVENANCE.txt`.
- `ledger_check.txt` and `ledger_check.csv`, from `readback_b2.py`. For each case it gives the block, the validation code and the decision record, or confirms that none was written.
