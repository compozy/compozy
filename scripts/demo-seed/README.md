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
| checkout-web      | Pix copy action on small screens                       | Finished swarm: delivered, with two items for you  |
| checkout-web      | Installment fee guide                                  | Finished swarm with only a summary                 |
| checkout-web      | Saved-card checkout plan                               | Paused swarm with one open assignment              |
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

A live restart archives the sessions the previous run created, and only those. `--live` refuses a home the seed did not write, and only one run can hold a home at a time. While it runs, the home's `config.toml` points Claude and Codex at the mock, with no sign-in. The host needs no provider CLI and no provider account. Ctrl-C stops the daemon and restores the file.

Flags: `--compozy` (default `bin/compozy`), `--mock-driver` (default `bin/acpmock-driver`), `--web-dist` (default `web/dist`).

Set `COMPOZY_CLOUD_URL` to run the daemon against another cloud. The staging demo computer (`infra/demo-computer`) uses it.

## Record a product demo clip

Run `make demo-seed`, then `make demo-live`, with a `DEMO_HOME` and `DEMO_PORT` that no other session uses.
The `product-demo` skill in `pedronauck/skills` covers the script, camera motion and render checks.

- Record the final take in the first 15 minutes of live mode. The mock sends messages again over time.
  A conversation showed a second copy of its lines after about 30 minutes, and six copies after about 90 minutes.
- Browser probes leave tabs and open panels in the daemon's layout. Seed the home again before the final take.
- Each new seed changes the workspace and live session ids. Open sessions through the sidebar. Do not hardcode a route.
- Give the window its full size. A narrow window wraps the Loop run detail word by word.
- A running Loop run page shows progress bars and live state. It is a strong end frame.

Hide the mock toasts for a clean shot:

```js
await page.addStyleTag({
  content: '[data-sonner-toaster],section[aria-label^="Notifications"]{display:none!important}',
});
```

These targets worked on 2026-11-09. Confirm them with a browser probe before you write a script:

| Element              | Target                                                                              |
| -------------------- | ----------------------------------------------------------------------------------- |
| Live session row     | `role=button` with a name that matches `Session badge: running <title>`             |
| Subagents toggle     | `role=button[name="2 subagents"] >> nth=0`                                          |
| Always-on avatar     | `role=button[name="Infra Drift · platform-infra · Needs you"]`                      |
| Project row          | `role=button[name="platform-infra 9"]`                                              |
| Folder               | `role=button[name="Queue cutover 4"]`                                               |
| Subagent in the list | `role=button[name="Open Drain the old queue · claude · Opus 5 · Code implementer"]` |
| Drawer divider       | `role=separator[name="Resize drawer"]`                                              |
| Close drawer         | `role=button[name="Close drawer"]`                                                  |
| Top bar              | `role=button[name="Command palette"]`                                               |
| Dock                 | `role=button[name="Loops"]` in the `Dock` navigation                                |

A `text=` target on a session row lands on a child that the row covers. Use the role target.

Screens worth showing: `/`, `/loop-runs`, `/loop-runs/loopr_northstar_settlement_audit`, `/loops/market-rollout-review/editor`, `/sessions` and `/agents/product-lead/sessions/sess_northstar_launch_decision`.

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
3. Open **Team** to inspect the first four assignments. In **Conversation**, select **ledger** to see the discrepancy. Open the report of **traffic** to read its complete text.
4. Open **Overview**. In the images, inspect the route windows, the three bank receipts and the two mobile checkout captures.
5. In the same view, answer the risk member's question about the replay cohort.
6. In **Conversation**, send `@lead Keep PX-2814 as the witness for the late-ack replay.` if you selected late acknowledgement. The message shows **Waiting** until the lead reads it.
7. Send `Run the isolated replay.` in the lead transcript. The lead adds replay and release engineering.
8. Inspect the handoffs in **Activity**. Select **replay** in **Conversation** to read the three cohort results.
9. In the images of **Overview**, compare both route samples and inspect the release gate. Confirm the five thresholds and rollback owners.
10. After all six assignments finish, send `Authorize Costa at 5%.` or `Hold both routes.` in the lead transcript.
11. Open **Conversation**. The final receipt records your decision. The finished swarm retains the feed and all six captures.

