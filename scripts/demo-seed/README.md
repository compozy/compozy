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
| checkout-web      | Review the Pix checkout                                | Swarm with two assignments and a layout decision   |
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

## Record the Pix checkout Swarm

1. Run `make demo-seed`, then `make demo-live` with the same `DEMO_HOME`.
2. Open the Web app on `DEMO_PORT` (default `2124`). Select the `checkout-web` project.
3. Open **Review the Pix checkout**. The lead assigns the layout comparison and the Brazil replay review.
4. Open **Members** to see both assignments. Open **Activity** to see their turns and mentions.
5. Open **Progress** and select **Compare**. Move the divider to compare both checkout captures.
6. In **Overview**, answer the layout question. In **Messages**, send `@layout Use the revised checkout for the Brazil canary.`
7. Pause the swarm, then resume it. Send `Close the Pix review.` in the lead transcript.
8. Open **Messages** to read the final summary. The finished swarm retains its feed and captures.

To film the start, create a fresh Checkout Engineer session in `checkout-web` while live mode runs.
Send `/swarm Review the Pix checkout before the Brazil canary.` in that session.

The mock provider scripts the dialogue and replay sample. The bundled Swarm extension creates the members,
stores the messages and captures, and handles operator actions.
