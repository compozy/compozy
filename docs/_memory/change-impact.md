## Clarification multi-select and degraded provider forms (`multiselect-clarify`)

- **Domain, native tools and interfaces.** `ClarifyQuestion` carries `multiple` (accepted from the
  `compozy__clarify` tool input) and an internal truncation count; `ClarifyAnswer` carries
  `choice_indices` in the operator's marking order, and `ClarifyPending` exposes `Multiple` and
  `TruncatedChoices` on the live projection only. Answer validation now requires the shape that
  matches the question (`choice_index` for single-select, a non-empty `choice_indices` set for
  multi-select, plus optional text only when the question allows free text). The model-authored
  choice cap rises from 4 to 8; provider forms above 8 render the first 8 and report
  `truncated_choices`.
- **HTTP / UDS & OpenAPI contracts (additive only).** `ClarificationAnswerRequest` accepts
  `choice_indices`; `ClarificationPendingPayload` always carries `multiple`, `choices_only` and
  `truncated_choices`; `ClarifyAnswer` always carries `choice_indices`. Generated Go/TypeScript
  SDKs and `openapi/compozy.json` co-ship via `make codegen`. The durable `ClarifyEvent` does not
  gain `multiple` or `truncated_choices`.
- **ACP elicitation.** `items.anyOf` arrays render as multi-select and return the marked provider
  consts in the provider's declared order; the `_custom` companion still carries free text. The
  declared property type owns the dispatch, so a string property stays on the free-text path. A
  field this client cannot render — including one whose rendered choices carry duplicate labels or
  whose multi-select offers no option — is dropped (logged as `elicitation.fields_dropped`) instead
  of declining the form; the form
  declines only when nothing is renderable, with the named cause in the ACP `decline._meta`
  (`reason`, `error`). Asker-generated declines carry the same named cause. A Codex `user_note`
  companion whose parent field cannot render is released as its own free-text question instead of
  vanishing with its parent; the release pass runs after the render pass, so a companion whose key
  sorts before its parent is released too, and the released companion's answer reaches the provider
  content. Generic arrays,
  numeric/boolean fields, and enum fields without `oneOf` remain unsupported.
- **Async recovery.** When an async elicitation resumes after a transport failure, the recovery
  text carries the marked choice set: the provider values the provider received, in the provider's
  declared order, plus the trimmed companion note. The operator's selection survives the recovery.
- **Extension SDK and CLI.** `clarify/ask` and the Go SDK accept `multiple` and return
  `choice_indices`. `compozy session clarify answer --choices 1,3,5` answers a multiple question
  with one-based presentation converted to zero-based indices, and `--choices` accepts a `--text`
  companion for a question that allows free text; `--choice` stays mutually exclusive with both.
  `make cli-docs` regenerates the CLI reference.
- **Workspace isolation, config, and storage.** No config key, hook, or SQLite schema changes. The
  restart-durable attention payload gains optional `choices_only`/`multiple` flags so a rebuilt
  orphan request validates the same answer shape, and optional `answer_indices`/`answer_text` so
  the winning structured answer is persisted next to its display resolution; existing rows stay
  readable and resolved text keeps the joined labels plus any free-text companion, so a competing
  retry returns the winning set and its note. The winning companion carries its own 2048-byte
  limit — the structured winner's limit, not the 240-byte display limit — and is redacted through
  the public diagnostic redaction before it can reach persistence, so a credential typed into an
  answer never lands in the database in plain text. The durable budget is an *encoded* budget: a
  stored choice label is bounded by its JSON-encoded size, a question accepted without room for its
  answer is shortened so it keeps that room, and the answer's own overhead — the marked indices,
  the `answer_text` key and the companion's floor — is reserved before the companion is sized. An
  accepted question therefore stays answerable, and an operator's answer never fails its own
  commit.
- **Web, docs and QA.** The clarification dock marks choices and confirms explicitly
  (`aria-pressed`, disabled submit without a mark or allowed text), keeps digit keys as toggles on
  multi-select, shows the truncation warning linked through `aria-describedby`, and sends
  `{choice_indices}` (with optional text, or text alone when the question allows it) through the
  existing adapter. Selection lives in the dock's XState store. The composer does not offer text
  for a choices-only multi-select question. Stories add `Multiple`, `MultipleWithText`
  and `Truncated`; `RT-session-clarification-roundtrip.md` owns the walk.
- **Merge state (delivery note, not a defect).** `origin/main` advanced during the delivery with
  `475b37a44` (#2302), which reworked the same clarification surfaces: the clarification dock, its
  hook and its stories were replaced by a questionnaire dock and panel, the durable payload lost
  `multiple`/`answer_indices`/`answer_text`, and the choice cap returned to 4. Merging the branch
  with that rework is a textual conflict (38 conflicting files, the same count and files before this
  round's corrections); rebasing onto the rework is separate work outside this change's mandate.
  The corrections this change landed are verified against the design it implements and are
  independent of that conflict.
- **Merge state (delivery note, not a defect).** `origin/main` advanced during the delivery with
  `475b37a44` (#2302), which reworked the same clarification surfaces. This branch was reconciled
  with that rework by merging `origin/main` and resolving the 38 conflicting paths by hand, so
  both intents survive: the questionnaire of #2302 (ordered `questions` batches, `mode`,
  `description`, `recommended`, `choice_descriptions`, explicit cancellation) and the multi-select
  of #2238 (`multiple`, `choice_indices`, `truncated_choices`).
- **Scope changed by the reconciliation (operator observation, not a defect).** #2302 replaced the
  clarification dock, its hook and its stories with a questionnaire dock and Questions panel, and
  the survey's choice cap returned to 4. The multi-select therefore no longer has a surface of its
  own: it now rides the questionnaire. The three corrections that lived in the deleted dock were
  ported to the questionnaire — the per-instance truncation-notice id, the singular wording for
  exactly one omitted option, and the marked-set selection with its free-text companion. The
  companion-of-note correction stayed where it was: it is ACP-side, not dock-side, and the release
  pass in `internal/acp/elicitation_companion.go` still carries it. The multi-select choice cap
  stays at 8, above #2302's 4, because the raised cap is this change's own contract.

## Session questionnaires — 2026-12-15

- **Native tools and transports.** `compozy__clarify` accepts one question or an ordered batch
  of up to 20 items. Blocking is the default. A nonblocking native call on a live run returns
  a pending ID and delivers the answer through the existing session input queue.
  `compozy__session_clarify_answer`, HTTP, UDS and the CLI support ordered answers and explicit
  cancellation. Existing single-answer shapes and index conventions remain valid.
- **Extensibility.** ACP forms preserve provider values and selection constraints. Extension
  `clarify/ask` and the Go and TypeScript SDKs support descriptions, batches and cancellation.
  Extension calls still wait. No new IDs, config keys, hooks or grants. The existing timeout
  policy and event statuses apply.
- **Persistence and isolation.** Global migration 254 retains pending rows and indexes and
  increases the payload limit only for clarifications. Sanitized answers preserve the winner
  on retries. Only blocking questions count toward waiting for input. Requests stay bound to
  their session, profile and workspace. Cross-session actions retain target access checks.
  Pending interactions still prevent transfer to another computer.
- **Web and guidance.** The carousel and Questions panel share a draft. Cancellation discards
  the entire request. The sessions, tools, extensions and CLI guides and the official
  `compozy` native tools reference describe mode selection and answer ordering.
  See `RT-session-clarification-roundtrip` for the interaction and transport scenarios.
