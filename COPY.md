# Copy System: CompozyOS

One product language across CompozyOS marketing, documentation, runtime UI, CLI help, release copy, package metadata, OpenGraph metadata, examples, and launch material.

`COPY.md` is the verbal counterpart to `DESIGN.md`.

- `DESIGN.md` governs visual grammar: colors, type, layout, depth, motion, iconography, and visual content rules.
- `COPY.md` governs product language: positioning, claims, proof, vocabulary, voice, CTA patterns, public documentation prose, release language, and microcopy.

If the two files overlap, use this split: `DESIGN.md` decides how the surface looks; `COPY.md` decides what the surface is allowed to say.

## 1. Purpose & Source Hierarchy

Use `COPY.md` before changing any public or product-facing text:

- marketing landing copy in `packages/site/components/landing/`
- blog, launch posts, changelog, and metadata in `packages/site/content/`
- docs in `packages/site/content/docs/` and `packages/site/content/docs-pt-BR/`
- OpenGraph, SEO, site config, social snippets, and package descriptions
- web UI labels, headings, empty states, errors, onboarding text, settings text, and toasts
- CLI help and generated docs source text
- README, SDK, example, extension, and marketplace copy
- release notes and public PR descriptions

Canonical sources, in order:

1. **Runtime truth:** implemented code, generated API/CLI references, tests, release artifacts, and `make verify` evidence.
2. **Product vocabulary:** `docs/_memory/glossary.md`.
3. **Standing engineering posture:** `docs/_memory/standing_directives.md`.
4. **Visual grammar:** `DESIGN.md`.
5. **Current public surfaces:** `packages/site/`, `web/`, SDK packages, and generated references.
6. **Planning evidence:** `.compozy/tasks/*`, `.codex/plans/*`, and `.compozy/tasks/site-copy/analysis/*`, only when their claims still match current runtime truth.

Runtime truth beats copy preference. Generated API/CLI references beat paraphrase. The glossary beats older RFCs, old task artifacts, and stale public copy.

## 2. Positioning Snapshot

### Canonical One-Liner

CompozyOS is the autonomous control plane for your agents: it keeps every agent session visible and steerable and lets always-on agents check in on their own, without anyone watching each terminal.

### Short Pitch

The bottleneck stopped being the model. It became managing the sessions. Someone running Claude Code, Codex, and Cursor in parallel ends up with five terminals, a prompt typed into the wrong one, and no clear view of which agent is waiting on them. CompozyOS gives those agents one control plane: sessions side by side, always-on agents that check in on their own, handoffs between sessions, and approvals in the desktop app, with the same state available through CLI, HTTP/SSE, UDS, and tools. Loops, triggers, permissions, and automation come built in, so there is no stack to assemble around it.

### Product Category

Use `operating system for AI agents` (or `agent operating system`) as the category descriptor and **CompozyOS** whenever naming the product. Use `compozy` only for the command and its technical identifier family. The category is a supporting label, never the headline claim: the promise is the control plane (every agent session visible and steerable), and the category explains what kind of product delivers it. The OS claim rests on the assembled, integrated system, not on a desktop metaphor or a feature count.

### Hero Lock

> **The autonomous control plane for your agents.**
>
> See and steer every Claude Code, Codex, and Cursor session. Always-on agents check in on their own, and you step in only when one needs you.

Use the headline and subhead together, verbatim, on the landing hero, with `An operating system for AI agents` as a small category label near them. The product UI is the hero image. A terminal appears only as the "before" picture or on docs surfaces.

Two retired heroes must not reappear on any evergreen surface:

- "The system around the agent, already built." It sold the absence of assembly work, while the problem people feel is keeping track of many sessions at once. "Already built" stays available in prose as proof that nothing needs assembling; it is never the headline.
- "The only true OS for AI agents" and its OS-test definition. It led with architecture and category purity, which are mechanisms, never the promise.

Dated launch posts that already shipped either line stay as history.

### Primary Promise

People see and steer every agent session they run, and get advanced, continuous agent work (loops, scheduled automation, permissions, approvals, supervision) without assembling or maintaining the system around the agent. The work stays durable and inspectable, and agents can manage the same runtime through structured surfaces.

### Differentiator Ladder

Lead with the control plane, then prove it through the connected parts:

1. **A control plane for every session:** sessions from different agent CLIs, always-on agents, handoffs, and approvals share the product UI, so the person knows which agent needs them without checking each terminal.
2. **Already built:** loops, triggers, permissions, approvals, automation, supervision, and the OS shell arrive as one product. The claim is that there is nothing to assemble; a feature count is not the claim.
3. **Runs the agents people already use:** ACP-compatible agent CLIs (Claude Code, Codex, and Cursor) plug in as drivers. CompozyOS is not another boxed agent competing with them.
4. **One runtime, one state model:** execution, tasks, loops, permissions, automation, coordination, and the shell stay connected because they are core objects of the same local-first runtime, not plugins. One Go binary and SQLite-backed daemon keep the work durable, resumable, and inspectable. This is why the system does not feel stitched together; it is the mechanism behind the promise, never the headline.
5. **Built to be built on:** extensions, hooks, skills, capabilities, SDKs, MCP, and native tools plug into daemon-owned registries and public contracts.
6. **Shared control, bounded autonomy:** web, CLI, HTTP/SSE, UDS, and tools expose the same runtime state to people and agents; approvals, claim tokens, leases, safe spawn, and coordinator handoff keep autonomous work observable and recoverable.

### What CompozyOS Is Not

Use the glossary as the authority. In public copy, keep these boundaries clear:

- CompozyOS is not another agent or assistant. It runs the ACP-compatible agent CLIs people already use; agent neutrality is a feature line, never the headline promise.
- CompozyOS is not a desktop shell placed over an agent CLI. The shell is one surface over a daemon-owned operating system.
- CompozyOS is not a workflow engine. Capabilities are interpretive, not deterministic programs.
- CompozyOS is not an MCP replacement. MCP integrates into CompozyOS.
- CompozyOS does not compete on owning a wire protocol. It competes on the integrated runtime, extension surface, observability, and depth of coordination.

## 3. Message Architecture

### Primary Narrative

The autonomous control plane for your agents.

The bottleneck stopped being the model. It became managing the sessions. CompozyOS keeps every agent session visible, lets always-on agents check in without being asked, and calls the person only when a decision is theirs. Underneath that view, making agents work continuously is still an engineering project. The advanced techniques (reliable loops, triggers, scheduled automation, permissions, approvals) stay with the few who can assemble the system around the agent. CompozyOS lowers that floor: it ships the entire agent stack as one product, so the operating expertise comes built in. The parts already work together: a task can start a session, permissions bound it, people can see and steer it, and another agent can continue the work without rebuilding the context by hand.

The enemy in public copy is the DIY agent stack (agent CLI + loops + triggers + cron and webhooks + permissions + approvals + observability + glue scripts), never a named rival. Architecture ("one runtime, one state model") explains why the system holds; it never leads.

### Secondary Narrative

Built to be built on.

CompozyOS exposes extensions, hooks, skills, capabilities, SDKs, MCP, native tools, and structured control surfaces as parts of the operating system. Agents do not only run on the system; they can operate it through the same contracts people use.

### Proof Pillars

Every major copy surface should draw from one or more proof pillars.

| Pillar            | Claim Shape                                                                         | Proof to Prefer                                                                                                |
| ----------------- | ----------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Assembled System  | The whole agent stack ships in one product; there is nothing to assemble.           | An install-to-first-Loop journey that needs no outside tooling; the built-in surfaces in generated references. |
| Integrated System | Work, state, policy, automation, coordination, and the OS shell stay connected.     | A real task/session/loop journey that crosses those surfaces without duplicate state.                          |
| Durable Runtime   | Sessions survive beyond one terminal interaction and remain inspectable.            | Session CLI, event databases, SSE, UDS/HTTP parity, web session views.                                         |
| Shared Control    | People and agents operate the same daemon-owned state through structured surfaces.  | CLI `-o json`, HTTP/UDS endpoints, native tools, hosted MCP projection, truthful web views.                    |
| Bounded Autonomy  | Work ownership is token-fenced, leased, observable, and recoverable.                | Task claim, heartbeat, complete/fail/release, coordinator state, safe spawn.                                   |
| Extensibility     | Public contracts let the operating system grow without bypassing runtime ownership. | Host API, hooks, extensions, skills, capability catalog, SDKs, and tool registry.                              |

### Feature Priority by Surface

- **Homepage:** the control plane promise first (every agent session visible and steerable, shown through the product UI), built-in capability proof second (create, automate, supervise, nothing to assemble), agent neutrality and extensibility third. Architecture appears only as a why-it-holds caption.
- **Runtime docs:** the reader's problem first, architecture second.
- **Web UI:** truthful state and the person's next action first, marketing language last.
- **CLI help:** exact verb behavior first, product narrative only when it clarifies intent.
- **Changelog:** merged behavior and breaking changes first, no aspirational roadmap.
- **Blog/launch:** narrative is allowed, but every concrete claim still needs evidence.

## 4. Audience & Surface Intent

| Audience                                              | Reader Job                                                                                                        | Proof They Need                                                                                                                 | CTA Style                                                            |
| ----------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| Developers and technical operators running agent work | Get advanced, continuous agent work (loops, automation, approvals) without assembling the stack around the agent. | A clear install path, a first Loop or automation that works, visible session state; commands and event history one step deeper. | `Install the runtime`, `Start the daemon`, `Open the runtime docs`.  |
| Agent/runtime developers                              | Understand extension points and daemon contracts.                                                                 | APIs, SDKs, tool registry, hooks, capabilities, generated references.                                                           | `Build an extension`, `Read the Host API`, `View the tool registry`. |
| Contributors                                          | Work safely in the repo and preserve product semantics.                                                           | Glossary, AGENTS/CLAUDE instructions, tests, task specs.                                                                        | `Read the contributor path`, `Run the verification gate`.            |
| Evaluators                                            | Decide whether CompozyOS is different from local CLIs, harnesses, MCP, A2A, and workflow engines.                 | Sharp positioning, named constraints, honest maturity, sourced comparison.                                                      | `Compare the runtime`, `See what ships today`.                       |

Today's product experience is technical: terminal install, local daemon, CLI, `config.toml`. Split the claim in two and keep the halves apart.

- **Register is present tense.** Every end-user surface reads plainly today: everyday words carry the claim, and the exact mechanism stays one step away (a linked reference, expandable detail, or secondary text), not in the first sentence. This is an obligation on the surface, met now.
- **Audience is future-framed.** Present-tense audience claims stay within developers and technical operators. People who don't write code are not served by the current workflow, because install, setup, and configuration still require a terminal. That path is served when it ships.

A plainly written surface is never evidence that the workflow reaches a broader audience. Write plainly now; claim the audience later.

## 5. Voice & Editorial Rules

CompozyOS copy is people-first, plain-spoken, and calm-confident. It writes plainly for the people who run agent work today: developers and technical operators. Plain language is an obligation on every end-user surface now, and it is still not an audience claim — writing plainly does not mean the current workflow serves people who don't write code. Everyday words carry the claim; the mechanism stays one step away as proof, never as an entry fee.

### Voice

- Direct, specific, and grounded in shipped behavior.
- Calm, not cute.
- Plain, not vague.
- Confident, not inflated.
- Person-first: speak to the person whose work the agents are doing, never to an abstract "user," and never through protocol jargon. Today that person is a developer or technical operator; keep the language plain anyway.
- Product-led: CompozyOS is usually the subject.

### Style Rules

- Prefer nouns and mechanisms over adjectives.
- Prefer short sentences when making claims.
- Lead with outcomes, then mechanism, then proof.
- Prefer the everyday verb over the runtime noun on first contact: agents keep working after the tab closes; the session mechanism follows for readers who want it.
- **Define on first use.** On end-user surfaces a runtime term arrives in a fixed shape: plain label, one clause of gloss, canonical term one step deeper (tooltip, detail view, inspector, or linked reference). Reference docs may assume the term. This is a rule, not a preference — a runtime noun with no gloss and no deeper canonical term does not ship.
- Use second person in docs and how-to copy when it helps the reader act.
- **Second person is the default in UI microcopy, onboarding, empty states, and approvals.** These surfaces are talking to the person whose work is running; `you` is the plain choice there, not a sales device.
- Use `you` sparingly in marketing. It should sharpen the reader's job, not turn every line into sales copy. The sparing rule is marketing-scoped and does not reach the UI surfaces above.
- Do not use `we` or `our` in marketing body copy. Use the product as the subject: `CompozyOS does...`, `The runtime keeps...`.
- No emoji, exclamation marks, or hype punctuation.
- No fake urgency.
- No fabricated testimonials, logos, stats, benchmarks, or maturity claims.
- Sentence case for headings and labels unless the UI component or design system requires uppercase mono metadata.

### Copy Rhythm

Good CompozyOS copy often has this shape:

1. Name the reader's problem.
2. State the product capability.
3. Prove it with a runtime mechanism, command, protocol object, or artifact.

Example:

> Agents should not stop working when a session window closes. CompozyOS keeps them in durable sessions — with saved history, resumable state, and the same view from CLI, API, and web.

## 6. Vocabulary & Naming

The glossary is authoritative. This section lists the terms most likely to appear in public copy.

### Product Names

