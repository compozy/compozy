# ACP mock fixtures

Fixtures use version `2`, named `agents`, and prompt-matched `turns` containing ordered
`steps`. Use typed `match.turn_source` and `match.user_text` to select a turn. The mock
driver runs as an ACP agent subprocess; see `testdata/` for complete fixtures.

## Preparing the driver

The Go CI shards build `cmd/acpmock-driver` once per job before running scenarios,
with a separate five-minute setup budget. `COMPOZY_TEST_ACPMOCK_DRIVER_BIN` points
every package and integration step in that job at the same executable. This keeps
cold compilation out of scenario setup without changing any assertion or test
deadline. The local fallback still builds lazily with its existing bounded context
and shares the result across concurrent callers in each package process; its
owning test clears the CI override so that fallback remains exercised.

## Calling hosted native tools

`native_tool_call` executes a real native tool from the agent process through the
`compozy-hosted-tools` stdio MCP server injected in ACP `session/new` or `session/load`.
It uses MCP `tools/call`; no operator API invocation or synthetic tool response is involved.

```json
{
  "kind": "native_tool_call",
  "tool_id": "compozy__subagent_delegate",
  "tool_call_id": "delegate-child",
  "raw_input": {
    "task": "child work",
    "title": "Fixture delegation",
    "target": { "agent": "subagent-worker" }
  }
}
```

- `tool_id` must identify a `compozy__` native tool. `tool_call_id` is required and is
  forwarded as MCP `_meta.toolCallId` and used by both ACP session updates.
- `raw_input` is a required JSON object. Use `{}` for a tool without arguments.
- Both ACP events identify the hosted tool in `_meta.claudeCode.toolName`.
  The initial `tool_call` has status `in_progress` and uses `tool_id` as its default title.
  The fixture can override the initial title with `title`.
  The final `tool_call_update` omits the title.
- The driver sends the MCP text and the actual result in `tool_call_update`.
  It uses structured content for `rawOutput` when available. Otherwise, it uses MCP content.
- Successful calls finish as `completed`; MCP error results finish as `failed`.
  Transport failures emit a failed update and fail the prompt. Prompt cancellation cancels
  the pending MCP request.
- `status`, `raw_output`, and `content_text` cannot script a native result. Use the existing
  `tool_call` step when a scenario intentionally needs synthetic ACP events.
- Agents with this step connect their hosted MCP server at session initialization and reuse
  that connection across calls and turns. This preserves the single-use bind nonce. The
  connection closes on session close or driver shutdown. Fixtures without native calls
  continue to leave the injected server untouched. Sessions the daemon starts without that
  server, such as Goal judges, still start; only a native step executed there fails.

`testdata/hosted_protocol_fixture.json` leaves hosted MCP unopened for tests that own the
provider-side stdio client themselves. Use `hosted_native_tools_fixture.json` when the agent
process owns native calls. A launch admits one active client; protocol tests must acknowledge
the initial tool catalog before changing sources to exercise reloads from a served catalog.

`testdata/native_tool_delegate_fixture.json` supplies `subagent-delegator` and
`subagent-worker`. Register both under those agent names, prompt the parent with
`delegate child work`, and inspect its transcript for `delegate-child`. The parent discovers
capabilities, delegates asynchronously, and ends its turn; the worker answers and the
parent accepts the synthetic completion wake. This fixture can be used by browser E2E.

Subagent steering fixtures may set agent `steer_outcome` to `injected`, `failed`, or
`pending_injection`. Pending injection returns acceptance without an ACP completion channel.
A `driver_control` step with `action: "wait_for_steer"` waits on the steering request,
then continues the scripted turn to its normal completion. Use `block_until_cancel`
when the integration test must hold the pending window open across another child settlement.
Native-tool steps may set `omit_tool_call_id: true` to omit provider `_meta.toolCallId`
while retaining the transcript tool ID; this exercises the hosted request-ID fallback.

A `fail_prompt` driver control may set `when_path_missing` to a path relative to the driver's working
directory. The step then fails the prompt only while that path is absent and otherwise lets the turn
continue. `testdata/provider_error_fixture.json` agent `signin-agent` uses `.provider-credential` this
way to stand in for a provider sign-in that a lab removes and restores (`RT-provider-auth-recovery`).

## Per-model session config options

`config_options` advertises the options returned by `session/new`. A value may also set
`when_selected`, which replaces the session's whole option set once
`session/set_config_option` accepts that value. Use it when the provider reannounces its
controls per model, such as a thought-level selector whose values depend on the selected
model; without it every model keeps one shared value list.

```json
"config_options": [
  {
    "id": "model", "name": "Model", "category": "model", "current": "gemini-4-argon",
    "values": [
      { "value": "gemini-4-argon",
        "when_selected": [
          { "id": "model", "name": "Model", "category": "model", "current": "gemini-4-argon",
            "values": [{ "value": "gemini-4-argon" }, { "value": "gemini-4-hydrogen" }] },
          { "id": "thought_level", "name": "Thinking", "category": "thought_level",
            "current": "medium",
            "values": [{ "value": "low" }, { "value": "medium" }, { "value": "high" }] }
        ] },
      { "value": "gemini-4-hydrogen",
        "when_selected": [
          { "id": "model", "name": "Model", "category": "model", "current": "gemini-4-hydrogen",
            "values": [{ "value": "gemini-4-argon" }, { "value": "gemini-4-hydrogen" }] },
          { "id": "thought_level", "name": "Thinking", "category": "thought_level",
            "current": "medium",
            "values": [{ "value": "low" }, { "value": "medium" }, { "value": "high" },
                       { "value": "xhigh" }] }
        ] }
    ]
  }
]
```

- The accepted `session/set_config_option` response returns the replacement set, and later
  selections use it. Declare the model option again in the replacement when model switches
  must stay possible.
- Nested `when_selected` entries are honored, so switching back can restore the first
  model's values.
- A value's own `when_selected` wins, so two branches can advertise the same value with
  different replacements. A value advertised without `when_selected` reuses the tree-wide
  definition for that option id and value; validation rejects it when the tree scripts
  replacements that still differ after normalization (trimmed fields, labels defaulting to
  the value, `reject_set` flags), and names the conflicting paths.
- `"when_selected": []` replaces the advertised controls with none; omitting the field
  keeps the behavior above.
- `reject_set` inside a replacement applies while that replacement is the active set, and
  the rejected selection leaves the current value unchanged.
- Validation rejects a replacement whose `current` is not listed in its `values`, reporting
  `...config_options[i].values[j].when_selected[k]`.
- Sessions stay isolated: another session keeps the advertised template.
