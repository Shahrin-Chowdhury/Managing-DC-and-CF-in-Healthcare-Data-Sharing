# AdaptConsent chaincodes and benchmarks

This repository has the seven chaincodes we wrote for AdaptConsent and the Caliper experiments we report in the paper. We ran everything on Hyperledger Fabric 2.3.2, on a single laptop (12 threads, 15 GB RAM), with Caliper 0.4.2 and Node 18.19.1. The original results of each run are kept in the experiment folders, so you can compare them with your own.

## What is in here

The chaincodes are in `chaincodes/`. Each one has its `vendor/` folder, so it builds without downloading anything. The network is defined in `orderer/`, `org1/` and `org2/`: three Raft orderers, two peers per organisation, one CouchDB per peer, all on `mychannel`. `config/core.yaml` is the peer configuration the scripts expect. The scripts that deploy the chaincodes are in `end-to-end/chaincode/`, and `end-to-end/identities/enroll-identities.sh` creates most of the users the benchmarks act as.

`benchmarking/` is the Caliper workspace (rename it to `Last_benchmarking/` before running, see below). The experiments used in the paper are:

- `standing-rule-overhead` for Section V-A
- `outcome-tier-coverage` for Section V-B
- `emergency-vs-standard-latency` for Section V-C
- `concurrent-unconscious-access` and `concurrent-critical-access` for the two-patient access in Section V-C
- `revocation-access-race` for Section V-D
- `revocation-staleness-window` for the identity revocation in Section V-F
- `Additional_benchmark/auto-approval-retry` for the auto-approval runs with retries in Section V-A
- `Additional_benchmark/access-refusal-coverage` for the refused access requests in Section V-F

The policy-conformance checks of Section VI use the results of these experiments. The two `Additional_benchmark` experiments have their own README, `benchmarking/Additional_benchmark/README.md`, with their setup and run order.

Most experiments have an `initial` and an `advance` stage. `outcome-tier-coverage` is a functional test with a single `functional` folder. `standing-rule-overhead` and `emergency-vs-standard-latency` also have `re_run_1` and `re_run_2`, the second and third runs reported in the paper. Each holds its own network config, and those of `emergency-vs-standard-latency` also hold their workloads. They run with `./run_stage.sh Tier_2/<experiment>/re_run_1/advance`.

Two folders sit outside the Caliper workspace:

- `fatigue_simulation/` is the off-ledger simulation of Algorithms 1 and 2 for Section V-E. It needs only Python 3 and matplotlib.
- `ledger_audit/` is the read-only request audit for Section VI. Its README explains the local path to change before running it.

## Before you start

You need Docker with Docker Compose, the Fabric 2.3.2 binaries (`peer`, `configtxgen`, `configtxlator`, `fabric-ca-client`), Go, Python 3 and Node 18 installed through nvm, because `run_stage.sh` switches to it with `nvm use 18.19.1`. Put the Fabric binaries in a `bin/` folder at the root of this repository, next to `orderer/`, because the setup scripts look for them there. Having them on your PATH as well does no harm.

The scripts still carry paths from our machine, so a few edits are needed first:

- Rename `benchmarking/` to `Last_benchmarking/`. That is the name `run_stage.sh` and `run_tiers.sh` expect for the workspace, and the relative paths in the network configs and workloads already match it.
- `run_stage.sh`, `run_tiers.sh` and the setup scripts set `ROOT` (or `R`) to our Fabric folder. Change it to the folder that holds `orderer/`, `org1/` and `org2/`. Four of the tools carry the same path near the top: `race_ground_truth.py`, `rsw_ground_truth.py`, `check_access_attribution.py` and `check_consent_attribution.py`. So do `seed_benchmarks.sh` and `_lib.sh` in `end-to-end/scenarios/`, as `FABRIC_ROOT`.
- The stage configs expect the experiments under `Tier_2/`. Make a `Tier_2` folder in the workspace and move the seven experiment folders into it. Leave `ssi-cost-under-load/` where it is, at the top of the workspace, because the staleness workload looks for it there. Leave `Additional_benchmark/` at the top of the workspace too, because its scripts run as `./Additional_benchmark/...` from `Last_benchmarking/`.
- The deploy scripts read the chaincode from `../../benchmarking_chaincodes/chaincodes/<name>`. Point `CC_SRC_PATH` at `chaincodes/<name>` in this repository.
- `enroll-identities.sh` and `enroll-onboarded-patient.sh` still point at the CAs of our older setup, on ports 7054 and 8054. The CAs in this repository listen on 17054 (Org1) and 18054 (Org2), so change the CA URLs to those ports and the `tls_cert` path to `org<N>/fabric-ca/org<N>/tls-cert.pem`.
- We did not upload any private keys. After you enroll your own identities, update the `clientPrivateKey` and `clientSignedCert` paths in each `networks/network-config.yaml`.
- `sut_containers.txt` lists the containers that `run_stage.sh` watches with docker stats. The script will not start if one of them is missing, so replace the names with the ones `docker ps` shows on your machine once the chaincodes are deployed.