| Term        | Use                                                                                                                                                                                                                                       |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CompozyOS` | The public product name in prose, UI, package descriptions, calls to action, and formal category language. It names the complete system: runtime, daemon, work model, automation, permissions, OS shell, extensibility, and coordination. |
| `compozy`   | The CLI command and technical identifier family. Keep the binary, `COMPOZY_*` environment variables, module path, `@compozy/*` packages, formula, sockets, config paths, and `compozy__*` tool IDs unchanged.                             |

### Canonical Example Trio

When public copy needs to name 2–3 specific agent CLIs as examples (hero subhead, runtime intros, installation prerequisites, blog narrative, project overviews), use this trio in this order:

> Claude Code, Codex, and Cursor.

Why this trio: these are the most recognizable ACP-compatible CLIs in the current CompozyOS ecosystem. Older copy used Claude Code, OpenClaw, and Hermes, or Gemini CLI and Pi, as the canonical examples. Replace those inline lists with the trio above unless the surrounding sentence has a specific reason to name a different driver (for example, a CLI-specific command example or a comparison to a named runtime).

The full enumeration of supported drivers lives in `packages/site/components/landing/provider-data.ts` (`BUILTIN_PROVIDER_INTEGRATIONS`). When public copy needs the total count, derive it from `BUILTIN_PROVIDER_COUNT` instead of hardcoding a number.

### Factory Vocabulary

"Software factory" / "agent factory" name the workload people build on top of CompozyOS — a standing, mostly-autonomous pipeline that turns outside signals into shipped software, with humans at chosen gates. Rules:

- Factory describes what runs **on** CompozyOS, never the product itself. Approved bridge line: "The OS your agent factory runs on." CTA form: "Build your factory on it."
- Never adopt `Factory` as a CompozyOS product or feature name. The noun is occupied in this space (Factory.ai claims the "software factory" category; Mastra ships "Mastra Factory").
- Never write `AI factory`. That phrase is NVIDIA's and means a datacenter that manufactures intelligence, not a software process.
- Keep the anti-cage framing: an OS gives agents general capability with safe boundaries; a factory built on it is not a rigid assembly line. (Context: Garry Tan's "Foxconn factories for your agents" critique, 2026-06.)

### Positioning Vocabulary

- `the agent stack` / `the DIY agent stack`: the pile a user otherwise assembles and maintains around an agent CLI (loops, triggers, cron and webhooks, permissions, approvals, observability, glue scripts). This is the canonical problem name in marketing copy; the enemy is the stack, never a named rival.
- **The second enemy**, for people who never assemble a stack: work redone by hand, agents that forget what already happened, and results nobody can verify. Name it in plain outcomes — never as a persona, never as a named rival, and never as a claim that those people are served today.
- `Batteries included.`: the label and headline form of the completeness claim. In prose use `comes built in`, `already built`, or `nothing to assemble`. Never `full-feature`.
- `simple` / `easy`: only with a measured metric behind them; until then use `assembled`, `complete`, `built in`.
- `wedge`: banned in all public copy; say `developers first` or `we start with`.
- `one workspace` / `all your agents in one place`: banned as promise framing. Agent neutrality is a feature line ("runs the agents you already use"), never the headline.

### Runtime Terms

- `ACP`: Agent Client Protocol — the standard CompozyOS uses to talk to agent CLIs. Expand it on first use in end-user prose; reference and protocol docs may use the acronym directly.
- `daemon`: the local background runtime process.
- `control surface`: a human/agent-operable surface — CLI, HTTP/SSE, UDS, or web UI — over the same daemon state.
- `session`: a durable managed agent run. Prefer `session` over `chat`.
- `event ledger`: durable event history. Use only when the implementation exposes the relevant event trail.
- `workspace`: project root and scoped runtime context.
- `tool registry`: daemon-owned tool identity, policy, discovery, and execution.
- `toolset`: grouped exposure or policy set for tools.
- `hook`: typed lifecycle dispatch. Do not call hooks a generic event bus.
- `extension`: package that can provide resources, capabilities, and Host API actions.

### Restart & Reconnect Terms

- Menubar status while the runtime answers and still resumes sessions after a restart: the pill reads "Resuming" and the step position ("Resuming 3/5"); a step with no name shows "Resuming" alone. Its tooltip title is "Resuming after a restart", then "You can read your sessions now. Sending opens again when this finishes.", then the steps in order: "Restoring your agents" · "Reconnecting subagents" · "Resuming interrupted sessions" · "Restoring monitors" · "Checking the session list". The accessible name is the current step and its position ("Resuming interrupted sessions, step 3 of 5"), or "Resuming your sessions" for a step with no name. Never show the runtime's step identifier.
- Boot window, waiting on another process: "Another update or restart is in progress (process {pid}). CompozyOS continues when it finishes." (drop the parenthesis when the process is unknown), status word "Waiting". It is a wait, never an "attempt".
- Boot window, the wait gave up: "Another CompozyOS update or restart is still running. Wait for it to finish, then try again."
- Boot window, runtime step lines: "Checking your sessions." · "Opening connections." · "Restoring your agents." · "Reconnecting subagents." · "Resuming interrupted sessions." · "Restoring monitors." · "Checking the session list."; phase lines "Starting the runtime with your data." · "Resuming your sessions."

### Session Environment Terms

- “Use worktree…” selects a ready checkout for the existing idle session. “Change worktree…” changes an existing binding; “Use workspace root” removes it. All preserve the conversation and window.
- “New worktree…” creates a checkout before confirmation; it does not imply a new conversation.
- State the effect as “Continue this conversation in the selected worktree from the next turn. Files stay where they are.”
- Reserve “Fork into a worktree…” for the separate flow that creates a new session. Do not describe the session environment as immutable or locked.

### Session Questions

- Use “Waiting for you” when the agent needs a decision to continue. Use “Optional” when it can keep working.
- Ask one short question in the title. Use its description to explain what the answer changes.
- Use “1 of 10” for the current position and “2 of 10 answered” for completed answers. “View all” opens the Questions panel.
- “Recommended” marks a suggestion. “Next” changes questions. Only “Send answer” or “Send answers” submits the form.
- “Cancel” dismisses the request. Confirm before discarding draft answers. Closing the panel keeps the draft.

### Linked Work Terms

Linked work is the set of pull requests, branches and worktrees that belong to a session, separate from where its agent runs. The glossary entry **Linked Work** is authoritative. Nouns are `linked work`, `pull request` (`PR` in compact slots), `branch`, and `worktree`. "Linked" never means the session moved; "Runs here" is the only words for where it runs.

- Header: a single item keeps the existing chip; several read as one chip with the pull request icon, "{n} linked PRs" when all are pull requests and "{n} linked" when they are not, with a dot when an item needs you (accessible name adds "{n} needs you" / "{n} need you"); it opens the list. A narrow head keeps an entry on the actions side, aria "{n} linked to this session".
- List: title "Linked work" with the count and the button "Link…". Groups "Needs you" · "In progress" · "Done" from five items, with "Show" / "Hide" on Done from seven, and from nine the filter "Filter by title, number or branch…" (empty: "Nothing matches" with "Try a number, a word from the title, or a branch."). The closing line reads "This session runs in {name}. Linking never moves it."
- Row: the title, else the branch or worktree name; line two is one status, then the worktree, then only the exceptions: "Added by you" · "Added by {agent}" · "Worktree removed" · "Runs here" · "From {child session title}". Work the session made itself never says who added it. Status words are the board card's, then "{n} checks pending" · "Approved" · "Review required" · "No pull request yet" · "PR status unknown" with the cause.
- A rolled-up item reads "From {child session title}", opens the child, and has no Unlink.
- Chip menu of a single item: "This session runs in {name}" · "Worktree {name}" · "Open session" on a rolled-up item · "Link another…" · "Unlink from this session". "Ask the agent" prompts appear only on the session's own branch.
- Entries with nothing linked: the composer environment menu and the palette offer "Link a pull request or branch…" (palette group "This session").
- Link dialog: title "Link a pull request or branch", sentence "It shows up on this session. The agent keeps running where it is.", placeholder "Paste a link, or search by number, title or branch". Groups "Pull requests" · "Branches with no pull request". "Already linked" · "{n} selected" · "Link" · "Link {n}" · "Show more".
- Link dialog states: "#{n} belongs to {owner/name}" with "This session is in {project}. Open a session in that project to link it there."; "Pull requests aren't available here" with "This project isn't on a hosted service. You can still link a branch."; "Can't find {query}" with "Check the number, or copy the full link from {forge} and paste it here."; "#{n} comes from a fork" (several: "#{n}, #{m} come from forks") with "Pull requests from forks can't be linked yet."; "{forge} isn't connected" with "You can still link a branch. Its pull request shows up once {forge} is back." `{forge}` is the name of the repository's forge, or its host when CompozyOS doesn't know the forge; never a hardcoded GitHub. A failed link keeps its items selected and reads "Couldn't link {items}: {cause}".
- Unlink toast: "Unlinked #{n}" ("Unlinked branch {name}", "Unlinked worktree {name}") with the action "Undo" and the sentence "It's still on {forge}. Only the link to this session is gone." or "Its files are untouched. Only the link to this session is gone."
- Session list row: a count with a dot when an item needs you; tooltip "{n} linked" · "{n} needs you" / "{n} need you". Kanban card: the lead PR plus "+{n} PRs" or "+{n} more" in the branch's place.
- Never in this feature's copy: "attached", "bound", "moved to", "No PR", or "delete" for an unlink.

### Session Continue & Fork Terms

- **Continue with another agent…**: the menu and marker action that continues the conversation with another agent, runtime, or route. The conversation keeps its place in the list and window. The status pill and transcript divider read "Switched from {agent}". The pill opens the earlier conversation. An API continuation without replacement reads "Continued from {agent}" in the pill and "Continued from {source title}" at the divider.
- **Switch blocked by a monitor** reads "This session has an active monitor. Try again when the monitor finishes."
- **Switch blocked by messages** reads "This session has messages waiting to send. Try again after they send."
- **Switch blocked by a reply** reads "This session is waiting for a reply from another session. Try again when it arrives."
- **Switch blocked by a reply this session owes** reads "Another session is waiting for a reply from this session. Try again after this session answers."
- **Switch blocked by a running session** reads "Another session or subagent is still running for this conversation. Try again when it stops."
- **Profile providers unavailable** reads "Couldn't load providers for this profile."
- `fork`: a **conversation fork** — a second session with the same agent and the conversation up to a point ("Fork session…", "Fork from here", "Forked from {title}"). Unqualified `fork` in session copy means this; always qualify the others: "fork into a worktree", "Loop fork".
- **Restart in a new session**: the dead-runtime recovery action (an empty child in the same workspace). Never call it a fork.
- **New session with same setup**: a new, empty session with this session's project, worktree, agent, model, reasoning effort, speed, folder and profile. No conversation carries over. It sits in "New from this", apart from Fork, and in the palette group "This session". From a session window it opens in that window; from a list outside a session window it opens in its own window. Never call it a fork, a copy or a duplicate. If the model can't be kept, the toast reads "The new session started, but it uses the agent's default model." A failed create shows the daemon's message, or "Couldn't start the new session." without one.
- Composer agent picker: the first control in the composer row lists on-demand agents. Choosing another agent shows "Send to switch agents" in place of the model picker. The note reads "Switching agents…" during the switch. Files are refused with "Files can't go to another agent yet. Send the message alone." A failure shows the daemon's message, or "Couldn't start the new session." without one.
- `handoff`: reserved for Network; never a label for continue or fork. The API's `next_action: "handoff"` is a wire value — the UI says "Continue this session with another agent or route."
- Dialog waits never trap the operator. A failed measurement reads "Couldn't measure this session's context." and a slow one "Measuring this session's context took too long.", each with "The conversation still carries over." and "Try again"; the primary stays available. During a switch ("Switching agents…") or fork ("Starting the new session…"), Cancel and the close button stay available and stop waiting. A submit that outlives its wait reads "Starting the new session took too long. Try again; if it was created, it opens."
- Session window read failures: only a missing session reads "Couldn't find this session"; any other failure reads "Couldn't load this session" with "Try again".
- Inherited conversation: the collapsed row reads "Earlier conversation" for a switch, or "Earlier conversation · {n} messages" for other derived sessions. Expanded, "The agent gets the last {k} of {n} messages." (or "all {n} messages"; a native clone: "The agent continues from its own copy of this conversation.") keeps what is shown apart from what the agent received. A gone source reads "The source conversation is no longer available. The agent's carried context is unaffected."; other failures "Couldn't load the earlier conversation." with "Try again".
- Never in this feature's copy: `branch` (git, worktrees, Loops), `chat`, "Handoff from X", a "Badge".

### Session Checkpoint Rewind Terms

A checkpoint is a durable user-turn boundary in a session that records conversation position and, in eligible Git checkouts, a working-tree snapshot for rewind. Rewind commits immediately without staging an undo/redo mode and keeps **Edit message** separate for inline fix-and-resend.

- Message action row: **Fork from here**, **Edit message** (omitted on attachment-only messages with no text), and **Rewind to here** (available on durable user messages, including attachment-only turns, and enabled during active turns or open approvals/clarifications so you can confirm **Stop and rewind**; disabled only while queued messages wait or a rewind is in flight).
- Confirmation dialog: title "Rewind session", description "Removes later turns so the agent continues cleanly from here.", target quote header "Rewind to before this message" (attachment-only messages read `[1 attachment]` / `[N attachments]`), impact summary "Discard {n} turns ({m} messages) from here onward.", scope heading "What to rewind" with **Conversation and files** and **Conversation only**, primary action **Rewind** ("Rewinding…" while pending) or **Stop and rewind** ("Stopping and rewinding…" while pending).
- During a turn, show "The current turn will stop before rewinding." If a decision is open between turns, show "The session will stop before rewinding."
- For any open decision, add "This cancels pending requests, including password requests, and ends any password access granted to this session."
- Queued messages take precedence. Show "Queued messages are waiting to send" with "Clear queued messages before rewinding this session."
- File restore disclosures: section "Files to restore" with action tags "Modified", "Delete", and "Restore", tooltip "Ignored files such as .env, node_modules, and build outputs are never modified or deleted.", large-plan button "Load remaining files ({loaded} of {total})", and Git HEAD move notice "Commits were made since this checkpoint. Restoring files updates your working tree without resetting Git history."
- Ineligibility & recovery: shared checkout reads "File restore isn't available here. Another session ({titles}) shares this checkout. You can still rewind the conversation." (omitting the parenthetical when conflicts are hidden so unauthorized session names are never disclosed). Non-Git folders read "File restore isn't available in non-Git folders. You can still rewind the conversation." Error actions use **Refresh preview**, **Try again**, **Recover checkout**, and (only after confirmed non-commit) **Switch to conversation only**.
- Receipt toast: "Rewound {n} turns" or "Rewound {n} turns and restored {m} files", with a **Copy discarded prompt** button only when the discarded user message had text. Rewind never overwrites an unsent composer draft.
- Checkpoint picker (`/rewind` and palette **Rewind to checkpoint…** in "This session"): search placeholder "Search checkpoints by prompt…", group heading "Checkpoints · newest first" (or "Matching checkpoints"), empty state "Nothing to rewind to yet." ("Send a message to create your first checkpoint."), filtered empty "No matching checkpoints.", and paging row "Load older checkpoints".
- Never in this feature's copy: "daemon", "sequence", "epoch", "shadow repo", "git reset", or exclamation marks.

### Side Chat Terms

A side chat is a hidden session that answers a side question about a session while that session keeps working. It is listed only under its source session until the operator promotes it. The glossary entry **Session** (derived kind `side`) is authoritative. Product term: "side chat"; wire term: `side`.

- Labels: the head toggle "Side chats" in **More session actions** (with the count of open side chats, a working, unread, or attention mark, and the attention dot when a side chat or one of its subagents needs you); the shortcut row "Toggle side chats" (⌘⌥S, Ctrl+Alt+S off macOS). An untitled side chat reads "Side chat"; an unsent draft reads "New side chat" with the tag "Draft".
- Header: one row. The title of the selected side chat, with its status mark, is the switcher. Its accessible name reads "All open side chats · {title}". The icon-only actions follow: `…` ("Actions for {title}"), "New side chat" (`+`), "Closed side chats" (archive icon, no text label or count), and "Hide side chats" (tooltip "Hide side chats · ⌘⌥S"). A non-empty draft beside other side chats also shows "Discard draft". The header has no tab strip and no main session status.
- Switcher: a list of open side chats and drafts with status mark, title, and agent name ("Draft · {agent}" for drafts), then the footer action "New side chat". Above six entries it adds the filter "Filter by title or agent…"; no match reads "No matching side chats.". With nothing open the panel reads "No open side chats" with "New side chat".
- Status marks, most urgent first: "Needs you" (a pending approval or question in the side chat or one of its subagents), "Working", "Failed", "Unread reply" (a completed reply you have not seen), "Stopped". A seen idle side chat shows no mark. Renaming, a canceled turn without output, or a subagent that settles alone never marks a side chat unread.
- Rename: **Rename** in the `…` menu, F2 on the switcher, or a double-click on the title opens the title field in place ("Rename side chat"). Enter saves and Escape cancels. A blank title or one longer than 64 characters is refused in place.
- Actions menu (`…`), in order: "Rename", "Stop" (only while it works), "Promote to session", then "Close" and "Delete". Stop keeps the side chat open; the toast reads "Side chat stopped".
- Opening: the draft composer reads "Ask a side question. The session keeps working." Its send button reads "Ask in side chat". An active side chat reads "Reply in this side chat…" ("Queue a follow-up for this side chat…" while it works). Typing `/side <question>` or `/btw <question>` in the main composer opens a side chat with that question and any attached files; a bare `/side` or `/btw` with files sends the files alone. The main composer hint reads "Use /btw or /side to ask a question while the main session keeps working." Nothing is added to the main thread. A sent question leaves the composer at once and reads as a sent message, with the status line "Thinking…"; no text says that the side chat opens. A failed open reads "Couldn't open the side chat." below the question, with "Edit" (puts the question and files back in the composer) and "Retry" (sends the same question, files, agent, and runtime once). When the agent did not get the question of an open side chat, it reads "The agent didn't get this question." with the cause and "Send again".
- Composer: a side chat composer has the same agent, model, reasoning, speed, files, dictation, MCP, subagents, slash command, and `@` mention controls as the main composer. It never shows the worktree selector or the context meter. Commands that a side chat refuses stay in the slash list with their refusal as the note.
- Bridges: selecting text in the main transcript shows "Ask in side chat". It opens a new draft that quotes the selection (2,000 characters at most); the draft heading reads "Ask about your selection". A side chat reply offers "Send to main", which adds the reply, or the text selected in it, to the main composer draft without sending it; the toast reads "Added to main composer". "Send to main" is absent when the main session is archived, moved, or replaced.
- Subagent drill-in: a subagent of a side chat opens inside the panel. Its one-row header shows "Back to {side title}", the subagent title and status, then "Stop subagent" and "Open subagent as session" for a delegated subagent. A delegated subagent's approvals and questions are answered in place. A provider-native subagent shows "Read-only" with the help "You can follow this subagent's activity here. The agent that started it controls the work."
- Close: closing a side chat that is still answering asks "Stop this side chat and close it?", body "It's still answering. Closing stops it and removes it from the side chats.", action "Stop and close". A failed close reads "Couldn't close the side chat." A stopped side chat reads "This side chat stopped. Sending a message resumes it." The "Closed side chats" popover lists closed side chats with agent and "{n} subagent(s)", the action "Reopen", and a delete icon ("Delete {title}"); an empty list reads "No closed side chats yet.".
- Delete (side chat): the dialog reads "Delete "{title}"?" with "You can't undo this action." and the help "Your main session and other side chats stay unchanged." It lists only the losses that apply: "Active turn · Stops now", "Subagent(s) · {n} deleted", "Unsent draft · Discarded", and "History · Removed permanently". The subagent help reads "This includes archived subagents and those from earlier agents in this side chat. Active subagents stop first." The action reads "Delete side chat"; the toast reads "Side chat permanently deleted". If the side chat changed while the dialog was open, an amber note reads "{n} new subagent(s) started. Confirm to delete all {N}." (or "This side chat changed. Check the details and confirm again.") and the action becomes "Confirm delete". A side chat that was promoted meanwhile closes the dialog and refreshes the list. A delete that deleted nothing but could not restore every file keeps the dialog open without its action and reads "Some files could not be restored. The side chat was not deleted. Check the files before you try again."
- Promote: "Promote to session" makes the side chat an independent session with the same history, ID, and subagents. It leaves the panel, and the notice reads "Promoted to session · {title}" with "Open session". The promoted session appears in the session list and loses every side chat restriction.
- Delete confirmation (main session): a session with side chats (closed ones included) adds "Also deletes its side chats."
- Refusals (server-owned, shown where the action was taken): "Write a question for the side chat.", "Send a message first, then open a side chat.", "Unarchive its session first.", "Side chats can't open side chats.", "Side chats are available on your own sessions.", "Side chats can't be forked. Promote this side chat to a session first.", "Side chats stay with their session.", "Change worktrees in the main session.", "Side chats can't be parked. Park the main session instead.", "Set Goals in the main session.", "Start Loops from the main session.", "Start governed workers from the main session, or delegate a subagent instead.", "Only side chats can be promoted.", and "This side chat changed while the dialog was open. Review the updated summary and confirm again." Unavailable attachment storage reads "The session attachment store is unavailable."
- Never in this feature's copy: "fork", "branch", or "thread" for a side chat, and "subagent" for the side chat itself. A side chat is not a fork: it never shows in the session list until promoted, and nothing flows back into its source except what the operator sends with "Send to main".

### Session Compaction Terms

The agent compacts its own context window. CompozyOS observes that compaction when the agent supports it and asks for it only through the command the agent advertises. The surfaces are experimental while the upstream ACP contract is unstable. The glossary entry **Compaction** is authoritative.

- **Compact now**: the context-rail action that asks the agent to compact. It appears only when the agent advertises a `compact` or `compress` command, and it is disabled while a turn runs. A refused request (`session_busy`, `compaction_unsupported`) shows the server's message inline; any other failure reads "Couldn't request compaction. Try again."
- Timeline row, by status: "Compacting context…" (in progress), "Context compacted" (completed), "Context compaction failed" (failed, with the agent's error), "Context compaction cancelled" (cancelled). Any other status the agent reports is shown verbatim. An optional **Summary** disclosure shows the agent's own summary; agents that send none show no disclosure.
- Context rail marker: "Agent compaction" when the agent compacted on its own, "Requested compaction" when it followed a Compact now request (or `compozy session compact`, a tool call, or a Goal). The marker adds the status and, when the daemon recorded them, the tokens before → after: in use when the compaction was observed, and the agent's first usage report after it ended. A figure the daemon has not recorded is left out.
- Meter after a compaction: while the daemon reports the context as unknown because a compaction cleared it (`context.cleared_by`), the context meter and its tooltip read "Context usage unknown" with the sentence "Context compacted. Waiting for the agent's next usage report." Before any report, and in every other empty case, the sentence stays "This agent hasn't reported context usage."
- Never in this feature's copy: "CompozyOS compacts the session", "summarizes older messages", a "{threshold} full" warning, "pressure", or "archived". A rebuild into a new agent session is a bounded replay, not a compaction.

### Computer Distribution Terms

- **Automatic limit.** In "Load balancing", use "{occupied} of {limit} agents", "Automatic limit" and "{limit} (calculated)".
  When the hard limit applies, use "{setting} lowers it to {limit}."
- **Auto.** Use "Run on" and "Auto" in New session. Use "Runs here because" and "Could not update from origin." in session details.
  For an unusable origin, say "This repository has no origin that another computer can use."
- **Subagent distribution.** Under "Enable load balancing", use "Use other computers for subagents".
  The description reads "Subagents with their own worktree can run on the computers below when this one is full."
- **Remote subagent.** Put the computer before the state. Use "Sending to {computer}", "Start not confirmed", "Queued on {computer}" or "Needs you".
  Use "Offline · last contact {time}", "Stopping when {computer} is back", "Returning results" or "{computer} is no longer linked" as applicable.
  Details use "Computer", "Account", "Placed" and "Not on {computer}". A separate row reads "Subagent of {title} on {computer}".
- **Listed files and commits.** Use "Files", "Folder" and "Copy folder path". For "Code", use "Ref", "Copy ref", "Merges cleanly" or "Conflicts with this checkout".
  A retry uses "Try again" and "Until {date}".
- **Add project.** In "Projects" or beside "Project not found", use "Add project", then "Adding project…".
  Use "No origin" for a missing remote. Use "Added at {path}." or "Already there at {path}." for the result.
  If the destination cannot report missing items, use "Update CompozyOS on {computer} to see what is missing."
  For "Manual only", say "Auto does not use this computer."

### Subagent Terms

A subagent is a child agent session that another session's turn delegates one task to. The glossary entry **Subagent** is authoritative. Nouns are `subagent`, `session`, and `agent`; never "thread", "worker", or "task" in this feature's copy. The wake prompt agents receive is fixed English for agents, not UI copy.

- Status words (card, roster, sidebar branch rows, hover): Queued · Working · Waiting on subagents · Waiting for you · Done · Idle · Failed · Canceled · Interrupted — the same words as session rows where they overlap, never "Running" or "Completed". Each sits beside the session state glyph; Working and Done add the elapsed time. "Waiting on subagents" is a running subagent waiting on its own subagents; "Idle" is a completed subagent whose delivered result left its child session quiet; a settled child that resumes reads "Working" again. Rows are also announced with the word (`aria-description`). A model the provider did not report reads "Not reported".
- Composer panel: title "Subagents", summary "{n} of {N} finished"; an opened subagent shows "Status", "Time", "Tools", "Tokens", the task under "Asked to", back control "Subagents", and the actions "Stop" ("Stopping…" while pending) and "Open". Model aliases read as names ("Sonnet"), never as `sonnet`.
- Group: "{N} subagents", summary "{n} working · {n} done · {n} failed", plus "{n} needs you" when one is waiting.
- Child divider: "Subagent of {parent title}" with the action "Open parent"; "Subagent of a deleted session" when the parent is gone.
- Waiting banner: "Waiting on subagent {title}" or "Waiting on {N} subagents", "and {N} more", the action "Stop" ("Stopping…" while pending), and the toast "Could not stop subagents."
- Tool rows: Check / Checking / Checked "subagent capabilities"; Delegate / Delegating / Delegated "a subagent"; Read / Reading / Read "subagent status"; Cancel / Canceling / Canceled "a subagent"; repeats add "… {N} times"; a failed call reads "Tried to check subagent capabilities".
- Session list branch: the subagent indicator's aria reads "{live} of {total} subagents running", "{total} subagents, {failed} failed", or "{total} subagents" once all settled; the child-session indicator reads "{N} child sessions" ("Toggle {N} child sessions" when it is the row's only toggle); with both kinds the group is "Child sessions and subagents" and the chevron "Toggle child sessions and subagents". A row whose child session or subagent runs, and that does not itself need you, fail or stall, names its leading mark "Session badge: {badge}, working below"; a collapsed group or folder names its one leading glyph for every signal it ranks, needs you first: "{N} needs you" or "{N} need you", "{N} sessions working", or both joined, as in "1 needs you, 4 sessions working". An open subagent list rows read "Open {title}", end with "Show {N} more", and a failed read says "Couldn't load subagents." with "Try again". A subagent row's right-click or Shift+F10 menu reads, in order: "Rename subagent", "Copy ▸" ("Copy subagent ID", "Copy session ID", "Copy title", then "Copy branch name" and "Copy pull request link" when the subagent has them), "Mark seen" when it needs you, "Stop subagent" on a live row, "Archive subagent" on a settled row whose child runs no turn or "Unarchive subagent" on an archived row whose parent session is not archived, and "Delete subagent". Those verbs are for delegated rows; a provider-native row offers Copy only. A subagent never offers Later, Pin, Move, Move to profile, Fork, or Continue. The rename dialog reads "Rename subagent" with "Enter a subagent name." The delete confirmation reads "Delete subagent", names the title, states it permanently removes the subagent and its session transcript and history, and keeps its destructive "Delete subagent" confirm ("Deleting" while pending). Toasts: "Could not delete subagent", "Could not stop subagent", "Could not archive subagent", "Could not unarchive subagent", "Could not mark subagent as seen". Refusals: "Stop the subagent before you archive it.", "Unarchive the parent session first.", "This subagent follows its parent turn." An archived subagent leaves its parent's list. The Archived shelf lists it as an archived subagent session under its parent: an active parent leads the thread there, and the row's session menu offers "Unarchive session".
- Session list annotated group (US-018): the group head's branch toggle reads "{n} members · {m} need you" ("1 member", "· 1 needs you"), else "{n} members · {w} working", else "{n} members"; with no live member it reads "No live members" and does not toggle. Its accessible name is "Toggle {summary}". The leading mark of the group head adds ", needs you below" while a group session needs you. A member with helpers shows the toggle "+{n}" (accessible name "Toggle {n} nested session(s) under {title}"); while folded, the member's leading mark adds ", needs you below" or ", failed below" for its helpers.
- Session list selection with subagents: delegated subagent rows select with the session rows' gestures, and the selection bar keeps one "{N} selected" count for sessions and subagents. Selection menu counts name the members each verb acts on: "{N} session(s)" for sessions only, "{N} subagent(s)" for subagents only, and "{n} session(s) and {n} subagent(s)" for both, as in "Delete 1 session and 3 subagents". A selected row's menu heading reads "{N} sessions", "{N} subagents", or "{N} selected" when the selection mixes both. Neutral hints stay as they are ("{n} active", "{n} stopped", "{n} archived"). A subagent-only delete confirms "Delete {N} subagents" and lists the first five rows, then "and {N} more"; a mixed delete counts both and adds "({n} of them subagents)". Receipts: "{N} subagent(s) {archived|unarchived|stopped|marked as seen|deleted}", "{N} subagent(s) {verb}, {n} failed", "Couldn't {verb} {N} subagent(s)", "No subagents {verb}", and the skip note "{N} skipped: {n} still running, {n} not archived." (reasons also "already archived", "not running", "nothing to mark as seen", "follow their parent turn", "under an archived parent"). A note that skips subagents under an archived parent ends with "Unarchive the parent session first." A session-only verb toasts "{N} subagent(s) skipped" with "Subagents follow their parent session." Move to Later opens its dialog first, so its own receipt names them once it runs: "{n} subagent(s) follow(s) their parent session" joins its skip note. A mixed delete reports once and names both kinds: "{n} session(s) and {n} subagent(s) deleted". A parent session whose selected subagent did not delete stays, and its row reads "A selected subagent of this session was not deleted. Retry to delete both." An open child-session list shows six children (open, selected, and needs-you children past six stay shown), then the same "Show {N} more", and "Show less" once it shows more than that.
- Session list Pinned: the heading counts pins ("Pinned" with {n}, "100+" past that); a pin's carried child sessions nest under it uncounted. A pin's row menu reads "Move ▸" with "Move up" / "Move down" where it can move; a failed reorder toasts "Couldn't reorder the pinned sessions."
- Session list Pinned location: a Pinned row's own line names where it lives as "{project folder} › {project} › {session folder}", leaving out what does not apply (no project in a project's own list); the row's tooltip and accessible name carry the same path ("in {path}").
- Session list Pinned shelf: the toolbar toggle beside Archived and Later is named "Pinned" (with the pin count when known); its tooltip reads "Showing pinned sessions" when on and "Pinned" when off, and switching announces "Pinned sessions" / "Active sessions". An empty shelf reads "No pinned sessions in {profile} yet." (or "… in any profile yet.") with "Choose Pin to top on a session to keep it here."
- Session list Always-on shelf (#2471): the fourth toolbar toggle, after Pinned, is named "Always-on agents" with the agent count when known and, while off, ", {n} needs you" or ", {n} working"; its tooltip reads "Showing always-on agents" when on and "Always-on agents" when off, and switching announces "Always-on agents" / "Active sessions". An empty shelf reads "No always-on agents in {profile} yet." with an "Add always-on agent" button; a filtered empty shelf reads "No matching always-on agents …". A remote computer that predates the shelf reads "{computer} runs an older CompozyOS. Its always-on agents show here after it updates."
- Inspector: section "Subagents", "Subagents · {N} running", "Previous subagents ({N})", "Show {N} more", the action "Stop subagent", and the toast "Could not stop subagent".
- Composer control: aria "Subagents, none yet", "Subagents, none running", "Subagents, couldn't load" (a failed read with nothing running), or "Subagents, {N} running" (plus ", {n} needs you"); the popover reuses the inspector's title and rows, and with no subagents reads "Nothing delegated yet." with "When the agent hands work to a subagent, it shows up here."; a failed read says "Couldn't load subagents." with "Try again".
- Isolated subagents (own worktree): the card and inspector row show the branch, middle-truncated, and a PR link "#{n}" with aria "Pull request #{n}, {open|draft|merged|closed}". Hover labels: Worktree · Branch · Base · Commits · PR · Observed. Values: "{n} ahead", "clean" or "{n} changed", "#{n} {state}", "No pull request" when the forge answered there is none, "PR status unknown" when CompozyOS could not check (never "No PR"), and "{relative} ago". Facts not yet observed are absent, never zero.
- Never in this feature's copy: "thread", "worker", "child task", "Click to see all", or a "{N} failed" accessory on the previous-subagents group.

### Session Message Terms

A session message is a prompt that one agent session sends to another. A reply wake carries the answer to the sender. See **Session Message**, **Reply Wake**, and **Isolated Subagent** in the glossary. Use `session`, `agent`, `subagent`, `branch`, and `pull request` (`PR` in compact slots). The sender header and reply wake text for agents stay in English.

- **Mark.** One mark represents consecutive agent messages. Use "{count} message" or "{count} messages". Each face names a session by title and gives its message count. Show up to six faces. Prefix the count with "+{more} · " for additional sessions. Add "{count} not sent" for failed sends.
- **Messages drawer.** Use "{agent} and agents" as the title and "{from} to {to}" for the visible time range. Use "Previous mark" and "Next mark" to navigate. Messages from this session appear on the right. Messages from other sessions appear on the left. Use the other session's title to distinguish sessions of the same agent.
- **Message header.** Write the sender, the verb, and the recipient. Use "answers" for a reply or a message that identifies its original. Otherwise, use "asks" when the sender requested a reply. Use "tells" for all other messages. Never infer the verb from the text.
- **Question and context.** Use a box for a recorded question and name its action "Answers {name}: go to the question". Without a recorded link, use one unboxed line for context. It can show the other side's last message only within ten minutes. Name the action "Go to what {name} said".
- **Waiting.** Use "{name} has not answered yet" while a sent question awaits its final reply. An "Interim reply" keeps the wait open. For a received question, show the wait only during its turn. Keep the existing words for outcomes, held messages, failed sends and truncated replies.
- **Operator questions.** Use "See the talk" only when an agent message started the turn and that message is loaded. Open the first such message. Keep the question and all text from this session in the transcript.

In a session window, only the agent message that opened the session keeps its card. It also appears first in the messages drawer. Transcripts without their own drawer keep the message and reply cards. Align these cards to the left and the operator's messages to the right.

- Received message card: "From {title}" (a link), "From a deleted session" (no link), a "Reply requested" chip, an "In reply" chip when the message answers an earlier one (a button that shows the original when it is loaded; aria "In reply: show the original message"), and a mode chip only for "Steered", "Interrupted", or "Superseded" (queued and direct sends show none). Long bodies clamp with "Show more" / "Show less". Article name "Message from {title}" (", superseded" when superseded). While the sender's title loads, the label reads "another session". Consecutive messages from the same sender collapse into one group with the toggle "{title} · N messages" (only "N messages" while the title loads; "A deleted session · N messages" when deleted); the toggle shows the latest message and expands to all.
- Reply card: "Reply from {title}" or "Reply from a deleted session", with the outcome word Completed · Failed · Canceled · Dropped · Unknown. Fixed bodies: "No reply text." · "The message was removed from the queue before it ran." · "No reply arrived in time. The message may still be pending; check the target session." (outcome "No reply", an expired reply watch) · "The message may not have been delivered; check the target session." · "The reply could not be read. Check the target session." A cut answer ends with "Reply truncated · Read the full turn". Article name "Reply from {title}, {outcome}" (", truncated" when cut).
- Sent reply marker on the receiver’s answer: "Sent to {title}". Add "Interim reply" when the watch expects another answer.
- Interim reply when continuation work is unavailable: "This is an interim reply. The remaining work could not be inspected. A follow-up reply will arrive when the target settles."
- Sent card: "Sending to {title}" · "Sent to {title}" · "Could not send to {title}" (with the error), the state "Sending…", then the reply state "Waiting for reply" → Replied · Failed · Canceled · Dropped · No reply · Unknown. No reply state when no reply was requested. The sent card never says "Queued". Tool label: Send / Sending / Sent "a message".
- Queue row: "From {title}" in the owner slot, the verbs are Steer (aria "Steer message from {title}") and Remove (aria "Remove message from {title}"); an agent row is never editable. Edit refusal (`input_agent_authored`): "This message was sent by another session and can't be edited. Cancel it instead."
- Session list row: a "Needs attention" session says why on its secondary line, with every cause in the hover title: "Stop not confirmed" · "Stopped before delivering" (a child turn that ended with no pull request and nothing left running to resume it; its board card reads "Stopped early") · "{Source} is blocked" (or the source's own error) · "{Source} went stale" · "Can't check {source}", with "(+N)" for more causes. Sources read "agent progress", "running tool", "subagent", "Loop run", "scheduled wait", "awaited reply".
- Errors agents and operators see: "session_prompt cannot target the calling session." · "Message chain limit reached ({limit} hops). Ask the operator to continue." · "Message rate limit reached: {limit} messages to session {id} within {window}. Retry after {delay}, and send fewer, milestone-level messages." · "Could not create the subagent worktree: {cause}." · "isolation must be shared or worktree." · "base_ref requires isolation \"worktree\"."
- Isolated subagent facts follow the Subagent Terms line above: "PR status unknown" when CompozyOS could not check, never "No PR"; "No pull request" only when the forge answered.
- Never in this feature's copy: "thread", "worker", "inbox", "DM", "chat", or "No PR".

### Session Labels Terms

A session label classifies a top-level session thread within one owning profile and computer. Child sessions, subagents, and pinned descendants inherit their displayed root's labels and never own independent label assignments. Nouns are `label`, `group`, `Single`, `Multiple`, and `Ungrouped`; never "tag" in prose except as the compact icon fallback when no label name fits.

- Settings → Labels (`/settings/labels`, palette `settings.labels`): actions are "New label", "New group", "Edit label", "Edit group", "Move up", "Move down", "Archive label", "Restore", and "Delete group". Toggle values are "Active" and "Archived". Empty states read "No labels yet", "No archived labels", and "No matching labels". Stale catalog banner reads "Labels changed in another window. Reload before editing." with "Reload". Offline remote banner reads "{computer} is offline. Showing saved labels as read-only." Deleting a group confirms how many labels move to Ungrouped while keeping assignments.
- Root row & picker: menu verb is "Labels…", available only on top-level roots. Marks show a decorative color dot plus label name (accessible name "{Group}, {Label}" or "{Label}", plus ", Archived" when archived); text stays in foreground tones. Single groups use radio choices with "Clear {Group}"; Multiple and Ungrouped use checkboxes. Quick creation offers "Create “{query}”" -> "Create and apply", with "Retry" preserving the newly created label if assignment fails. "Manage labels" opens Settings → Labels for the initiating computer and profile.
- Bulk labels: multi-selection opens the same picker for explicitly selected roots only, naming skipped descendants ("{n} child skipped" / "{n} children skipped") and replacement impact before "Apply to {n} sessions". Mixed computer/profile selections refuse with "Select sessions from one computer and profile to edit labels together." Partial failures offer per-root "Retry failed".
- Filter & View options: Filter → Labels is the sole toolbar entry (no separate global Labels toolbar button). Predicates support `is`, `is not`, "No labels", and "No {Group}" with visible AND/OR chips ("{Group} is {A} or {B}" joined by "and"). View options offers Sort by → Labels ▸, Group by → {Single group}, and Kanban Columns → Status or {Single group}. Confirmed invalidation shows "Restore grouping" (List) or "Return to Status" (Kanban).
- Kanban label columns: columns show all active values, used archived values (read-only), and "No {Group}" last. Drag and keyboard "Move to column" preview "Set {Group} to {Label}", "Clear {Group}", or "Create {Label} on {computer} and move". Remote missing-label creation confirms "Create {Label} on {computer} and move this session?" with "Create and move" and "Cancel"; partial failures keep the new label and offer "Retry assignment".
- Ownership transfers: moving a labeled root across profiles or computers warns "Labels stay with {profile}" or "Labels stay on {source}"; unlabeled roots show no extra warning.

### Swarm Terms

| Term                    | Use                                                                                             |
| ----------------------- | ----------------------------------------------------------------------------------------------- |
| Swarm                   | The lead, members, and shared feed for one objective                                            |
| Lead                    | The session that started the swarm                                                              |
| Member                  | A session added to the swarm                                                                    |
| Helper                  | A member added by another member                                                                |
| Objective               | The outcome supplied with `/swarm`                                                              |
| Task                    | The member's title and brief. Tool fields and agent text say `assignment`                       |
| Conversation            | The numbered feed. Cite an entry as `#12`                                                       |
| Team                    | The lead and the members, by group                                                              |
| Mention                 | `@name`, `@group`, or `@all`                                                                    |
| Outcome                 | How the swarm ended: Delivered, Partly delivered or Cancelled. Finished when the lead gave none |
| Left for you            | What only the operator can do after the swarm ends. The action is Mark as handled               |
| Ready                   | A live member with no running turn. Agent text says `standing by`                               |
| Left the swarm          | A member that permanently left. The action and agent text say `retire`                          |
| Closed without a report | The task of a member that left before it reported                                               |
| Restarts                | How many times the member got a new session. The action exists only in agent text, as `restart` |
| Restarting              | The status text of a member while its restart is not finished                                   |
| Earlier sessions        | The archived sessions that a member used before a restart                                       |
| Capture                 | An image attached to a message                                                                  |

### Session List Organization Terms

Project folders group projects on one computer for one profile under All projects. Session folders
belong to one computer, project, and profile. Use the nouns `folder`, `project`, and `session`.

- Project folder: header menu "Rename folder…" · "Move folder up" · "Move folder down" · "Delete folder…" (no New session). An empty folder reads "Drag a project here."; dragging a foldered project with no loose projects shows "Drop here to take it out of the folder." Delete confirm: "Projects in this folder move back to the list. No projects or sessions are deleted."
- Project header menu, before the project's own actions: "Move to folder" (submenu of folder names) · "Move out of folder" · "Move project up" · "Move project down".
- New folder unavailable under All profiles: "Project folders belong to one profile. Choose a profile to add one."
- Group by → Project adds the checkable "Show empty projects" (off by default, remembered per window). Off, a project with no sessions in the current view — and a project folder holding only such projects — stays out of the list; on, every registered project shows with its count. An empty group names itself, never the profile: "No sessions in {project} yet." (on the Later or Archive views, "No sessions in Later in {project} yet." / "No archived sessions in {project} yet.").
- Totals footer (aria "Session totals"): "{n} needs you · {n} working · {n} idle", each beside its state glyph; only non-zero states show, and nothing renders when all are zero. It never filters.
- "Not counted: {names}" lists computers that could not supply a count.
- When the toolbar has several possible folder owners, show "Folders live on one computer. Use the + of a computer or project."
- For a cross-computer drop, show "Sessions stay on the computer that runs them."
- For a folder move with a cross-computer selection, show "Sessions on different computers can't share a folder."
- For an empty connected computer, show "No sessions on {computer} yet."
- For Manual sort, show "Manual order applies inside one project and profile on one computer."

### Session Search Terms

**Search** finds a session by its title, its messages, or the files and commands that it used. **Find** stays for the text of one open session. Do not use "filter" for the text field, and do not name the index in the app.

- Fields: palette root "Search apps, sessions, messages, and actions…"; Sessions view "Search titles and messages…"; session list "Search titles and messages" (aria "Search sessions").
- Groups: "Sessions" · "Files and commands" · "In messages". A count that is not complete ends in "+".
- Palette root rows: "Show all results in Sessions" · "Search all projects" · "Sessions that used {file}". List row on the Archived or Later view: "Search all sessions". Sessions view back button: "Back to commands".
- Filters: "Written by" (Me · An agent) · "Project" · "Agent" · "Date" (Last 24 hours · Last 7 days · Last 30 days · Older than 30 days) · "Shelf" (Active · Later · Archived) · "File" · "Command". The typed keys (`from:`, `project:`, `agent:`, `before:`, `after:`, `is:`, `file:`, `cmd:`) stay English in every locale.
- Authors: "You" · the agent name · "From {title}" · "From another session" · "Automation" · "{author} in {title}" for a child session.
- Uses: "Read" · "Changed" · "Deleted" · "Moved" · "Ran", each with "once" or "{n} times".
- Index notes: "Preparing message search · {n} of {total} sessions" · "Message search is missing some sessions · {n} of {total} sessions" · "Message search isn't available right now. These are title matches." · "{computer} shows title matches only. Update it to search messages."
- Index notes of a linked computer: "{computer} is preparing message search · {n} of {total} sessions" · "Message search on {computer} is missing some sessions · {n} of {total} sessions" · "Message search isn't available on {computer} right now. It shows title matches only." · "{computer} didn't answer. These results don't include its sessions."
- Limit note, also without results: "The search didn't read everything. Try a longer word or add a filter."
- Filter problems name the value and the correction: "No project named “{name}”" · "No agent named “{name}”" · "“{value}” isn't a date. Use before:2026-12-31 or before:7d." · "“{value}” isn't an author. Use from:me or from:agent." · "“{value}” isn't a state. Use is:active, is:later or is:archived." · "Add a word to search, or use file: or cmd:."
- No result: "No sessions match “{query}”" · "No archived sessions match “{query}”" · "No sessions in Later match “{query}”".
- Preview: "{position} of {count}" · "No messages yet." · "This message is no longer in the session." · "The preview isn't available right now."

### Session Children in Archive and Delete

A session's child sessions are the rows nested under it in the session list; continued and forked sessions are not children. With no children, archive stays one click and the delete dialog is unchanged.

- Archive confirmation: title "Archive this session?" or "Archive {N} sessions?"; body "This session has {N} child session(s)." or "These sessions have {N} child session(s)."; button "Archive session" or "Archive {N} sessions". While processes run, the process choice asks instead and carries the same checkbox.
- Checkbox: "Also archive {N} child session(s)", checked by default. In the delete dialogs "Also delete {N} child session(s)", unchecked by default because deletion cannot be undone. Subagents always follow an archived parent, so archive does not count them.
- Failed count read: "Couldn't read child sessions." with "Try again". Archive reports the read error and does not run.

### Archive Stopped

One action archives every stopped thread of a project, or of every project, for list hygiene. A thread is a top-level session with all its child sessions; this feature's copy counts threads. No confirmation: the action is reversible from its toast.

- Entry points: "Archive stopped" in the project menu, above "Archive project"; in the session list's View options, "Archive stopped" for one project and "Archive stopped in all projects" under All projects. Each is disabled while its run is in flight.
- Toasts: "Archived {N} thread(s)" with the skip summary "{n} skipped: {n} waiting on you, {n} running" and the action "Undo"; nothing eligible reads "No stopped threads to archive" with the same summary and no Undo; failures read "Archived {N} thread(s), {M} failed" or "Couldn't archive {M} thread(s)", listing up to three titles and "and {n} more"; a refused request reads the daemon's reason, or "Couldn't archive stopped threads".
- Skip reasons: "waiting on you", "running", "queued input", "pinned", "in Later", "always-on main session".
- Undo: "Restored {N} thread(s)"; failures read "Restored {N} thread(s), {M} failed" or "Couldn't restore {M} thread(s)", listing the titles the same way.

### Session Move to Profile Terms

A session's profile never changes; **Move to profile** copies it into another profile and archives the original. Never "transfer", "migrate", or "reassign" in UI copy.

- Verb: "Move to profile" (row menu submenu of the other active profile names). Not offered for archived, subagent, or spawned sessions, or when no other active profile exists.
- Dialog: title "Move to profile"; description "A copy with this conversation starts in {profile}. This session is archived here and keeps its history."; usage note "Usage so far stays counted in {current profile}."; worktree note "Its worktree moves too: the branch is checked out again for {profile}."; refusals "Stop this session before moving it." · "This session has child sessions. Make them top-level first.", and the daemon's own reason (for example uncommitted worktree changes) verbatim; pending "Moving the session…"; confirm "Move to {profile}".
- Toast: "Moved to {profile}" with "The original is archived here."

### Session Move to Computer Terms

**Continue on another computer** moves a session, with its conversation and its code, to another linked computer. The copy that stays is a **moved session**: archived, read-only, and pointing to the new location. Never "transfer", "migrate", "handoff", or "teleport" in UI copy; `handoff` stays the Network term. The kept checkout is always a "worktree" and the action is "Remove worktree"; the root checkout is the "project root". Computers always show `ComputerMark` and the computer name, never a bare id; "This computer" names the computer the app talks to.

- Verb: "Continue on another computer…" in the session menu (Move ▸, after "Move to profile") and the command palette. Offered for your own live top-level user sessions, local or remote. Not offered for archived or moved sessions, subagent, spawned, or always-on main sessions, or a browser on a hosted route.
- Dialog: title "Continue on another computer"; sections "What moves" and "Stops before copy"; target line "Profile on {computer}"; optional field "Add a message for the agent"; rows show "No project yet" (picker: "No project yet · clones from origin"); empty state "No other computer" with "Link another computer to continue there."; refusals use the daemon message verbatim (`_dx.md` §Errors). Buttons: "Move to {computer}", "Add project and move" when the project is missing, "Release and move" when this session's kept worktree holds the branch; "Cancel".
- Notes: "Ignored files such as .env are not copied."; "{n} ignored items ({size}) in the worktree on {source} are deleted when the worktree is removed. {target} sets up its own copies with the project setup." ("at least {size}" when the size is partial); "{branch} is checked out in the project root on {target}. The session continues on {derived} there."; "{model} is not available on {target}. The session uses {default}."; "{target} clones {origin_url} into {path}."; "PR #{n} is watched again on {target}."; "{n} monitors are cancelled. The agent is told."; release block "Files in this worktree were not part of the move and are deleted once it succeeds:".
- Processes: "Nothing has stopped yet. These stop before the copy:"; writers changed "The running processes changed." then "The running processes changed again." with "Nothing has stopped yet. Review them again before continuing:"; new items marked "New"; actions "Stop and move" and "Cancel move".
- Status line: "Moves to {computer} after this turn" (composer placeholder "Sending a message cancels the move to {computer}"), "Move to {computer} needs your review" with "Review", "Moving to {computer}…", "Waiting for {computer} to start the session".
- Steps: "Stopped processes", "Copying {x} of {y} MB" / "Copied {y} MB", "Preparing on {computer}" / "Prepared on {computer}", "Running setup on {computer}", "Starting on {computer}". Footers: "You can close this. The move keeps going." and, after the commit, "The move is committed. It finishes on its own."
- Transcript: divider "Session moved · {source} → {target}" (accessible name "Session moved from {source} to {target}"); markers "Move to {target} failed: {reason}" with "Stopped: {names}. They were not restarted.", "Move to {target} cancelled: the running processes changed.", "Move to {target} cancelled: this computer lost access to {source}."; arrival notice title "Arrived on {target}".
- Moved session banner: "This session moved to {computer}." ("…, which is no longer linked." when unlinked; "{computer} is offline." when offline) with "Open on {computer}" and "Fork"; "Worktree kept on {source}: {reason}." with "Remove worktree"; "This session is moving to {computer}. Waiting for {computer} to start it."
- Remove worktree dialog: title "Remove the kept worktree?"; confirm "Remove worktree"; cancel "Keep worktree"; stale "The worktree changed. Review it again."; in use "{title} uses this worktree."
- Fork of a moved session: "This creates a separate session on {source}. The session on {target} keeps going. The two can diverge."; code source "Code: changes as of the move", "Code: current checkout (changed after the move)", "Code: branch tip only. Uncommitted changes are not available."; "The move to {target} has not finished."
- Agent card: "{agent} suggests moving to {computer}" ("{agent} suggests continuing on another computer" when no computer is named); actions "Move to {computer}" and "Dismiss"; receipts "Moved to {computer}", "Dismissed", "Dismissed: you sent a message", "Move to {computer} failed: {reason}", "Expired", "A newer move request replaced this one.", "This move request was {status}."
- Pro and link: "Continue on another computer is part of Compozy Pro." with "Upgrade" and "Not now"; "Link this computer to move sessions between computers." with "Link this computer" and "Not now". Say "Linking adds this computer to your account and turns on remote access." If the link fails, show the error and offer "Open Computers".

### Session Parent Terms

Nesting makes a session another session's child in the list; it never copies or moves the conversation. The verb is "Move under", never "adopt", "reparent", or "attach".

- Verbs: "Move under…" (row menu and right-click menu, on your own unarchived sessions where the list can move lineage), "Move under another session…" (command palette, focused session), "Make top-level" (nested child's row menu and picker).
- Picker: title "Move under another session"; description "Choose the session “{title}” moves under."; search placeholder "Move “{title}” under…" (aria "Search sessions"); group "Sessions"; rows show the title and agent; "Previous" / "Next" past the first page; "Loading sessions…", "No sessions match.", "Couldn't load sessions." with "Try again"; "Loading session…" / "Couldn't load this session." for the session itself. A nested child's picker shows its refusal and a focused "Make top-level" button.
- Refusals, shown in the picker instead of parents: "Continued and forked sessions stay linked to the session they came from, so they can't move under another session." · "Make this session top-level first, then move it under another session." · "Only a top-level session can move under another session." · "Subagent sessions stay with their parent." · "Only your own sessions can move under another session." · "Unarchive this session first."
- Toasts: "Moved “{title}” under “{parent}”" with Undo; "“{title}” is top-level again"; failure "Couldn't move the session." with the daemon's reason.

### Session Later Terms

**Later** parks a session the operator will come back to: it stops, leaves the normal lists and the board columns, and comes back on its own on an optional return date. The noun is always capitalized "Later"; never "snooze", "park", "shelve", "defer", or "backlog" in UI copy ("Parked {relative}" is the only use of "park", as a timestamp).

- Verbs: "Move to Later…" (row menu, selection menu with "{N} session(s)"), "Back from Later" (row menu, selection menu with "{n} in Later"). Subagent sessions follow their parent and get neither verb; a skipped selection says "{n} child session(s) follow(s) their parent", "{n} already in Later", "{n} not in Later", or "{n} archived".
- Dialog: title "Move to Later" or "Move {N} sessions to Later"; body "“{title}” stops, with everything it runs, and stays out of your lists until you bring it back." (plural: "These sessions stop, with everything they run, and stay out of your lists until you bring them back."); fields "Reason" (Markdown editor; placeholder "Optional. Why it waits, what to pick up next.", toolbar Bold · Italic · Strikethrough · Inline code · Bulleted list · Numbered list · Link, "Use 1000 characters or fewer."; Cmd/Ctrl+Enter confirms) and "Remind me on" (date and time picker; trigger "Pick a date", suggestions "In 3 hours" · "Tomorrow" · "Next Monday" · "In 2 weeks", clear "Clear date", "Optional. On this date it comes back to Needs you.", errors "Enter a date and time." · "Choose a time in the future."); rows and notifications read the reason as one plain line ("a · b"); confirm "Move to Later", pending "Moving to Later".
- Sidebar toggle beside Archive: name and tooltip "Later" (", {n}" in the name when counted), "Showing sessions in Later" while on; live region "Sessions in Later" / "Active sessions". Empty view: "No sessions in Later in {profile} yet." Kanban bar: "Later {n}", "Loading sessions in Later", "Couldn't load sessions in Later."
- Parked row and card: the reason on its own line, then "Back {Nov 3, 09:00} · Parked {relative}" and, when agent messages are queued, a message mark with the count (hover "{n} message(s) waiting"); spoken as "In Later, {reason}, Back {date}, {n} messages waiting".
- Needs you reason when the return date brought it back: "Back from Later".
- Toasts: "{N} session(s) moved to Later", "{N} session(s) back from Later", "Couldn't move {N} session(s) to Later", "Couldn't bring {N} session(s) back from Later", per-session fallbacks "Failed to move session to Later." · "Failed to bring session back from Later."
- Composer, an agent message for a parked session: "Queued — this session is in Later".

### Mark as Seen Terms

**Mark seen** clears one occurrence of Needs you the operator has looked at: a failed turn, a turn that ended early, a return from Later, or a stopped session's failure. It never mutes the session; the next occurrence raises Needs you again. Never "dismiss", "snooze", "ignore", or "acknowledge" in UI copy.

- Verb: "Mark seen" (row `…` menu, context menu, Kanban card menu; header icon button with the same aria label and tooltip). Single-session controls show only while the daemon reports `attention_dismissible`; selection menus show it with an eligible-session count and disable it at zero. A pending answer, sign-in, or stop keeps its own control and never gets this verb.
- Family verb: "Mark all seen" (same menus, the **Needs you** tab and the Swarm header). A parent shows it only while a session below it needs you. Never name the scope in the label.
- Toast fallback: "Couldn't mark the session as seen."; a newer occurrence reads "session: attention changed before it was marked as seen: {id}"; daemon refusals read "session {id} needs you to answer its permission request / answer its question / sign in to its provider / stop its agent process / resolve the work signal it cannot check before it can be marked as seen".

### Model List Issue Terms

The runtime selector reports provider model list problems behind one warning mark in its search header, placed before the refresh control. Nothing appears while every model list is healthy.

- Warning mark: aria and hover title "Model list issues". Its popover has the label "Model list issues", then the catalog-wide message without a provider name, then one row per provider: the provider name above its message.
- Provider messages: "Sign in to update the model list." (sign-in required) · "The model list took too long to update. Try refreshing again." (timeout) · "Could not update the model list. Try refreshing again." (any other failure).
- Catalog-wide messages: the surface's read error, "Could not refresh the model list. Try again." for a refresh no provider row explains, or "Model catalog may be out of date." when the list is stale and no provider reported a problem.
- Never in this feature's copy: raw subprocess output, a count badge on the mark, or the old inline guidance under the provider chips.

### Composer Mention Terms

A mention is an `@` token that points the agent at a file, folder, or session; the glossary entry **Mention** is authoritative. Nouns are `file`, `folder`, and `session`. The `@` picker reuses the `/` command picker's grammar and the chips reuse the skill chip's grammar in neutral ink; there is no helper prose. The session references block agents receive is fixed English for agents, not UI copy.

- Composer placeholder: "Send a message — type / for commands, @ to mention".
- Picker (listbox aria "Mentions"): groups "Files" and "Sessions"; empty rows "No matching files" / "No matching sessions"; first-load rows "Loading files…" / "Loading sessions…"; errors "Couldn't search files" / "Couldn't load sessions"; truncation footer "Showing results from the first 25,000 files". File and folder rows show the parent directory as secondary text; session rows show "{agent} · {relative time}", and an untitled session shows its id.
- Chips: the file name, the folder name ending in `/`, or the session title (its id when untitled); the tooltip shows the full relative path or the session id. In the transcript a session chip opens that session; file and folder chips are not interactive.
- Never in this feature's copy: "tag", "reference chip", "attach" (attachments send contents; mentions send a link), or "thread" (a session is never a thread).

### Device and Computer Rename Terms

Settings → Account → **Devices** and Settings → Computers share one rename dialog. A device's name follows it across the account, so a rename also shows in Settings → Computers → This computer → **Devices**. Any device may rename itself; only a device trusted for admin may rename other devices.

- Row action: **Rename** (outline button on a device row, including **This device**; a computer row's `…` menu). When this device is not trusted for admin, other devices' **Rename** is disabled with the title "Only a device trusted for admin can do this."
- Device dialog: eyebrow "Devices", title "Rename {name}", description "Change the name shown for this device across your account.", field "Device name", buttons **Cancel** and **Save**.
- Computer dialog: eyebrow "Computers", title "Rename {name}", description "Change the name shown for this computer on all your devices.", field "Display name", buttons **Cancel** and **Save**. The rename reaches CompozyOS Cloud, so your other devices and the hosted browser see it too.
- This computer: row **Computer name** in Settings → Computers → This computer (shown once this computer is linked), description "Your other devices, including your phone, show this name for this computer.", action **Rename**. Dialog: eyebrow "This computer", title "Rename {name}", description "Your other devices, including the hosted browser on your phone, show this name for this computer.", field "Computer name". Fallback error "Couldn't rename this computer."
- Validation: "Enter a name." when the trimmed name is empty; "Use a shorter name. Names can be up to 128 bytes, and accented letters and emoji count as more than one." past the CompozyOS Cloud limit, which counts UTF-8 bytes. A server refusal shows inline under the field and clears when you edit the name or save again; the fallbacks read "Couldn't rename the device.", "Couldn't rename the computer." and "Couldn't rename this computer."
- Success toast: "Renamed device to {name}." · "Renamed computer to {name}." · "Renamed this computer to {name}."
- Never in this feature's copy: "label", "alias", or "nickname" for the name.

### Phone App Terms

The CompozyOS app for iPhone and Android lets a Compozy Pro user follow, steer, and answer sessions on their computers. In stores and in copy the app is "CompozyOS". A phone is a device of kind `mobile`; its UI label is "Phone" (glossary **Phone**). The app uses the same nouns as the desktop: "Computer", "Session", "Agent", "Project", "Needs you", "Compozy Pro", and "Hosted route" for the desktop setting. The phone names the result "phone access" ("Phone access off"). Never "daemon", "tunnel", "grant", "scope", "pairing", or "handset" in app copy.

- Tabs: "Sessions" · "Needs you" · "Computers" · "Settings". Session groups: "Needs you" · "Working" · "Recent". Filter: "All computers" or one computer name. Empty states: "No sessions yet" with "New session"; "Nothing needs you."; "No computer is online."
- Sign-in: "Continue with Apple" (first), "Continue with Google", "Continue with GitHub". Errors: "Can't reach CompozyOS. Check your connection and try again." · "This account is suspended." · "Too many sign-in attempts. Try again in a few minutes." · "This phone was signed out."
- Computer status, one per row and always as text: "Online" · "Offline" · "Phone access off" · "Phone access not allowed" · "Needs Pro" · "Waiting for approval" · "Needs update". Details: "Offline · last seen {time}"; "Waiting for approval on {computer}"; "{computer} denied this phone."; "Approval expired. Try again."; "Update CompozyOS on {computer} to use it from your phone."; "This computer does not allow phone access."; "Can't confirm access to {computer}"; "Can't verify {computer}. The connection was blocked."; "Starting phone access on {computer}…".
- Phone-access guide: title "Set up your computer"; steps name the account provider ("Sign in with Apple on your computer") and the desktop setting "Hosted route" (Settings → Computers), the label that the desktop shows; share action "Send setup link". Desktop Settings → Computers adds "Get the CompozyOS app" with the store links, shown only when the hosted route is on.
- Transcript and composer: "Jump to latest" · "Reconnecting…" · "Show full output" · "Queued" · "Not sent. Retry." · "Stop" (confirm with a native alert) · "This image is too large." · "Phones can attach images only." · "Allow camera access in Settings." · "This session moved to {computer}." · "This session no longer exists." · "This part can't be shown on the phone." · "Couldn't start the session on {computer}." · "Sign in on {computer}". Until answers ship on the phone, cards read "Answer on your computer".
- Answers: the agent's own choice labels in the agent's order (for example "Allow once", "Allow for session", "Deny"). Resolved text: "Already answered on {device name}" · "Already answered on another device" · "Already answered on the computer" · "Already answered by an agent" · "This request expired." · "This request was canceled." · "This request is no longer available."
- Notifications: decrypted title "{computer} · {session title}" and the request as the body (for example "Wants to run: go test ./..."). Fallback text "{computer} needs you" / "{computer} finished a turn"; with preview `none`, "CompozyOS: a session needs you" / "CompozyOS: a turn finished". Test push title "{computer} · Test notification". Android channels "Needs you" and "Finished". Settings: "Needs you" and "Finished" switches; blocked state "Notifications are off for CompozyOS" with "Open Settings".
- Paywall and subscription: "Subscribe" · "Restore purchases" · "Account" · "You have Pro" · "Purchase pending. You'll get Pro when the store confirms it." · "Finishing your purchase…" · "We received your payment, but Pro is not active yet. Pull to refresh or contact support." · "No purchases to restore." · "This subscription belongs to another CompozyOS account." · "Can't load plans. Try again." Before billing ships to testers: "Compozy Pro required". "Manage subscription" opens the store page for a store subscription. For Stripe the app shows the text "Manage this subscription on compozy.com" with no link (store rule 3.1.1). Never a purchase link to the web.
- Account and security: "Sign out" · "Delete account" · "Revoke" (other phones only) · "This phone" · "App lock". Sign-out failure: "This phone may still be listed. Revoke it from another device." Deletion: "That email doesn't match this account." and the store warning that a store subscription keeps billing until the user cancels it in the store.
- Errors of the app: a screen that cannot open shows "Something went wrong" with "Try again" and "Back". Settings → About → "Copy diagnostics" copies the last error for support, and the alert says "Diagnostics copied".

### Surface Aliases

Some canonical nouns are precise in the runtime and opaque on an end-user surface. A surface alias lets the UI use the plain word without renaming anything. **canonical values stay in code, payloads, CLI, API, and reference docs; the alias is a UI label only, never a rename.**

Three rules bind every row:

- The canonical noun stays reachable one step deeper — tooltip, detail view, or inspector.
- An alias never appears in code, wire payloads, CLI verbs, config keys, or generated references.
- An alias must clear the reservations in `docs/_memory/glossary.md` before it lands. This table is mirrored there under Surface Names; the two must be edited together.

| Canonical                                                           | UI surface alias                                                                                          | Notes                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| ------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `daemon`                                                            | "CompozyOS" / "CompozyOS is running"                                                                      | Never "daemon" in end-user UI. The word stays canonical in this file, the glossary, and runtime docs.                                                                                                                                                                                                                                                                                                                                                 |
| `workspace`                                                         | "project"                                                                                                 | Alias may NOT be "environment" — reserved for process-level variables and operating-system context.                                                                                                                                                                                                                                                                                                                                                   |
| `event ledger`                                                      | "history"                                                                                                 | Use only where the implementation actually exposes the event trail.                                                                                                                                                                                                                                                                                                                                                                                   |
| `tool registry` / `toolset`                                         | "what agents are allowed to do"                                                                           | A descriptive gloss, not a label swap. The registry keeps its name in every other surface.                                                                                                                                                                                                                                                                                                                                                            |
| `control surface`                                                   | — drop from UI                                                                                            | Internal vocabulary. It stays the runtime term in specs and docs, and never reaches an end-user label.                                                                                                                                                                                                                                                                                                                                                |
| `capability`                                                        | keep + define on first use                                                                                | Wire identity `(peer_id, capability_id)` is unchanged. Forbidden synonyms (`recipe`, `procedure`, `playbook`) stay forbidden everywhere.                                                                                                                                                                                                                                                                                                              |
| `session`                                                           | keep + gloss on first use                                                                                 | Already everyday English; it earns a gloss, not an alias.                                                                                                                                                                                                                                                                                                                                                                                             |
| `terminal`                                                          | "Terminal"                                                                                                | First-class product surface. Never label it "console" or "shell pane".                                                                                                                                                                                                                                                                                                                                                                                |
| `credential request`                                                | "Password request"                                                                                        | Also for a one-time code. Never "permission".                                                                                                                                                                                                                                                                                                                                                                                                         |
| `approver`                                                          | "Approval device"                                                                                         | `approver` stays in CLI, API, and reference docs.                                                                                                                                                                                                                                                                                                                                                                                                     |
| credential `grant`                                                  | "Active access"                                                                                           | `grants` stays in CLI and API. Never "grant" or "lease" in the UI.                                                                                                                                                                                                                                                                                                                                                                                    |
| `Loop`                                                              | — pending owner decision                                                                                  | Do not alias. `workflow` is no longer a forbidden synonym for `capability`, but the historical "workflow" positioning is still warned off in the glossary. No alias until the owner decides.                                                                                                                                                                                                                                                          |
| `job` / `trigger` (automation entities)                             | "Automations"; "scheduled automation" (job), "automation on an event" (trigger), "link" (webhook trigger) | One UI noun for both entities: the window, dock, palette view, and Settings row read "Automations", and a row says how it starts ("On a schedule", "When something happens", "When another app calls a link"). `job` and `trigger` stay canonical in code, wire payloads, CLI verbs, tool ids, config tables, and reference docs, reachable one step deeper (Inspect: "This is a job in the daemon's terms."). Never "rule", "workflow", or "recipe". |
| settings group `Operator`                                           | "Personal"                                                                                                | Group label only.                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| settings section `Observability`                                    | "Diagnostics"                                                                                             | Section label only.                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| settings section `Attention`                                        | "Notifications"                                                                                           | Section label only.                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| Settings → Computers                                                | "Computers"                                                                                               | Manage computers and remote access.                                                                                                                                                                                                                                                                                                                                                                                                                   |
| settings group `workspace`                                          | "Basics"                                                                                                  | Group label only.                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| settings group `runtime`                                            | "Agents"                                                                                                  | Group label only.                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| settings group `system`                                             | "Advanced"                                                                                                | Group label only.                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| Loop `generation`                                                   | "round"                                                                                                   | One iteration of a Loop run. Wire, CLI, and payloads keep `generation`.                                                                                                                                                                                                                                                                                                                                                                               |
| Loop step `quarantined`                                             | "Needs a decision"                                                                                        | A step removed from scheduling after repeated failures or upgrade quarantine, shown in warning tone; the UI verb is "Retry" (wire: requeue), plus "Cancel" and "Change" for retired watch causes.                                                                                                                                                                                                                                                     |
| fork (built-in Loop)                                                | "Copy and edit"                                                                                           | UI verb for forking a built-in Loop into the project.                                                                                                                                                                                                                                                                                                                                                                                                 |
| extension dev overlay                                               | "local development copy"                                                                                  | Menu verb "Unlink local copy".                                                                                                                                                                                                                                                                                                                                                                                                                        |
| session status tokens (`waiting-for-input`, `hung`, `unhealthy`, …) | "Needs your answer", "Stuck", "Having trouble", …                                                         | Display words only; the token stays on `data-badge`/aria. Color only states that need the user.                                                                                                                                                                                                                                                                                                                                                       |
| permission `approve-edits` / `auto` / `approve-all`                 | "Accept edits" / "Auto-review" / "Full access"                                                            | Labels only; wire values are unchanged, and `deny-all` and `approve-reads` keep their labels. Exception to one-step-deeper: the value is reachable in the site docs, `packages/site/content/docs/sessions/permissions.mdx` (a label → value table), not in the UI.                                                                                                                                                                                    |
| device kind `mobile`                                                | "Phone"                                                                                                   | Device lists show "Phone" with the model name. `mobile` stays in code, payloads, CLI JSON, and reference docs. Mirrored in the glossary Surface Names table.                                                                                                                                                                                                                                                                                          |
| agent setup section                                                 | "Setup"                                                                                                   | Section label on the agent home. No canonical wire noun.                                                                                                                                                                                                                                                                                                                                                                                              |
| `SOUL.md`, page slug `what-it-does`                                 | "Instructions"                                                                                            | Setup row, page title, editor head, and aria. Exception: reachable at the page URL (`what-it-does`) and `agents/soul.mdx` in the site docs, not in the UI. Never "What it does" or "How it behaves".                                                                                                                                                                                                                                                  |
| `HEARTBEAT.md`, `check_ins`, page slug `check-ins`                  | "Heartbeat"; one scheduled run is "a heartbeat"                                                           | Setup row and page title; copy reads "Next heartbeat", "Recent heartbeats", "Heartbeat is off". Exception: reachable at the page URL (`check-ins`) and `agents/heartbeat.mdx` in the site docs, not in the UI. Code identifiers (`checkIns`, `check-ins-view.tsx`) keep the wire noun. Not the task-lease Heartbeat.                                                                                                                                  |
| `MEMORY.md`                                                         | "Memory"                                                                                                  | Setup row and page title; entries stay "notes" in copy. Exception: reachable in `skills/compozy/references/agent-memory.md` and the site agents docs, not in the UI. Never "What it remembers".                                                                                                                                                                                                                                                       |
| agent tools setup row                                               | "Tools"                                                                                                   | Setup row and panel title. No canonical wire noun. Never "What it can use".                                                                                                                                                                                                                                                                                                                                                                           |

`Roles`, `Hooks`, and `Extensions` keep their names — they are glossary terms that already read plainly.

### Agent Artifact Terms

- `capability`: the canonical term for reusable agent artifacts advertised or transferred between peers.
- `skill`: local procedural instruction loaded by CompozyOS.
- `AGENT.md`: single-agent definition format.
- `AGENTS.md`: project-level agent instruction file.

Forbidden synonyms for `capability` in current behavior:

- `recipe`
- `workflow`
- `procedure`
- `playbook`

Use those words only when discussing external systems or historical migration context, and make that context explicit.

### Autonomy Terms

- `task run`: durable work record.
- `claim token`: ownership token for a claimed run. Never expose raw tokens in public examples.
- `claim_token_hash`: safe public form.
- `lease`: bounded ownership interval.
- `safe spawn`: daemon-managed child-session creation with TTL, caps, and permission narrowing.
- `coordinator`: managed CompozyOS session that orchestrates coordinated work.
- Agent kind: "Always-on" (`always_on`) and "On-demand" (`on_demand`), hyphenated as labels and before nouns ("an always-on agent"), in sentence case. The v0.5.0 word "Stays on" (`stays_on`) is retired; the input alias is removed in the release after v0.5.2. The glossary entry **Always-on agent / On-demand agent** is authoritative.
- The skill-source "always on" flag (Settings → Skill sources) is a different concept, "always loaded", and keeps its wording. No agent copy reuses it.

- Unsaved agent edits: title "Discard unsaved changes?"; description "Your edits to {page or agent} will be lost."; one operator close covering several edited windows asks once with "Your edits in {N} windows will be lost."; buttons "Keep editing" · "Discard changes". Edits a command from outside the client or a project switch takes away come back unsaved when that page opens again, with no extra copy.

### MCP Server Sign-in Terms

- Settings → MCP servers row status: "Needs sign-in" (no grant yet), "Sign-in expired" (renewal is failing or cannot run), and "Sign-in ended" when the provider ended the grant and renewal cannot recover it. Under "Sign-in ended" the row shows "The provider ended this sign-in ({HTTP status} {OAuth code}). Sign in again." and the action reads **Reauthorize**. Show only the status and code, never the provider's description text.

### Case Tracking Terms

Terms: **case**, **signal**, **case step**, **attempt**, **result**, **evidence**, **quiet heartbeat**
(glossary).

- "Case" is the product term. Never "incident" or "trail".
- "Resolved" is said only when the source or the operator said it. A merged pull request is
  "Delivered", and ended work with no record is "Ended, no result recorded".
- The views are "Path", "Lanes", "Graph" and "All events". The path is titled "Main path",
  "Current path" or "Last path tried".
- A derived link says "Derived"; an absent record says "Missing record". Never fill one with a guess.
- Never summarize a period as quiet while a source failed or a source result was not recorded.

### Check-in Tools and Picks Terms

- MCP authority overrides: "Treated as read-only"; "These tools can run in check-ins without being listed under What it can change." List each server and raw tool name in the approval notice and save confirmation. With overrides and no listed writes: "No tools listed; read-only overrides apply below". Never say "Nothing, reads only" when overrides exist.

Terms: **check-in action**, **auto-accept**, **pick**, **check-in authority** (glossary). The UI calls one check-in "a heartbeat"; reports and notifications may say "check-in".

- Notifications: activity report "Your agent made 1 change" / "Your agent made {N} changes" (only uncertain writes: "Your agent may have changed something"); a report whose every proposal was auto-accepted "Your agent acted on a check-in"; unapproved authority "Check-in changes need your approval", once per digest.
- Report: tool line "Check-in used {N} tools · {M} changes · {K} blocked", hidden at zero tools; activity report "The check-in made {N} change(s)"; effect `maybe` reads "May have changed". In the While you were away card an activity report is worth knowing: "A check-in made {N} change(s)" (only uncertain writes: "A check-in may have changed something"), described "It used the tools you approved for check-ins." or "{N} call(s) may have changed something."
- Delivery check: it is not a check-in, so never use the activity report copy for it. A turn that waits for the operator reads "{Agent} needs you". A blocked turn reads "{Agent} couldn't finish this request". Other results show no card.
- Proposals: chip "Auto-accepted" with the action title and no Pick button; waiting reasons "Daily auto-accept limit reached", "The agent is busy; pick it when ready", "Waiting for your approval of check-in changes", "The agent was paused" (`inactive`), "The agent has no main session" (`no_main`), each with Pick.
- Blocked reasons: "Not allowed in check-ins" (`check_in_write_not_allowed`), "Would need your approval" (`check_in_write_needs_approval`), "Not available in check-ins" (`check_in_tool_not_writable`), "Tool limit reached" (`check_in_tool_budget_exhausted`), "Blocked" for other codes.
- Editor: section "What it can change" (empty: "Nothing, reads only"; helper "Check-ins run unattended. Only these tools can change things, and only if the agent could run them without asking."); section "Actions" with the toggle "Do it without asking me" (helper "Runs in the agent's main session with its own permissions.").
- Never "auto-approve" for auto-accept, and never "read-only check-in" for a check-in that has tools.

### Browser

- Use **Browser** for the app and its start view. Call a live page a **tab**.
- Use **Journal** for the activity record in the window, drawer, and settings.
- Describe events in the past tense. For example, use “Clicked the Install button”. Never show action codes or typed values.
- Write “You are driving” or “{Agent} is driving”. Use **Take control** and **Return to agent** for the actions.
- Use **On this computer** and **Streamed** for runtime labels. Reserve “runtime” for Settings and tools.
- Write “{Agent} needs you to sign in”. Use **Done signing in** for the action.
- Show the profile name. Omit the default profile from tab rows. Never use a profile ID as a label.

### Password Approval Terms

An agent asks to use a password or a one-time code from 1Password. The glossary owns **Agent vault**, **Password request**, **Approval device**, **Active access**, and **Start again**.

- Say "password" for the feature and "one-time code" for the 6-digit code. Never "TOTP", "OTP", or "one-time password".
- Say "approve", "approval device", and "active access". Never "grant", "lease", "passkey", "broker", or "credential" as a label.
- Pill and row: "Waiting for your approval · {item}". Card question: "Use {item}?". Actions: "Approve" · "Deny" · "Review" · "Revoke".
- Duration: "How long the approval lasts" with "Once" · "1 hour" · "4 hours" · "8 hours". Before a time, say that any command or hidden prompt in the session can use the fields until then.
- Name the system check of the device: "Face ID", "Touch ID", "your fingerprint or face", "Windows Hello", "your Mac password". Never "biometrics" or "user verification".
- Device setup: "Set up this device" · "Codes match" · "Not my device" · "Start again". Phone: "Settings → Password approvals".
- Show the exact command. Never show a value, and never say that a value was "sent" when the result is not known.
- Say that approvals stop mistakes. Never say that approvals make agents safe, or that a value cannot leak.

### OS Shell Terms

The web UI presents as a desktop environment. These terms are runtime-true — each names a real surface or projection, never an aspirational one. A `workspace` remains the project/runtime scope; each workspace owns one or more persistent visual `desktops`.

- `workspace`: the project root and scoped runtime context. The Workspaces surface switches runtime scope; it does not manage visual desktops.
- `desktop`: one persistent virtual arrangement inside a workspace. It owns one tab bar. Switching desktops does not switch runtime scope.
- `window`: a frame hosting one app's durably resumed route subtree; the views inside are the same views the routes render. A window belongs to exactly one tab of one desktop: it is a tab of its own or a member of a split inside a tab. It only opens or closes; there is no minimize, maximize, or zoom.
- `tab`: one entry of a desktop's tab bar, holding one window or a split. Tab menu: **Pin tab** / **Unpin tab**; **Move ▸** (**Left**, **Right**, then a **To desktop** group naming every other desktop); **Split with ▸** (every other tab by its title); **Arrange ▸** (**Main and stack**, **Columns**, **Grid**, then **Balance sizes**); then **Close tab** and **Close ▸** (**Other tabs**, **Tabs to the right**, **Tabs to the left**, **All tabs**); then **Reopen closed tab**. An item is absent where it cannot apply, and a submenu left with no item is absent too.
- `split`: windows side by side inside one tab, resized only at the seam between them. A split window's head offers **Move to new tab** and **Close window**.
- A Terminal window also offers **Hide terminal** (−) beside **Close window**. It removes only the view. The command continues. Omit it on the launcher, on a missing terminal, and on the sole window of a pinned tab.
- Layout upgrade: a success is a bell item (and its one toast), never an inline notice: **Your windows are now tabs** with the counts ("3 floating windows and 1 minimized window are tabs now."; "1 floating window is a tab now."; with no counts "Floating and minimized windows are tabs now."), plus "1 pin inside a split was removed." / "{n} pins inside splits were removed." when pins were dropped; activating the item marks it read. On failure the inline notice reads **We could not move your layout to tabs** — "Your previous layout is saved and nothing was lost. This desktop started empty so you can keep working." — with **Retry** (reads **Retrying** while it runs) and **Dismiss**; Dismiss acknowledges the notice and keeps the saved layout. Retry errors toast "Your layout changed after the upgrade failed, so it was kept as it is." when the layout changed since the failure, else "Couldn't move your layout to tabs. Try again."; a failed dismissal toasts "Couldn't dismiss the notice. Try again."
- `desktop pager`: the desktop indicators in the menubar tray, one dot per desktop; a click switches and an amber dot marks an off-screen desktop that needs you. Each dot's menu reads **Rename**, **Move left**, **Move right**, **Close desktop**, **New desktop** (an item absent where it cannot apply). While a tab is dragged the dots grow into targets labelled "Move tab to {desktop}"; while a window is dragged by its head they read "Move window to {desktop}". Past seven desktops, "Show N earlier/later desktops" controls open Desktops Overview. The All desktops button beside them opens Desktops Overview, where create, rename, reorder, tab moves and delete also live (closing a desktop with tabs asks where they go; a desktop holding only blank New tab tabs closes with the plain confirm); Rename and Close desktop from a dot's menu finish on that desktop's card.
- `dock`: the rail of app launchers along the left edge (a bottom tab bar in compact presentation), with running indicators and badges bound to runtime projections. Its foot holds the profile switcher, the light/dark toggle, and Settings. User-facing copy says "dock", not "rail".
- `menubar`: the top bar — CompozyOS mark (its menu holds Settings), **All projects** globe, destination chip, app menus, then the tray: desktop pager, All desktops, **Usage** (present only while the active profile has usage targets; it shows the lowest remaining limit, the pinned account, or with a provider proxy the count of available accounts; its panel opens the **Usage** app and the usage or provider proxy settings), the approvals bell, the ⌘K palette. The globe sits between the mark and the chip and is the only owner of breadth: pressed is **All projects**, unpressed is the focus. The chip's switcher lists **All projects**, **User**, then the projects; picking one sets the focus. Chip identity is the project name when a project is focused, **User** (`~`) when User is focused, or **All projects** (stacked mark) while the globe is pressed; its tooltip then reads "Back to {project | User}".
- `window manager`: the daemon-authoritative, workspace-scoped topology and command surface for desktops and windows. Browser focus and the active desktop are client-local projections.
- `theme`: the light or dark color scheme. Settings › Appearance offers **Light**, **Dark**, and **System** (help: "System follows your computer's light or dark setting."); Dark is the default. The dock-foot toggle reads "Switch to light mode" / "Switch to dark mode" (tooltip "Light mode" / "Dark mode"). Say "light" and "dark", never "night mode" or "day mode".
- `fonts`: Settings › Appearance › **Fonts** has two rows, **Interface** (help: "Menus, lists, and conversations.") and **Code** (help: "Code blocks, diffs, paths, and the terminal."), under the line "Fonts apply to every app connected to this CompozyOS." Each picker lists **Default · Inter** / **Default · Geist Mono**, the catalog (**JetBrains Mono**, **System**), and an **Installed** group where the device allows it; search reads "Search fonts…" and the reset link reads **Use default**. Name fonts by their family, never "typeface" or "font family".
- Empty desktop: a desktop is never empty. A new desktop, or one whose last tab closed, gets one tab holding a **New tab** window: the line "This tab is empty", the **Choose a destination** button (it opens the palette scoped to this window) and "or press ⌘K". Choosing a destination replaces the New tab window. No card, never a modal and never a blocking wall.
- Window menu: **Move to new tab** (a split member), **Swap ▸** (**Left**, **Right**, **Up**, **Down**: trades the focused split member with its neighbour on that side; a side with no neighbour is absent), **Arrange ▸** (**Main and stack**, **Columns**, **Grid**, **Balance sizes**), **Move to desktop ▸** (sends the focused window's tab to another desktop by name), **All desktops**, **Close window**. Use "desktop", never "space" or "workspace", for these destinations.

### Provider Proxy Terms

- Name: **Provider proxy** (pt-BR **Proxy dos provedores**). Say `CLIProxyAPI` only for the server itself. Do not say "gateway", "relay" or "balancer".
- Keys: **Client key** (sessions use it) and **Management key** (optional, shows accounts and limits). Do not say "API key" for one of them.
- Routes: **Through the provider proxy**, **Direct sign-in** and **Custom command**. The actions are **Use the proxy** and **Use the direct sign-in**.
- States: **Off**, **Connected**, **Not reachable**, **Client key refused**, **Management key refused** and **Update required**. Say what still works: "Sessions use the proxy, but accounts and limits are not visible."
- Counts: "3 of 5 available". When none is available: "None available · first returns in {wait}". An account at its limit reads "Back in {wait}". Do not use the word "pool" in the interface.
- Quota wait: **Waiting for quota**. It is a wait, not an error. Say that the session continues by itself, and give the time only when it is known. Lists, the board and subagent rows read "Waiting for quota · {time}". The other notice titles are **Continuing**, **Automatic resume is off** and **Automatic resume stopped**. The actions are **Continue with another agent…** and **Don't continue** (pt-BR **Não continuar**). A message that did not run reads **Not sent**. The transcript reads "Waited {time} for quota, then continued".
- Settings: **Test accounts when quota returns** and **Continue sessions when quota returns**.
- Account test: **Test now** (pt-BR **Testar agora**), only on an account at its limit. Say "The test passed" or "The test failed", and what it means for the account.
- Numbers: the web shows remaining quota ("12% left"). The CLI, the API and the tools show used quota (`used_percent`). State the direction when both appear in one text.
- Names: **Hide account names** replaces a login with "Claude Code 1". Agents always get hidden names.

### Marketplace Terms

Browse is grouped by **category**, never by source. Category labels are owned by the daemon label table in `internal/marketplace/category.go`; this list reviews them. The web renders the labels the daemon returns and never hardcodes them. Change a label here and in that table together.

- Categories, in display order: **Productivity**, **Communication**, **Design**, **Development**, **Data & Analytics**, **Cloud & Infrastructure**, **Finance & Payments**, **Sales & Marketing**, **Research & Learning**, **Security**, **AI & Agents**, **More**. **Featured** precedes them only when a CompozyOS-curated source features entries. Never color a category; tone lives only in the row action.
- Section and page: the section heading is the category label; its link reads **View all · N** (accessible name "View all {Category}"), where N is the daemon's full count. The category page title is the label; its search reads "Search {Category}" (placeholder "Search {Category}…"); the end of a page reads **Load more**. An empty scoped search reads `No results for "{q}" in {Category}`; an empty category reads "Nothing in {Category} yet". An unknown id reads "This category doesn't exist" with **Back to Marketplace**.
- Entry detail attribution: "From {source}", using the source's display name.
- **What's inside** groups a kit by kind and never shows the wire kind: **Agents**, **Agent instructions** (`agent.soul`), **Heartbeats**, **Skills**, **MCP servers**, **Tools**, **Loops**, **Scheduled automations** (`automation.job`), **Automations on an event** (`automation.trigger`), **Hooks**, **Layouts**. A resource reads **Live** or **Shipped**; its id is the title of its name.
- Row action (one per row, accessible name includes the entry name, e.g. "Add Notion"): **Add** → **Adding…** while it runs, then the toast "{name} added". After adding, the row reads **Set up** (a required value is missing or a server waits for sign-in), **Ready** (quiet check, no button), or **Turn on** (installed but off). When an installed server reports a failure, the row reads **Unavailable** with the daemon's reason as its description. When turning on fails after install, the row reads **Couldn't turn on** with **Retry** (accessible name "Retry turning on {name}") and the toast reads "Added {name} but couldn't turn it on". Use "Add" and "turn on", never "Install and enable" or "Activate", in this flow; the install review dialog's primary button also reads **Add**.
- Live region (polite, one announcement per transition): "Adding {name}…" while Add runs; "{name} added · Ready", or "{name} added · Set up to finish" when a server waits for sign-in; "Added {name} but couldn't turn it on: {cause}" when the enable fails after install; "{name} turned on" after a Retry or Turn on succeeds. A failed Retry announces the daemon's message, which also becomes the Retry button's description ("Added but couldn't turn on: {cause}").
- Catalog failure (nothing to show, with **Retry**): when the daemon reports its sources unreachable, "The marketplace is unreachable" / "No sources responded. Retry, or come back in a moment."; when the read itself fails (a daemon error), "Couldn't load the marketplace" / "Something went wrong while loading the catalog. Retry, or come back in a moment." Never call a daemon error unreachable.

### Removed Built-in Terms

A **built-in** is an extension CompozyOS ships. Removing one permanently keeps it from returning on restart or update until someone restores it. Use "built-in" in copy, never the bundled code term.

- Section label on the installed list: **Removed built-ins**. It appears only while at least one built-in is permanently removed, and is hidden otherwise.
- Row: the name, then "Removed {time}" with the absolute removal time. Rows keep the daemon's order.
- Row action: **Restore** (accessible name "Restore {name}"); **Restoring…** while it runs. Only one restore runs at a time, and the action is absent, not disabled, for a viewer who cannot restore.
- Success toast: "{name} restored". The built-in then appears in the installed list as enabled, with no reload.
- Conflict, inline on its row: "{name} is already installed. Remove the installed copy first." The row stays listed. Any other refusal shows the daemon's message on the same row.
- Load failure, with **Retry**: "Couldn't load removed built-ins", then the daemon's message. Never an empty list in its place.

### Burned-Out Marketing Phrases

Avoid these unless quoting another source:

- `AI-powered`
- `revolutionary`
- `game-changing`
- `next-generation`
- `supercharge`
- `unleash`
- `seamless`
- `effortless`
- `10x`
- `cutting-edge`
- `state-of-the-art`
- `magical`
- `build the future`
- `empower your developers`
- `production-ready` without concrete evidence
- `wedge`
- `full-feature`

## 7. Claim Standards

Truthful copy beats plausible copy.

Do not turn roadmap, mockups, Paper artboards, desired architecture, old specs, or aspirational comments into present-tense product claims.

### Maturity Labels

Use these internally when drafting. Public copy can include the label when it clarifies risk.

| Label         | Meaning                                                                  | Public Claim Style                           |
| ------------- | ------------------------------------------------------------------------ | -------------------------------------------- |
| `shipped`     | Implemented, tested, and visible through public surfaces.                | Present tense.                               |
| `alpha`       | Shipped but intentionally early.                                         | Present tense with alpha context.            |
| `partial`     | Some paths work; others are intentionally incomplete.                    | Narrow claim only.                           |
| `scaffolding` | Framework/gates/types exist, but user-visible execution is not complete. | Do not market as a complete feature.         |
| `planned`     | Spec or roadmap only.                                                    | Future/RFC language only.                    |
| `deprecated`  | Old behavior or term being removed.                                      | Avoid except migration or changelog context. |

### Required Evidence

Before publishing a concrete claim, identify at least one strong source:

- implemented code path
- CLI command or generated CLI reference
- HTTP/UDS/OpenAPI endpoint
- public docs page
- test or QA evidence
- release PR or changelog entry
- runtime screenshot or web UI backed by real data
- protocol spec for protocol behavior

Use stronger evidence for stronger claims. "Only", "first", "complete", "secure", "production", "guaranteed", and numeric claims require especially strong evidence.

### Numbers and Counts

Numbers drift. If public copy uses a number, keep its source and update trigger obvious in the implementation or nearby docs.

Examples:

- Supported agent count must match provider/runtime truth.
- Tool count must match the current registry or release snapshot.
- Platform support must distinguish live, alpha, next, and planned.

### Words That Need Care

- `today`: use only for behavior actually available in the current release or current public branch context.
- `shipping`: use only for merged or released behavior.
- `supported`: use only when install/config/runtime docs and tests make support real.
- `live`: use only for working public paths.
- `next`: use only for clearly marked near-term roadmap or staged platform status.
- `open`: specify whether this means source, protocol, extension point, or documentation.
- `secure`: state the mechanism, not the adjective.

## 8. Surface Playbooks

### Homepage / Landing

Goal: make the core difference obvious quickly.

Use:

- the Hero Lock in §2 verbatim: headline, subhead, and the small category label.
- the compression promise first, then proof that loops, triggers, permissions, approvals, automation, and supervision come built in (create, automate, supervise).
- agent neutrality as a feature line: CompozyOS runs the agent CLIs people already use (Claude Code, Codex, and Cursor).
- extensibility as the next criterion: show how extensions, hooks, skills, SDKs, and tools participate in the same runtime.
- architecture only as a why-it-holds caption ("one runtime, one state model"), never a section lead.
- install path as primary conversion.
- concrete signal cards only when the numbers are current.

Avoid:

- leading with ACP, JSON-RPC, stdio, UDS, SQLite, delivery internals, or package names.
- leading with architecture, OS purity, or category tests.
- centralization framing ("one workspace", "all your agents in one place") as the promise.
- generic "agent OS" claims without proof.

### Runtime Docs

Goal: help people run and understand their agents; the daemon serves them underneath.

Use:

- problem -> outcome -> command/API reference -> architecture.
- direct second person for procedures.
- generated CLI/API references for exact flags and routes.

Avoid:

- paraphrasing generated references.
- burying user action under implementation internals.
- describing planned features as current behavior.

### Blog / Launch Posts

Goal: explain why the product matters and what ships.

Use:

- narrative openings are allowed.
- concrete "what ships today" sections.
- alpha constraints where relevant.
- direct links to docs or commands.

Avoid:

- launch copy that outruns implementation.
- invented market stats.
- overbroad competitor attacks.

### Changelog / Release Notes

Goal: record real merged work.

Use:

- `added`, `changed`, `fixed`, `breaking` lists from git history and PR descriptions.
- direct behavior descriptions.
- migration steps when required.

Avoid:

- aspirational copy.
- roadmap language.
- claims not tied to merged work.

### Web UI Microcopy

Goal: tell the person what is true and what they can do next.

Internal CompozyOS windows have no maximize, minimize, or zoom control. To give one
window the whole work area, use **Move to new tab**; never label an internal control
"Zoom window" or "Restore window". Native browser or application fullscreen is separate.

Composer send feedback: a prompt the daemon refuses reads "Message not sent: {daemon reason}. Your draft was kept." A prompt that never got an answer after its session window closed reads "Couldn't confirm the message was sent. Your draft was kept." Either way the text and files return to that session's composer. Enter held by a send blocker answers with the blocker itself ("Saving {file}", "Remove files that are not supported", "This agent does not accept images").

Use:

- current state, next action, and consequence.
- labels that map 1:1 to a backend noun, using the §6 surface alias where one is defined; the canonical noun stays reachable (tooltip, detail, inspector).
- empty states that explain why no data appears and what to do next.

Avoid:

- UI-only promises.
- controls or metrics the runtime does not model.
- cute empty states.

### CLI Help

Goal: make commands predictable and scriptable.

Use:

- exact nouns and verbs.
- output format guidance when useful.
- examples with safe placeholders.

Avoid:

- marketing slogans.
- raw secrets or raw claim tokens in examples.
- behavior that differs from generated docs.

### OpenGraph / SEO / Package Metadata

Goal: keep compact public summaries aligned.

Use:

- one-liners from this file.
- current positioning.
- no stale feature counts.

Avoid:

- old hero lines after the site narrative changes.
- generic SaaS language.
- protocol jargon without context.

## 9. Copy Patterns

### One-Liner

Formula (never a feature roll — the claim is what it keeps doing for the person and the pain it removes):

```text
CompozyOS is <the promise as a noun phrase>: <what it keeps doing for the person, in plain verbs>, without <the concrete pain it removes>.
```

Approved:

```text
CompozyOS is the autonomous control plane for your agents: it keeps every agent session visible and steerable and lets always-on agents check in on their own, without anyone watching each terminal.
```

### Hero

Use the Hero Lock in §2 verbatim across the landing and launch surfaces. Keep the subhead adjacent
to the headline, keep the category label small, and never let architecture, centralization, stand in for the promise.

### Feature Card

Formula:

```text
Eyebrow: <domain noun>
Title: <verb-forward benefit>
Description: <mechanism + proof in one sentence>
Optional cite: <doc/source path>
```

Good:

```text
Eyebrow: Tasks
Title: Hand off work with evidence
Description: Task runs retain ownership, review decisions, and the evidence needed for the next step.
```

Weak:

```text
Eyebrow: Innovation
Title: Seamless agent collaboration
Description: CompozyOS unlocks the future of autonomous teamwork.
```

### Docs Overview

Formula:

```text
This page helps you <reader task>. You will use <surface/command/API> to <outcome>. Before changing <thing>, understand <constraint>.
```

### Release Note

Formula:

```text
Added <public behavior> so <human/agent outcome>. This is available through <CLI/API/UI/docs path>.
```

### UI Empty State

Formula:

```text
No <object> yet. <What creates it>. <Primary action>.
```

Good:

```text
No task runs yet. Publish a task or let a coordinator enqueue work for this workspace.
```

### Error Copy

Formula:

```text
<What failed>. <Why, if known>. <Next safe action>.
```

Avoid blaming the person. Avoid hiding the cause when the runtime knows it.

### CTA Vocabulary

Prefer:

- `Install the runtime`
- `Start the daemon`
- `Open the runtime docs`
- `Create a session`
- `Send a message`
- `Build an extension`
- `Inspect events`

On plain-register surfaces (first-run, onboarding, empty states, approvals, notifications) prefer the CTA that names the outcome in everyday words:

- `Open CompozyOS`
- `See what's running`
- `Approve this step`
- `Stop this run`

Avoid:

- `Get Started` when a specific action exists. The ban is conditional: if a more specific true action exists, name it; if nothing more specific is true yet, `Get Started` is allowed.
- `Learn More`
- `Submit`
- `Click Here`
- `Unlock`
- `Supercharge`

## 10. Examples & Anti-Patterns

### Strong CompozyOS Copy

```text
Real commands, not docs-ware.
```

Why it works: short, specific, dry, and tied to a command surface.

```text
No Docker. No Postgres. compozy daemon start.
```

Why it works: concrete local-first proof.

```text
Orca, Paperclip, Smithers, Hermes, OpenClaw, Synara, and T3 each prove demand for part of the system. CompozyOS ships those parts in one product, batteries included.
```

Why it works: names the comparison set and frames the difference as compression rather than an unsupported ranking. Comparison surfaces may name systems; the narrative enemy stays the DIY stack.

### Weak CompozyOS Copy

```text
An AI-powered platform to supercharge agent workflows.
```

Why it fails: generic SaaS language, no mechanism, no proof, banned terms.

```text
Seamlessly orchestrate limitless autonomous agents.
```

Why it fails: vague adverb, overbroad autonomy claim, no limits or evidence.

```text
The most advanced agent protocol.
```

Why it fails: unsupported ranking, protocol-only framing, no runtime proof.

### Drift Example

If site metadata, OpenGraph images, hero copy, and docs intro use different one-liners, agents should stop and reconcile the copy through this file before adding more variants.

Known drift to watch for:

- the retired hero resurfacing anywhere: "The only true OS for AI agents", the OS-test definition, "an agent operating system for real work", "a local-first operating system for agent work", or "gives agent work a durable place to live" in metadata, OG images, docs intros, or package descriptions.
- architecture climbing into headline slots: "one runtime, one state model" or OS-purity tests as a promise instead of a why-it-holds caption.
- centralization framing returning: "one workspace", "all your agents in one place".
- `capability` vs old `recipe`, `workflow`, `procedure`, or `playbook` language.
- runtime behavior that moved from planned to shipped or from spec to deleted.
- register and audience collapsing into one claim: plain register is required on every end-user surface today, while serving people who don't write code is still vision. A plainly written surface is not evidence the workflow reaches them, and a technical workflow is not permission to write a surface obscurely.
- a surface alias escaping the UI: an alias appearing in code, payloads, CLI verbs, config keys, or generated references is a rename, and renames do not happen through §6.
- people-first language drifting back toward control-room personas: the runtime term is `control surface`.

## 11. Agent Prompt Guide

Use these as task-local prompts after reading the target files.

### Rewrite a Homepage Hero

```text
Use COPY.md and DESIGN.md. Use the §2 Hero Lock verbatim; do not invent or relock the headline or subhead. Lead with the compression promise, prove the built-ins (create, automate, supervise) with current runtime evidence, keep architecture as a why-it-holds caption. Primary CTA installs or starts the runtime; the secondary CTA points to the strongest supporting proof.
```

### Write a Docs Intro

```text
Use COPY.md, docs/_memory/glossary.md, and the generated CLI/API reference for this surface. Start with the reader's task, then the CompozyOS surface used to complete it, then constraints. Do not paraphrase generated flags or endpoints if a generated reference exists.
```

### Write a Feature Card

```text
Use a domain eyebrow, a verb-forward title, and a one-sentence mechanism. Include proof through a command, route, artifact, or docs path. Avoid "seamless", "powerful", "AI-powered", and unsupported counts.
```

### Write a Changelog Entry

```text
Use only merged work. Group into added/changed/fixed/breaking. State behavior, user impact, and migration notes when needed. Do not include roadmap or launch hype.
```

### Write UI Microcopy

```text
Map every label 1:1 to a backend noun, using the COPY.md §6 surface alias where one is defined; keep the canonical noun reachable one step deeper (tooltip, detail, inspector). State what is true, what action is available, and what happens next. Do not imply a metric, control, or repair path exists unless the runtime exposes it.
```

### Review Public Copy

```text
Check runtime truth, glossary vocabulary, claim maturity, CTA specificity, forbidden phrases, stale counts, and metadata drift. If a claim cannot be traced to code, docs, tests, generated references, or a release artifact, narrow or remove it.
```

## 12. Review Checklist & Maintenance

Before shipping copy or product-facing text, verify:

- Runtime truth is checked against current code, generated references, docs, tests, or release artifacts.
- The copy uses `CompozyOS` and `compozy` correctly.
- Glossary terms are applied, especially `capability`, `skill`, `AGENT.md`, and `AGENTS.md`.
- Inline example lists of agent CLIs use the canonical trio (Claude Code, Codex, and Cursor) unless a CLI-specific reason exists.
- ACP driver/agent counts in public copy are derived from `BUILTIN_PROVIDER_COUNT`, not a hardcoded number.
- Claim maturity is clear.
- The promise leads: the autonomous control plane for your agents. Architecture ("one runtime, one state model", OS-purity tests) appears only as a why-it-holds mechanism, never in a headline slot.
- No `wedge`, no `full-feature`, and no `simple`/`easy` claims without a metric behind them.
- No centralization promise (`one workspace`, `all your agents in one place`).
- Register and audience are checked separately: every end-user surface reads plainly today, and present-tense audience claims stay within developers and technical operators — people who don't write code stay future-framed.
- Surface aliases match the §6 table, clear the glossary reservations, and appear as UI labels only; the canonical noun is still reachable one step deeper.
- Numbers and counts have a source and update trigger.
- CTAs name a concrete action.
- Marketing body avoids `we` and `our`.
- No emoji, exclamation marks, or banned hype phrases appear.
- Docs do not paraphrase generated API/CLI references where generated references exist.
- UI copy does not invent unsupported controls, states, metrics, or repair paths.
- End-user surfaces (homepage, UI microcopy, onboarding, empty states) read plainly without protocol knowledge; runtime jargon appears only where precision earns it.
- OpenGraph, SEO, package metadata, and social snippets match current positioning.
- `DESIGN.md` remains the visual authority; this file remains the verbal authority.

Update `COPY.md` when:

- product positioning changes
- a public feature moves between planned, partial, alpha, shipped, or deprecated
- canonical vocabulary changes
- homepage hero or product one-liner changes
- the canonical example trio of agent CLIs needs to change
- generated CLI/API surfaces change in a way that affects public docs or examples
- a review finds repeated copy drift across surfaces

Do not use `COPY.md` as a dumping ground for campaign-specific copy. Put dated campaign drafts, competitor research, and one-off launch material in task or analysis artifacts, then distill only durable rules back into this file.

### Session board accessible card names

The card name retains its title, status, waiting signal and relative time. Add "Child of {parent title}"
when a parent title is present, "{N} child sessions" ("1 child session") for a nonempty direct-child
rollup, and "A child needs you" when any direct child needs attention. Omit absent family facts.

### Session board columns

Columns read **Needs you · Working · Waiting · In review · Done**. _Waiting_ holds idle sessions
parked on a wake source; its cards keep the chip that names the source ("Monitoring", "Waiting"),
and its empty state reads "Nothing waiting on a wake". A column's fold control is named
"Collapse {column}"; its folded rail is named "Expand {column}" and shows the column mark,
vertical name and count without extra words.

### Session view options

The List toolbar and the Kanban header share one sliders button named "View options". Its menu holds
"Sort by", "Group by" (only where a grouping applies), "Show empty projects" (under Project), "Filter" with
"Hide child sessions" (Kanban only, because the List has no such filter), and in the List only "Always-on
agents" with "Inline" · "Avatar strip" · "Drawer" (window choice, seeded by `shell.sessions.always_on`).
Under Drawer each project header carries a toggle (Bot glyph, agent count, `99+` past 99, chevron)
named "Always-on agents, {count}, {collapsed|expanded}" plus ", {n} needs you" or ", {n} working"
while closed; a list without project headers shows one "Always-on agents" line at its top. Beside it the List toolbar has
a fold menu with three choices: "Expand groups" (folders and project groups open, child session lists
folded), "Expand all" and "Collapse all". The chosen one is checked, and the button's name, tooltip and
glyph read the current state: "Groups expanded", "All expanded", "All collapsed", or "Expand or collapse"
before any choice. The Kanban head keeps a single action that reads "Collapse all", or "Expand all" once
everything is collapsed; it shows only while the board has swimlanes. An empty swimlane reads "No sessions
in {project} yet."

**Computers** offers **Together** and **Separate** when the window shows **All computers** and a
remote computer is enabled. **Separate** is the default. The picker beside **List | Kanban** lists
**All computers**, **This computer**, and the names of enabled remote computers.

### Batch session actions

Selection menus use the same action vocabulary as single-session menus. **Mark seen** and
**Make top-level** include eligible-session counts and remain disabled when no selected session
qualifies. Mark seen acts only on `attention_dismissible` sessions; answers, sign-ins and work
signals still require their own action. **Copy titles** copies display titles in selection order,
one per line, and confirms with **Titles copied**. Rename, Fork and Continue with another agent
remain single-session actions. Batch failures name the affected sessions and retain the daemon's
error; ineligible selections are explained by reason.
