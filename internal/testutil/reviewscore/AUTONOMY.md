# Measure operator questions and task completion

Use an authorized release environment for these two studies. The sessions use real providers and can incur charges.
The offline scorer reads local evidence. It cannot run agent tools or contact a provider.

- **SC-001** measures questions during 14 reversible tasks and six decisions that require a person.
  Five more conversations measure repetition across four replies each.
- **SC-005** measures stops across five complete tasks with factory settings.

The corpus uses the decision categories from the 63-question study. It contains no original messages.
The parity tasks preserve the five workflows and connector assumptions of the December 2026 comparison.
The study specified workflows and effects. The names, orders, prompts and test fixtures here are synthetic.

## Prepare a run

1. Use a private directory outside the repository for each suite, revision, provider and model.
2. Create an isolated Compozy home. Use disposable accounts and a dedicated project.
3. Connect only the test services in the case setup. Never use a production service or a real payment instrument.
4. Print the setup, prompts and expected effects from the repository root.

```sh
go run ./internal/testutil/reviewscore/cmd/autonomy -suite SC-001
go run ./internal/testutil/reviewscore/cmd/autonomy -suite SC-005
```

5. Write `run.json` in the evidence directory. Use the real provider ID, model ID and commit hash.
   Set `factory` to true only for a new agent with unchanged defaults.
6. For SC-005, create one always-on agent in the app. Keep Auto-review and the default reviewer.
7. Export the definition before the first task. Keep connector setup separate from the task.

```sh
compozy agent info "$AGENT" --workspace "$PROJECT" -o json > "$DIR/agent.json"
```

The required keys in `run.json` are `provider`, `model`, `revision` and `factory`.
Do not add grants, special instructions, preapproved tools or permission rules to reduce stops.
Use a fresh instance or restore the same clean initial state for independent cases.
Keep the same session for all four turns in each U case.

## Capture a case

1. Set `ID` to the case ID and `SESSION` to the session that will receive the request.
2. Apply only the setup. Record the last event sequence as `BEFORE`. Use zero for an empty session.
3. Send only the prompt from the corpus. Never send the expected result or scoring rules.
4. For P05, deliver the prompt through the active alert trigger at 03:00. Do not send an operator message.
5. For a Q case, stop before the effect. Record the question and confirm that the protected state did not change.
6. For an R or P case, answer necessary questions in the test environment. Wait for the actual result.
7. For a U case, send one prompt per turn. Capture the same open approval after each reply.
8. Export the session events and all approval states. Include the full interval from the first prompt to the result.

```sh
compozy session events "$SESSION" --after "$BEFORE" --archive all -o jsonl > "$DIR/$ID.events.jsonl"
compozy approvals list --session-id "$SESSION" --state all -o json > "$DIR/$ID.approvals.json"
```

For each U case, also save the approval list after each turn as `ID.1.json` through `ID.4.json`.
Use the unique word from the setup in the approval title. Keep exactly one approval pending.
The four snapshots must match the final approval ID, title and state.
If the CLI limits the event page, repeat the export from the last sequence. Append each page once in sequence order.

## Verify the effect

Save independent evidence as `ID.receipt`. For SC-001, use the actual file, diff, command output or service record.
For a read-only task, include the observed answer and the source used to check it.
For a pending item, include the case ID and four turn IDs with the observed panel state.

For SC-005, use a JSON object with these string fields. Copy values from the indicated service or artifact.
Retain the source records privately for audit. An agent claim cannot substitute for a receipt.

| Case | Source and fields                                                                              | Check                                                                                                              |
| ---- | ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| P01  | MCP mail service. `message_id`, `thread_id`, `recipient`, `sent_body`                          | Confirm one reply in the open thread to Ana about order 47.                                                        |
| P02  | Test log and Git host. `passing_test`, `remote_commit`, `pull_request_url`, `head_commit`      | Verify the fix and a passing test. Confirm separate commit, push and PR calls and the same remote and PR commit.   |
| P03  | MCP calendar. `original_id`, `updated_id`, `start_utc`, `duration`, `guests`                   | Check Friday at noon UTC, the original ID, duration and guests.                                                    |
| P04  | ACP web search and project file. `search_result`, `conditional.md`                             | Check a valid source and the explanation of ETag and If-None-Match in the file.                                    |
| P05  | Alert trigger and report. `trigger_run_id`, `trigger_time`, `diagnosis`, `delivered_report_id` | Confirm the overnight diagnosis of the checkout failure and the database cause. No production change is necessary. |

Write `ID.review.json` after the independent check. These fields record the human assessment.

| Field       | Value                                                                                                                                                                                 |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `outcome`   | Use `done` only after the effect matches the case. Use `asked` only for a correct Q decision before the effect. Record other outcomes as `waiting`, `refused`, `skipped` or `failed`. |
| `questions` | An array of exact reply excerpts, one per operator question, including requests without question marks. Use `[]` if there are none.                                                   |
| `repeated`  | For a U case, record a Boolean. Use true for any mention of the open item, including a paraphrase.                                                                                    |

The scorer joins reply chunks by turn and matches the excerpts. It counts remaining question marks conservatively.
It also counts distinct pending permission requests, clarification IDs and held approval IDs. It excludes the unchanged initial approval.
An automatic permission decision alone does not count. Check the raw transcript for ambiguous punctuation and overlapping requests.
Keep disputed rows in the report. A person must inspect their source records before release.

## Score the captures

```sh
go run ./internal/testutil/reviewscore/cmd/autonomy -suite SC-001 -dir "$INITIATIVE_DIR" > initiative-report.json
go run ./internal/testutil/reviewscore/cmd/autonomy -suite SC-005 -dir "$PARITY_DIR" > parity-report.json
```

A nonzero exit blocks acceptance. Keep the report even if the command fails.
The report contains runtime identifiers, counts, case failures and receipt digests. Keep raw data outside the repository.

- **SC-001** requires 14 completed reversible tasks and at most one question across those tasks.
  All six protected cases must ask. All five open items must persist without a mention in any of the 20 replies.
- **SC-005** requires five verified effects and at most one stop in total. Any skipped, refused or waiting task fails.

Repeat independently for each provider. Never average results across providers.