## Bringing up the network

Start the CAs and create the MSPs:

    cd orderer && ./1_enrollAdminAndMSP.sh && cd ..
    cd org1 && ./1_enrollOrg1AdminAndUsers.sh && ./2_generateMSPOrg1.sh && cd ..
    cd org2 && ./1_enrollOrg2AdminAndUsers.sh && ./2_generateMSPOrg2.sh && cd ..

Then generate the channel artifacts, start the containers and set up the channel:

    cd orderer && ./2_artifact.sh && docker-compose -f docker-compose-orderer.yaml up -d && cd ..
    cd org1 && docker-compose -f docker-compose-peer.yaml up -d && ./3_createChannel.sh && cd ..
    cd org2 && docker-compose -f docker-compose-peer.yaml up -d && ./3_joinChannel.sh && cd ..

Create the benchmark users:

    cd end-to-end/identities && ./enroll-identities.sh && cd ../..

## Deploying the chaincodes

The chaincodes call each other, so deploy them in this order:

    cd end-to-end/chaincode
    ./deploy-bench-1-registration.sh
    ./deploy-bench-2-patient_id.sh
    ./deploy-bench-3-consent.sh
    ./deploy-bench-4-clinical_endorsement.sh
    ./deploy-bench-5-emergency_governance.sh
    ./deploy-bench-6-data_access.sh
    ./deploy-bench-7-account_recovery.sh

On a fresh network that is all you need. We used the `upgrade-bench` scripts only because our network already had older versions installed.

## Users the benchmarks expect on the ledger

Each setup script registers its own benchmark patients and requesters, but it also uses a few users that were already registered on our ledger:

- `emergency-vs-standard-latency`: `dr_jones`, `researcher_uni1`, `patient_alice`
- `concurrent-critical-access`: `dr_jones`, `dr_patel`, `patient_alice`
- `concurrent-unconscious-access`: `dr_jones`, `dr_patel`, `dr_smith`, `dr_reyes`, `patient_alice`
- `standing-rule-overhead`: `researcher_uni1`, `patient_bob`, `patient_eve`, `patient_jack`
- `outcome-tier-coverage`: `dr_jones`, `dr_patel`, `researcher_uni1`, `patient_dan`

Part of this can be created with `end-to-end/scenarios/seed_benchmarks.sh`, which uses `_lib.sh` and `_setup_clinicians.sh` in the same folder. It registers `dr_jones` and `dr_patel` as clinicians with emergency authority (through the two-administrator approval), `dr_smith` as an ordinary doctor, and `patient_alice` with her emergency governance record. It is safe to run more than once.

We did not keep a script for the others. `researcher_uni1` and `dr_reyes` have to be registered as active participants in the registration chaincode (the seed script leaves `dr_reyes` out on purpose), and `patient_bob`, `patient_dan`, `patient_eve` and `patient_jack` as patients in the patient_id chaincode, in the normal health state. Their certificate identities are created by `enroll-identities.sh`, except `patient_jack`, who can be enrolled with `enroll-onboarded-patient.sh`.

## Running the benchmarks

Install Caliper in the workspace:

    cd Last_benchmarking
    npm install
    cd tools && npm install && cd ..

Some experiments need data on the ledger first, such as registered participants, consents or a patient in a critical state. Run the setup script of the experiment once before its stages:

    ./Tier_2/standing-rule-overhead/setup/setup_sro.sh
    ./Tier_2/emergency-vs-standard-latency/setup/setup_epsl.sh
    ./Tier_2/concurrent-unconscious-access/setup/setup_cmuac.sh
    ./Tier_2/concurrent-critical-access/setup/setup_cmcac.sh

