# Ledger Audit

Read-only audit of recorded consent requests. It produces the audit results reported in Section V-F of the paper. It uses peer queries and `qscc` block reads only, with no invoke and no chaincode change.

## Checks

1. **Requester identity.** The submitter's enrollment ID (certificate CN) of each request transaction is compared with the requester named in the request history row.
2. **Exemption grounds.** Each request passed on a declared vital-interests or legal-obligation basis is compared with the patient's health state and with any emergency decision or session recorded for the patient within 24 h. A bypass with no recorded emergency is flagged for review.

A flag marks a candidate for review, not proof of misuse.

## Files

| File | Content |
|---|---|
| `audit_requests.py` | The audit script |
| `audit_report.txt` | Summary of the audit run reported in the paper |
| `audit_flags.csv` | Every flagged request with its transaction ID, named requester, submitter and flag |

## Before running: change the local path

`audit_requests.py` contains the local path of the Fabric network on the machine where the audit was run (line 35):

```
R = '/home/shahrin/Calliper_test_ver_13_SSI/Hyperledger-Fabric'
```

Change `R` to the path of your own copy of this repository's network folder. The script uses this path to find:

- the `peer` binary in `R/bin` and the Fabric configuration in `R/config`;
- the Org1 and Org2 crypto material under `R/org1/crypto-config-ca` and `R/org2/crypto-config-ca`.

The script also assumes the following, which may need changing in `env()` and `query()` for another network:

- peers at `localhost:17051` (Org1) and `localhost:19051` (Org2) with TLS enabled;
- the identities `Admin@org1.example.com` (for `qscc`) and `compliance_admin1@org2.example.com` (for chaincode queries);
- the channel `mychannel`;
- `configtxlator` on the `PATH`.

## How to run

With the network running and the path updated, pass the patient IDs to audit:

```
cd ledger_audit
python3 -I audit_requests.py patient_dan patient_crita_twoscenario
```

The script writes `audit_report.txt` and `audit_flags.csv` next to itself.