For a new run, create a Checkout Engineer session in `checkout-web` while live mode runs. Send the following prompt.

```text
/swarm Investigate the Brazil Pix incident and decide whether to reopen the canary.
```

Both outcomes record a decision in the demo workspace. The fixture uses synthetic payment evidence and has no connection to a payment processor.

## Record Remote Computers

Start the lab from a macOS or Linux checkout with Go and Docker. Keep this terminal open during the walkthrough.

```sh
./scripts/demo-seed/remote-computers.sh > /tmp/sidecar-demo.json
```

The launcher creates a private Docker network with Postgres, a local Cloud service and two independent Linux daemons.
**Laptop** and **Cloud VM** use separate homes and direct connections. Each has a clone of the Sidecar search app.
Only **Cloud VM** has the **docs-indexer** project. Its indexer reads Markdown and writes a search catalog.
The agent replies and Pro account are fixtures. The agents execute Node commands in the selected workspace.
The launcher exposes the Laptop Web UI on a random loopback port. The Status panel reports the harness version, `0.8.0`.
The Web UI uses the assets pinned in this checkout.

### Run a project on Cloud VM

1. Open the manifest's `controller.web_url`. In **Settings → Computers**, inspect **Cloud VM** and its direct route.
2. Open **docs-indexer** on **Cloud VM**. Open **Rebuild the docs search index** and inspect the first three indexed guides.
3. Send `Rebuild the docs index.` The agent starts a terminal on Cloud VM and waits for the incoming guide.
4. Switch to **sidecar** on **Laptop**. In another terminal, publish the new guide on the VM.

```sh
manifest=/tmp/sidecar-demo.json
container=$(jq -r .runtime_container "$manifest")
indexer=$(jq -r .remote_project "$manifest")
docker exec "$container" sh -c 'cd "$1" && cp incoming/terminal-sessions.md guides/.incoming && mv guides/.incoming guides/terminal-sessions.md' sh "$indexer"
```

5. Return to the remote session. Open `reports/index-summary.md` in **Files**. It lists four guides, including **Terminal sessions**.

### Continue work from Laptop

1. Open **Add prefix search to Sidecar** on **Laptop**. Inspect the `search.js` change in the session worktree. The daemon generates its name.
2. Read the conversation. The command `node search.js term` returns **Terminal sessions**.
3. Select **Move → Continue on another computer…**. Choose **Cloud VM** and continue after the preflight.
4. Open the destination copy. The agent reruns the search and reports the result in the conversation.
5. Inspect the source copy and its link to the destination.
6. Press Ctrl-C in the launcher to remove the containers, network and temporary data.

The manifest identifies the source session and worktree, destination project, remote indexer workspace and remote indexer session.
The following command queries the Laptop CLI in the running container.

```sh
docker exec -e COMPOZY_HOME="$(jq -r .controller.home "$manifest")" "$container" /demo/bin/compozy computer list
```

## Refresh product images

The **Product captures** workflow uses a fresh Northstar Pay home, the mock provider and Chromium.
Start it manually or include `[capture]` in a non-main branch tip commit.
The workflow stores JPEG candidates for seven days. It cannot publish them.

1. Download the `northstar-product-captures` artifact from the workflow run.
2. Inspect every image for current navigation, accurate content, complete text and settled data.
3. Inspect the `qa` folder at 320 and 2560 pixels in both themes. Never publish the `qa` or `review` folders.
4. Copy the selected images into `imgs/readme/`, `packages/site/public/images/landing/` and `packages/site/components/marketplace/assets/`.
5. Keep the original dimensions. Update the alt text in both site languages and the README.
6. Keep the release images in `packages/site/public/images/changelog/` unchanged.
