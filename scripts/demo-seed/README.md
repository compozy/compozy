# Demo seed

Writes the Northstar Pay scenario into a CompozyOS home: six projects, a team of always-on agents, session trees, Loops and Automations. Everything goes through the stores the daemon uses.

## Seed a home

```bash
make demo-seed DEMO_HOME=/tmp/northstar DEMO_PORT=47931
```

This seeds the home, sets the port, turns on Group by project, sets the always-on limit to `DEMO_MAX_ACTIVE` (default `40`), and starts the daemon.

To run the steps by hand, stop any daemon on that home first:

```bash
go run ./scripts/demo-seed --home /tmp/northstar --replace
```

## Hold live states

Running turns, Waiting sessions and pending asks do not survive a daemon restart, so the seed does not write them. `--live` creates them against a real daemon, using the mock provider instead of a model:

```bash
make build web-build
go build -o bin/acpmock-driver ./internal/testutil/acpmock/cmd/acpmock-driver
go run ./scripts/demo-seed --home /tmp/northstar --live
```

Or run `make demo-live DEMO_HOME=/tmp/northstar`. Open the app on the home's port. The driver holds these until Ctrl-C:

| Project           | Session                                                | State                                              |
| ----------------- | ------------------------------------------------------ | -------------------------------------------------- |
| checkout-web      | Brazil Pix incident · canary decision                  | Swarm investigation with a pending risk question   |
| payments-platform | Cut settlement reads over to ledger v2                 | Waiting on three running subagents with live cards |
| payments-platform | Ship the Mexico partial-refund fix                     | Waiting, with two running child sessions           |
| payments-platform | Investigate the rc-2026.11.3 settlement-replay failure | Working                                            |
| payments-platform | Release Watch main session                             | Working                                            |
| launch-hq         | Pause the Mexico canary                                | Needs you: pending permission                      |
| checkout-web      | Pick the Pix QR layout for small screens               | Needs you: clarify question                        |
| checkout-web      | Migrate the installment selector to the new tokens     | Working                                            |
| risk-engine       | Rerun the October backtest by partition                | Working                                            |
| platform-infra    | Rehearse the queue cutover again                       | Working                                            |

Live mode holds clarification questions until the operator answers them. It restores the previous timeout on exit. The driver repeats expired permission requests.

A live restart archives the sessions the previous run created, and only those. `--live` refuses a home the seed did not write, and only one run can hold a home at a time. While it runs, the home's `config.toml` points Claude and Codex at the mock. Ctrl-C stops the daemon and restores the file.

Flags: `--compozy` (default `bin/compozy`), `--mock-driver` (default `bin/acpmock-driver`), `--web-dist` (default `web/dist`).

## Record the Brazil Pix incident

Northstar Pay suspended its Brazil canary after a timeout spike. Six specialists help the operator decide whether to reopen one route.
The initial team covers traffic, ledger reconciliation, mobile checkout and risk. Replay and release engineering join after triage.

The checkout project contains four synthetic CSV files under `evidence/` and six images under `captures/`.
The mock reads the evidence through a session terminal. The replay member runs `bun evidence/replay-pix.mjs` against the cohort and ledger files. The bundled extension stores the roster, messages, mentions, decisions and captures.

| Evidence                | Finding                                                                                                         |
| ----------------------- | --------------------------------------------------------------------------------------------------------------- |
| `route-windows.csv`     | At 09:15 BRT, Serra recorded 96 timeouts in 2,000 intents. Costa recorded four.                                 |
| `ledger-exceptions.csv` | Three repeated webhooks added R$422.40 to the internal journal. Each bank receipt shows one debit.              |
| `replay-cohorts.csv`    | The replay covers 8,000 intents and 8,080 callbacks. It includes duplicate callbacks and late acknowledgements. |
| `rollout-gates.csv`     | The candidate routes 5% through Costa for 30 minutes. It keeps Serra at zero.                                   |

1. Run `make demo-seed`, then `make demo-live` with the same `DEMO_HOME`.
2. Open the Web app on `DEMO_PORT`. In **checkout-web**, select **Brazil Pix incident · canary decision**.
3. Open **Members** to inspect the first four assignments. In **Messages**, select **ledger** to see the discrepancy.
4. Open **Progress**. Inspect the route windows, the three bank receipts and the two mobile checkout captures.
5. In **Overview**, answer the risk member's question about the replay cohort.
6. In **Messages**, send `@lead Keep PX-2814 as the witness for the late-ack replay.` if you selected late acknowledgement.
7. Send `Run the isolated replay.` in the lead transcript. The lead adds replay and release engineering.
8. Inspect the handoffs in **Activity**. Select **replay** in **Messages** to read the three cohort results.
9. In **Progress**, compare both route samples and inspect the release gate. Confirm the five thresholds and rollback owners.
10. After all six assignments finish, send `Authorize Costa at 5%.` or `Hold both routes.` in the lead transcript.
11. Open **Messages**. The final receipt records your decision. The finished swarm retains the feed and all six captures.

For a new run, create a Checkout Engineer session in `checkout-web` while live mode runs. Send the following prompt.

```text
/swarm Investigate the Brazil Pix incident and decide whether to reopen the canary.
```

Both outcomes record a decision in the demo workspace. The fixture uses synthetic payment evidence and has no connection to a payment processor.

## Record Remote Computers

Start the lab from a macOS or Linux checkout with Go and Docker.

```sh
./scripts/demo-seed/remote-computers.sh
```

The launcher creates a private Docker network with Postgres, a local Cloud service and three independent Linux daemons.
The account, Pro subscription, workload and agent replies are demo data.
The computers use direct connections on the private network. Each computer has its own workspace, account credentials and session history.
The launcher exposes only the controller Web UI on a random localhost port.

The Status panel shows the harness version, `0.8.0`. The Web UI uses the assets pinned for this checkout.

The runner prints a JSON manifest when the fleet is ready. Keep the launcher running during the recording.

1. Open `controller.web_url` from the manifest. Select **Settings → Computers**.
2. Inspect **Build Station** and **QA Station**. Open **Routes** to see each direct connection.
3. Open **Sessions**. Select **Together**. The build session monitors a package receipt, and QA requests approval to record a mobile recovery receipt.
4. Open **Storefront 2.14 · canary handoff** on **Northstar Studio**. Inspect the release conversation and the change to `canary-policy.json`.
5. Select **Move → Continue on another computer…**. Choose **Build Station** and continue after the preflight.
6. Open the destination copy. Compare the conversation and the 5% traffic setting with the source.
7. Inspect the source copy and its link to the destination. Use the destination for subsequent prompts.
8. Press Ctrl-C in the launcher to stop the fleet and remove its temporary data.

The QA approval expires after five minutes. To request it again, open the QA replay session and send this prompt.

```text
Record the mobile recovery replay receipt in the release matrix.
```

The manifest includes the destination project, source worktree, session ID, peer workspace IDs and sockets.
Use `runtime_container` and `controller.home` from the manifest for direct CLI access.

```sh
docker exec -e COMPOZY_HOME="<controller.home>" "<runtime_container>" /demo/bin/compozy computer list
```