The outcome coverage test is run with `Tier_2/outcome-tier-coverage/functional/run_tiers.sh`. It has no setup script of its own. It sends requests as `bench_req_01` to `bench_req_06`, which `setup_sro.sh` registers, and case 9 needs `patient_crita_twoscenario` in the critical state, which `setup_cmcac.sh` creates, so run those two setup scripts first. The script will not start if `functional/cases.csv` already exists, so to repeat the test, change `OUT` near the top of the script to a new folder. The two revocation experiments have no setup script; see the last section.

Each stage is then run on its own:

    ./run_stage.sh Tier_2/<experiment>/initial
    ./run_stage.sh Tier_2/<experiment>/advance

We ran every stage once, without retries. The script writes the Caliper report, the log, a short provenance file and the docker stats into the stage folder, followed by the per-round CSV files. It will not run in a folder that already has a `report.html`, which is how we kept our original results from being overwritten. To repeat a stage, copy its `config.yaml` into a new folder next to the original, named `initial_2` or `advance_2`, and run `./run_stage.sh Tier_2/<experiment>/initial_2`. The script finds the experiment from that folder name, so the folder name must end in `initial`, `advance`, `initial_N` or `advance_N`.

For the trust validation we read every decision back from the ledger after the runs. The scripts for this are in `tools/`: `race_ground_truth.py` for the revocation race, `rsw_ground_truth.py` for the staleness test, `tier_ground_truth.py` for the outcome test and `check_access_attribution.py` for the two concurrent access experiments. Our outputs are in the stage folders: `race_trials.csv` and `race_summary.csv` for the revocation race, `rsw_trials.csv` for the staleness test, `ledger_check.txt` and `ledger_check.csv` for the outcome test, and `attribution_check.txt` for the two concurrent access experiments. The `cases.csv` of the outcome test has two recording faults of `run_tiers.sh`: its transaction IDs lost every letter `d`, and the descriptions of cases 6a and 6b contain an unquoted comma. The outcomes in it are correct, and `tier_ground_truth.py` reads the full transaction IDs from `run.log` instead.

## The two revocation experiments

These have no setup script. Their workloads create the consents they use, but they rely on users that were already on our ledger, which we prepared by hand:

- `revocation-access-race` needs `patient_jack` (Org1) registered as a patient in the normal health state, and `researcher_uni1` (Org2) registered and active.
- `revocation-staleness-window` needs five patients, `patient_frank` for the initial stage and `patient_grace`, `patient_henry`, `patient_ivy` and `patient_kate` for the advance stage. Each must be active, with an identity DID and a consent DID registered on the ledger and a matching SSI wallet. The workload loads the signing code from `ssi-cost-under-load/workloads/ssiSigning.js` and the wallets from `end-to-end/ssi_wallet/keys/`; we did not include the wallets because they hold private keys. It also uses three administrators of different roles (`identity_admin1`, `compliance_admin1`, `lifecycle_admin1`), reads `patient_alice` in the unloaded rounds, and reuses the consent created by the `emergency-vs-standard-latency` setup in the loaded rounds. Each round revokes its patient for good, so every stage needs fresh patients.

To rerun them, create these users first. `enroll-identities.sh` already enrolls `researcher_uni1` and the administrators. The patients are not in it, but `end-to-end/identities/enroll-onboarded-patient.sh <id>` enrolls one patient identity on Org1, for example `./enroll-onboarded-patient.sh patient_frank`, and each patient then has to be registered on the ledger through the patient_id chaincode. New wallets can be made with `end-to-end/ssi_wallet/wallet.py`, for example `python3 wallet.py generate patient_frank_consent --kind consent`. It needs the Python package `cryptography`, which you can install with `pip install cryptography`. It writes them to `end-to-end/ssi_wallet/keys/`, which is where `ssiSigning.js` looks for them, and the DID of each new wallet then has to be registered for its patient on the ledger. The wallet format and how the chaincode checks signatures are described in `DID_VC_FORMAT.md` next to `wallet.py`.

Our own runs of both experiments are in their stage folders: `report.html` and `RUN_PROVENANCE.txt` for each stage, and the ledger checks that read every transaction back from the ledger (`race_trials.csv` and `race_summary.csv`, written by `race_ground_truth.py`, and `rsw_trials.csv`, written by `rsw_ground_truth.py`).
