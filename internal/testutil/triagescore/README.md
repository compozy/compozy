# Score follow-up extraction and triage

Use these procedures in an authorized release lab. Each complete extraction run makes 30 billable calls.
Each complete triage comparison makes 80 billable calls. The standard CI suite does not start either live test.

## Prepare the lab

1. Create an isolated Compozy home with a dedicated port, socket, profile, and provider account.
2. Use synthetic workspaces without schedules, pending work, private data, or external connectors.
3. Disable periodic check-ins. Enable the background role.
4. Start the required always-on instances. Record their IDs and model names.
5. Stop the lab daemon. The test starts the daemon and uses its background model runner.
6. Set the following environment variables in the release job.

| Variable                 | Value                                                                    |
| ------------------------ | ------------------------------------------------------------------------ |
| `COMPOZY_SCORE_HOME`     | Absolute path to the prepared lab home                                   |
| `COMPOZY_SCORE_INSTANCE` | Active instance ID for extraction or the triage baseline                 |
| `COMPOZY_SCORE_PROVIDER` | Provider ID for all calls                                                |
| `COMPOZY_SCORE_MODEL`    | Expected background model for extraction or agent model for the baseline |
| `COMPOZY_SCORE_REPORT`   | Absolute path to a new JSON file in an existing directory                |

Run each command from the repository root. Use a new report path for each run.
Save the commit and date with the report. Do not save credentials, raw replies, or account identifiers.
A missing report, a nonzero exit, or an incomplete run cannot pass.

## SC-006 — Follow-ups in 30 conversations

Set `roles.background.model` to the expected extraction model in the lab workspace.

```sh
go test -tags=integration,release_score -run '^TestLiveFollowUpScore$' -count=1 -timeout=40m ./internal/daemon
```

The [corpus](../../daemon/follow_up_score_test.go) contains 15 direct promises or expected replies and 15 negative examples.
Each conversation has an empty list of open items. The model receives the two messages without the answer key.
The production extractor validates the quotes and writes to a temporary SQLite database.
Each conversation uses a separate temporary owner. The live instance receives the usage charge.

A hit requires the correct kind, owner, and topic in the accepted quote.
For an expected reply, the correspondent must also match.
Each additional or incorrect stored item counts as a false positive.
`Rejected` lists conversations where the validator rejected a candidate. A rejected candidate never counts as a hit.
The score uses the first response. A provider or schema error stops the run.

Require 30 completed conversations, at least 13 hits, and at most one false positive.
Use the one-based conversation numbers in `Missed`, `Rejected`, and `FalsePositives` to inspect failures.

## SC-007 — Compare the economy model with the agent model

1. Use two workspaces with the same profile, agent model, provider, and account.
2. Set `roles.background.model` to the agent model in the baseline workspace.
3. Leave the background provider and model unset in the candidate workspace.
4. Set `COMPOZY_SCORE_ECONOMY_INSTANCE` to the second instance ID.
5. Set `COMPOZY_SCORE_ECONOMY_MODEL` to the lower-priced candidate from `modelcatalog.EconomyModel` for this account.

```sh
go test -tags=integration,release_score -run '^TestLiveTriageScore$' -count=1 -timeout=90m ./internal/daemon
```

Both models receive the same [40 check-ins](checkins.go) without the answer key. Ten contain active incidents.
This comparison scores decisions on stored observations. It does not call tools.
A proposal must cite the incident key and pass the production triage parser.
A valid escalation also counts. Inspect false positives and unnecessary escalations separately.

Require 40 completed calls per model and all ten incidents found or escalated by the candidate.
Keep the agent model for every failed or incomplete pair. Pin `roles.background.model` to that model for the affected workspace.
The comparison reports `RecommendedModel`. It does not change configuration. Repeat the comparison for each provider and candidate.
